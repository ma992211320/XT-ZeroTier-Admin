'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const dist = path.join(__dirname, 'dist');
const html = fs.readFileSync(path.join(dist, 'index.html'), 'utf8').replace('<script src="app.js"></script>', '');
const js = fs.readFileSync(path.join(dist, 'app.js'), 'utf8');
const delay = () => new Promise((resolve) => setTimeout(resolve, 15));

async function waitFor(condition) {
  const deadline = Date.now() + 2000;
  while (!condition() && Date.now() < deadline) await delay();
  assert(condition(), 'timed out waiting for the file status check');
}

async function run() {
  const dom = new JSDOM(html, { url: 'http://localhost/', pretendToBeVisual: true, runScripts: 'dangerously' });
  const w = dom.window;
  const calls = [];
  const opens = [];
  const reveals = [];
  const previews = [];
  const watches = [];
  const present = new Map();
  const share = { id: 'scan-one', name: '公司资料', kind: 'scan', canDownload: true };
  const settings = { shareId: share.id, localRoot: 'D:/同步', folders: { '档案': true } };
  let holdRequest = null;
  let openError = null;
  const methods = {
    GetState: async () => ({ status: 'ok', configured: true, host: '10.0.0.1', serverName: '档案库' }),
    AccountStatus: async () => ({ loggedIn: true, user: { id: 7 } }),
    Shares: async () => [share],
    ScanList: async () => [],
    ScanSyncSettings: async () => [settings],
    ScanSyncFileStatus: async (id, paths) => {
      calls.push({ id, paths: Array.from(paths) });
      if (holdRequest) return new Promise((resolve) => { holdRequest.resolve = resolve; });
      return Object.fromEntries(paths.map((p) => [p, present.get(p) || 'missing']));
    },
    OpenScanSyncFile: async (id, file) => {
      opens.push([id, file]);
      if (openError) throw new Error(openError);
      return present.get(file) === 'local';
    },
    RevealScanSyncFile: async (id, file) => { reveals.push([id, file]); },
    PreviewFile: async (id) => { previews.push(id); return true; },
  };
  w.go = { main: { App: new Proxy(methods, { get: (obj, name) => obj[name] || (async () => null) }) } };
  w.runtime = { EventsOn() {}, OnFileDrop() {} };
  w.IntersectionObserver = class {
    constructor(callback, options) {
      this.callback = callback;
      this.root = options.root;
      this.targets = new Set();
      watches.push(this);
    }
    observe(target) { this.targets.add(target); }
    disconnect() { this.targets.clear(); }
    reveal(targets, isIntersecting = true) {
      targets.forEach((target) => assert(this.targets.has(target)));
      this.callback(targets.map((target) => ({ target, isIntersecting })));
    }
  };
  const script = w.document.createElement('script');
  script.textContent = js + '\nwindow.S = S; window.renderFiles = renderFiles; window.refreshScanSyncSettings = refreshScanSyncSettings;';
  w.document.body.appendChild(script);

  try {
    await delay();
    const area = w.document.getElementById('fileArea');
    const badges = () => Array.from(area.querySelectorAll('[data-scan-file-path]'));
    const selection = Array.from({ length: 70 }, (_, i) => ({ id: 'file-' + i, name: `档案-${i}.txt`, size: i + 1 }));
    selection[0].relPath = '搜索下级';
    const firstPath = '档案/搜索下级/档案-0.txt';
    present.set(firstPath, 'local');
    Object.assign(w.S, { share, scanPath: '档案', files: selection, fileQ: '', viewMode: 'details' });
    await w.refreshScanSyncSettings();
    w.renderFiles();
    const headers = Array.from(area.querySelectorAll('th'), (h) => h.textContent.trim());
    assert.equal(headers[headers.indexOf('大小') - 1], '同步状态');

    let watcher = watches.at(-1);
    const cells = badges();
    assert.equal(watcher.root, area);
    watcher.reveal(cells.slice(0, 65));
    await waitFor(() => !!cells[64].dataset.presence);
    assert.deepEqual(calls.map(({ paths }) => paths.length), [64, 1]);
    assert(calls.every(({ id }) => id === share.id));
    assert.equal(calls[0].paths[0], firstPath);
    assert.equal(cells[0].textContent, '本机已有');
    assert.equal(cells[1].textContent, '本机没有');
    assert.equal(cells[69].textContent, '…', 'offscreen rows are not queried');

    const row = (id) => area.querySelector(`[data-id="${id}"]`);
    const action = (name) => w.document.querySelector(`#fileMenu [data-act="${name}"]`);
    const mouse = (el, type) => el.dispatchEvent(new w.MouseEvent(type, { bubbles: true, cancelable: true }));
    const firstRow = row('file-0');
    mouse(firstRow, 'click');
    assert.equal(row('file-0'), firstRow, 'selection preserves the event target for the second click');
    assert.equal(firstRow.querySelector('input').checked, true);
    assert.equal(w.document.getElementById('btnDownload').disabled, false);
    mouse(firstRow, 'click');
    mouse(firstRow, 'dblclick');
    await waitFor(() => opens.length === 1);
    assert.deepEqual(opens[0], [share.id, firstPath]);
    assert.equal(previews.length, 0);

    mouse(firstRow, 'contextmenu');
    assert.equal(action('open-local-file').hidden, false);
    assert.equal(action('reveal-local-file').hidden, false);
    action('open-local-file').click();
    await waitFor(() => opens.length === 2);
    assert.deepEqual(opens[1], [share.id, firstPath]);
    mouse(firstRow, 'contextmenu');
    action('reveal-local-file').click();
    await waitFor(() => reveals.length === 1);
    assert.deepEqual(reveals[0], [share.id, firstPath]);
    mouse(firstRow, 'contextmenu');
    action('preview').click();
    await waitFor(() => previews.length === 1);
    assert.equal(previews[0], 'file-0', 'online preview explicitly opens the remote route');
    assert.equal(opens.length, 2);

    const pendingFile = '档案/档案-68.txt';
    present.set(pendingFile, 'local');
    mouse(row('file-68'), 'contextmenu');
    await waitFor(() => !action('open-local-file').hidden);
    action('open-local-file').click();
    await waitFor(() => opens.length === 3);
    assert.deepEqual(opens[2], [share.id, pendingFile]);

    mouse(row('file-1'), 'contextmenu');
    assert.equal(action('open-local-file').hidden, true);
    assert.equal(action('reveal-local-file').hidden, true);
    mouse(row('file-1'), 'dblclick');
    await waitFor(() => previews.length === 2);
    assert.equal(previews[1], 'file-1', 'a missing local file falls back to the previous behavior');

    openError = '本机无法打开文件';
    mouse(firstRow, 'dblclick');
    await waitFor(() => w.document.getElementById('toast').textContent === openError);
    assert.equal(previews.length, 2, 'a native open error is shown without downloading another copy');
    openError = null;

    const previousMenu = {};
    holdRequest = previousMenu;
    mouse(row('file-67'), 'contextmenu');
    await waitFor(() => typeof previousMenu.resolve === 'function');
    holdRequest = null;
    mouse(row('file-1'), 'contextmenu');
    previousMenu.resolve({ '档案/档案-67.txt': 'local' });
    await delay();
    assert.equal(action('open-local-file').hidden, true, 'a late answer for another file cannot expose local actions');

    present.set(firstPath, 'missing');
    watcher.reveal([cells[0]], false);
    watcher.reveal([cells[0]]);
    await waitFor(() => cells[0].dataset.presence === 'missing');
    assert.equal(cells[0].textContent, '本机没有', 'returning to a row refreshes the local check');

    holdRequest = {};
    watcher.reveal([cells[69]]);
    await waitFor(() => typeof holdRequest.resolve === 'function');
    w.S.state = { ...w.S.state, host: '10.0.0.2', serverName: '另一台档案库' };
    w.S.scanPath = '其他路径';
    w.S.viewMode = 'list';
    w.renderFiles();
    const replacement = badges();
    assert.equal(watcher.targets.size, 0, 'old watcher disconnects after navigation');
    holdRequest.resolve({ [cells[69].dataset.scanFilePath]: 'local' });
    holdRequest = null;
    await delay();
    assert.equal(replacement[69].textContent, '…', 'late results cannot update the new view');

    const newPath = '其他路径/搜索下级/档案-0.txt';
    present.set(newPath, 'unset');
    watcher = watches.at(-1);
    watcher.reveal([replacement[0]]);
    await waitFor(() => replacement[0].dataset.presence === 'unset');
    assert.equal(replacement[0].textContent, '未设置同步位置');

    w.S.share = { id: 'project', name: '项目库', canDownload: true };
    w.S.project = { id: 'p', name: '项目' };
    w.renderFiles();
    assert.equal(badges().length, 0, 'project shares do not show local sync status');
    mouse(row('file-0'), 'contextmenu');
    assert.equal(action('open-local-file').hidden, true);
    assert.equal(action('reveal-local-file').hidden, true);
    mouse(row('file-0'), 'dblclick');
    await waitFor(() => previews.length === 3);
    assert.equal(previews[2], 'file-0', 'project files keep their existing double-click behavior');
    await delay();
  } finally {
    w.close();
  }
}

run().then(() => console.log('scan file presence jsdom ok')).catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
