'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
const {
  APP_URL, CSP, assetForURL, createWasmFS, externalURL, isAppDocument, isCallAllowed, progressFromJSON, requestGitHub,
} = require('./host-policy.cjs');

const settings = { username: 'preview', includeForks: true, syncOnStart: false, token: '', clearToken: false };
const meta = { id: 101, stage: 'building', tags: ['demo'], notes: '', nextStep: '', pinned: true };
const api = 'https://api.github.com/repos/example/repo/readme';
const raw = 'https://raw.githubusercontent.com/example/repo/main/README.md';
const validHeaders = JSON.stringify({ Accept: ['application/vnd.github.raw'], Authorization: ['Bearer test-only'] });

function callGitHub(fetcher, url = api, limit = 8, headers = validHeaders, smoke = false, method = 'GET', signal = new AbortController().signal) {
  return requestGitHub(smoke, url, method, headers, signal, limit, fetcher);
}

test('protocol serves only expected staged resource paths', () => {
  assert.deepEqual(assetForURL(APP_URL), { relative: 'index.html', type: 'text/html; charset=utf-8' });
  assert.equal(assetForURL('vibedeck://app/assets/index-BDVfEcHC.js').relative, 'assets/index-BDVfEcHC.js');
  for (const denied of [
    'vibedeck://app/assets/../backend.wasm', 'vibedeck://app/assets/%2e%2e/vibedeck.json',
    'vibedeck://app/%2findex.html', 'vibedeck://app/assets\\index.js', 'vibedeck://app/assets/dir/index.js',
    'vibedeck://app/assets/index.js:secret', 'vibedeck://app/assets/index.js\n',
    'vibedeck://app/assets/index.js?not=staged', 'vibedeck://app/assets/index.js.map',
    'vibedeck://app/backend.wasm', 'vibedeck://app/smoke-workspace/vibedeck.json', 'vibedeck://app/preload.cjs',
    'vibedeck://evil/index.html', 'vibedeck://app.evil/index.html', 'vibedeck://app@evil/index.html',
    'vibedeck://app:123/index.html', 'https://app/index.html',
  ]) assert.equal(assetForURL(denied), null, denied);
  assert.equal(isAppDocument(`${APP_URL}#/project/101`), true);
  assert.equal(isAppDocument(`${APP_URL}?route=project`), false);
  assert.equal(isAppDocument('vibedeck://app/assets/index.js'), false);
  assert.match(CSP, /script-src 'self'/);
  assert.match(CSP, /connect-src 'none'/);
});

test('IPC validates allowlisted names, arity, records and bounded shapes', () => {
  for (const method of ['Init', 'RestoreLastGood', 'GetSnapshot', 'SyncNow', 'ExportData']) assert.equal(isCallAllowed(`Service.${method}`, []), true);
  for (const [method, args] of [
    ['GetProject', [101]], ['SaveProjectMeta', [meta]], ['SaveSettings', [settings]],
    ['TestConnection', ['preview', '']], ['OpenExternal', ['https://example.com/'] ],
  ]) assert.equal(isCallAllowed(`Service.${method}`, args), true);
  for (const [method, args] of [
    ['__proto__', []], ['toString', []], ['Service.Settings', []], ['Service.GetSnapshot', [undefined]],
    ['Service.SetLocalTools', ['code', 'wt']], ['Service.SetLocalTools', []],
    ['Service.SetCloseToTray', [true]], ['Service.SetCloseAction', ['tray']],
    ['Service.SetCloseAction', ['ask']], ['Service.SetCloseAction', ['exit']],
    ['Service.GetProject', ['101']], ['Service.GetProject', [Number.MAX_SAFE_INTEGER + 1]],
    ['Service.SaveProjectMeta', [{ ...meta, id: 0 }]], ['Service.SaveProjectMeta', [{ ...meta, tags: Array(1) }]],
    ['Service.SaveProjectMeta', [{ ...meta, stage: 'unknown' }]], ['Service.SaveProjectMeta', [{ ...meta, notes: 'x'.repeat(5001) }]],
    ['Service.SaveSettings', [{ ...settings, clearToken: null }]], ['Service.SaveSettings', [{ ...settings, secret: 'something' }]],
    ['Service.TestConnection', ['', 'x'.repeat(4097)]], ['Service.OpenExternal', ['file:///example']],
  ]) assert.equal(isCallAllowed(method, args), false, method);
});

test('IPC accepts only an exact lowercase SHA-256 metadata revision', () => {
  const method = 'Service.SaveProjectMeta';
  const revision = '0123456789abcdef'.repeat(4);
  assert.equal(isCallAllowed(method, [{ ...meta, ifUnchanged: revision }]), true);
  for (const invalid of [undefined, null, false, 42, [], '', 'f'.repeat(63), 'f'.repeat(65),
    `${'f'.repeat(63)}\n`, `${revision}\n`, revision.toUpperCase(), `${'f'.repeat(63)}g`]) {
    assert.equal(isCallAllowed(method, [{ ...meta, ifUnchanged: invalid }]), false);
  }
  assert.equal(isCallAllowed(method, [{ ...meta, ifUnchanged: revision, extra: true }]), false);
  const { pinned, ...incomplete } = meta;
  assert.equal(isCallAllowed(method, [{ ...incomplete, ifUnchanged: revision }]), false);
});

test('IPC allows optional curation fields on project metadata', () => {
  const method = 'Service.SaveProjectMeta';
  const revision = '0123456789abcdef'.repeat(4);
  for (const extra of [
    { focus: true }, { blocked: true }, { blockerNote: '等待接口评审' },
    { focus: false, blocked: false, blockerNote: '' },
    { focus: true, blocked: true, blockerNote: 'x'.repeat(300), ifUnchanged: revision },
  ]) {
    assert.equal(isCallAllowed(method, [{ ...meta, ...extra }]), true, JSON.stringify(extra));
  }
  for (const extra of [
    { focus: 'true' }, { focus: null }, { blocked: 1 }, { blockerNote: null },
    { blockerNote: 'x'.repeat(301) }, { localPath: 'C:\\secret' }, { localPath: '' }, { extra: true },
    { ifUnchanged: undefined },
  ]) {
    assert.equal(isCallAllowed(method, [{ ...meta, ...extra }]), false, JSON.stringify(extra));
  }
  assert.equal(isCallAllowed('Service.InspectLocalRepos', []), true);
  assert.equal(isCallAllowed('Service.InspectLocalRepos', [1]), false);
});

test('external URL parsing rejects non-HTTP, credentials and ambiguous input', () => {
  assert.equal(externalURL('http://example.com:8080/foo').href, 'http://example.com:8080/foo');
  for (const input of ['file:///data', 'javascript:alert(1)', 'https://secret@example.com', ' https://example.com',
    'https://example.com/\r\n', 'https://example.com\\foo', '/relative', 'https:example.com']) {
    assert.equal(externalURL(input), null, input);
  }
});

test('progress publishes a parsed narrow payload only', () => {
  const progress = { status: 'running', done: 1, total: 2, message: 'preview', at: '2026-11-23T00:00:00Z' };
  assert.deepEqual(progressFromJSON(JSON.stringify(progress)), progress);
  assert.equal(progressFromJSON('{oops'), null);
  assert.equal(progressFromJSON(JSON.stringify({ ...progress, unexpected: true })), null);
  assert.equal(progressFromJSON(JSON.stringify({ ...progress, done: -1 })), null);
});

test('GitHub preview transport fails before any real network call', async () => {
  const noFetch = () => assert.fail('network function called');
  await assert.rejects(callGitHub(noFetch, api, 8, validHeaders, true), /disabled/);
  for (const url of ['http://api.github.com/', 'https://api.github.com.evil/', 'https://api.github.com:123/',
    'https://name@api.github.com/', 'https://localhost/', 'https://api.github.com/#fragment']) {
    await assert.rejects(callGitHub(noFetch, url), /unsupported/i);
  }
  await assert.rejects(callGitHub(noFetch, api, 0), /unsupported/i);
  await assert.rejects(callGitHub(noFetch, api, 8, validHeaders, false, 'POST'), /unsupported/i);
  await assert.rejects(callGitHub(noFetch, api, 8, '{"Cookie":["secret"]}'), /unsupported/i);
});

test('GitHub redirects stay manual and credentials never reach the raw host', async () => {
  const signal = new AbortController().signal;
  const redirect = await callGitHub((url, options) => {
    assert.equal(url.href, api);
    assert.equal(options.headers.get('authorization'), 'Bearer test-only');
    assert.equal(options.redirect, 'manual');
    assert.equal(options.credentials, 'omit');
    assert.equal(options.signal, signal);
    return new Response(null, { status: 302, headers: { Location: raw, Link: '<https://api.github.com/>; rel="next"', 'Set-Cookie': 'never-bridge' } });
  }, api, 8, validHeaders, false, 'GET', signal);
  assert.equal(redirect.status, 302);
  assert.deepEqual(JSON.parse(redirect.headers), { location: [raw], link: ['<https://api.github.com/>; rel="next"'] });
  assert.deepEqual(redirect.body, new Uint8Array());
  const payload = await callGitHub((url, options) => {
    assert.equal(url.href, raw);
    assert.equal(options.headers.has('authorization'), false);
    return new Response('readme');
  }, raw);
  assert.deepEqual(payload.body, new TextEncoder().encode('readme'));
});

test('GitHub reads stop and cancel when streaming exceeds the cap', async () => {
  let canceled = false;
  const body = new ReadableStream({
    start(controller) {
      controller.enqueue(Uint8Array.of(1, 2));
      controller.enqueue(Uint8Array.of(3, 4));
    },
    cancel() { canceled = true; },
  });
  await assert.rejects(callGitHub(() => new Response(body), api, 3), /size limit/);
  assert.equal(canceled, true);
  const exact = await callGitHub(() => new Response(Uint8Array.of(1, 2)), api, 2);
  assert.deepEqual(exact.body, Uint8Array.of(1, 2));
});

test('GitHub conditional ETag headers pass on api.github.com and are stripped on raw host', async () => {
  const condHeaders = JSON.stringify({
    Accept: ['application/vnd.github+json'],
    Authorization: ['Bearer test-only'],
    'If-None-Match': ['W/"abc123"'],
    'If-Modified-Since': ['Wed, 21 Oct 2015 07:28:00 GMT'],
  });
  const res = await callGitHub((url, options) => {
    assert.equal(url.href, api);
    assert.equal(options.headers.get('if-none-match'), 'W/"abc123"');
    assert.equal(options.headers.get('if-modified-since'), 'Wed, 21 Oct 2015 07:28:00 GMT');
    return new Response(null, { status: 304, headers: { ETag: 'W/"abc123"', 'Last-Modified': 'Wed, 21 Oct 2015 07:28:00 GMT' } });
  }, api, 8, condHeaders);
  assert.equal(res.status, 304);
  assert.deepEqual(JSON.parse(res.headers), {
    etag: ['W/"abc123"'],
    'last-modified': ['Wed, 21 Oct 2015 07:28:00 GMT'],
  });
  await callGitHub((url, options) => {
    assert.equal(url.href, raw);
    assert.equal(options.headers.has('authorization'), false);
    assert.equal(options.headers.has('if-none-match'), false);
    assert.equal(options.headers.has('if-modified-since'), false);
    return new Response('ok');
  }, raw, 8, condHeaders);
});

test('IPC allows TestConnectionWithOptions, optional settings flags, and terminal progress report', () => {
  assert.equal(isCallAllowed('Service.TestConnectionWithOptions', ['u', '', { allowExternalToken: true }]), true);
  assert.equal(isCallAllowed('Service.TestConnection', ['u', '', { allowExternalToken: false }]), true);
  assert.equal(isCallAllowed('Service.TestConnectionWithOptions', ['u', '', { extra: true }]), false);
  assert.equal(isCallAllowed('Service.SaveSettings', [{ ...settings, allowExternalToken: true, confirmLegacyOwner: false }]), true);
  assert.equal(isCallAllowed('Service.SaveSettings', [{ ...settings, allowExternalToken: 'yes' }]), false);
  for (const syncIntervalMinutes of [0, 15, 30, 60, 180]) {
    assert.equal(isCallAllowed('Service.SaveSettings', [{ ...settings, syncIntervalMinutes, includeOrgRepos: true }]), true);
  }
  for (const syncIntervalMinutes of [-15, 45, 15.5, '15', null]) {
    assert.equal(isCallAllowed('Service.SaveSettings', [{ ...settings, syncIntervalMinutes }]), false);
  }
  assert.equal(isCallAllowed('Service.SaveSettings', [{ ...settings, includeOrgRepos: 'true' }]), false);
  const terminal = {
    status: 'complete', done: 9, total: 9, message: 'ok', at: '2026-12-02T00:00:00Z',
    report: { message: 'ok', run: { coverage: 'complete' } },
  };
  assert.deepEqual(progressFromJSON(JSON.stringify(terminal)), terminal);
  const background = { ...terminal, background: true };
  assert.deepEqual(progressFromJSON(JSON.stringify(background)), background);
  assert.equal(progressFromJSON(JSON.stringify({ ...terminal, background: 'true' })), null);
  assert.equal(progressFromJSON(JSON.stringify({ ...terminal, report: 'bad' })), null);
});

test('IPC allows workspace-only project removal with strict arity and positive IDs', () => {
  assert.equal(isCallAllowed('Service.RemoveProject', [101]), true);
  assert.equal(isCallAllowed('Service.RemoveMissingProjects', []), true);
  for (const args of [
    [], [101, 102], ['101'], [0], [-1], [1.5], [Number.MAX_SAFE_INTEGER + 1],
    [null], [true], [{}], [{ id: 101 }], [undefined], [Number.NaN], [Infinity],
  ]) {
    assert.equal(isCallAllowed('Service.RemoveProject', args), false, JSON.stringify(args));
  }
  for (const args of [[101], [0], [null], [undefined], [true], ['x']]) {
    assert.equal(isCallAllowed('Service.RemoveMissingProjects', args), false, JSON.stringify(args));
  }
});

test('createWasmFS polyfills O_DIRECTORY cleanly for directories and rejects regular files', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vd-wasmfs-'));
  const file = path.join(dir, 'note.txt');
  fs.writeFileSync(file, 'hi', 'utf8');
  try {
    const wfs = createWasmFS(fs);
    assert.equal(typeof wfs.constants.O_DIRECTORY, 'number');
    const dirFd = await new Promise((resolve, reject) => {
      wfs.open(dir, wfs.constants.O_RDONLY | wfs.constants.O_DIRECTORY, 0, (err, fd) => (err ? reject(err) : resolve(fd)));
    });
    try {
      assert.equal(fs.fstatSync(dirFd).isDirectory(), true);
    } finally {
      fs.closeSync(dirFd);
    }
    await assert.rejects(
      new Promise((resolve, reject) => {
        wfs.open(file, wfs.constants.O_RDONLY | wfs.constants.O_DIRECTORY, 0, (err, fd) => (err ? reject(err) : resolve(fd)));
      }),
      (err) => err && err.code === 'ENOTDIR',
    );
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
