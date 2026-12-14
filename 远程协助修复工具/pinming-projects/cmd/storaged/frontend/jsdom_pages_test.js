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

function mockApi() {
  return new Proxy({}, {
    get(_t, name) {
      return async (...args) => {
        if (name === 'DefaultCategories') return ['初审', '终审'];
        if (name === 'DefaultTypes') return ['结算审核', '结算复审', '预算审核', '预算编制', '概算审核', '招标控制价', '概算编制', '清单编制'];
        if (name === 'ListShares') return shares;
        if (name === 'ListAllProjects') return projects;
        if (name === 'GetOverview') {
          return {
            version: '1.0.63', root: 'D:\\库', serviceState: '运行中', serviceAlive: true,
            status: { root: 'D:\\库', apiPort: 7820 }, zeroTierAddrs: [], zeroTierNets: [],
          };
        }
        if (name === 'AccountStatus') return { loggedIn: true, user: { username: 'a' } };
        if (name === 'LicenseStatus') return { ok: true };
        if (name === 'ProjectTasksJSON') return JSON.stringify({ steps: [], rev: 0, summary: {}, canEdit: true });
        if (name === 'AssigneesJSON') return JSON.stringify([]);
        if (name === 'SetProjectTypes') {
          batched = { ids: args[0], typ: args[1] };
          return JSON.stringify((args[0] || []).map((id) => ({ id, ok: true })));
        }
        if (name === 'CloudPlans') return {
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

function load(width, height) {
  const dom = new JSDOM(html, {
    url: 'http://localhost/',
    pretendToBeVisual: true,
    runScripts: 'dangerously',
  });
  const w = dom.window;
  Object.defineProperty(w, 'innerWidth', { value: width, configurable: true });
  Object.defineProperty(w, 'innerHeight', { value: height, configurable: true });
  w.go = { main: { App: mockApi() } };
  w.runtime = { EventsOn() {} };
  w.confirm = () => true;
  w.prompt = () => '结算审核';
  w.alert = () => {};
  const script = w.document.createElement('script');
  script.textContent = js + '\nwindow.state=state;window.loadShares=loadShares;window.viewProjectTasks=viewProjectTasks;';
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

(async () => {
  await runAt(1024, 700);
  await runAt(1280, 800);
  await require('../../../tools/test-registration-email.cjs')();
  console.log('storaged jsdom ok');
  process.exit(0);
})().catch((e) => {
  console.error(e.stack || e);
  process.exit(1);
});
