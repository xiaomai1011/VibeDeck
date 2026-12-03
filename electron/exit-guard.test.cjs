'use strict';

const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { readFileSync } = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const { runInNewContext } = require('node:vm');
const { APP_URL } = require('./host-policy.cjs');

const ENABLE = 'vibedeck:enable-exit-guard';
const RESOLVE = 'vibedeck:resolve-exit';
const REQUEST = 'vibedeck:exit-request';

// Execute the production main and preload without a desktop, disk staging, or network.
async function launch() {
  const ipc = new Map();
  const renderer = new EventEmitter();
  const messages = [];
  let win;
  let exited = false;
  let quitting = false;
  const noop = () => {};
  const cancelable = (target, name) => {
    const event = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    target.emit(name, event);
    return event.defaultPrevented;
  };
  const app = Object.assign(new EventEmitter(), {
    whenReady: async () => {}, setName: noop, setPath: noop, enableSandbox: noop,
    commandLine: { appendSwitch: noop }, requestSingleInstanceLock: () => true,
    exit: (code) => assert.fail(`Unexpected app.exit(${code})`),
    quit() {
      if (exited || quitting || cancelable(app, 'before-quit')) return;
      quitting = true;
      win?.close();
      if (win?.closed) exited = true;
      quitting = false;
    },
  });
  class BrowserWindow extends EventEmitter {
    constructor() {
      super();
      win = this;
      this.closed = false;
      const mainFrame = { url: '' };
      this.webContents = Object.assign(new EventEmitter(), {
        mainFrame, getURL: () => mainFrame.url, isDestroyed: () => this.closed,
        setWindowOpenHandler: noop,
        send(channel, ...args) {
          messages.push([channel, ...args]);
          renderer.emit(channel, { internalElectronEvent: true }, ...args);
        },
      });
    }
    loadURL(url) { this.webContents.mainFrame.url = url; }
    isDestroyed() { return this.closed; }
    close() {
      if (this.closed || cancelable(this, 'close')) return;
      if (this.vetoUnload && !cancelable(this.webContents, 'will-prevent-unload')) return;
      this.closed = true;
      this.emit('closed');
      if (!quitting) app.emit('window-all-closed');
    }
  }
  const electron = {
    app, BrowserWindow, ipcMain: { handle: (channel, handler) => ipc.set(channel, handler) },
    Menu: { setApplicationMenu: noop }, protocol: { registerSchemesAsPrivileged: noop },
    session: { defaultSession: {
      setPermissionRequestHandler: noop, setPermissionCheckHandler: noop, setDevicePermissionHandler: noop,
      setDisplayMediaRequestHandler: noop, on: noop, webRequest: { onBeforeRequest: noop },
      protocol: { handle: noop }, setProxy: async () => {},
    } },
  };
  const fs = {
    realpathSync: (value) => value, lstatSync: () => ({ isDirectory: () => true, isFile: () => true }),
    existsSync: () => false, mkdirSync: noop, promises: { readFile: async () => new Uint8Array() },
  };
  const mainContext = {
    __dirname, process, setTimeout, clearTimeout, console: { log: noop, error: noop },
    require(name) {
      if (name === 'electron') return electron;
      if (name === 'node:fs') return fs;
      if (name === './wasm_exec.cjs') return undefined;
      return require(name);
    },
    WebAssembly: { instantiate: async () => ({ instance: {} }) },
    Go: class {
      async run() {
        mainContext.vibedeckCall = async () => '{}';
        mainContext.vibedeckDesktop.ready();
        return new Promise(() => {});
      }
    },
  };
  runInNewContext(readFileSync(path.join(__dirname, 'main.cjs'), 'utf8'), mainContext, { filename: 'main.cjs' });
  await new Promise((resolve) => setImmediate(resolve));
  assert.ok(win, 'preview window created');
  const local = { sender: win.webContents, senderFrame: win.webContents.mainFrame };
  const invoke = async (event, channel, ...args) => {
    assert.ok(ipc.has(channel), `main handles ${channel}`);
    return ipc.get(channel)(event, ...structuredClone(args));
  };
  let bridge;
  const preload = {
    contextBridge: { exposeInMainWorld(name, value) { assert.equal(name, 'vibedeckElectron'); bridge = value; } },
    ipcRenderer: Object.assign(renderer, { invoke: (channel, ...args) => invoke(local, channel, ...args) }),
  };
  runInNewContext(readFileSync(path.join(__dirname, 'preload.cjs'), 'utf8'), {
    process: { isMainFrame: true }, require(name) { assert.equal(name, 'electron'); return preload; },
  }, { filename: 'preload.cjs' });
  return { app, win, local, bridge, invoke, messages, renderer, exited: () => exited };
}

test('window close and app.quit coalesce; Stay cancels, and a new matching approval exits', async () => {
  const { app, win, bridge, messages, exited } = await launch();
  const received = [];
  const unlisten = bridge.onExitRequest((...args) => received.push(args));
  assert.equal(await bridge.enableExitGuard(), true);
  win.close();
  app.quit();
  win.close();
  assert.equal(win.isDestroyed(), false);
  assert.equal(exited(), false);
  assert.equal(received.length, 1);
  const [[first, ...unexpected]] = received;
  assert.ok(Number.isSafeInteger(first) && first > 0);
  assert.deepEqual(unexpected, [], 'preload does not expose the event object');
  assert.deepEqual(messages, [[REQUEST, first]]);
  assert.equal(await bridge.resolveExit(first, false), true);
  assert.equal(exited(), false);

  app.quit();
  assert.equal(received.length, 2);
  const [[second]] = received.slice(1);
  assert.ok(second > first);
  assert.equal(await bridge.resolveExit(first, true), false, 'a stale approval cannot exit');
  assert.equal(await bridge.enableExitGuard(), true, 'arming twice must preserve the pending request');
  assert.equal(exited(), false);
  assert.equal(await bridge.resolveExit(second, true), true);
  assert.equal(win.isDestroyed(), true);
  assert.equal(exited(), true);
  unlisten();
});

test('startup can close, but an armed window does not exit without a valid renderer answer', async () => {
  const beforeArm = await launch();
  beforeArm.win.close();
  assert.equal(beforeArm.win.isDestroyed(), true);
  assert.deepEqual(beforeArm.messages, []);

  const { app, win, local, bridge, invoke, messages, renderer, exited } = await launch();
  const unlisten = bridge.onExitRequest(() => assert.fail('removed or malformed listener delivery'));
  renderer.emit(REQUEST, {}, 'not an integer');
  unlisten();
  assert.equal(await bridge.enableExitGuard(), true);
  const foreignFrame = { sender: local.sender, senderFrame: { url: APP_URL } };
  const foreignContents = { sender: {}, senderFrame: local.senderFrame };
  for (const event of [foreignFrame, foreignContents]) await assert.rejects(invoke(event, ENABLE), /rejected/);
  await assert.rejects(invoke(local, ENABLE, true), /rejected/);

  local.senderFrame.url = 'vibedeck://app/assets/app.js';
  await assert.rejects(invoke(local, ENABLE), /rejected/);
  app.quit();
  assert.deepEqual(messages, [], 'no requests delivered to a non-app document');
  local.senderFrame.url = `${APP_URL}#/project/101`;
  app.quit();
  assert.equal(messages.length, 1);
  const [[channel, request]] = messages;
  assert.equal(channel, REQUEST);
  for (const event of [foreignFrame, foreignContents]) {
    await assert.rejects(invoke(event, RESOLVE, { request, allow: true }), /rejected/);
  }
  for (const invalid of [undefined, null, { request, allow: 'true' }, { request: 0, allow: true },
    { request: Number.MAX_SAFE_INTEGER + 1, allow: true }, { request, allow: true, extra: true }]) {
    await assert.rejects(invoke(local, RESOLVE, invalid), /rejected/);
  }
  await assert.rejects(invoke(local, RESOLVE, { request, allow: true }, true), /rejected/);
  await new Promise((resolve) => setImmediate(resolve));
  win.close();
  assert.equal(messages.length, 1, 'an unanswered request is not duplicated');
  assert.equal(win.isDestroyed(), false);
  assert.equal(exited(), false);
});

test('a document that still vetoes unload after an approval requires a fresh answer', async () => {
  const { app, win, bridge, messages, exited } = await launch();
  await bridge.enableExitGuard();
  win.vetoUnload = true;
  app.quit();
  const [[, first]] = messages;
  assert.equal(await bridge.resolveExit(first, true), true);
  assert.equal(exited(), false);
  win.vetoUnload = false;
  win.close();
  const [, [, second]] = messages;
  assert.ok(second > first);
  assert.equal(await bridge.resolveExit(second, true), true);
  assert.equal(exited(), true);
});
