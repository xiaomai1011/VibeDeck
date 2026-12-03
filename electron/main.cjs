'use strict';

const fs = require('node:fs');
const path = require('node:path');
const { webcrypto } = require('node:crypto');
const { app, BrowserWindow, dialog, ipcMain, Menu, protocol, session, shell } = require('electron');
const {
  APP_SCHEME, APP_URL, CSP, IPC_INVOKE, IPC_PROGRESS, IPC_ENABLE_EXIT_GUARD, IPC_RESOLVE_EXIT, IPC_EXIT_REQUEST,
  assetForURL, createWasmFS, externalURL, isAppDocument, isCallAllowed, isExitResolution, progressFromJSON, requestGitHub,
} = require('./host-policy.cjs');

// This candidate has no CLI/environment switch that enables live data or secrets.
const SMOKE = true;
const STARTUP_TIMEOUT_MS = 15000;
const root = fs.realpathSync(__dirname);
const workspace = path.join(root, 'smoke-workspace');
const profile = path.join(workspace, 'chromium-profile');
const dist = path.join(root, 'dist');
let mainWindow;
let exitGuard;
let exitRequestSequence = 0;
let exporting = false;
let reportedFirstSnapshot = false;

function assertStaged(target, directory = false) {
  // Reject symlinks/junctions for both files and directories, including a
  // symlinked intermediate component. A readable real path alone is not enough.
  const info = fs.lstatSync(target);
  if ((directory ? !info.isDirectory() : !info.isFile()) || fs.realpathSync(target) !== target) {
    throw new Error('Unexpected file in VibeDeck staging');
  }
}

function openExternal(rawURL) {
  const url = externalURL(rawURL);
  if (!url) return Promise.reject(new Error('Only HTTP(S) links are supported'));
  if (SMOKE) return Promise.reject(new Error('预览模式不会打开外部链接。'));
  return shell.openExternal(url.href);
}

async function exportPath(defaultName) {
  if (typeof defaultName !== 'string' || !/^vibedeck-[0-9]{8}(?:-[0-9]{6})?\.json$/u.test(defaultName) ||
      !mainWindow || mainWindow.isDestroyed() || exporting) {
    throw new Error('当前无法打开导出对话框。');
  }
  exporting = true;
  try {
    const exports = path.join(workspace, 'exports');
    fs.mkdirSync(exports, { recursive: true });
    assertStaged(exports, true);
    const result = await dialog.showSaveDialog(mainWindow, {
      title: '导出演示数据（仅限预览目录）',
      defaultPath: path.join(exports, defaultName),
      filters: [{ name: 'JSON', extensions: ['json'] }],
      properties: ['showOverwriteConfirmation'],
    });
    if (result.canceled || !result.filePath) return '';
    const file = path.basename(result.filePath);
    if (!path.isAbsolute(result.filePath) || path.dirname(path.normalize(result.filePath)) !== exports ||
        path.extname(file).toLowerCase() !== '.json' || /[<>:"/\\|?*]/u.test(file) ||
        fs.lstatSync(result.filePath, { throwIfNoEntry: false })) {
      throw new Error('请在预览的 exports 文件夹中选择一个新的 JSON 文件名。');
    }
    return slashPath(result.filePath);
  } finally {
    exporting = false;
  }
}

function slashPath(value) {
  return process.platform === 'win32' ? value.replaceAll('\\', '/') : value;
}

async function startBackend() {
  let signalReady;
  let ready = false;
  const readiness = new Promise((resolve) => { signalReady = resolve; });
  // Go's stock wasm_exec.js needs the real Node fs shim (with Windows O_DIRECTORY polyfill) for os.ReadDir/ReadFile/WriteFile.
  globalThis.fs = createWasmFS(fs);
  globalThis.crypto ??= webcrypto;
  if (SMOKE) globalThis.fetch = async () => { throw new Error('Network access is disabled in preview mode'); };
  globalThis.vibedeckDesktop = Object.freeze({
    workspace: slashPath(workspace),
    smoke: SMOKE,
    ready() {
      if (ready || typeof globalThis.vibedeckCall !== 'function') return;
      ready = true;
      signalReady(globalThis.vibedeckCall);
    },
    sendProgress(json) {
      const progress = progressFromJSON(json);
      if (progress && mainWindow && !mainWindow.isDestroyed() && isAppDocument(mainWindow.webContents.getURL())) {
        mainWindow.webContents.send(IPC_PROGRESS, progress);
      }
    },
    request: (url, method, headersJSON, signal, maxBytes) => requestGitHub(SMOKE, url, method, headersJSON, signal, maxBytes),
    async readToken() { return null; },
    async saveToken() { throw new Error('预览模式不保存令牌。'); },
    async deleteToken() { throw new Error('预览模式不接触已保存的令牌。'); },
    openExternal,
    exportPath,
  });
  assertStaged(path.join(root, 'wasm_exec.cjs'));
  assertStaged(path.join(root, 'backend.wasm'));
  require('./wasm_exec.cjs');
  const go = new globalThis.Go();
  const { instance } = await WebAssembly.instantiate(await fs.promises.readFile(path.join(root, 'backend.wasm')), go.importObject);
  let timer;
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error('Go WASM startup timed out')), STARTUP_TIMEOUT_MS);
  });
  // go.run normally stays pending for the lifetime of the service. A returned
  // or rejected runtime is fatal even if Go announced readiness earlier.
  const run = Promise.resolve().then(() => go.run(instance)).then(() => {
    throw new Error('Go WASM service exited');
  });
  void run.catch(() => {
    if (ready) fatal('Go WASM service stopped');
  });
  try {
    const call = await Promise.race([readiness, run, timeout]);
    console.log('[VibeDeck] Go WASM bridge ready');
    return call;
  } finally {
    clearTimeout(timer);
  }
}

function hardenSession(target) {
  target.setPermissionRequestHandler((_contents, _permission, callback) => callback(false));
  target.setPermissionCheckHandler(() => false);
  target.setDevicePermissionHandler(() => false);
  target.setDisplayMediaRequestHandler((_request, callback) => callback({}));
  target.on('will-download', (event) => event.preventDefault());
  target.webRequest.onBeforeRequest((details, callback) => {
    // Chromium's resource/network path is separate from the trusted main/Go
    // transport. The renderer itself may request packaged resources only.
    callback({ cancel: details.method !== 'GET' || !assetForURL(details.url) });
  });
  target.protocol.handle(APP_SCHEME, async (request) => {
    const asset = request.method === 'GET' && assetForURL(request.url);
    if (!asset) return new Response(null, { status: 404 });
    const file = path.join(dist, asset.relative);
    try {
      assertStaged(file);
      return new Response(await fs.promises.readFile(file), {
        headers: {
          'Content-Type': asset.type,
          'Content-Security-Policy': CSP,
          'X-Content-Type-Options': 'nosniff',
          'X-DNS-Prefetch-Control': 'off',
          'Cross-Origin-Resource-Policy': 'same-origin',
          'Referrer-Policy': 'no-referrer',
          'Cache-Control': 'no-store',
        },
      });
    } catch {
      return new Response(null, { status: 404 });
    }
  });
}

function isAppSender(event) {
  const wc = mainWindow && !mainWindow.isDestroyed() && mainWindow.webContents;
  return wc && !wc.isDestroyed() && event.sender === wc && event.senderFrame &&
    event.senderFrame === wc.mainFrame && isAppDocument(event.senderFrame.url);
}

function interceptExit(event) {
  const guard = exitGuard;
  if (!guard?.armed || guard.approved) return;
  event.preventDefault();
  if (guard.pending) return;
  const win = mainWindow;
  if (!win || win.isDestroyed()) return;
  const wc = win.webContents;
  if (wc.isDestroyed() || !isAppDocument(wc.getURL())) return;
  const request = ++exitRequestSequence;
  guard.pending = request;
  try {
    wc.send(IPC_EXIT_REQUEST, request);
  } catch {
    // A disappearing renderer does not authorize closing. A later attempt may retry delivery.
    guard.pending = 0;
  }
}

function bindIPC(call) {
  ipcMain.handle(IPC_ENABLE_EXIT_GUARD, (event, ...args) => {
    if (!isAppSender(event) || args.length !== 0) throw new Error('VibeDeck IPC request rejected');
    exitGuard.armed = true;
    return true;
  });
  ipcMain.handle(IPC_RESOLVE_EXIT, (event, ...args) => {
    const [resolution] = args;
    if (!isAppSender(event) || args.length !== 1 || !isExitResolution(resolution)) {
      throw new Error('VibeDeck IPC request rejected');
    }
    const guard = exitGuard;
    if (guard.pending !== resolution.request) return false;
    guard.pending = 0;
    if (resolution.allow) {
      guard.approved = true;
      app.quit();
    }
    return true;
  });
  ipcMain.handle(IPC_INVOKE, async (event, method, args) => {
    if (!isAppSender(event) || !isCallAllowed(method, args)) {
      throw new Error('VibeDeck IPC request rejected');
    }
    const reply = await call(method, JSON.stringify(args));
    if (typeof reply !== 'string') throw new Error('Invalid Go WASM response');
    if (!reportedFirstSnapshot && method === 'Service.GetSnapshot') {
      reportedFirstSnapshot = true;
      console.log('[VibeDeck] Renderer snapshot round-trip ready');
    }
    return reply;
  });
}

function createWindow() {
  const ico = path.join(root, 'icon.ico');
  const png = path.join(root, 'icon.png');
  const icon = fs.existsSync(ico) ? ico : fs.existsSync(png) ? png : null;
  if (icon) assertStaged(icon);
  const win = new BrowserWindow({
    title: 'VibeDeck', width: 1280, height: 820, minWidth: 1040, minHeight: 680,
    show: false, ...(icon ? { icon } : {}),
    webPreferences: {
      preload: path.join(root, 'preload.cjs'), sandbox: true, contextIsolation: true, nodeIntegration: false,
      nodeIntegrationInSubFrames: false, nodeIntegrationInWorker: false, webviewTag: false, webSecurity: true,
      allowRunningInsecureContent: false, navigateOnDragDrop: false, devTools: false,
    },
  });
  mainWindow = win;
  const guard = { armed: false, pending: 0, approved: false };
  exitGuard = guard;
  win.on('close', interceptExit);
  win.webContents.on('will-prevent-unload', () => {
    // Honor the renderer's own unload veto if it fired after approval.
    guard.approved = false;
  });
  const prevent = (event) => event.preventDefault();
  for (const event of ['will-navigate', 'will-frame-navigate', 'will-redirect', 'will-attach-webview']) {
    win.webContents.on(event, prevent);
  }
  win.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  win.webContents.on('preload-error', () => fatal('Renderer preload failed'));
  win.webContents.on('render-process-gone', () => fatal('Renderer process stopped'));
  win.once('ready-to-show', () => win.show());
  win.on('closed', () => {
    mainWindow = undefined;
    exitGuard = undefined;
  });
  return win.loadURL(APP_URL);
}

function fatal(message) {
  console.error(`[VibeDeck] ${message}`);
  app.exit(1);
}

try {
  assertStaged(workspace, true);
  assertStaged(path.join(workspace, 'vibedeck.json'));
  assertStaged(dist, true);
  assertStaged(path.join(dist, 'index.html'));
  assertStaged(path.join(root, 'preload.cjs'));
  fs.mkdirSync(profile, { recursive: true });
  assertStaged(profile, true);
  app.setName('VibeDeck');
  app.setPath('userData', profile);
  app.setPath('sessionData', profile);
  app.enableSandbox();
  app.commandLine.appendSwitch('disable-background-networking');
  app.commandLine.appendSwitch('force-webrtc-ip-handling-policy', 'disable_non_proxied_udp');
  protocol.registerSchemesAsPrivileged([{
    scheme: APP_SCHEME,
    privileges: { standard: true, secure: true, supportFetchAPI: true, corsEnabled: true },
  }]);

  if (!app.requestSingleInstanceLock()) {
    app.quit();
  } else {
    app.on('second-instance', () => {
      if (!mainWindow || mainWindow.isDestroyed()) return;
      if (mainWindow.isMinimized()) mainWindow.restore();
      mainWindow.focus();
    });
    app.on('before-quit', interceptExit);
    app.on('window-all-closed', () => app.quit());
    let startupPhase = 'electron-ready';
    void app.whenReady().then(async () => {
      startupPhase = 'renderer-session';
      Menu.setApplicationMenu(null);
      const target = session.defaultSession;
      hardenSession(target);
      // Keep Chromium features not covered by webRequest off direct network
      // routes. This proxy configuration belongs only to this candidate.
      await target.setProxy({ mode: 'fixed_servers', proxyRules: '127.0.0.1:9', proxyBypassRules: '<-loopback>' });
      startupPhase = 'go-wasm';
      const call = await startBackend();
      startupPhase = 'renderer-window';
      bindIPC(call);
      await createWindow();
      console.log('[VibeDeck] Local renderer document loaded');
    }).catch(() => fatal(`Preview startup failed (${startupPhase})`));
  }
} catch {
  fatal('Preview staging validation failed');
}
