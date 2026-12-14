'use strict';
const fs = require('fs');
const path = require('path');
const { JSDOM } = require('jsdom');

const dist = path.join(__dirname, 'dist');
const html = fs.readFileSync(path.join(dist, 'index.html'), 'utf8')
  .replace(/<script src="app.js"><\/script>/, '');
const js = fs.readFileSync(path.join(dist, 'app.js'), 'utf8');

const shares = [{
  id: 's1', name: '示例公司甲', kind: 'project', dir: '示例公司甲',
  types: ['结算审核', '预算编制'], categories: ['初审'], keepVer: 8,
}];
const projects = [{
  id: 'p1', shareId: 's1', shareName: '示例公司甲', name: '测试',
  type: '', createdBy: '张三（PC-1）', createdAt: '2026-10-01 12:00:00',
  categories: ['初审'], taskState: 'none',
}];
let batched = null;

function mockApi(box) {
  return new Proxy({}, {
    get(_t, name) {
      return async (...args) => {
        if (name === 'DefaultCategories') return ['初审', '终审'];
        if (name === 'DefaultTypes') return ['结算审核', '结算复审', '预算审核', '预算编制', '概算审核', '招标控制价', '概算编制', '清单编制'];
        if (name === 'ListShares') return box.shares || shares;
        if (name === 'ScanCloudState') return box.scanCloud;
        if (name === 'CloudRetainState') {
          if (box.mirrorReadError) throw new Error('失去连接');
          return box.mirrorView;
        }
        if (name === 'SetShareMirrorRetain') {
          box.mirrorChange = args;
          box.mirrorView = {enabled:true, projects:['p1'], retain_shares:[args[0]], individual_projects:[], progress:{}};
          return box.mirrorView;
        }
        if (name === 'ListAllProjects') return box.projects || projects;
        if (name === 'GetSyncDetailCounts') return box.getCounts(...args);
        if (name === 'GetSyncDetails') return box.getSyncDetails(...args);
        if (name === 'GetOverview') {
          return {
            version: '1.0.63', root: 'D:\\库', serviceState: '运行中', serviceAlive: true,
            status: { root: 'D:\\库', apiPort: 7820 }, zeroTierAddrs: [], zeroTierNets: [],
          };
        }
        if (name === 'AccountStatus') return { loggedIn: true, user: { username: 'a' } };
        if (name === 'LicenseStatus') return { ok: true };
        if (name === 'ListDevices') return box.devices || [];
        if (name === 'SetDeviceRemark') {
          if (box.saveError) throw new Error(box.saveError);
          const [id, remark] = args;
          box.savedRemark = { id, remark };
          box.devices.find((d) => d.id === id).remark = remark;
          return null;
        }
        if (name === 'ProjectTasksJSON') return JSON.stringify({ steps: [], rev: 0, summary: {}, canEdit: true });
        if (name === 'AssigneesJSON') return JSON.stringify([]);
        if (name === 'SetProjectTypes') {
          batched = { ids: args[0], typ: args[1] };
          return JSON.stringify((args[0] || []).map((id) => ({ id, ok: true })));
        }
        if (name === 'CloudBuyTraffic' || name === 'CloudCancelTraffic') {
          box.trafficActions.push([name, ...args]);
          return { message: '测试操作', view: box.cloud };
        }
        if (name === 'CloudPlans') return box.cloud || {
          enabled: true, mode: 'member', quota: 120 * 1073741824, used: 30 * 1073741824, balance: '12.00', can_buy: true,
          notice: '连续订阅每月自动从账户余额扣费，请保持余额充足；', cloud_notice: '',
          plans: [{ key: 'p100', gb: 100, month_price: '30.00', sub_price: '21.00', min_balance: '63.00' },
                  { key: 'p700', gb: 700, month_price: '168.00', sub_price: '100.00', min_balance: '300.00' }],
          sub: { plan: 'p100', gb: 100, auto_renew: true, status: 'active', period_end: '2026-11-28 10:00', renew_price: '21.00' },
        };
        if (name === 'SidecarCaps') return [];
        if (name === 'CheckUpdate') return null;
        return null;
      };
    },
  });
}

function load(width, height, box = {}) {
  const dom = new JSDOM(html, {
    url: 'http://localhost/',
    pretendToBeVisual: true,
    runScripts: 'dangerously',
  });
  const w = dom.window;
  Object.defineProperty(w, 'innerWidth', { value: width, configurable: true });
  Object.defineProperty(w, 'innerHeight', { value: height, configurable: true });
  w.go = { main: { App: mockApi(box) } };
  w.runtime = { EventsOn() {} };
  w.confirm = () => true;
  w.prompt = () => '结算审核';
  w.alert = () => {};
  const script = w.document.createElement('script');
  script.textContent = js + '\nwindow.state=state;window.loadShares=loadShares;window.loadDevices=loadDevices;window.viewProjectTasks=viewProjectTasks;';
  w.document.body.appendChild(script);
  return w;
}

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

async function wait(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

async function runAt(width, height) {
  batched = null;
  const w = load(width, height);
  const $ = (id) => w.document.getElementById(id);
  await wait(80);
  await w.loadShares();

  const act = w.document.querySelector('#shareRows td.act-cell');
  assert(!!act, 'share acts must be td.act-cell');
  assert(!w.document.querySelector('#shareRows td.acts'), 'share td.acts should be gone');
  assert($('typeRow') && !$('typeRow').hidden, 'new share type row');
  assert($('typeChips').querySelectorAll('.chip').length >= 8, 'default 8 types');

  w.show('shares');
  await w.loadShares();
  assert(!$('stab-shares').hidden && $('stab-projects').hidden, 'shares tab first');
  const shareRow = w.document.querySelector('#shareRows tr[data-id="s1"]');
  shareRow.click();
  assert(w.state.shareFilter === 's1', 'click share filters projects');
  assert($('stab-shares').hidden && !$('stab-projects').hidden, 'click share switches to projects tab');
  assert($('projRows').querySelectorAll('tr').length === 1, 'filtered to share');

  assert(!$('btnBatchType') && !$('projAll'), 'batch set type removed');

  await w.viewProjectTasks(projects[0]);
  assert($('projListCard').hidden, 'project list hidden on progress page');
  assert(!$('projTaskCard').hidden, 'progress page shown');
  $('btnBackProjList').click();
  assert(!$('projListCard').hidden, 'back restores list');
  assert($('projTaskCard').hidden, 'progress page hidden');

  await w.loadCloudPlans();
  assert(!$('cloudCard').hidden, 'cloud card shown');
  assert($('cloudUsedText').textContent === '30.0 GB / 120.0 GB', 'cloud used: ' + $('cloudUsedText').textContent);
  assert($('cloudSubText').textContent.includes('Ultra 20 GB + 扩容 100 GB') && $('cloudSubText').textContent.includes('自动扣 ¥21'), 'sub text: ' + $('cloudSubText').textContent);
  assert(!$('cloudWarn').hidden && $('cloudWarn').textContent.includes('不够下次自动续费'), 'low balance warning');
  assert($('cloudPlans').querySelectorAll('.plan').length === 2 && $('cloudPlans').querySelector('[data-cancel]'), 'plans with cancel');
  assert($('cloudPlans').textContent.includes('原价 ¥168'), 'original price shown');
  w.close();
}

async function runTrafficPlans() {
  const plans = [
    {key: 't50', up_gb: 50, down_gb: 50, price: '10.00'},
    {key: 't200', up_gb: 200, down_gb: 200, price: '21.00'},
  ];
  const renewing = {plan: 't200', up_gb: 200, down_gb: 200, price: '21.00', auto_renew: true};
  const traffic = {online_enabled: true, month: '2026-12', plans, subs: [renewing], auto_renew: true,
    up_total: 210 * 1073741824, down_total: 210 * 1073741824, up_used: 0, down_used: 0, down_left: 210 * 1073741824};
  const box = {cloud: {enabled: true, mode: 'member', quota: 720 * 1073741824, can_buy: true,
    used: 1.3 * 1073741824, balance: '999.00', plans: [], traffic}, trafficActions: []};
  const w = load(1120, 720, box);
  const $ = (id) => w.document.getElementById(id);
  try {
    await wait(60);
    await w.loadCloudPlans();
    const cards = () => Array.from($('trafficPlans').querySelectorAll(':scope > .plan'));
    const cancel = () => $('trafficBox').querySelector('[data-traffic-cancel]');
    assert(cards().length === 2 && cards().every(c => c.querySelector('.plan-gb')), 'a card must represent a traffic plan');
    assert(cards()[1].contains(cancel()) && !cards()[0].contains(cancel()), 'cancel belongs to renewing 200 GB plan');
    assert(!cards()[1].querySelector('[data-auto="1"]') && cards()[1].querySelector('[data-auto="0"]'), 'allow a one-off addition to a renewing plan');
    const monthly = cards()[0].querySelector('[data-auto="1"]');
    monthly.click();
    assert(!$('dlgMask').hidden && $('dlgBody').textContent.includes('10'), 'switching renewal opens the billing confirmation');
    $('dlgCancel').click();
    cancel().click();
    assert(!$('dlgMask').hidden && $('dlgBody').textContent.includes('本月'), 'cancellation is confirmed before changing renewal');
    $('dlgCancel').click();
    assert(box.trafficActions.length === 0, 'opening or dismissing dialogs must not purchase or cancel');
    cards()[1].querySelector('[data-auto="0"]').click();
    $('dlgOk').click();
    await wait(0);
    assert(JSON.stringify(box.trafficActions) === JSON.stringify([['CloudBuyTraffic','t200',false]]), 'confirmation buys one additional pack only for this month');
    cancel().click();
    $('dlgOk').click();
    await wait(0);
    assert(JSON.stringify(box.trafficActions[1]) === JSON.stringify(['CloudCancelTraffic']), 'cancel invokes the license-wide API once');
    cards()[0].querySelector('[data-auto="1"]').click();
    $('dlgOk').click();
    await wait(0);
    assert(JSON.stringify(box.trafficActions[2]) === JSON.stringify(['CloudBuyTraffic','t50',true]), 'confirmed plan switch passes the selected package and recurring flag');

    traffic.auto_renew = true;
    traffic.subs = [{...renewing, plan: 'retired', up_gb: 120, down_gb: 120}];
    await w.loadCloudPlans();
    assert(cards().length === 2 && cancel() && !cards().some(c => c.contains(cancel())), 'off-sale renewal has a single cancel action outside products');
    assert($('trafficBox').querySelectorAll('[data-traffic-cancel]').length === 1, 'only one global cancellation');
    traffic.auto_renew = false;
    traffic.subs = [{...renewing, auto_renew: false}];
    await w.loadCloudPlans();
    assert(!cancel() && cards()[1].querySelector('[data-auto="1"]'), 'single-month purchases can renew and cannot cancel an inactive renewal');
    traffic.month = '2027-01';
    traffic.subs = [];
    await w.loadCloudPlans();
    assert(!cancel() && cards().every(c => c.querySelector('[data-auto="1"]') && c.querySelector('[data-auto="0"]')), 'new month without active subscriptions renders both purchase options');
    assert(box.trafficActions.length === 3, 'view refreshes cannot trigger transactions');
  } finally {
    w.close();
  }
}

async function runProjectMirrorShare() {
  const box = { mirrorView:{enabled:true,projects:['p1'],retain_shares:[],individual_projects:['p1'],progress:{p1:{state:'error',detail:'测试错误'}}} };
  const w=load(1280,800,box);
  try {
    await wait(60);
    const button=w.document.querySelector('[data-act="sharemirror"]');
    const cell=()=>w.document.querySelector('[data-project-mirror="p1"]').textContent;
    assert(!button.disabled && button.textContent.includes('开启共享'), 'project share can opt in');
    const scope=w.document.getElementById('projectMirrorScope');
    assert(!scope.hidden && scope.textContent.includes('已登记项目的根目录散文件') && scope.textContent.includes('未登记的子文件夹') && scope.textContent.includes('软件内部文件、历史版本') && scope.textContent.includes('所有项目目录之外'), 'retention scope is visible and distinguishes project roots from shared roots');
    assert(cell().includes('已单独开启') && cell().includes('测试错误'), 'individual setting and error are shown');
    button.click();
    await wait(10);
    assert(box.mirrorChange.join(',')==='s1,true' && cell().includes('随共享开启'), 'server-confirmed inherited state');
    box.mirrorView={enabled:true,projects:['p1'],retain_shares:['s1'],individual_projects:[],service_state:'运行中',progress:{p1:{state:'syncing',done:7,total:13,updated:new Date().toISOString()}}};
    await w.loadCloudRetain();
    assert(cell().includes('7 / 13') && !cell().includes('完成'),'only confirmed progress is visible');
    box.mirrorReadError=true;
    await w.loadCloudRetain();
    assert(button.disabled && cell().includes('不可用'), 'failed refresh blocks stale toggles');
    box.mirrorReadError=false;
    box.mirrorView={enabled:true,projects:['p1']};
    await w.loadCloudRetain();
    assert(button.disabled && cell().includes('已单独开启'),'existing website still allows existing project settings');
  } finally {w.close();}
}

async function runSyncDetails() {
  const requests = [], counts = [];
  const box = {
    shares: [...shares, { id: 'scan1', kind: 'scan', name: '公司资料' }],
    projects: [...projects, { id: 'p2', name: '第二项目', shareId: 's1' }, { id: 'p3', name: '其他共享的项目', shareId: 's2' }],
    getCounts(kind, id) { return new Promise((resolve, reject) => counts.push({ kind, id, resolve, reject })); },
    getSyncDetails(kind, id, query) {
      return new Promise((resolve, reject) => requests.push({ kind, id, query, resolve, reject }));
    },
  };
  const w = load(1024, 700, box);
  const $ = id => w.document.getElementById(id);
  // jsdom has no native modal/top-layer implementation.
  const dialog = $('syncDetails');
  dialog.showModal = () => { dialog.open = true; };
  dialog.close = () => { dialog.open = false; dialog.dispatchEvent(new w.Event('close')); };
  const last = () => requests[requests.length - 1];
  const latestCounts = () => counts[counts.length - 1];
  const fakePollTimers = new Map();
  const originalSetTimeout = w.setTimeout.bind(w), originalClearTimeout = w.clearTimeout.bind(w);
  let timerId = 100_000;
  w.setTimeout = (callback, ms, ...args) => {
    if (ms < 55_000 || ms > 60_000) return originalSetTimeout(callback, ms, ...args);
    const id = ++timerId;
    fakePollTimers.set(id, callback);
    return id;
  };
  w.clearTimeout = id => {
    if (!fakePollTimers.delete(id)) originalClearTimeout(id);
  };
  const tickPoll = () => {
    assert(fakePollTimers.size === 1, 'only one count poll is scheduled');
    const [id, callback] = Array.from(fakePollTimers)[0];
    fakePollTimers.delete(id);
    callback();
  };
  const row = (path, status) => ({ project: '第二项目', path, status, size: 0, reason: '本机记录' });
  const respond = async result => { last().resolve(result); await wait(0); };
  const filter = value => {
    $('syncDetailFilter').value = value;
    $('syncDetailFilter').dispatchEvent(new w.Event('change'));
  };
  const clickEntry = selector => w.document.querySelector(selector + ' [data-act="syncdetails"]').click();

  try {
    await wait(60);
    await w.loadShares();
    clickEntry('#shareRows tr[data-id="s1"]');
    assert(dialog.open && last().kind === 'share' && last().id === 's1', 'project share opens all projects directly');
    assert(last().query.filter === 'all' && last().query.after === '' && last().query.limit === 100, 'first page is bounded');
    assert([...$('syncDetailProject').options].map(o => o.value).join(',') === ',p1,p2', 'only projects in the chosen share appear');
    assert(counts.length === 1 && latestCounts().kind === 'share' && latestCounts().id === 's1', 'totals request matches scope, without search or page');
    assert($('syncCountUnsynced').textContent === '—' && $('syncCountNote').textContent.includes('正在读取'), 'loading does not pretend there are zero files');
    await respond({ rows: [], next: 'sh:opaque', note: '本轮仍有项目待核对' });
    assert(!$('syncDetailNext').disabled && $('syncDetailNotice').textContent.includes('待核对'), 'empty aggregate page with continuation');
    latestCounts().resolve({ synced: 196665, unsynced: 13834, checking: 1, complete: true, note: '' });
    await wait(0);
    assert($('syncCountTitle').textContent.includes('共 210,500 个') && $('syncCountSynced').textContent === '196,665' && $('syncCountUnsynced').textContent === '13,834' && $('syncCountChecking').textContent === '1', 'whole share counts format independently of list page');
    assert($('syncCountTransfer').hidden, 'transfer remaining omitted when unavailable');
    $('syncDetailNext').click();
    assert(last().query.after === 'sh:opaque', 'opaque cursor unmodified');
    last().reject(new Error('本轮明细已失效，请刷新'));
    await wait(0);
    assert(!$('syncDetailRetry').hidden && !$('syncDetailPrev').disabled && $('syncDetailNotice').textContent.includes('失效'), 'page failure actionable');
    $('syncDetailRetry').click();
    assert(last().query.after === 'sh:opaque', 'retry the failed cursor');
    await respond({ rows: [row('<img src=x>', 'checking')], next: '' });
    assert($('syncDetailRows').textContent.includes('第二项目') && $('syncDetailRows').textContent.includes('待核对') && !$('syncDetailRows').querySelector('img'), 'share rows render project, status and safe path');
    assert($('syncDetailPage').textContent.includes('第 2 页') && $('syncDetailNext').disabled, 'terminal page count');
    $('syncDetailPrev').click();
    assert(last().query.after === '', 'previous page uses its original cursor');
    const oldPage = last();
    assert(counts.length === 1, 'page navigation and list retry do not recount');
    tickPoll();
    const oldCount = latestCounts();
    assert(counts.length === 2 && fakePollTimers.size === 0, 'visible dialog polls without overlapping queries');
    $('syncDetailProject').value = 'p2';
    $('syncDetailProject').dispatchEvent(new w.Event('change'));
    assert(last().kind === 'project' && last().id === 'p2' && last().query.after === '', 'project switch restarts in the same share');
    assert(counts.length === 3 && latestCounts().kind === 'project' && latestCounts().id === 'p2' && $('syncCountSynced').textContent === '—', 'new scope clears old tally and starts fresh');
    oldCount.resolve({ synced: 200000, unsynced: 1, checking: 2, complete: true });
    latestCounts().resolve({ synced: 0, unsynced: 0, checking: 4200, complete: false, note: '云端清单尚待核对' });
    await wait(0);
    assert($('syncCountTitle').textContent.includes('项目文件 · 已统计 4,200 个') && $('syncCountChecking').textContent === '4,200' && $('syncCountUnsynced').textContent === '—' && $('syncCountNote').textContent.includes('尚待核对'), 'partial scope never claims zero remaining');
    filter('unsynced');
    const stale = last();
    filter('synced');
    await respond({ rows: [row('实际文件', 'synced')] });
    stale.resolve({ rows: [row('过期记录', 'unsynced')] });
    oldPage.reject(new Error('旧请求错误'));
    await wait(0);
    assert($('syncDetailRows').textContent.includes('实际文件') && !$('syncDetailRows').textContent.includes('过期记录') && $('syncDetailNotice').textContent === '', 'stale page and filter replies ignored');
    const search = $('syncDetailSearch');
    search.dispatchEvent(new w.Event('compositionstart'));
    const previous = last();
    search.value = '中';
    search.dispatchEvent(new w.Event('input'));
    await wait(280);
    assert(last() === previous && !$('syncDetailRows').rows.length, 'IME input clears stale rows without querying partial text');
    search.value = '中文资料';
    search.dispatchEvent(new w.Event('compositionend'));
    await wait(280);
    assert(last().query.search === '中文资料' && last().query.filter === 'synced', 'Chinese path query reaches backend');
    await respond({ rows: [], next: '' });
    assert($('syncDetailNotice').textContent.includes('没有文件记录'), 'empty search does not claim every file synchronized');
    assert(counts.length === 3 && $('syncCountChecking').textContent === '4,200', 'switching filters and searching leave scope tally intact');
    $('syncDetailRefresh').click();
    const closed = last();
    const closedCount = latestCounts();
    assert(counts.length === 4, 'explicit refresh reloads tally');
    $('syncDetailClose').click();
    clickEntry('#shareRows tr[data-id="scan1"]');
    assert(last().kind === 'scan' && last().id === 'scan1' && $('syncDetailProjectField').hidden, 'scan share direct entry');
    assert(counts.length === 5 && latestCounts().kind === 'scan', 'scan totals requested');
    closedCount.reject(new Error('旧项目失败'));
    latestCounts().resolve({ synced: 0, unsynced: 0, checking: 0, complete: false, note: '等待首次盘点', transferLeft: 13450 });
    await wait(0);
    assert($('syncCountUnsynced').textContent === '—' && $('syncCountNote').textContent === '等待首次盘点', 'unknown initial inventory never shows a zero');
    assert(!$('syncCountTransfer').hidden && $('syncCountTransfer').textContent.includes('本轮待传 13,450 个文件'), 'scan transfer remainder distinct from cloud confirmation totals');
    filter('checking');
    await respond({ rows: [row('目录/测试', 'checking')], note: '上次核对记录' });
    closed.resolve({ rows: [row('已关闭项目', 'synced')] });
    await wait(0);
    assert($('syncDetailNotice').textContent === '上次核对记录' && !$('syncDetailRows').textContent.includes('已关闭项目'), 'reopened dialog rejects previous-scope results');
    Object.defineProperty(w.document, 'hidden', {configurable: true, value: true});
    w.document.dispatchEvent(new w.Event('visibilitychange'));
    assert(fakePollTimers.size === 0, 'background window stops count polling');
    Object.defineProperty(w.document, 'hidden', {configurable: true, value: false});
    w.document.dispatchEvent(new w.Event('visibilitychange'));
    tickPoll();
    latestCounts().reject(new Error('读取索引失败'));
    await wait(0);
    assert($('syncCountUnsynced').textContent === '—' && $('syncCountNote').textContent.includes('读取索引失败') && $('syncDetailRows').rows.length === 1 && $('syncCountTransfer').hidden, 'failed tally offers refresh and leaves visible rows usable');
    $('syncDetailRefresh').click();
    latestCounts().resolve({ synced: 0, unsynced: 2, checking: 0, complete: true, transferLeft: 0 });
    await wait(0);
    assert($('syncCountUnsynced').textContent === '2' && $('syncCountTransfer').textContent.includes('等待核验或发布'), 'completed transfer does not imply cloud publish');
    $('syncDetailClose').click();
    clickEntry('#projRows tr[data-id="p1"]');
    assert(last().kind === 'project' && last().id === 'p1' && $('syncDetailProjectField').hidden, 'project tab has direct project details');
    latestCounts().resolve({ synced: 0, unsynced: 0, checking: 0, complete: true });
    await wait(0);
    assert($('syncCountTransfer').hidden && $('syncCountUnsynced').textContent === '0' && $('syncCountTitle').textContent.includes('共 0 个'), 'true empty inventory can report zero');
    await respond({ rows: [row('零字节.txt', 'unsynced')], next: '' });
    assert($('syncDetailRows').textContent.includes('零字节.txt未同步本机记录0 B'), 'zero-byte file and reason rendered');
    $('syncDetailClose').click();
    assert(fakePollTimers.size === 0, 'closing dialog disposes the polling timer');
  } finally { w.close(); }
}

async function runScanCloudFirstSync() {
  const box = {
    shares: [{id: 'scan1', name: '样例', kind: 'scan'}],
    scanCloud: {enabled: true, retain_shares: ['scan1'], service_state: '运行中', active_snapshots: {}, progress: {}},
  };
  const w = load(1024, 700, box);
  try {
    await wait(60);
    w.show('shares');
    await w.loadShares();
    await wait(0);
    const view = box.scanCloud;
    const status = w.document.querySelector('[data-scan-cloud-status]');
    function check(expected) {
      w.showScanCloud(view);
      assert(status.textContent.includes(expected), 'scan cloud status: ' + status.textContent);
    }
    check('等待后台开始首次盘点');
    view.progress.scan1 = {state:'pending', updated:new Date(Date.now() - 180000).toISOString()};
    check('后台尚未报告');
    view.progress.scan1 = {state:'scanning', count:12};
    check('盘点本地目录 · 已检查 12 项');
    view.progress.scan1 = {state:'checking', count:14, ready:0};
    check('检查本地变更 · 已检查 14 项');
    view.progress.scan1 = {state:'reusing', ready:8, count:15};
    check('核对并复用云端文件 · 清单 8 / 15 项');
    view.progress.scan1 = {state:'syncing', ready:10, count:15};
    check('同步文件 · 清单 10 / 15 项（含目录和复用文件）');
    view.progress.scan1 = {state:'verifying', ready:13, count:15};
    check('复核本地目录 · 已检查 13 项');
    view.progress.scan1 = {state:'publishing', ready:15, count:15};
    check('发布云端目录 · 等待网站确认');
    view.progress.scan1 = {state:'ready', count:15};
    check('等待网站确认');
    view.active_snapshots.scan1 = 'snapshot1';
    check('等待本机核对版本');
    view.progress.scan1.snapshot = 'snapshot0';
    check('等待本机核对版本');
    view.progress.scan1.snapshot = 'snapshot1';
    check('云端已同步 · 15 项');
    view.progress.scan1 = {state:'syncing', ready:10, count:15, updated:new Date(Date.now() - 300000).toISOString()};
    check('已发布版本可用 · 上次进度（5 分钟前）· 同步文件');
    assert(!status.textContent.includes('失败') && !status.textContent.includes('已同步'), 'a long-running file is not a failure or completion');
    view.progress.scan1 = {state:'checking', count:12, updated:new Date().toISOString()};
    check('已发布版本可用 · 检查本地变更');
    view.progress.scan1 = {state:'status_unavailable'};
    check('无法读取本地同步进度');
    view.progress.scan1 = {state:'unexpected'};
    check('无法识别');
    delete view.progress.scan1;
    check('云端目录已发布');
    view.service_state = '已停止';
    check('储存端服务已停止');
    check('已发布版本可用');
  } finally {
    w.close();
  }
}

async function runDeviceRemarks() {
  const box = { devices: [
    { id: 'one', machine: '办公电脑', displayName: '张三', zeroTierName: '杭州 <研发>', status: 'approved', ip: '10.0.0.1', remark: { name: '工位 A', company: '公司甲', phone: '010-1234' } },
    { id: 'two', machine: '二号机', status: 'pending', ip: '10.0.0.2' },
  ] };
  const w = load(1024, 700, box);
  const $ = (id) => w.document.getElementById(id);
  const label = (id) => $('devRows').querySelector(`[data-id="${id}"] .device-label`);
  const mouse = (el, type, x = 120, y = 45) => el.dispatchEvent(new w.MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y }));
  const tip = $('deviceRemarkTip');
  Object.defineProperties(tip, { offsetWidth: { value: 260 }, offsetHeight: { value: 125 } });

  try {
    await wait(50);
    w.show('perms');
    await w.loadDevices();
    assert(label('one').textContent.includes('办公电脑 · 杭州 <研发>'), 'ZeroTier name follows actual computer name as text');
    assert(!label('two').querySelector('.device-zt-name'), 'no placeholder for offline or unconfigured ZeroTier name');
    mouse(label('two'), 'mouseenter');
    assert(tip.hidden, 'no popup for empty remarks');
    mouse(label('one'), 'mouseenter');
    assert(!tip.hidden && tip.textContent.includes('工位 A') && tip.textContent.includes('010-1234'), 'shows stored fields');
    assert(tip.style.left === '134px' && tip.style.top === '61px', 'tip follows lower right of pointer');
    mouse(label('one'), 'mousemove', 1020, 695);
    assert(tip.style.left === '760px' && tip.style.top === '571px', 'tip stays within viewport');
    mouse(label('one'), 'mouseleave');
    assert(tip.hidden, 'tooltip closes on leaving name');

    mouse(label('one'), 'contextmenu');
    assert(!$('deviceMenu').hidden, 'opens device context menu');
    $('btnDeviceRemark').click();
    assert($('deviceMenu').hidden && !$('dlgMask').hidden, 'opens remark editor');
    assert($('deviceRemark-company').value === '公司甲' && $('deviceRemark-phone').value === '010-1234', 'editor prefills existing values');
    $('deviceRemark-branch').value = '杭州分公司';
    $('deviceRemark-other').value = '自定义 <img src=x>\n第二行信息';
    box.saveError = '测试保存失败';
    $('dlgOk').click();
    await wait(0);
    assert(!$('dlgMask').hidden && !$('dlgOk').disabled && $('toast').textContent === box.saveError, 'failed save stays available to retry');
    box.saveError = '';
    $('dlgOk').click();
    await wait(0);
    assert($('dlgMask').hidden && box.savedRemark.id === 'one' && box.savedRemark.remark.branch === '杭州分公司', 'saves remark to selected client');
    mouse(label('one'), 'mouseenter');
    assert(tip.textContent.includes('自定义 <img src=x>\n第二行信息') && !tip.querySelector('img'), 'retains multiline text and never interprets HTML');
    w.show('overview');
    assert(tip.hidden, 'page switch dismisses remarks');

    w.show('perms');
    await w.loadDevices();
    const focused = label('one');
    focused.focus();
    focused.dispatchEvent(new w.KeyboardEvent('keydown', { key: 'F10', shiftKey: true, bubbles: true, cancelable: true }));
    assert(!$('deviceMenu').hidden, 'keyboard can open device context menu');
    $('btnDeviceRemark').click();
    for (const field of ['name', 'company', 'branch', 'phone', 'other']) $(`deviceRemark-${field}`).value = '';
    $('dlgOk').click();
    await wait(0);
    mouse(label('one'), 'mouseenter');
    assert(tip.hidden && !label('one').hasAttribute('aria-describedby'), 'clearing every field removes tooltip');
  } finally {
    w.close();
  }
}

(async () => {
  await runAt(1024, 700);
  await runAt(1280, 800);
  await runDeviceRemarks();
  await runScanCloudFirstSync();
  await runProjectMirrorShare();
  await runSyncDetails();
  await runTrafficPlans();
  await require('../../../tools/test-registration-email.cjs')();
  console.log('storaged jsdom ok');
  process.exit(0);
})().catch((e) => {
  console.error(e.stack || e);
  process.exit(1);
});
