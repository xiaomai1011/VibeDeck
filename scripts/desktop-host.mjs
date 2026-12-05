#!/usr/bin/env node
/**
 * VibeDeck Signed Local Desktop Host
 *
 * Runs strictly on signed official runtimes (OpenJS-signed node.exe +
 * Microsoft-signed msedge.exe / powershell.exe) with zero unsigned custom .exe.
 * Loads the compiled Go WASM backend (build/desktop-host/backend.wasm), serves
 * the built frontend (dist/) over 127.0.0.1 with a per-session random token,
 * syncs Windows 11 DWM titlebar color + real System Tray icon (NotifyIcon),
 * and honors user-selectable close behavior (tray / ask / exit).
 */
import { createHash, randomBytes, webcrypto } from "node:crypto";
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, "..");
const DIST_DIR = path.join(REPO_ROOT, "dist");
const HOST_STAGE = path.join(REPO_ROOT, "build", "desktop-host");
const TRAY_HELPER = path.join(__dirname, "tray-helper.ps1");
const require = createRequire(import.meta.url);
const { assetForURL, createWasmFS, externalURL, progressFromJSON, requestGitHub } = require(
  path.join(REPO_ROOT, "electron", "host-policy.cjs"),
);

// ---------------------------------------------------------------------------
// CLI & Workspace Resolution
// ---------------------------------------------------------------------------

const argv = process.argv.slice(2);
let cliDataDir = "";
let noBrowser = false;
let keepAlive = false;
for (let i = 0; i < argv.length; i++) {
  const arg = argv[i];
  if (arg === "--data-dir" && i + 1 < argv.length) {
    cliDataDir = argv[++i];
  } else if (arg.startsWith("--data-dir=")) {
    cliDataDir = arg.slice("--data-dir=".length);
  } else if (arg === "--no-browser") {
    noBrowser = true;
  } else if (arg === "--keep-alive") {
    keepAlive = true;
  }
}

function resolveWorkspaceDir() {
  if (cliDataDir) return path.resolve(cliDataDir);
  if (process.env.VIBEDECK_DATA_DIR?.trim()) return path.resolve(process.env.VIBEDECK_DATA_DIR.trim());
  const localUserdata = path.join(REPO_ROOT, "userdata");
  if (fs.existsSync(path.join(localUserdata, "vibedeck.json"))) {
    return localUserdata;
  }
  return path.join(os.homedir(), "AppData", "Roaming", "VibeDeck");
}

const WORKSPACE_DIR = resolveWorkspaceDir();
const RUNTIME_DIR = path.join(WORKSPACE_DIR, ".desktop-host");
try {
  fs.mkdirSync(WORKSPACE_DIR, { recursive: true });
  fs.mkdirSync(RUNTIME_DIR, { recursive: true });
} catch (err) {
  console.error(`数据目录不可用 (${WORKSPACE_DIR}): ${err?.message || err}`);
  process.exit(1);
}
const INSTANCE_FILE = path.join(RUNTIME_DIR, "instance.json");
const STARTUP_LOCK_FILE = path.join(RUNTIME_DIR, "startup.lock");
const UI_PREFS_FILE = path.join(RUNTIME_DIR, "ui-prefs.json");
const LOG_FILE = path.join(RUNTIME_DIR, "desktop-host.log");
const SECRETS_DIR = path.join(
  process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local"),
  "VibeDeck",
  "desktop-secrets",
);

function resolveIconPath() {
  const localDir = path.join(
    process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local"),
    "VibeDeck",
  );
  const repoIco = path.join(REPO_ROOT, "resources", "VibeDeck.ico");
  if (fs.existsSync(repoIco)) {
    try {
      const sha8 = createHash("sha256").update(fs.readFileSync(repoIco)).digest("hex").slice(0, 8).toLowerCase();
      const versionedIco = path.join(localDir, `VibeDeck-${sha8}.ico`);
      fs.mkdirSync(localDir, { recursive: true });
      if (!fs.existsSync(versionedIco)) {
        fs.copyFileSync(repoIco, versionedIco);
      }
      return versionedIco;
    } catch {
      // Fall back to static icon path below.
    }
  }
  const localIco = path.join(localDir, "VibeDeck.ico");
  if (fs.existsSync(localIco)) return localIco;
  return repoIco;
}

function readExplicitCloseAction() {
  try {
    const raw = JSON.parse(fs.readFileSync(path.join(WORKSPACE_DIR, "vibedeck.json"), "utf8"));
    const settings = raw?.settings;
    if (settings?.closeAction === "tray" || settings?.closeAction === "ask" || settings?.closeAction === "exit") {
      return settings.closeAction;
    }
    if (settings?.closeToTray === true) return "tray";
  } catch {
    // New or unreadable workspace.
  }
  return "";
}

function readPersistedTheme() {
  try {
    const raw = JSON.parse(fs.readFileSync(UI_PREFS_FILE, "utf8"));
    if (raw?.theme === "light" || raw?.theme === "dark") return raw.theme;
  } catch {
    // Missing or unreadable UI prefs file.
  }
  return "dark";
}

function writePersistedTheme(theme) {
  if (theme !== "dark" && theme !== "light") return;
  try {
    let prev = {};
    try {
      const parsed = JSON.parse(fs.readFileSync(UI_PREFS_FILE, "utf8"));
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) prev = parsed;
    } catch {
      // Fresh file.
    }
    fs.writeFileSync(UI_PREFS_FILE, JSON.stringify({ ...prev, theme }), "utf8");
  } catch {
    // Ignore prefs write error.
  }
}

function preferredWorkspacePort(dir) {
  const digest = createHash("sha256").update(dir.toLowerCase()).digest();
  return 43100 + (digest.readUInt32BE(0) % 10000);
}

let currentCloseAction = readExplicitCloseAction() || (noBrowser ? "exit" : "ask");
let currentTheme = readPersistedTheme();
let appUrl = "";
let boundPort = 0;
let wasmCallRef = null;
let httpServerRef = null;
let shuttingDown = false;
let exitGuardEnabled = false;
let nextExitReqId = 0;
let pendingExit = null;
let startupLockFd = null;

function logLine(msg) {
  try {
    fs.appendFileSync(LOG_FILE, `[${new Date().toISOString()}] ${msg}\n`, "utf8");
  } catch {
    // Ignore log errors.
  }
}

function slashPath(p) {
  if (process.platform !== "win32" || typeof p !== "string") return p;
  if (p.startsWith("\\\\?\\UNC\\")) {
    return "//" + p.slice(8).replaceAll("\\", "/");
  }
  if (p.startsWith("\\\\?\\")) {
    return p.slice(4).replaceAll("\\", "/");
  }
  return p.replaceAll("\\", "/");
}

function winPath(p) {
  if (process.platform !== "win32" || typeof p !== "string") return p;
  if (/^[A-Za-z]:\/?$/.test(p)) {
    return `${p[0]}:\\`;
  }
  return path.win32.normalize(p.replaceAll("/", "\\"));
}

// ---------------------------------------------------------------------------
// Microsoft Edge --app Discovery & Single-Instance Handoff
// ---------------------------------------------------------------------------

function findEdgeExecutable() {
  const candidates = [
    path.join(process.env["ProgramFiles(x86)"] || "C:\\Program Files (x86)", "Microsoft", "Edge", "Application", "msedge.exe"),
    path.join(process.env.ProgramFiles || "C:\\Program Files", "Microsoft", "Edge", "Application", "msedge.exe"),
    path.join(process.env.LOCALAPPDATA || "", "Microsoft", "Edge", "Application", "msedge.exe"),
  ];
  for (const candidate of candidates) {
    if (candidate && fs.existsSync(candidate)) return candidate;
  }
  return null;
}

function openAppWindow(url) {
  if (noBrowser || !url) return;
  const edge = findEdgeExecutable();
  if (edge) {
    const profileDir = path.join(WORKSPACE_DIR, "edge-app-profile");
    fs.mkdirSync(profileDir, { recursive: true });
    const child = spawn(
      edge,
      [
        `--app=${url}`,
        `--user-data-dir=${profileDir}`,
        "--window-size=1320,860",
        "--no-first-run",
        "--no-default-browser-check",
      ],
      { detached: true, stdio: "ignore", windowsHide: false },
    );
    child.on("error", (err) => logLine(`Edge launch failed: ${err?.message || err}`));
    child.unref();
    // Apply DWM caption color once the Edge app window finishes painting.
    setTimeout(() => sendTrayCommand({ cmd: "sync-caption" }), 650).unref();
    setTimeout(() => sendTrayCommand({ cmd: "sync-caption" }), 1700).unref();
    return;
  }
  const child = spawn("explorer.exe", [url], { detached: true, stdio: "ignore" });
  child.on("error", (err) => logLine(`Explorer URL launch failed: ${err?.message || err}`));
  child.unref();
}

async function tryReuseExistingInstance() {
  if (noBrowser) return false;
  if (!fs.existsSync(INSTANCE_FILE)) return false;
  try {
    const info = JSON.parse(fs.readFileSync(INSTANCE_FILE, "utf8"));
    if (!info || typeof info.port !== "number" || typeof info.pingToken !== "string") return false;
    const ok = await new Promise((resolve) => {
      const req = http.request(
        {
          hostname: "127.0.0.1",
          port: info.port,
          path: "/api/show",
          method: "POST",
          headers: { "x-vibedeck-ping": info.pingToken },
          timeout: 1200,
        },
        (res) => {
          res.resume();
          resolve(res.statusCode === 200);
        },
      );
      req.on("error", () => resolve(false));
      req.on("timeout", () => {
        req.destroy();
        resolve(false);
      });
      req.end();
    });
    if (ok) {
      logLine(`Reused running desktop host on 127.0.0.1:${info.port}`);
      return true;
    }
  } catch {
    // Stale instance file.
  }
  return false;
}

// ---------------------------------------------------------------------------
// Microsoft-Signed PowerShell Tray & DWM Window Controller
// ---------------------------------------------------------------------------

let trayProc = null;
let pendingFocusFallback = null;
let webviewHostActive = false;
let webviewFallbackTimer = null;
let webviewFallbackTriggered = false;
let trayReady = false;

function sendTrayCommand(obj) {
  if (!trayProc || trayProc.killed || !trayProc.stdin?.writable) return false;
  try {
    trayProc.stdin.write(`${JSON.stringify(obj)}\n`);
    return true;
  } catch {
    return false;
  }
}

function showOrReopenWindow() {
  if (webviewHostActive && trayProc) {
    sendTrayCommand({ cmd: "focus-window" });
    return;
  }
  if (sseClients.size > 0 && trayProc) {
    if (pendingFocusFallback) clearTimeout(pendingFocusFallback);
    pendingFocusFallback = setTimeout(() => {
      pendingFocusFallback = null;
      openAppWindow(appUrl);
    }, 600);
    sendTrayCommand({ cmd: "focus-window" });
    return;
  }
  openAppWindow(appUrl);
}

function clearPendingExit() {
  if (!pendingExit) return null;
  const prev = pendingExit;
  pendingExit = null;
  if (prev.focusTimer) clearTimeout(prev.focusTimer);
  if (prev.timer) clearTimeout(prev.timer);
  return prev;
}

function requestGracefulExit(reason, source = "") {
  if (shuttingDown) return;
  if (!exitGuardEnabled || sseClients.size === 0 || noBrowser) {
    sendTrayCommand({ cmd: "close-window" });
    gracefulShutdown(reason);
    return;
  }
  if (pendingExit) {
    logLine(`Exit request #${pendingExit.id} already pending; focusing window (${source || reason})`);
    sendTrayCommand({ cmd: "focus-window" });
    return;
  }
  const reqId = ++nextExitReqId;
  const focusTimer = setTimeout(() => {
    if (pendingExit?.id === reqId) {
      sendTrayCommand({ cmd: "focus-window" });
    }
  }, 180);
  focusTimer.unref();
  pendingExit = {
    id: reqId,
    reason,
    source,
    timer: null,
    focusTimer,
  };
  logLine(`Requesting renderer exit approval #${reqId} (${reason}${source ? `, source=${source}` : ""})`);
  broadcastEvent("desktop:exit-requested", reqId);
  if (sseClients.size === 0 && pendingExit?.id === reqId) {
    clearPendingExit();
    sendTrayCommand({ cmd: "close-window" });
    gracefulShutdown(`${reason} (no live renderer)`);
  }
}

function gracefulShutdown(reason) {
  if (shuttingDown) return;
  shuttingDown = true;
  clearPendingExit();
  if (webviewFallbackTimer) {
    clearTimeout(webviewFallbackTimer);
    webviewFallbackTimer = null;
  }
  if (closeGraceTimer) {
    clearTimeout(closeGraceTimer);
    closeGraceTimer = null;
  }
  if (pendingFocusFallback) {
    clearTimeout(pendingFocusFallback);
    pendingFocusFallback = null;
  }
  logLine(`Shutting down desktop host (${reason})`);
  sendTrayCommand({ cmd: "exit" });
  cleanupAllLocks();
  for (const res of sseClients) {
    try {
      res.end();
    } catch {
      // Ignore.
    }
  }
  sseClients.clear();
  if (httpServerRef) {
    try {
      httpServerRef.close(() => process.exit(0));
    } catch {
      process.exit(0);
    }
  }
  setTimeout(() => process.exit(0), 1000).unref();
}

function startTrayHelper(targetUrl) {
  if (noBrowser || !fs.existsSync(TRAY_HELPER)) return false;
  const wvUserDataDir = path.join(
    process.env.LOCALAPPDATA || WORKSPACE_DIR,
    "VibeDeck",
    "WebView2Host",
  );
  const wscriptExe = path.join(process.env.SystemRoot || "C:\\Windows", "System32", "wscript.exe");
  const relaunchCommand = `"${wscriptExe}" "${path.join(__dirname, "launch-desktop.vbs")}"`;
  const args = [
    "-NoProfile",
    "-STA",
    "-ExecutionPolicy",
    "Bypass",
    "-WindowStyle",
    "Hidden",
    "-File",
    TRAY_HELPER,
    "-IconPath",
    resolveIconPath(),
    "-InitialCloseAction",
    currentCloseAction,
    "-InitialTheme",
    currentTheme,
    "-RelaunchCommand",
    relaunchCommand,
  ];
  if (targetUrl) {
    args.push("-AppUrl", targetUrl, "-UserDataDir", wvUserDataDir);
  }
  const child = spawn("powershell.exe", args, {
    windowsHide: true,
    stdio: ["pipe", "pipe", "pipe"],
  });
  trayProc = child;
  trayReady = false;
  webviewFallbackTriggered = false;
  child.on("error", (err) => {
    logLine(`tray helper spawn error: ${err?.message || err}`);
    if (trayProc === child) trayProc = null;
    if (targetUrl && !webviewHostActive && !webviewFallbackTriggered && !shuttingDown) {
      webviewFallbackTriggered = true;
      if (webviewFallbackTimer) {
        clearTimeout(webviewFallbackTimer);
        webviewFallbackTimer = null;
      }
      openAppWindow(appUrl);
    }
  });
  if (targetUrl) {
    webviewFallbackTimer = setTimeout(() => {
      webviewFallbackTimer = null;
      if (!webviewHostActive && !webviewFallbackTriggered && !shuttingDown) {
        webviewFallbackTriggered = true;
        logLine("WebView2 window init timed out; closing pending WebView2 and falling back to Edge --app");
        sendTrayCommand({ cmd: "close-window" });
        openAppWindow(appUrl);
      }
    }, 8000);
    webviewFallbackTimer.unref();
  }
  let buffer = "";
  child.stdout.setEncoding("utf8");
  child.stderr.setEncoding("utf8");
  child.stderr.on("data", (d) => logLine(`tray stderr: ${d.trim()}`));
  child.stdout.on("data", (chunk) => {
    buffer += chunk;
    const lines = buffer.split(/\r?\n/);
    buffer = lines.pop() ?? "";
    for (const raw of lines) {
      const trimmed = raw.trim();
      if (!trimmed) continue;
      let msg;
      try {
        msg = JSON.parse(trimmed);
      } catch {
        continue;
      }
      void handleTrayEvent(msg);
    }
  });
  child.on("exit", (code) => {
    if (trayProc === child) trayProc = null;
    logLine(`tray helper exited (code=${code})`);
    if (!trayReady && targetUrl && !webviewHostActive && !webviewFallbackTriggered && !shuttingDown) {
      webviewFallbackTriggered = true;
      if (webviewFallbackTimer) {
        clearTimeout(webviewFallbackTimer);
        webviewFallbackTimer = null;
      }
      openAppWindow(appUrl);
      return;
    }
    if (webviewHostActive && !shuttingDown) {
      gracefulShutdown("native WebView2 window closed");
    }
  });
  return true;
}

async function handleTrayEvent(msg) {
  switch (msg?.event) {
    case "ready":
      trayReady = true;
      logLine(`System tray controller ready (webviewMode=${Boolean(msg.webviewMode)})`);
      sendTrayCommand({ cmd: "close-action", action: currentCloseAction });
      sendTrayCommand({ cmd: "theme", theme: currentTheme });
      break;
    case "webview-ready":
      if (webviewFallbackTriggered) {
        sendTrayCommand({ cmd: "close-window" });
        return;
      }
      webviewHostActive = true;
      if (webviewFallbackTimer) {
        clearTimeout(webviewFallbackTimer);
        webviewFallbackTimer = null;
      }
      logLine("Frameless WebView2 window ready");
      break;
    case "webview-failed":
      webviewHostActive = false;
      if (webviewFallbackTimer) {
        clearTimeout(webviewFallbackTimer);
        webviewFallbackTimer = null;
      }
      if (!webviewFallbackTriggered) {
        webviewFallbackTriggered = true;
        logLine(`WebView2 unavailable (${msg.error || "unknown"}); falling back to Edge --app`);
        openAppWindow(appUrl);
      }
      break;
    case "focused":
      if (pendingFocusFallback) {
        clearTimeout(pendingFocusFallback);
        pendingFocusFallback = null;
      }
      if (!msg.found && !webviewHostActive) openAppWindow(appUrl);
      break;
    case "show":
      showOrReopenWindow();
      break;
    case "set-close-action": {
      const action = msg.action;
      if (action === "ask" || action === "tray" || action === "exit") {
        const previous = currentCloseAction;
        if (wasmCallRef) {
          try {
            await wasmCallRef("Service.SetCloseAction", JSON.stringify([action]));
          } catch (err) {
            logLine(`SetCloseAction from tray failed: ${err?.message || err}`);
            sendTrayCommand({ cmd: "close-action", action: previous });
            break;
          }
        }
        currentCloseAction = action;
        broadcastEvent("desktop:close-action-changed", { action });
      }
      break;
    }
    case "close-choice": {
      const choice = msg.choice;
      const remember = Boolean(msg.remember);
      const inline = Boolean(msg.inline);
      if (remember && (choice === "tray" || choice === "exit")) {
        const previous = currentCloseAction;
        let saved = true;
        if (wasmCallRef) {
          try {
            await wasmCallRef("Service.SetCloseAction", JSON.stringify([choice]));
          } catch (err) {
            saved = false;
            logLine(`Remember close choice failed: ${err?.message || err}`);
          }
        }
        if (saved) {
          currentCloseAction = choice;
          sendTrayCommand({ cmd: "close-action", action: choice });
          broadcastEvent("desktop:close-action-changed", { action: choice });
        } else {
          sendTrayCommand({ cmd: "close-action", action: previous });
        }
      }
      if (choice === "exit") {
        requestGracefulExit("user chose exit", inline ? "close-prompt-inline" : "close-prompt");
      } else if (choice === "tray") {
        if (!inline) sendTrayCommand({ cmd: "balloon" });
      } else if (!inline && !webviewHostActive) {
        openAppWindow(appUrl);
      }
      break;
    }
    case "request-quit": {
      const source = typeof msg.source === "string" ? msg.source : "";
      const reason =
        source === "window-close"
          ? "window close (exit)"
          : source === "tray-menu"
            ? "tray menu quit"
            : "requested quit";
      requestGracefulExit(reason, source);
      break;
    }
    case "quit":
      requestGracefulExit("tray menu quit", "quit");
      break;
    default:
      break;
  }
}

// ---------------------------------------------------------------------------
// Signed Windows PowerShell Helpers (DPAPI Secrets & Native WinForms Dialogs)
// ---------------------------------------------------------------------------

function formatPowerShellError(rawStderr, exitCode) {
  const text = String(rawStderr || "").trim();
  if (!text) return `系统辅助命令异常退出 (code ${exitCode})`;
  if (!text.startsWith("#< CLIXML")) return text;
  const parts = [];
  const regex = /<S S="Error">([\s\S]*?)<\/S>/g;
  let match;
  while ((match = regex.exec(text)) !== null) {
    const chunk = match[1]
      .replace(/_x000D__x000A_/g, "\n")
      .replace(/_x000A_/g, "\n")
      .replace(/&lt;/g, "<")
      .replace(/&gt;/g, ">")
      .replace(/&quot;/g, '"')
      .replace(/&apos;/g, "'")
      .replace(/&amp;/g, "&");
    parts.push(chunk);
  }
  const combined = parts.join("").trim();
  const lines = combined
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(
      (line) =>
        line &&
        !line.startsWith("+") &&
        !line.startsWith("At ") &&
        !line.startsWith("所在位置") &&
        !line.startsWith("CategoryInfo") &&
        !line.startsWith("FullyQualifiedErrorId") &&
        !/^~+$/.test(line),
    );
  const meaningful = lines.find((line) => !/^Write-Error\b/i.test(line)) || lines[0];
  return meaningful || `系统辅助命令异常退出 (code ${exitCode})`;
}

function runPowerShell(script, envExtra = {}, timeoutMs = 60_000, stdinText = undefined) {
  return new Promise((resolve, reject) => {
    const wrapped = [
      "$OutputEncoding = [Text.UTF8Encoding]::new($false)",
      "[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)",
      "[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)",
      script,
    ].join("\n");
    const encoded = Buffer.from(wrapped, "utf16le").toString("base64");
    const hasStdin = stdinText !== undefined;
    const child = spawn(
      "powershell.exe",
      ["-NoProfile", "-STA", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded],
      {
        env: { ...process.env, ...envExtra },
        windowsHide: true,
        stdio: [hasStdin ? "pipe" : "ignore", "pipe", "pipe"],
      },
    );
    let stdout = "";
    let stderr = "";
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill();
      reject(new Error("系统窗口或凭据操作超时"));
    }, timeoutMs);
    if (hasStdin && child.stdin) {
      child.stdin.on("error", () => {});
      child.stdin.end(String(stdinText), "utf8");
    }
    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdout.on("data", (d) => {
      if (stdout.length < 65536) stdout += d;
    });
    child.stderr.on("data", (d) => {
      if (stderr.length < 16384) stderr += d;
    });
    child.on("error", (err) => {
      clearTimeout(timer);
      reject(err);
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      if (timedOut) return;
      if (code !== 0) {
        reject(new Error(formatPowerShellError(stderr, code)));
      } else {
        resolve(stdout);
      }
    });
  });
}

function secretFilePath(slotKey) {
  const hash = createHash("sha256").update(`vibedeck:${slotKey}`).digest("hex");
  return path.join(SECRETS_DIR, `${hash}.dpapi`);
}

async function dpapiWriteSecret(slotKey, plainText) {
  const value = String(plainText ?? "");
  if (!value) throw new Error("凭据内容不能为空");
  fs.mkdirSync(SECRETS_DIR, { recursive: true });
  const targetFile = secretFilePath(slotKey);
  const ps = `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Security
$rawSecret = [Console]::In.ReadToEnd()
if ([string]::IsNullOrEmpty($rawSecret)) { throw 'Empty secret payload' }
$plain = [Text.Encoding]::UTF8.GetBytes($rawSecret)
$enc = [Security.Cryptography.ProtectedData]::Protect($plain, $null, [Security.Cryptography.DataProtectionScope]::CurrentUser)
[IO.File]::WriteAllBytes($env:VD_SECRET_FILE, $enc)
`;
  await runPowerShell(ps, { VD_SECRET_FILE: targetFile }, 15_000, value);
}

async function dpapiReadSecret(slotKey) {
  const targetFile = secretFilePath(slotKey);
  if (!fs.existsSync(targetFile)) return null;
  const ps = `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Security
$enc = [IO.File]::ReadAllBytes($env:VD_SECRET_FILE)
$plain = [Security.Cryptography.ProtectedData]::Unprotect($enc, $null, [Security.Cryptography.DataProtectionScope]::CurrentUser)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::Write([Text.Encoding]::UTF8.GetString($plain))
`;
  try {
    const value = await runPowerShell(ps, { VD_SECRET_FILE: targetFile }, 15_000);
    return value || null;
  } catch {
    return null;
  }
}

async function dpapiDeleteSecret(slotKey) {
  const targetFile = secretFilePath(slotKey);
  try {
    fs.rmSync(targetFile, { force: true });
  } catch {
    // Ignore missing file.
  }
}

async function pickDirectoryDialog(title) {
  const ps = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()

Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;

public static class VibeDeckFolderPicker {
    [DllImport("user32.dll")]
    private static extern bool SetProcessDpiAwarenessContext(IntPtr dpiContext);

    [ComImport, Guid("DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7")]
    private class FileOpenDialogCom { }

    [ComImport, Guid("42f85136-db7e-439c-85f1-e4075d135fc8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IFileDialog {
        [PreserveSig] int Show(IntPtr hwndOwner);
        void SetFileTypes(uint cFileTypes, IntPtr rgFilterSpec);
        void SetFileTypeIndex(uint iFileType);
        void GetFileTypeIndex(out uint piFileType);
        void Advise(IntPtr pfde, out uint pdwCookie);
        void Unadvise(uint dwCookie);
        void SetOptions(uint fos);
        void GetOptions(out uint pfos);
        void SetDefaultFolder(IShellItem psi);
        void SetFolder(IShellItem psi);
        void GetFolder(out IShellItem ppsi);
        void GetCurrentSelection(out IShellItem ppsi);
        void SetFileName([MarshalAs(UnmanagedType.LPWStr)] string pszName);
        void GetFileName([MarshalAs(UnmanagedType.LPWStr)] out string pszName);
        void SetTitle([MarshalAs(UnmanagedType.LPWStr)] string pszTitle);
        void SetOkButtonLabel([MarshalAs(UnmanagedType.LPWStr)] string pszText);
        void SetFileNameLabel([MarshalAs(UnmanagedType.LPWStr)] string pszLabel);
        void GetResult(out IShellItem ppsi);
        void AddPlace(IShellItem psi, int alignment);
        void SetDefaultExtension([MarshalAs(UnmanagedType.LPWStr)] string pszDefaultExtension);
        void Close(int hr);
        void SetClientGuid(ref Guid guid);
        void ClearClientData();
        void SetFilter(IntPtr pFilter);
    }

    [ComImport, Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellItem {
        void BindToHandler(IntPtr pbc, ref Guid bhid, ref Guid riid, out IntPtr ppv);
        void GetParent(out IShellItem ppsi);
        void GetDisplayName(uint sigdnName, [MarshalAs(UnmanagedType.LPWStr)] out string ppszName);
        void GetAttributes(uint sfgaoMask, out uint psfgaoAttribs);
        void Compare(IShellItem psi, uint hint, out int piOrder);
    }

    public static void EnablePerMonitorDpi() {
        try { SetProcessDpiAwarenessContext(new IntPtr(-4)); } catch { }
    }

    public static string PickFolder(IntPtr ownerHwnd, string title) {
        IFileDialog dlg = (IFileDialog)new FileOpenDialogCom();
        try {
            uint opts;
            dlg.GetOptions(out opts);
            // FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR
            dlg.SetOptions(opts | 0x00000020u | 0x00000040u | 0x00000800u | 0x00000008u);
            if (!string.IsNullOrEmpty(title)) {
                dlg.SetTitle(title);
            }
            int hr = dlg.Show(ownerHwnd);
            if (hr == 0) {
                IShellItem item;
                dlg.GetResult(out item);
                if (item != null) {
                    try {
                        string path;
                        item.GetDisplayName(0x80058000u, out path); // SIGDN_FILESYSPATH
                        return path ?? "";
                    } finally {
                        Marshal.ReleaseComObject(item);
                    }
                }
            }
            if (hr == unchecked((int)0x800704C7)) {
                return ""; // ERROR_CANCELLED
            }
            Marshal.ThrowExceptionForHR(hr);
            return "";
        } finally {
            Marshal.ReleaseComObject(dlg);
        }
    }
}
'@

[VibeDeckFolderPicker]::EnablePerMonitorDpi()
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.ShowInTaskbar = $false
try {
    $picked = ''
    try {
        $picked = [VibeDeckFolderPicker]::PickFolder($owner.Handle, $env:VD_DLG_TITLE)
    } catch {
        # Safe WinForms fallback compatible with .NET Framework 4.x (PowerShell 5.1)
        $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
        try {
            $dlg.Description = $env:VD_DLG_TITLE
            $dlg.ShowNewFolderButton = $false
            $res = $dlg.ShowDialog($owner)
            if ($res -eq [System.Windows.Forms.DialogResult]::OK) { $picked = $dlg.SelectedPath }
        } finally {
            $dlg.Dispose()
        }
    }
    if ($picked) { [Console]::Write($picked) }
} finally {
    $owner.Dispose()
}
`;
  const chosen = (await runPowerShell(ps, { VD_DLG_TITLE: title || "选择本地仓库目录" }, 300_000)).replace(/^[\r\n]+|[\r\n]+$/g, "");
  return chosen ? slashPath(chosen) : "";
}

async function openImportDialog() {
  const ps = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$dlg = New-Object System.Windows.Forms.OpenFileDialog
try {
    $dlg.Title = '选择 VibeDeck v2 导出'
    $dlg.Filter = 'VibeDeck JSON (*.json)|*.json'
    $dlg.CheckFileExists = $true
    $res = $dlg.ShowDialog($owner)
    if ($res -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Write($dlg.FileName) }
} finally {
    $dlg.Dispose()
    $owner.Dispose()
}
`;
  const chosen = (await runPowerShell(ps, {}, 300_000)).replace(/^[\r\n]+|[\r\n]+$/g, "");
  return chosen ? slashPath(chosen) : "";
}

async function saveExportDialog(defaultName) {
  const safeName = typeof defaultName === "string" && defaultName.trim() ? path.basename(defaultName) : "vibedeck-export.json";
  const ps = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$dlg = New-Object System.Windows.Forms.SaveFileDialog
try {
    $dlg.Title = '导出 VibeDeck 数据'
    $dlg.FileName = $env:VD_DEFAULT_NAME
    $dlg.Filter = 'VibeDeck JSON (*.json)|*.json'
    $dlg.OverwritePrompt = $false
    $res = $dlg.ShowDialog($owner)
    if ($res -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Write($dlg.FileName) }
} finally {
    $dlg.Dispose()
    $owner.Dispose()
}
`;
  const chosen = (await runPowerShell(ps, { VD_DEFAULT_NAME: safeName }, 300_000)).replace(/^[\r\n]+|[\r\n]+$/g, "");
  return chosen ? slashPath(chosen) : "";
}

// ---------------------------------------------------------------------------
// Local Git Inspection, GH CLI, External URL & Local Tool Launcher
// ---------------------------------------------------------------------------

function execCapture(cmd, args, options = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, args, {
      cwd: options.cwd,
      env: options.env ?? process.env,
      windowsHide: true,
      windowsVerbatimArguments: Boolean(options.windowsVerbatimArguments),
      stdio: ["ignore", "pipe", "pipe"],
    });
    let out = "";
    let timedOut = false;
    const maxBytes = options.maxBytes ?? 256 * 1024;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill();
      reject(new Error("timeout"));
    }, options.timeoutMs ?? 2500);
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", (chunk) => {
      if (out.length < maxBytes) out += chunk;
    });
    if (child.stderr) {
      child.stderr.resume();
    }
    child.on("error", (err) => {
      clearTimeout(timer);
      reject(err);
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      if (timedOut) return;
      if (code === 0) resolve(out);
      else reject(new Error(`${cmd} exited with ${code}`));
    });
  });
}

function lookPathWindows(candidates) {
  const pathEnv = process.env.PATH || process.env.Path || "";
  const dirs = pathEnv
    .split(path.delimiter)
    .map((entry) => entry.trim().replace(/^"+|"+$/g, ""))
    .filter(Boolean);
  for (const name of candidates) {
    for (const dir of dirs) {
      const full = path.join(dir, name);
      try {
        if (fs.statSync(full).isFile()) return full;
      } catch {
        // Missing or inaccessible entry.
      }
    }
  }
  return null;
}

function findGHCLI() {
  return lookPathWindows(["gh.exe", "gh.cmd", "gh"]);
}

const CMD_META_RE = /["\r\n&|^%!<>]/;

async function readGHToken() {
  const ghBin = findGHCLI();
  if (!ghBin) return "";
  const cleanEnv = { ...process.env, GH_PROMPT_DISABLED: "1" };
  for (const key of Object.keys(cleanEnv)) {
    if (["GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_DEBUG"].includes(key.toUpperCase())) {
      delete cleanEnv[key];
    }
  }
  try {
    const isBatch = ghBin.toLowerCase().endsWith(".cmd") || ghBin.toLowerCase().endsWith(".bat");
    const out = isBatch
      ? await execCapture("cmd.exe", ["/d", "/s", "/c", `""${ghBin}" auth token --hostname github.com"`], {
          env: cleanEnv,
          timeoutMs: 2000,
          maxBytes: 4096,
          windowsVerbatimArguments: true,
        })
      : await execCapture(ghBin, ["auth", "token", "--hostname", "github.com"], {
          env: cleanEnv,
          timeoutMs: 2000,
          maxBytes: 4096,
        });
    return out.trim();
  } catch {
    return "";
  }
}

function launchDetached(exe, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(exe, args, {
      cwd: opts.cwd,
      detached: true,
      stdio: "ignore",
      windowsHide: Boolean(opts.windowsHide),
      windowsVerbatimArguments: Boolean(opts.windowsVerbatimArguments),
    });
    child.once("error", (err) => reject(err));
    child.once("spawn", () => {
      child.unref();
      resolve();
    });
  });
}

async function openLocalTargetWindows(target, rawPath, preferredEditor, preferredTerminal) {
  const targetDir = winPath(rawPath);
  if (!fs.existsSync(targetDir) || !fs.statSync(targetDir).isDirectory()) {
    throw new Error("本地仓库目录不存在或无法访问");
  }
  if (target === "folder") {
    await launchDetached("explorer.exe", [targetDir]);
    return;
  }
  if (target === "terminal") {
    const pref = (preferredTerminal || "auto").toLowerCase();
    const tryWT = async () => {
      const wt = lookPathWindows(["wt.exe"]);
      if (!wt) return false;
      // Windows Terminal treats unescaped ';' as a command separator.
      const safeWtDir = targetDir.replaceAll(";", "\\;");
      await launchDetached(wt, ["-d", safeWtDir]);
      return true;
    };
    const tryPwsh = async () => {
      const pwsh = lookPathWindows(["pwsh.exe"]);
      if (!pwsh) return false;
      await launchDetached(pwsh, ["-NoExit"], { cwd: targetDir });
      return true;
    };
    if (pref === "wt") {
      if (!(await tryWT())) throw new Error("未找到 Windows Terminal (wt.exe)，请确认已安装或切换为自动探测");
      return;
    }
    if (pref === "pwsh") {
      if (!(await tryPwsh())) throw new Error("未找到 PowerShell 7 (pwsh.exe)，请确认已安装或切换为自动探测");
      return;
    }
    if (pref === "powershell") {
      await launchDetached("powershell.exe", ["-NoExit"], { cwd: targetDir });
      return;
    }
    if (pref === "cmd") {
      await launchDetached("cmd.exe", ["/K"], { cwd: targetDir });
      return;
    }
    if (await tryWT()) return;
    if (await tryPwsh()) return;
    await launchDetached("powershell.exe", ["-NoExit"], { cwd: targetDir });
    return;
  }
  if (target === "editor") {
    const pref = (preferredEditor || "auto").toLowerCase();
    const toolMap = {
      code: { label: "VS Code", bins: ["code.exe", "code.cmd", "code"] },
      cursor: { label: "Cursor", bins: ["cursor.exe", "cursor.cmd", "cursor"] },
      windsurf: { label: "Windsurf", bins: ["windsurf.exe", "windsurf.cmd", "windsurf"] },
      antigravity: { label: "Antigravity", bins: ["antigravity.exe", "antigravity.cmd", "antigravity"] },
      trae: { label: "Trae", bins: ["trae.exe", "trae.cmd", "trae"] },
    };
    const order = pref !== "auto" && toolMap[pref] ? [pref] : ["code", "cursor", "windsurf", "antigravity", "trae"];
    for (const key of order) {
      const spec = toolMap[key];
      const bin = lookPathWindows(spec.bins);
      if (!bin) continue;
      if (bin.toLowerCase().endsWith(".cmd") || bin.toLowerCase().endsWith(".bat")) {
        if (CMD_META_RE.test(bin) || CMD_META_RE.test(targetDir)) {
          throw new Error("目标路径包含批处理命令元字符（如 & | ^ % ! \"），请先改用原生 .exe 编辑器或调整目录名");
        }
        await launchDetached("cmd.exe", ["/d", "/s", "/c", `""${bin}" "${targetDir}""`], {
          windowsHide: true,
          windowsVerbatimArguments: true,
        });
      } else {
        await launchDetached(bin, [targetDir], { windowsHide: true });
      }
      return;
    }
    if (pref !== "auto" && toolMap[pref]) {
      throw new Error(`未找到已选择的编辑器 ${toolMap[pref].label}，请确认其命令行工具在 PATH 中或改回自动探测`);
    }
    throw new Error("未找到 VS Code、Cursor、Windsurf、Antigravity 或 Trae 命令行工具，请先安装并加入 PATH");
  }
  throw new Error("不支持的打开方式");
}

// ---------------------------------------------------------------------------
// Workspace Lock (Cooperating PID/Exclusive File Lock)
// ---------------------------------------------------------------------------

const heldLocks = new Map();

function isPidAlive(pid) {
  if (!Number.isSafeInteger(pid) || pid <= 0) return false;
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    return err?.code === "EPERM";
  }
}

function tryAcquireStartupLock() {
  if (startupLockFd !== null) return true;
  const createLock = () => {
    const fd = fs.openSync(STARTUP_LOCK_FILE, "wx");
    fs.writeFileSync(fd, JSON.stringify({ pid: process.pid, startedAt: new Date().toISOString() }), "utf8");
    startupLockFd = fd;
    return true;
  };
  try {
    return createLock();
  } catch (err) {
    if (err?.code !== "EEXIST") return true;
    try {
      const raw = JSON.parse(fs.readFileSync(STARTUP_LOCK_FILE, "utf8"));
      if (raw && isPidAlive(raw.pid) && raw.pid !== process.pid) {
        return false;
      }
    } catch {
      // Corrupt or empty lock file -> treat as stale.
    }
    try {
      fs.rmSync(STARTUP_LOCK_FILE, { force: true });
      return createLock();
    } catch {
      return false;
    }
  }
}

function releaseStartupLock() {
  if (startupLockFd !== null) {
    const fd = startupLockFd;
    startupLockFd = null;
    try {
      fs.closeSync(fd);
    } catch {
      // Ignore.
    }
    try {
      fs.rmSync(STARTUP_LOCK_FILE, { force: true });
    } catch {
      // Ignore.
    }
  }
}

async function acquireWorkspaceLock(dir) {
  const targetDir = winPath(dir);
  const lockPath = path.join(targetDir, ".vibedeck.desktop.lock");
  if (heldLocks.has(lockPath)) return true;

  const tryCreate = () => {
    const fd = fs.openSync(lockPath, "wx");
    fs.writeFileSync(fd, JSON.stringify({ pid: process.pid, startedAt: new Date().toISOString() }), "utf8");
    heldLocks.set(lockPath, fd);
    return true;
  };

  try {
    return tryCreate();
  } catch (err) {
    if (err?.code !== "EEXIST") throw err;
    let liveOther = false;
    try {
      const raw = JSON.parse(fs.readFileSync(lockPath, "utf8"));
      if (raw && isPidAlive(raw.pid) && raw.pid !== process.pid) {
        liveOther = true;
      }
    } catch {
      // Truncated or corrupt lock file from abrupt termination -> self-heal.
      liveOther = false;
    }
    if (liveOther) return false;
    try {
      fs.rmSync(lockPath, { force: true });
      return tryCreate();
    } catch {
      return false;
    }
  }
}

async function releaseWorkspaceLock(dir) {
  const lockPath = path.join(winPath(dir), ".vibedeck.desktop.lock");
  const fd = heldLocks.get(lockPath);
  if (fd !== undefined) {
    heldLocks.delete(lockPath);
    try {
      fs.closeSync(fd);
    } catch {
      // Ignore.
    }
    try {
      fs.rmSync(lockPath, { force: true });
    } catch {
      // Ignore.
    }
  }
}

function cleanupAllLocks() {
  releaseStartupLock();
  for (const [lockPath, fd] of heldLocks.entries()) {
    try {
      fs.closeSync(fd);
    } catch {
      // Ignore.
    }
    try {
      fs.rmSync(lockPath, { force: true });
    } catch {
      // Ignore.
    }
  }
  heldLocks.clear();
  try {
    if (fs.existsSync(INSTANCE_FILE)) {
      const info = JSON.parse(fs.readFileSync(INSTANCE_FILE, "utf8"));
      if (info?.pid === process.pid) fs.rmSync(INSTANCE_FILE, { force: true });
    }
  } catch {
    // Ignore.
  }
}

// ---------------------------------------------------------------------------
// SSE Event Hub & Go WASM Runtime
// ---------------------------------------------------------------------------

const sseClients = new Set();
let closeGraceTimer = null;

function broadcastEvent(name, data) {
  const payload = `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;
  for (const res of sseClients) {
    try {
      res.write(payload);
    } catch {
      sseClients.delete(res);
    }
  }
}

function discoverLocalSearchRoots() {
  const roots = [];
  const seen = new Set();
  const addIfDir = (candidate) => {
    if (!candidate) return;
    const normalized = winPath(candidate);
    const key = normalized.toLowerCase();
    if (seen.has(key)) return;
    try {
      if (fs.statSync(normalized).isDirectory()) {
        seen.add(key);
        roots.push(slashPath(normalized));
      }
    } catch {
      // Missing or inaccessible directory.
    }
  };

  // 1. Prioritize parent folder of the VibeDeck repo/workspace itself.
  addIfDir(path.dirname(REPO_ROOT));

  // 2. Common user home code & document folders.
  const home = os.homedir();
  if (home) {
    for (const rel of [
      "Projects",
      "Code",
      "Dev",
      "workspace",
      "Workspace",
      "repos",
      "GitHub",
      path.join("source", "repos"),
      "Documents",
      "Desktop",
    ]) {
      addIfDir(path.join(home, rel));
    }
  }

  // 3. Common top-level code roots on mounted Windows drives.
  if (process.platform === "win32") {
    for (const drive of ["C:", "D:", "E:", "F:", "G:", "H:"]) {
      try {
        if (!fs.existsSync(`${drive}\\`)) continue;
      } catch {
        continue;
      }
      for (const name of ["git-space", "Projects", "Code", "Dev", "workspace", "Workspace", "repos", "GitHub", "src", "work", "Documents"]) {
        addIfDir(path.join(`${drive}\\`, name));
      }
    }
  }
  return roots;
}

const MAX_AI_RULE_BYTES = 128 * 1024;
const ROOT_AI_RULE_PATHS = [
  "CLAUDE.md", "AGENTS.md", ".cursorrules", ".windsurfrules", ".github/copilot-instructions.md", "GEMINI.md",
];
const AI_RULE_DIRECTORIES = [".cursor/rules", ".agents/rules"];

async function readLocalAIRules(dir, firstOnly) {
  const rules = [];
  const files = fs.promises;
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
  let root;
  try {
    root = await files.realpath(winPath(dir));
  } catch {
    return JSON.stringify(rules);
  }

  // Require each candidate to resolve to its original path under the real root.
  const isDirectPath = async (candidate) => path.relative(candidate, await files.realpath(candidate)) === "";
  async function readRule(relative) {
    const candidate = path.join(root, relative);
    let file;
    try {
      const info = await files.lstat(candidate, { bigint: true });
      if (!info.isFile() || !(await isDirectPath(candidate))) return false;
      const { O_RDONLY, O_NOFOLLOW = 0, O_NONBLOCK = 0 } = fs.constants;
      file = await files.open(candidate, O_RDONLY | O_NOFOLLOW | O_NONBLOCK);
      const opened = await file.stat({ bigint: true });
      if (!opened.isFile() || info.ino !== opened.ino || info.dev !== opened.dev || !(await isDirectPath(candidate))) {
        return false;
      }
      const buffer = Buffer.alloc(MAX_AI_RULE_BYTES + 4);
      let size = 0;
      while (size < buffer.length) {
        const { bytesRead } = await file.read(buffer, size, buffer.length - size, size);
        if (bytesRead === 0) break;
        size += bytesRead;
      }
      let end = Math.min(size, MAX_AI_RULE_BYTES);
      while (end < size && end > 0 && (buffer[end] & 0xc0) === 0x80) end--;
      if (end < MAX_AI_RULE_BYTES && end < size) {
        const marker = buffer[end];
        const width = marker < 0x80 ? 1 : marker < 0xe0 ? 2 : marker < 0xf0 ? 3 : 4;
        if (end + width <= MAX_AI_RULE_BYTES || end + width > size) return false;
        decoder.decode(buffer.subarray(end, end + width));
      }
      const content = decoder.decode(buffer.subarray(0, end));
      if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(content)) return false;
      rules.push({ path: relative, name: path.posix.basename(relative), source: "local", content, truncated: size > MAX_AI_RULE_BYTES });
      return true;
    } catch {
      return false;
    } finally {
      if (file) await file.close().catch(() => {});
    }
  }

  for (const relative of ROOT_AI_RULE_PATHS) {
    if (await readRule(relative) && firstOnly) return JSON.stringify(rules);
  }
  for (const relative of AI_RULE_DIRECTORIES) {
    const candidate = path.join(root, relative);
    let entries;
    try {
      if (!(await isDirectPath(candidate))) continue;
      entries = await files.readdir(candidate, { withFileTypes: true });
    } catch {
      continue;
    }
    const names = entries.filter((entry) => entry.isFile() && !/[/\\:]/.test(entry.name) &&
        [".md", ".mdc"].includes(path.posix.extname(entry.name)))
      .map((entry) => entry.name).sort((a, b) => Buffer.compare(Buffer.from(a), Buffer.from(b)));
    let found = 0;
    for (const name of names) {
      if (await readRule(`${relative}/${name}`)) {
        if (firstOnly) return JSON.stringify(rules);
        if (++found === 5) break;
      }
    }
  }
  return JSON.stringify(rules);
}

async function startWasmBackend() {
  const wasmPath = path.join(HOST_STAGE, "backend.wasm");
  const wasmExecPath = path.join(HOST_STAGE, "wasm_exec.cjs");
  if (!fs.existsSync(wasmPath) || !fs.existsSync(wasmExecPath)) {
    throw new Error(`Missing WASM host files in ${HOST_STAGE}. Run scripts/create-desktop-shortcut.ps1 first.`);
  }
  globalThis.fs = createWasmFS(fs);
  globalThis.crypto ??= webcrypto;

  let signalReady;
  let ready = false;
  const readyPromise = new Promise((resolve) => {
    signalReady = resolve;
  });

  globalThis.vibedeckDesktop = Object.freeze({
    workspace: slashPath(WORKSPACE_DIR),
    smoke: false,
    liveDesktop: true,
    supportsTray: true,
    ready() {
      if (ready || typeof globalThis.vibedeckCall !== "function") return;
      ready = true;
      signalReady(globalThis.vibedeckCall);
    },
    setCloseAction(action) {
      if (action === "ask" || action === "tray" || action === "exit") {
        currentCloseAction = action;
        sendTrayCommand({ cmd: "close-action", action });
      }
    },
    sendProgress(json) {
      const parsed = progressFromJSON(json);
      if (parsed) {
        broadcastEvent("sync:progress", parsed);
      } else {
        try {
          broadcastEvent("sync:progress", JSON.parse(json));
        } catch {
          // Ignore malformed progress.
        }
      }
    },
    sendUpdateStatus(json) {
      try {
        broadcastEvent("update:status", JSON.parse(json));
      } catch {
        // Ignore malformed update events.
      }
    },
    request: (url, method, headersJSON, signal, maxBytes) =>
      requestGitHub(false, url, method, headersJSON, signal, maxBytes),
    readToken: () => dpapiReadSecret("github-token"),
    saveToken: (val) => dpapiWriteSecret("github-token", val),
    deleteToken: () => dpapiDeleteSecret("github-token"),
    readTokenSlot: (slot) => dpapiReadSecret(slot),
    saveTokenSlot: (slot, val) => dpapiWriteSecret(slot, val),
    deleteTokenSlot: (slot) => dpapiDeleteSecret(slot),
    hasGHCLI: () => Boolean(findGHCLI()),
    readGHToken: () => readGHToken(),
    acquireLock: (dir) => acquireWorkspaceLock(dir),
    releaseLock: (dir) => releaseWorkspaceLock(dir),
    openExternal: async (rawURL) => {
      const valid = externalURL(rawURL);
      if (!valid) throw new Error("只支持有效的 HTTP(S) 网页链接。");
      await launchDetached("explorer.exe", [valid.href]);
    },
    exportPath: (name) => saveExportDialog(name),
    importPath: () => openImportDialog(),
    pickDirectory: (title) => pickDirectoryDialog(title),
    discoverRoots: () => discoverLocalSearchRoots(),
    readLocalAIRules,
    gitStatus: (dir) =>
      execCapture(
        "git",
        ["-C", winPath(dir), "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "status", "--porcelain=v2", "--branch"],
        { env: { ...process.env, GIT_TERMINAL_PROMPT: "0" }, timeoutMs: 2500 },
      ),
    gitOrigin: async (dir) => {
      try {
        const out = await execCapture("git", ["-C", winPath(dir), "config", "--get", "remote.origin.url"], {
          env: { ...process.env, GIT_TERMINAL_PROMPT: "0" },
          timeoutMs: 1500,
        });
        return out.trim();
      } catch {
        return "";
      }
    },
    openLocalTarget: (target, dir, editor, terminal) =>
      openLocalTargetWindows(target, dir, editor, terminal),
  });

  require(wasmExecPath);
  const go = new globalThis.Go();
  const { instance } = await WebAssembly.instantiate(await fs.promises.readFile(wasmPath), go.importObject);
  const runPromise = Promise.resolve()
    .then(() => go.run(instance))
    .then(() => {
      throw new Error("Go WASM backend exited unexpectedly");
    });
  let timeoutId;
  const timeoutPromise = new Promise((_, reject) => {
    timeoutId = setTimeout(() => reject(new Error("Go WASM startup timed out")), 15_000);
  });
  try {
    const call = await Promise.race([readyPromise, runPromise, timeoutPromise]);
    return call;
  } finally {
    clearTimeout(timeoutId);
  }
}

// ---------------------------------------------------------------------------
// Localhost HTTP + RPC + SSE Server
// ---------------------------------------------------------------------------

const SESSION_TOKEN = randomBytes(32).toString("hex");
const PING_TOKEN = randomBytes(16).toString("hex");

const DESKTOP_CSP = [
  "default-src 'none'",
  "script-src 'self'",
  "style-src 'self'",
  "style-src-attr 'unsafe-inline'",
  "img-src 'self' data: blob: https://avatars.githubusercontent.com https://raw.githubusercontent.com https://github.com https://user-images.githubusercontent.com https://private-user-images.githubusercontent.com",
  "font-src 'self'",
  "connect-src 'self' https://raw.githubusercontent.com https://user-images.githubusercontent.com https://avatars.githubusercontent.com",
  "manifest-src 'self'",
  "frame-src 'none'",
  "worker-src 'none'",
  "object-src 'none'",
  "base-uri 'none'",
  "form-action 'none'",
  "frame-ancestors 'none'",
].join("; ");

const BRIDGE_SCRIPT = `(() => {
  const TOKEN = ${JSON.stringify(SESSION_TOKEN)};
  const listeners = new Map();
  const es = new EventSource("/api/events?token=" + encodeURIComponent(TOKEN));
  function dispatch(name, data) {
    const set = listeners.get(name);
    if (!set) return;
    for (const fn of Array.from(set)) {
      try { fn(data); } catch {}
    }
  }
  for (const name of ["sync:progress", "update:status", "tray:unavailable", "desktop:exit-requested", "desktop:close-action-changed"]) {
    es.addEventListener(name, (ev) => {
      try { dispatch(name, JSON.parse(ev.data)); } catch {}
    });
  }
  async function invoke(method, args) {
    const res = await fetch("/api/rpc", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-VibeDeck-Token": TOKEN },
      body: JSON.stringify({ method, args }),
    });
    const text = await res.text();
    let payload = null;
    try { payload = JSON.parse(text); } catch {}
    if (!res.ok) {
      throw new Error((payload && payload.error) || text || ("HTTP " + res.status));
    }
    return payload ? payload.result : null;
  }
  const hasWebViewHost = Boolean(window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function");
  if (hasWebViewHost) {
    document.documentElement.classList.add("is-frameless-host");
  }
  globalThis.__vibedeckSetMaximized = (isMax) => {
    const maximized = Boolean(isMax);
    document.documentElement.classList.toggle("is-maximized", maximized);
    const btn = document.getElementById("win-maximize-btn");
    if (btn) {
      const label = maximized ? "还原窗口" : "最大化";
      btn.title = label;
      btn.setAttribute("aria-label", label);
    }
  };
  globalThis.mygo = {
    call: (method, ...args) => invoke(method, args),
    callWith: (method, args = []) => invoke(method, args),
    windowControl(cmd) {
      if (hasWebViewHost) {
        try { window.chrome.webview.postMessage("win:" + String(cmd)); } catch {}
      }
    },
    notifyTheme(theme) {
      void fetch("/api/theme", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-VibeDeck-Token": TOKEN },
        body: JSON.stringify({ theme }),
        keepalive: true,
      }).catch(() => {});
    },
    on(name, fn) {
      let set = listeners.get(name);
      if (!set) { set = new Set(); listeners.set(name, set); }
      set.add(fn);
      return () => { set.delete(fn); };
    },
    once(name, fn) {
      const off = this.on(name, (data) => { off(); fn(data); });
      return off;
    },
  };
  if (hasWebViewHost) {
    try { window.chrome.webview.postMessage("win:sync-state"); } catch {}
  }
})();
`;

function handleAllWindowsClosed() {
  if (keepAlive || noBrowser || shuttingDown) return;
  if (sseClients.size > 0) return;

  if (currentCloseAction === "tray" && trayProc) {
    logLine("Window closed -> minimizing to system tray");
    sendTrayCommand({ cmd: "balloon" });
    return;
  }
  if (currentCloseAction === "ask" && trayProc) {
    logLine("Window closed -> prompting user for close choice");
    sendTrayCommand({ cmd: "prompt-close" });
    return;
  }
  gracefulShutdown("close action = exit");
}

function isAllowedHostHeader(hostHeader) {
  if (!boundPort || typeof hostHeader !== "string") return false;
  return hostHeader === `127.0.0.1:${boundPort}` || hostHeader === `localhost:${boundPort}`;
}

function isAllowedOriginHeader(originHeader) {
  if (originHeader === undefined) return true;
  if (!boundPort || typeof originHeader !== "string") return false;
  return originHeader === `http://127.0.0.1:${boundPort}` || originHeader === `http://localhost:${boundPort}`;
}

async function listenWithPreferredPort(server, preferredPort) {
  const listenOn = (port) =>
    new Promise((resolve, reject) => {
      const onError = (err) => {
        server.off("listening", onListening);
        reject(err);
      };
      const onListening = () => {
        server.off("error", onError);
        resolve();
      };
      server.once("error", onError);
      server.once("listening", onListening);
      server.listen(port, "127.0.0.1");
    });
  if (preferredPort > 0) {
    try {
      await listenOn(preferredPort);
      return;
    } catch (err) {
      if (err?.code !== "EADDRINUSE" && err?.code !== "EACCES") throw err;
    }
  }
  await listenOn(0);
}

async function main() {
  if (!noBrowser) {
    for (let attempt = 0; attempt < 8; attempt++) {
      if (await tryReuseExistingInstance()) {
        process.exit(0);
      }
      if (tryAcquireStartupLock()) {
        break;
      }
      await new Promise((r) => setTimeout(r, 250));
    }
    if (await tryReuseExistingInstance()) {
      releaseStartupLock();
      process.exit(0);
    }
  }

  logLine(`Starting VibeDeck signed desktop host (workspace=${WORKSPACE_DIR}, closeAction=${currentCloseAction})`);
  const wasmCall = await startWasmBackend();
  wasmCallRef = wasmCall;

  // Sync persisted closeAction from live snapshot. On a real desktop launch
  // where the user has never set a close preference yet, default to "ask" and
  // persist it so Settings UI, tray menu, and window close stay 100% aligned.
  try {
    const explicitBeforeBoot = readExplicitCloseAction();
    const snap = JSON.parse(await wasmCall("Service.GetSnapshot", "[]"));
    if (!noBrowser && !explicitBeforeBoot && !snap?.readOnlyReason && snap?.settings?.canCloseToTray) {
      await wasmCall("Service.SetCloseAction", JSON.stringify(["ask"]));
      currentCloseAction = "ask";
    } else {
      const saved = snap?.settings?.closeAction;
      if (saved === "tray" || saved === "ask" || saved === "exit") {
        currentCloseAction = saved;
      } else if (snap?.settings?.closeToTray) {
        currentCloseAction = "tray";
      } else {
        currentCloseAction = "exit";
      }
    }
  } catch {
    // Non-critical.
  }

  const rawIndexHTML = await fs.promises.readFile(path.join(DIST_DIR, "index.html"), "utf8");
  const patchedIndexHTML = rawIndexHTML.replace(
    "<head>",
    `<head>\n    <script src="/vibedeck-host-bridge.js"></script>`,
  );

  const server = http.createServer(async (req, res) => {
    try {
      if (!isAllowedHostHeader(req.headers.host)) {
        res.writeHead(403, { "Content-Type": "text/plain; charset=utf-8" });
        res.end("Forbidden host");
        return;
      }

      const reqUrl = new URL(req.url || "/", "http://127.0.0.1");
      const pathname = reqUrl.pathname;

      if (pathname === "/api/ping" && req.method === "GET") {
        if (req.headers["x-vibedeck-ping"] === PING_TOKEN) {
          res.writeHead(200, { "Content-Type": "text/plain" });
          res.end("ok");
        } else {
          res.writeHead(403);
          res.end();
        }
        return;
      }

      if (pathname === "/api/show" && req.method === "POST") {
        if (req.headers["x-vibedeck-ping"] === PING_TOKEN) {
          res.writeHead(200, { "Content-Type": "text/plain" });
          res.end("ok");
          showOrReopenWindow();
        } else {
          res.writeHead(403);
          res.end();
        }
        return;
      }

      if (pathname === "/api/theme" && req.method === "POST") {
        if (req.headers["x-vibedeck-token"] !== SESSION_TOKEN || !isAllowedOriginHeader(req.headers.origin)) {
          res.writeHead(403);
          res.end();
          return;
        }
        const chunks = [];
        let size = 0;
        for await (const chunk of req) {
          size += chunk.length;
          if (size > 1024) {
            res.writeHead(413, { Connection: "close" });
            res.end();
            req.destroy();
            return;
          }
          chunks.push(chunk);
        }
        try {
          const parsed = JSON.parse(Buffer.concat(chunks).toString("utf8"));
          if (parsed?.theme === "dark" || parsed?.theme === "light") {
            currentTheme = parsed.theme;
            writePersistedTheme(currentTheme);
            sendTrayCommand({ cmd: "theme", theme: currentTheme });
          }
        } catch {
          // Ignore invalid JSON.
        }
        res.writeHead(204);
        res.end();
        return;
      }

      if (pathname === "/api/events" && req.method === "GET") {
        if (reqUrl.searchParams.get("token") !== SESSION_TOKEN || !isAllowedOriginHeader(req.headers.origin)) {
          res.writeHead(403);
          res.end();
          return;
        }
        if (closeGraceTimer) {
          clearTimeout(closeGraceTimer);
          closeGraceTimer = null;
        }
        res.writeHead(200, {
          "Content-Type": "text/event-stream",
          "Cache-Control": "no-store",
          Connection: "keep-alive",
        });
        res.write(": connected\n\n");
        sseClients.add(res);
        setTimeout(() => sendTrayCommand({ cmd: "sync-caption" }), 250).unref();
        req.on("close", () => {
          sseClients.delete(res);
          if (shuttingDown) return;
          if (sseClients.size === 0 && pendingExit) {
            const pending = clearPendingExit();
            if (pending) {
              sendTrayCommand({ cmd: "close-window" });
              gracefulShutdown(`${pending.reason} (window closed)`);
            }
            return;
          }
          if (sseClients.size === 0 && !keepAlive && !noBrowser && !webviewHostActive) {
            if (closeGraceTimer) clearTimeout(closeGraceTimer);
            closeGraceTimer = setTimeout(() => {
              closeGraceTimer = null;
              handleAllWindowsClosed();
            }, 1400);
          }
        });
        return;
      }

      if (pathname === "/api/rpc" && req.method === "POST") {
        if (req.headers["x-vibedeck-token"] !== SESSION_TOKEN || !isAllowedOriginHeader(req.headers.origin)) {
          res.writeHead(403, { "Content-Type": "application/json; charset=utf-8" });
          res.end(JSON.stringify({ error: "unauthorized" }));
          return;
        }
        const chunks = [];
        let size = 0;
        for await (const chunk of req) {
          size += chunk.length;
          if (size > 2 * 1024 * 1024) {
            res.writeHead(413, { "Content-Type": "application/json; charset=utf-8", Connection: "close" });
            res.end(JSON.stringify({ error: "payload too large" }));
            req.destroy();
            return;
          }
          chunks.push(chunk);
        }
        let body;
        try {
          body = JSON.parse(Buffer.concat(chunks).toString("utf8"));
        } catch {
          res.writeHead(400, { "Content-Type": "application/json; charset=utf-8" });
          res.end(JSON.stringify({ error: "invalid JSON body" }));
          return;
        }
        const method = typeof body?.method === "string" ? body.method : "";
        const args = Array.isArray(body?.args) ? body.args : [];
        if (!method.startsWith("Service.")) {
          res.writeHead(400, { "Content-Type": "application/json; charset=utf-8" });
          res.end(JSON.stringify({ error: "invalid method" }));
          return;
        }
        if (method === "Service.EnableExitGuard") {
          if (args.length !== 0) {
            res.writeHead(400, {
              "Content-Type": "application/json; charset=utf-8",
              "Cache-Control": "no-store",
            });
            res.end(JSON.stringify({ error: "invalid arguments for Service.EnableExitGuard" }));
            return;
          }
          try {
            await wasmCall(method, JSON.stringify(args));
          } catch (err) {
            res.writeHead(400, {
              "Content-Type": "application/json; charset=utf-8",
              "Cache-Control": "no-store",
            });
            res.end(JSON.stringify({ error: err?.message || String(err) }));
            return;
          }
          exitGuardEnabled = true;
          res.writeHead(200, {
            "Content-Type": "application/json; charset=utf-8",
            "Cache-Control": "no-store",
          });
          res.end('{"result":true}');
          return;
        }
        if (method === "Service.ResolveExit") {
          const reqId = args[0];
          const allow = args[1];
          if (args.length !== 2 || !Number.isSafeInteger(reqId) || reqId <= 0 || typeof allow !== "boolean") {
            res.writeHead(400, {
              "Content-Type": "application/json; charset=utf-8",
              "Cache-Control": "no-store",
            });
            res.end(JSON.stringify({ error: "invalid arguments for Service.ResolveExit" }));
            return;
          }
          try {
            await wasmCall(method, JSON.stringify(args));
          } catch (err) {
            res.writeHead(400, {
              "Content-Type": "application/json; charset=utf-8",
              "Cache-Control": "no-store",
            });
            res.end(JSON.stringify({ error: err?.message || String(err) }));
            return;
          }
          if (!pendingExit || pendingExit.id !== reqId) {
            res.writeHead(200, {
              "Content-Type": "application/json; charset=utf-8",
              "Cache-Control": "no-store",
            });
            res.end('{"result":false}');
            return;
          }
          const resolved = clearPendingExit();
          res.writeHead(200, {
            "Content-Type": "application/json; charset=utf-8",
            "Cache-Control": "no-store",
          });
          if (allow) {
            let triggered = false;
            const finishExit = () => {
              if (triggered) return;
              triggered = true;
              setImmediate(() => {
                sendTrayCommand({ cmd: "close-window" });
                gracefulShutdown(resolved.reason);
              });
            };
            res.once("close", finishExit);
            res.end('{"result":true}', finishExit);
          } else {
            res.end('{"result":true}');
            logLine(`Exit request #${reqId} cancelled by renderer (${resolved.reason})`);
          }
          return;
        }
        try {
          const replyJSON = await wasmCall(method, JSON.stringify(args));
          res.writeHead(200, {
            "Content-Type": "application/json; charset=utf-8",
            "Cache-Control": "no-store",
          });
          res.end(`{"result":${replyJSON}}`);
        } catch (err) {
          res.writeHead(400, {
            "Content-Type": "application/json; charset=utf-8",
            "Cache-Control": "no-store",
          });
          res.end(JSON.stringify({ error: err?.message || String(err) }));
        }
        return;
      }

      if (req.method !== "GET") {
        res.writeHead(405);
        res.end();
        return;
      }

      if (pathname === "/vibedeck-host-bridge.js") {
        const fetchSite = req.headers["sec-fetch-site"];
        const hasPingAuth = req.headers["x-vibedeck-ping"] === PING_TOKEN;
        if (fetchSite !== "same-origin" && !hasPingAuth) {
          res.writeHead(403);
          res.end();
          return;
        }
        res.writeHead(200, {
          "Content-Type": "text/javascript; charset=utf-8",
          "Cache-Control": "no-store",
          "X-Content-Type-Options": "nosniff",
        });
        res.end(BRIDGE_SCRIPT);
        return;
      }

      if (pathname === "/manifest.webmanifest") {
        const manifestPath = path.join(DIST_DIR, "manifest.webmanifest");
        let manifest;
        try {
          manifest = await fs.promises.readFile(manifestPath, "utf8");
        } catch (err) {
          if (err?.code === "ENOENT") {
            res.writeHead(404);
            res.end();
            return;
          }
          throw err;
        }
        res.writeHead(200, {
          "Content-Type": "application/manifest+json; charset=utf-8",
          "Cache-Control": "no-store",
        });
        res.end(manifest);
        return;
      }

      if (pathname === "/" || pathname === "/index.html") {
        res.writeHead(200, {
          "Content-Type": "text/html; charset=utf-8",
          "Content-Security-Policy": DESKTOP_CSP,
          "X-Content-Type-Options": "nosniff",
          "Referrer-Policy": "no-referrer",
          "Cache-Control": "no-store",
        });
        res.end(patchedIndexHTML);
        return;
      }

      const rel = pathname.replace(/^\/+/, "");
      const asset = assetForURL(`vibedeck://app/${rel}`);
      if (!asset) {
        res.writeHead(404);
        res.end();
        return;
      }
      const fullPath = path.join(DIST_DIR, asset.relative);
      let data;
      try {
        data = await fs.promises.readFile(fullPath);
      } catch (err) {
        if (err?.code === "ENOENT") {
          res.writeHead(404);
          res.end();
          return;
        }
        throw err;
      }
      res.writeHead(200, {
        "Content-Type": asset.type,
        "Content-Security-Policy": DESKTOP_CSP,
        "X-Content-Type-Options": "nosniff",
        "Cache-Control": "no-store",
      });
      res.end(data);
    } catch (err) {
      logLine(`HTTP error: ${err?.stack || err}`);
      if (!res.headersSent) {
        res.writeHead(500, { "Content-Type": "text/plain; charset=utf-8" });
      }
      res.end("Internal Error");
    }
  });
  httpServerRef = server;

  await listenWithPreferredPort(server, noBrowser ? 0 : preferredWorkspacePort(WORKSPACE_DIR));

  boundPort = server.address().port;
  appUrl = `http://127.0.0.1:${boundPort}/`;
  fs.writeFileSync(
    INSTANCE_FILE,
    JSON.stringify({ pid: process.pid, port: boundPort, pingToken: PING_TOKEN, startedAt: new Date().toISOString() }),
    "utf8",
  );
  releaseStartupLock();
  logLine(`VibeDeck desktop host listening on ${appUrl}`);

  if (noBrowser) {
    console.log(JSON.stringify({ ready: true, url: appUrl, port: boundPort, workspace: WORKSPACE_DIR, closeAction: currentCloseAction }));
  } else {
    if (!startTrayHelper(appUrl)) {
      openAppWindow(appUrl);
    }
  }

  for (const sig of ["SIGINT", "SIGTERM"]) {
    process.on(sig, () => gracefulShutdown(sig));
  }
  process.on("exit", () => {
    sendTrayCommand({ cmd: "exit" });
    cleanupAllLocks();
  });
}

main().catch((err) => {
  logLine(`Fatal startup error: ${err?.stack || err}`);
  sendTrayCommand({ cmd: "exit" });
  cleanupAllLocks();
  console.error(err);
  process.exit(1);
});
