'use strict';

// Exercise the real Go WASM bridge against a disposable copy of the fixture.
// Run with Node and the staged app directory; never reads a desktop workspace.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { webcrypto } = require('node:crypto');
const { createWasmFS } = require('./host-policy.cjs');

async function smoke() {
  if (process.argv.length !== 3) throw new Error('Usage: node electron/backend-smoke.cjs <staged-app-directory>');
  const appDir = path.resolve(process.argv[2]);
  const workspace = fs.mkdtempSync(path.resolve(os.tmpdir(), 'vibedeck-wasm-smoke-'));
  const dataPath = path.join(workspace, 'vibedeck.json');
  const exportPath = path.join(workspace, 'export.json');
  const slash = (file) => file.split(path.sep).join('/');
  let timer;
  try {
    fs.copyFileSync(path.join(__dirname, 'fixtures', 'vibedeck.json'), dataPath);
    globalThis.fs = createWasmFS(fs);
    globalThis.crypto ??= webcrypto;
    globalThis.fetch = async () => { throw new Error('unexpected direct network request'); };
    let signalReady;
    const ready = new Promise((resolve) => { signalReady = resolve; });
    const timeout = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('WASM bridge timed out')), 10000); });
    let deniedNetwork = 0;
    globalThis.vibedeckDesktop = {
      workspace: slash(workspace), smoke: true, ready: signalReady, sendProgress() {},
      async readToken() { return null; },
      async deleteToken() { throw new Error('preview does not remove secrets'); },
      async saveToken() { throw new Error('preview does not save secrets'); },
      async openExternal() { throw new Error('preview is offline'); },
      async request() { deniedNetwork += 1; throw new Error('preview is offline'); },
      async exportPath() { return slash(exportPath); },
    };
    process.env.GITHUB_TOKEN = 'sentinel-do-not-load';
    require(path.join(appDir, 'wasm_exec.cjs'));
    const go = new globalThis.Go();
    const { instance } = await WebAssembly.instantiate(fs.readFileSync(path.join(appDir, 'backend.wasm')), go.importObject);
    const run = go.run(instance).then(() => { throw new Error('Go WASM stopped'); });
    await Promise.race([run, ready, timeout]);
    const call = async (method, ...args) => JSON.parse(await Promise.race([
      globalThis.vibedeckCall(`Service.${method}`, JSON.stringify(args)), run, timeout,
    ]));

    const snapshot = await call('GetSnapshot');
    assert.equal(snapshot.projects.length, 2);
    assert.equal(snapshot.settings.tokenHint, '');
    // The isolated preview has no host tray and no close-action control.
    assert.equal(snapshot.settings.closeAction, 'exit');
    assert.equal(snapshot.settings.closeToTray, false);
    assert.equal(snapshot.settings.canCloseToTray, false);
    await assert.rejects(call('SetCloseToTray', true), /unsupported desktop method/u);
    await assert.rejects(call('SetCloseAction', 'tray'), /unsupported desktop method/u);
    const detail = await call('GetProject', 101);
    assert.match(detail.readmeHTML, /Lantern Notes/u);
    await assert.rejects(call('GetProject', 999), /找不到/u);
    await assert.rejects(call('NotAnExposedMethod'), /unsupported/u);
    const updated = await call('SaveProjectMeta', {
      id: 101, stage: 'maintaining', tags: [], notes: 'WASM smoke', nextStep: 'Review', pinned: false,
    });
    assert.equal(updated.project.notes, 'WASM smoke');
    assert.equal(JSON.parse(fs.readFileSync(dataPath, 'utf8')).projects[0].manual.notes, 'WASM smoke');
    assert.equal(await call('ExportData'), slash(exportPath));
    const exported = JSON.parse(fs.readFileSync(exportPath, 'utf8'));
    assert.equal(exported.schemaVersion, 2);
    assert.equal(exported.state.projects.length, 2);
    await assert.rejects(call('OpenExternal', 'https://example.com/'), /preview is offline/u);
    const connection = await call('TestConnection', 'vibedeck-demo', '');
    assert.equal(connection.login, '');
    assert.equal(connection.hasToken, false);
    assert.equal(deniedNetwork, 1);
    console.log('Go WASM smoke: snapshot, detail, save, export, offline and credential isolation passed');
  } finally {
    clearTimeout(timer);
    // Only delete the unique directory returned by mkdtempSync above, including any migration backup.
    fs.rmSync(workspace, { recursive: true, force: true });
  }
}

// The embedded Go runtime is intentionally kept alive by main; end the test
// process after all smoke assertions and workspace cleanup have completed.
smoke().then(() => { process.exit(0); }, (error) => { console.error(error); process.exit(1); });
