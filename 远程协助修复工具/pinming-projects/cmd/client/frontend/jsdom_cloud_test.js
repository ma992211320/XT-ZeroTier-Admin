'use strict';
// 云端页：储存端离线时出现入口，能浏览目录、勾选下载、往当前目录上传。
const fs = require('fs');
const path = require('path');
const { JSDOM } = require('jsdom');

const dist = path.join(__dirname, 'dist');
const html = fs.readFileSync(path.join(dist, 'index.html'), 'utf8').replace(/<script src="app.js"><\/script>/, '');
const js = fs.readFileSync(path.join(dist, 'app.js'), 'utf8');
const css = fs.readFileSync(path.join(dist, 'style.css'), 'utf8');

function assert(cond, msg) { if (!cond) throw new Error(msg); }
const tick = () => new Promise((r) => setTimeout(r, 30));

async function main() {
  const box = { calls: [] };
  const listing = {
    '': { retain: true, dirs: ['结构'], files: [{ id: 5, name: '总图.dwg', size: 2048, sha256: 'a', pending: false, by: '储存端', time: '2026-10-27 10:00:00' }] },
    '结构': { retain: true, dirs: [], files: [{ id: 9, name: '一层.dwg', size: 10, sha256: 'b', pending: true, by: '小李', time: '2026-10-27 11:00:00' }] },
  };
  const api = new Proxy({}, {
    get(_t, name) {
      return async (...args) => {
        box.calls.push([name, args]);
        if (name === 'GetState') return { status: 'offline', configured: true, host: '10.0.0.1', port: 7820, message: '储存端已下线' };
        if (name === 'CloudStatus' && box.cloudStatus) return box.cloudStatus();
        if (name === 'CloudStatus') return {
          available: true, storageOnline: false, storageSeenAt: '2026-10-27 09:58:00', quota: 107374182400, used: 2058,
          shares: [{ id: 's1', name: '工程', download: true, upload: true, projects: [{ id: 'p1', name: '一号楼', categories: ['图纸', '合同'], retain: true }] }],
        };
        if (name === 'CloudList') return (args[2] === '图纸' && listing[args[3]]) || { retain: true, dirs: [], files: [] };
        if (name === 'CloudPickUpload') return 2;
        if (name === 'SwitchUploadToCloud') return null;
        if (name === 'CloudSpeedTest') return { bytesPerSec: box.cloudBps || 0, at: '17:30' };
        if (name === 'CloudCreateProject') return { id: 'np1', name: args[1], categories: args[3], pending: true, type: args[2] };
        if (name === 'CloudDownload') return args[0].length;
        if (name === 'WindowPrefs') return { closeAction: 'ask' };
        if (name === 'AccountStatus') return { loggedIn: true, user: {} };
        return null;
      };
    },
  });
  const dom = new JSDOM(html, { url: 'http://localhost/', pretendToBeVisual: true, runScripts: 'dangerously' });
  const w = dom.window;
  w.go = { main: { App: api } };
  w.runtime = { EventsOn() {}, OnFileDrop() {} };
  w.confirm = () => true;
  const style = w.document.createElement('style');
  style.textContent = css;
  w.document.head.appendChild(style);
  const script = w.document.createElement('script');
  script.textContent = js + '\nwindow.S=S;window.C=C;window.setView=setView;window.refreshState=refreshState;';
  w.document.body.appendChild(script);
  const $ = (id) => w.document.getElementById(id);

  await w.refreshState(true);
  await tick();
  assert(!$('offlineCloud').hidden, '离线遮罩上应有云端入口');
  assert(!$('cloudEntry').hidden, '左侧应有云端入口');
  assert($('offlineMaskText').hidden, '有云端权限时不显示储存端已下线');
  assert($('connText').textContent === '云端可用', '状态栏应提示云端可用');

  box.cloudStatus = () => ({ available: true, canUpload: false, canDownload: false, shares: [{ upload: true, download: true }] });
  await w.refreshCloudAvailability(true);
  assert($('offlineCloud').hidden && !$('offlineMaskText').hidden && $('offlineMaskText').textContent === '储存端已下线', '没有实际上传或下载权限时才显示下线');

  box.cloudStatus = () => ({ available: false, permissionUnknown: true });
  await w.refreshCloudAvailability(true);
  assert($('offlineCloud').hidden && !($('offlineMaskText').textContent.includes('已下线')), '查询失败不能判定无权限');

  box.cloudStatus = null;
  await w.refreshCloudAvailability(true);
  $('btnOfflineCloud').click();
  await tick(); await tick();
  assert(w.S.view === 'cloud' && !$('cloudPage').hidden, '打开云端页');
  assert(w.getComputedStyle($('offlineMask')).display === 'none', '云端页不被离线遮罩挡住');
  assert(!$('cloudNote').textContent.includes('储存端离线') && $('cloudNote').textContent.includes('可以下载'), '云端页只说明可用的上传和下载操作');
  assert($('cloudSummary').textContent.includes('100.0 GB'), '显示容量');
  assert(w.C.category === '图纸', '默认第一个分类');
  assert($('cloudBody').querySelectorAll('tr').length === 2, '一个目录一个文件');
  assert(!$('btnCloudUpload').disabled && $('btnCloudDownload').disabled, '按钮初始状态');

  $('cloudBody').querySelector('tr.dir').click();
  await tick();
  assert(w.C.rel === '结构', '进入子目录');
  assert($('cloudCrumb').textContent === '图纸 / 结构', '面包屑');
  assert($('cloudBody').textContent.includes('等储存端收回'), '待收回状态');
  const cb = $('cloudBody').querySelector('input[type=checkbox]');
  cb.checked = true;
  cb.dispatchEvent(new w.Event('change'));
  assert(!$('btnCloudDownload').disabled, '勾选后可下载');
  $('btnCloudDownload').click();
  await tick();
  const dl = box.calls.find((c) => c[0] === 'CloudDownload');
  assert(dl && dl[1][0].length === 1 && dl[1][0][0].id === 9, '下载所选文件');

  $('btnCloudUpload').click();
  await tick();
  const up = box.calls.find((c) => c[0] === 'CloudPickUpload');
  assert(up && up[1].join('|') === 's1|p1|图纸|结构', '上传到当前目录');

  $('cloudBody').querySelector('tr.dir').click(); // 上一级
  await tick();
  assert(w.C.rel === '', '返回上一级');
  $('cloudCats').querySelectorAll('button')[1].click();
  await tick();
  assert(w.C.category === '合同' && $('cloudEmpty').textContent.includes('还没有文件'), '切分类');

  // 储存端离线时在云端新建项目：共享允许才有按钮，选业务类型、勾分类后调 CloudCreateProject
  assert($('btnCloudNewProject').hidden, '共享不允许新建时不显示按钮');
  Object.assign(w.C.view.shares[0], { can_create: true, categories: ['图纸', '合同'], types: ['住宅', '商业'] });
  w.renderCloudPickers();
  assert(!$('btnCloudNewProject').hidden, '允许新建时显示按钮');
  w.C.view.storageOnline = true; w.renderCloudPickers();
  assert(!$('btnCloudNewProject').hidden, '储存端在线时也能在云端新建');
  w.C.view.storageOnline = false; w.renderCloudPickers();
  $('btnCloudNewProject').click();
  assert(!$('dlgProject').hidden && $('npHint').textContent.includes('云端'), '打开新建对话框（云端说明）');
  assert($('npTypes').querySelectorAll('.chip').length === 2 && $('npCats').querySelectorAll('.chip.on').length === 2, '业务类型和分类取云端共享模板');
  $('npName').value = '三号楼';
  $('npCats').querySelectorAll('.chip')[1].click(); // 去掉「合同」
  $('npTypes').querySelectorAll('.chip')[1].click(); // 选「商业」
  $('btnNpOK').click();
  await tick(); await tick();
  const cr = box.calls.find((c) => c[0] === 'CloudCreateProject');
  assert(cr && cr[1][0] === 's1' && cr[1][1] === '三号楼' && cr[1][2] === '商业' && cr[1][3].join() === '图纸', '新建参数：' + JSON.stringify(cr && cr[1]));
  assert($('dlgProject').hidden, '建好后关闭对话框');
  delete w.C.view.shares[0].can_create;
  w.C.projectId = 'p1'; w.C.category = '合同'; w.renderCloudPickers();

  // 储存端在线：网站没开放在线云端上传时不能传；开放了显示剩余流量，流量用完不能传
  const off = w.C.view;
  w.C.view = Object.assign({}, off, { storageOnline: true, traffic: { online_enabled: false, up_left: 0, down_left: 0 } });
  w.renderCloudHead(); w.renderCloudList();
  assert($('btnCloudUpload').disabled && $('cloudNote').textContent.includes('还没开放'), '在线未开放不能云端上传');
  w.C.view.traffic = { online_enabled: true, up_left: 5 * 1073741824, down_left: 3 * 1073741824 };
  w.renderCloudHead(); w.renderCloudList();
  assert(!$('btnCloudUpload').disabled && $('cloudNote').textContent.includes('上传还剩 5.0 GB'), '在线显示剩余流量：' + $('cloudNote').textContent);
  w.C.view.traffic.up_left = 0;
  w.renderCloudHead(); w.renderCloudList();
  assert($('btnCloudUpload').disabled && $('cloudNote').textContent.includes('购买流量包'), '流量用完提示购买');
  w.C.view = off;
  w.renderCloudHead(); w.renderCloudList();

  // 直传按实时速度还要 10 分钟以上才测云端速度；云端明显更快才问，同意就改传，拒绝不再追问
  let asked = 0;
  w.confirm = (m) => { asked++; box.lastConfirm = m; return true; };
  const MB = 1048576;
  const job = (id, extra) => Object.assign({ id, name: id + '.zip', kind: 'upload', state: 'running', total: 700 * MB, done: 0, speed: MB, shareId: 's1', projectId: 'p1' }, extra || {});
  const offer = async (j) => { w.S.slowCheckedAt = 0; w.S.jobs.set(j.id, j); await w.maybeOfferCloud(j); await tick(); };
  box.cloudBps = 10 * MB;
  await offer(job('j0', { total: 300 * MB }));
  assert(asked === 0 && !box.calls.some((c) => c[0] === 'CloudSpeedTest'), '不到 10 分钟不测速');
  w.S.jobs.delete('j0');
  await offer(job('j1'));
  assert(asked === 1 && box.calls.some((c) => c[0] === 'CloudSpeedTest'), '超过 10 分钟测速后提示');
  assert(box.lastConfirm.includes('10.0 MB/s') && box.lastConfirm.includes('能快约'), '提示里有云端速度和能快多少：' + box.lastConfirm);
  assert(box.calls.some((c) => c[0] === 'SwitchUploadToCloud' && c[1][0] === 'j1'), '同意后改传云端');
  await offer(job('j1'));
  assert(asked === 1, '同一个上传只问一次');
  w.S.jobs.clear();
  box.cloudBps = MB; // 云端也只有 1 MB/s：快不了，不打扰
  await offer(job('j4'));
  assert(asked === 1, '云端不更快就不问');
  w.S.jobs.clear(); w.S.slowQuietUntil = 0;
  box.cloudBps = 10 * MB;
  await offer(job('j3', { cloud: true }));
  assert(asked === 1, '已经走云端的不问');
  w.S.jobs.clear();
  w.confirm = () => true;

  // 传输队列显示剩余时间
  assert(w.jobNote({ state: 'running', total: 600 * MB, done: 0, speed: MB }) === '0 B / 600.0 MB · 1.0 MB/s · 还剩约 10 分钟', '剩余时间：' + w.jobNote({ state: 'running', total: 600 * MB, done: 0, speed: MB }));
  assert(w.jobNote({ state: 'running', total: 10 * MB, done: 5 * MB, speed: MB, message: '正在传到云端' }).startsWith('正在传到云端 · 5.0 MB / 10.0 MB'), '云端上传也显示大小和时间');
  assert(w.jobNote({ state: 'running', total: 2 * MB, done: MB, speed: MB }).endsWith('还剩不到 1 分钟'), '不到 1 分钟');
  assert(w.jobNote({ state: 'done', total: MB, done: MB, message: '已上传' }) === '已上传', '完成后照旧');

  // 会员过期只读：显示说明、上传按钮禁用
  const saved = w.C.view;
  w.C.view = Object.assign({}, saved, { canUpload: false, canDownload: true, notice: '会员已过期，云端不能再上传。' });
  w.renderCloudHead(); w.renderCloudList();
  assert($('cloudNote').textContent.includes('会员已过期'), '显示会员过期说明');
  assert($('btnCloudUpload').disabled, '过期后不能上传');
  w.C.view = saved;
  w.renderCloudHead(); w.renderCloudList();

  $('btnCloudBack').click();
  assert(w.S.view === 'files' && $('cloudPage').hidden, '返回文件');

  // 项目卡片上标出开了云端保留的项目
  w.S.share = { id: 's1', name: '工程', kind: 'project' };
  w.S.projects = [{ id: 'p1', name: '一号楼', categories: [] }, { id: 'p2', name: '二号楼', categories: [] }];
  w.S.cloudRetainKey = '';
  await w.loadCloudRetain();
  const card = (id) => $('projectList').querySelector(`.item[data-id="${id}"]`);
  assert(card('p1').querySelector('.cloud-tag') && !card('p2').querySelector('.cloud-tag'), '只有云端保留的项目标「云端」');

  // 右键：云端保留的项目、有删除权限时多「已存档」，点了先取回再关快照
  w.S.share.canDelete = true;
  w.confirm = () => true;
  card('p1').dispatchEvent(new w.MouseEvent('contextmenu', { bubbles: true, clientX: 10, clientY: 10 }));
  const arch = $('projMenu').querySelector('[data-act="archive"]');
  assert(arch.hidden, '只有删除权限不能关闭云端');
  w.S.share.canCloud = true;
  card('p1').dispatchEvent(new w.MouseEvent('contextmenu', { bubbles: true, clientX: 10, clientY: 10 }));
  assert(!arch.hidden, '云端项目右键有「已存档」');
  arch.click();
  await tick();
  assert(box.calls.some((c) => c[0] === 'CloudArchiveProject' && c[1][0] === 'p1'), '调用已存档');
  card('p2').dispatchEvent(new w.MouseEvent('contextmenu', { bubbles: true, clientX: 10, clientY: 10 }));
  assert(arch.hidden, '没开云端的项目没有「已存档」');

  // 账号弹窗：显示会员和余额，不再列 ZeroTier
  w.S.account = { loggedIn: true, user: { username: 'boss', email: 'owner@example.test', balance: '84.05',
    membership: { tier: 'ultra', name: 'Ultra', active: true, expires_at: '2027-10-27 15:16:53', days_left: 365 } } };
  $('acctBar').click();
  assert(!$('dlgAcctMe').hidden, '打开账号弹窗');
  assert($('acctMeMember').textContent === 'Ultra · 到 2027-10-27（剩 365 天）', '会员一行：' + $('acctMeMember').textContent);
  assert($('acctMeBal').textContent === '¥84.05', '余额');
  assert(!$('dlgAcctMe').textContent.includes('ZeroTier'), '不再显示 ZeroTier');
  console.log('client cloud jsdom ok');
  w.close();
}

main().catch((e) => { console.error(e); process.exit(1); });
