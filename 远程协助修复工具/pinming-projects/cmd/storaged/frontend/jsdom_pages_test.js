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
        if (name === 'ListAllProjects') return projects;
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
    check('正在盘点本地目录 · 已检查 12 项');
    view.progress.scan1 = {state:'syncing', ready:10, count:15};
    check('正在同步到云端 · 10 / 15 项');
    view.progress.scan1 = {state:'verifying', ready:13, count:15};
    check('正在复核本地目录 · 已检查 13 项');
    view.progress.scan1 = {state:'ready', count:15};
    check('等待网站确认');
    view.active_snapshots.scan1 = 'snapshot1';
    check('云端已同步 · 15 项');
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
  await runTrafficPlans();
  await require('../../../tools/test-registration-email.cjs')();
  console.log('storaged jsdom ok');
  process.exit(0);
})().catch((e) => {
  console.error(e.stack || e);
  process.exit(1);
});
