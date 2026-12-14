'use strict';
const fs = require('fs');
const path = require('path');
const { JSDOM } = require('jsdom');

const dist = path.join(__dirname, 'dist');
const html = fs.readFileSync(path.join(dist, 'index.html'), 'utf8')
  .replace(/<script src="app.js"><\/script>/, '');
const js = fs.readFileSync(path.join(dist, 'app.js'), 'utf8');
const css = fs.readFileSync(path.join(dist, 'style.css'), 'utf8');

function mockApi(box) {
  box = box || { discoverN: 0, ztPhase: 'ready' };
  return new Proxy({}, {
    get(target, name) {
      if (Object.prototype.hasOwnProperty.call(target, name)) return target[name];
      return async (...args) => {
        if (name === 'GetState') return { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库', catalogRev: box.catalogRev || 0 };
        if (name === 'SearchCatalog') return box.catalog || { rev: box.catalogRev || 0, items: [] };
        if (name === 'Projects') return box.projects || [];
        if (name === 'Files') return box.files || null;
        if (name === 'ScanList') return box.scanList || [];
        if (name === 'Shares') return box.shares || [{
          id: 's1', name: '示例公司甲', types: ['结算审核', '预算编制'],
          categories: ['初审'], canUpload: true, canCreateProject: true, canDownload: true,
        }];
        if (name === 'MyTasks') return [];
        if (name === 'WindowPrefs') return { closeAction: 'ask' };
        if (name === 'DriveSettings') return { loggedIn: true };
        if (name === 'AccountStatus') return { loggedIn: false, user: {} };
        if (name === 'ZTConnStatus') return { phase: box.ztPhase, hint: '已就绪', ips: ['10.0.0.2'] };
        if (name === 'Discover') {
          box.discoverN = (box.discoverN || 0) + 1;
          if (box.discoverErr) throw new Error(box.discoverErr);
          if (box.peers) return box.peers;
          return [{ serverName: '库', host: '10.0.0.1', apiPort: 7820, version: '1.0.63' }];
        }
        if (name === 'Connect') {
          box.connects = box.connects || [];
          box.connects.push(args);
          return { status: 'ok', configured: true, host: args[0], port: args[1], serverName: args[0], message: '' };
        }
        if (name === 'ServerList') return box.servers || null;
        if (name === 'CancelTransfer') {
          box.cancels = box.cancels || [];
          box.cancels.push(args[0]);
          return null;
        }
        if (name === 'SwitchServer') {
          box.switches = box.switches || [];
          box.switches.push(args);
          return { status: 'ok', configured: true, host: args[1], port: args[2], serverName: '二号库', message: '' };
        }
        if (name === 'PlaceSettings') return { places: [] };
        if (name === 'PlaceDoctor') return { checks: [] };
        return null;
      };
    },
  });
}

function load(width, height, box) {
  box = box || { discoverN: 0, ztPhase: 'ready' };
  const dom = new JSDOM(html, {
    url: 'http://localhost/',
    pretendToBeVisual: true,
    runScripts: 'dangerously',
  });
  const w = dom.window;
  Object.defineProperty(w, 'innerWidth', { value: width, configurable: true });
  Object.defineProperty(w, 'innerHeight', { value: height, configurable: true });
  w.go = { main: { App: mockApi(box) } };
  w.__box = box;
  w.runtime = { EventsOn() {}, OnFileDrop() {} };
  w.confirm = () => true;
  w.prompt = () => '';
  w.alert = () => {};
  const style = w.document.createElement('style');
  style.textContent = css;
  w.document.head.appendChild(style);
  const script = w.document.createElement('script');
  script.textContent = js + '\nwindow.S=S;window.setView=setView;window.openConn=openConn;window.setOfflineMask=setOfflineMask;window.refreshZT=refreshZT;window.renderFiles=renderFiles;window.loadMembers=loadMembers;window.scanPeers=scanPeers;window.renderJobsNow=renderJobsNow;window.connectTo=connectTo;window.applyFindBox=applyFindBox;window.filterFind=filterFind;window.clearZtPoll=function(){if(ztPoll){clearInterval(ztPoll);ztPoll=null;}if(peerPoll){clearInterval(peerPoll);peerPoll=null;}};';
  w.document.body.appendChild(script);
  return w;
}

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

function runAt(width, height) {
  const w = load(width, height);
  const $ = (id) => w.document.getElementById(id);

  w.setView('files');
  assert(w.S.view === 'files', 'files view');
  assert($('taskPage').hidden, 'task page hidden on files');
  assert($('settingsPage').hidden, 'settings hidden on files');

  w.setView('tasks');
  assert(w.S.view === 'tasks', 'tasks view');
  assert(!$('taskPage').hidden, 'task page shown');
  assert(w.document.body.classList.contains('view-tasks'), 'view-tasks class');
  assert(w.getComputedStyle($('taskPage')).height === '100%', width + ' task page height');
  assert(w.getComputedStyle($('taskPage').querySelector('.page-scroll')).maxHeight !== '52vh', 'task scroll not 52vh');

  w.setView('settings', 'window');
  assert(w.S.view === 'settings', 'settings view');
  assert(!$('settingsPage').hidden, 'settings shown');
  assert($('set-window') && !$('set-window').hidden, 'window tab');
  assert(!$('setBody').classList.contains('set-body'), 'setBody dropped dialog class');
  const pageH = w.getComputedStyle($('settingsPage')).height;
  const bodyMax = w.getComputedStyle($('setBody')).maxHeight;
  assert(pageH === '100%', width + 'x' + height + ' settings height ' + pageH);
  assert(!bodyMax || bodyMax === 'none' || bodyMax === '0px', width + ' settings body max ' + bodyMax);

  w.openConn();
  assert(w.S.view === 'settings', 'conn stays on settings');
  assert(w.S.setTab === 'conn', 'conn tab');
  assert(!$('set-conn').hidden, 'conn pane visible');

  w.S.state = { configured: false, status: 'offline', host: '', port: 7820, machine: 'pc', user: 'u', message: '' };
  w.openConn();
  assert(!$('set-conn').hidden, 'first run opens conn tab');

  w.setView('settings', 'window');
  w.S.state = { status: 'offline', configured: true, host: '10.0.0.1' };
  w.setOfflineMask(true, '储存端已下线');
  assert($('offlineMask').hidden, 'offline mask hidden on settings');

  w.setView('files');
  w.setOfflineMask(true, '储存端已下线');
  assert(!$('offlineMask').hidden, 'offline mask on files');
  assert(w.getComputedStyle(w.document.querySelector('.top')).position === 'relative', 'storage toolbar owns a stacking context');
  assert(Number(w.getComputedStyle(w.document.querySelector('.top')).zIndex) > Number(w.getComputedStyle($('offlineMask')).zIndex), 'storage switch dropdown stays above offline mask');

  w.S.share = {
    id: 's1', name: '示例公司甲', types: ['结算审核', '预算编制'],
    categories: ['初审'], canUpload: true, canCreateProject: true,
  };
  w.S.shares = [w.S.share];
  $('btnNewProject').disabled = false;
  $('btnNewProject').click();
  assert(!$('dlgProject').hidden, 'new project dialog');
  assert(!$('npTypeRow').hidden, 'type row required');
  w.document.querySelectorAll('#npTypes .chip').forEach((c) => c.classList.remove('on'));
  $('npName').value = '测试';
  return $('btnNpOK').onclick().then(async () => {
    await flush();
    assert($('toast').textContent.indexOf('业务类型') >= 0, 'must pick type: ' + $('toast').textContent);
    w.setView('files');
    if (w.clearZtPoll) w.clearZtPoll();
    await flush();
    w.close();
  });
}

async function flush() {
  await new Promise((r) => setTimeout(r, 30));
}

async function runDiscover() {
  const box = { discoverN: 0, ztPhase: 'need-join' };
  const w = load(1024, 700, box);
  await flush();
  const base = box.discoverN;
  w.setView('settings', 'conn');
  await flush();
  assert(box.discoverN === base, '未就绪不应查找: ' + box.discoverN);
  box.ztPhase = 'ready';
  await w.refreshZT();
  assert(box.discoverN === base + 1, '就绪后应自动查找一次: ' + box.discoverN);
  await w.refreshZT();
  assert(box.discoverN === base + 1, '轮询不应重复查找: ' + box.discoverN);
  w.setView('settings', 'window');
  w.setView('settings', 'conn');
  await flush();
  assert(box.discoverN === base + 2, '再次进入应再查找: ' + box.discoverN);
  w.setView('files');
  if (w.clearZtPoll) w.clearZtPoll();
  await flush();
  w.close();
}

async function runAcl() {
  const w = load(1280, 800);
  w.S.me = { role: 'member', accountId: 1 };
  w.S.driveOn = false;
  w.S.recycleOn = false;
  w.S.viewMode = 'details';
  w.S.share = { id: 's1', name: '示例公司甲', kind: 'project', canUpload: true, canDownload: true };
  w.S.project = { id: 'p1', name: '测试', categories: ['初审'] };
  w.S.files = [{ id: 'f1', name: 'a.txt', size: 10, modTime: '2026-10-13 16:06:30', versions: 1, isDir: false }];
  w.S.category = '';
  w.S.catPath = '';
  w.renderFiles();
  const memberHtml = w.document.getElementById('fileArea').innerHTML;
  assert(memberHtml.indexOf('历史版本') < 0, '普通成员不应看到历史版本列');
  w.S.me = { role: 'owner', accountId: 7 };
  w.renderFiles();
  const ownerHtml = w.document.getElementById('fileArea').innerHTML;
  assert(ownerHtml.indexOf('历史版本') >= 0, '管理员应看到历史版本列');

  let failMembers = false;
  w.go.main.App.MembersJSON = async () => {
    if (failMembers) throw new Error('储存端版本过旧，不支持该功能，请先升级储存端');
    return JSON.stringify({
      myRole: 'owner', ownerName: 'sample_owner', ownerId: 7,
      members: [{ accountId: 7, name: 'sample_owner', role: 'owner', machines: 'PC' }],
      pending: [{ id: 'd1', name: '示例成员丙', machine: 'LAP' }],
      unverified: [], shares: [], deputyIds: [],
    });
  };
  await w.loadMembers();
  assert(w.document.getElementById('memRoleLine').textContent.indexOf('sample_owner') >= 0, '应显示管理员');
  failMembers = true;
  await w.loadMembers();
  assert(w.document.getElementById('memRoleLine').textContent === '', '失败后应清空角色说明');
  assert(!w.document.getElementById('memRows').querySelector('input'), '失败后不应留下勾选框');
  assert(w.document.getElementById('btnMemBatch').disabled, '失败后批量按钮应禁用');
  w.setView('files');
  if (w.clearZtPoll) w.clearZtPoll();
  await flush();
  w.close();
}

async function runPeers() {
  const cur = { serverName: '库', host: '10.0.0.1', apiPort: 7820, version: '1.0.64' };
  const other = { serverName: '示例用户甲', host: '10.0.0.9', apiPort: 7820, version: '1.0.59' };
  const only = { discoverN: 0, ztPhase: 'ready', peers: [cur] };
  const w1 = load(1024, 700, only);
  await flush();
  w1.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  await w1.scanPeers();
  assert(!w1.document.getElementById('connText').classList.contains('on'), '只有当前这台时不可点');
  assert(w1.document.getElementById('connOthers').hidden, '只有当前这台时不显示还有');

  const many = { discoverN: 0, ztPhase: 'ready', peers: [cur, other], connects: [] };
  const w2 = load(1280, 800, many);
  await flush();
  w2.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  await w2.scanPeers();
  assert(w2.document.getElementById('connOthers').textContent === '还有 1 台', w2.document.getElementById('connOthers').textContent);
  w2.document.getElementById('connText').click();
  const menu = w2.document.getElementById('connMenu');
  assert(!menu.hidden, '菜单应打开');
  assert(menu.querySelector('.cur').textContent.indexOf('当前') >= 0, '当前行');
  const alt = menu.querySelector('button[data-host="10.0.0.9"]');
  alt.click();
  await flush();
  assert(many.connects.length === 1 && many.connects[0][0] === '10.0.0.9', '应连到另一台');

  const blocked = { discoverN: 0, ztPhase: 'ready', peers: [cur, other], connects: [] };
  const w3 = load(1024, 700, blocked);
  await flush();
  w3.confirm = () => false;
  w3.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  w3.S.jobs.set('j1', { id: 'j1', state: 'running' });
  await w3.connectTo('10.0.0.9', 7820, '示例用户甲');
  assert(blocked.connects.length === 0, '传输中取消不应连接');

  const bad = { discoverN: 0, ztPhase: 'ready', discoverErr: '没找到储存端' };
  const w4 = load(1024, 700, bad);
  await flush();
  w4.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  w4.S.others = [{ host: '9.9.9.9', apiPort: 7820, serverName: '旧' }];
  await w4.scanPeers();
  assert(!w4.document.getElementById('connText').classList.contains('on'), '查找失败应恢复纯文字');
  assert(w4.document.getElementById('toast').className.indexOf('show') < 0, '查找失败不应弹提示');
  // 新版：按名字列出（含离线的、连过的），不显示 IP，按储存端身份切换
  const named = {
    discoverN: 0, ztPhase: 'ready', switches: [],
    servers: [
      { installId: 'A', name: '库', host: '10.0.0.1', port: 7820, current: true, online: true, known: true },
      { installId: 'B', name: '二号库', host: '10.0.0.9', port: 7820, online: true, known: true },
      { installId: 'C', name: '三号库', host: '10.0.0.7', port: 7820, online: false, known: true },
    ],
  };
  const w5 = load(1280, 800, named);
  await flush();
  w5.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库', route: 'lan' };
  await w5.scanPeers();
  assert(w5.document.getElementById('connOthers').textContent === '还有 2 台', '应列出连过的离线储存端');
  const m5 = w5.document.getElementById('connMenu');
  assert(m5.textContent.indexOf('10.0.0') < 0, '菜单不应显示 IP: ' + m5.textContent);
  assert(m5.querySelector('.cur').textContent.indexOf('局域网直连') >= 0, '当前行应显示线路');
  assert(m5.textContent.indexOf('离线') >= 0, '离线的应标出');
  m5.querySelector('button[data-id="B"]').click();
  await flush();
  assert(named.switches.length === 1 && named.switches[0][0] === 'B', '应按身份切换: ' + JSON.stringify(named.switches));
  assert(named.discoverN === 0, '有 ServerList 时不再单独广播');
  [w1, w2, w3, w4, w5].forEach((w) => {
    w.setView('files');
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  });
}

// 上传进度刷得很快时「取消」也要点得中：按钮不能在按下和松开之间被换掉
async function runCancelClick() {
  const box = { discoverN: 0, ztPhase: 'ready', cancels: [] };
  const w = load(1280, 800, box);
  await flush();
  w.S.jobs.set('u1', { id: 'u1', kind: 'upload', name: '大文件.mp4', state: 'running', total: 100, done: 1, percent: 1 });
  w.renderJobsNow();
  const btn = w.document.querySelector('#trayBody [data-cancel="u1"]');
  assert(btn, '应有取消按钮');
  btn.dispatchEvent(new w.MouseEvent('mousedown', { bubbles: true }));
  for (let i = 2; i < 50; i++) { // 模拟按下鼠标期间来了一串进度
    w.S.jobs.set('u1', { id: 'u1', kind: 'upload', name: '大文件.mp4', state: 'running', total: 100, done: i, percent: i, speed: 1e8 });
    w.renderJobsNow();
  }
  assert(w.document.contains(btn), '进度刷新不应换掉取消按钮');
  assert(w.document.querySelector('#trayBody .st').textContent.indexOf('49') >= 0, '进度文字应已更新');
  btn.dispatchEvent(new w.MouseEvent('mouseup', { bubbles: true }));
  btn.click();
  assert(box.cancels.length === 1 && box.cancels[0] === 'u1', '取消应生效: ' + JSON.stringify(box.cancels));
  assert(w.document.querySelector('#trayBody .job').className.indexOf('canceled') >= 0, '界面应马上显示已取消');
  assert(!w.document.querySelector('#trayBody [data-cancel="u1"]'), '已取消后不再显示取消按钮');
  if (w.clearZtPoll) w.clearZtPoll();
  w.close();
}

async function runFind() {
  const old = load(1024, 700, { discoverN: 0, ztPhase: 'ready', catalogRev: 0 });
  await flush();
  assert(old.document.getElementById('findBox').hidden, '旧储存端不显示全局搜索');
  old.setView('files');
  if (old.clearZtPoll) old.clearZtPoll();
  old.close();

  const hit = {
    kind: 'project', shareId: 's1', shareName: '示例公司甲', projectId: 'p1', projectName: '示例工程',
    type: '结算审核', category: '初审', rel: '', name: '结算书.docx', fileId: 'f1',
  };
  const box = {
    discoverN: 0, ztPhase: 'ready', catalogRev: 2,
    catalog: { rev: 2, items: [hit] },
    projects: [{ id: 'p1', name: '示例工程', categories: ['初审'] }],
    files: [{ id: 'f1', name: '结算书.docx', isDir: false }],
  };
  const w = load(1280, 800, box);
  await flush();
  const boxEl = w.document.getElementById('findBox');
  assert(!boxEl.hidden, '有目录版本时应显示搜索框');
  const input = w.document.getElementById('findQ');
  input.value = '结算';
  input.dispatchEvent(new w.Event('input'));
  const menu = w.document.getElementById('findMenu');
  assert(!menu.hidden, '应弹出结果');
  assert(menu.textContent.indexOf('结算书.docx') >= 0, menu.textContent);
  menu.querySelector('button').click();
  await flush();
  assert(w.S.project && w.S.project.id === 'p1', '应打开对应项目');
  assert(w.S.category === '初审', '应进入初审');
  assert(w.S.selected.has('f1'), '应选中文件');

  w.S.catalog = [{ name: '旧' }];
  w.applyFindBox({ status: 'ok', catalogRev: 2, host: '10.9.9.9', port: 7820 });
  assert(w.S.catalog.length === 0, '换储存端应清掉目录');
  await flush();
  w.setView('files');
  if (w.clearZtPoll) w.clearZtPoll();
  w.close();

  const scanHit = {
    kind: 'scan', shareId: 'scan1', shareName: '扫描文件夹',
    rel: '扫描文件', name: '合同.pdf', fileId: 'scan-file',
  };
  const sb = {
    discoverN: 0, ztPhase: 'ready', catalogRev: 3,
    catalog: { rev: 3, items: [scanHit] },
    shares: [{ id: 'scan1', name: '扫描文件夹', kind: 'scan', canDownload: true, canUpload: true }],
    scanList: [{ id: 'scan-file', name: '合同.pdf', isDir: false }],
  };
  const ws = load(1024, 700, sb);
  await flush();
  const sq = ws.document.getElementById('findQ');
  sq.value = '合同';
  sq.dispatchEvent(new ws.Event('input'));
  const sm = ws.document.getElementById('findMenu');
  assert(sm.textContent.indexOf('扫描文件夹 / 扫描文件 / 合同.pdf') >= 0, sm.textContent);
  sm.querySelector('button').click();
  await flush();
  assert(ws.S.scanPath === '扫描文件', '应打开扫描父路径: ' + ws.S.scanPath);
  assert(ws.S.selected.has('scan-file'), '应选中扫描文件');
  ws.setView('files');
  if (ws.clearZtPoll) ws.clearZtPoll();
  ws.close();
}

(async () => {
  await runAt(1024, 700);
  await runAt(1280, 800);
  await runDiscover();
  await runAcl();
  await runPeers();
  await runCancelClick();
  await runFind();
  await require('../../../tools/test-registration-email.cjs')();
  console.log('client jsdom ok');
  process.exit(0);
})().catch((e) => {
  console.error(e.stack || e);
  process.exit(1);
});
