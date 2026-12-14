'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM, ResourceLoader } = require('jsdom');

const dist = path.join(__dirname, 'dist');
const index = fs.readFileSync(path.join(dist, 'index.html'), 'utf8');

class FrontendAssets extends ResourceLoader {
  fetch(url) {
    const name = new URL(url).pathname.slice(1);
    if (['index.html', 'style.css', 'storage-tabs.js', 'app.js'].includes(name)) {
      const request = Promise.resolve(fs.readFileSync(path.join(dist, name)));
      request.abort = () => {};
      return request;
    }
    return null;
  }
}

async function waitFor(test, message) {
  const deadline = Date.now() + 4000;
  while (!test()) {
    if (Date.now() > deadline) assert.fail(message);
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

module.exports = async function runStorageTabs() {
  const targets = [
    { installId: 'sample-store-b', name: 'STORE-B', host: '10.60.1.81', port: 7820, discovered: true, known: true },
    { installId: 'sample-store-a', name: 'STORE-A', host: '192.168.70.138', port: 7820, discovered: true,
      discoveredHosts: ['192.168.80.135'] },
  ];
  const listeners = new Map();
  const calls = [];
  const resolvedDrops = [];
  let tabs = [];
  let active = '';
  let revision = 0;
  let nextManual = 0;
  const snapshot = () => ({ tabs: tabs.map((t) => ({ ...t })), active, revision: ++revision });
  const emit = (name, ...args) => (listeners.get(name) || []).forEach((fn) => fn(...args));
  const dom = new JSDOM(index, {
    url: 'http://xt.local/index.html',
    resources: new FrontendAssets(),
    runScripts: 'dangerously',
    pretendToBeVisual: true,
    beforeParse(w) {
      w.runtime = {
        EventsOn(name, fn) {
          if (!listeners.has(name)) listeners.set(name, []);
          listeners.get(name).push(fn);
        },
        ResolveFilePaths(id, coordinate, files) { resolvedDrops.push({ id, coordinate, files }); },
      };
      w.go = { main: { App: new Proxy({}, {
        get(_target, method) {
          return async (...args) => {
            if (method === 'ListStorageTabs') return snapshot();
            if (method === 'OpenStorageTabs') {
              calls.push([method, JSON.parse(JSON.stringify(args[0]))]);
              for (const chosen of args[0]) {
                if (tabs.some((t) => t.host === chosen.host && t.port === chosen.port)) continue;
                const id = chosen.installId || 'manual-' + ++nextManual;
                tabs.push({ ...chosen, id, status: id === 'sample-store-a' ? 'offline' : 'ok', route: 'zt' });
              }
              active ||= tabs[0]?.id || '';
              const pending = snapshot();
              pending.tabs.forEach((t) => { t.status = 'connecting'; });
              emit('storage-tabs', snapshot());
              return pending;
            }
            if (method === 'ActivateStorageTab') {
              active = args[0];
              return snapshot();
            }
            if (method === 'DisconnectStorageTab') {
              calls.push([method, args[0]]);
              const index = tabs.findIndex((t) => t.id === args[0]);
              tabs.splice(index, 1);
              if (active === args[0]) active = (tabs[index] || tabs[index - 1])?.id || '';
              return snapshot();
            }
            if (method === 'ServerList') return targets;
            if (method === 'Version') return 'CS1.0.43';
            if (method === 'CheckUpdate') return { available: false };
            if (method === 'AccountStatus') return { loggedIn: false, user: {} };
            if (method === 'CallStorageTab') {
              const [id, operation, params] = args;
              calls.push([id, operation, JSON.parse(JSON.stringify(params))]);
              const tab = tabs.find((t) => t.id === id);
              if (operation === 'GetState') return { ...tab, configured: true, serverName: tab.name, version: 'CS1.0.43' };
              if (operation === 'CloudStatus') return { available: id === 'sample-store-a', shares: [{ id: 's', upload: true }] };
              if (operation === 'Shares') return [];
              if (operation === 'Transfers') return [];
              return null;
            }
            calls.push(['root', method]);
            if (method === 'ListTransfers') return [];
            return null;
          };
        },
      }) } };
    },
  });
  const w = dom.window;
  const $ = (id) => w.document.getElementById(id);
  const frames = () => [...$('storageTabStage').querySelectorAll('iframe')];
  const picker = (type) => $('storagePickerForm').dispatchEvent(new w.Event(type, { bubbles: true, cancelable: true }));
  try {
    await waitFor(() => !$('storageTabsBar').hidden, 'shell did not start');
    assert.equal($('storageTabEmpty').hidden, false);
    $('storageAddFirst').click();
    await waitFor(() => $('storagePickerList').querySelectorAll('input').length === 2, 'picker did not show both targets');
    assert.doesNotMatch($('storagePickerList').textContent, /192\.168/);
    const [known, first] = $('storagePickerList').querySelectorAll('input');
    known.click();
    assert.equal($('storagePickerOpen').textContent, '打开所选');
    first.click();
    assert.equal($('storagePickerOpen').textContent, '申请连接');
    picker('submit');
    await waitFor(() => frames().length === 2 && frames().every((f) => f.contentWindow?.storageTabs?.isFrame), 'both iframes should open');
    await waitFor(() => calls.some(([id, method]) => id === 'sample-store-a' && method === 'GetState'), 'second tab should probe independently');
    const requests = calls.find(([m]) => m === 'OpenStorageTabs')[1];
    assert.deepEqual(requests.map((t) => t.installId), ['sample-store-b', 'sample-store-a']);
    assert.deepEqual(requests[1].discoveredHosts, ['192.168.80.135']);
    assert.equal(calls.some(([ctx, m]) => ctx === 'root' && m === 'GetState'), false);
    await waitFor(() => /STORE-A云端可用/.test($('storageTabList').textContent), 'offline tab with cloud access should show 云端可用');

    const [zf, china] = frames();
    const fileQuery = zf.contentDocument.getElementById('fileQ');
    fileQuery.value = 'STORE-B 搜索历史';
    const tabButtons = $('storageTabList').querySelectorAll('[role="tab"]');
    tabButtons[1].click();
    await waitFor(() => china.parentElement.hidden === false, 'second tab did not activate');
    assert.equal(zf.parentElement.hidden, true);
    assert.equal(frames()[0], zf);
    assert.equal(fileQuery.value, 'STORE-B 搜索历史');
    await zf.contentWindow.storageTabs.api.Files('late-zf-request');
    assert.deepEqual(calls.at(-1), ['sample-store-b', 'Files', ['late-zf-request']]);
    await china.contentWindow.storageTabs.api.Files('china-request');
    assert.deepEqual(calls.at(-1), ['sample-store-a', 'Files', ['china-request']]);

    emit('storage-event', { id: 'sample-store-a', name: 'toast', data: { msg: '仅 STORE-A', err: false } });
    assert.equal(china.contentDocument.getElementById('toast').textContent, '仅 STORE-A');
    assert.notEqual(zf.contentDocument.getElementById('toast').textContent, '仅 STORE-A');
    assert.equal($('tray').classList.contains('collapsed'), false);
    emit('transfer', { id: 'upload-zf', name: 'a.txt', serverName: 'STORE-B', storageTabId: 'sample-store-b', kind: 'upload', state: 'running' });
    await waitFor(() => $('trayBody').textContent.includes('[STORE-B] a.txt'), 'shared tray did not show storage and progress');
    assert.equal(china.contentDocument.getElementById('trayBody').textContent.includes('a.txt'), false);

    const file = new china.contentWindow.File(['contents'], 'attachment.txt');
    assert.equal(china.contentWindow.storageTabs.resolveDrop([file]), true);
    tabButtons[0].click();
    await waitFor(() => zf.parentElement.hidden === false, 'first tab did not reactivate');
    emit('wails:file-drop', resolvedDrops[0].id, 0, ['C:\\attachment.txt']);
    await waitFor(() => calls.some(([id, method]) => id === 'sample-store-a' && method === 'DropUpload'), 'drop lost its original storage tab');
    assert.equal(calls.some(([id, method]) => id === 'sample-store-b' && method === 'DropUpload'), false);

    $('storageTabList').querySelector('.storage-tab-close').click();
    assert.equal(w.document.activeElement, $('storageDisconnectCancel'));
    $('storageDisconnectCancel').click();
    assert.equal(calls.some(([m]) => m === 'DisconnectStorageTab'), false);
    $('storageTabList').querySelector('.storage-tab-close').click();
    $('storageDisconnectForm').dispatchEvent(new w.Event('submit', { cancelable: true }));
    await waitFor(() => frames().length === 1, 'confirmed tab did not close');
    assert.equal(frames()[0], china);
    assert.equal(china.parentElement.hidden, false);

    $('storageAdd').click();
    $('storageManualHost').value = '10.0.0.42';
    $('storageManualHost').dispatchEvent(new w.Event('input'));
    $('storageManualBackups').value = '192.168.70.42，192.168.80.42';
    $('storageManualBackups').dispatchEvent(new w.Event('input'));
    picker('submit');
    await waitFor(() => frames().length === 2 && frames()[1].contentWindow?.storageTabs?.isFrame,
      'manual endpoint did not open new tab');
    const manual = calls.filter(([m]) => m === 'OpenStorageTabs').at(-1)[1][0];
    assert.equal(manual.host, '10.0.0.42');
    assert.deepEqual(manual.backupHosts, ['192.168.70.42', '192.168.80.42']);
    $('storageAdd').click();
    $('storageManualHost').value = manual.host;
    $('storageManualHost').dispatchEvent(new w.Event('input'));
    assert.equal($('storageManualBackups').value, '192.168.70.42, 192.168.80.42');
    $('storageManualBackups').value = '';
    $('storageManualBackups').dispatchEvent(new w.Event('input'));
    picker('submit');
    await waitFor(() => !$('storagePicker').open, 'saving cleared backup addresses did not finish');
    assert.deepEqual(calls.filter(([m]) => m === 'OpenStorageTabs').at(-1)[1][0].backupHosts, []);
    console.log('storage tabs jsdom ok');
  } finally {
    w.close();
  }
};

if (require.main === module) module.exports().catch((error) => { console.error(error); process.exitCode = 1; });
