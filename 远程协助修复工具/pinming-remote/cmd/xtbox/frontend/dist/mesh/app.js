/* XT组网助手 —— 前端逻辑（原生 JS，经 Wails 绑定调用 Go）
   使用 XT盒子账号读取本机和各网络出口，选择后保存到网站并由后台应用。
   改路由由后台（计划任务，管理员权限）完成，窗口只负责选择和显示。 */
(() => {
"use strict";

const $ = (id) => meshGet(id);
const api = () => window.go.meshdesk.App;

let busy = false;
let toastTimer = null;
let liveBusy = false;
let applyStarted = 0;

window.meshUI = {
  summary(id, text, level = "") {
    const node = $(id);
    if (node) { node.textContent = text; node.dataset.level = level; node.title = text; }
  },
  saved: () => watchSoon()
};

function toast(text, ms = 3600) {
  const el = $("toast");
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, ms);
}

function pill(id, text, level) {
  const el = $(id);
  el.textContent = text;
  el.className = "pill" + (level ? " " + level : "");
}

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

/* 同一时间只跑一个操作；返回值为空串表示成功 */
async function run(fn, doing, done) {
  if (busy) { toast("上一个操作还没完成，请稍候"); return false; }
  busy = true;
  meshQueryAll("#steps button, #steps select").forEach((b) => (b.disabled = true));
  if (doing) toast(doing, 60000);
  try {
    const msg = await fn();
    if (msg) { toast(msg, 6000); return false; }
    if (done) toast(done);
    return true;
  } catch (e) {
    toast("操作失败：" + e, 6000);
    return false;
  } finally {
    busy = false;
    meshQueryAll("#steps button, #steps select").forEach((b) => (b.disabled = false));
    renderNetworks(lastOverview); // 恢复不可选的下拉
    if (lastOverview) renderPick(lastOverview);
  }
}

/* ---------------- 账号 ---------------- */

let accountPending = null;

async function loadAccount() {
  const card = $("meshAccountCard");
  const title = $("meshAccountTitle");
  const status = $("meshAccountStatus");
  const retry = $("meshAccountRetry");
  const open = $("meshAccountOpen");
  title.textContent = "正在连接组网服务…";
  status.textContent = "正在使用当前 XT盒子账号连接。";
  retry.disabled = true;
  open.hidden = true;

  let account;
  try {
    account = await api().Account();
  } catch {
    // The bridge can reject during startup or when the service is unavailable.
  }
  const connected = Boolean(account?.loggedIn);
  card.hidden = connected;
  $("steps").hidden = !connected;
  $("side").hidden = !connected;
  $("who").hidden = !connected;
  $("whoName").textContent = connected ? account.username || account.email || "" : "";
  if (connected) {
    await refresh();
    return;
  }

  lastOverview = null;
  syncSpeed(false);
  const needsBoxLogin = Boolean(account?.needsBoxLogin);
  title.textContent = needsBoxLogin ? "请先登录 XT盒子" : "暂时无法连接组网服务";
  status.textContent = account?.message || (needsBoxLogin
    ? "登录后，组网会自动使用你的 XT盒子账号。"
    : "请检查网络后重试。组网会继续使用当前 XT盒子账号。");
  retry.hidden = needsBoxLogin;
  retry.disabled = false;
  open.hidden = !needsBoxLogin;
}

/* ---------------- 总览 ---------------- */

let lastOverview = null;

function showOverviewError(message) {
  lastOverview = null;
  $("meshOverviewMessage").textContent = message || "请检查网络后重试。";
  $("meshOverviewNotice").hidden = false;
  $("exitPick").hidden = true;
  $("netList").replaceChildren();
  $("quotaBox").hidden = true;
  $("meshMonthlyUsage").hidden = true;
}

let overviewBusy = false;
async function refresh() {
  if (overviewBusy) return false;
  overviewBusy = true;
  $("meshOverviewRetry").disabled = true;
  try {
    const o = await api().Overview();
    if ($("steps").hidden) return false;
    renderZt(o);
    if (o.error) {
      showOverviewError(o.error);
      renderExit({status: o.status}, true);
      return false;
    }
    lastOverview = o;
    renderExit(o);
    renderUsage(o);
    renderNetworks(o);
    $("meshOverviewNotice").hidden = true;
    $("meshMonthlyUsage").hidden = false;
    return true;
  } catch {
    showOverviewError();
    return false;
  } finally {
    overviewBusy = false;
    $("meshOverviewRetry").disabled = false;
  }
}

function renderZt(o) {
  const zt = o.zt;
  if (!zt.installed) {
    pill("ztPill", "未安装", "bad");
    $("ztText").textContent = "本机还没装 ZeroTier。输入网络 ID 点「加入网络」会自动安装。";
  } else if (!zt.serviceRunning) {
    pill("ztPill", "服务未运行", "bad");
    $("ztText").textContent = "ZeroTier 服务没在运行，请重启电脑或重新安装 ZeroTier。";
  } else {
    pill("ztPill", "正常", "ok");
    $("ztText").innerHTML = `本机地址 <b class="mono">${esc(zt.nodeId)}</b>，已加入 ${o.joined.length} 个网络。`;
  }
}

/* ---------------- 出口选择与延迟 ---------------- */

let latency = {};      // 出口 ZeroTier IP → 毫秒，-1 不通
let pingAt = 0;

function latClass(ms) {
  if (ms === undefined) return "";
  if (ms < 0) return "bad";
  return ms <= 80 ? "ok" : ms <= 200 ? "warn" : "bad";
}

function latText(ms) {
  if (ms === undefined) return "测速中";
  return ms < 0 ? "不通" : ms + " ms";
}

/* 同一节点在不同网络上的地址作为同一出口的主备线路。 */
function exitChoices(o) {
  const groups = new Map();
  for (const net of o.networks || []) {
    if (net.is_exit) continue;
    for (const exit of net.exits || []) {
      const key = exit.exit_member || `${net.network_id}|${exit.id}`;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push({ net, exit });
    }
  }
  return [...groups.values()].map((lines) => {
    const chosen = lines.find(({ net, exit }) => !net.chosen_fallback && net.chosen_exit_id === exit.id)
      || lines.find(({ net, exit }) => net.chosen_exit_id === exit.id);
    const primary = (chosen?.net.can_choose && chosen) || lines.find(({ net }) => net.can_choose) || chosen || lines[0];
    const active = o.status?.active && lines.find(({ net, exit }) => o.status.networkId === net.network_id && o.status.gateway === exit.gateway);
    const reachable = lines.find(({ exit }) => latency[exit.gateway] >= 0);
    return { primary, chosen, lines, display: active || reachable || primary };
  });
}

function renderPick(o) {
  const choices = exitChoices(o);
  const box = $("exitPick");
  box.hidden = choices.length === 0;
  if (!choices.length) return;
  const sel = $("exitSelect");
  const canChoose = choices.some((c) => c.primary.net.can_choose);
  let html = `<option value="">不走出口（直连）</option>`;
  choices.forEach(({ primary: { net, exit }, lines, chosen, display }) => {
    const ms = latency[display.exit.gateway];
    const tail = (lines.some(({ exit }) => exit.ready) ? "" : "（未就绪）") + " · " + latText(ms);
    html += `<option value="${esc(net.network_id)}|${exit.id}"${chosen ? " selected" : ""}${net.can_choose ? "" : " disabled"}>${esc(exit.label + tail)}</option>`;
  });
  if (sel.dataset.html !== html) { sel.innerHTML = html; sel.dataset.html = html; }
  sel.disabled = busy || !canChoose;
  sel.title = canChoose ? "" : "只有网络管理员能修改，请联系管理员在网站上设置";
  const cur = choices.find((c) => c.chosen);
  const lat = $("exitLat");
  lat.hidden = !cur;
  if (cur) {
    const ms = latency[cur.display.exit.gateway];
    lat.textContent = "延迟 " + latText(ms);
    lat.className = "lat " + latClass(ms);
  }
}

async function measureLatency(force) {
  if (!lastOverview || (!force && Date.now() - pingAt < 10000)) return;
  pingAt = Date.now();
  const gws = [...new Set(exitChoices(lastOverview).flatMap((c) => c.lines.map(({ exit }) => exit.gateway)).filter(Boolean))];
  if (!gws.length) return;
  try {
    latency = Object.assign(latency, await api().Latency(gws));
  } catch (e) { /* 测不了不影响使用 */ }
  if (lastOverview) renderPick(lastOverview);
}

async function onPick() {
  if (!lastOverview) return;
  const v = $("exitSelect").value;
  if (!v) {
    const selected = exitChoices(lastOverview).find((c) => c.chosen);
    if (selected) await choose(selected.primary.net.network_id, 0);
    return;
  }
  const [net, id] = v.split("|");
  await choose(net, parseInt(id, 10));
}

/* ---------------- 分流方式 ---------------- */

async function loadRules() {
  try {
    const r = await api().RuleSettings();
    const mode = r.mode === "apps" ? (r.appPreviousMode || "global") : (r.mode || "global");
    meshQueryAll('input[name="ruleMode"]').forEach((x) => { x.checked = x.value === mode; });
    $("ruleItems").value = (r.items || []).join("\n");
    syncRuleForm();
  } catch (e) { /* 读不到按全局 */ }
}

function syncRuleForm() {
  const mode = (meshQuery('input[name="ruleMode"]:checked') || {}).value || "global";
  $("ruleItems").hidden = mode === "global";
  $("ruleItemsLabel").hidden = mode === "global";
  $("ruleItemsLabel").textContent = mode === "list" ? "走出口的网站（每行一个域名或 IP 段）" : "额外强制走出口的网站（可不填）";
}

async function saveRules() {
  const mode = (meshQuery('input[name="ruleMode"]:checked') || {}).value || "global";
  const ok = await run(() => api().SaveRules(mode, $("ruleItems").value), "正在保存…",
    "已保存，正在通知后台应用分流规则");
  if (ok) watchSoon();
}

function renderExit(o, localOnly = false) {
  const st = o.status || {};
  const box = $("exitNow");
  renderPick(o);
  if (!localOnly) measureLatency(false);
  syncSpeed(!!st.active);
  window.meshUI.summary("overviewMode", st.active ? ({clash:"Clash Verge 负责", "global-dns":"全局 + DNS", apps:"应用优先", smart:"智能分流", list:"指定网站", global:"全局"}[st.mode] || "已连接") : "出口未连接", st.active ? "" : "warn");
  if(st.mode === "handoff"){pill("exitPill","正在验证接手","warn");box.innerHTML=`<dt>当前</dt><dd class="big">正在切换到 XT</dd><dt>状态</dt><dd>${esc(st.error || "等待出口验证")}</dd>`;return;}
  if (st.mode === "exit-pending") {
    pill("exitPill", "正在生效", "warn");
    box.innerHTML = `<dt>已选择</dt><dd class="big">${esc(st.label)}</dd><dt>状态</dt><dd class="muted">${esc(st.error)}</dd>`;
    return;
  }
  if (st.active) {
    pill("exitPill", st.mode === "clash" ? "Clash Verge 优先" : st.mode === "global-dns" ? "全局（DNS 保护）" : st.mode === "apps" ? "应用出口保护" : st.mode === "smart" ? "智能分流" : st.mode === "list" ? "指定网站" : "走出口", "ok");
    box.innerHTML = `<dt>出口</dt><dd class="big ok">${esc(st.label)}</dd>` +
      `<dt>出口地址</dt><dd class="mono">${esc(st.gateway)}</dd>` +
      `<dt>开始时间</dt><dd>${esc(st.since)}</dd>` +
      (st.error ? `<dt>提示</dt><dd class="err">${esc(st.error)}</dd>` : "");
    return;
  }
  if (st.protected) {
    pill("exitPill", "应用出口未连接", "warn");
    box.innerHTML = `<dt>当前</dt><dd class="big">应用保护已启用</dd><dt>状态</dt><dd class="err">${esc(st.error || "请在应用保护或检查与诊断页查看阻断状态")}</dd>`;
    return;
  }
  const chosen = (o.networks || []).find((n) => n.chosen_exit_id > 0);
  if (chosen && chosen.blocked) {
    pill("exitPill", "未生效", "bad");
    const exit = chosen.exits.find((e) => e.id === chosen.chosen_exit_id);
    box.innerHTML = `<dt>已选择</dt><dd class="big">${esc(exit ? exit.label : "出口")}</dd>` +
      `<dt>状态</dt><dd class="err">${esc(chosen.blocked)}，现在直连上网</dd>`;
    return;
  }
  if (chosen) {
    pill("exitPill", st.error ? "未生效" : "正在生效", st.error ? "bad" : "warn");
    const exit = chosen.exits.find((e) => e.id === chosen.chosen_exit_id);
    box.innerHTML = `<dt>已选择</dt><dd class="big">${esc(exit ? exit.label : "出口")}</dd>` +
      `<dt>状态</dt><dd class="${st.error ? "err" : "muted"}">${esc(st.error || "后台正在检查出口和内核就绪状态")}</dd>`;
    return;
  }
  pill("exitPill", "直连", "");
  box.innerHTML = `<dt>当前</dt><dd class="big">直连上网（没走出口）</dd>` +
    (st.error ? `<dt>提示</dt><dd class="err">${esc(st.error)}</dd>` : "");
}

function fmtBytes(n) {
  n = Number(n) || 0;
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return (i === 0 ? Math.round(n) : n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2)) + " " + units[i];
}

/* 本月（1 号起）经出口的流量，由出口设备按成员统计，各网络相加 */
function renderUsage(o) {
  let up = 0, down = 0;
  (o.networks || []).forEach((n) => { if (n.traffic) { up += n.traffic.up || 0; down += n.traffic.down || 0; } });
  const now = new Date();
  $("usageTitle").textContent = `本月经出口流量（${now.getMonth() + 1} 月 1 日起，出口设备统计，约 1 分钟更新）`;
  renderQuota(o);
  $("usageUp").textContent = fmtBytes(up);
  $("usageDown").textContent = fmtBytes(down);
  $("usageTotal").textContent = fmtBytes(up + down);
}

/* 走出口时每秒读一次本机出口网卡计数；窗口最小化或没走出口时不读 */
let speedTimer = null;
function syncSpeed(active) {
  $("speedBox").hidden = !active;
  if (active && !speedTimer) {
    tickSpeed();
    speedTimer = setInterval(tickSpeed, 1000);
  } else if (!active && speedTimer) {
    clearInterval(speedTimer);
    speedTimer = null;
  }
}

async function tickSpeed() {
  if (document.hidden) return;
  try {
    const s = await api().Speed();
    if (!s.active) { syncSpeed(false); return; }
    const rate = (n) => fmtBytes(n) + "/s";
    $("speedUp").textContent = rate(s.up);
    $("speedDown").textContent = rate(s.down);
    $("speedTotal").textContent = rate(s.up + s.down);
  } catch (e) { /* 读不到就保持上次的数 */ }
}

/* 账号的出口流量额度：只管服务器出口，管理员不限；没套餐或用完时给购买按钮 */
function renderQuota(o) {
  const q = o.quota;
  const box = $("quotaBox");
  if (!q) { box.hidden = true; return; }
  box.hidden = false;
  const blocked = (o.networks || []).some((n) => n.blocked);
  box.classList.toggle("bad", !q.unlimited && !q.allowed);
  $("buyBtn").hidden = q.unlimited;
  if (q.unlimited) {
    $("quotaText").textContent = "出口流量额度：管理员账号不限";
  } else if (q.quota <= 0) {
    $("quotaText").textContent = "还没有出口流量套餐，走服务器出口需要开通 Pro/Ultra 会员或单独购买（自己路由器做的出口不需要）。";
  } else {
    const left = Math.max(0, q.quota - q.used);
    $("quotaText").textContent = `本月额度 ${fmtBytes(q.quota)}，已用 ${fmtBytes(q.used)}，剩余 ${fmtBytes(left)}` +
      (q.expires_at ? `；套餐最晚到期 ${String(q.expires_at).slice(0, 10)}` : "") +
      (!q.allowed ? "。已用完，下月 1 号恢复，或加购流量。" : "") +
      (q.device_limit > 0 ? `。会员出口所有设备共用额度，最多 ${q.device_limit} 台同时使用，可在网站「我的会员」里移出设备` : "");
  }
  $("buyBtn").textContent = q.quota > 0 ? "加购流量" : "购买流量";
  if (blocked && !q.unlimited) box.classList.add("bad");
}

const stateText = { pending: "等待生效", active: "已生效", error: "出错" };

function renderNetworks(o) {
  if (!o) return;
  const list = $("netList");
  const known = new Set((o.networks || []).map((n) => n.network_id));
  const rows = (o.networks || []).map((n) => {
    let right = "";
    let sub = `<span class="mono">${esc(n.network_id)}</span>`;
    if (n.is_exit) {
      sub += " · 本机是这个网络的出口";
    } else if (!n.exits.length) {
      sub += " · 还没有出口（由网络管理员在网站上把服务器或路由器设为出口）";
    } else {
      const opts = [`<option value="0">不走出口</option>`].concat(n.exits.map((e) =>
        `<option value="${e.id}"${e.id === n.chosen_exit_id ? " selected" : ""}>${esc(e.label)}${e.ready ? "" : "（出口未就绪）"}</option>`));
      right = `<select data-net="${esc(n.network_id)}"${n.can_choose ? "" : " disabled"}>${opts.join("")}</select>`;
      if (!n.can_choose) sub += " · 只有网络管理员能修改，请联系管理员在网站上设置";
      if (n.traffic && (n.traffic.up || n.traffic.down)) {
        sub += ` · 本月 ↑${fmtBytes(n.traffic.up)} ↓${fmtBytes(n.traffic.down)}`;
      }
      if (n.blocked) {
        sub += ` · <span class="sub bad">${esc(n.blocked)}</span>`;
      } else if (n.chosen_exit_id > 0 && n.state) {
        const cls = n.state === "active" ? "ok" : n.state === "error" ? "bad" : "";
        sub += ` · <span class="sub ${cls}">${esc(stateText[n.state] || n.state)}${n.message ? "：" + esc(n.message) : ""}</span>`;
      }
    }
    return `<div class="net"><div class="info"><div class="name">${esc(n.name)}</div><div class="sub">${sub}</div></div>${right}</div>`;
  });
  (o.joined || []).filter((id) => !known.has(id)).forEach((id) => {
    rows.push(`<div class="net"><div class="info"><div class="name mono">${esc(id)}</div><div class="sub">不是本平台管理的网络，不能设置出口</div></div></div>`);
  });
  list.innerHTML = rows.length ? rows.join("") : `<p class="muted">本机还没加入任何网络。在下面输入网络 ID 加入。</p>`;
  list.querySelectorAll("select[data-net]").forEach((sel) => {
    const net = o.networks.find((n) => n.network_id === sel.dataset.net);
    sel.disabled = busy || !net || !net.can_choose;
    sel.onchange = () => choose(sel.dataset.net, parseInt(sel.value, 10));
  });
}

async function choose(networkID, exitID) {
  const ok = await run(() => api().Choose(networkID, exitID), "正在保存…",
    exitID ? "已选择出口，正在连接" : "已选择直连，正在恢复");
  if (ok) watchSoon();
  await refresh();
}

/* Local status polling never runs ZeroTier CLI or fetches remote configuration. */
async function refreshLive() {
  if (liveBusy || $("steps").hidden) return;
  liveBusy = true;
  const progressStarted = applyStarted;
  try {
    const live = await api().LiveState();
    if (lastOverview) {
      lastOverview.status = live.status || {};
      renderExit(lastOverview, true);
    } else if (live.status && !$("meshOverviewNotice").hidden) {
      renderExit({status: live.status}, true);
    }
    if (applyStarted && applyStarted === progressStarted) {
      const progress = $("applyProgress");
      const seconds = Math.max(0, Math.floor((Date.now() - applyStarted) / 1000));
      const checked = live.requested && live.requested === live.processed && live.status?.mode !== "exit-pending";
      progress.hidden = false;
      progress.dataset.state = checked ? (live.status?.error ? "error" : "done") : "working";
      progress.textContent = checked
        ? "后台已检查当前配置（" + seconds + " 秒），实际连接与防护状态请以下方显示为准。"
        : "配置已保存，后台正在检查并应用 · 已等待 " + seconds + " 秒" + (seconds >= 15 ? "。仍在等待网络或内核响应，尚未确认完成。" : "…");
      if (checked) applyStarted = 0;
    }
  } catch (error) {
    if (applyStarted) {
      $("applyProgress").hidden = false;
      $("applyProgress").dataset.state = "error";
      $("applyProgress").textContent = "配置已保存，但无法读取后台进度：" + String(error);
    }
  } finally { liveBusy = false; }
}

function watchSoon() {
  applyStarted = Date.now();
  $("applyProgress").hidden = false;
  $("applyProgress").dataset.state = "working";
  $("applyProgress").textContent = "配置已保存，正在唤醒后台…";
  // Keep a local progress line visible on settings pages as well.
  $("rulesHint").textContent = "已保存；后台正在应用，可在本机出口查看进度";
  refreshLive();
}

/* ---------------- 导航 ---------------- */
let protectionView = "dns";
function showProtection(view) {
  protectionView = ["dns", "clash", "timezone"].includes(view) ? view : "dns";
  meshQueryAll("[data-protection-tab]").forEach(button => {
    const selected = button.dataset.protectionTab === protectionView;
    button.classList.toggle("is-on", selected);
    button.setAttribute("aria-selected", String(selected));
    button.tabIndex = selected ? 0 : -1;
  });
  showPage("protection");
}


function showPage(page) {
  const valid = Array.from(meshQueryAll("#side .nav")).some(b => b.dataset.page === page);
  if (!valid) page = "exit";
  meshQuery("main").scrollTop = 0;
  meshQueryAll("#side .nav").forEach((b) => (b.classList.toggle("is-on", b.dataset.page === page), b.setAttribute("aria-current", b.dataset.page === page ? "page" : "false")));
  meshQueryAll("#steps > section[data-page]").forEach((s) => { s.hidden = s.dataset.page !== page || (page === "protection" && s.dataset.panel && s.dataset.panel !== protectionView); });
  try { localStorage.setItem("meshPage", page); } catch (e) { /* 存不了就每次从本机出口开始 */ }
  if (page === "about") checkUpdate(true);
  if (page === "unlock") initUnlock();
}

/* ---------------- 解锁测试 ---------------- */

const unlockText = { yes: "支持", no: "不支持", original: "仅自制剧", failed: "测试失败", testing: "测试中" };
let unlockItems = {};   // 名称 → 最近一次结果
let unlockNames = [];

/* 两位地区码转国旗；三位（如 Gemini 的 JPN）和非国家代码（如 ALISG）只显示文字 */
function flag(code) {
  if (!/^[A-Z]{2}$/.test(code || "")) return "";
  return String.fromCodePoint(...[...code].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65));
}

function renderUnlock() {
  $("unlockGrid").innerHTML = unlockNames.map((n) => {
    const it = unlockItems[n] || { status: "" };
    const st = it.status ? `<span class="uk-st ${esc(it.status)}">${esc(unlockText[it.status] || it.status)}</span>` : `<span class="muted">未测试</span>`;
    const reg = it.region ? `<span class="uk-reg">${flag(it.region)}${esc(it.region)}</span>` : "";
    const latency = it.status && it.status !== "testing" && Number.isFinite(it.latency_ms) && it.latency_ms >= 0
      ? `<span class="uk-latency" title="本项检测总耗时，包含域名解析、连接和接口请求">延迟 ${Math.round(it.latency_ms)} ms</span>` : "";
    const detail = it.detail ? `<div class="uk-detail">${esc(it.detail)}</div>` : "";
    return `<div class="uk"><div class="uk-top"><span class="uk-name" title="${esc(n)}">${esc(n)}</span>` +
      `<button class="uk-redo" data-name="${esc(n)}" title="重新测试">↻</button></div>` +
      `<div class="uk-tags">${st}${reg}${latency}</div>${detail}<div class="uk-time">${esc(it.checked || "—")}</div></div>`;
  }).join("");
  $("unlockGrid").querySelectorAll(".uk-redo").forEach((b) => { b.onclick = () => runUnlock([b.dataset.name]); });
}

async function initUnlock() {
  if (!unlockNames.length) {
    try { unlockNames = await api().UnlockNames(); } catch (e) { unlockNames = []; }
  }
  renderUnlock();
}

let unlockBusy = false;
async function runUnlock(names) {
  if (unlockBusy) { toast("正在测试，请稍候"); return; }
  unlockBusy = true;
  $("unlockAllBtn").disabled = true;
  (names.length ? names : unlockNames).forEach((n) => { unlockItems[n] = Object.assign({}, unlockItems[n], { status: "testing" }); });
  renderUnlock();
  try {
    const r = await api().UnlockTest(names);
    $("unlockVia").textContent = r.via || "";
    (r.items || []).forEach((it) => { unlockItems[it.name] = it; });
  } catch (e) {
    toast("测试失败：" + e, 6000);
  } finally {
    unlockBusy = false;
    $("unlockAllBtn").disabled = false;
    renderUnlock();
  }
}

/* ---------------- 更新 ---------------- */

/* manual=true 是在「检查更新」页里查，结果写在页上；否则只在有新版时弹出顶部提示条 */
async function checkUpdate(manual) {
  const btn = $("checkBtn");
  if (manual) { btn.disabled = true; pill("aboutPill", "正在检查", ""); }
  try {
    const u = await api().CheckUpdate();
    $("aboutCurrent").textContent = "v" + u.current;
    $("aboutChecked").textContent = new Date().toLocaleString("zh-CN", { hour12: false });
    if (u.error) {
      $("aboutLatest").textContent = "—";
      pill("aboutPill", "检查失败", "bad");
      if (manual) toast("检查更新失败：" + u.error, 6000);
      return;
    }
    $("navUpdateDot").hidden = !u.available;
    $("aboutUpdateBtn").hidden = !u.available;
    if (u.available) {
      $("aboutLatest").textContent = `v${u.version}（约 ${u.sizeMb.toFixed(1)} MB）`;
      pill("aboutPill", "有新版本", "warn");
      $("updateText").textContent = `发现新版本 v${u.version}（当前 v${u.current}，约 ${u.sizeMb.toFixed(1)} MB），更新只需几十秒，装完自动重新打开。`;
      if (!manual && !updateDismissed) $("updateBar").hidden = false;
    } else {
      $("aboutLatest").textContent = "v" + u.current;
      pill("aboutPill", "已是最新", "ok");
      $("updateBar").hidden = true;
    }
  } catch (e) {
    pill("aboutPill", "检查失败", "bad");
  } finally {
    btn.disabled = false;
  }
}

let updateDismissed = false;
async function doUpdate() {
  $("updateBtn").disabled = true;
  $("aboutUpdateBtn").disabled = true;
  $("updateLater").hidden = true;
  $("updateText").textContent = "正在下载新版本…";
  $("aboutPct").textContent = "正在下载新版本…";
  const msg = await api().DoUpdate();
  if (msg) {
    $("updateText").textContent = msg;
    $("aboutPct").textContent = msg;
    $("updateBtn").disabled = false;
    $("aboutUpdateBtn").disabled = false;
    $("updateLater").hidden = false;
    $("updatePct").textContent = "";
  }
}

/* ---------------- 启动 ---------------- */

function start() {
  if (!accountPending) accountPending = loadAccount().finally(() => { accountPending = null; });
  return accountPending;
}

window.xtStartMesh = () => {
  $("meshAccountRetry").onclick = start;
  $("meshAccountOpen").onclick = () => window.xtShowAccount();
  $("meshOverviewRetry").onclick = refresh;
  // Wake the watcher, then follow local status without repeatedly fetching remote config.
  $("refreshBtn").onclick = async () => {
    await api().Apply();
    watchSoon();
    if (await refresh()) toast("已刷新，后台正在重新检查本机出口");
  };
  $("applyBtn").onclick = async () => { await api().Apply(); toast("已通知后台重新检查"); watchSoon(); };
  $("exitSelect").onchange = onPick;
  $("pingBtn").onclick = () => measureLatency(true);
  $("saveRulesBtn").onclick = saveRules;
  $("unlockAllBtn").onclick = () => runUnlock([]);
  meshQueryAll('input[name="ruleMode"]').forEach((x) => { x.onchange = syncRuleForm; });
  loadRules();
  $("siteBtn").onclick = () => api().OpenNetwork();
  $("buyBtn").onclick = () => api().OpenMall();
  $("joinForm").onsubmit = async (e) => {
    e.preventDefault();
    const id = $("nwid").value.trim().toLowerCase();
    if (!/^[0-9a-f]{16}$/.test(id)) { toast("网络 ID 应为 16 位字母数字"); return; }
    const ok = await run(() => api().Join(id), "正在加入网络，请在弹出的窗口点「是」…", "已加入网络，请让网络管理员在网站上授权本机");
    $("ztProgress").hidden = true;
    if (ok) $("nwid").value = "";
    await refresh();
  };
  $("updateBtn").onclick = doUpdate;
  $("aboutUpdateBtn").onclick = doUpdate;
  $("checkBtn").onclick = () => checkUpdate(true);
  $("updateLater").onclick = () => { $("updateBar").hidden = true; updateDismissed = true; };
  meshQueryAll("#side .nav").forEach((b) => { b.onclick = () => showPage(b.dataset.page); });
  meshQueryAll("[data-open-page]").forEach(b => { b.onclick = () => b.dataset.protectionView ? showProtection(b.dataset.protectionView) : showPage(b.dataset.openPage); });
  meshQueryAll("[data-protection-tab]").forEach(button => {
    button.onclick = () => showProtection(button.dataset.protectionTab);
    button.onkeydown = event => {
      const views = ["dns", "clash", "timezone"];
      const index = views.indexOf(protectionView);
      const target = event.key === "ArrowRight" ? (index + 1) % 3 : event.key === "ArrowLeft" ? (index + 2) % 3 : event.key === "Home" ? 0 : event.key === "End" ? 2 : -1;
      if (target < 0) return;
      event.preventDefault();
      showProtection(views[target]);
      meshQuery(`[data-protection-tab="${views[target]}"]`).focus();
    };
  });
  let page = "exit";
  try { page = localStorage.getItem("meshPage") || "exit"; } catch (e) { /* 默认本机出口 */ }
  if (page === "protection") showProtection("dns");
  else if (page !== "about") showPage(page);
  else showPage("exit");
  if ($("sideVer")) $("sideVer").textContent = "随 XT盒子更新";
  if (window.runtime && window.runtime.EventsOn) {
    window.runtime.EventsOn("update:progress", (p) => {
      if (p && p.total > 0) {
        const pct = `${Math.min(100, Math.floor((p.done / p.total) * 100))}%`;
        $("updatePct").textContent = pct;
        $("aboutPct").textContent = "正在下载 " + pct;
      }
    });
    window.runtime.EventsOn("zt:progress", (p) => {
      const box = $("ztProgress");
      if (!p) return;
      box.hidden = false;
      if (p.total > 0) {
        const pct = Math.min(100, Math.floor((p.done / p.total) * 100));
        box.querySelector("progress").value = pct;
        box.querySelector("span").textContent = pct >= 100 ? "下载完成，正在安装…" : `下载 ${pct}%`;
      }
    });
  }
  start();
  setInterval(refreshLive, 1000);
  setInterval(() => { if (!busy && !$("steps").hidden) refresh(); }, 30000);
};
window.xtRefreshMesh = start;
window.xtRefreshMeshAccount = async () => {
  if (accountPending) await accountPending;
  return start();
};
})();
