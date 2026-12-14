/* XT远程修复助手 —— 前端逻辑（原生 JS，经 Wails 绑定调用 Go） */
"use strict";

const $ = (id) => document.getElementById(id);
const backend = () => window.go.main.App;

let busy = false;
let autoTimer = null;
let ztBusy = false;
let updating = false;
let toastTimer = null;
let lastAuth = { info: null, ipNames: {} };

/* ---------------- 通用 ---------------- */

function setStatus(text) {
  if (text) $("statusbar").textContent = text;
}

function toast(text, ms = 3200) {
  const el = $("toast");
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, ms);
}

const STATE_TEXT = { ok: "正常", warn: "注意", bad: "异常" };

function setRow(el, level, text, stateText) {
  if (!el) return;
  el.classList.remove("ok", "warn", "bad");
  if (level) el.classList.add(level);
  el.querySelector(".row-text").textContent = text || "";
  el.querySelector(".row-state").textContent = stateText || STATE_TEXT[level] || "—";
}

function setPill(el, level, text) {
  el.classList.remove("ok", "warn", "bad");
  if (level) el.classList.add(level);
  el.textContent = text;
}

function fillKv(box, pairs) {
  box.textContent = "";
  for (const [k, v] of pairs) {
    if (v === "" || v == null) continue;
    const kd = document.createElement("div");
    kd.className = "k";
    kd.textContent = k;
    const vd = document.createElement("div");
    vd.className = "v";
    vd.textContent = v;
    box.appendChild(kd);
    box.appendChild(vd);
  }
}

function switchPage(id) {
  document.querySelectorAll(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.page === id));
  document.querySelectorAll(".page").forEach((p) => p.classList.toggle("active", p.id === id));
  if (id === "pageZt") loadZt();
  if (id === "pageAuth") loadBox();
  if (id === "pagePmNet") loadPmNet();
  if (id === "pageInstall") loadInstall();
}

/* ---------------- 检测 ---------------- */

async function diagnose() {
  if (busy) return;
  const ip = $("host").value.trim();
  const lp = parseInt($("lockPort").value.trim(), 10);
  const ap = parseInt($("agentPort").value.trim(), 10);
  if (!ip) { setStatus("请填写锁主机地址"); return; }
  if (!Number.isInteger(lp)) { setStatus("锁端口必须是数字"); return; }
  if (!Number.isInteger(ap)) { setStatus("Agent 端口必须是数字"); return; }

  busy = true;
  $("btnGo").disabled = true;
  setPill($("pillTotal"), "", "检测中...");
  setStatus(`正在检测 ${ip} ...`);
  document.body.style.cursor = "wait";
  try {
    const r = await backend().Diagnose(ip, lp, ap);
    renderLog(r.lines || []);
    applyAuthResult(r.lockInfo, r.ipNames || {}, false);
    setRow($("cardZt"), r.levelZt, r.summaryZt);
    setRow($("cardRun"), r.levelRun, r.summaryRun);
    setRow($("cardLock"), r.levelLock, r.summaryLock);
    $("conclusion").textContent = `${r.time}  ${r.conclusion}`;

    const worst = [r.levelZt, r.levelRun, r.levelLock];
    const level = worst.includes("bad") ? "bad" : worst.includes("warn") ? "warn" : "ok";
    setPill($("pillTotal"), level, { ok: "一切正常", warn: "有需要注意的项", bad: "有异常" }[level]);
    setStatus(`${r.time}  |  ${r.conclusion}`);

    // ZeroTier 有可一键修复的问题时，导航上点红点提示
    const ztFix = !!(r.ztNeedInstall || r.ztCategoryFixable || r.ztNoNetwork);
    $("navDotZt").hidden = !ztFix;
    if (r.ztNeedInstall) toast("本机未安装 ZeroTier，可到「ZeroTier」页一键安装并加入网络");
    else if (r.ztNoNetwork) toast("ZeroTier 未加入任何网络，可到「ZeroTier」页一键加入");
    else if (r.ztCategoryFixable) toast("ZeroTier 网卡是「公用」网络，可到「ZeroTier」页一键改为专用");
    loadBox();
    loadPmNet();
  } catch (e) {
    setStatus("检测失败: " + e);
    setPill($("pillTotal"), "bad", "检测失败");
    setRow($("cardZt"), "bad", String(e));
    applyAuthResult(null, {}, true);
  } finally {
    busy = false;
    $("btnGo").disabled = false;
    document.body.style.cursor = "";
  }
}

function renderLog(lines) {
  const pre = $("log");
  pre.textContent = "";
  for (const ln of lines) {
    const span = document.createElement("span");
    span.className = ln.kind || "info";
    span.textContent = ln.text + "\n";
    pre.appendChild(span);
  }
  pre.scrollTop = 0;
}

function applyAuthResult(info, ipNames, failed) {
  const rows = info && info.softwares ? info.softwares : [];
  if (info && rows.length) {
    lastAuth = { info, ipNames: ipNames || {} };
    renderAuthTree(info, ipNames || {}, !!failed);
    return;
  }
  if (lastAuth.info) {
    renderAuthTree(lastAuth.info, lastAuth.ipNames || ipNames || {}, true);
    return;
  }
  renderAuthTree(info, ipNames || {}, !!failed);
}

function expireText(expire) {
  if (!expire) return "";
  if (expire === "永久" || String(expire).indexOf("9999-") === 0) return "永久";
  return expire;
}

function remainingOf(s) {
  if (s && s.available != null) return s.available;
  if (s && s.total != null && s.used != null) return Math.max(0, s.total - s.used);
  return null;
}

function authTone(s, stale, hasAuth) {
  if (stale || !hasAuth || s.unmatched || s.total == null) return "muted";
  const left = remainingOf(s);
  if (left == null) return "muted";
  if (left <= 0) return "bad";
  if (left <= 2) return "warn";
  return "ok";
}

function renderAuthMeta(info, stale) {
  const meta = $("authMeta");
  const staleHint = $("authStale");
  if (!meta) return;
  const src = (info && (info.authSource || info.source)) || "";
  const when = (info && (info.authTime || info.generatedAt)) || "";
  fillKv(meta, [
    ["锁号", info && info.lockNumber],
    ["硬件编号", info && info.hardwareId],
    ["采集时间", when],
    ["数据来源", src],
    ["锁主机", lockHostLabel()],
  ]);
  if (staleHint) staleHint.hidden = !stale;
}

function appendClientLeaves(parentLi, clients, ipByMachine, ipNames) {
  if (!clients || !clients.length) return;
  const cul = document.createElement("ul");
  for (const c of clients) {
    if (!c) continue;
    let cip = c.ip;
    if (!cip && c.machine && ipByMachine[c.machine.toUpperCase()]) {
      cip = ipByMachine[c.machine.toUpperCase()];
    }
    const who = cip ? ipNames[cip] : "";
    let leaf;
    if (who) {
      leaf = c.machine ? `${cip} ${who}（${c.machine}）` : `${cip} ${who}`;
    } else {
      leaf = cip && c.machine ? `${cip}(${c.machine})` : (cip || c.machine);
    }
    if (!leaf) continue;
    if (c.lastActive) leaf += "  " + c.lastActive;
    const cli = document.createElement("li");
    cli.textContent = leaf;
    cul.appendChild(cli);
  }
  if (cul.childNodes.length) parentLi.appendChild(cul);
}

function softwareLine(s) {
  const name = s.softName || ("未知软件（ID " + s.softId + "）");
  const used = s.used == null ? "—" : s.used;
  const total = s.total == null ? "—" : s.total;
  const left = remainingOf(s);
  let txt = `${name}（ID ${s.softId}）  ${used}/${total}`;
  if (left != null) txt += `  剩余 ${left}`;
  const exp = expireText(s.expire);
  if (exp) txt += exp === "永久" ? "  永久" : `  到期 ${exp}`;
  return txt;
}

/* 授权明细树：页头元数据 + 软件(已用/总数/剩余/到期) + 用户行；未匹配单独一块 */
function renderAuthTree(info, ipNames, stale) {
  ipNames = ipNames || {};
  stale = !!stale;
  const box = $("authTree");
  box.textContent = "";
  renderAuthMeta(info, stale);
  const rows = info && info.softwares ? info.softwares : [];
  if (!rows.length) {
    const div = document.createElement("div");
    div.className = "warn";
    if (info && info.error) div.textContent = info.error;
    else if (info) div.textContent = "Agent 已连通，但没有授权明细（锁被服务占用，或读锁未返回列表）";
    else div.textContent = "暂无授权明细";
    box.appendChild(div);
    return;
  }

  const ipByMachine = {};
  if (info.liveOnline && info.liveOnline.clients) {
    for (const lc of info.liveOnline.clients) {
      if (lc && lc.machine && lc.ip && !(lc.machine.toUpperCase() in ipByMachine)) {
        ipByMachine[lc.machine.toUpperCase()] = lc.ip;
      }
    }
  }

  const unmatchedIds = {};
  (info.unmatchedSessions || []).forEach((id) => { unmatchedIds[id] = true; });
  const matched = [];
  const unmatched = [];
  for (const s of rows) {
    if (s.unmatched || unmatchedIds[s.softId]) unmatched.push(s);
    else matched.push(s);
  }
  const hasAuth = matched.some((s) => s.total != null);

  const rootUl = document.createElement("ul");
  const rootLi = document.createElement("li");
  rootLi.className = "root";
  rootLi.textContent = info.lockNumber ? `软件授权（${info.lockNumber}）` : "软件授权";
  if (stale) rootLi.textContent += " · 历史数据";
  const ul = document.createElement("ul");

  for (const s of matched) {
    const li = document.createElement("li");
    li.textContent = softwareLine(s);
    li.classList.add(authTone(s, stale, hasAuth));
    appendClientLeaves(li, s.clients, ipByMachine, ipNames);
    ul.appendChild(li);
  }
  rootLi.appendChild(ul);
  rootUl.appendChild(rootLi);
  box.appendChild(rootUl);

  if (unmatched.length) {
    const uRoot = document.createElement("ul");
    const uLi = document.createElement("li");
    uLi.className = "root muted";
    uLi.textContent = "未匹配会话（授权清单中无此软件 ID）";
    const uul = document.createElement("ul");
    for (const s of unmatched) {
      const li = document.createElement("li");
      li.textContent = softwareLine(s);
      li.classList.add("muted");
      appendClientLeaves(li, s.clients, ipByMachine, ipNames);
      uul.appendChild(li);
    }
    uLi.appendChild(uul);
    uRoot.appendChild(uLi);
    box.appendChild(uRoot);
  }
}

/* ---------------- ZeroTier 页 ---------------- */

function ztRow(step) {
  return document.querySelector(`#ztSteps .row[data-step="${step}"]`);
}

async function loadZt() {
  try {
    const s = await backend().ZtStatus();
    renderZt(s);
  } catch (e) {
    setPill($("pillZt"), "bad", "读取失败");
    setStatus("读取 ZeroTier 状态失败: " + e);
  }
}

function renderZt(s) {
  const nwid = s.networkId || "（未配置网络 ID）";

  setRow(ztRow("install"), s.installed ? "ok" : "bad",
    s.installed ? "已安装" + (s.version ? `，版本 ${s.version}` : "") : "本机没有 ZeroTier，点下方按钮一键安装",
    s.installed ? "已安装" : "未安装");

  setRow(ztRow("service"), s.serviceRunning ? "ok" : (s.installed ? "bad" : ""),
    "ZeroTierOneService: " + (s.serviceStatus || "未知"),
    s.serviceRunning ? "运行中" : (s.installed ? "未运行" : "—"));

  setRow(ztRow("join"), s.joined ? "ok" : (s.installed ? "warn" : ""),
    s.joined ? `已加入 ${nwid}` : `尚未加入 ${nwid}`,
    s.joined ? "已加入" : (s.installed ? "未加入" : "—"));

  const authText = s.authorized
    ? "已授权，受管 IP：" + ((s.ips || []).join(", ") || "分配中")
    : (s.joined ? `节点 ${s.nodeId || ""} 等待管理员在面板授权（状态 ${s.netStatus || "未知"}）` : "加入网络后由管理员授权");
  setRow(ztRow("auth"), s.authorized ? "ok" : (s.joined ? "warn" : ""), authText,
    s.authorized ? "已授权" : (s.joined ? "待授权" : "—"));

  setRow(ztRow("category"), s.installed ? (s.categoryOk ? "ok" : "warn") : "",
    s.profile ? "当前类别：" + s.profile : "未检测到 ZeroTier 网络连接（连上网络后才有类别）",
    s.installed ? (s.categoryOk ? "专用" : "公用") : "—");

  const level = !s.installed || !s.serviceRunning ? "bad" : (s.authorized && s.categoryOk ? "ok" : "warn");
  setPill($("pillZt"), level, !s.installed ? "未安装" : !s.serviceRunning ? "服务未运行"
    : !s.joined ? "未加入网络" : !s.authorized ? "等待授权" : !s.categoryOk ? "网卡为公用网络" : "接入正常");

  const btn = $("btnZtInstall");
  if (!ztBusy) {
    if (!s.installed) { btn.textContent = "一键安装并加入网络"; btn.disabled = false; }
    else if (!s.joined) { btn.textContent = "加入网络"; btn.disabled = false; }
    else { btn.textContent = "已加入网络"; btn.disabled = true; }
  }
  $("btnZtPrivate").hidden = !(s.installed && !s.categoryOk);

  // 登记卡片只给「已加入但还没被授权」的人看；授权完成或还没加网都不显示
  $("cardEnroll").hidden = !(s.joined && !s.authorized);

  fillKv($("ztInfo"), [
    ["节点 ID", s.nodeId || "（服务未就绪）"],
    ["ZeroTier 版本", s.version],
    ["节点状态", s.state],
    ["目标网络", s.networkId],
    ["网络状态", s.netStatus],
    ["受管 IP", (s.ips || []).join(", ")],
    ["网卡网络类别", s.profile],
  ]);

  $("navDotZt").hidden = s.installed && s.joined && s.categoryOk;
}

async function ztInstall() {
  if (ztBusy) return;
  ztBusy = true;
  const btn = $("btnZtInstall");
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "准备中...";
  setStatus("正在下载并安装 ZeroTier，稍后会弹出管理员确认框，请点「是」。");
  try {
    const msg = await backend().ZtInstallAndJoin();
    setStatus(msg);
    toast(msg, 5000);
    await loadZt();
    if (!msg.startsWith("失败")) {
      switchPage("pageZt");
      if (!$("cardEnroll").hidden) $("enrollName").focus();
    }
  } catch (e) {
    setStatus("安装失败: " + e);
    toast("安装失败: " + e, 5000);
  } finally {
    ztBusy = false;
    btn.disabled = false;
    btn.textContent = old;
    loadZt();
  }
}

async function ztFixCategory() {
  const btn = $("btnZtPrivate");
  btn.disabled = true;
  btn.textContent = "修改中...";
  try {
    const msg = await backend().ZtFixCategory();
    setStatus(msg);
    toast(msg, 4500);
  } catch (e) {
    setStatus("修改失败: " + e);
  } finally {
    btn.disabled = false;
    btn.textContent = "一键改为专用";
    loadZt();
  }
}

async function enrollMember() {
  const name = $("enrollName").value.trim();
  if (!name) { toast("请先填写使用人姓名"); $("enrollName").focus(); return; }
  const btn = $("btnEnroll");
  btn.disabled = true;
  btn.textContent = "登记中...";
  try {
    const msg = await backend().EnrollMember(name);
    $("enrollHint").textContent = msg;
    setStatus(msg);
    toast(msg, 5000);
    loadZt();
  } catch (e) {
    setStatus("登记失败: " + e);
  } finally {
    btn.disabled = false;
    btn.textContent = "登记到面板";
  }
}

/* ---------------- 品茗盒子（读锁工具）---------------- */

let boxBusy = false;

function lockHostLabel() {
  const ip = ($("host") && $("host").value.trim()) || (config && config.hostIp) || "锁主机";
  const portEl = $("lockPort");
  const typed = portEl ? parseInt(portEl.value, 10) : NaN;
  const port = Number.isInteger(typed) ? typed : ((config && config.lockPort) || 7800);
  return ip + ":" + port;
}

async function loadBox() {
  try {
    const s = await backend().BoxStatus();
    fillOverviewBox(s);
    renderBox(s);
  } catch (e) {
    setStatus("读取品茗盒子状态失败: " + e);
  }
}

// 概览第四行始终显示，不并入总 pill。
function fillOverviewBox(s) {
  const row = $("cardBoxOverview");
  if (!row) return;
  if (!s) {
    setRow(row, "warn", "未能读取本机盒子状态", "未知");
    return;
  }
  if (s.installed && s.logPath) {
    setRow(row, "ok", "已安装，读锁明文 " + (s.logTime || ""), "已安装");
  } else if (s.installed) {
    setRow(row, "warn", "已安装，尚未读过锁", "未读锁");
  } else if (s.boxProduct) {
    setRow(row, "warn", "已装盒子，需手动定位 LockTool.exe", "需定位");
  } else {
    setRow(row, "warn", "未安装，可到授权明细页一键安装", "未安装");
  }
}

function renderBox(s) {
  const btn = $("btnBoxInstall");
  // 已定位到 ReadLock.exe 且有明文：不打扰
  if (s && s.installed && s.logPath) {
    $("cardBox").hidden = true;
    return;
  }
  if (!s) {
    $("cardBox").hidden = true;
    return;
  }
  $("cardBox").hidden = false;

  if (s.installed && !s.logPath) {
    setRow($("boxRow"), "warn",
      "请先点「重新读取网络锁」（锁主机 " + lockHostLabel() + "），再点「开始检测」刷新授权总数与到期日。",
      "未读锁");
    setPill($("pillBox"), "warn", "请先读锁");
    btn.hidden = true;
    return;
  }
  if (s.boxProduct) {
    // 装了盒子却找不到工具目录：重装 147 MB 也未必解决，引导手动定位
    setRow($("boxRow"), "warn",
      `本机已装「${s.boxProduct}」，但没找到 Tools\\LockTool\\LockTool.exe。请点右上角「重新读取网络锁」手动定位一次。`,
      "需定位");
    setPill($("pillBox"), "warn", "需手动定位");
    btn.hidden = true;
    return;
  }
  setRow($("boxRow"), "warn", "本机未安装品茗盒子，读不到授权总数与到期日。点下方按钮一键安装。", "未安装");
  setPill($("pillBox"), "warn", "未安装");
  btn.hidden = false;
}

/* ---------------- 本机网络锁设置（PmNet）---------------- */

let pmNetBusy = false;

async function loadPmNet() {
  try {
    renderPmNet(await backend().PmNetStatus());
  } catch (e) {
    setStatus("读取本机网络锁设置失败: " + e);
  }
}

function renderPmNet(s) {
  const level = (s && s.level) || "warn";
  const summary = (s && s.summary) || "未能读取";
  setRow($("cardPmNetOverview"), level, summary);
  setPill($("pillPmNet"), level, { ok: "正确", warn: "注意", bad: "需修复" }[level] || "—");
  $("navDotPmNet").hidden = !(s && s.needRepair);

  const box = $("pmNetRows");
  if (!box) return;
  box.textContent = "";
  const rows = (s && s.items) || [];
  for (const it of rows) {
    const row = document.createElement("div");
    row.className = "row " + (it.status || "");
    row.innerHTML = '<span class="dot"></span><div class="row-main"><div class="row-title"></div><div class="row-text"></div></div><span class="row-state"></span>';
    row.querySelector(".row-title").textContent = it.name || "";
    const cur = it.current || "（缺）";
    const exp = it.expected || "";
    row.querySelector(".row-text").textContent = exp ? `当前 ${cur}  /  目标 ${exp}` : cur;
    row.querySelector(".row-state").textContent = STATE_TEXT[it.status] || "—";
    box.appendChild(row);
  }
  if (s && s.exePath) {
    const extra = document.createElement("div");
    extra.className = "hint";
    extra.style.marginTop = "8px";
    extra.textContent = (s.running ? "PmNet.exe 正在运行，修复前请先关闭。 " : "") +
      (s.candidates && s.candidates.length > 1 ? `找到 ${s.candidates.length} 个 PmNet.exe，已选修改时间最新的一个。` : "");
    if (extra.textContent) box.appendChild(extra);
  }
  const btn = $("btnPmNetRepair");
  if (btn && !pmNetBusy) {
    btn.disabled = !(s && s.needRepair && s.canRepair);
    btn.textContent = s && s.running && s.needRepair ? "请先关闭 PmNet.exe" : "备份后一键修复";
  }
}

async function pmNetRepair() {
  if (pmNetBusy) return;
  let preview = "";
  try { preview = await backend().PmNetPreview(); } catch (e) { preview = String(e); }
  if (!window.confirm(preview + "\n\n确定备份并修复？")) return;
  pmNetBusy = true;
  const btn = $("btnPmNetRepair");
  btn.disabled = true;
  btn.textContent = "修复中...";
  try {
    const msg = await backend().PmNetRepair();
    setStatus(msg);
    toast(msg, 6000);
  } catch (e) {
    setStatus("修复失败: " + e);
    toast("修复失败: " + e, 5000);
  } finally {
    pmNetBusy = false;
    loadPmNet();
  }
}

async function boxInstall() {
  if (boxBusy) return;
  boxBusy = true;
  const btn = $("btnBoxInstall");
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "准备中...";
  setStatus("正在下载品茗盒子安装包（约 147 MB），完成后会弹出管理员确认框，请点「是」。");
  try {
    const msg = await backend().BoxInstall();
    setStatus(msg);
    toast(msg, 6000);
  } catch (e) {
    setStatus("安装失败: " + e);
    toast("安装失败: " + e, 5000);
  } finally {
    boxBusy = false;
    btn.disabled = false;
    btn.textContent = old;
    loadBox();
    try { fillSettings(await backend().GetConfig()); } catch (e) { /* 忽略 */ }
  }
}

/* ---------------- 品茗已安装程序 ---------------- */

let installBusy = false;
let lastInstall = null;
let lastLocks = [];

const INSTALL_STATUS = {
  installed: "已安装",
  stale: "路径失效",
  drive_offline: "盘符离线",
  discovered: "额外发现",
  unknown: "待确认",
};
const INSTALL_VIS = { visible: "是", not_visible: "否", box_unavailable: "未知" };
const INSTALL_LEVEL = {
  installed: "ok",
  discovered: "ok",
  stale: "warn",
  drive_offline: "warn",
  unknown: "warn",
};

function canLaunchStatus(st) {
  return st === "installed" || st === "discovered";
}

async function loadInstall() {
  if (installBusy) return;
  installBusy = true;
  $("btnInstallRefresh").disabled = true;
  $("btnInstallCancel").hidden = false;
  setPill($("pillInstall"), "", "检测中...");
  setStatus("正在检测本机品茗已安装程序...");
  try {
    const r = await backend().InstalledSoftware();
    lastInstall = r;
    lastLocks = [];
    try { lastLocks = await backend().ProductLockReports() || []; } catch (e) { /* 锁检测失败不挡安装列表 */ }
    renderInstall(r, lastLocks);
    setStatus("已安装程序检测完成。");
  } catch (e) {
    setStatus("检测已安装程序失败: " + e);
    setPill($("pillInstall"), "bad", "失败");
  } finally {
    installBusy = false;
    $("btnInstallRefresh").disabled = false;
    $("btnInstallCancel").hidden = true;
  }
}

const LOCK_MODE = {
  independent: "独立",
  independent_missing_ini: "缺独立配置",
  shared_box: "共用盒子",
};

function lockByProduct(p) {
  const list = lastLocks || [];
  const key = (p && p.productKey) || "";
  const exe = (p && p.exePath) || "";
  for (let i = 0; i < list.length; i++) {
    const l = list[i];
    if (key && l.productKey === key) return l;
    if (exe && l.exePath && l.exePath.toLowerCase() === exe.toLowerCase()) return l;
  }
  return null;
}

function lockStatusText(l) {
  if (!l || !l.mode) return "—";
  if (l.mode === "shared_box") return "共用盒子";
  if (l.mode === "independent_missing_ini") return "缺独立 ini";
  if (l.learningVersionDetected) return "本次学习版";
  if (!l.serverConfigured) return "未设服务器";
  if (!l.newNetLockEnabled) return "未开网络锁";
  if (l.needRepair) return "需修复";
  return "正常";
}

function lockStatusLevel(l) {
  if (!l || !l.mode) return "";
  if (l.mode === "shared_box") return "ok";
  if (l.level) return l.level;
  if (l.needRepair || l.learningVersionDetected) return "bad";
  return "ok";
}

function fillChips(box, items) {
  box.textContent = "";
  box.className = "stat-chips";
  items.forEach((it) => {
    const el = document.createElement("span");
    el.className = "stat-chip" + (it.cls ? " " + it.cls : "");
    const k = document.createElement("span");
    k.className = "sk";
    k.textContent = it.k;
    const v = document.createElement("span");
    v.className = "sv";
    v.textContent = it.v;
    el.appendChild(k);
    el.appendChild(v);
    box.appendChild(el);
  });
}

function renderInstall(r, locks) {
  if (!r) return;
  if (locks) lastLocks = locks;
  const boxTxt = r.box && r.box.installed ? ("已装" + (r.box.version ? " " + r.box.version : "")) : "未安装";
  const cacheTxt = r.cacheReadable ? (r.cacheTimeText || "已读取") : (r.box && r.box.installed ? "不可读" : "未找到");
  const freshMap = { fresh: "新鲜", aging: "可能过期", stale: "历史缓存", unknown: "未知" };
  const fresh = freshMap[r.cacheFreshness] || r.cacheFreshness || "—";
  fillChips($("installSummary"), [
    { k: "盒子", v: boxTxt, cls: r.box && r.box.installed ? "ok" : "warn" },
    { k: "缓存", v: cacheTxt + " · " + fresh, cls: (r.cacheFreshness === "stale" || r.cacheFreshness === "aging") ? "warn" : "" },
    { k: "已装", v: String(r.installedCount || 0), cls: r.installedCount ? "ok" : "" },
    { k: "历史", v: String(r.staleCount || 0), cls: r.staleCount ? "warn" : "" },
    { k: "未识别", v: String(r.discoveredCount || 0) },
    { k: "离线", v: String(r.driveOfflineCount || 0), cls: r.driveOfflineCount ? "warn" : "" },
  ]);

  const worst = (r.box && r.box.installed)
    ? (r.cacheFreshness === "stale" || r.cacheFreshness === "aging" ? "warn" : "ok")
    : "warn";
  let pill = r.box && r.box.installed ? "盒子已安装" : "未找到盒子";
  if (r.installedCount) pill += " · 已装 " + r.installedCount;
  if (r.staleCount) pill += " · 历史 " + r.staleCount;
  setPill($("pillInstall"), worst, pill);

  let hint = "业务软件在下方。独立 jencli.ini 在本页修复；共用盒子请到「网络锁设置」。";
  if (r.cacheWarning) hint = r.cacheWarning;
  if (r.scanWarning) hint += (r.cacheWarning ? " " : "") + r.scanWarning;
  $("installHint").textContent = hint;

  const commons = $("installCommons");
  commons.textContent = "";
  (r.commons || []).forEach((c) => {
    const row = document.createElement("div");
    row.className = "common-chip " + (c.installed ? "ok" : "warn");
    const dot = document.createElement("span");
    dot.className = "dot";
    const main = document.createElement("div");
    main.className = "row-main";
    const title = document.createElement("div");
    title.className = "row-title";
    title.textContent = c.name + (c.version ? " " + c.version : "");
    const text = document.createElement("div");
    text.className = "row-text";
    text.textContent = c.installed ? (c.exePath || "已安装") : "未找到";
    text.title = c.exePath || "";
    main.appendChild(title);
    main.appendChild(text);
    const st = document.createElement("span");
    st.className = "row-state";
    st.textContent = c.installed ? "已安装" : "未找到";
    row.appendChild(dot);
    row.appendChild(main);
    row.appendChild(st);
    if (c.kind === "pmnet") {
      const b = document.createElement("button");
      b.className = "sm";
      b.textContent = "去设置";
      b.addEventListener("click", () => switchPage("pagePmNet"));
      row.appendChild(b);
    }
    commons.appendChild(row);
  });

  const body = $("installBody");
  body.textContent = "";
  const list = r.products || [];
  if (!list.length) {
    const tr = document.createElement("tr");
    const td = document.createElement("td");
    td.colSpan = 8;
    td.className = "empty";
    td.textContent = "没有业务软件记录。若刚打开品茗盒子，可再点「重新检测」。";
    tr.appendChild(td);
    body.appendChild(tr);
    return;
  }
  list.forEach((p, i) => {
    const tr = document.createElement("tr");
    const lock = lockByProduct(p);
    const cells = [
      { t: p.name || "—", tip: p.area ? (p.name + " · " + p.area) : (p.warning || "") },
      { t: p.effectiveVersion || p.fileVersion || p.cachedVersion || "—" },
      { t: p.exePath || "—", cls: "path", tip: p.exePath || "" },
      { t: INSTALL_STATUS[p.status] || p.status || "—", cls: "st-" + (INSTALL_LEVEL[p.status] || ""), tip: p.warning || "" },
      { t: INSTALL_VIS[p.pmBoxVisibility] || "—" },
      { t: lock ? (LOCK_MODE[lock.mode] || lock.mode) : "—", tip: lock && lock.diagnostic },
      { t: lockStatusText(lock), cls: "st-" + lockStatusLevel(lock), tip: lock && lock.diagnostic },
    ];
    cells.forEach((c) => {
      const td = document.createElement("td");
      td.textContent = c.t;
      if (c.cls) td.className = c.cls;
      if (c.tip) td.title = c.tip;
      tr.appendChild(td);
    });
    const act = document.createElement("td");
    act.className = "acts";
    const mk = (label, fn) => {
      const b = document.createElement("button");
      b.className = "sm";
      b.textContent = label;
      b.addEventListener("click", fn);
      act.appendChild(b);
    };
    mk("打开目录", () => installOpenDir(i));
    if (canLaunchStatus(p.status)) mk("启动", () => installLaunch(i));
    if (lock && lock.mode === "shared_box") {
      mk("去盒子设置", () => switchPage("pagePmNet"));
    } else if (lock && lock.needRepair && lock.mode === "independent") {
      mk("修锁", () => installRepairLock(i));
    } else if (lock && lock.mode === "independent_missing_ini") {
      mk("配置程序", () => installOpenLockTool(i));
    } else if (lock && lock.mode === "independent") {
      mk("配置程序", () => installOpenLockTool(i));
    }
    mk("重测", () => loadInstall());
    tr.appendChild(act);
    body.appendChild(tr);
  });
}

async function installOpenDir(i) {
  const p = lastInstall && lastInstall.products && lastInstall.products[i];
  if (!p) return;
  const msg = await backend().OpenInstallDir(p.exePath || p.installLocation || "");
  setStatus(msg);
  toast(msg);
}

async function installLaunch(i) {
  const p = lastInstall && lastInstall.products && lastInstall.products[i];
  if (!p || !canLaunchStatus(p.status)) {
    toast("路径失效的软件不能启动");
    return;
  }
  const msg = await backend().LaunchInstalled(p.exePath);
  setStatus(msg);
  toast(msg);
}

async function installOpenBox() {
  const msg = await backend().OpenPMBox();
  setStatus(msg);
  toast(msg, 5000);
}

async function installPick() {
  const msg = await backend().PickInstalledExe();
  setStatus(msg);
  toast(msg);
  if (msg && msg.indexOf("已取消") < 0) loadInstall();
}

async function installCancel() {
  const msg = await backend().CancelInstallScan();
  setStatus(msg);
}

async function installRepairLock(i) {
  const p = lastInstall && lastInstall.products && lastInstall.products[i];
  if (!p) return;
  try {
    const preview = await backend().ProductLockPreview(p.exePath);
    if (!preview) return;
    if (!window.confirm(preview)) return;
    setStatus("正在修复独立网络锁配置...");
    const msg = await backend().ProductLockRepair(p.exePath);
    setStatus(msg);
    toast(msg, 5000);
    const failed = !msg || msg.indexOf("失败") === 0;
    if (failed) {
      if (window.confirm((msg || "无法改 ini") + "\n\n是否下载官方配置程序到该软件目录并打开设置？")) {
        await installOpenLockTool(i);
      }
      return;
    }
    if (canLaunchStatus(p.status) && window.confirm("配置已处理。是否启动该软件并复查本次日志是否仍为学习版？")) {
      await installRecheckLock(i);
      return;
    }
    await loadInstall();
  } catch (e) {
    setStatus("修复失败: " + e);
    toast("修复失败: " + e);
    if (window.confirm("无法改 ini。是否下载官方配置程序到该软件目录并打开设置？")) {
      await installOpenLockTool(i);
    }
  }
}

async function installOpenLockTool(i) {
  const p = lastInstall && lastInstall.products && lastInstall.products[i];
  if (!p) return;
  setStatus("正在打开官方配置程序...");
  try {
    const msg = await backend().OpenLockConfigTool(p.exePath);
    setStatus(msg);
    toast(msg, 5000);
  } catch (e) {
    setStatus("打开配置程序失败: " + e);
    toast("打开配置程序失败: " + e);
  }
}

async function installRecheckLock(i) {
  const p = lastInstall && lastInstall.products && lastInstall.products[i];
  if (!p) return;
  setStatus("正在启动并复查本次日志...");
  try {
    const msg = await backend().LaunchAndRecheckLock(p.exePath);
    setStatus(msg);
    toast(msg, 6000);
    lastLocks = await backend().ProductLockReports() || [];
    renderInstall(lastInstall, lastLocks);
  } catch (e) {
    setStatus("复查失败: " + e);
    toast("复查失败: " + e);
  }
}

/* ---------------- 设置 ---------------- */

let config = {};

function fillSettings(cfg) {
  // 连接参数、面板地址只读展示；令牌是内置密钥，界面上不出现
  fillKv($("connKv"), [
    ["锁主机", cfg.hostIp],
    ["锁端口", cfg.lockPort],
    ["Agent 端口", cfg.agentPort],
  ]);
  fillKv($("panelKv"), [
    ["面板地址", cfg.apiBase],
    ["网络 ID", cfg.networkId],
  ]);
  if ($("host")) $("host").value = cfg.hostIp || "";
  if ($("lockPort")) $("lockPort").value = cfg.lockPort || "";
  if ($("agentPort")) $("agentPort").value = cfg.agentPort || "";
  $("setReadLock").value = cfg.readLockPath || "";
}

async function saveSettings() {
  config.readLockPath = $("setReadLock").value.trim();
  try {
    await backend().SaveConfig(config);
    toast("设置已保存");
    setStatus("设置已保存。");
  } catch (e) {
    setStatus("保存失败: " + e);
  }
}

/* ---------------- 更新 ---------------- */

async function checkUpdate(silent) {
  try {
    const r = await backend().CheckUpdate();
    if (!r) return;
    if (r.error) {
      if (!silent) $("updateStatus").textContent = "检查更新失败：" + r.error;
      return;
    }
    if (!r.available) {
      $("updateStatus").textContent = `当前 v${r.current} 已是最新版本（${r.channel === "setup" ? "安装版" : "绿色版"}）。`;
      if (!silent) toast("当前已是最新版本");
      return;
    }
    const text = `发现新版本 v${r.version}（当前 v${r.current}，${r.sizeMb.toFixed(1)} MB，发布于 ${r.publishedAt}）`;
    $("updateText").textContent = text;
    $("updateStatus").textContent = text;
    $("updateBanner").hidden = false;
    $("navDotUpdate").hidden = false;
  } catch (e) {
    if (!silent) $("updateStatus").textContent = "检查更新失败：" + e;
  }
}

async function doUpdate() {
  if (updating) return;
  updating = true;
  const btn = $("btnUpdate");
  btn.disabled = true;
  btn.textContent = "下载中...";
  try {
    // 成功时后端会自行重启程序，这里只处理失败返回
    const msg = await backend().DoUpdate();
    if (msg) {
      setStatus(msg);
      btn.disabled = false;
      btn.textContent = "立即更新";
      updating = false;
    } else {
      btn.textContent = "正在重启...";
    }
  } catch (e) {
    setStatus("更新失败: " + e);
    btn.disabled = false;
    btn.textContent = "立即更新";
    updating = false;
  }
}

/* ---------------- 初始化 ---------------- */

window.addEventListener("DOMContentLoaded", async () => {
  document.querySelectorAll(".nav-item").forEach((b) => {
    b.addEventListener("click", () => switchPage(b.dataset.page));
  });

  $("winMin").addEventListener("click", () => backend().WindowMinimise());
  $("winMax").addEventListener("click", () => backend().WindowToggleMaximise());
  $("winClose").addEventListener("click", () => backend().WindowClose());
  document.querySelector(".tb-drag").addEventListener("dblclick", () => backend().WindowToggleMaximise());
  $("btnLogin").addEventListener("click", () => {
    switchPage("pageConnect");
    $("assistLoginForm").hidden = false;
    $("assistEmail").focus();
  });

  $("btnGo").addEventListener("click", diagnose);
  const copyReport = async () => {
    const text = $("log").textContent;
    if (!text) { toast("还没有检测日志"); return; }
    const msg = await backend().CopyText(text);
    if (msg) { setStatus(msg); toast(msg); }
  };
  $("btnCopy").addEventListener("click", copyReport);
  $("btnCopy2").addEventListener("click", copyReport);
  $("chkAuto").addEventListener("change", (e) => {
    if (e.target.checked) autoTimer = setInterval(diagnose, 30000);
    else { clearInterval(autoTimer); autoTimer = null; }
  });

  $("btnZtRefresh").addEventListener("click", loadZt);
  $("btnZtInstall").addEventListener("click", ztInstall);
  $("btnZtPrivate").addEventListener("click", ztFixCategory);
  $("btnEnroll").addEventListener("click", enrollMember);
  $("enrollName").addEventListener("keydown", (e) => { if (e.key === "Enter") enrollMember(); });

  $("btnReadLock").addEventListener("click", async () => {
    const msg = await backend().RunReadLock();
    setStatus(msg);
    toast(msg, 6000);
    loadBox();
    try { fillSettings(await backend().GetConfig()); } catch (e) { /* 忽略 */ }
  });
  $("btnBoxInstall").addEventListener("click", boxInstall);
  $("btnPmNetRefresh").addEventListener("click", loadPmNet);
  $("btnPmNetRepair").addEventListener("click", pmNetRepair);
  $("btnInstallRefresh").addEventListener("click", loadInstall);
  $("btnInstallBox").addEventListener("click", installOpenBox);
  $("btnInstallPick").addEventListener("click", installPick);
  $("btnInstallCancel").addEventListener("click", installCancel);

  $("btnSaveSettings").addEventListener("click", saveSettings);
  $("btnClearReadLock").addEventListener("click", () => { $("setReadLock").value = ""; });

  $("btnCheckUpdate").addEventListener("click", () => checkUpdate(false));
  $("btnUpdate").addEventListener("click", doUpdate);
  $("btnUpdateLater").addEventListener("click", () => { $("updateBanner").hidden = true; });

  // 下载进度：自动更新、安装 ZeroTier、安装品茗盒子各自更新自己的按钮文案
  if (window.runtime && window.runtime.EventsOn) {
    window.runtime.EventsOn("update:progress", (p) => {
      if (p && p.total > 0) $("btnUpdate").textContent = `下载中 ${Math.floor((p.done / p.total) * 100)}%`;
    });
    window.runtime.EventsOn("zt:progress", (p) => {
      if (p && p.total > 0) $("btnZtInstall").textContent = `下载安装包 ${Math.floor((p.done / p.total) * 100)}%`;
    });
    window.runtime.EventsOn("box:progress", (p) => {
      if (!p || p.total <= 0) return;
      // 盒子安装包大、静默安装还要几分钟，下完就把文案切到安装阶段，别让人以为卡住
      const pct = Math.floor((p.done / p.total) * 100);
      $("btnBoxInstall").textContent = pct >= 100 ? "安装中，请确认管理员提示..." : `下载安装包 ${pct}%`;
    });
    window.runtime.EventsOn("lockcfg:progress", (p) => {
      if (p && p.total > 0) setStatus("下载配置程序 " + Math.floor((p.done / p.total) * 100) + "%");
    });
  }

  try {
    const ver = await backend().Version();
    $("appVer").textContent = "v" + ver;
    $("aboutVer").textContent = "版本 v" + ver;
    config = await backend().GetConfig();
    fillSettings(config);
    fillKv($("aboutKv"), [
      ["管理面板", config.apiBase],
      ["网络 ID", config.networkId],
      ["配置文件", "%APPDATA%\\PinmingRemoteAssist\\config.json"],
    ]);
  } catch (e) {
    setStatus("初始化失败: " + e);
    return;
  }

  diagnose();
  loadZt();
  loadBox();
  loadPmNet();
  setTimeout(() => checkUpdate(true), 3000);
});
