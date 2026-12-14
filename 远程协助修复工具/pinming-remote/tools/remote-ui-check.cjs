// Run with node tools/remote-ui-check.cjs; uses the workspace's existing jsdom.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { JSDOM } = require(process.env.JSDOM_MODULE || '../../pinming-projects/tools/jsdom/node_modules/jsdom');
const root = path.resolve(__dirname, '../cmd/assist/frontend/dist');
const html = fs.readFileSync(path.join(root, 'index.html'), 'utf8');
const script = fs.readFileSync(path.join(root, 'remote.js'), 'utf8');
const tick = () => new Promise(resolve => setTimeout(resolve, 10));

async function screen(state) {
  const dom = new JSDOM(html, { runScripts: 'outside-only' });
  const w = dom.window;
  const calls = [];
  const notices = [];
  const events = {};
  const api = {
    RemoteStatus: async () => state,
    CopyText: async value => { calls.push(['copy', value]); return '检测日志已复制到剪贴板'; },
    ConnectRemote: async (...args) => { calls.push(['connect', ...args]); return { ok: true, message: '已打开连接窗口，等待认证。' }; },
    PrepareRemote: async () => { calls.push(['prepare']); return { ok: false, message: '下载失败，可导入官方组件' }; },
    ImportRemote: async () => ({ ok: false, message: 'SHA256 校验失败' }),
    OpenRemote: async () => { calls.push(['open']); return { ok: true, message: '已打开远程窗口' }; },
    RemoteOfficialPage: async () => calls.push(['release']),
    RemoteSourcePage: async () => calls.push(['source']),
  };
  w.$ = id => w.document.getElementById(id);
  w.backend = () => api;
  w.toast = text => notices.push(text);
  w.runtime = { EventsOn: (name, callback) => { events[name] = callback; } };
  const loaded = new Promise(resolve => w.addEventListener('load', resolve, { once: true }));
  w.eval(script);
  await loaded;
  await tick();
  return { dom, w, api, calls, notices, events, $: w.$ };
}

(async () => {
  const stable = await screen({ enabled: false, ready: false });
  assert.equal(stable.$('remoteNav').hidden, true, 'stable build must hide beta remote navigation');
  stable.dom.window.close();

  const missing = await screen({ enabled: true, ready: false, version: '1.5.0', message: '请先准备组件' });
  assert.equal(missing.$('remoteNav').hidden, false, 'remote entry is independent of activation');
  assert.equal(missing.$('remoteConnect').disabled, true);
  assert.equal(missing.$('remoteOpen').disabled, true);
  missing.$('remotePrepare').click();
  await tick();
  assert.equal(missing.$('remotePrepare').disabled, false, 'download failure must allow retry');
  assert.match(missing.$('remoteMessage').textContent, /下载失败/);
  assert.equal(missing.$('remoteProgressBox').hidden, true);
  missing.$('remoteImport').click();
  await tick();
  assert.match(missing.$('remoteMessage').textContent, /SHA256/);
  assert.equal(missing.$('remoteConnect').disabled, true, 'invalid import must not enable control');
  missing.dom.window.close();

  const ready = await screen({ enabled: true, ready: true, id: '123456789', version: '1.5.0', message: '组件已校验' });
  assert.equal(ready.$('remoteLocalID').value, '123456789');
  assert.equal(ready.$('remoteConnect').disabled, false);
  assert.doesNotMatch(ready.$('remotePill').textContent, /已连接|在线/, 'reading ID must not claim connectivity');
  ready.$('remoteCopy').click();
  await tick();
  assert.deepEqual(ready.calls.pop(), ['copy', '123456789']);
  ready.$('remotePeerID').value = '987 654 321';
  ready.$('remoteForm').dispatchEvent(new ready.w.Event('submit', { bubbles: true, cancelable: true }));
  await tick();
  assert.deepEqual(ready.calls.pop(), ['connect', '987 654 321', 'consent']);
  assert.match(ready.$('remoteMessage').textContent, /等待认证/, 'launch is not an authenticated session');
  ready.w.document.querySelector('input[value="password"]').click();
  assert.equal(ready.$('remoteConnect').textContent, '连接并输入密码');
  ready.$('remoteForm').dispatchEvent(new ready.w.Event('submit', { bubbles: true, cancelable: true }));
  await tick();
  assert.deepEqual(ready.calls.pop(), ['connect', '987 654 321', 'password']);
  assert.equal(ready.w.document.querySelectorAll('#pageRemote input[type="password"]').length, 0, 'password entry belongs to native authentication');
  ready.api.CopyText = async () => '复制失败: clipboard unavailable';
  ready.$('remoteCopy').click();
  await tick();
  assert.match(ready.$('remoteMessage').textContent, /复制失败/);

  let finish;
  ready.api.ConnectRemote = () => new Promise(resolve => { finish = resolve; });
  ready.$('remoteForm').dispatchEvent(new ready.w.Event('submit', { cancelable: true }));
  assert.equal(ready.$('remoteConnect').disabled, true);
  finish({ ok: false, message: '对方设备码无效' });
  await tick();
  assert.equal(ready.$('remoteConnect').disabled, false);
  assert.match(ready.$('remoteMessage').textContent, /无效/);
  ready.api.RemoteStatus = async () => { throw new Error('backend failed'); };
  ready.$('remoteRefresh').click();
  await tick();
  assert.equal(ready.$('remoteLocalID').value, '', 'failed refresh cannot expose stale ID as current');
  assert.equal(ready.$('remoteConnect').disabled, true);
  assert.equal(ready.$('remotePill').textContent, '检查失败');
  ready.dom.window.close();
  console.log('Remote UI checks passed: stable isolation, independent entry, setup failures, consent/password flows, clipboard errors, state recovery.');
})().catch(err => { console.error(err); process.exitCode = 1; });
