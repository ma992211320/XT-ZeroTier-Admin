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
        if (name === 'GetState') return { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库', catalogRev: box.catalogRev || 0, catalogQuery: !!box.catalogQuery };
        if (name === 'SearchCatalogFor') return box.catalogFor?.(...args);
        if (name === 'SearchCatalog') return typeof box.catalog === 'function' ? box.catalog() : box.catalog || { rev: box.catalogRev || 0, items: [] };
        if (name === 'Projects') return box.projectLists?.[args[0]] || box.projects || [];
        if (name === 'Files') return typeof box.files === 'function' ? box.files(...args) : box.files || null;
        if (name === 'DriveList') return box.drive || null;
        if (name === 'CloudStatus') return { available: false };
        if (name === 'ScanList') return typeof box.scanList === 'function' ? box.scanList(...args) : box.scanList || [];
        if (name === 'ScanFolderCount' && box.scanFolderCount) return box.scanFolderCount(...args);
        if (name === 'Shares') return box.shares || [{
          id: 's1', name: '示例公司甲', types: ['结算审核', '预算编制'],
          categories: ['初审'], canUpload: true, canCreateProject: true, canDownload: true,
        }];
        if (name === 'MyTasks') return [];
        if (name === 'WindowPrefs') return { closeAction: 'ask' };
        if (name === 'DriveSettings') return { loggedIn: true };
        if (name === 'AccountStatus') return box.account || { loggedIn: false, user: {} };
        if (name === 'ZTConnStatus') {
          const ips = box.ztIPs || ['10.0.0.2'];
          return { phase: box.ztPhase, hint: box.ztPhase === 'ready' ? '本机 ZeroTier 地址：' + ips.join('、') : '等待加入网络', ips };
        }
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
  w.__events = {};
  w.runtime = { EventsOn(name, callback) { w.__events[name] = callback; }, OnFileDrop() {} };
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
  box.ztIPs = ['192.168.70.242', '192.168.80.242', '10.60.1.242'];
  await w.refreshZT();
  const conn = w.document.getElementById('set-conn').textContent;
  assert((conn.match(/本机 ZeroTier 地址：/g) || []).length === 1, '本机地址只显示一遍');
  assert(conn.includes(box.ztIPs.join('、')), '保留所有 ZeroTier 地址');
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

async function runDiscoveryHistory() {
  const zf = { installId: 'sample-store-b', serverName: 'STORE-B', host: '10.60.1.81', apiPort: 7820, version: 'CS1.0.41' };
  const china = { serverName: 'STORE-A', host: '192.168.70.138', apiPort: 7820, version: 'CS1.0.41' };
  const box = { ztPhase: 'ready', peers: [zf, china], servers: [], connects: [] };
  const w = load(1024, 700, box);
  const $ = (id) => w.document.getElementById(id);
  const rows = () => [...$('foundList').querySelectorAll('.item')];
  const discover = () => $('btnDiscover').onclick();
  try {
    await flush();
    w.setView('settings', 'conn');
    await flush();
    assert(rows().length === 2 && rows().every((r) => r.textContent.includes('本次已响应')), '首次应保留两台应答');

    box.peers = [{ ...china, installId: 'sample-store-a' }];
    await discover();
    assert(rows().length === 2 && rows()[0].textContent.includes('本次未响应') &&
      rows()[1].textContent.includes('本次已响应'), '部分应答要保留旧条目，并合并同地址的安装 ID');
    assert($('discoverNote').textContent === '找到 2 台，本次 1 台响应', '应区分总台数和本次响应台数');

    box.peers = [{ ...china, installId: 'sample-store-a', host: '192.168.70.140' }, zf];
    await discover();
    assert(rows().map((r) => r.dataset.host).join(',') === '10.60.1.81,192.168.70.140',
      '地址更新应按安装 ID 合并，保留已有顺序');

    box.peers = [
      { ...china, installId: 'sample-store-a', host: '192.168.70.141' },
      { ...china, installId: 'sample-store-a', host: '192.168.70.140' },
      { ...zf, installId: 'zf-reinstalled' },
    ];
    await discover();
    assert(rows().map((r) => r.dataset.host).join(',') === '10.60.1.81,192.168.70.140',
      '同次多个地址优先保留上次地址，同地址重装只保留一条');
    assert(w.S.foundServers[0].installId === 'zf-reinstalled', '同地址的新安装 ID 应替换旧 ID');

    box.peers = [];
    await discover();
    assert(rows().length === 2 && rows().every((r) => r.textContent.includes('本次未响应')), '无应答应保留两台');

    box.discoverErr = '查找失败';
    await discover();
    assert(rows().length === 2 && $('foundList').querySelector('.banner').textContent === '查找失败',
      '错误应保留可选条目和错误提示');
    rows()[0].click();
    await flush();
    assert(box.connects.length === 1 && box.connects[0][0] === zf.host, '本次未响应的条目仍可选择连接');
  } finally {
    w.clearZtPoll();
    w.close();
  }

  const firstUse = { ztPhase: 'ready', peers: [zf], servers: [], connects: [] };
  const first = load(1024, 700, firstUse);
  try {
    await flush();
    first.S.state = { configured: false };
    first.setView('settings', 'conn');
    await flush();
    assert(firstUse.connects.length === 1 && firstUse.connects[0][0] === zf.host,
      '首次使用只有一台应答时仍应自动申请连接');
  } finally {
    first.clearZtPoll();
    first.close();
  }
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
      myRole: 'owner', ownerName: 'sample-owner', ownerId: 7,
      members: [{ accountId: 7, name: 'sample-owner', role: 'owner', machines: 'PC' }],
      pending: [{ id: 'd1', name: '测试用户乙', machine: 'LAP' }],
      unverified: [], shares: [], deputyIds: [],
    });
  };
  await w.loadMembers();
  assert(w.document.getElementById('memRoleLine').textContent.indexOf('sample-owner') >= 0, '应显示管理员');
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
  const other = { serverName: '测试用户甲', host: '10.0.0.9', apiPort: 7820, version: '1.0.59' };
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
  assert(alt.querySelector('.sub').textContent.includes('已发现'), '广播应答应显示已发现');
  alt.click();
  await flush();
  assert(many.connects.length === 1 && many.connects[0][0] === '10.0.0.9', '应连到另一台');

  const blocked = { discoverN: 0, ztPhase: 'ready', peers: [cur, other], connects: [] };
  const w3 = load(1024, 700, blocked);
  await flush();
  w3.confirm = () => false;
  w3.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  w3.S.jobs.set('j1', { id: 'j1', state: 'running' });
  await w3.connectTo('10.0.0.9', 7820, '测试用户甲');
  assert(blocked.connects.length === 0, '传输中取消不应连接');

  const bad = { discoverN: 0, ztPhase: 'ready', discoverErr: '没找到储存端' };
  const w4 = load(1024, 700, bad);
  await flush();
  w4.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' };
  w4.S.others = [{ host: '9.9.9.9', apiPort: 7820, serverName: '旧' }];
  await w4.scanPeers();
  assert(!w4.document.getElementById('connText').classList.contains('on'), '查找失败应恢复纯文字');
  assert(w4.document.getElementById('toast').className.indexOf('show') < 0, '查找失败不应弹提示');
  // 按名字列出已发现和曾连接的储存端，按储存端身份切换。
  const named = {
    discoverN: 0, ztPhase: 'ready', switches: [],
    servers: [
      { installId: 'A', name: '库', host: '10.0.0.1', port: 7820, current: true, online: true, known: true },
      { installId: 'B', name: '二号库', host: '10.0.0.9', port: 7820, online: false, discovered: true, known: true },
      { installId: 'C', name: '三号库', host: '10.0.0.7', port: 7820, online: false, known: true },
    ],
  };
  const w5 = load(1280, 800, named);
  await flush();
  w5.S.state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, serverName: '库', route: 'lan' };
  await w5.scanPeers();
  assert(w5.document.getElementById('connOthers').textContent === '还有 2 台', '应列出已发现和曾连接的储存端');
  const m5 = w5.document.getElementById('connMenu');
  assert(m5.textContent.indexOf('10.0.0') < 0, '菜单不应显示 IP: ' + m5.textContent);
  assert(m5.querySelector('.cur').textContent.indexOf('局域网直连') >= 0, '当前行应显示线路');
  const discovered = m5.querySelector('button[data-id="B"]');
  assert(discovered.querySelector('.sub').textContent === '已发现', 'UDP 发现不能显示为在线');
  assert(!discovered.disabled, '已发现的储存端应能选择连接');
  assert(m5.querySelector('button[data-id="C"] .sub').textContent === '未验证', '未探测的储存端应显示未验证');
  discovered.click();
  await flush();
  assert(named.switches.length === 1 && named.switches[0][0] === 'B', '应按身份切换: ' + JSON.stringify(named.switches));
  assert(named.discoverN === 0, '有 ServerList 时不再单独广播');
  w5.applyConnUI({ status: 'ok', configured: true, host: '10.60.1.81', port: 7820, serverName: 'STORE-B' });
  w5.S.state = { status: 'offline', configured: true, host: '10.60.1.81', port: 7820 };
  await w5.refreshCloudAvailability(false);
  w5.applyConnUI(w5.S.state);
  assert(w5.document.getElementById('connText').textContent === '储存端已下线（STORE-B）', '同一目标掉线时应保留其名称');
  assert(w5.document.getElementById('offlineMaskText').textContent === '储存端已下线', '离线遮罩应显示储存端已下线');
  w5.S.state = { status: 'offline', configured: true, host: '192.168.70.138', port: 7820 };
  await w5.refreshCloudAvailability(false);
  w5.applyConnUI(w5.S.state);
  assert(w5.document.getElementById('connText').textContent === '储存端已下线（192.168.70.138）', '切换后应显示新目标的地址');
  w5.S.state = { status: 'offline', configured: true, host: '10.60.1.81', port: 7821 };
  await w5.refreshCloudAvailability(false);
  w5.applyConnUI(w5.S.state);
  assert(w5.document.getElementById('connText').textContent === '储存端已下线（10.60.1.81）', '端口变化后不能沿用旧端口的名称');
  await w5.afterConnect({ status: 'offline', configured: true, host: '192.168.70.138', port: 7820,
    message: '储存端已下线（192.168.70.138:7820）' }, '192.168.70.138');
  assert(w5.document.getElementById('toast').textContent === '储存端已下线（192.168.70.138）', '切换失败提示应指出实际目标');
  await w5.afterConnect({ status: 'offline', configured: true, host: '192.168.70.138', port: 7820,
    message: '储存端协议版本不一致' }, '192.168.70.138');
  assert(w5.document.getElementById('toast').textContent === '储存端协议版本不一致', '切换失败应保留具体的协议错误');
  await flush();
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
  const projectFolder = { ...hit, rel: '历年', name: '财务决算', fileId: 'dir1', isDir: true };
  const categoryFolder = { ...hit, category: '', name: '初审', fileId: 'category', isDir: true };
  const projectRoot = { ...hit, category: '', name: '示例工程', fileId: '', isDir: true, projectRoot: true };
  const driveFolder = { kind: 'drive', rel: '归档', name: '往来资料', fileId: '归档/往来资料', isDir: true };
  const box = {
    discoverN: 0, ztPhase: 'ready', catalogRev: 2,
    catalog: { rev: 2, items: [hit, projectFolder, categoryFolder, projectRoot, driveFolder] },
    projects: [{ id: 'p1', name: '示例工程', categories: ['初审'] }],
    files(...args) {
      box.lastFiles = args;
      return [{ id: 'f1', name: '结算书.docx', isDir: false }];
    },
    drive: { files: [{ path: '归档/往来资料', name: '往来资料', isDir: true }] },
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

  for (const [query, category, path] of [
    ['财务决算', '初审', '历年/财务决算'],
    ['初审', '初审', ''],
    ['示例工程', '', ''],
  ]) {
    input.value = query;
    input.dispatchEvent(new w.Event('input'));
    assert(menu.querySelector('button').textContent.includes('文件夹'), '应标明文件夹：' + query);
    menu.querySelector('button').click();
    await flush();
    assert(JSON.stringify(box.lastFiles.slice(0, 3)) === JSON.stringify(['p1', category, path]), '应直接列出目录内容：' + query);
    assert(w.S.selected.size === 0, '打开文件夹时不应选中文件');
  }

  input.value = '往来资料';
  input.dispatchEvent(new w.Event('input'));
  menu.querySelector('button').click();
  await flush();
  assert(w.S.driveOn && w.S.drivePath === '归档/往来资料', '应打开网盘目录');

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
  const scanFolder = { ...scanHit, rel: '历年', name: '财务决算', fileId: 'scan-dir', isDir: true };
  const scanDescendant = { ...scanHit, rel: '历年/财务决算', name: '合同附件.pdf', fileId: 'scan-attachment' };
  const sb = {
    discoverN: 0, ztPhase: 'ready', catalogRev: 3,
    catalog: { rev: 3, items: [scanHit, scanDescendant, scanFolder] },
    shares: [{ id: 'scan1', name: '扫描文件夹', kind: 'scan', canDownload: true, canUpload: true }],
    scanList(id, rel) {
      sb.scanRel = rel;
      return rel === '扫描文件' ? [{ id: 'scan-file', name: '合同.pdf', isDir: false }] : [];
    },
  };
  const ws = load(1024, 700, sb);
  await flush();
  const sq = ws.document.getElementById('findQ');
  sq.value = '合同.pdf';
  sq.dispatchEvent(new ws.Event('input'));
  const sm = ws.document.getElementById('findMenu');
  assert(sm.textContent.indexOf('扫描文件夹 / 扫描文件 / 合同.pdf') >= 0, sm.textContent);
  sm.querySelector('button').click();
  await flush();
  assert(ws.S.scanPath === '扫描文件', '应打开扫描父路径: ' + ws.S.scanPath);
  assert(ws.S.selected.has('scan-file'), '应选中扫描文件');
  sq.value = '财务决算';
  sq.dispatchEvent(new ws.Event('input'));
  assert(sm.querySelector('button').textContent.includes('文件夹'), '直接匹配的文件夹排在路径匹配的文件之前');
  sm.querySelector('button').click();
  await flush();
  assert(ws.S.scanPath === '历年/财务决算' && sb.scanRel === '历年/财务决算', '应加载扫描文件夹内容');
  assert(ws.S.selected.size === 0, '打开扫描文件夹时不应选中文件');
  ws.setView('files');
  if (ws.clearZtPoll) ws.clearZtPoll();
  ws.close();
}

async function runFindWhileCatalogLoads() {
  let resolveCatalog;
  let requests = 0;
  const box = {
    ztPhase: 'ready', catalogRev: 1,
    catalog: () => {
      requests++;
      return new Promise((resolve) => { resolveCatalog = resolve; });
    },
    shares: [
      { id: 's1', name: '示例公司乙', canDownload: true },
      { id: 's2', name: '其他资料', canDownload: true },
    ],
    projectLists: {
      s1: [{ id: 'p1', name: '示例公司乙结算工程', categories: [] }],
      s2: [{ id: 'p2', name: '其他项目档案', categories: [] }],
    },
    files: [],
  };
  const w = load(1280, 800, box);
  try {
    await flush();
    const input = w.document.getElementById('findQ');
    const menu = w.document.getElementById('findMenu');
    const search = (value) => {
      input.value = value;
      input.dispatchEvent(new w.Event('input'));
    };
    const state = { status: 'ok', configured: true, host: '10.0.0.1', port: 7820, catalogRev: 1 };
    w.applyFindBox(state);
    w.applyFindBox(state);
    assert(requests === 1, '轮询不能重发尚未返回的目录请求');

    search('示例公司乙');
    assert(menu.querySelector('button')?.textContent.includes('示例公司乙结算工程'), '索引未就绪也应显示已读取的项目');
    search('其他项目');
    await flush();
    assert(menu.querySelector('button')?.textContent.includes('其他项目档案'), '也能从另一个授权共享中找到项目');
    search('财务文件夹');
    assert(menu.textContent.includes('正在查找'), '索引加载期间不能显示空白或判定无结果');

    resolveCatalog({ rev: 1, items: [
      { kind: 'project', isDir: true, shareId: 's1', projectId: 'p1', category: '初审', name: '财务文件夹' },
      { kind: 'project', isDir: true, projectRoot: true, shareId: 's1', projectId: 'p1', name: '示例公司乙结算工程' },
    ] });
    await flush();
    assert(menu.querySelector('button')?.textContent.includes('财务文件夹'), '接受较慢的目录响应并显示文件夹');
    search('示例公司乙');
    assert(menu.querySelectorAll('button').length === 1, '同一个项目只显示一次');
    search('不存在的目录');
    assert(menu.textContent.includes('没有找到匹配'), '目录加载完成后明确提示没有匹配结果');
    w.applyFindBox({ ...state, catalogRev: 2 });
    resolveCatalog(null);
    await flush();
    assert(menu.textContent.includes('暂时无法完成'), '读取失败应明确提示等待重试');
    search('财务文件夹');
    assert(menu.querySelector('button')?.textContent.includes('财务文件夹'), '刷新失败不能清掉上次成功的内容');
  } finally {
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  }
}

async function runFindByKeyword() {
  const queries = [];
  const pending = new Map();
  let fullRequests = 0;
  const box = {
    ztPhase: 'ready', catalogRev: 1, catalogQuery: true,
    catalog: () => { fullRequests++; return { rev: 1, items: [] }; },
    catalogFor(query, refresh) {
      queries.push([query, refresh]);
      return new Promise((resolve) => pending.set(query, resolve));
    },
    shares: [{ id: 's1', name: '扫描文件夹', kind: 'scan', canDownload: true }],
    scanList: [
      { id: 'f1', name: '示例工程建设公示.pdf' },
      { id: 'd1', name: '示例地区定额', isDir: true },
    ],
  };
  const w = load(1280, 800, box);
  try {
    await flush();
    const input = w.document.getElementById('findQ');
    const menu = w.document.getElementById('findMenu');
    const search = (value) => { input.value = value; input.dispatchEvent(new w.Event('input')); };
    const waitDebounce = () => new Promise((resolve) => setTimeout(resolve, 300));
    search('示例工程建设');
    assert(menu.querySelector('button')?.textContent.includes('示例工程建设公示.pdf'), '当前文件名立即可搜');
    search('示例地区定额');
    assert(menu.querySelector('button')?.textContent.includes('文件夹'), '当前文件夹名称立即可搜');
    await waitDebounce();
    assert(JSON.stringify(queries) === JSON.stringify([['示例地区定额', true]]) && fullRequests === 0,
      '只请求最新关键词，触发后台刷新且不下载全量索引');
    search('示例城市');
    assert(menu.textContent.includes('正在查找'), '搜索过程中显示状态');
    await waitDebounce();

    pending.get('示例城市')({ rev: 1, refreshing: true,
      items: [{ kind: 'scan', shareId: 's1', name: '示例城市协议.docx', fileId: 'match' }] });
    await flush();
    pending.get('示例地区定额')({ rev: 1, items: [] });
    await flush();
    assert(menu.querySelector('button')?.textContent.includes('示例城市协议.docx'), '缓慢的旧查询不能覆盖新结果');
    assert(menu.textContent.includes('正在更新索引'), '旧结果与刷新进度同时显示');
    w.applyFindBox({ status: 'ok', configured: true, host: '10.0.0.1', port: 7820, catalogRev: 2, catalogQuery: true });
    assert(menu.querySelector('button')?.textContent.includes('示例城市协议.docx'), '等新版索引期间不能清空已有结果');
    await waitDebounce();
    assert(JSON.stringify(queries.at(-1)) === JSON.stringify(['示例城市', false]), '更新结果时不能再次触发刷新');
    pending.get('示例城市')({ rev: 2,
      items: [{ kind: 'scan', shareId: 's1', name: '示例城市新增文件夹', fileId: 'new', isDir: true }] });
    await flush();
    assert(menu.querySelector('button')?.textContent.includes('示例城市新增文件夹'), '刷新完成后自动显示新文件夹');
    assert(!menu.textContent.includes('正在更新索引'), '刷新完成清除进度提示');
  } finally {
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  }
}

async function runScanFolderFirstPaint() {
  let finishListing, finishCount, finishSearch;
  const calls = [];
  const entries = [
    { id: 'scan-dir', name: '档案扫描', isDir: true },
    { id: 'scan-file', name: '年度汇总.xls' },
  ];
  const box = {
    shares: [
      { id: 'projects', name: '其他共享' },
      { id: 'scan', name: '公司资料', kind: 'scan', canDownload: true },
    ],
    scanList(id, rel, query) {
      calls.push(['list', id, rel, query]);
      if (query) return new Promise(resolve => { finishSearch = resolve; });
      if (finishListing) return entries;
      return new Promise(resolve => { finishListing = resolve; });
    },
    scanFolderCount(id, rel) {
      calls.push(['count', id, rel]);
      return new Promise(resolve => { finishCount = resolve; });
    },
  };
  const w = load(1024, 700, box);
  try {
    const $ = (id) => w.document.getElementById(id);
    await flush();
    $('shareList').querySelector('[data-id="scan"]').click();
    assert($('fileArea').textContent.includes('正在读取文件夹'), '读目录期间应显示进度');
    finishListing(entries);
    await flush();
    const folders = $('projectList');
    assert(folders.textContent.includes('档案扫描'), '首屏及时显示文件夹');
    assert(!folders.textContent.includes('空'), '未统计的文件夹不得显示为空');
    assert($('fileArea').textContent.includes('年度汇总.xls'), '首屏及时显示当前层文件');
    assert(JSON.stringify(calls) === JSON.stringify([['list', 'scan', '', '']]), '打开目录只发当前层列表请求');

    const countButton = folders.querySelector('[data-scan-count]');
    countButton.click();
    assert(countButton.disabled && countButton.textContent === '统计中…', '统计中显示进度');
    assert(w.S.scanPath === '', '统计按钮不进入子目录');
    assert(JSON.stringify(calls.at(-1)) === JSON.stringify(['count', 'scan', '档案扫描']), '点击后统计所选文件夹');
    finishCount(0);
    await flush();
    assert(folders.textContent.includes('空') && !folders.querySelector('[data-scan-count]'), '真正为空时显示为空');

    $('fileQ').value = '合同';
    $('fileQ').dispatchEvent(new w.Event('input'));
    await new Promise(resolve => setTimeout(resolve, 350));
    assert(typeof finishSearch === 'function', '已发起下级搜索');
    assert(folders.textContent.includes('档案扫描'), '等待搜索结果时仍显示文件夹');
    assert($('fileArea').textContent.includes('正在搜索下级文件夹'), '下级搜索期间显示进度');
    finishSearch([{ id: 'searched', name: '合同目录', relPath: '档案扫描', isDir: true }]);
    await flush();
    assert($('fileArea').textContent.includes('合同目录'), '下级搜索结果正常显示');
    assert(!$('fileArea').querySelector('.dir-empty'), '未统计的搜索结果目录不得显示为空');
  } finally {
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  }
}

async function runScanDownloadSync() {
  const scanRequests = [];
  const box = {
    account: { loggedIn: true, user: { id: 1, username: '同步用户' } },
    shares: [
      { id: 'scan-a', name: '公司资料', kind: 'scan', canDownload: true },
      { id: 'scan-b', name: '备用档案', kind: 'scan', canDownload: true },
      { id: 'project', name: '项目共享', canDownload: true },
      { id: 'scan-restricted', name: '未授权下载', kind: 'scan' },
    ],
    projects: [{ id: 'project-test', name: '普通项目', categories: [] }],
    files: [{ id: 'project-file', name: '项目仅下载.docx' }],
    scanList(id, rel, query) {
      scanRequests.push([id, rel, query]);
      if (query) return [
        { id: 'hit', name: '合同目录', relPath: '2012-Archive', isDir: true },
        { id: 'hit-file', name: '合同.docx', relPath: '2012-Archive/合同目录', isDir: false },
      ];
      if (rel === '档案扫描') return [{ id: 'child', name: '2012-Archive', isDir: true }];
      return [{ id: 'docs', name: '档案扫描', isDir: true }, { id: 'root-file', name: '财务.xlsx', isDir: false }];
    },
  };
  const w = load(1024, 700, box);
  try {
    const $ = (id) => w.document.getElementById(id);
    const app = w.go.main.App;
    const picks = ['D:\\公司资料', 'E:\\档案'];
    const settings = {};
    const changes = [];
    const fileChanges = [];
    const localOpens = [];
    app.ScanSyncSettings = async () => JSON.parse(JSON.stringify(Object.values(settings)));
    app.PickScanSyncDirectory = async () => picks.shift() || '';
    app.SetScanSyncTarget = async (shareId, localRoot, keepDeleted) => {
      settings[shareId] = { shareId, name: box.shares.find(x => x.id === shareId).name, folders: {}, files: {}, ...settings[shareId], localRoot, keepDeleted };
    };
    app.SetScanFolderSync = async (shareId, folder, enabled) => {
      changes.push([shareId, folder, enabled]);
      settings[shareId].folders[folder.toLowerCase()] = enabled;
    };
    app.SetScanFileSync = async (shareId, file, enabled) => {
      fileChanges.push([shareId, file, enabled]);
      settings[shareId].files[file.toLowerCase()] = enabled;
    };
    app.OpenScanSyncFolder = async (shareId, folder) => { localOpens.push([shareId, folder]); };
    const card = (id) => $('scanSyncList').querySelector(`[data-share-id="${id}"]`);
    const rightClick = (el) => el.dispatchEvent(new w.MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    const folderMenu = () => $('scanFolderMenu').querySelector('[data-act="sync"]');
    const listedSync = () => $('fileMenu').querySelector('[data-act="sync"]');
    const openLocal = (menuId = 'scanFolderMenu') => $(menuId).querySelector('[data-act="open-local"]');
    const syncedShareMenu = () => $('scanFolderMenu').querySelector('[data-act="list-synced"]');
    const scanShare = (id) => $('shareList').querySelector(`[data-id="${id}"]`);
    const ruleTab = (id, kind) => card(id).querySelector(`[data-action="rule-tab"][data-rule-kind="${kind}"]`);
    await flush();
    $('btnSettings').click();
    await flush();
    $('setTabs').querySelector('[data-set="scanSync"]').click();
    await flush();
    assert(!$('set-scan-sync').hidden, '下载同步设置可通过设置页打开');
    assert($('scanSyncList').querySelectorAll('.scan-sync-card').length === 2, '仅列出可下载的扫描共享');
    card('scan-a').querySelector('[data-action="pick"]').click();
    await flush();
    const keep = card('scan-a').querySelector('[data-action="keep"]');
    assert(!keep.checked, '默认跟随储存端删除');
    keep.click();
    await flush();
    assert(settings['scan-a'].keepDeleted, '保存各共享的本机保留设置');
    assert(settings['scan-a'].localRoot === 'D:\\公司资料', '保存公司资料位置');

    $('btnBackFiles').click();
    rightClick(scanShare('project'));
    assert($('scanFolderMenu').hidden, '项目共享不显示已同步文件夹入口');
    scanShare('project').click();
    await flush();
    $('projectList').querySelector('[data-id="project-test"]').click();
    await flush();
    rightClick($('fileArea').querySelector('[data-id="project-file"]'));
    assert(listedSync().hidden, '普通项目文件不提供下载同步');
    scanShare('scan-b').click();
    await flush();
    rightClick($('projectList').querySelector('[data-id="docs"]'));
    assert(!$('scanFolderMenu').hidden && folderMenu().textContent === '下载并同步', '只读扫描共享也可开启下载同步');
    assert($('scanFolderMenu').querySelector('[data-act="rename"]').hidden, '只读用户的改名菜单隐藏');
    assert(openLocal().hidden && syncedShareMenu().hidden, '未同步的目录没有打开本机和共享列表入口');
    assert($('projectList').querySelector('[data-id="docs"] .scan-sync-mark').title === '未开启同步', '未开启的文件夹有灰色状态图标');
    folderMenu().click();
    await flush();
    assert(!$('set-scan-sync').hidden && w.document.activeElement === card('scan-b').querySelector('[data-action="pick"]'), '首次右击文件夹直接进入该共享的同步位置设置');
    assert(!settings['scan-b'] && changes.length === 0 && picks.length === 1, '首次右击不自动选择位置或增加文件夹规则');
    $('btnBackFiles').click();
    const rootFile = () => $('fileArea').querySelector('[data-id="root-file"]');
    rightClick(rootFile());
    assert(!listedSync().hidden && listedSync().textContent === '下载并同步', '扫描共享的普通文件可单独同步');
    listedSync().click();
    await flush();
    assert(!$('set-scan-sync').hidden && w.document.activeElement === card('scan-b').querySelector('[data-action="pick"]'), '首次右击文件直接进入该共享的同步位置设置');
    assert(ruleTab('scan-b', 'files').getAttribute('aria-pressed') === 'true', '文件入口显示文件同步分类');
    assert(fileChanges.length === 0 && picks.length === 1, '设置动作前不自动开启文件同步');
    card('scan-b').querySelector('[data-action="pick"]').click();
    await flush();
    assert(settings['scan-b'].localRoot === 'E:\\档案' && !settings['scan-b'].keepDeleted, '用户在设置页保存独立位置和默认删除规则');
    assert(fileChanges.length === 0 && changes.length === 0, '保存本机位置不会自动启用刚才选择的文件或文件夹');
    $('btnBackFiles').click();
    rightClick(rootFile());
    listedSync().click();
    await flush();
    assert(JSON.stringify(fileChanges.at(-1)) === JSON.stringify(['scan-b', '财务.xlsx', true]), '为单个文件手动开启同步');
    rightClick(rootFile());
    assert(listedSync().textContent === '停止同步' && openLocal('fileMenu').hidden, '单个文件可停止同步，目录打开操作只用于文件夹');
    rightClick($('projectList').querySelector('[data-id="docs"]'));
    folderMenu().click();
    await flush();
    assert(settings['scan-b'].folders['档案扫描'], '右键开启所选文件夹同步');
    assert($('projectList').querySelector('[data-id="docs"] .scan-sync-mark.pending').title === '等待同步', '开启后先显示等待同步');
    settings['scan-b'].running = true;
    await w.__events['scan-sync:changed']();
    assert($('projectList').querySelector('[data-id="docs"] .scan-sync-mark.running').title === '正在同步', '开始下载时更新蓝色图标');
    settings['scan-b'].running = false;
    settings['scan-b'].lastSync = '2026-11-16T10:00:00Z';
    await w.__events['scan-sync:changed']();
    assert($('projectList').querySelector('[data-id="docs"] .scan-sync-mark.done').title === '同步完成', '同步成功时更新绿色图标');

    $('projectList').querySelector('[data-id="docs"]').click();
    await flush();
    const child = () => $('projectList').querySelector('[data-id="child"]');
    assert(child().querySelector('.scan-sync-mark.done'), '子文件夹继承上级同步');
    rightClick(child());
    assert(folderMenu().textContent === '停止同步', '继承同步也可以在该子文件夹关闭');
    assert(!openLocal().hidden, '继承同步的文件夹可以打开本机目录');
    openLocal().click();
    await flush();
    assert(JSON.stringify(localOpens.at(-1)) === JSON.stringify(['scan-b', '档案扫描/2012-Archive']), '右键打开本机使用完整子目录路径');
    rightClick(child());
    folderMenu().click();
    await flush();
    assert(JSON.stringify(changes.at(-1)) === JSON.stringify(['scan-b', '档案扫描/2012-Archive', false]), '停止同步使用完整子目录路径');
    assert(child().querySelector('.scan-sync-mark').title === '未开启同步', '已停止同步显示灰色图标');
    rightClick(child());
    assert(openLocal().hidden, '停用的文件夹隐藏打开本机目录入口');

    $('fileQ').value = '合同';
    $('fileQ').dispatchEvent(new w.Event('input'));
    await new Promise(resolve => setTimeout(resolve, 385));
    rightClick($('fileArea').querySelector('[data-id="hit"]'));
    const searchMenu = $('fileMenu').querySelector('[data-act="sync"]');
    assert(!searchMenu.hidden && searchMenu.textContent === '下载并同步', '可从扫描共享的下级搜索结果开启同步');
    assert(openLocal('fileMenu').hidden, '搜索结果里未同步的目录没有打开本机入口');
    searchMenu.click();
    await flush();
    assert(settings['scan-b'].folders['档案扫描/2012-archive/合同目录'], '搜索结果使用完整路径并可覆盖父级停用');
    const searchFile = () => $('fileArea').querySelector('[data-id="hit-file"]');
    rightClick(searchFile());
    assert(listedSync().textContent === '停止同步', '搜索命中的文件继承父文件夹同步');
    listedSync().click();
    await flush();
    assert(JSON.stringify(fileChanges.at(-1)) === JSON.stringify(['scan-b', '档案扫描/2012-Archive/合同目录/合同.docx', false]), '可单独停止同步并保留搜索命中的完整路径');
    rightClick(searchFile());
    assert(listedSync().textContent === '下载并同步', '单文件停用规则覆盖父文件夹规则');
    settings['scan-b'].conflicts = 1;
    await w.__events['scan-sync:changed']();
    const hit = () => $('fileArea').querySelector('[data-id="hit"]');
    assert(hit().querySelector('.scan-sync-mark.pending').title === '同步有待处理', '搜索结果也更新同步冲突状态');
    rightClick(hit());
    assert(!openLocal('fileMenu').hidden, '已同步的搜索结果显示打开本机目录入口');
    openLocal('fileMenu').click();
    await flush();
    assert(JSON.stringify(localOpens.at(-1)) === JSON.stringify(['scan-b', '档案扫描/2012-Archive/合同目录']), '搜索结果打开本机使用完整路径');

    const beforeList = scanRequests.length;
    rightClick(scanShare('scan-b'));
    assert(!$('scanFolderMenu').hidden && !syncedShareMenu().hidden && openLocal().hidden, '右击扫描共享可查看已同步文件夹列表');
    syncedShareMenu().click();
    assert($('projColTitle').textContent === '已同步文件夹' && !$('btnBackScanBrowse').hidden, '中间栏切换至已同步文件夹');
    const synced = () => [...$('projectList').querySelectorAll('[data-synced-path]')];
    assert(synced().map((b) => b.dataset.syncedPath).join('|') === '档案扫描|档案扫描/2012-archive/合同目录', '仅显示此共享明确开启的同步目录');
    synced()[0].click();
    await flush();
    assert(JSON.stringify(localOpens.at(-1)) === JSON.stringify(['scan-b', '档案扫描']), '同步列表点击打开本机目录');
    assert(scanRequests.length === beforeList, '打开当前共享的同步列表和本机目录不读取远程目录');
    settings['scan-b'].conflicts = 0;
    await w.__events['scan-sync:changed']();
    assert(synced()[0].querySelector('.scan-sync-mark.done'), '同步状态变化更新已同步文件夹列表图标');
    $('projectQ').value = '合同';
    $('projectQ').dispatchEvent(new w.Event('input'));
    assert(synced().length === 1 && synced()[0].dataset.syncedPath.includes('合同目录'), '同步列表可按路径搜索');
    $('btnBackScanBrowse').click();
    assert($('projColTitle').textContent === '文件夹' && $('btnBackScanBrowse').hidden && child(), '返回浏览恢复正常目录列表');

    settings['scan-a'].folders[''] = true;
    await w.__events['scan-sync:changed']();
    rightClick(scanShare('scan-a'));
    syncedShareMenu().click();
    assert(synced().length === 1 && synced()[0].textContent.includes('整个共享'), '切换到其他共享时立即显示本共享的根目录规则');
    synced()[0].click();
    await flush();
    assert(JSON.stringify(localOpens.at(-1)) === JSON.stringify(['scan-a', '']), '整个共享打开对应本机根目录');

    w.setView('settings', 'scanSync');
    await flush();
    const fileRule = () => card('scan-b').querySelector('[data-path="财务.xlsx"]');
    assert(fileRule() && !card('scan-b').querySelector('[data-path="档案扫描"]'), '文件同步分类只显示文件规则');
    fileRule().click();
    await flush();
    assert(fileRule().textContent === '继续同步' && !settings['scan-b'].files['财务.xlsx'], '设置页可以停止单个文件同步');
    fileRule().click();
    await flush();
    assert(fileRule().textContent === '停止同步' && settings['scan-b'].files['财务.xlsx'], '设置页可以继续单个文件同步');
    ruleTab('scan-b', 'folders').click();
    assert(!fileRule() && card('scan-b').querySelector('[data-path="档案扫描"]'), '文件夹同步分类只显示文件夹规则');

    app.GetState = async () => ({ status: 'offline', configured: true, host: '10.0.0.1', port: 7820, serverName: '库' });
    w.setView('settings', 'scanSync');
    $('btnReload').click();
    await flush();
    assert(card('scan-a') && card('scan-b'), '储存端离线后仍显示配置过的共享');
    const branch = card('scan-b').querySelector('[data-path="档案扫描"]');
    assert(!branch.disabled && branch.textContent === '停止同步', '离线仍可停止同步');
    branch.click();
    await flush();
    assert(JSON.stringify(changes.at(-1)) === JSON.stringify(['scan-b', '档案扫描', false]), '设置中停用正确的共享和目录');
    assert($('toast').textContent.includes('已下载的文件继续保留'), '停用时说明本机文件继续保留');
  } finally {
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  }
}

async function runScanReconnect() {
  const share = { id: 'scan', name: '扫描共享', kind: 'scan', canDownload: true };
  const w = load(1024, 700, { shares: [share] });
  try {
    await flush();
    const $ = (id) => w.document.getElementById(id);
    const app = w.go.main.App;
    let status = 'ok';
    app.GetState = async () => ({ configured: true, status, host: '10.0.0.1', port: 7820 });
    w.S.scanPath = '档案扫描/当前';
    let finishOldListing;
    app.ScanList = () => new Promise((resolve) => { finishOldListing = resolve; });
    const oldRefresh = w.refreshState(true);
    await flush();
    assert(typeof finishOldListing === 'function', '已开始读取目录');
    assert($('fileArea').textContent.includes('正在读取文件夹'), '未完成的目录显示读取中');

    status = 'offline';
    await w.refreshState();
    assert(!$('offlineMask').hidden, '目录请求未完成时仍可检测到下线');
    assert(!$('fileArea').textContent.includes('正在读取文件夹'), '下线使旧目录加载提示失效');

    status = 'ok';
    let failedShares = false;
    app.Shares = async () => {
      if (failedShares) return [share];
      failedShares = true;
      throw new Error('储存端响应超时');
    };
    const listings = [];
    app.ScanList = async (...args) => {
      listings.push(args);
      if (listings.length === 1) throw new Error('储存端响应超时');
      return [{ id: 'new', name: '恢复后的文件.pdf' }];
    };
    await w.refreshState();
    assert($('offlineMask').hidden && failedShares && !listings.length, '已重连但共享还未读到');
    await w.refreshState();
    assert($('fileArea').textContent.includes('读取目录失败'), '超时后结束读取进度');
    await w.refreshState();
    assert(listings.length === 2 && listings.every(([, rel]) => rel === '档案扫描/当前'), '稳定在线轮询重试原目录');
    assert($('fileArea').textContent.includes('恢复后的文件.pdf'), '重试后显示目录');

    finishOldListing([{ id: 'old', name: '断线前的旧结果.pdf' }]);
    await oldRefresh;
    assert(!$('fileArea').textContent.includes('断线前的旧结果.pdf'), '断线前请求不能覆盖恢复后的目录');
  } finally {
    if (w.clearZtPoll) w.clearZtPoll();
    w.close();
  }
}

(async () => {
  await runAt(1024, 700);
  await runAt(1280, 800);
  await runDiscover();
  await runDiscoveryHistory();
  await runAcl();
  await runPeers();
  await runCancelClick();
  await runFind();
  await runFindWhileCatalogLoads();
  await runFindByKeyword();
  await runScanFolderFirstPaint();
  await runScanReconnect();
  await runScanDownloadSync();
  await require('./jsdom_storage_tabs_test.js')();
  await require('../../../tools/test-registration-email.cjs')();
  console.log('client jsdom ok');
  process.exit(0);
})().catch((e) => {
  console.error(e.stack || e);
  process.exit(1);
});
