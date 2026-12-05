'use strict';

const APP_SCHEME = 'vibedeck';
const APP_ORIGIN = `${APP_SCHEME}://app`;
const APP_URL = `${APP_ORIGIN}/index.html`;
const IPC_INVOKE = 'vibedeck:invoke';
const IPC_PROGRESS = 'vibedeck:progress';
const IPC_ENABLE_EXIT_GUARD = 'vibedeck:enable-exit-guard';
const IPC_RESOLVE_EXIT = 'vibedeck:resolve-exit';
const IPC_EXIT_REQUEST = 'vibedeck:exit-request';
const CSP = [
  "default-src 'none'", "script-src 'self'", "style-src 'self'", "style-src-attr 'unsafe-inline'",
  "img-src 'self' data:", "font-src 'self'", "connect-src 'none'", "frame-src 'none'",
  "worker-src 'none'", "object-src 'none'", "base-uri 'none'", "form-action 'none'",
  "frame-ancestors 'none'",
].join('; ');

const TYPE = Object.freeze({
  '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8', '.svg': 'image/svg+xml', '.png': 'image/png',
  '.webp': 'image/webp', '.woff2': 'font/woff2', '.ico': 'image/x-icon',
});

// Match the literal URL before handing any pathname to the filesystem. No URL
// decoding, query handling, path fallback or loose extension testing is needed.
function assetForURL(raw) {
  if (raw === `${APP_ORIGIN}/` || raw === APP_URL) {
    return { relative: 'index.html', type: TYPE['.html'] };
  }
  if (typeof raw !== 'string' || !raw.startsWith(`${APP_ORIGIN}/`)) return null;
  const relative = raw.slice(APP_ORIGIN.length + 1);
  const match = /^(?:assets\/[\w-]+\.(js|css|svg|png|webp|woff2)|favicon\.(svg|png|ico))$/u.exec(relative);
  return match && match[0] === relative ? { relative, type: TYPE[`.${match[1] ?? match[2]}`] } : null;
}

function isAppDocument(url) {
  // The frontend uses in-document hash routing. The document path and origin
  // remain exact, with no userinfo, ports, query strings, or alternate paths.
  return url === APP_URL || (typeof url === 'string' && url.startsWith(`${APP_URL}#`));
}

function boundedString(value, max) {
  return typeof value === 'string' && value.length <= max;
}

function exactRecord(value, keys) {
  return value !== null && typeof value === 'object' && Object.getPrototypeOf(value) === Object.prototype &&
    Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function externalURL(raw) {
  if (!boundedString(raw, 8192) || !/^https?:\/\//iu.test(raw) || /[\u0000-\u0020\u007f\\]/u.test(raw)) return null;
  try {
    const url = new URL(raw);
    return (url.protocol === 'https:' || url.protocol === 'http:') && url.hostname && !url.username && !url.password
      ? url : null;
  } catch {
    return null;
  }
}

const STAGES = new Set(['idea', 'prototype', 'building', 'released', 'maintaining', 'paused']);
const positiveID = (id) => Number.isSafeInteger(id) && id > 0;

function isExitResolution(value) {
  return exactRecord(value, ['request', 'allow']) && positiveID(value.request) && typeof value.allow === 'boolean';
}

const empty = (args) => args.length === 0;
const PROJECT_META_KEYS = ['id', 'stage', 'tags', 'notes', 'nextStep', 'pinned'];
const PROJECT_META_OPTIONAL_KEYS = ['ifUnchanged', 'focus', 'blocked', 'blockerNote'];
const PROJECT_META_ALLOWED_KEYS = new Set([...PROJECT_META_KEYS, ...PROJECT_META_OPTIONAL_KEYS]);
const metadataRevision = (value) => typeof value === 'string' && value.length === 64 && !/[^0-9a-f]/u.test(value);

function projectMeta(value) {
  if (value === null || typeof value !== 'object' || Object.getPrototypeOf(value) !== Object.prototype) return false;
  const keys = Object.keys(value);
  if (keys.length < PROJECT_META_KEYS.length || !keys.every((key) => PROJECT_META_ALLOWED_KEYS.has(key)) ||
      !PROJECT_META_KEYS.every((key) => Object.hasOwn(value, key))) return false;
  if (Object.hasOwn(value, 'ifUnchanged') && !metadataRevision(value.ifUnchanged)) return false;
  if (Object.hasOwn(value, 'focus') && typeof value.focus !== 'boolean') return false;
  if (Object.hasOwn(value, 'blocked') && typeof value.blocked !== 'boolean') return false;
  if (Object.hasOwn(value, 'blockerNote') && !boundedString(value.blockerNote, 300)) return false;
  return positiveID(value.id) && STAGES.has(value.stage) && Array.isArray(value.tags) && value.tags.length <= 100 &&
    [...value.tags].every((tag) => boundedString(tag, 256)) && boundedString(value.notes, 5000) &&
    boundedString(value.nextStep, 300) && typeof value.pinned === 'boolean';
}

const SETTINGS_KEYS = ['username', 'includeForks', 'syncOnStart', 'token', 'clearToken'];
const SETTINGS_ALLOWED_KEYS = new Set([
  ...SETTINGS_KEYS, 'allowExternalToken', 'confirmLegacyOwner', 'syncIntervalMinutes', 'includeOrgRepos',
]);
const SYNC_INTERVALS = new Set([0, 15, 30, 60, 180]);

function settingsPayload(value) {
  if (value === null || typeof value !== 'object' || Object.getPrototypeOf(value) !== Object.prototype) return false;
  const keys = Object.keys(value);
  if (keys.length < SETTINGS_KEYS.length || !keys.every((key) => SETTINGS_ALLOWED_KEYS.has(key)) ||
      !SETTINGS_KEYS.every((key) => Object.hasOwn(value, key))) return false;
  if (Object.hasOwn(value, 'allowExternalToken') && typeof value.allowExternalToken !== 'boolean') return false;
  if (Object.hasOwn(value, 'confirmLegacyOwner') && typeof value.confirmLegacyOwner !== 'boolean') return false;
  if (Object.hasOwn(value, 'syncIntervalMinutes') && !SYNC_INTERVALS.has(value.syncIntervalMinutes)) return false;
  if (Object.hasOwn(value, 'includeOrgRepos') && typeof value.includeOrgRepos !== 'boolean') return false;
  return boundedString(value.username, 256) && boundedString(value.token, 4096) &&
    typeof value.includeForks === 'boolean' && typeof value.syncOnStart === 'boolean' &&
    typeof value.clearToken === 'boolean';
}

function testConnectionOptions(value) {
  if (value === null || typeof value !== 'object' || Object.getPrototypeOf(value) !== Object.prototype) return false;
  const keys = Object.keys(value);
  if (!keys.every((key) => key === 'allowExternalToken')) return false;
  if (Object.hasOwn(value, 'allowExternalToken') && typeof value.allowExternalToken !== 'boolean') return false;
  return true;
}

const METHODS = Object.freeze({
  'Service.Init': empty,
  'Service.RestoreLastGood': empty,
  'Service.GetSnapshot': empty,
  'Service.GetProject': (args) => args.length === 1 && positiveID(args[0]),
  'Service.ResolveHistoricalExample': (args) => args.length === 2 && positiveID(args[0]) && typeof args[1] === 'boolean',
  'Service.SaveProjectMeta': ([meta, ...extra]) => extra.length === 0 && projectMeta(meta),
  'Service.SaveSettings': ([settings, ...extra]) => extra.length === 0 && settingsPayload(settings),
  'Service.TestConnection': (args) => (args.length === 2 || (args.length === 3 && testConnectionOptions(args[2]))) &&
    boundedString(args[0], 256) && boundedString(args[1], 4096),
  'Service.TestConnectionWithOptions': (args) => args.length === 3 &&
    boundedString(args[0], 256) && boundedString(args[1], 4096) && testConnectionOptions(args[2]),
  'Service.SyncNow': empty,
  'Service.OpenExternal': (args) => args.length === 1 && externalURL(args[0]) !== null,
  'Service.ExportData': empty,
  'Service.InspectLocalRepos': empty,
  'Service.RemoveProject': (args) => args.length === 1 && positiveID(args[0]),
  'Service.RemoveMissingProjects': empty,
});

function isCallAllowed(method, args) {
  return typeof method === 'string' && Object.hasOwn(METHODS, method) && Array.isArray(args) &&
    args.length <= 3 && METHODS[method](args);
}

const PROGRESS_KEYS = ['status', 'done', 'total', 'message', 'at'];
const PROGRESS_ALLOWED_KEYS = new Set([...PROGRESS_KEYS, 'report', 'background']);

function progressFromJSON(json) {
  if (!boundedString(json, 65536)) return null;
  try {
    const value = JSON.parse(json);
    if (value === null || typeof value !== 'object' || Object.getPrototypeOf(value) !== Object.prototype) return null;
    const keys = Object.keys(value);
    if (keys.length < PROGRESS_KEYS.length || !keys.every((key) => PROGRESS_ALLOWED_KEYS.has(key)) ||
        !PROGRESS_KEYS.every((key) => Object.hasOwn(value, key))) return null;
    if (Object.hasOwn(value, 'background') && typeof value.background !== 'boolean') return null;
    if (Object.hasOwn(value, 'report') && (value.report === null || typeof value.report !== 'object' || Array.isArray(value.report))) {
      return null;
    }
    if (boundedString(value.status, 64) && boundedString(value.message, 4096) && boundedString(value.at, 128) &&
        Number.isSafeInteger(value.done) && value.done >= 0 && Number.isSafeInteger(value.total) && value.total >= 0) {
      return value;
    }
  } catch { /* The bridge ignores invalid progress payloads. */ }
  return null;
}

const GITHUB_API = 'api.github.com';
const GITHUB_RAW = 'raw.githubusercontent.com';
const REQUEST_HEADERS = new Set([
  'accept', 'user-agent', 'x-github-api-version', 'authorization',
  'if-none-match', 'if-modified-since',
]);
const RESPONSE_HEADERS = new Set([
  'content-type', 'content-length', 'location', 'link', 'etag', 'last-modified', 'retry-after', 'x-github-request-id',
  'x-oauth-scopes',
  'x-ratelimit-limit', 'x-ratelimit-remaining', 'x-ratelimit-used', 'x-ratelimit-reset', 'x-ratelimit-resource',
]);
const MAX_GITHUB_RESPONSE = (6 << 20) + 1;

function githubRequestArgs(raw, method, headersJSON, signal, maxBytes) {
  const url = externalURL(raw);
  if (!url || url.protocol !== 'https:' || url.port || url.hash || ![GITHUB_API, GITHUB_RAW].includes(url.hostname) ||
      method !== 'GET' || !(signal instanceof AbortSignal) || !Number.isSafeInteger(maxBytes) ||
      maxBytes < 1 || maxBytes > MAX_GITHUB_RESPONSE || !boundedString(headersJSON, 16384)) {
    throw new Error('Unsupported GitHub request');
  }
  const values = JSON.parse(headersJSON);
  if (values === null || typeof values !== 'object' || Array.isArray(values)) throw new Error('Invalid GitHub headers');
  const headers = new Headers();
  for (const [name, value] of Object.entries(values)) {
    const lower = name.toLowerCase();
    if (!REQUEST_HEADERS.has(lower)) throw new Error('Unsupported GitHub header');
    // Validate and reconstruct headers; raw.githubusercontent.com must never receive credentials or API validators.
    if (url.hostname === GITHUB_RAW && (lower === 'authorization' || lower === 'if-none-match' || lower === 'if-modified-since')) continue;
    if (headers.has(lower) || !Array.isArray(value) || value.length !== 1 || !boundedString(value[0], 8192)) {
      throw new Error('Invalid GitHub headers');
    }
    headers.set(lower, value[0]);
  }
  return { url, options: { method, headers, signal, redirect: 'manual', credentials: 'omit' } };
}

// Go's js/wasm syscall.Open requires fs.constants.O_DIRECTORY for os.ReadDir,
// which Node on Windows omits. Polyfill O_DIRECTORY cleanly so os.ReadDir works
// natively on Windows without breaking real POSIX O_DIRECTORY on Unix hosts.
const WINDOWS_O_DIRECTORY_BIT = 0x20000000;

function createWasmFS(nodeFs) {
  if (!nodeFs || !nodeFs.constants || nodeFs.constants.O_DIRECTORY !== undefined) {
    return nodeFs;
  }
  const constants = Object.freeze({ ...nodeFs.constants, O_DIRECTORY: WINDOWS_O_DIRECTORY_BIT });
  const open = (filePath, flags, mode, cb) => {
    let callback = cb;
    let openMode = mode;
    if (typeof openMode === 'function') {
      callback = openMode;
      openMode = 0o666;
    }
    if (typeof flags === 'number' && (flags & WINDOWS_O_DIRECTORY_BIT) !== 0) {
      const stripped = flags & ~WINDOWS_O_DIRECTORY_BIT;
      nodeFs.stat(filePath, (statErr, stat) => {
        if (statErr) {
          callback(statErr);
          return;
        }
        if (!stat.isDirectory()) {
          const notDir = new Error(`ENOTDIR: not a directory, open '${filePath}'`);
          notDir.code = 'ENOTDIR';
          callback(notDir);
          return;
        }
        nodeFs.open(filePath, stripped, openMode, callback);
      });
      return;
    }
    nodeFs.open(filePath, flags, openMode, callback);
  };
  return Object.create(nodeFs, {
    constants: { value: constants, enumerable: true },
    open: { value: open, enumerable: true },
  });
}

async function readBounded(body, maxBytes) {
  if (!body) return new Uint8Array();
  const reader = body.getReader();
  const parts = [];
  let size = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      if (value.byteLength > maxBytes - size) {
        // Do not retain an oversized chunk or continue reading the response.
        void reader.cancel().catch(() => {});
        throw new Error('GitHub response exceeds the size limit');
      }
      parts.push(value);
      size += value.byteLength;
    }
  } finally {
    reader.releaseLock();
  }
  const result = new Uint8Array(size);
  let offset = 0;
  for (const part of parts) {
    result.set(part, offset);
    offset += part.byteLength;
  }
  return result;
}

async function requestGitHub(smoke, raw, method, headersJSON, signal, maxBytes, fetcher = globalThis.fetch) {
  if (smoke) throw new Error('GitHub network access is disabled in preview mode');
  const { url, options } = githubRequestArgs(raw, method, headersJSON, signal, maxBytes);
  const response = await fetcher(url, options);
  const headers = Object.create(null);
  for (const [key, value] of response.headers) {
    if (RESPONSE_HEADERS.has(key)) headers[key] = [value];
  }
  return { status: response.status, headers: JSON.stringify(headers), body: await readBounded(response.body, maxBytes) };
}

module.exports = {
  APP_SCHEME, APP_URL, CSP, IPC_INVOKE, IPC_PROGRESS, IPC_ENABLE_EXIT_GUARD, IPC_RESOLVE_EXIT, IPC_EXIT_REQUEST,
  assetForURL, createWasmFS, externalURL, isAppDocument, isCallAllowed, isExitResolution, progressFromJSON, requestGitHub,
};
