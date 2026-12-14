// Shared by the client and storage registration dialogs; bundled into app.js.
(() => {
  'use strict';
  window.createRegistrationEmail = ({ api, onError }) => {
    const el = id => document.getElementById(id);
    const emailInput = el('regEmail'), codeInput = el('regEmailCode');
    const sendButton = el('regEmailSend'), status = el('regEmailStatus');
    const defaultMessage = '验证码 5 分钟有效，请先验证注册邮箱。';
    let active = false, submitting = false, sending = false, generation = 0;
    let token = '', issuedEmail = '', expiresAt = 0, resendAt = 0, timer = null;
    const email = () => emailInput.value.trim().toLowerCase();
    const message = value => { status.textContent = value; };
    function render() {
      if (timer !== null) window.clearTimeout(timer);
      timer = null;
      const seconds = Math.max(0, Math.ceil((resendAt - Date.now()) / 1000));
      sendButton.disabled = !active || submitting || sending || seconds > 0;
      sendButton.textContent = sending ? '正在发送…' : seconds > 0 ? `${seconds} 秒后重发` : '获取验证码';
      if (active && seconds > 0) timer = window.setTimeout(render, 1000);
    }
    function reset() {
      generation++;
      token = ''; issuedEmail = ''; expiresAt = 0; resendAt = 0; sending = false;
      codeInput.value = '';
      for (const id of ['regPass', 'regPass2']) if (el(id)) el(id).value = '';
      message(defaultMessage); render();
    }
    emailInput.addEventListener('input', () => {
      // Keep entered passwords, but invalidate any code and pending response for the old email.
      generation++; token = ''; issuedEmail = ''; expiresAt = 0; resendAt = 0; sending = false;
      codeInput.value = ''; message(defaultMessage); render();
    });
    sendButton.onclick = async () => {
      if (sendButton.disabled || !active || submitting || sending) return;
      const target = email();
      if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(target) || target.length > 100) {
        onError('请输入有效的注册邮箱'); return;
      }
      const revision = generation;
      const binding = issuedEmail === target ? token : '';
      sending = true; render(); onError(''); message('正在发送验证码，请稍候…');
      try {
        const result = await api().RegistrationEmailCode(target, binding);
        if (revision !== generation || !active || email() !== target) return;
        const retry = Math.min(3600, Math.max(0, Number(result?.retry_after) || 0));
        if (retry > 0) resendAt = Date.now() + retry * 1000;
        if (result?.error) throw new Error(result.error);
        if (!/^[a-f0-9]{64}$/.test(result?.verification_token || '')) throw new Error('验证码服务返回异常，请重试');
        token = result.verification_token; issuedEmail = target; expiresAt = Date.now() + 300000;
        codeInput.value = '';
        if (!retry) resendAt = Date.now() + 60000;
        message(result.message || '验证码已发送，请查收邮箱及垃圾邮件；5 分钟内有效。');
        codeInput.focus();
      } catch (error) {
        if (revision === generation && active && email() === target) {
          const text = String(error?.message || error);
          message(text); onError(text);
        }
      } finally {
        if (revision === generation) { sending = false; render(); }
      }
    };
    const dialog = el('dlgAcct') || el('acctMask');
    if (dialog) new MutationObserver(() => {
      if (dialog.hidden && active) { active = false; reset(); }
    }).observe(dialog, { attributes: true, attributeFilter: ['hidden'] });
    window.addEventListener('pagehide', () => { active = false; reset(); });
    render();
    return {
      activate(value) { active = !!value; if (!active) reset(); else render(); },
      setSubmitting(value) {
        submitting = !!value;
        for (const input of document.querySelectorAll('#acctReg input, #acctReg select')) input.disabled = submitting;
        render();
      },
      credentials() {
        if (sending) throw new Error('验证码正在发送，请稍候');
        if (!active || issuedEmail !== email() || !token) throw new Error('请先为当前邮箱获取验证码');
        if (Date.now() >= expiresAt) throw new Error('验证码已过期，请重新获取');
        const code = codeInput.value.trim();
        if (!/^[0-9]{6}$/.test(code)) throw new Error('请输入 6 位邮箱验证码');
        return { emailCode: code, verificationToken: token };
      },
    };
  };
})();

// 储存端设置界面。后端方法由 Wails 绑定在 window.go.main.App 上。

const $ = (id) => document.getElementById(id);
const api = () => window.go.main.App;

let state = {
  overview: null,
  shares: [],
  devices: [],
  categories: [],   // 第 3 步勾选中的分类
  allCats: [],      // 可勾选的全部分类
  types: [],
  allTypes: [],
  shareFilter: '',
  typeFilter: '',
  projQ: '',
  cloud: { known: false, enabled: false, retain: new Set(), shares: new Set(), individual: new Set(), progress: {}, service: '', shareSupport: false }, // 项目云端：开着「云端保留」的项目
  projScroll: 0,
  panelTokenSet: false,
  account: { loggedIn: false, user: {} },
  license: {},
  myNets: [],
  acctMode: 'login',
  lastLicSync: 0,
  recTab: 'audit',
};

// ------------------------------------------------------------------ 工具

function toast(msg, isErr) {
  const t = $('toast');
  t.textContent = msg;
  t.className = 'toast show' + (isErr ? ' err' : '');
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { t.className = 'toast'; }, isErr ? 5200 : 2600);
}

// 后端方法统一在这里兜错，避免每个调用点都写 try/catch
async function call(fn, ...args) {
  try {
    return await fn(...args);
  } catch (e) {
    toast(String(e && e.message ? e.message : e), true);
    throw e;
  }
}

function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => (
    { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
  ));
}

function catPills(list) {
  return `<div class="chip-list">${(list || []).map((c) => `<span class="pill">${esc(c)}</span>`).join('')}</div>`;
}

function creatorShort(s) {
  const t = String(s || '').trim();
  if (!t) return '—';
  return t.replace(/（[^）]*）/g, '').replace(/\([^)]*\)/g, '').trim() || t;
}

function dateShort(s) {
  const t = String(s || '');
  return t.length >= 10 ? t.slice(0, 10) : (t || '—');
}

function closeDlg() {
  $('dlgMask').hidden = true;
  $('dlgOk').onclick = null;
  const dlg = document.querySelector('#dlgMask .dlg');
  if (dlg) dlg.classList.remove('wide');
}

function openDlg(title, hint, bodyHTML, onOk) {
  $('dlgOk').textContent = '确定';
  $('dlgTitle').textContent = title;
  $('dlgHint').textContent = hint || '';
  $('dlgHint').hidden = !hint;
  $('dlgBody').innerHTML = bodyHTML;
  const dlg = document.querySelector('#dlgMask .dlg');
  if (dlg) dlg.classList.toggle('wide', bodyHTML.indexOf('perm-batch') >= 0 || bodyHTML.indexOf('task-view') >= 0);
  $('dlgMask').hidden = false;
  $('dlgCancel').onclick = closeDlg;
  $('dlgOk').onclick = async () => {
    try {
      if (onOk && (await onOk()) === false) return;
      closeDlg();
    } catch (e) { /* call() 已 toast */ }
  };
}

function fmtSize(n) {
  if (!n) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0, v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return (i === 0 ? v : v.toFixed(1)) + ' ' + u[i];
}

function bytesToGB(n) {
  const gb = (n || 0) / (1024 * 1024 * 1024);
  if (!gb) return '10';
  if (Math.abs(gb - Math.round(gb)) < 1e-6) return String(Math.round(gb));
  return String(Math.round(gb * 100) / 100);
}

function show(page) {
  if (page !== 'perms') closeDeviceOverlays();
  document.querySelectorAll('.nav button').forEach((b) =>
    b.classList.toggle('on', b.dataset.page === page));
  document.querySelectorAll('.page').forEach((p) =>
    p.classList.toggle('on', p.id === 'page-' + page));
  if (page === 'overview') paintOverviewCards(state.overview);
  if (page === 'machine') loadStatus();
  if (page === 'perms') loadDevices();
  if (page === 'records') showRecordsTab(state.recTab || 'audit');
  if (page === 'shares') {
    showProjTaskPage(false);
    showShareTab(state.shareTab);
    loadShares();
  }
  if (page === 'ztmall') loadZtMall();
  if (page === 'drive') loadDrive();
  if (page === 'caps') loadSidecarCaps();
}

function setupIncomplete() {
  const lic = state.license || {};
  const o = state.overview || {};
  const noLic = !lic.ok;
  const noRoot = !(o.root || '').trim();
  const noSvc = o.serviceState === '未安装';
  return noLic || noRoot || noSvc;
}

function syncWizardNav() {
  const nav = $('navWizard');
  if (!nav) return;
  const need = setupIncomplete();
  nav.hidden = !need;
  const on = document.querySelector('.nav button.on');
  if (!need && on && on.dataset.page === 'wizard') show('overview');
}

// 「共享与项目」页的两个标签
function showShareTab(tab) {
  state.shareTab = tab === 'projects' ? 'projects' : 'shares';
  document.querySelectorAll('#shareTabs button').forEach((b) =>
    b.classList.toggle('on', b.dataset.stab === state.shareTab));
  if ($('stab-shares')) $('stab-shares').hidden = state.shareTab !== 'shares';
  if ($('stab-projects')) $('stab-projects').hidden = state.shareTab !== 'projects';
}
document.querySelectorAll('#shareTabs button').forEach((b) => {
  b.onclick = () => showShareTab(b.dataset.stab);
});

function showRecordsTab(tab) {
  state.recTab = tab === 'recycle' ? 'recycle' : 'audit';
  document.querySelectorAll('#recTabs button').forEach((b) =>
    b.classList.toggle('on', b.dataset.tab === state.recTab));
  if ($('tab-audit')) $('tab-audit').hidden = state.recTab !== 'audit';
  if ($('tab-recycle')) $('tab-recycle').hidden = state.recTab !== 'recycle';
  if (state.recTab === 'audit') loadAudit();
  else loadRecycle();
}

// ------------------------------------------------------------------ 概览

// verLabel 版本号显示：正式版 v1.0.68，测试版直接显示 CS1.0.12（标「测试版」）
function verLabel(v) {
  v = String(v || '');
  return /^cs/i.test(v) ? v.toUpperCase() + ' 测试版' : 'v' + v;
}

// ------------------------------------------------------------------ 概览 · 云端容量

async function loadCloudPlans() {
  if (typeof api().CloudPlans !== 'function') return;
  let v = null;
  try { v = await api().CloudPlans(); } catch (e) { v = null; }
  paintCloudPlans(v);
}

function money(s) { return String(s || '0').replace(/\.00$/, ''); }

function paintCloudPlans(v) {
  const card = $('cloudCard');
  if (!card) return;
  card.hidden = !(v && v.enabled);
  if (card.hidden) return;
  const used = v.used || 0, quota = v.quota || 0;
  $('cloudUsedText').textContent = quota > 0 ? `${fmtSize(used)} / ${fmtSize(quota)}` : (v.mode === 'none' ? '未开通（Ultra 会员赠送云端空间）' : fmtSize(used));
  const pct = quota > 0 ? Math.min(100, used * 100 / quota) : 0;
  $('cloudBar').querySelector('i').style.width = pct.toFixed(1) + '%';
  $('cloudBar').classList.toggle('low', pct >= 90);
  const s = v.sub;
  const totalGB = Math.round(quota / 1073741824);
  let subText = v.mode === 'member' ? `Ultra 会员 ${totalGB} GB` : (v.mode === 'test' ? `测试名单 ${totalGB} GB` : '—');
  if (s) {
    subText = `Ultra ${Math.max(0, totalGB - s.gb)} GB + 扩容 ${s.gb} GB · `;
    if (s.status === 'grace') subText += `续费扣款失败，容量保留到 ${s.grace_until}，请充值`;
    else if (s.auto_renew) subText += `连续订阅，${s.period_end} 自动扣 ¥${money(s.renew_price)}` + (s.next_gb ? `（届时换成 ${s.next_gb} GB）` : '');
    else subText += `单月，${s.period_end} 到期`;
  }
  $('cloudSubText').textContent = subText;
  paintTraffic(v);
  // 云端流量：储存端在线时用户在云端页上传计上传、本机收回这些文件计下载（网站 2026-10-30 起返回）
  const t = v.traffic;
  ['cloudTrafficK', 'cloudTrafficUp', 'cloudTrafficK2', 'cloudTrafficDown'].forEach((id) => { if ($(id)) $(id).hidden = !t; });
  if (t && $('cloudTrafficUp')) {
    const line = (used, total) => `已用 ${fmtSize(used)} / ${fmtSize(total)}，剩 ${fmtSize(Math.max(0, total - used))}`;
    $('cloudTrafficUp').textContent = line(t.up_used, t.up_total) + (t.online_enabled ? '' : '（在线云端上传未开放）');
    $('cloudTrafficDown').textContent = line(t.down_used, t.down_total) + (t.down_left <= 0 && t.down_total + t.up_total > 0 ? '，用完后在线上传的文件先留在云端' : '');
    $('cloudTrafficUp').title = $('cloudTrafficDown').title = '每月 1 号清零。离线时的云端上传和收回不计流量。流量包在网站「储存端 · 项目云端」购买。';
  }
  const warn = v.cloud_notice || (s && s.auto_renew && parseFloat(v.balance) < parseFloat(s.renew_price)
    ? `账户余额 ¥${v.balance}，不够下次自动续费 ¥${money(s.renew_price)}，请及时充值。` : '');
  $('cloudWarn').textContent = warn;
  $('cloudWarn').hidden = !warn;

  const plans = v.plans || [];
  $('cloudPlans').innerHTML = plans.map((p) => {
    const cur = s && s.plan === p.key;
    const subBtn = cur && s.auto_renew
      ? '<button class="btn sm" data-cancel="1">取消自动续费</button>'
      : `<button class="btn sm primary" data-plan="${esc(p.key)}" data-auto="1">连续订阅 ¥${money(p.sub_price)}/月</button>`;
    return `<div class="plan${cur ? ' on' : ''}">
      <div class="plan-gb">${p.gb} GB${cur ? ' <span class="pill">当前</span>' : ''}</div>
      <div class="plan-price">¥${money(p.sub_price)}<small>/月 连续订阅</small> <s>原价 ¥${money(p.month_price)}</s></div>
      <div class="row" style="gap:6px;margin:8px 0 0">
        ${subBtn}
        <button class="btn sm" data-plan="${esc(p.key)}" data-auto="0">单月 ¥${money(p.month_price)}</button>
      </div>
    </div>`;
  }).join('');
  $('cloudPlanHint').textContent = (v.can_buy ? '' : '扩容只对 Ultra 会员开放。') + (v.notice || '') + ` 当前余额 ¥${v.balance}。扩容和 Ultra 赠送的额度叠加；换大套餐立即生效、补本期差价，换小的在下次续费时生效。`;
  $('cloudPlans').querySelectorAll('[data-plan]').forEach((b) => {
    b.disabled = !v.can_buy;
    b.onclick = () => buyCloudPlan(plans.find((p) => p.key === b.dataset.plan), b.dataset.auto === '1', v);
  });
  const c = $('cloudPlans').querySelector('[data-cancel]');
  if (c) c.onclick = () => openDlg('取消自动续费', '', `<p>取消后扩容用到 ${esc(s.period_end)}，到期不再扣费。超出会员额度的文件可以下载，不能再上传。</p>`, async () => {
    const r = await call(api().CloudCancelPlan);
    toast(r.message || '已取消');
    paintCloudPlans(r.view);
  });
}

// 流量包：当月有效、可叠加；包月的每月 1 号自动续费
function paintTraffic(v) {
  const t = v && v.traffic;
  const box = $('trafficBox');
  if (!box) return;
  const plans = t && t.online_enabled ? t.plans || [] : [];
  const subs = t && t.subs || [];
  const renewals = subs.filter((s) => s.auto_renew);
  const hasRenewal = Boolean(t && t.auto_renew) || renewals.length > 0;
  box.hidden = !(plans.length || subs.length || hasRenewal);
  if (box.hidden) return;
  const current = renewals.length === 1 && plans.find((p) => p.key === renewals[0].plan);
  const cancelButton = '<button class="btn sm" data-traffic-cancel="1">取消流量包自动续费</button>';
  $('trafficPlans').innerHTML = plans.map((p) => {
    const renewing = p === current;
    const count = subs.filter((s) => s.plan === p.key).length;
    const badge = count ? ` <span class="pill">本月已购 ${count} 份${renewing ? ' · 自动续费中' : ''}</span>` : '';
    return `<div class="plan${renewing ? ' on' : ''}">
      <div class="plan-gb">上传 ${esc(p.up_gb)} GB + 下载 ${esc(p.down_gb)} GB${badge}</div>
      <div class="plan-price">¥${esc(money(p.price))}<small>/份</small></div>
      <div class="row traffic-actions">
        ${renewing ? cancelButton : `<button class="btn sm primary" data-traffic="${esc(p.key)}" data-auto="1">${hasRenewal ? '购买并改续此包' : '购买并自动续费'}</button>`}
        <button class="btn sm" data-traffic="${esc(p.key)}" data-auto="0">${count ? '本月再购一份' : '只买本月'}</button>
      </div>
    </div>`;
  }).join('');
  // Already-purchased packages may be absent from the current sales catalog.
  const unlisted = subs.filter((s) => !plans.some((p) => p.key === s.plan));
  const fallback = $('trafficRenewal');
  fallback.hidden = !(hasRenewal && !current);
  fallback.innerHTML = fallback.hidden ? '' : `<span>本机流量包已开启自动续费</span>${cancelButton}`;
  const bought = unlisted.map((s) => `上传 ${s.up_gb} GB + 下载 ${s.down_gb} GB${s.auto_renew ? '（自动续费中）' : ''}`).join('、');
  $('trafficHint').textContent = (bought ? `本月另已购：${bought}。` : '') +
    `流量包可叠加，本月额度用至 ${t.month} 月底。储存端在线时，用户端在「云端」页上传、储存端收回这些文件会计入流量。扫描共享的云端副本只计入存储容量。当前余额 ¥${v.balance}。`;
  $('trafficPlans').querySelectorAll('[data-traffic]').forEach((b) => {
    b.onclick = () => {
      const p = t.plans.find((x) => x.key === b.dataset.traffic);
      const auto = b.dataset.auto === '1';
      const renewal = auto
        ? (hasRenewal ? '从下月起改为每月 1 号续购此包，原流量包停止续费。' : '从下月起每月 1 号自动续购此包，余额不足时停止续费。')
        : (hasRenewal ? '本次只加购本月一份，原流量包继续按原约定续费。' : '本次只买本月一份，到月底结束。');
      openDlg(auto ? '购买并自动续费' : '购买本月流量包', '', `<p>本月新增一份 <b>上传 ${esc(p.up_gb)} GB + 下载 ${esc(p.down_gb)} GB</b>，立即扣 <b>¥${esc(money(p.price))}</b>，${esc(t.month)} 月底前有效。</p><p class="hint">${renewal}</p>`, async () => {
        const r = await call(api().CloudBuyTraffic, p.key, auto);
        toast(r.message || '已购买');
        paintCloudPlans(r.view);
        loadAccount();
      });
    };
  });
  const c = box.querySelector('[data-traffic-cancel]');
  if (c) c.onclick = () => openDlg('取消流量包自动续费', '', '<p>这台储存端本月已购的流量包可用到月底。取消后，下月停止自动续购流量包。</p>', async () => {
    const r = await call(api().CloudCancelTraffic);
    toast(r.message || '已取消');
    paintCloudPlans(r.view);
  });
}

function buyCloudPlan(p, auto, v) {
  if (!p) return;
  const body = auto
    ? `<p>连续订阅云端扩容 <b>${p.gb} GB</b>，现在扣 <b>¥${money(p.sub_price)}</b>，以后每月自动从账户余额扣 ¥${money(p.sub_price)}，随时可以取消。</p>
       <p class="hint">开通时余额须不少于 3 个月订阅费 ¥${money(p.min_balance)}（当前 ¥${esc(v.balance)}）。请保持余额充足，扣费失败容量只保留 3 天。</p>`
    : `<p>购买云端扩容 <b>${p.gb} GB</b> 一个月，扣 <b>¥${money(p.month_price)}</b>，到期不自动续费。</p>`;
  openDlg(auto ? '连续订阅' : '单月购买', '已有套餐时：同套餐顺延、换大的补差价、换小的下次续费生效。', body, async () => {
    const r = await call(api().CloudBuyPlan, p.key, auto);
    toast(r.message || '已购买');
    paintCloudPlans(r.view);
    loadAccount();
  });
  $('dlgOk').textContent = auto ? '确认订阅' : '确认购买';
}

async function loadOverview() {
  const o = await call(api().GetOverview);
  state.overview = o;

  if ($('titleVer')) $('titleVer').textContent = verLabel(o.version);
  if ($('root')) $('root').value = o.root || '';
  if ($('ztAddrs')) $('ztAddrs').textContent = (o.zeroTierAddrs || []).join('、') || '—';
  if ($('netCat')) $('netCat').textContent = o.netCategory || '未知';
  if ($('svcState2')) $('svcState2').textContent = o.serviceState;

  const alive = o.serviceAlive;
  $('svcDot').className = 'dot ' + (alive ? 'on' : 'off');
  $('svcText').textContent = alive ? '服务运行中' : o.serviceState;

  if (o.zeroTierNets && o.zeroTierNets.length && $('nwid') && !$('nwid').value) {
    $('nwid').value = o.zeroTierNets[0];
  } else if (o.status && o.status.networkId && $('nwid') && !$('nwid').value) {
    $('nwid').value = o.status.networkId;
  }
  syncZeroTierStep(o);

  const pend = (o.status && o.status.devicesPending) || 0;
  const badge = $('pendBadge');
  badge.textContent = pend;
  badge.hidden = pend === 0;
  refreshCapBadge();

  paintOverviewCards(o);
  paintProblem(o.problem);
  loadCloudPlans();
  await loadLicense();
  paintChecklist(o);
  syncWizardNav();
}

function paintProblem(msg) {
  ['problem', 'ovProblem'].forEach((id) => {
    const el = $(id);
    if (!el) return;
    if (msg) { el.textContent = msg; el.hidden = false; }
    else el.hidden = true;
  });
}

function paintOverviewCards(o) {
  if (!o) return;
  const s = o.status || {};
  if ($('statusKV')) {
    $('statusKV').innerHTML = `
    <div class="k">服务状态</div><div class="v">${esc(o.serviceState)}</div>
    <div class="k">对外地址</div><div class="v mono">${esc(s.listenIP || '—')}:${s.apiPort || '—'}</div>
    <div class="k">ZeroTier 网络</div><div class="v mono">${esc(s.networkId || '未设置')}</div>
    <div class="k">项目库目录</div><div class="v mono">${esc(s.root || o.root || '未设置')}</div>
    <div class="k">共享 / 项目</div><div class="v">${s.shares || 0} 个共享，${s.projects || 0} 个项目</div>
    <div class="k">设备</div><div class="v">${s.devicesTotal || 0} 台（${s.devicesPending || 0} 台待批准）</div>
    <div class="k">已运行</div><div class="v">${esc(s.uptime || '—')}</div>`;
  }
  if ($('diskText')) {
    if (s.diskTotalBytes) {
      const used = s.diskTotalBytes - s.diskFreeBytes;
      const pct = Math.round(used / s.diskTotalBytes * 100);
      $('diskText').textContent =
        `可用 ${fmtSize(s.diskFreeBytes)} / 共 ${fmtSize(s.diskTotalBytes)}（已用 ${pct}%）`;
      const bar = $('diskBar');
      if (bar) {
        bar.className = 'bar' + (s.diskFreeBytes < 10 * 1024 * 1024 * 1024 ? ' low' : '');
        if (bar.firstElementChild) bar.firstElementChild.style.width = pct + '%';
      }
    } else {
      $('diskText').textContent = o.root ? '服务未运行，读不到磁盘' : '未设置项目库';
    }
  }
}

function paintChecklist(o) {
  o = o || state.overview || {};
  const licOK = !!(state.license && state.license.ok);
  markCheck('wzLic', licOK);
  markCheck('wzRoot', !!(o.root || '').trim());
  markCheck('wzSvc', o.serviceState !== '未安装');
  markCheck('wzNet', (o.zeroTierAddrs || []).length > 0);
  markCheck('wzShare', !!(o.status && o.status.shares > 0));
  markCheck('wzPerm', !!(o.status && o.status.devicesTotal > 0 && o.status.devicesPending === 0));
}

async function loadLicense() {
  if (typeof api().LicenseStatus !== 'function') return;
  try {
    const now = Date.now();
    if (typeof api().RefreshLicense === 'function' && now - (state.lastLicSync || 0) > 10 * 60 * 1000) {
      state.lastLicSync = now;
      try { await api().RefreshLicense(); } catch (e) { /* 离线时仍显示本地已同步的票 */ }
    }
    const v = await api().LicenseStatus();
    state.license = v || {};
    if ($('licState')) $('licState').textContent = v && v.ok ? (v.message || '已激活，自动对码中') : (v && v.message) || '未激活';
    if ($('licCode')) $('licCode').textContent = (v && v.dailyCode) || '—';
    paintAcctBar();
  } catch (e) {
    if ($('licState')) $('licState').textContent = '读不到授权';
  }
}

function paintAcctBar() {
  const bar = $('acctBar');
  if (!bar) return;
  const acct = state.account || {};
  const u = acct.user || {};
  if (acct.loggedIn) {
    bar.classList.add('on');
    bar.textContent = '已登录 · ' + (u.username || '') + (u.balance != null ? ' · ¥' + u.balance : '');
    bar.title = '查看账号 / 退出登录';
  } else {
    bar.classList.remove('on');
    bar.textContent = '未登录';
    bar.title = '登录本站账号';
  }
}

function markCheck(id, done) {
  const el = $(id);
  if (!el) return;
  el.classList.toggle('ok', !!done);
  el.classList.toggle('todo', !done);
}

function syncZeroTierStep(o) {
  o = o || state.overview || {};
  const nwid = ($('nwid').value || '').trim().toLowerCase();
  const nets = (o.zeroTierNets || []).map((x) => String(x).toLowerCase());
  const hasAddr = (o.zeroTierAddrs || []).length > 0;
  const alreadyJoined = (nwid && nets.includes(nwid)) || (hasAddr && (!nwid || nets.length === 0 || nets.includes(nwid)));
  const isPrivate = String(o.netCategory || '').toLowerCase() === 'private';

  const join = $('btnJoin');
  join.textContent = alreadyJoined ? '已加入' : '加入网络';
  join.disabled = alreadyJoined;
  join.classList.toggle('primary', !alreadyJoined);
  join.classList.toggle('done', alreadyJoined);

  const priv = $('btnPrivate');
  priv.textContent = isPrivate ? '已经是专用网络' : '设为专用网络';
  priv.disabled = isPrivate || !hasAddr;
  priv.classList.toggle('done', isPrivate);
}

// ------------------------------------------------------------------ 第 1、2 步

$('nwid').addEventListener('input', () => syncZeroTierStep(state.overview));

$('btnJoin').onclick = async () => {
  if ($('btnJoin').disabled) return;
  const id = $('nwid').value.trim();
  if (!/^[0-9a-fA-F]{16}$/.test(id)) return toast('网络 ID 应为 16 位十六进制', true);
  await call(api().JoinZeroTier, id);
  toast('已发出加入请求。若面板需要审核，请到 ZeroTier 管理面板放行本机');
  setTimeout(loadOverview, 1500);
};

$('btnPrivate').onclick = async () => {
  if ($('btnPrivate').disabled) return;
  const cat = await call(api().SetNetworkPrivate);
  $('netCat').textContent = cat || '已设置';
  if (state.overview) state.overview.netCategory = cat || 'Private';
  toast('已设为专用网络');
  syncZeroTierStep(state.overview);
};

$('btnPickRoot').onclick = async () => {
  const dir = await call(api().PickRoot);
  if (dir) { $('root').value = dir; toast('项目库目录已设为 ' + dir); loadOverview(); }
};

$('btnSaveRoot').onclick = async () => {
  const dir = $('root').value.trim();
  if (!dir) return toast('请先填写目录', true);
  await call(api().SetRoot, dir);
  toast('已保存。若服务正在运行，请点「重启服务」使其生效');
  loadOverview();
};

$('btnOpenRoot').onclick = () => call(api().OpenRoot);

$('btnInstall').onclick = async () => {
  const st = await call(api().InstallService);
  toast('服务已安装：' + st);
  loadOverview();
};

$('btnRestart').onclick = async () => {
  const st = await call(api().RestartService);
  toast('服务已重启：' + st);
  loadOverview();
};

$('btnUninstall').onclick = async () => {
  if (!confirm('卸载服务后成员将无法访问项目库。项目文件不会被删除。确定卸载？')) return;
  const st = await call(api().UninstallService);
  toast('服务已卸载：' + st);
  loadOverview();
};

// ------------------------------------------------------------------ 第 3 步：分类勾选

function renderCats() {
  $('catChips').innerHTML = state.allCats.map((c) => {
    const on = state.categories.includes(c);
    return `<span class="chip${on ? ' on' : ''}" data-cat="${esc(c)}">${esc(c)}</span>`;
  }).join('');
  $('catChips').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => {
      const c = el.dataset.cat;
      const i = state.categories.indexOf(c);
      if (i >= 0) state.categories.splice(i, 1); else state.categories.push(c);
      renderCats();
    };
  });
}

$('btnAddCat').onclick = () => {
  const c = $('catNew').value.trim();
  if (!c) return;
  if (!state.allCats.includes(c)) state.allCats.push(c);
  if (!state.categories.includes(c)) state.categories.push(c);
  $('catNew').value = '';
  renderCats();
};

function renderTypes() {
  if (!$('typeChips')) return;
  $('typeChips').innerHTML = state.allTypes.map((c) => {
    const on = state.types.includes(c);
    return `<span class="chip${on ? ' on' : ''}" data-type="${esc(c)}">${esc(c)}</span>`;
  }).join('');
  $('typeChips').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => {
      const c = el.dataset.type;
      const i = state.types.indexOf(c);
      if (i >= 0) state.types.splice(i, 1); else state.types.push(c);
      renderTypes();
    };
  });
}

if ($('btnAddType')) {
  $('btnAddType').onclick = () => {
    const c = $('typeNew').value.trim();
    if (!c) return;
    if (!state.allTypes.includes(c)) state.allTypes.push(c);
    if (!state.types.includes(c)) state.types.push(c);
    $('typeNew').value = '';
    renderTypes();
  };
}

function shareKind() {
  const el = document.querySelector('input[name="shKind"]:checked');
  return el ? el.value : 'project';
}

function syncShareKindUI() {
  const scan = shareKind() === 'scan';
  $('scanPathRow').hidden = !scan;
  $('catRow').hidden = scan;
  if ($('typeRow')) $('typeRow').hidden = scan;
  $('projShareOpts').hidden = scan;
}

document.querySelectorAll('input[name="shKind"]').forEach((el) => {
  el.onchange = syncShareKindUI;
});

if ($('btnPickScan')) {
  $('btnPickScan').onclick = async () => {
    const dir = await call(api().PickScanPath);
    if (dir) $('scanPath').value = dir;
  };
}

$('btnCreateShare').onclick = async () => {
  const name = $('shName').value.trim();
  if (!name) return toast('请填写共享名称', true);
  if (shareKind() === 'scan') {
    const path = $('scanPath').value.trim();
    if (!path) return toast('请选择要绑定的本机目录', true);
    await call(api().CreateScanShare, name, path);
    toast('扫描共享「' + name + '」已绑定，原目录文件不会搬家');
    $('scanPath').value = '';
  } else {
    if (!state.categories.length) return toast('至少勾选一个分类', true);
    if (!state.types.length) return toast('至少勾选一个业务类型', true);
    await call(api().CreateShare, name, state.categories.slice(), parseInt($('shKeep').value, 10) || 8, state.types.slice());
    toast('共享「' + name + '」已创建');
  }
  $('shName').value = '';
  loadOverview();
  loadShares();
};

// ------------------------------------------------------------------ 共享管理

async function loadShares() {
  let list = [];
  try { list = await api().ListShares(); } catch (e) { list = []; }
  state.shares = list || [];

  let projects = [];
  try { projects = await api().ListAllProjects(); } catch (e) { projects = []; }
  state.projects = projects || [];

  const countByShare = {};
  state.projects.forEach((p) => {
    countByShare[p.shareId] = (countByShare[p.shareId] || 0) + 1;
  });

  const rows = state.shares.map((s, i) => {
    const scan = s.kind === 'scan';
    const mid = scan
      ? `<span class="mono">${esc(s.externalPath || '')}</span><div class="hint" data-scan-cloud-status>正在获取云端状态…</div>`
      : `<div class="share-cats">
           <div><span class="hint">业务类型</span> ${(s.types && s.types.length) ? catPills(s.types) : '<span class="type-none">未分类</span>'}</div>
           <div><span class="hint">项目分类</span> ${catPills(s.categories)}</div>
           <div class="hint" data-mirror-share-status>正在获取云端状态…</div>
         </div>`;
    const more = scan
      ? `<button type="button" data-act="scancloud" disabled>云端</button>
          <button type="button" data-act="rebind">更换路径</button>
          <button type="button" class="danger" data-act="del">删除</button>`
      : `<button type="button" data-act="sharemirror" disabled>共享云端保留</button>
          <button type="button" data-act="types">改业务类型</button>
          <button type="button" data-act="edit">改分类</button>
          <button type="button" data-act="keep">改版本</button>
          <button type="button" data-act="nocreate">${s.noCreate ? '允许新建' : '禁止新建'}</button>
          <button type="button" class="danger" data-act="del">删除</button>`;
    const last = i === state.shares.length - 1;
    const acts = `<button class="btn sm" data-act="up"${i === 0 ? ' disabled' : ''}>↑</button>
          <button class="btn sm" data-act="down"${last ? ' disabled' : ''}>↓</button>
          <button class="btn sm" data-act="rename">改名</button>
          <button class="btn sm" data-act="open">打开</button>
          <details class="more">
            <summary class="btn sm">更多</summary>
            <div class="more-menu">${more}</div>
          </details>`;
    return `
    <tr data-id="${esc(s.id)}" class="${state.shareFilter === s.id ? 'on' : ''}">
      <td><b>${esc(s.name)}</b></td>
      <td>${scan ? '扫描' : '项目'}</td>
      <td class="cats">${mid}<button type="button" class="sync-detail-link" data-act="syncdetails">同步明细</button></td>
      <td class="num">${scan ? '—' : (s.keepVer || '')}</td>
      <td>${scan ? '禁止' : (s.noCreate ? '禁止' : '允许')}</td>
      <td class="num">${scan ? '—' : (countByShare[s.id] || 0)}</td>
      <td class="act-cell"><div class="acts">${acts}</div></td>
    </tr>`;
  }).join('');
  $('shareRows').innerHTML = rows;
  $('shareEmpty').hidden = state.shares.length > 0;
  if ($('shareTabN')) $('shareTabN').textContent = state.shares.length;
  if ($('projTabN')) $('projTabN').textContent = state.projects.length;

  const runShareAct = (act, sh) => {
    if (!sh || !act) return;
    if (act === 'up') return moveShare(sh, -1);
    if (act === 'down') return moveShare(sh, 1);
    if (act === 'del') return delShare(sh);
    if (act === 'rename') return renameShare(sh);
    if (act === 'keep') return editKeepVer(sh);
    if (act === 'nocreate') return toggleShareNoCreate(sh);
    if (act === 'syncdetails') return openSyncDetails(sh.kind === 'scan' ? 'scan' : 'share', sh);
    if (act === 'scancloud') return toggleScanCloud(sh);
    if (act === 'sharemirror') return toggleShareMirror(sh);
    if (act === 'rebind') return rebindScanShare(sh);
    if (act === 'open') {
      if (sh.kind === 'scan') return openScanShare(sh);
      const rel = sh.dir || sh.name;
      if (typeof api().OpenUnderRoot === 'function' && rel) {
        return call(api().OpenUnderRoot, rel).then(() => toast('已在资源管理器中打开'));
      }
      return toast('当前程序过旧，请检查更新后再打开', true);
    }
    if (act === 'types') return editShareTypes(sh);
    return editShare(sh);
  };
  $('shareRows').querySelectorAll('[data-act]').forEach((b) => {
    b.onclick = (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      if (b.disabled) return;
      const row = b.closest('tr');
      const sh = state.shares.find((x) => x.id === row.dataset.id);
      const wrap = b.closest('details');
      if (wrap) wrap.removeAttribute('open');
      runShareAct(b.dataset.act, sh);
    };
  });
  $('shareRows').querySelectorAll('tr[data-id]').forEach((tr) => {
    tr.onclick = (ev) => {
      if (ev.target.closest('button, details, a, input')) return;
      const sh = state.shares.find((x) => x.id === tr.dataset.id);
      if (!sh || sh.kind === 'scan') return;
      state.shareFilter = sh.id;
      if (state.typeFilter && state.typeFilter !== '__none' && !(sh.types || []).includes(state.typeFilter)) {
        state.typeFilter = '';
      }
      renderProjectTable();
      $('shareRows').querySelectorAll('tr[data-id]').forEach((r) => r.classList.toggle('on', r.dataset.id === sh.id));
      showProjTaskPage(false);
      showShareTab('projects');
    };
  });
  renderProjectTable();
  loadCloudRetain();
  refreshScanCloud();
}


let stopSyncDetails;

function trackSyncCounts(dialog, scope) {
  const title = $('syncCountTitle'), note = $('syncCountNote'), transfer = $('syncCountTransfer');
  const fields = { synced: $('syncCountSynced'), unsynced: $('syncCountUnsynced'), checking: $('syncCountChecking') };
  const format = new Intl.NumberFormat('zh-CN');
  const validCount = n => Number.isSafeInteger(n) && n >= 0;
  let revision = 0, pending = false, timer, nextPoll = 0;

  function clear() {
    for (const el of Object.values(fields)) el.textContent = '—';
    title.textContent = '文件统计';
    transfer.hidden = true;
    transfer.textContent = '';
  }
  function schedule() {
    clearTimeout(timer);
    if (dialog.open && !document.hidden && !pending) {
      timer = setTimeout(() => refresh(), Math.max(0, nextPoll - Date.now()));
    }
  }
  async function refresh(newScope = false) {
    if (!dialog.open || (pending && !newScope)) return;
    clearTimeout(timer);
    const request = ++revision;
    if (newScope) clear();
    pending = true;
    note.textContent = '正在读取文件统计…';
    try {
      const [kind, id] = scope();
      const counts = await api().GetSyncDetailCounts(kind, id);
      if (!dialog.open || request !== revision) return;
      if (!counts || typeof counts.complete !== 'boolean' || !Object.keys(fields).every(key => validCount(counts[key]))) {
        throw new Error('文件统计暂不可用');
      }
      const total = counts.synced + counts.unsynced + counts.checking;
      const label = kind === 'project' ? '项目' : '共享';
      title.textContent = counts.complete ? label + '文件 · 共 ' + format.format(total) + ' 个'
        : total ? label + '文件 · 已统计 ' + format.format(total) + ' 个' : label + '文件 · 暂无完整统计';
      for (const [key, el] of Object.entries(fields)) {
        el.textContent = counts.complete || counts[key] > 0 ? format.format(counts[key]) : '—';
      }
      transfer.hidden = !validCount(counts.transferLeft);
      transfer.textContent = transfer.hidden ? '' : counts.transferLeft > 0
        ? '本轮待传 ' + format.format(counts.transferLeft) + ' 个文件' : '本轮文件已就绪，等待核验或发布';
      note.textContent = counts.note || (counts.complete ? '' : '统计尚不完整，显示当前已盘点的文件。');
    } catch (error) {
      if (!dialog.open || request !== revision) return;
      clear();
      note.textContent = String(error?.message || error || '文件统计暂不可用') + '。点「刷新」重试。';
    } finally {
      if (request === revision) {
        pending = false;
        nextPoll = Date.now() + 60_000;
        schedule();
      }
    }
  }
  document.addEventListener('visibilitychange', schedule);
  return {
    refresh,
    stop() {
      revision++;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', schedule);
    },
  };
}

function openSyncDetails(source, target) {
  if (stopSyncDetails) stopSyncDetails();
  const dialog = $('syncDetails');
  const project = $('syncDetailProject'), filter = $('syncDetailFilter'), search = $('syncDetailSearch');
  const prev = $('syncDetailPrev'), next = $('syncDetailNext'), retry = $('syncDetailRetry');
  const notice = $('syncDetailNotice'), page = $('syncDetailPage'), rows = $('syncDetailRows');
  const labels = { synced: '已同步', unsynced: '未同步', checking: '待核对' };
  let cursors = [''], nextCursor = '', revision = 0, timer, composing = false;
  const share = source === 'share';
  $('syncDetailScope').textContent = target.name;
  $('syncDetailProjectField').hidden = !share;
  project.replaceChildren();
  if (share) {
    project.add(new Option('全部项目', ''));
    for (const p of state.projects || []) {
      if (p.shareId === target.id) project.add(new Option(p.name, p.id));
    }
  }
  filter.value = 'all';
  search.value = '';
  if (!dialog.open) dialog.showModal();
  const scope = () => share && project.value ? ['project', project.value] : [source, target.id];
  const counts = trackSyncCounts(dialog, scope);
  function busy() {
    clearTimeout(timer);
    revision++;
    nextCursor = '';
    prev.disabled = next.disabled = true;
    retry.hidden = true;
    notice.textContent = '正在读取…';
    page.textContent = '';
    rows.replaceChildren();
    $('syncDetailList').scrollTop = 0;
  }
  async function load(firstPage = false) {
    if (!dialog.open) return;
    busy();
    if (firstPage) cursors = [''];
    const request = revision;
    const [kind, id] = scope();
    const query = { filter: filter.value, search: search.value.trim(), after: cursors[cursors.length - 1], limit: 100 };
    const current = () => dialog.open && request === revision;
    try {
      const result = await api().GetSyncDetails(kind, id, query);
      if (!current()) return;
      if (!result || (result.rows != null && !Array.isArray(result.rows))) throw new Error('明细读取不完整，请刷新。');
      const files = result.rows || [];
      for (const file of files) {
        const row = rows.insertRow();
        const path = row.insertCell();
        if (kind === 'share' && file.project) {
          const name = document.createElement('small');
          name.textContent = file.project;
          path.appendChild(name);
        }
        path.appendChild(document.createTextNode(file.path));
        const cell = row.insertCell();
        const status = document.createElement('span');
        status.className = 'sync-detail-state';
        status.dataset.status = file.status;
        status.textContent = labels[file.status] || '待核对';
        cell.appendChild(status);
        if (file.reason) {
          const reason = document.createElement('small');
          reason.textContent = file.reason;
          cell.appendChild(reason);
        }
        row.insertCell().textContent = Number.isFinite(file.size) && file.size >= 0 ? fmtSize(file.size) : '—';
      }
      const messages = result.note ? [result.note] : [];
      nextCursor = result.next || '';
      if (nextCursor && cursors.includes(nextCursor)) {
        nextCursor = '';
        messages.push('分页位置已失效，请刷新后重新查看。');
      }
      if (files.length === 0) messages.push(nextCursor ? '本页没有符合条件的文件，可继续翻页。' : '当前条件下没有文件记录。');
      notice.textContent = messages.join(' ');
      page.textContent = '第 ' + cursors.length + ' 页 · 本页 ' + files.length + ' 项';
      next.disabled = !nextCursor;
    } catch (error) {
      if (!current()) return;
      rows.replaceChildren();
      notice.textContent = String(error?.message || error || '读取明细失败，请重试。');
      retry.hidden = false;
    }
    prev.disabled = cursors.length < 2;
  }
  function queueSearch() {
    busy();
    if (!composing) timer = setTimeout(() => load(true), 250);
  }
  project.onchange = () => { load(true); counts.refresh(true); };
  filter.onchange = () => load(true);
  $('syncDetailRefresh').onclick = () => { load(true); counts.refresh(); };
  const startComposition = () => { composing = true; busy(); };
  const finishComposition = () => { composing = false; queueSearch(); };
  search.addEventListener('compositionstart', startComposition);
  search.addEventListener('compositionend', finishComposition);
  search.oninput = queueSearch;
  search.onkeydown = event => {
    if (event.key === 'Enter' && !composing && !event.isComposing) { event.preventDefault(); load(true); }
  };
  prev.onclick = () => { if (cursors.length > 1) { cursors.pop(); load(); } };
  next.onclick = () => { if (nextCursor) { cursors.push(nextCursor); load(); } };
  retry.onclick = () => load();
  $('syncDetailClose').onclick = () => dialog.close();
  stopSyncDetails = () => {
    counts.stop();
    clearTimeout(timer);
    revision++;
    search.removeEventListener('compositionstart', startComposition);
    search.removeEventListener('compositionend', finishComposition);
    stopSyncDetails = null;
  };
  dialog.onclose = () => { if (!dialog.open && stopSyncDetails) stopSyncDetails(); };
  load(true);
  counts.refresh(true);
}

let scanCloudShares = new Set();
let scanCloudRequest = 0;
let scanCloudLoading = false;
function scanCloudStatus(view, id, enabled) {
  if (!view) return '云端状态不可用';
  if (!enabled) return view.enabled ? '云端未开启' : '云端服务未开通';
  const active = view.active_snapshots && view.active_snapshots[id];
  const published = !!active;
  const previous = published ? ' · 已发布版本可用' : '';
  const service = view.service_state;
  if (service === '已停止') return '储存端服务已停止，请到「本机」启动服务' + previous;
  if (service === 'StartPending') return '储存端服务正在启动' + previous;
  if (service === 'StopPending') return '储存端服务正在停止' + previous;
  if (service === '未安装' || service === 'Unknown') return '无法确认储存端服务状态，请查看「本机」' + previous;

  const p = view.progress && view.progress[id];
  if (!p || p.state === 'pending') {
    if (published) return '云端目录已发布 · 等待本机进度';
    const since = p && Date.parse(p.updated);
    if (since > 0 && Date.now() - since >= 120000) {
      return '后台尚未报告首次盘点进度，请查看「本机」服务状态和服务日志';
    }
    return '已开启云端 · 等待后台开始首次盘点';
  }
  let phase;
  switch (p.state) {
    case 'scanning': phase = '盘点本地目录 · 已检查 ' + p.count + ' 项'; break;
    case 'checking': phase = '检查本地变更 · 已检查 ' + p.count + ' 项'; break;
    case 'reusing': phase = '核对并复用云端文件 · 清单 ' + p.ready + ' / ' + p.count + ' 项'; break;
    case 'syncing': phase = '同步文件 · 清单 ' + p.ready + ' / ' + p.count + ' 项（含目录和复用文件）'; break;
    case 'verifying': phase = '复核本地目录 · 已检查 ' + p.ready + ' 项'; break;
    case 'publishing': phase = '发布云端目录 · 等待网站确认'; break;
    case 'ready':
      if (!published) return '等待网站确认目录已发布';
      return p.snapshot === active ? '云端已同步 · ' + p.count + ' 项' : '已发布版本可用 · 等待本机核对版本';
    case 'failed': return '云端同步待重试 · ' + p.detail + previous;
    case 'status_unavailable': return '无法读取本地同步进度，请检查项目库的访问权限或服务日志' + previous;
    default: return '本地同步进度状态无法识别' + previous;
  }
  const updated = Date.parse(p.updated);
  const minutes = Math.floor((Date.now() - updated) / 60000);
  const prefix = published ? '已发布版本可用 · ' : '';
  if (updated > 0 && minutes >= 2) return prefix + '上次进度（' + minutes + ' 分钟前）· ' + phase;
  return prefix + phase;
}
function showScanCloud(v) {
  scanCloudShares = new Set(v && v.retain_shares || []);
  $('shareRows').querySelectorAll('tr[data-id]').forEach(row => {
    const button = row.querySelector('[data-act="scancloud"]');
    const status = row.querySelector('[data-scan-cloud-status]');
    if (!button || !status) return;
    const id = row.dataset.id;
    const enabled = scanCloudShares.has(id);
    button.disabled = !v || (!v.enabled && !enabled);
    button.textContent = enabled ? '关闭云端' : '开启云端';
    status.textContent = scanCloudStatus(v, id, enabled);
  });
}
async function refreshScanCloud() {
  if (scanCloudLoading || typeof api().ScanCloudState !== 'function' || !$('shareRows').querySelector('[data-act="scancloud"]')) return;
  scanCloudLoading = true;
  const serial = ++scanCloudRequest;
  let view = null;
  try { view = await api().ScanCloudState(); } catch (_) {} finally { scanCloudLoading = false; }
  if (serial === scanCloudRequest) showScanCloud(view);
}
async function toggleScanCloud(sh) {
  const on = !scanCloudShares.has(sh.id);
  const run = async () => {
    ++scanCloudRequest;
    try {
      const view = await call(api().SetScanCloudRetain, sh.id, on);
      showScanCloud(view);
    } catch (_) { await refreshScanCloud(); }
  };
  if (on) return run();
  openDlg('关闭扫描共享云端', '', '<p>关闭后成员将无法从云端访问此共享，云端副本将被清理。本机原文件保留。</p>', run);
}

let mirrorRequest = 0;
let mirrorLoading = false;
let mirrorChanging = false;

async function loadCloudRetain() {
  if (mirrorChanging || mirrorLoading || typeof api().CloudRetainState !== 'function') return;
  mirrorLoading = true;
  const request = ++mirrorRequest;
  try {
    const view = await api().CloudRetainState();
    if (request === mirrorRequest) applyCloudRetain(view);
  } catch (_) {
    if (request === mirrorRequest) {
      state.cloud.known = false;
      paintMirrorState();
    }
  } finally { mirrorLoading = false; }
}

function applyCloudRetain(v) {
  const c = state.cloud;
  const wasEnabled = c.enabled;
  c.known = !!v;
  c.enabled = !!(v && v.enabled);
  c.retain = new Set(v && v.projects || []);
  c.shares = new Set(v && v.retain_shares || []);
  c.shareSupport = !!(v && Array.isArray(v.retain_shares));
  c.individual = new Set(v && (v.individual_projects || v.projects) || []);
  c.progress = v && v.progress || {};
  c.service = v && v.service_state || '';
  if (wasEnabled !== c.enabled) renderProjectTable();
  paintMirrorState();
}

function mirrorProjectStatus(p) {
  const c = state.cloud;
  if (!c.known) return '云端状态不可用';
  const inherited = c.shares.has(p.shareId);
  if (!c.retain.has(p.id)) return inherited ? '随共享开启 · 等待网站登记项目' : '未开启';
  const source = inherited ? (c.individual.has(p.id) ? '共享及项目均已开启' : '随共享开启') : '已单独开启';
  if (c.service && c.service !== '运行中') return source + ' · 储存端服务' + c.service;
  const v = c.progress[p.id];
  if (!v) return source + ' · 等待首次核对';
  const count = v.total > 0 ? v.done + ' / ' + v.total + ' 项' : v.done + ' 项';
  const time = new Date(v.updated);
  const last = time.getTime() > 0 ? time.toLocaleString() : '';
  const stale = last && Date.now() - time.getTime() >= 120000;
  const phase = v.state === 'checking' ? '核对本地目录' : '处理云端变更';
  switch (v.state) {
    case 'checking':
    case 'syncing': return source + ' · ' + (stale ? '上次进度 ' + last + ' · ' : '') + phase + ' ' + count;
    case 'ready': return source + ' · 已核对完成' + (last ? ' · ' + last : '');
    case 'error': return source + ' · 待重试 · ' + (v.detail || '本轮同步未完成');
    default: return source + ' · 本地进度不可用';
  }
}

function paintMirrorState() {
  const c = state.cloud;
  $('projectMirrorScope').hidden = !c.enabled || !(state.shares || []).some(share => share.kind !== 'scan');
  const counts = new Map();
  const projects = new Map();
  for (const p of state.projects || []) {
    projects.set(p.id, p);
    if (!c.retain.has(p.id) && !c.shares.has(p.shareId)) continue;
    let group = counts.get(p.shareId);
    if (!group) { group = {total:0, ready:0, checking:0, syncing:0, error:0}; counts.set(p.shareId,group); }
    group.total++;
    const phase = (c.progress[p.id] || {}).state;
    if (['ready','checking','syncing','error'].includes(phase)) group[phase]++;
  }
  $('shareRows').querySelectorAll('tr[data-id]').forEach(row => {
    const text = row.querySelector('[data-mirror-share-status]');
    const button = row.querySelector('[data-act="sharemirror"]');
    if (!text || !button) return;
    const id = row.dataset.id;
    const on = c.shares.has(id);
    const group = counts.get(id);
    const details = [];
    if (group) {
      if (c.service && c.service !== '运行中') details.push('储存端服务' + c.service);
      else {
        if (group.checking) details.push('核对中 ' + group.checking);
        if (group.syncing) details.push('同步中 ' + group.syncing);
        if (group.error) details.push('待重试 ' + group.error);
        details.push('已核对 ' + group.ready + ' / ' + group.total + ' 个项目');
      }
    }
    button.disabled = mirrorChanging || !c.known || !c.enabled || !c.shareSupport;
    button.textContent = on ? '关闭共享云端保留' : '开启共享云端保留';
    if (!c.known) text.textContent = '云端状态不可用';
    else if (!c.enabled) text.textContent = '云端服务未开通';
    else if (on) text.textContent = ['共享云端保留已开启（含新增项目）', ...details].join(' · ');
    else text.textContent = [c.shareSupport ? '共享云端保留未开启' : '网站尚未支持共享级保留', ...(group ? [group.total + ' 个项目已单独开启', ...details] : [])].join(' · ');
  });
  $('projRows').querySelectorAll('[data-project-mirror]').forEach(el => {
    const p = projects.get(el.dataset.projectMirror);
    if (p) el.textContent = mirrorProjectStatus(p);
  });
}

async function changeMirrorSetting(fn, ...args) {
  if (mirrorChanging) return false;
  ++mirrorRequest;
  mirrorChanging = true;
  try {
    applyCloudRetain(await call(fn, ...args));
    return true;
  } finally {
    mirrorChanging = false;
    paintMirrorState();
    loadCloudRetain();
  }
}

function toggleShareMirror(sh) {
  const on = !state.cloud.shares.has(sh.id);
  const run = () => changeMirrorSetting(api().SetShareMirrorRetain, sh.id, on);
  if (on) return run();
  openDlg('关闭共享云端保留', '', `<p>关闭「${esc(sh.name)}」后，仅随共享开启的项目会清理云端副本。单独开启保留的项目继续同步。</p>`, run);
}

async function setCloudRetain(p, on) {
  const run = () => changeMirrorSetting(api().SetCloudRetain, p.id, on);
  if (on) return run();
  openDlg('关闭云端保留', '', `<p>关闭后会清理「${esc(p.name)}」的云端副本，储存端离线时用户将无法从云端下载。</p>`, run);
}

function closeProjMenu() {
  const m = $('projMenu');
  if (m) m.remove();
}

function positionPopup(popup, x, y) {
  popup.style.left = Math.max(4, Math.min(x, window.innerWidth - popup.offsetWidth - 4)) + 'px';
  popup.style.top = Math.max(4, Math.min(y, window.innerHeight - popup.offsetHeight - 4)) + 'px';
}

// 项目右键菜单
function openProjMenu(ev, p) {
  ev.preventDefault();
  closeProjMenu();
  const items = [['open', '打开文件夹'], ['rename', '改名']];
  if (typeof api().ProjectTasksJSON === 'function') items.push(['tasks', '进度']);
  if (state.cloud.enabled && state.cloud.known && !mirrorChanging) {
    if (!state.cloud.shares.has(p.shareId)) {
      items.push(state.cloud.retain.has(p.id) ? ['cloudOff', '关闭云端保留'] : ['cloudOn', '开启云端保留']);
    } else if (!state.cloud.individual.has(p.id)) {
      items.push(['cloudOn', '同时单独保留此项目']);
    }
  }
  const m = document.createElement('div');
  m.id = 'projMenu';
  m.className = 'more-menu ctx-menu';
  m.innerHTML = items.map(([k, t]) => `<button type="button" data-k="${k}"${k === 'cloudOff' ? ' class="danger"' : ''}>${t}</button>`).join('');
  document.body.appendChild(m);
  positionPopup(m, ev.clientX, ev.clientY);
  m.querySelectorAll('button').forEach((b) => {
    b.onclick = () => {
      closeProjMenu();
      const k = b.dataset.k;
      if (k === 'cloudOn' || k === 'cloudOff') return setCloudRetain(p, k === 'cloudOn');
      if (k === 'rename') return renameProject(p);
      if (k === 'tasks') return viewProjectTasks(p);
      if (typeof api().OpenProject !== 'function') return toast('当前程序过旧，请检查更新后再打开项目文件夹', true);
      return call(api().OpenProject, p.id).then(() => toast('已在资源管理器中打开'));
    };
  });
}
document.addEventListener('click', closeProjMenu);
document.addEventListener('scroll', closeProjMenu, true);
window.addEventListener('blur', closeProjMenu);

function filteredProjects() {
  const q = (state.projQ || '').toLowerCase();
  return (state.projects || []).filter((p) => {
    if (state.shareFilter && p.shareId !== state.shareFilter) return false;
    if (state.typeFilter === '__none' && p.type) return false;
    if (state.typeFilter && state.typeFilter !== '__none' && p.type !== state.typeFilter) return false;
    if (q && String(p.name || '').toLowerCase().indexOf(q) < 0) return false;
    return true;
  });
}

function fillProjFilters() {
  const shares = (state.shares || []).filter((s) => s.kind !== 'scan');
  if ($('projShareBtns')) {
    $('projShareBtns').innerHTML = `<span class="chip${!state.shareFilter ? ' on' : ''}" data-sid="">全部</span>` +
      shares.map((s) => `<span class="chip${state.shareFilter === s.id ? ' on' : ''}" data-sid="${esc(s.id)}">${esc(s.name)}</span>`).join('');
    $('projShareBtns').querySelectorAll('.chip').forEach((el) => {
      el.onclick = () => {
        state.shareFilter = el.dataset.sid || '';
        state.typeFilter = '';
        renderProjectTable();
        if ($('shareRows')) {
          $('shareRows').querySelectorAll('tr[data-id]').forEach((r) => r.classList.toggle('on', r.dataset.id === state.shareFilter));
        }
      };
    });
  }
  const sh = shares.find((s) => s.id === state.shareFilter);
  const types = sh ? (sh.types || []) : Array.from(new Set(shares.flatMap((s) => s.types || [])));
  if ($('projTypeSel')) {
    let html = '<option value="">全部类型</option>';
    types.forEach((t) => { html += `<option value="${esc(t)}">${esc(t)}</option>`; });
    html += '<option value="__none">未分类</option>';
    $('projTypeSel').innerHTML = html;
    $('projTypeSel').value = state.typeFilter || '';
  }
}

function renderProjectTable() {
  fillProjFilters();
  const list = filteredProjects();
  const prow = list.map((p) => {
    const typ = p.type
      ? esc(p.type)
      : '<span class="type-none">未分类</span>';
    return `
    <tr data-id="${esc(p.id)}">
      <td><b>${esc(p.name)}</b><br><button type="button" class="sync-detail-link" data-act="syncdetails" data-id="${esc(p.id)}">同步明细</button></td>
      <td>${typ}</td>
      <td>${esc(creatorShort(p.createdBy))}</td>
      <td class="mono">${esc(dateShort(p.createdAt))}</td>
      <td>${taskCell(p)}</td>
      ${state.cloud.enabled ? `<td class="hint" data-project-mirror="${esc(p.id)}">${esc(mirrorProjectStatus(p))}</td>` : ''}
      <td class="act-cell">
        <div class="acts">
          ${typeof api().ProjectTasksJSON === 'function' ? `<button class="btn sm" data-act="tasks" data-id="${esc(p.id)}">进度</button>` : ''}
          <button class="btn sm" data-act="rename" data-id="${esc(p.id)}">改名</button>
          <button class="btn sm" data-act="open" data-id="${esc(p.id)}">打开</button>
        </div>
      </td>
    </tr>`;
  }).join('');
  $('projRows').innerHTML = prow;
  $('projEmpty').hidden = list.length > 0;
  if ($('projCloudTh')) $('projCloudTh').hidden = !state.cloud.enabled;
  $('projRows').querySelectorAll('tr[data-id]').forEach((tr) => {
    tr.oncontextmenu = (ev) => {
      const p = state.projects.find((x) => x.id === tr.dataset.id);
      if (p) openProjMenu(ev, p);
    };
  });
  $('projRows').querySelectorAll('button').forEach((b) => {
    b.onclick = async () => {
      if (b.dataset.act === 'rename') {
        const p = state.projects.find((x) => x.id === b.dataset.id);
        return renameProject(p);
      }
      if (b.dataset.act === 'syncdetails') {
        const p = state.projects.find(x => x.id === b.dataset.id);
        if (p) openSyncDetails('project', p);
        return;
      }
      if (b.dataset.act === 'tasks') {
        const p = state.projects.find((x) => x.id === b.dataset.id);
        return viewProjectTasks(p);
      }
      if (typeof api().OpenProject !== 'function') {
        toast('当前程序过旧，请检查更新后再打开项目文件夹', true);
        return;
      }
      await call(api().OpenProject, b.dataset.id);
      toast('已在资源管理器中打开');
    };
  });
}

function catOptionList(current) {
  const seen = {};
  const out = [];
  (state.allCats || []).concat(current || []).forEach((c) => {
    if (!c || seen[c]) return;
    seen[c] = true;
    out.push(c);
  });
  return out;
}

function renderDlgCats(options, selected) {
  $('dlgBody').querySelector('#dlgChips').innerHTML = options.map((c) => {
    const on = selected.includes(c);
    return `<span class="chip${on ? ' on' : ''}" data-cat="${esc(c)}">${esc(c)}</span>`;
  }).join('');
  $('dlgBody').querySelectorAll('#dlgChips .chip').forEach((el) => {
    el.onclick = () => {
      const c = el.dataset.cat;
      const i = selected.indexOf(c);
      if (i >= 0) selected.splice(i, 1); else selected.push(c);
      renderDlgCats(options, selected);
    };
  });
}

async function editShareTypes(sh) {
  if (!sh || sh.kind === 'scan') return;
  const selected = (sh.types || []).slice();
  const options = selected.slice();
  const paint = () => {
    $('dlgBody').querySelector('#dlgChips').innerHTML = options.map((c) => {
      const on = selected.includes(c);
      return `<span class="chip${on ? ' on' : ''}" data-type="${esc(c)}">${esc(c)}</span>`;
    }).join('');
    $('dlgBody').querySelectorAll('#dlgChips .chip').forEach((el) => {
      el.onclick = () => {
        const c = el.dataset.type;
        const i = selected.indexOf(c);
        if (i >= 0) selected.splice(i, 1); else selected.push(c);
        paint();
      };
    });
  };
  openDlg(
    '修改业务类型',
    `共享「${sh.name}」：点掉即从模板删除（该类型下还有项目时会失败）。改名会同时改磁盘目录。`,
    `<div class="chips" id="dlgChips"></div>
     <div class="row" style="margin-top:10px">
       <input type="text" id="dlgTypeNew" placeholder="新类型名" style="width:180px" />
       <button class="btn sm" id="dlgAddType">添加</button>
     </div>
     <div class="row" style="margin-top:8px">
       <select id="dlgRenameOld" style="width:160px"></select>
       <input type="text" id="dlgRenameNew" placeholder="改成" style="width:140px" />
       <button class="btn sm" id="dlgRenameType">改名</button>
     </div>`,
    async () => {
      await call(api().SetShareTypes, sh.id, selected.slice());
      toast('已更新业务类型');
      loadShares();
    },
  );
  const fillRename = () => {
    $('dlgRenameOld').innerHTML = selected.map((t) => `<option value="${esc(t)}">${esc(t)}</option>`).join('');
  };
  paint();
  fillRename();
  $('dlgAddType').onclick = () => {
    const c = $('dlgTypeNew').value.trim();
    if (!c) return;
    if (!options.includes(c)) options.push(c);
    if (!selected.includes(c)) selected.push(c);
    $('dlgTypeNew').value = '';
    paint();
    fillRename();
  };
  $('dlgRenameType').onclick = async () => {
    const oldName = $('dlgRenameOld').value;
    const newName = $('dlgRenameNew').value.trim();
    if (!oldName || !newName || oldName === newName) return;
    await call(api().RenameShareType, sh.id, oldName, newName);
    toast('已改名');
    $('dlgMask').hidden = true;
    loadShares();
  };
}

async function editShare(sh) {
  const selected = (sh.categories || []).slice();
  const options = catOptionList(selected);
  openDlg(
    '修改分类模板',
    `共享「${sh.name}」：点击选择，可添加其他分类。至少选一个。`,
    `<div class="chips" id="dlgChips"></div>
     <div class="row" style="margin-top:10px">
       <input type="text" id="dlgCatNew" placeholder="其他分类名" style="width:180px" />
       <button class="btn sm" id="dlgAddCat">添加</button>
     </div>`,
    async () => {
      if (!selected.length) {
        toast('至少要有一个分类', true);
        return false;
      }
      await call(api().UpdateShare, sh.id, selected.slice(), sh.keepVer);
      toast('已更新分类');
      loadShares();
    },
  );
  renderDlgCats(options, selected);
  const addCat = () => {
    const c = $('dlgCatNew').value.trim();
    if (!c) return;
    if (!options.includes(c)) options.push(c);
    if (!selected.includes(c)) selected.push(c);
    $('dlgCatNew').value = '';
    renderDlgCats(options, selected);
  };
  $('dlgAddCat').onclick = addCat;
  $('dlgCatNew').onkeydown = (e) => {
    if (e.key === 'Enter') { e.preventDefault(); addCat(); }
  };
}

async function editKeepVer(sh) {
  const raw = prompt(`共享「${sh.name}」保留版本数（2~8）：`, String(sh.keepVer));
  if (raw == null) return;
  const keep = parseInt(raw, 10);
  if (isNaN(keep) || keep < 2 || keep > 8) return toast('保留版本数必须是 2 到 8', true);
  await call(api().UpdateShare, sh.id, sh.categories || [], keep);
  toast('已更新保留版本');
  loadShares();
}

async function toggleShareNoCreate(sh) {
  const next = !sh.noCreate;
  const tip = next
    ? `禁止在共享「${sh.name}」里新建项目？已有项目不受影响，仍可上传下载。`
    : `允许在共享「${sh.name}」里新建项目？`;
  if (!confirm(tip)) return;
  await call(api().SetShareNoCreate, sh.id, next);
  toast(next ? '已禁止新建项目' : '已允许新建项目');
  loadShares();
}

async function moveShare(sh, dir) {
  if (typeof api().ReorderShares !== 'function') {
    return toast('当前程序过旧，请检查更新后再排序', true);
  }
  const ids = state.shares.map((x) => x.id);
  const i = ids.indexOf(sh.id);
  const j = i + dir;
  if (i < 0 || j < 0 || j >= ids.length) return;
  const t = ids[i];
  ids[i] = ids[j];
  ids[j] = t;
  await call(api().ReorderShares, ids);
  toast('已调整顺序');
  return loadShares();
}

async function renameShare(sh) {
  const name = prompt(`把共享「${sh.name}」改名为：`, sh.name);
  if (name == null || !name.trim() || name.trim() === sh.name) return;
  await call(api().RenameShare, sh.id, name.trim());
  toast('共享已改名');
  loadShares();
}

async function renameProject(p) {
  if (!p) return;
  const name = prompt(`把项目「${p.name}」改名为：`, p.name);
  if (name == null || !name.trim() || name.trim() === p.name) return;
  await call(api().RenameProject, p.id, name.trim());
  toast('项目已改名');
  loadShares();
}

// ------------------------------------------------------------------ 项目任务

const TASK_TEXT = { pending: '未开始', doing: '进行中', done: '已完成', unassigned: '未分配' };
const TK = { project: null, data: null, people: [], edit: null };

function taskCell(p) {
  if (!p || !p.taskState) return '<span class="hint">—</span>';
  if (p.taskState === 'none') return '<span class="hint">未排期</span>';
  if (p.taskState === 'done') return `<span class="tag approved">${p.taskTotal}/${p.taskTotal} 已完成</span>`;
  return `${p.taskDone}/${p.taskTotal} · ${esc(p.taskCurrent || '')}`;
}

function taskTimes(a) {
  const parts = [];
  if (a.startedAt) parts.push('开始 ' + a.startedAt);
  if (a.completedAt) parts.push('完成 ' + a.completedAt);
  return parts.join('<br>');
}

function showProjTaskPage(on) {
  if ($('projListCard')) $('projListCard').hidden = !!on;
  if ($('projTaskCard')) $('projTaskCard').hidden = !on;
}

async function viewProjectTasks(p) {
  if (!p) return;
  const main = document.querySelector('.main');
  if (main) state.projScroll = main.scrollTop;
  TK.project = p;
  let data;
  try { data = JSON.parse(await call(api().ProjectTasksJSON, p.id) || 'null'); } catch (e) { return; }
  TK.data = data || { steps: [], rev: 0, summary: {} };
  showProjTaskPage(true);
  renderTaskView();
}

function renderTaskView() {
  const p = TK.project, d = TK.data;
  if (!p || !d) return;
  const steps = d.steps || [];
  const sum = d.summary || {};
  if ($('projTaskTitle')) $('projTaskTitle').textContent = '项目进度：' + p.name;
  if ($('projTaskHint')) {
    $('projTaskHint').textContent = (p.shareName ? '共享：' + p.shareName : '') +
      (p.type ? ' · ' + p.type : ' · 未分类');
  }
  if ($('btnProjTaskEdit')) $('btnProjTaskEdit').textContent = steps.length ? '编辑任务' : '创建任务';
  let body;
  if (!steps.length) {
    body = '<div class="task-view"><p class="hint">这个项目还没排任务。点「创建任务」设进度和负责人。</p></div>';
  } else {
    const rows = steps.map((st, i) => {
      const as = st.assignments || [];
      if (!as.length) {
        return `<tr><td>${i + 1}</td><td><b>${esc(st.name)}</b></td><td colspan="3"><span class="tag pending">未分配</span></td><td></td></tr>`;
      }
      return as.map((a, j) => {
        const next = a.status === 'pending' ? 'doing' : (a.status === 'doing' ? 'done' : '');
        const back = a.status === 'done' ? 'doing' : (a.status === 'doing' ? 'pending' : '');
        return `<tr>
          ${j === 0 ? `<td rowspan="${as.length}">${i + 1}</td><td rowspan="${as.length}"><b>${esc(st.name)}</b><div class="hint">${TASK_TEXT[st.state] || ''}</div></td>` : ''}
          <td>${a.role ? esc(a.role) + '：' : ''}${esc(a.accountName || '')}</td>
          <td><span class="tag ${a.status === 'done' ? 'approved' : (a.status === 'doing' ? 'pending' : '')}">${TASK_TEXT[a.status] || esc(a.status)}</span></td>
          <td class="mono" style="font-size:12px">${taskTimes(a)}</td>
          <td class="act-cell">
            ${next ? `<button class="btn sm" data-aid="${esc(a.id)}" data-from="${esc(a.status)}" data-to="${next}">代为${next === 'doing' ? '开始' : '完成'}</button>` : ''}
            ${back ? `<button class="btn sm" data-aid="${esc(a.id)}" data-from="${esc(a.status)}" data-to="${back}">退回</button>` : ''}
          </td>
        </tr>`;
      }).join('');
    }).join('');
    body = `<div class="task-view">
      <p class="hint">进度 ${sum.done || 0}/${sum.total || 0}${sum.current ? ' · 当前：' + esc(sum.current) : (sum.state === 'done' ? ' · 已完成' : '')}` +
      `${sum.startedAt ? ' · 开始于 ' + esc(sum.startedAt) : ''}${sum.state === 'done' && sum.completedAt ? ' · 完成于 ' + esc(sum.completedAt) : ''}` +
      `${d.updatedBy ? ' · 最近由 ' + esc(d.updatedBy) + ' 于 ' + esc(d.updatedAt || '') + ' 修改' : ''}</p>
      <table class="grid"><thead><tr><th style="width:32px">#</th><th style="width:22%">进度</th><th>分工 / 负责人</th><th style="width:80px">状态</th><th style="width:170px">时间</th><th style="width:150px">操作</th></tr></thead>
      <tbody>${rows}</tbody></table></div>`;
  }
  if ($('projTaskBody')) $('projTaskBody').innerHTML = body;
  const root = $('projTaskBody') || document;
  root.querySelectorAll('button[data-aid]').forEach((b) => {
    b.onclick = async () => {
      const to = b.dataset.to;
      const tip = to === 'done' ? '代为标记完成？会写入项目操作记录。' : (b.textContent === '退回' ? `退回到「${TASK_TEXT[to]}」？` : '代为标记开始？');
      if (!confirm(tip)) return;
      let data;
      try { data = JSON.parse(await call(api().SetTaskStatus, TK.project.id, b.dataset.aid, b.dataset.from, to) || 'null'); } catch (e) { return viewProjectTasks(TK.project); }
      TK.data = data;
      toast('已更新');
      renderTaskView();
      loadShares();
    };
  });
}

function tkPersonOptions(selected, oldName) {
  let found = !selected;
  const opts = ['<option value="0">选择负责人</option>'].concat(TK.people.map((x) => {
    if (x.accountId === selected) found = true;
    return `<option value="${x.accountId}" ${x.accountId === selected ? 'selected' : ''}>${esc(x.name)}${x.role === 'owner' ? '（管理员）' : (x.role === 'deputy' ? '（副管理员）' : '')}</option>`;
  }));
  if (!found) opts.push(`<option value="${selected}" selected>${esc(oldName || ('账号 ' + selected))}（已不在名单）</option>`);
  return opts.join('');
}

function tkSync() {
  $('dlgBody').querySelectorAll('.te-step').forEach((el) => {
    const st = TK.edit[Number(el.dataset.i)];
    if (!st) return;
    st.name = el.querySelector('[data-f="name"]').value;
    el.querySelectorAll('.te-row').forEach((row) => {
      const a = st.assignments[Number(row.dataset.j)];
      if (!a) return;
      a.role = row.querySelector('[data-f="role"]').value;
      a.accountId = Number(row.querySelector('[data-f="who"]').value) || 0;
    });
  });
}

function tkRender() {
  const html = TK.edit.map((st, i) => `<div class="te-step" data-i="${i}">
      <div class="te-head">
        <span class="hint" style="min-width:22px;margin:0">${i + 1}.</span>
        <input type="text" data-f="name" maxlength="40" placeholder="进度名称，如 看现场" value="${esc(st.name || '')}" />
        <button class="btn sm" data-act="up" ${i === 0 ? 'disabled' : ''}>↑</button>
        <button class="btn sm" data-act="down" ${i === TK.edit.length - 1 ? 'disabled' : ''}>↓</button>
        <button class="btn sm danger" data-act="rm-step">删除</button>
      </div>
      ${st.assignments.map((a, j) => `<div class="te-row" data-j="${j}">
        <input type="text" data-f="role" maxlength="20" placeholder="分工（可不填）" value="${esc(a.role || '')}" />
        <select data-f="who">${tkPersonOptions(a.accountId, a.accountName)}</select>
        ${a.status && a.status !== 'pending' ? `<span class="hint" style="margin:0" title="换人后该行重新开始">${TASK_TEXT[a.status]}</span>` : ''}
        <button class="btn sm" data-act="rm-row">移除</button>
      </div>`).join('')}
      <div class="te-add"><button class="btn sm" data-act="add-row">${st.assignments.length ? '再加一人' : '指定负责人'}</button></div>
    </div>`).join('') || '<p class="hint">还没有进度。</p>';
  $('tkSteps').innerHTML = html;
  $('tkSteps').querySelectorAll('button[data-act]').forEach((b) => {
    b.onclick = () => {
      tkSync();
      const i = Number(b.closest('.te-step').dataset.i);
      const act = b.dataset.act;
      if (act === 'up' && i > 0) [TK.edit[i - 1], TK.edit[i]] = [TK.edit[i], TK.edit[i - 1]];
      if (act === 'down' && i < TK.edit.length - 1) [TK.edit[i + 1], TK.edit[i]] = [TK.edit[i], TK.edit[i + 1]];
      if (act === 'rm-step') {
        const st = TK.edit[i];
        if (st.assignments.some((a) => a.status && a.status !== 'pending') &&
            !confirm(`「${st.name}」已有人开始或完成，删除后记录一并清掉。确定删除？`)) return;
        TK.edit.splice(i, 1);
      }
      if (act === 'add-row') TK.edit[i].assignments.push({ id: '', role: '', accountId: 0 });
      if (act === 'rm-row') TK.edit[i].assignments.splice(Number(b.closest('.te-row').dataset.j), 1);
      tkRender();
    };
  });
}

function tkAddStep(name) {
  tkSync();
  TK.edit.push({ id: '', name: name || '', assignments: [{ id: '', role: '', accountId: 0 }] });
  tkRender();
}

async function openTaskEditor() {
  let people;
  try { people = JSON.parse(await call(api().AssigneesJSON) || '[]'); } catch (e) { return; }
  TK.people = people || [];
  TK.edit = (TK.data.steps || []).map((st) => ({
    id: st.id, name: st.name,
    assignments: (st.assignments || []).map((a) => ({ id: a.id, role: a.role, accountId: a.accountId, accountName: a.accountName, status: a.status })),
  }));
  const quick = ['看现场', '资料扫描', '出初稿', '终稿', '存档'];
  const body = `<div class="task-view">
    ${TK.people.length ? '' : '<p class="hint" style="color:#c0392b">还没有已登录本站的成员，暂时只能建进度、不能指定负责人。</p>'}
    <div id="tkSteps" class="te-steps"></div>
    <div class="row" style="gap:6px;flex-wrap:wrap">
      <button class="btn sm primary" id="btnTkAdd">＋ 添加进度</button>
      <span class="hint" style="margin:0">常用：</span>
      ${quick.map((n) => `<button class="btn sm" data-quick="${esc(n)}">${esc(n)}</button>`).join('')}
    </div>
    <p class="hint" id="tkErr" style="color:#c0392b" hidden></p>
  </div>`;
  openDlg((TK.edit.length ? '编辑任务：' : '创建任务：') + TK.project.name,
    '进度名称自由填写，从上到下就是先后顺序。多人负责时填上分工（如 土建、安装）。换人后该行重新开始。',
    body, saveTaskEditor);
  $('dlgOk').textContent = '保存';
  $('btnTkAdd').onclick = () => tkAddStep('');
  $('dlgBody').querySelectorAll('[data-quick]').forEach((b) => { b.onclick = () => tkAddStep(b.dataset.quick); });
  tkRender();
}

async function saveTaskEditor() {
  tkSync();
  const err = (m) => { $('tkErr').textContent = m; $('tkErr').hidden = false; return false; };
  const steps = [];
  for (let i = 0; i < TK.edit.length; i++) {
    const st = TK.edit[i];
    const name = (st.name || '').trim();
    if (!name) return err(`第 ${i + 1} 条进度没有名称`);
    const rows = st.assignments.filter((a) => a.accountId || (a.role || '').trim());
    if (rows.some((a) => !a.accountId)) return err(`「${name}」有一行没选负责人`);
    steps.push({ id: st.id || '', name, assignments: rows.map((a) => ({ id: a.id || '', role: (a.role || '').trim(), accountId: a.accountId })) });
  }
  let data;
  try {
    data = JSON.parse(await api().SaveProjectSteps(TK.project.id, TK.data.rev || 0, JSON.stringify(steps)) || 'null');
  } catch (e) {
    return err(String((e && e.message) || e));
  }
  TK.data = data;
  toast('任务已保存');
  loadShares();
  renderTaskView();
  return false;
}

async function delShare(sh) {
  const tip = sh.kind === 'scan'
    ? `取消扫描共享「${sh.name}」？只取消共享，不会删除绑定目录里的文件。`
    : `删除共享「${sh.name}」？共享下必须先没有项目。磁盘目录不会被删。`;
  if (!confirm(tip)) return;
  await call(api().DeleteShare, sh.id);
  toast(sh.kind === 'scan' ? '已取消共享（本机文件还在）' : '已删除');
  loadShares();
  loadOverview();
}

async function openScanShare(sh) {
  await call(api().OpenScanShare, sh.id);
}

async function rebindScanShare(sh) {
  const dir = await call(api().PickScanPath);
  if (!dir) return;
  if (!confirm(`把扫描共享「${sh.name}」改绑到：\n${dir}\n\n不会搬移旧目录里的文件。`)) return;
  await call(api().RebindScanShare, sh.id, dir);
  toast('已更换绑定路径');
  loadShares();
}

// ------------------------------------------------------------------ 权限管理

const STATUS_TEXT = {
  pending: '等待批准', approved: '已批准', revoked: '已吊销', suspended: '已冻结',
};

const ROLE_TEXT = { owner: '管理员', deputy: '副管理员', member: '成员', unverified: '未登录本站' };

async function loadMembersInfo() {
  state.members = null;
  if (typeof api().GetMembers !== 'function') return;
  try { state.members = JSON.parse(await api().GetMembers() || 'null'); } catch (e) { state.members = null; }
  const m = state.members;
  const rb = $('roleBanner');
  const lb = $('legacyAdminBanner');
  if (!m) { rb.hidden = true; lb.hidden = true; return; }
  const names = {};
  (m.members || []).forEach((x) => { names[x.accountId] = x.name; });
  const deps = (m.deputyIds || []).map((id) => esc(names[id] || ('账号 ' + id)));
  rb.innerHTML = m.ownerId
    ? `管理员：<b>${esc(m.ownerName || names[m.ownerId] || ('账号 ' + m.ownerId))}</b>（激活本机储存端的本站账号）` +
      ` · 副管理员：${deps.length ? deps.join('、') : '无'}` +
      '<span class="hint" style="margin-left:8px">管理员、副管理员在所有共享上不受勾选限制，可在用户端「设置 → 成员」派工、改权限。</span>'
    : '本机尚未激活，暂无管理员。激活后，激活所用的本站账号即为管理员。';
  rb.hidden = false;
  lb.hidden = !m.legacyAdmins;
  lb.textContent = m.legacyAdmins
    ? `还有 ${m.legacyAdmins} 台设备勾着旧版「管理员」。它们升级用户端并登录本站后，会自动转为副管理员。`
    : '';
}

const deviceRemarkFields = [
  ['name', '名称', 80],
  ['company', '公司', 120],
  ['branch', '分公司', 120],
  ['phone', '电话', 50],
  ['other', '其他信息', 1000],
];

function deviceRemarkItems(d) {
  const remark = d.remark || {};
  return deviceRemarkFields.filter(([key]) => remark[key]);
}

function hideDeviceRemarkTip() {
  $('deviceRemarkTip').hidden = true;
}

function closeDeviceMenu() {
  $('deviceMenu').hidden = true;
}

function closeDeviceOverlays() {
  closeDeviceMenu();
  hideDeviceRemarkTip();
}

function showDeviceRemarkTip(d, x, y) {
  if (!$('deviceMenu').hidden || !$('dlgMask').hidden) return;
  const rows = deviceRemarkItems(d).map(([key, label]) =>
    `<dt>${label}</dt><dd${key === 'other' ? ' class="remark-other"' : ''}>${esc(d.remark[key])}</dd>`);
  if (!rows.length) return;
  const tip = $('deviceRemarkTip');
  tip.innerHTML = `<dl>${rows.join('')}</dl>`;
  tip.hidden = false;
  positionPopup(tip, x + 14, y + 16);
}

function openDeviceMenu(d, x, y) {
  if (typeof api().SetDeviceRemark !== 'function') return;
  hideDeviceRemarkTip();
  const menu = $('deviceMenu');
  menu.dataset.device = d.id;
  menu.hidden = false;
  positionPopup(menu, x, y);
  $('btnDeviceRemark').focus();
}

function editDeviceRemark(d) {
  const remark = d.remark || {};
  const fields = deviceRemarkFields.map(([key, label, limit]) => {
    const value = esc(remark[key] || '');
    const control = key === 'other'
      ? `<textarea id="deviceRemark-${key}" rows="4" maxlength="${limit}">${value}</textarea>`
      : `<input id="deviceRemark-${key}" type="${key === 'phone' ? 'tel' : 'text'}" maxlength="${limit}" value="${value}" />`;
    return `<label for="deviceRemark-${key}"><span>${label}</span>${control}</label>`;
  }).join('');
  openDlg('设备备注', d.machine || d.displayName, `<div class="device-remark-form">${fields}</div>`, async () => {
    const updated = {};
    for (const [key] of deviceRemarkFields) updated[key] = $(`deviceRemark-${key}`).value.trim();
    $('dlgOk').disabled = true;
    $('dlgCancel').disabled = true;
    try {
      await call(api().SetDeviceRemark, d.id, updated);
      await loadDevices();
      toast('设备备注已保存');
    } finally {
      $('dlgOk').disabled = false;
      $('dlgCancel').disabled = false;
    }
  });
  $('dlgOk').textContent = '保存';
  $('deviceRemark-name').focus();
}

$('btnDeviceRemark').onclick = () => {
  const d = state.devices.find((device) => device.id === $('deviceMenu').dataset.device);
  closeDeviceMenu();
  if (d) editDeviceRemark(d);
};
document.addEventListener('click', closeDeviceMenu);
document.addEventListener('scroll', closeDeviceOverlays, true);
window.addEventListener('blur', closeDeviceOverlays);
window.addEventListener('resize', closeDeviceOverlays);
document.addEventListener('keydown', (ev) => {
  if (ev.key === 'Escape') closeDeviceOverlays();
});

let devicesLoadVersion = 0;
async function loadDevices() {
  const version = ++devicesLoadVersion;
  closeDeviceOverlays();
  if (!state.shares.length) await loadShares();
  let list = [];
  try { list = await api().ListDevices(); } catch (e) { list = []; }
  if (version !== devicesLoadVersion) return;
  await loadMembersInfo();
  if (version !== devicesLoadVersion) return;
  state.devices = list || [];

  $('devRows').innerHTML = state.devices.map((d) => {
    const network = d.zeroTierName ? `<span class="device-zt-name"> · ${esc(d.zeroTierName)}</span>` : '';
    const machine = `${esc(d.machine)}${network}`;
    const who = d.displayName ? `${esc(d.displayName)}<br><span class="hint">${machine}</span>` : machine;
    const described = deviceRemarkItems(d).length ? ' aria-describedby="deviceRemarkTip"' : '';
    return `<tr data-id="${esc(d.id)}">
      <td class="device-name-cell"><span class="device-label" tabindex="0"${described}>${who}</span><div class="hint mono">${esc(d.ip || '')}</div></td>
      <td>
        <span class="tag ${esc(d.status)}">${STATUS_TEXT[d.status] || esc(d.status)}</span>
        ${d.note ? `<div class="hint">${esc(d.note)}</div>` : ''}
        ${roleLine(d)}
      </td>
      <td class="perm-sum">${permSummary(d)}</td>
      <td class="act-cell">
        <div class="acts">
          <button class="btn sm" data-act="edit">设权限</button>
          ${d.status === 'approved' && d.accountVerified && d.role !== 'owner' && typeof api().SetDeputy === 'function'
            ? `<button class="btn sm" data-act="deputy">${d.role === 'deputy' ? '取消副管理员' : '设为副管理员'}</button>`
            : ''}
          ${d.status === 'approved'
            ? '<button class="btn sm danger" data-act="revoke">吊销</button>'
            : '<button class="btn sm primary" data-act="approve">批准</button>'}
          <button class="btn sm danger" data-act="del">删除</button>
        </div>
      </td>
    </tr>`;
  }).join('');
  $('devEmpty').hidden = state.devices.length > 0;

  $('devRows').querySelectorAll('tr').forEach((row, i) => {
    const d = state.devices[i];
    const label = row.querySelector('.device-label');
    row.oncontextmenu = (ev) => {
      ev.preventDefault();
      openDeviceMenu(d, ev.clientX, ev.clientY);
    };
    label.onkeydown = (ev) => {
      if (ev.key !== 'ContextMenu' && !(ev.shiftKey && ev.key === 'F10')) return;
      ev.preventDefault();
      const rect = label.getBoundingClientRect();
      openDeviceMenu(d, rect.left, rect.bottom);
    };
    label.onmouseenter = (ev) => showDeviceRemarkTip(d, ev.clientX, ev.clientY);
    label.onmousemove = (ev) => {
      const tip = $('deviceRemarkTip');
      if (!tip.hidden) positionPopup(tip, ev.clientX + 14, ev.clientY + 16);
    };
    label.onmouseleave = hideDeviceRemarkTip;
    label.onfocus = () => {
      const rect = label.getBoundingClientRect();
      showDeviceRemarkTip(d, rect.right, rect.bottom);
    };
    label.onblur = hideDeviceRemarkTip;
  });

  $('devRows').querySelectorAll('button').forEach((b) => {
    b.onclick = () => {
      const id = b.closest('tr').dataset.id;
      if (b.dataset.act === 'edit') return editDevPerms(id, false);
      if (b.dataset.act === 'approve') return editDevPerms(id, true);
      if (b.dataset.act === 'deputy') return toggleDeputy(id);
      if (b.dataset.act === 'revoke') return setDevStatus(id, 'revoked');
      return delDevice(id);
    };
  });
}

function roleLine(d) {
  if (d.role === 'owner' || d.role === 'deputy') return `<div class="hint"><b>${ROLE_TEXT[d.role]}</b></div>`;
  if (d.role === 'unverified' && d.admin) return '<div class="hint">旧版管理员（待登录本站后转换）</div>';
  if (d.role === 'unverified') return '<div class="hint">未登录本站</div>';
  return '';
}

async function toggleDeputy(id) {
  const d = state.devices.find((x) => x.id === id);
  if (!d || !d.accountId) return;
  const on = d.role !== 'deputy';
  const who = d.displayName || d.accountName || d.machine;
  const tip = on
    ? `把「${who}」设为副管理员？该账号名下所有电脑都能看全部共享、派工和改成员权限。`
    : `取消「${who}」的副管理员？取消后按各共享勾选的权限使用。`;
  if (!confirm(tip)) return;
  await call(api().SetDeputy, d.accountId, on);
  toast(on ? '已设为副管理员' : '已取消副管理员');
  loadDevices();
}

function permSummary(d) {
  if (d.role === 'owner' || d.role === 'deputy') return '<span class="hint">全部共享（不受勾选限制）</span>';
  if (!state.shares.length) return '<span class="hint">还没有共享</span>';
  return state.shares.map((s) => {
    const p = (d.perms && d.perms[s.id]) || {};
    const parts = [];
    if (p.download) parts.push('下');
    if (p.upload) parts.push('上');
    if (p.delete) parts.push('删');
    if (p.move && s.kind !== 'scan') parts.push('移');
    if (p.cloud && s.kind !== 'scan') parts.push('云');
    const t = parts.length ? parts.join('+') : '无';
    return `${esc(s.name)}：${t}`;
  }).join(' · ');
}

function collectDlgPerms() {
  const perms = {};
  $('dlgBody').querySelectorAll('input[data-share]').forEach((cb) => {
    const s = cb.dataset.share;
    perms[s] = perms[s] || { download: false, upload: false, delete: false, move: false, cloud: false };
    perms[s][cb.dataset.kind] = cb.checked;
  });
  return perms;
}

function syncPermColumn(root, kind) {
  const boxes = root.querySelectorAll('input[data-share][data-kind="' + kind + '"]');
  const all = root.querySelector('input[data-perm-all="' + kind + '"]');
  if (!all || !boxes.length) return;
  let n = 0;
  boxes.forEach((cb) => { if (cb.checked) n++; });
  all.checked = n === boxes.length;
  all.indeterminate = n > 0 && n < boxes.length;
}

function wirePermColumnToggles(root) {
  if (!root) return;
  root.querySelectorAll('input[data-perm-all]').forEach((all) => {
    all.onchange = () => {
      const kind = all.dataset.permAll;
      root.querySelectorAll('input[data-share][data-kind="' + kind + '"]').forEach((cb) => {
        cb.checked = all.checked;
      });
      all.indeterminate = false;
    };
  });
  root.querySelectorAll('input[data-share][data-kind]').forEach((cb) => {
    cb.addEventListener('change', () => syncPermColumn(root, cb.dataset.kind));
  });
  ['download', 'upload', 'delete', 'move', 'cloud'].forEach((k) => syncPermColumn(root, k));
}

async function editDevPerms(id, approve) {
  const d = state.devices.find((x) => x.id === id);
  if (!d) return;
  if (!state.shares.length) return toast('还没有共享，请先建共享', true);
  let base = d.perms || {};
  let prefilled = false;
  if (approve && d.accountVerified && typeof api().MemberPrefill === 'function') {
    try {
      const pf = await api().MemberPrefill(id);
      if (pf && Object.keys(pf).length) { base = pf; prefilled = true; }
    } catch (e) { /* 预填失败按空白处理 */ }
  }
  const rows = state.shares.map((s) => {
    const p = base[s.id] || {};
    const moveCell = s.kind === 'scan'
      ? '<td></td>'
      : `<td><label><input type="checkbox" data-share="${esc(s.id)}" data-kind="move" ${p.move ? 'checked' : ''}/> 可移动</label></td>`;
    const cloudCell = s.kind === 'scan'
      ? '<td></td>'
      : `<td><label title="项目右键「已存档」关闭云端快照，会删掉云端副本"><input type="checkbox" data-share="${esc(s.id)}" data-kind="cloud" ${p.cloud ? 'checked' : ''}/> 关闭云端</label></td>`;
    return `<tr>
      <td>${esc(s.name)}</td>
      <td><label><input type="checkbox" data-share="${esc(s.id)}" data-kind="download" ${p.download ? 'checked' : ''}/> 可下载</label></td>
      <td><label><input type="checkbox" data-share="${esc(s.id)}" data-kind="upload" ${p.upload ? 'checked' : ''}/> ${s.kind === 'scan' ? '可上传/建夹/改名' : '可上传'}</label></td>
      <td><label><input type="checkbox" data-share="${esc(s.id)}" data-kind="delete" ${p.delete ? 'checked' : ''}/> 可删除</label></td>
      ${moveCell}
      ${cloudCell}
    </tr>`;
  }).join('');
  openDlg(
    approve ? '批准并设置权限' : '设置权限',
    (d.displayName || d.machine) + (approve ? '：勾选后确定即批准。' : '：勾选后确定即保存。') +
      (prefilled ? '已按该账号其他电脑的权限预填。' : '') +
      (d.role === 'owner' || d.role === 'deputy' ? '（该账号是' + ROLE_TEXT[d.role] + '，勾选只在取消其身份后生效。）' : ''),
    `<table class="perm-table perm-batch"><thead><tr><th>共享</th>` +
      `<th style="width:110px"><label><input type="checkbox" data-perm-all="download"/> 可下载</label></th>` +
      `<th style="width:110px"><label><input type="checkbox" data-perm-all="upload"/> 可上传</label></th>` +
      `<th style="width:110px"><label><input type="checkbox" data-perm-all="delete"/> 可删除</label></th>` +
      `<th style="width:110px"><label><input type="checkbox" data-perm-all="move"/> 可移动</label></th>` +
      `<th style="width:110px"><label title="项目右键「已存档」关闭云端快照，会删掉云端副本"><input type="checkbox" data-perm-all="cloud"/> 关闭云端</label></th>` +
      `</tr></thead><tbody>${rows}</tbody></table>`,
    async () => {
      await saveDevPerms(id, approve ? 'approved' : null, collectDlgPerms());
    },
  );
  wirePermColumnToggles($('dlgBody'));
}

async function saveDevPerms(id, approve, perms) {
  if (!perms) perms = {};
  if (approve) {
    const r = await call(api().ApproveDevice, id, perms, false);
    const synced = r && (r.nameSynced || r.nameSynced === 0) ? Number(r.nameSynced) : 0;
    const warn = r && r.warn ? String(r.warn) : '';
    if (warn) toast('已批准。人名未同步：' + warn);
    else if (synced > 0) toast('已批准，人名已同步 ' + synced + ' 台');
    else toast('已批准并保存权限');
  } else {
    await call(api().SetDevicePerms, id, perms, false);
    toast('权限已保存');
  }
  loadDevices();
  loadOverview();
}

async function setDevStatus(id, status) {
  const note = status === 'revoked' ? (prompt('吊销原因（可留空）：', '') || '') : '';
  await call(api().SetDeviceStatus, id, status, note);
  toast('已更新');
  loadDevices();
  loadOverview();
}

async function delDevice(id) {
  if (!confirm('删除这台设备的记录？该机器再次连接时需要重新批准。')) return;
  await call(api().DeleteDevice, id);
  toast('已删除');
  loadDevices();
}

$('btnReloadDev').onclick = loadDevices;
$('btnRefreshNames').onclick = async () => {
  const r = await call(api().RefreshNames);
  $('nameNote').textContent = r.warn ? r.warn : (r.note || '') + `（更新 ${r.updated} 台）`;
  loadDevices();
};

// ------------------------------------------------------------------ 审计

function currentMonth() {
  const d = new Date();
  return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0');
}

function parseAuditRows(entries) {
  if (Array.isArray(entries)) return entries;
  if (typeof entries === 'string' && entries) {
    try {
      const parsed = JSON.parse(entries);
      if (Array.isArray(parsed)) return parsed;
      if (parsed && Array.isArray(parsed.rows)) return parsed.rows;
    } catch (e) { return []; }
  }
  return [];
}

function parseAuditPage(raw) {
  let r = raw;
  if (typeof r === 'string') {
    try { r = JSON.parse(r); } catch (e) { r = {}; }
  }
  r = r || {};
  let months = [];
  if (Array.isArray(r.months)) months = r.months.slice();
  else if (typeof r.months === 'string' && r.months) {
    months = r.months.split(',').map((m) => m.trim()).filter(Boolean);
  }
  let rows = parseAuditRows(r.entries);
  if (!Array.isArray(rows)) rows = [];
  return { r: r, months: months, rows: rows };
}

async function loadDrive() {
  if (typeof api().DriveOverview !== 'function') {
    if ($('driveNeedLic')) $('driveNeedLic').hidden = true;
    if ($('driveErr')) {
      $('driveErr').hidden = false;
      $('driveErr').textContent = '当前程序过旧，请升级储存端。';
    }
    return;
  }
  let page = {};
  try {
    page = await call(api().DriveOverview);
  } catch (e) {
    page = { message: String(e && e.message ? e.message : e), users: [] };
  }
  const licOK = !!(state.license && state.license.ok) && page.licensed !== false;
  if ($('driveNeedLic')) $('driveNeedLic').hidden = licOK;
  if ($('driveErr')) {
    const msg = page.message || '';
    $('driveErr').hidden = !msg || !licOK;
    $('driveErr').textContent = msg;
  }
  const enabled = page.enabled !== false;
  if ($('driveEnabled')) $('driveEnabled').checked = enabled;
  if ($('driveEnabledHint')) {
    $('driveEnabledHint').textContent = enabled
      ? '关闭后用户端不再显示「我的网盘」，已有文件保留。'
      : '个人网盘已关闭。用户端不显示入口。已有文件仍保留，可在本页查看。';
  }
  const users = page.users || [];
  const quota = page.quota || (10 * 1024 * 1024 * 1024);
  if ($('driveQuotaGB')) $('driveQuotaGB').value = bytesToGB(quota);
  if ($('driveHint')) {
    $('driveHint').textContent = users.length
      ? ('当前 ' + users.length + ' 个账号')
      : ('未单独设置的账号用默认配额');
  }
  const rows = $('driveRows');
  if (rows) {
    rows.innerHTML = users.map((u) => {
      const name = u.name ? esc(u.name) : ('账号 #' + u.accountId);
      const q = u.quota || quota;
      const over = (u.currentBytes || 0) > q;
      const locks = (u.locks || []).map((l) => {
        const who = (l.name || '') + (l.machine ? (' @ ' + l.machine) : '');
        return `<div style="margin:4px 0">${esc(l.path || '')}<div class="hint" style="margin:0">${esc(who)}</div>` +
          `<button class="btn sm" data-unlock="${esc(String(u.accountId))}" data-path="${esc(l.path || '')}">代为解锁</button></div>`;
      }).join('') || '<span class="hint">无</span>';
      return `<tr>
        <td>${name}<div class="hint" style="margin:0">#${esc(String(u.accountId))} · ${u.fileCount || 0} 个文件</div></td>
        <td${over ? ' style="color:#c0392b"' : ''}>${fmtSize(u.currentBytes)} / ${fmtSize(q)}</td>
        <td>
          <input type="number" min="0.1" step="0.1" class="drive-q" data-id="${esc(String(u.accountId))}" value="${esc(bytesToGB(q))}" style="width:72px" />
          <span class="hint">GB</span>
          <button class="btn sm" data-save-q="${esc(String(u.accountId))}">保存</button>
        </td>
        <td>${fmtSize(u.versionBytes)}</td>
        <td>${fmtSize(u.recycleBytes)}${u.recycleBytes > 0 ? ` <button class="btn sm" data-purge-drive="${esc(String(u.accountId))}" data-name="${esc(name)}" data-size="${esc(fmtSize(u.recycleBytes))}">清空</button>` : ''}</td>
        <td>${locks}</td>
      </tr>`;
    }).join('');
    rows.querySelectorAll('[data-unlock]').forEach((b) => {
      b.onclick = async () => {
        if (typeof api().UnlockDriveFile !== 'function') return;
        await call(api().UnlockDriveFile, parseInt(b.dataset.unlock, 10), b.dataset.path);
        toast('已解锁');
        await loadDrive();
      };
    });
    rows.querySelectorAll('[data-purge-drive]').forEach((b) => {
      b.onclick = async () => {
        if (typeof api().PurgeDriveRecycle !== 'function') return toast('请升级储存端', true);
        const who = b.dataset.name || ('账号 #' + b.dataset.purgeDrive);
        if (!confirm('清空「' + who + '」的网盘回收站（' + (b.dataset.size || '') + '）？\n\n不可恢复。当前网盘文件不受影响。')) return;
        await call(api().PurgeDriveRecycle, parseInt(b.dataset.purgeDrive, 10));
        toast('已清空网盘回收站');
        await loadDrive();
      };
    });
    rows.querySelectorAll('[data-save-q]').forEach((b) => {
      b.onclick = async () => {
        if (typeof api().SetDriveQuota !== 'function') return toast('请升级储存端', true);
        const id = parseInt(b.dataset.saveQ, 10);
        const inp = rows.querySelector('.drive-q[data-id="' + id + '"]');
        const gb = parseFloat(inp && inp.value);
        const defGB = parseFloat(bytesToGB(quota));
        if (!Number.isFinite(gb) || gb <= 0) return toast('请填写有效配额', true);
        const same = Math.abs(gb - defGB) < 0.001;
        await call(api().SetDriveQuota, same ? 0 : gb, id);
        toast(same ? '已恢复为默认配额' : '已保存该账号配额');
        await loadDrive();
      };
    });
  }
  if ($('driveEmpty')) $('driveEmpty').hidden = users.length > 0;
}

if ($('driveEnabled')) {
  $('driveEnabled').onchange = async () => {
    const on = !!$('driveEnabled').checked;
    if (typeof api().SetDriveEnabled !== 'function') {
      $('driveEnabled').checked = !on;
      return toast('请升级储存端', true);
    }
    try {
      await call(api().SetDriveEnabled, on);
    } catch (e) {
      $('driveEnabled').checked = !on;
      return;
    }
    toast(on ? '已开启个人网盘' : '已关闭个人网盘');
    await loadDrive();
  };
}
if ($('btnReloadDrive')) $('btnReloadDrive').onclick = () => loadDrive();
if ($('btnSaveDriveQuota')) {
  $('btnSaveDriveQuota').onclick = async () => {
    if (typeof api().SetDriveQuota !== 'function') return toast('请升级储存端', true);
    const gb = parseFloat($('driveQuotaGB') && $('driveQuotaGB').value);
    if (!Number.isFinite(gb) || gb <= 0) return toast('请填写默认配额', true);
    await call(api().SetDriveQuota, gb, 0);
    toast('已保存默认配额');
    await loadDrive();
  };
}

async function refreshCapBadge() {
  const badge = $('capBadge');
  if (!badge) return;
  if (typeof api().SidecarCaps !== 'function') {
    badge.hidden = true;
    return;
  }
  try {
    const list = await api().SidecarCaps();
    const n = Array.isArray(list) ? list.length : 0;
    badge.textContent = String(n);
    badge.hidden = n === 0;
  } catch (e) {
    badge.hidden = true;
  }
}

async function loadSidecarCaps() {
  if (typeof api().SidecarCaps !== 'function') {
    if ($('capsHint')) $('capsHint').textContent = '当前程序过旧，请升级储存端。';
    return;
  }
  let list = [];
  try {
    list = await call(api().SidecarCaps);
  } catch (e) {
    list = [];
  }
  if (!Array.isArray(list)) list = [];
  const badge = $('capBadge');
  if (badge) {
    badge.textContent = String(list.length);
    badge.hidden = list.length === 0;
  }
  if ($('capsHint')) {
    $('capsHint').textContent = list.length ? ('共 ' + list.length + ' 个文件已满额') : '';
  }
  const rows = $('capRows');
  if (rows) {
    rows.innerHTML = list.map((it) => {
      const folder = it.folder || it.category || '项目根';
      const n = it.sidecars || 0;
      const lim = it.limit || 9;
      return `<tr>
        <td>${esc(it.shareName || '')}</td>
        <td>${esc(it.projectName || '')}</td>
        <td>${esc(folder)}</td>
        <td><b>${esc(it.name || '')}</b></td>
        <td class="num">${n}/${lim}</td>
        <td class="act-cell"><button class="btn sm" data-open-rel="${esc(it.openRel || '')}">打开所在目录</button></td>
      </tr>`;
    }).join('');
    rows.querySelectorAll('[data-open-rel]').forEach((b) => {
      b.onclick = async () => {
        if (typeof api().OpenUnderRoot !== 'function') return toast('当前程序过旧，请检查更新后再打开', true);
        const rel = b.dataset.openRel || '';
        if (!rel) return toast('没有目录路径', true);
        await call(api().OpenUnderRoot, rel);
        toast('已在资源管理器中打开');
      };
    });
  }
  if ($('capsEmpty')) $('capsEmpty').hidden = list.length > 0;
}

if ($('btnReloadCaps')) $('btnReloadCaps').onclick = () => loadSidecarCaps();

async function loadAudit() {
  const prev = $('auditMonth').value;
  let parsed;
  try {
    parsed = parseAuditPage(await call(api().GetAudit, prev || currentMonth(), 2000));
  } catch (e) {
    $('auditRows').innerHTML = '';
    $('auditEmpty').hidden = false;
    $('auditEmpty').textContent = '读不到审计日志。请确认服务正在运行后点刷新。升级不会删除项目库里的日志。';
    if ($('auditWriteErr')) $('auditWriteErr').hidden = true;
    return;
  }
  const r = parsed.r;
  const months = parsed.months;
  const rows = parsed.rows;
  const cur = currentMonth();
  if (!months.includes(cur)) months.unshift(cur);
  const sel = $('auditMonth');
  const keep = prev && months.includes(prev) ? prev : cur;
  sel.innerHTML = months.map((m) => `<option${m === keep ? ' selected' : ''}>${esc(m)}</option>`).join('');
  $('auditRows').innerHTML = rows.map((e) => `
    <tr>
      <td class="mono">${esc(e.time)}</td>
      <td>${esc(e.who || e.device || '')}</td>
      <td>${esc(ACTION_TEXT[e.action] || e.action)}</td>
      <td>${esc(e.target || '')}</td>
      <td class="num">${e.bytes ? fmtSize(e.bytes) : ''}</td>
      <td>${e.result === 'ok' ? '' : `<span style="color:#c0392b">${esc(e.result)}</span>`}</td>
    </tr>`).join('');
  const writeErr = r.writeError || '';
  const state = r.state || '';
  if ($('auditWriteErr')) {
    $('auditWriteErr').hidden = !writeErr;
    $('auditWriteErr').textContent = writeErr
      ? ('最近写入失败：' + writeErr + '。上传仍会成功。不要给登录用户开整个 _系统 权限。')
      : '';
  }
  $('auditEmpty').hidden = rows.length > 0;
  if (writeErr && !rows.length) {
    $('auditEmpty').textContent = '审计写不进去。上传仍会成功。请确认服务以本地系统账户运行后刷新；不要靠资源管理器打开 _系统。';
  } else if (state === 'denied' && !rows.length) {
    $('auditEmpty').textContent = '服务读不了审计日志（拒绝访问）。请确认服务正在运行后刷新。不要给登录用户开整个 _系统 权限。';
  } else if (!rows.length && (r.lines > 0 || r.count > 0)) {
    $('auditEmpty').textContent = '日志文件里有 ' + (r.lines || r.count) + ' 行，但界面没列出。请点「导出本月」查看，或升级储存端后刷新。';
  } else if (!rows.length) {
    $('auditEmpty').textContent = months.length <= 1
      ? '本月还没有记录。上传、下载、删除后点刷新。升级不会删除已有日志。'
      : '这个月没有记录。';
  }
  if ($('auditPath')) {
    const loc = [r.dir, r.file].filter(Boolean).join('\\');
    $('auditPath').textContent = loc
      ? ('文件位置：' + loc + (rows.length ? '（本页 ' + rows.length + ' 条）' : (r.lines ? '（文件 ' + r.lines + ' 行）' : '')))
      : '';
  }
}

const ACTION_TEXT = {
  upload: '上传', download: '下载', 'download-zip': '打包下载', 'cloud-land': '从云端取回',
  delete: '删除', 'create-project': '建项目', 'delete-project': '删项目',
  'create-share': '建共享', 'delete-share': '删共享',
  'rename-share': '改共享名', 'reorder-shares': '调整共享顺序', 'rename-project': '改项目名',
  'restore-version': '还原版本', 'restore-recycle': '还原回收站',
  'purge-recycle': '清空回收站条目',
  'drive-purge-recycle': '清空网盘回收站',
  'upload-blocked': '上传被拦', 'circuit-break': '熔断冻结',
  'device-approved': '批准设备', 'device-revoked': '吊销设备',
  'device-perms': '改权限', 'device-remark': '编辑设备备注', 'guard-lockdown': '目录加固',
  'service-start': '服务启动',
  move: '移动文件',
  'cloud-archive': '项目存档（关云端）',
  'scan-mkdir': '扫描建夹', 'scan-rename': '扫描改名',
  'scan-delete': '扫描删除', 'scan-zip': '扫描打包',
  'drive-upload': '网盘上传', 'drive-download': '网盘下载',
  'drive-delete': '网盘删除', 'drive-restore': '网盘还原',
  'drive-upload-blocked': '网盘上传被拦', 'drive-admin-unlock': '网盘代解锁',
};

$('btnReloadAudit').onclick = loadAudit;
$('auditMonth').onchange = loadAudit;
$('btnExportAudit').onclick = async () => {
  const month = $('auditMonth').value || currentMonth();
  const msg = await call(api().ExportAudit, month);
  if (msg) toast(msg);
};
if ($('btnOpenAuditDir')) {
  $('btnOpenAuditDir').onclick = async () => {
    const msg = await call(api().OpenAuditDir);
    if (msg) toast(msg);
  };
}

async function loadRecycle() {
  let rows = [];
  try {
    rows = await call(api().ListRecycle);
  } catch (e) {
    $('recycleRows').innerHTML = '';
    $('recycleEmpty').hidden = false;
    $('recycleEmpty').textContent = '读不到回收站。请确认服务正在运行后点刷新。';
    return;
  }
  rows = rows || [];
  let days = 30;
  try {
    const st = await api().GetSettings();
    if (st && st.recycleDays > 0) days = st.recycleDays;
  } catch (e) { /* 用默认 30 天 */ }
  const root = (state.overview && (state.overview.root || (state.overview.status && state.overview.status.root))) || '';
  if ($('recyclePath')) {
    $('recyclePath').textContent = root
      ? ('文件位置：' + root + '\\_系统\\回收站　保留 ' + days + ' 天（本页 ' + rows.length + ' 条）')
      : ('默认保留 ' + days + ' 天。本页 ' + rows.length + ' 条。');
  }
  $('recycleRows').innerHTML = rows.map((e) => `
    <tr>
      <td class="mono">${esc(e.deletedAt)}</td>
      <td>${esc(e.deletedBy || '')}</td>
      <td>${esc(e.name)}</td>
      <td>${esc(e.where || '')}</td>
      <td>${e.isDir ? '项目' : '文件'}</td>
      <td class="num">${e.size ? fmtSize(e.size) : ''}</td>
      <td>
        ${e.canRestore !== false ? `<button class="btn sm" data-restore="${esc(e.id)}">还原</button>` : ''}
        <button class="btn sm danger" data-purge="${esc(e.id)}">彻底删除</button>
      </td>
    </tr>`).join('');
  $('recycleEmpty').hidden = rows.length > 0;
  $('recycleEmpty').textContent = '回收站是空的。各用户删除的项目文件会出现在这里，管理员可操作全部。';
  $('recycleRows').querySelectorAll('[data-restore]').forEach((b) => {
    b.onclick = async () => {
      await call(api().RestoreRecycle, b.dataset.restore);
      toast('已还原');
      await loadRecycle();
    };
  });
  $('recycleRows').querySelectorAll('[data-purge]').forEach((b) => {
    b.onclick = async () => {
      if (!confirm('彻底删除后无法找回。确定吗？')) return;
      await call(api().PurgeRecycle, b.dataset.purge);
      toast('已彻底删除');
      await loadRecycle();
    };
  });
}
if ($('btnReloadRecycle')) $('btnReloadRecycle').onclick = loadRecycle;
if ($('btnOpenRecycle')) {
  $('btnOpenRecycle').onclick = async () => {
    await call(api().OpenRecycleDir);
  };
}

// ------------------------------------------------------------------ 运行状态

async function loadStatus() {
  await loadOverview();
  const o = state.overview;
  const s = (o && o.status) || {};
  if ($('guardACL')) $('guardACL').textContent = s.guardACL || '—';
  if ($('guardCFA')) $('guardCFA').textContent = s.guardCFA || '—';
  for (const id of ['btnCFAOn','btnCFAOff']) { const b=$(id); if(b) { b.disabled=!s.guardCFA || /不可用|不适用|查询失败|未知/.test(s.guardCFA); b.title=b.disabled?(s.guardCFA||'正在读取防护状态'):''; } }
  if ($('guardScan')) $('guardScan').textContent = s.guardScan || '—';
  if ($('lanDirectState')) $('lanDirectState').textContent = s.lanDirect || '—';
  if ($('autoUpdateState')) $('autoUpdateState').textContent = s.autoUpdate || '—';

  try {
    const st = await api().GetSettings();
    $('panelBase').value = st.panelBase || '';
    state.panelTokenSet = !!st.panelTokenSet;
    syncPanelHint();
  } catch (e) { /* 服务未运行时忽略 */ }
  fillWindowPrefs();
  loadConnectDoctor();
}

async function loadConnectDoctor() {
  if (typeof api().ConnectDoctor !== 'function') return;
  const box = $('connectDoctor');
  if (!box) return;
  let r;
  try {
    r = await api().ConnectDoctor();
  } catch (e) {
    return;
  }
  box.hidden = false;
  box.innerHTML = (r.checks || []).map((c) => `
    <div class="doc-row ${c.ok ? 'ok' : 'bad'}">
      <span class="doc-dot"></span>
      <div>
        <div class="doc-name">${esc(c.name)}</div>
        <div class="doc-detail">${esc(c.detail)}</div>
        ${c.hint && !c.ok ? `<div class="doc-hint">${esc(c.hint)}</div>` : ''}
      </div>
    </div>`).join('');
}

if ($('btnConnectDoctor')) {
  $('btnConnectDoctor').onclick = async () => {
    await loadConnectDoctor();
    toast('自检完成');
  };
}
if ($('btnFixConnect')) {
  $('btnFixConnect').onclick = async () => {
    if (typeof api().FixConnect !== 'function') return;
    const hint = $('connectFixHint');
    if (hint) {
      hint.hidden = false;
      hint.textContent = '正在修复，请稍候…';
    }
    try {
      const msg = await call(api().FixConnect);
      if (hint) hint.textContent = msg || '已修复';
      toast(msg || '已修复');
      await loadOverview();
      await loadConnectDoctor();
    } catch (e) {
      if (hint) hint.textContent = String(e && e.message ? e.message : e);
    }
  };
}

function syncPanelHint() {
  const hint = $('panelTokenHint');
  if (!hint) return;
  if (state.panelTokenSet) {
    hint.textContent = '令牌已保存。再拉人名时不用重复填写；要换令牌再贴新的后点保存。';
    $('panelToken').placeholder = '已保存，留空表示不修改';
  } else {
    hint.textContent = '令牌还没保存。只填面板地址不能拉人名。';
    $('panelToken').placeholder = '从面板「协助端令牌」复制，不能留空';
  }
}

$('btnLockdown').onclick = async () => {
  const st = await call(api().Lockdown);
  $('guardACL').textContent = st;
  toast('已加固');
};

$('btnCFAOn').onclick = async () => {
  const st = await call(api().SetCFA, true);
  $('guardCFA').textContent = st;
  toast('已启用受控文件夹访问');
};

$('btnCFAOff').onclick = async () => {
  const st = await call(api().SetCFA, false);
  $('guardCFA').textContent = st;
  toast('已从受控文件夹名单移除');
};

$('btnScanToggle').onclick = async () => {
  const st = await call(api().GetSettings);
  await call(api().SaveSettings, { scanUploads: !st.scanUploads });
  toast('上传扫描已' + (st.scanUploads ? '关闭' : '开启'));
  loadStatus();
};

if ($('btnLanToggle')) {
  $('btnLanToggle').onclick = async () => {
    const st = await call(api().GetSettings);
    const turnOff = !st.lanDirectOff;
    if (turnOff && !confirm('关闭后同一路由器下的电脑也要绕 ZeroTier，速度会变慢。确定关闭局域网直连？')) return;
    await call(api().SaveSettings, { lanDirectOff: turnOff });
    toast('局域网直连已' + (turnOff ? '关闭' : '开启') + '，几秒后生效');
    setTimeout(refreshLanState, 2500);
  };
}

if ($('btnAutoUpdateToggle')) {
  $('btnAutoUpdateToggle').onclick = async () => {
    const st = await call(api().GetSettings);
    await call(api().SaveSettings, { noAutoUpdate: !st.noAutoUpdate });
    toast('自动更新已' + (st.noAutoUpdate ? '开启' : '关闭'));
    loadStatus();
  };
}

$('btnSavePanel').onclick = async () => {
  const base = $('panelBase').value.trim();
  const tok = $('panelToken').value.trim();
  if (!base) return toast('请填写面板地址', true);
  if (!tok && !state.panelTokenSet) {
    return toast('请填写面板令牌。只保存地址不能拉人名。令牌在面板后台「协助端令牌」发放。', true);
  }
  if (typeof api().SavePanel === 'function') {
    await call(api().SavePanel, base, tok);
  } else {
    const patch = { panelBase: base };
    if (tok) patch.panelToken = tok;
    await call(api().SaveSettings, patch);
  }
  if (tok) state.panelTokenSet = true;
  $('panelToken').value = '';
  syncPanelHint();
  toast('已保存');
};

// ------------------------------------------------------------------ 自动更新

// 升级会停服务、换 exe、再把服务拉起来，期间用户端连不上，
// 所以不做自动升级，只提示，由管理员挑时间点确认或稍后。
let updLaterVer = '';
let updLastVer = '';

async function checkUpdate(silent) {
  const hint = $('updHint');
  const actions = $('updActions');
  if (silent && actions && !actions.hidden) return;
  if (!silent) {
    hint.hidden = false;
    hint.textContent = '正在检查…';
    actions.hidden = true;
  }

  const r = await api().CheckUpdate();
  if (r.error) {
    if (!silent) hint.textContent = '检查失败：' + r.error;
    return;
  }
  if (!r.available) {
    if (!silent) {
      const kind = r.channel === 'setup' ? '安装版' : '绿色版';
      hint.textContent = '已是最新（v' + r.current + '，' + kind + '）';
    }
    return;
  }
  if (silent && r.version === updLaterVer) return;
  updLastVer = r.version || '';
  hint.hidden = false;
  hint.textContent = `发现新版 v${r.version}（${r.sizeMb.toFixed(1)} MB）。绿色版会先停服务再替换，成员会短暂连不上。`;
  actions.hidden = false;
}

async function doUpdate() {
  const hint = $('updHint');
  const btn = $('btnDoUpdate');
  hint.hidden = false;
  hint.textContent = '正在下载…';
  btn.disabled = true;
  const err = await api().DoUpdate();
  // 成功时安装程序已拉起、本进程随即退出，走不到这里
  if (err) {
    hint.textContent = err;
    btn.disabled = false;
    toast(err, true);
  }
}

$('btnUpdate').onclick = () => checkUpdate(false);
$('btnDoUpdate').onclick = () => doUpdate();
$('btnUpdateLater').onclick = () => {
  updLaterVer = updLastVer;
  $('updHint').hidden = true;
  $('updActions').hidden = true;
};

if (window.runtime && window.runtime.EventsOn) {
  window.runtime.EventsOn('oneClickJoin', (p) => {
    renderJoinProgress(p);
  });
  window.runtime.EventsOn('update:progress', (p) => {
    if (p && p.total > 0) {
      $('btnDoUpdate').textContent = '下载中 ' + Math.floor((p.done / p.total) * 100) + '%';
    }
  });
}

// ------------------------------------------------------------------ 账号 / ZeroTier 商城

async function loadAccount() {
  if (typeof api().AccountStatus !== 'function') return;
  try {
    state.account = await api().AccountStatus();
  } catch (e) {
    state.account = { loggedIn: false, user: {} };
  }
  paintAcctBar();
  if ($('navZt')) $('navZt').hidden = false;
  $('nwidPickRow').hidden = !state.account.loggedIn;
  if (state.account.loggedIn) fillNwidPick();
  else {
    const sel = $('nwidPick');
    sel.innerHTML = '<option value="">从已购/已建网络选择…</option>';
  }
  loadLicense();
}

async function fillNwidPick() {
  if (typeof api().ListMyNetworks !== 'function') return;
  try {
    state.myNets = await api().ListMyNetworks() || [];
  } catch (e) {
    state.myNets = [];
  }
  const sel = $('nwidPick');
  const cur = $('nwid').value;
  sel.innerHTML = '<option value="">从已购/已建网络选择…</option>' +
    state.myNets.map((n) => `<option value="${esc(n.network_id)}">${esc(n.name)} · ${esc(n.network_id)}</option>`).join('');
  if (cur) sel.value = cur;
}

$('nwidPick').onchange = () => {
  if ($('nwidPick').value) {
    $('nwid').value = $('nwidPick').value;
    syncZeroTierStep(state.overview);
  }
};

const registrationEmail = window.createRegistrationEmail({ api, onError: showAcctErr });
let acctSubmitting = false;

function setAcctMode(mode) {
  state.acctMode = mode;
  const login = mode === 'login';
  registrationEmail.activate(!login);
  $('acctTitle').textContent = login ? '登录' : '注册';
  $('acctLogin').hidden = !login;
  $('acctReg').hidden = login;
  $('acctOk').textContent = login ? '登录' : '验证邮箱并注册';
  $('acctSwitch').textContent = login ? '没有账号？注册' : '已有账号？登录';
  $('acctErr').hidden = true;
  if ($('acctRememberRow')) $('acctRememberRow').hidden = !login;
}

async function fillSavedLogin() {
  if (typeof api().SavedLogin !== 'function') return;
  try {
    const s = await api().SavedLogin();
    if ($('acctEmail') && s && s.email) $('acctEmail').value = s.email;
    if ($('acctPass') && s && s.password) $('acctPass').value = s.password;
    if ($('acctRemember')) $('acctRemember').checked = !!(s && s.remember);
  } catch (e) { /* 没有已存密码 */ }
}

async function persistSavedLogin() {
  try {
    if (typeof api().RememberLogin !== 'function') return;
    const remember = $('acctRemember') && $('acctRemember').checked;
    if (remember) {
      await api().RememberLogin($('acctEmail').value.trim(), $('acctPass').value);
    } else if (typeof api().ForgetLogin === 'function') {
      await api().ForgetLogin();
    }
  } catch (e) { /* 已登录，记不住密码不影响 */ }
}

function showAcctErr(msg) {
  $('acctErr').textContent = msg;
  $('acctErr').hidden = !msg;
}

if ($('btnLicActivate')) {
  $('btnLicActivate').onclick = async () => {
    if (!state.account || !state.account.loggedIn) {
      $('acctBar').click();
      return toast('请先登录本站', true);
    }
    await call(api().ActivateLicense);
    toast('已激活本机');
    await loadLicense();
    loadOverview();
  };
}
if ($('btnLicStore')) {
  $('btnLicStore').onclick = async () => {
    await call(api().OpenStoragedStore);
  };
}

// 会员一行：Ultra · 到 2027-10-27（剩 365 天）
function memberText(m) {
  if (!m) return '—';
  if (m.tier === 'admin') return '管理员（按 Ultra）';
  if (m.active) return `${m.name} · 到 ${String(m.expires_at || '').slice(0, 10)}（剩 ${m.days_left} 天）`;
  return '免费';
}

$('acctBar').onclick = () => {
  if (state.account.loggedIn) {
    const u = (state.account && state.account.user) || {};
    const m = u.membership;
    openDlg('已登录', '', `
      <div class="acct-info">
        <div><span class="hint">账号</span><b>${esc(u.username || '')}</b> <span class="hint">${esc(u.email || '')}</span></div>
        <div><span class="hint">会员</span><span${m && m.active ? ' class="cloud-on"' : ''}>${esc(memberText(m))}</span></div>
        <div><span class="hint">余额</span>¥${esc(u.balance || '0.00')}</div>
      </div>
      <div class="row" style="margin-top:12px;gap:8px">
        ${typeof api().OpenMembership === 'function' ? `<button type="button" class="btn sm" id="acctMember">${m && m.active ? '会员续费 / 升级' : '开通会员'}</button>` : ''}
        ${typeof api().OpenRecharge === 'function' ? '<button type="button" class="btn sm" id="acctRecharge">充值</button>' : ''}
      </div>`,
      async () => {
        await call(api().Logout);
        await loadAccount();
        toast('已退出登录');
      });
    $('dlgOk').textContent = '退出登录';
    if ($('acctMember')) $('acctMember').onclick = () => call(api().OpenMembership);
    if ($('acctRecharge')) $('acctRecharge').onclick = () => call(api().OpenRecharge);
    return;
  }
  setAcctMode('login');
  $('acctMask').hidden = false;
  fillSavedLogin();
};

if ($('regType')) {
  $('regType').onchange = () => {
    if ($('regCompanyRow')) $('regCompanyRow').hidden = $('regType').value !== 'company';
  };
}
$('acctCancel').onclick = () => { registrationEmail.activate(false); $('acctMask').hidden = true; };
$('acctSwitch').onclick = () => setAcctMode(state.acctMode === 'login' ? 'reg' : 'login');
$('acctOk').onclick = async () => {
  if (acctSubmitting) return;
  try {
    const proof = state.acctMode === 'login' ? null : registrationEmail.credentials();
    acctSubmitting = true;
    for (const id of ['acctOk', 'acctSwitch', 'acctCancel']) $(id).disabled = true;
    registrationEmail.setSubmitting(true);
    if (state.acctMode === 'login') {
      await call(api().Login, $('acctEmail').value.trim(), $('acctPass').value);
      await persistSavedLogin();
    } else {
      await call(api().Register, $('regName').value.trim(), $('regEmail').value.trim(),
        $('regPass').value, $('regPass2').value, $('regInvite').value.trim(),
        ($('regType') && $('regType').value) || 'personal',
        ($('regCompany') && $('regCompany').value.trim()) || '',
        proof.emailCode, proof.verificationToken);
    }
    registrationEmail.activate(false);
    $('acctMask').hidden = true;
    await loadAccount();
    toast('已登录');
  } catch (e) {
    showAcctErr(String(e && e.message ? e.message : e));
  } finally {
    acctSubmitting = false;
    for (const id of ['acctOk', 'acctSwitch', 'acctCancel']) $(id).disabled = false;
    registrationEmail.setSubmitting(false);
  }
};
$('btnRecharge').onclick = async () => {
  if (!api().OpenRecharge) return;
  await call(api().OpenRecharge);
};

async function paintZtMallStatus() {
  let st = {};
  try { st = await api().ZTStatus(); } catch (e) { st = {}; }
  const o = state.overview || {};
  if ($('ztMallStatus')) {
    $('ztMallStatus').innerHTML =
      `<div class="k">ZeroTier</div><div class="v">${st.installed ? '已安装' : '未安装'}</div>` +
      `<div class="k">本机地址</div><div class="v mono">${esc(st.address || '—')}</div>` +
      `<div class="k">已加入</div><div class="v mono">${(st.networks || []).join('、') || '—'}</div>` +
      `<div class="k">服务</div><div class="v">${o.serviceAlive ? '运行中' : (o.serviceState || '未运行')}</div>`;
  }
  return st;
}

// 网络页的局域网直连状态（运行状态页由 loadStatus 填）
async function refreshLanState() {
  try {
    const o = await api().GetOverview();
    const s = (o && o.status) || {};
    if ($('lanDirectState')) $('lanDirectState').textContent = s.lanDirect || '—';
  } catch (e) { /* 服务没起来时保持原样 */ }
}

async function loadZtMall() {
  refreshLanState();
  let st = await paintZtMallStatus();
  if (!state.account.loggedIn) {
    if ($('ztBalance')) $('ztBalance').textContent = '未登录';
    if ($('ztProducts')) $('ztProducts').innerHTML = '';
    if ($('ztProdEmpty')) {
      $('ztProdEmpty').textContent = '登录后可购买开通网络，或在上方加入已有网络。';
      $('ztProdEmpty').hidden = false;
    }
    if ($('ztNetRows')) $('ztNetRows').innerHTML = '';
    if ($('ztNetEmpty')) $('ztNetEmpty').hidden = false;
    return;
  }
  await loadAccount();
  st = await paintZtMallStatus();
  const u = state.account.user || {};
  $('ztBalance').textContent = '¥' + (u.balance || '0.00');

  const o = state.overview || {};

  let products = [];
  try { products = await api().ListProducts() || []; } catch (e) { products = []; }
  products = products.filter((p) => p.product_type === 'network');
  $('ztProdEmpty').hidden = products.length > 0;
  if (!products.length && u.role === 'admin') {
    $('ztProdEmpty').textContent = '管理员请用普通账号购买。';
    $('ztProdEmpty').hidden = false;
  }
  const bal = parseFloat(u.balance || '0') || 0;
  $('ztProducts').innerHTML = products.map((p) => {
    const tiers = Array.isArray(p.tiers) ? p.tiers : [];
    const minPrice = parseFloat(p.price || '0') || 0;
    const canAny = tiers.length ? tiers.some((t) => bal >= (parseFloat(t.price || '0') || 0)) : bal >= minPrice;
    const isNet = p.product_type === 'network';
    const tierOpts = tiers.map((t) => `<option value="${t.id}" data-price="${esc(t.price)}">${esc(String(t.seats))} 授权 · ¥${esc(t.price)}</option>`).join('');
    return `<div class="prod-card" data-id="${p.id}">
      <h4>${esc(p.name)}</h4>
      <p class="hint" style="margin:0 0 8px">${esc(p.description || '')} · ${p.duration_days} 天 · 起 ¥${esc(p.price)}</p>
      ${isNet ? `<div class="row"><label class="lbl">网络名称</label><input type="text" class="mid net-name" placeholder="2–50 个字符" /></div>` : ''}
      ${isNet && tierOpts ? `<div class="row"><label class="lbl">授权档位</label><select class="mid net-tier">${tierOpts}</select></div>` : ''}
      <div class="row">
        <button class="btn primary btn-buy" ${canAny ? '' : 'disabled'}>${canAny ? (isNet ? '开通网络' : '购买节点') : '余额不足'}</button>
      </div>
    </div>`;
  }).join('');

  $('ztProducts').querySelectorAll('.prod-card').forEach((card) => {
    const p = products.find((x) => String(x.id) === card.dataset.id);
    const nameInp = card.querySelector('.net-name');
    const tierSel = card.querySelector('.net-tier');
    if (nameInp) {
      nameInp.onblur = async () => {
        const name = nameInp.value.trim();
        if (!name || typeof api().CheckNetworkName !== 'function') return;
        try {
          const r = await api().CheckNetworkName(p.id, name);
          toast(r.available ? '名称可用' : (r.message || '名称不可用'), !r.available);
        } catch (e) { /* call 外 */ }
      };
    }
    card.querySelector('.btn-buy').onclick = () => buyProduct(p, nameInp ? nameInp.value.trim() : '', tierSel ? parseInt(tierSel.value, 10) || 0 : 0);
  });

  const rows = (state.myNets.length ? state.myNets : (await safeNets())).map((n) => {
    const joined = (st.networks || []).map((x) => String(x).toLowerCase()).includes(String(n.network_id).toLowerCase());
    const expired = n.lifecycle_status && n.lifecycle_status !== 'active';
    const canJoin = !expired && !joined && o.serviceAlive;
    let act = '已加入';
    if (expired) act = '已过期';
    else if (!joined) act = o.serviceAlive ? '一键加入' : '请先装服务';
    return `<tr>
      <td>${esc(n.name)}</td>
      <td class="mono">${esc(n.network_id)}</td>
      <td>${esc(n.expiry_date || '—')}</td>
      <td>${esc(n.lifecycle_status || 'active')}</td>
      <td>${canJoin ? `<button class="btn sm primary" data-nwid="${esc(n.network_id)}">一键加入</button>` : `<span class="hint">${act}</span>`}</td>
    </tr>`;
  }).join('');
  $('ztNetRows').innerHTML = rows;
  $('ztNetEmpty').hidden = !!rows;
  $('ztNetRows').querySelectorAll('button[data-nwid]').forEach((b) => {
    b.onclick = () => oneClickJoin(b.dataset.nwid);
  });
}

async function safeNets() {
  try { state.myNets = await api().ListMyNetworks() || []; } catch (e) { state.myNets = []; }
  return state.myNets;
}

async function buyProduct(p, netName, tierId) {
  if (p.product_type !== 'network') return toast('储存端只支持开通网络', true);
  if (!netName) return toast('请填写网络名称', true);
  const tiers = Array.isArray(p.tiers) ? p.tiers : [];
  if (tiers.length > 1 && !tierId) return toast('请选择授权档位', true);
  const reqId = await api().NewPurchaseID();
  let r;
  try {
    r = await call(api().Purchase, reqId, p.id, netName, '', tierId || 0);
  } catch (e) { return; }
  toast('购买成功' + (r && r.network_id ? '：' + r.network_id : ''));
  await loadAccount();
  await fillNwidPick();
  const nwid = (r && r.network_id) || p.target_network_id;
  if (nwid) {
    $('nwid').value = nwid;
    await oneClickJoin(nwid);
  }
  await loadZtMall();
}

function renderJoinProgress(p) {
  if (!p) return;
  $('joinProgCard').hidden = false;
  const names = ['检测本机', '安装 ZeroTier', '读取本机地址', '绑定账号并授权', '加入网络', '重启服务'];
  const items = names.map((name, i) => {
    const n = i + 1;
    let cls = '';
    let extra = '';
    if (p.step === n) {
      cls = p.ok ? (p.done && n === 6 ? 'ok' : 'on') : 'err';
      extra = p.message ? ' — ' + p.message : '';
      if (!p.ok) extra = ' — ' + (p.message || '失败');
    } else if (p.step > n) cls = 'ok';
    return `<li class="${cls}">${name}${extra}</li>`;
  });
  $('joinSteps').innerHTML = items.join('');
}

async function oneClickJoin(nwid) {
  if (!nwid) return;
  $('joinProgCard').hidden = false;
  renderJoinProgress({ step: 1, ok: true, message: '开始…' });
  try {
    const msg = await call(api().OneClickJoin, nwid);
    toast(msg || '已加入');
    await loadOverview();
    await loadZtMall();
  } catch (e) {
    toast('加入失败，订单不会回滚，可重试', true);
  }
}

// ------------------------------------------------------------------ 无边框窗控（登录在最小化左侧）

function winAPI() {
  return window.runtime || {};
}

async function syncWinMax() {
  const r = winAPI();
  if (typeof r.WindowIsMaximised !== 'function') return;
  try {
    const maxed = await r.WindowIsMaximised();
    $('winMax').textContent = maxed ? '❐' : '□';
    $('winMax').title = maxed ? '还原' : '最大化';
  } catch (e) { /* 浏览器预览无 runtime */ }
}

function toggleWinMax() {
  const r = winAPI();
  if (typeof r.WindowToggleMaximise !== 'function') return;
  r.WindowToggleMaximise();
  setTimeout(syncWinMax, 80);
}

$('winMin').onclick = () => {
  const r = winAPI();
  if (typeof r.WindowMinimise === 'function') r.WindowMinimise();
};
$('winMax').onclick = toggleWinMax;
$('titleDrag').ondblclick = toggleWinMax;

async function fillWindowPrefs() {
  if (typeof api().WindowPrefs !== 'function') return;
  let p = {};
  try { p = await api().WindowPrefs(); } catch (e) { p = {}; }
  const act = p.closeAction || 'ask';
  document.querySelectorAll('input[name="closeAction"]').forEach((el) => {
    el.checked = el.value === act;
  });
  if ($('winAutoStart')) $('winAutoStart').checked = !!p.autoStart;
  if ($('winAutoHint')) {
    $('winAutoHint').textContent = p.autoStartHint || '';
    $('winAutoHint').hidden = !p.autoStartHint;
  }
}

function hideCloseDlg() {
  if ($('closeMask')) $('closeMask').hidden = true;
}

async function doCloseAction(act, remember) {
  hideCloseDlg();
  if (remember && typeof api().SetCloseAction === 'function') {
    try { await api().SetCloseAction(act); } catch (e) { /* 仍继续关 */ }
  }
  if (act === 'tray') {
    if (typeof api().HideToTray === 'function') {
      try { await api().HideToTray(); return; } catch (e) { toast(String(e && e.message ? e.message : e), true); return; }
    }
    const r = winAPI();
    if (typeof r.WindowMinimise === 'function') r.WindowMinimise();
    return;
  }
  if (typeof api().QuitApp === 'function') return api().QuitApp();
  const r = winAPI();
  if (typeof r.Quit === 'function') r.Quit();
}

$('winClose').onclick = async () => {
  let act = 'ask';
  if (typeof api().WindowPrefs === 'function') {
    try {
      const p = await api().WindowPrefs();
      act = (p && p.closeAction) || 'ask';
    } catch (e) { act = 'ask'; }
  }
  if (act === 'tray' || act === 'quit') return doCloseAction(act, false);
  if ($('closeMask')) {
    if ($('closeRemember')) $('closeRemember').checked = false;
    $('closeMask').hidden = false;
    return;
  }
  doCloseAction('quit', false);
};
if ($('btnCloseCancel')) $('btnCloseCancel').onclick = hideCloseDlg;
if ($('btnCloseTray')) $('btnCloseTray').onclick = () => doCloseAction('tray', !!( $('closeRemember') && $('closeRemember').checked ));
if ($('btnCloseQuit')) $('btnCloseQuit').onclick = () => doCloseAction('quit', !!( $('closeRemember') && $('closeRemember').checked ));
document.querySelectorAll('input[name="closeAction"]').forEach((el) => {
  el.onchange = async () => {
    if (!el.checked || typeof api().SetCloseAction !== 'function') return;
    try { await call(api().SetCloseAction, el.value); await fillWindowPrefs(); } catch (e) { /* call 已 toast */ }
  };
});
if ($('winAutoStart')) {
  $('winAutoStart').onchange = async () => {
    if (typeof api().SetAutoStart !== 'function') return;
    try { await call(api().SetAutoStart, $('winAutoStart').checked); await fillWindowPrefs(); } catch (e) { /* call 已 toast */ }
  };
}

// ------------------------------------------------------------------ 启动

document.querySelectorAll('.nav button').forEach((b) => {
  b.onclick = () => show(b.dataset.page);
});
if ($('btnGoPerms')) $('btnGoPerms').onclick = () => show('perms');
if ($('btnOvMachine')) $('btnOvMachine').onclick = () => show('machine');
if ($('btnOvPerms')) $('btnOvPerms').onclick = () => show('perms');
if ($('btnWzMachine')) $('btnWzMachine').onclick = () => show('machine');
if ($('btnWzNet')) $('btnWzNet').onclick = () => show('ztmall');
if ($('btnWzShares')) $('btnWzShares').onclick = () => show('shares');
if ($('projTypeSel')) {
  $('projTypeSel').onchange = () => {
    state.typeFilter = $('projTypeSel').value;
    renderProjectTable();
  };
}
if ($('projQ')) {
  $('projQ').oninput = () => {
    state.projQ = $('projQ').value.trim();
    renderProjectTable();
  };
}
if ($('btnBackProjList')) {
  $('btnBackProjList').onclick = () => {
    showProjTaskPage(false);
    const main = document.querySelector('.main');
    if (main) main.scrollTop = state.projScroll || 0;
  };
}
if ($('btnProjTaskEdit')) {
  $('btnProjTaskEdit').onclick = () => openTaskEditor();
}
if ($('recTabs')) {
  $('recTabs').querySelectorAll('button').forEach((b) => {
    b.onclick = () => showRecordsTab(b.dataset.tab);
  });
}
document.addEventListener('click', (e) => {
  document.querySelectorAll('details.more[open]').forEach((d) => {
    if (!d.contains(e.target)) d.removeAttribute('open');
  });
});

(async function init() {
  state.allCats = await call(api().DefaultCategories);
  state.categories = state.allCats.slice();
  renderCats();
  if (typeof api().DefaultTypes === 'function') {
    try { state.allTypes = await call(api().DefaultTypes) || []; } catch (e) { state.allTypes = []; }
  }
  if (!state.allTypes.length) {
    state.allTypes = ['结算审核', '结算复审', '预算审核', '预算编制', '概算审核', '招标控制价', '概算编制', '清单编制'];
  }
  state.types = state.allTypes.slice();
  renderTypes();
  await loadAccount();
  await loadOverview();
  await loadShares();
  if (setupIncomplete()) show('wizard');
  else show('overview');
  setInterval(loadOverview, 8000);
  setInterval(() => { if ($('page-shares').classList.contains('on')) { refreshScanCloud(); loadCloudRetain(); } }, 15000);
  setInterval(loadAccount, 60000);
  // 开机后静默看一眼，之后每分钟再查；有新版就在侧栏留个提示，不打断操作
  api().CheckUpdate && checkUpdate(true).catch(() => {});
  setInterval(() => { api().CheckUpdate && checkUpdate(true).catch(() => {}); }, 60000);
})();
