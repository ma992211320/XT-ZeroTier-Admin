// XT盒子前端：左侧导航切换首页 / 软件中心 / 个人中心。
// 数据来自 Go 端 Overview()（软件清单 + 本机安装）和 Profile()（账号、余额、服务到期），
// 按钮调 Install/Uninstall/Open，进度走 box:progress 事件。
"use strict";
const api = () => window.go.main.App;
const SITE = "https://zero.kj1001.top";
const $ = (id) => document.getElementById(id);

let state = { apps: [], loggedIn: false, offline: false, username: "", email: "" };
let profile = null;
let profileReadError = "", profileUpdatedAt = 0;
let view = "home";
let tab = "all";
let scope = "client"; // 软件中心分两页：client 用户端软件（通用 + 用户端）/ server 服务端软件（服务端 + 通用）
const progress = {}; // key -> {phase, done, total}
const running = {};  // key -> 前端发起、还没返回的操作

function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function ver(v) { return !v ? "" : /^cs/i.test(v) ? v : "v" + v; }
function iconUrl(a) { return a.icon ? (a.icon.charAt(0) === "/" ? SITE + a.icon : a.icon) : ""; }
function iconImg(a, cls) { const u = iconUrl(a); return u ? '<img class="' + (cls || "") + '" src="' + esc(u) + '" alt="">' : '<span class="ph ' + (cls || "") + '"></span>'; }

let toastTimer = 0;
function toast(msg) {
  const t = $("toast");
  t.textContent = msg;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 4200);
}

// ---------------------------------------------------------------------------
// 导航
// ---------------------------------------------------------------------------
function showView(v, t, s) {
  view = v;
  if (s) scope = s;
  if (t) setTab(t); else if (v === "store") renderStore();
  document.querySelectorAll(".nav button").forEach((b) => b.classList.toggle("on", b.dataset.view === v && (!b.dataset.scope || b.dataset.scope === scope)));
  ["home", "store", "me", "networks", "devices", "diagnostics", "settings", "mesh"].forEach((k) => { $("view-" + k).hidden = k !== v; });
  if (v === "mesh" && window.xtMountMesh) window.xtMountMesh();
  window.dispatchEvent(new Event("xt:view-change"));
  if (v === "me" && !state.loggedIn) setTimeout(() => $("email").focus(), 30);
}
window.xtShowAccount = () => showView("me");

function setTab(t) {
  tab = t;
  document.querySelectorAll(".tabs button").forEach((x) => x.classList.toggle("on", x.dataset.tab === t));
  renderStore();
}

const locationsForm = $("installLocationsForm");
const locationStatus = $("installLocationsStatus");
const downloadLocation = $("downloadLocation");
const installLocation = $("appInstallLocation");
let locationsLoaded = false;

function showLocationStatus(message, error = false) {
  locationStatus.textContent = message;
  locationStatus.classList.toggle("err", error);
  locationStatus.hidden = !message;
}

function setLocationControls(disabled) {
  for (const input of locationsForm.elements) input.disabled = disabled;
}

async function loadInstallLocations() {
  const dirs = await api().InstallLocations();
  downloadLocation.value = dirs.downloadDir;
  installLocation.value = dirs.installDir;
  locationsLoaded = true;
}

window.addEventListener("xt:view-change", async () => {
  if (view !== "settings" || locationsLoaded || downloadLocation.disabled) return;
  setLocationControls(true);
  try {
    await loadInstallLocations();
    showLocationStatus("");
  } catch (err) {
    showLocationStatus("读取目录失败：" + err, true);
  } finally {
    setLocationControls(false);
  }
});

async function browseInstallLocation(input) {
  setLocationControls(true);
  try {
    const path = await api().BrowseInstallLocation(input.value);
    if (path) input.value = path;
  } catch (err) {
    showLocationStatus("打开文件夹选择器失败：" + err, true);
  } finally {
    setLocationControls(false);
  }
}

async function saveInstallLocations(downloadDir, installDir) {
  if (downloadLocation.disabled) return;
  setLocationControls(true);
  try {
    await api().SaveInstallLocations(downloadDir, installDir);
    await loadInstallLocations();
    showLocationStatus("目录已保存");
  } catch (err) {
    showLocationStatus("保存目录失败：" + err, true);
  } finally {
    setLocationControls(false);
  }
}

$("browseDownloadLocation").addEventListener("click", () => browseInstallLocation(downloadLocation));
$("browseAppInstallLocation").addEventListener("click", () => browseInstallLocation(installLocation));
$("resetInstallLocations").addEventListener("click", () => saveInstallLocations("", ""));
locationsForm.addEventListener("submit", (event) => {
  event.preventDefault();
  saveInstallLocations(downloadLocation.value, installLocation.value);
});

// ---------------------------------------------------------------------------
// 数据
// ---------------------------------------------------------------------------
let refreshGeneration = 0;
async function refresh() {
  const generation = ++refreshGeneration;
  let o;
  try { o = await api().Overview(); } catch (e) { if(generation===refreshGeneration){profileReadError="读取失败，请重试";renderSide();renderMe();toast("读取失败："+e);} return; }
  if (generation !== refreshGeneration) return;
  const previousApps=state.apps;
  const catalogMissing = o.offline && !Array.isArray(o.apps);
  const sameAccount = state.loggedIn && o.loggedIn && (catalogMissing || state.email === (o.email || ""));
  if (!sameAccount) {profile = null;profileReadError="";profileUpdatedAt=0;}
  const apps = catalogMissing && sameAccount ? previousApps : (o.apps || []).filter(a =>
    (a.managementOnly && a.installed) || (!["purchase", "denied", "login"].includes(a.blocked) && !["buy", "login"].includes(a.action)));
  state = { apps, loggedIn: o.loggedIn, offline: o.offline,
    username: o.username || (sameAccount ? state.username : ""),
    email: o.email || (sameAccount ? state.email : "") };
  if(sameAccount)state.apps.forEach(a=>{const old=previousApps.find(x=>x.key===a.key);if(old&&a.installed){a.running=old.running;a.runningKnown=old.runningKnown;}});
  if(typeof refreshRunningApps==='function')refreshRunningApps();
  $("notice").hidden = !o.message;
  $("notice").textContent = o.message || "";
  render();
  setTimeout(askDupAll, 0);
  let accountFresh = false;
  if (o.loggedIn) {
    try {
      const result = await api().Profile();
      if (generation !== refreshGeneration) return;
      if (result?.error) {
        profileReadError = result.error;
        if (!profile) profile = result;
      } else {
        profile = result;
        profileReadError = "";
        profileUpdatedAt = Date.now();
        accountFresh = !!result;
        if (result?.user && catalogMissing) {
          state.username = result.user.username || "";
          state.email = result.user.email || "";
        }
      }
    } catch {
      if (generation !== refreshGeneration) return;
      profileReadError = "读取账户失败，请刷新重试";
      if (!profile) profile = {error: profileReadError};
    }
    if (!profile) { // 令牌刚失效
      if (state.loggedIn) { toast("登录状态已失效，请重新登录"); state.loggedIn = false; state.apps = []; profile=null;profileUpdatedAt=0; render(); return {catalog: false, account: false}; }
    }
    renderSide();
    renderMe();
    renderHome();
  }
  return {catalog: !o.offline, account: accountFresh};
}

function render() {
  renderSide();
  renderHome();
  renderStore();
  renderMe();
}

const inst = () => state.apps.filter((a) => a.installed);
const upd = () => state.apps.filter((a) => !a.managementOnly && a.installed && (a.action === "update" || a.action === "switch"));
function busyOf(a) { return running[a.key] || a.busy || ""; }
function find(key) { return state.apps.find((a) => a.key === key); }

function renderSide() {
  const name = state.username || state.email;
  const mb = profile && profile.membership;
  $("topName").textContent = state.loggedIn ? name || "已登录" : "未登录";
  $("topAvatar").textContent = state.loggedIn ? (name || "?").slice(0, 1).toUpperCase() : "?";
  $("topMember").textContent = state.loggedIn ? (mb ? mb.name + (profileReadError ? " · 待刷新" : "") : profile && profile.error ? "会员状态暂不可用" : "会员状态读取中") : "未登录";
  $("topMember").className = "tier-badge " + (mb ? mb.tier : "free");
  const hasServer = state.apps.some(a => !a.managementOnly && catOf(a) === "server");
  $("serverScope").hidden = !hasServer;
  if (scope === "server" && !hasServer) scope = "client";
  const n = upd().length;
  $("navBadge").hidden = !n;
  $("navBadge").textContent = n;
}

// ---------------------------------------------------------------------------
// 首页：问候、概况、待更新、已装软件一键打开、推荐安装
// ---------------------------------------------------------------------------
function homePreferences(){try{const p=JSON.parse(localStorage.getItem('xtbox-home:'+ (state.email||'guest'))||'{}');return {pins:Array.isArray(p.pins)?p.pins.filter(k=>typeof k==='string' && state.apps.some(a=>a.key===k&&a.installed&&a.canOpen&&!a.managementOnly&&a.key!=='zerotier'&&catOf(a)!=='server')).slice(0,4):[],recent:p.recent&&typeof p.recent==='object'?p.recent:{}};}catch(e){return {pins:[],recent:{}};}}
function saveHomePreferences(p){const sorted=Object.entries(p.recent).sort((a,b)=>b[1]-a[1]).slice(0,30);p.recent=Object.fromEntries(sorted);try{localStorage.setItem('xtbox-home:'+(state.email||'guest'),JSON.stringify(p));}catch(e){}}
function renderHome() {
  $("homeLogin").hidden = state.loggedIn;
  const installed = inst();
  const updates = upd();
  const runningApps=state.apps.filter(a=>!a.managementOnly&&a.installed&&a.runningKnown&&a.running);
  const unknown=installed.filter(a=>!a.managementOnly&&!a.runningKnown).length;
  $("homeAppStatus").textContent=(unknown===installed.filter(a=>!a.managementOnly).length&&unknown>0?'运行状态待确认':'运行中 '+runningApps.length+' 个')+' · 已安装 '+installed.length+' 个'+(unknown?' · '+unknown+' 个状态待确认':'');
  const preferred = ['client', 'printer', 'printer-paid-client', 'lockhelper', 'assist'];
  const prefs=homePreferences();
  const openable = installed.filter(a=>!a.managementOnly && a.canOpen && catOf(a)!=='server' && a.key!=='zerotier' && a.key!=='meshhelper').sort((a,b)=>{const rank=k=>preferred.includes(k)?preferred.indexOf(k):preferred.length;const pin=k=>prefs.pins.indexOf(k);const ap=pin(a.key),bp=pin(b.key);if(ap>=0||bp>=0)return(ap<0?999:ap)-(bp<0?999:bp);return(prefs.recent[b.key]||0)-(prefs.recent[a.key]||0)||rank(a.key)-rank(b.key);}).slice(0,4);
  $("launch").innerHTML = openable.length ? openable.map(a=>'<button class="home-shortcut" data-act="open" data-key="'+esc(a.key)+'">'+iconImg(a)+'<span><strong>'+esc(a.name)+'</strong><small>'+(a.runningKnown&&a.running?'<i class="app-running-dot" aria-hidden="true"></i>运行中':a.runningKnown?'未运行':'状态待确认')+(prefs.pins.includes(a.key)?' · 已固定':'')+'</small></span></button>').join('') : '<p class="empty-launch">暂无已安装的常用应用，<button class="link" data-goto="store">前往应用中心</button>。</p>';
  const labels=runningApps.slice().sort((a,b)=>a.name.localeCompare(b.name,'zh-CN'));
  $("homeArtLabels").innerHTML=labels.slice(0,6).map(a=>'<span><i class="app-running-dot" aria-hidden="true"></i>'+esc(a.name)+'</span>').join('')+(labels.length>6?'<span class="running-overflow">另 '+(labels.length-6)+' 个运行中</span>':'');

}

function busyLabel(busy, p, pct) {
 if(busy==="stop")return "正在请求应用退出…";
  if (busy === "queued") return "排队中，等别的软件装完…";
  if (busy === "uninstall") return "正在卸载，请在弹出的提示里点「是」…";
  if (busy === "install" || p.phase === "install") return "正在安装，请在弹出的提示里点「是」…";
  return pct >= 0 ? "正在下载 " + pct + "%" : "正在下载…";
}

// ---------------------------------------------------------------------------
// 软件中心
// ---------------------------------------------------------------------------
function renderStore() {
  const installed = inst();
  const updates = upd();
  $("cntInstalled").textContent = installed.length || "";
  $("cntUpdate").textContent = updates.length || "";
  $("updateAll").hidden = state.offline || updates.filter((a) => a.action === "update").length < 2;
  $("guestHint").hidden = state.loggedIn || state.offline;
  $("storeTitle").textContent = scope === "server" ? "服务端软件" : "用户端软件";
  $("serverWarn").hidden = scope !== "server";
  const inScope = (a) => catOf(a) === scope;
  const q = $("appSearch").value.trim().toLowerCase();
  const source = state.apps.filter(a => (a.key !== "meshhelper" || a.installed || a.portable) && ((a.managementOnly && a.installed && tab === "installed") || (!a.managementOnly && inScope(a))) && (!q || (a.name + a.summary).toLowerCase().includes(q)));
  const installedInScope = source.filter(a => a.installed), updatesInScope = source.filter(a => a.installed && (a.action === "update" || a.action === "switch"));
  $("cntInstalled").textContent = installedInScope.length || "";
  $("cntUpdate").textContent = updatesInScope.length || "";
  $("updateAll").hidden = state.offline || updatesInScope.filter(a=>a.action === "update").length < 2;
  $("storeTitle").textContent = "应用中心";
  document.querySelectorAll(".scope-tabs [data-scope]").forEach(b=>b.classList.toggle("on",b.dataset.scope===scope));
  const list = tab === "installed" ? installedInScope : tab === "update" ? updatesInScope : source;
  if (!list.length) {
    $("grid").innerHTML = '<p class="empty">' + (tab === "update" ? "已安装的软件都是最新版" : tab === "installed" ? "本机还没有通过盒子能识别的软件" : "暂无软件") + "</p>";
    return;
  }
  // 按分类分组：服务端页先列服务端，用户端页先列通用
  const groups = scope === "server" ? [GROUPS.server, GROUPS.common, GROUPS.client] : [GROUPS.common, GROUPS.client, GROUPS.server];
  $("grid").innerHTML = groups.map((g) => {
    const items = list.filter((a) => catOf(a) === g[0]);
    if (!items.length) return "";
    return '<div class="grp"><b>' + esc(g[1]) + "</b><span>" + esc(g[2]) + "</span></div>" + items.map(card).join("");
  }).join("");
}

const GROUPS = {
  common: ["common", "通用工具", "每台电脑都要装的基础软件，或者两边都用同一个程序"],
  server: ["server", "服务端 · 只装在专机上", "装在一直开着的电脑上：存文件的专机、接打印机的电脑"],
  client: ["client", "用户端 · 自己电脑装", "装在每个人自己用的电脑上"],
};
// 网站没给分类的（旧数据）归到用户端
function catOf(a) { return GROUPS[a.category] ? a.category : "client"; }

function card(a) {
  if (a.key === "meshhelper") return '<div class="app" data-key="meshhelper"><div class="head">'+iconImg(a,"ico")+'<div class="title"><div class="name">'+esc(a.name)+'</div><div class="ver">已安装 '+esc(ver(a.current)||"（版本未知）")+'</div></div></div><div class="sum">Windows 组网已内置在左侧「组网」。这是以前单独安装的副本，可以卸载，避免和盒子里的后台同时改路由。</div><div class="acts"><button data-act="uninstall" data-key="meshhelper"'+(busyOf(a)?' disabled':'')+'>卸载旧版</button></div></div>';
  if(a.managementOnly) return '<article class="app"><div class="head">'+iconImg(a,'ico')+'<div class="title"><h3>'+esc(a.name)+'</h3><p class="ver">已安装 '+esc(ver(a.current))+'</p></div></div><span class="pill warn">权益不可用 · 仅本机管理</span><p class="muted">可卸载已安装的副本，恢复权益后才能通过盒子打开、安装或更新。</p><div class="acts"><button data-act="uninstall" data-key="'+esc(a.key)+'"'+(busyOf(a)?' disabled':'')+'>卸载</button></div></article>';
  const busy = busyOf(a);
  let verLine;
  if (a.installed) {
    verLine = "已安装 " + esc(ver(a.current) || "（版本未知）");
    if (a.action === "update" || a.action === "switch" || ((a.action === "login" || a.action === "buy") && a.latest)) verLine += ' · 最新 <span class="new">' + esc(ver(a.latest)) + "</span>";
  } else {
    verLine = a.latest ? "最新 " + esc(ver(a.latest)) + (a.sizeMb ? " · " + a.sizeMb.toFixed(1) + " MB" : "") : "暂无安装包";
  }
  const pills = [];
  if(a.installed&&a.runningKnown&&a.running)pills.push('<span class="pill ok"><i class="app-running-dot" aria-hidden="true"></i>运行中</span>');
  if (a.installed && a.action === "none") pills.push('<span class="pill ok">已是最新</span>');
  if (a.action === "update") pills.push('<span class="pill blue">有新版本</span>');
  if (a.action === "login") pills.push('<span class="pill warn">登录后可' + (a.installed ? "更新" : "安装") + "</span>");
  if (a.action === "buy") pills.push('<span class="pill warn">' + (a.needTier ? (a.needTier === "ultra" ? "Ultra" : "Pro") + " 会员或单独购买后可" : "购买后可") + (a.installed ? "更新" : "安装") + "</span>");
  if (a.channel === "beta") pills.push('<span class="pill warn">测试版</span>');
  if (a.dup) pills.push('<span class="pill warn">装了两个版本</span>');
  if (a.portable) pills.push('<span class="pill warn">绿色版开机自启</span>');
  if (a.sso) pills.push('<span class="pill">自动登录</span>');
  if (a.osNote) pills.push('<span class="pill">' + esc(a.osNote) + "</span>");
  let seg = "";
  if (a.hasBeta && a.hasStable) {
    const dis = busy ? " disabled" : "";
    seg = '<span class="seg"><button data-ch="stable" data-key="' + esc(a.key) + '" class="' + (a.channel === "stable" ? "on" : "") + '"' + dis + '>正式版</button><button data-ch="beta" data-key="' + esc(a.key) + '" class="' + (a.channel === "beta" ? "on" : "") + '"' + dis + ">测试版</button></span>";
  }
  let acts = "";
  if (busy) {
    const p = progress[a.key] || {};
    const pct = p.phase === "download" && p.total > 0 ? Math.floor((p.done * 100) / p.total) : -1;
    acts = '<div class="progress" style="flex:1"><div class="bar' + (pct >= 0 ? "" : " indet") + '"><i style="width:' + (pct >= 0 ? pct : 35) + '%"></i></div><span>' + esc(busyLabel(busy, p, pct)) + "</span></div>";
  } else {
    const k = esc(a.key);
    const main = {
      install: ["primary", "install", "安装"],
      update: ["primary", "install", "更新"],
      switch: ["primary", "install", a.channel === "beta" ? "换成测试版" : "换成正式版"],
      login: ["primary", "login", "登录后" + (a.installed ? "更新" : "安装")],
      buy: ["primary", "buy", a.needTier ? "需要 " + (a.needTier === "ultra" ? "Ultra" : "Pro") + " 会员" : "去购买"],
    }[a.action];
    const off = state.offline && a.action !== "none" ? " disabled" : "";
    if (main) acts += '<button class="' + main[0] + '" data-act="' + main[1] + '" data-key="' + k + '"' + off + ">" + main[2] + "</button>";
    if (a.installed && a.canOpen) acts += '<button data-act="open" data-key="' + k + '">打开</button>';
    if(a.installed&&a.runningKnown&&a.running&&a.key!=="zerotier")acts+='<button data-act="stop" data-key="'+k+'">停止运行</button>';
    if (a.dup) acts += '<button data-act="dedup" data-key="' + k + '">删除旧版</button>';
    if (a.portable) acts += '<button data-act="deportable" data-key="' + k + '">删除绿色版</button>';
    acts += '<span class="spacer"></span>';
    if (a.installed || (a.history && a.history.length)) acts += '<span class="menu"><button class="more" data-act="menu" data-key="' + k + '" title="更多">···</button></span>';
  }
  return '<div class="app" data-key="' + esc(a.key) + '">' +
    '<div class="head">' + iconImg(a, "ico") +
    '<div class="title"><div class="name">' + esc(a.name) + '</div><div class="ver">' + verLine + "</div></div>" +
    (a.key === "client" ? '<button type="button" class="sm projects-manual-button" data-projects-manual' +
      (isProjectsManualAvailable() ? "" : " hidden") + '>使用手册</button>' : "") + "</div>" +
    '<div class="sum">' + esc(a.summary) + "</div>" +
    '<div class="meta">' + pills.join("") + seg + "</div>" +
    '<div class="acts">' + acts + "</div></div>";
}

// ---------------------------------------------------------------------------
// 个人中心
// ---------------------------------------------------------------------------
function renderMe() {
  $("profileRefreshNotice").hidden = !profileReadError;
  $("profileRefreshNotice").textContent = profileReadError
    ? (profile?.user ? "显示上次读取的数据：" : "账户资料暂未读取：") + profileReadError
    : "";
  if (typeof renderDevices === "function") renderDevices();
  $("meLogin").hidden = state.loggedIn;
  $("meBox").hidden = !state.loggedIn;
  $("logoutBtn").hidden = !state.loggedIn;
  if (!state.loggedIn) return;
  const u = (profile && profile.user) || { username: state.username, email: state.email };
  const name = u.username || u.email || "";
  $("meAvatar").textContent = name.slice(0, 1).toUpperCase();
  $("meName").textContent = name;
  const sub = [u.email];
  if (u.account_type === "company") sub.push(u.company_name ? "企业账号 · " + u.company_name : "企业账号");
  if (u.role === "admin") sub.push("管理员");
  else if (u.role === "subadmin") sub.push("子管理员");
  $("meSub").textContent = sub.filter(Boolean).join(" · ");
  $("meBalance").textContent = u.balance != null ? "¥" + u.balance : "—";
  renderMember();
  const list = (profile && profile.services) || [];
  if (profile && profile.error) {
    $("svcList").innerHTML = '<p class="muted">' + esc(profile.error) + "</p>";
  } else if (!profile) {
    $("svcList").innerHTML = '<p class="muted">正在读取…</p>';
  } else {
    $("svcList").innerHTML = list.map((s) => {
      const exp = s.expires_at ? "到期 " + String(s.expires_at).slice(0, 10) : "";
      const cls = s.ok ? "ok" : s.status === "未购买" ? "" : "bad";
      return '<div class="svc-item"><div class="top"><b>' + esc(s.name) + '</b><span class="pill ' + cls + '">' + esc(s.ok ? "有效" : s.status === "未购买" ? "未购买" : "不可用") + "</span></div>" +
        "<small>" + esc(s.status) + (exp ? " · " + esc(exp) : "") + "</small>" + (s.quota_bytes != null ? '<div class="usage-detail">' + (s.unlimited ? "不限流量" : "剩余 " + ((s.remaining_bytes || 0) / 1073741824).toFixed(2) + " GB") + "</div>" : "") +
        '<button class="sm" data-web="' + esc(s.path) + '">' + (s.ok ? "续费 / 管理" : "去购买") + "</button></div>";
    }).join("") || '<p class="muted">暂无服务。</p>';
  }
}

// ---------------------------------------------------------------------------
// 会员：等级、到期、权益；升级对话框；不能下载的软件点了只提示不下载
// ---------------------------------------------------------------------------
function tierBadge(mb) {
  const t = mb.tier || "free";
  return '<span class="tier-badge ' + esc(t) + '">' + esc(t === "admin" ? "管理员" : t === "free" ? "免费" : mb.name) + "</span>";
}

function renderMember() {
  const mb = profile && profile.membership;
  $("memberPanel").hidden = !mb;
  if (!mb) return;
  let now = tierBadge(mb) + " <b>" + esc(mb.name) + "</b>";
  if (mb.active) now += '<span class="muted">有效期至 ' + esc(String(mb.expires_at).slice(0, 16)) + "，还剩 " + mb.days_left + " 天</span>";
  else if (mb.tier === "admin") now += '<span class="muted">管理员不受会员限制</span>';
  else if (mb.expired_at) now += '<span class="muted">会员已于 ' + esc(String(mb.expired_at).slice(0, 10)) + " 到期</span>";
  else now += '<span class="muted">开通 Pro / Ultra 可下载更多软件，并赠送网络、网络锁时长和出口流量</span>';
  $("memberNow").innerHTML = now;
  const b = mb.benefits;
  $("memberPerks").innerHTML = b ? "<div><b>赠送网络</b>" + esc(b.network) + "</div><div><b>网络锁</b>" + esc(b.lock) + "</div><div><b>出口流量</b>" + esc(b.exit) + "</div>" : "";
  $("memberPerks").hidden = !b;
  const can = mb.can_buy && (mb.tiers || []).some((t) => t.open && t.action);
  $("memberUpBtn").hidden = !can;
  $("memberUpBtn").textContent = !mb.active ? "开通会员" : mb.tier === "ultra" ? "续费会员" : "升级 / 续费";
}

function openMemberDlg(need) {
  if (!state.loggedIn) { showView("me"); toast("请先登录，再开通会员"); return; }
  const mb = profile && profile.membership;
  if (!mb) { toast("正在读取会员信息，请稍后再试"); return; }
  $("memberDlgSub").textContent = mb.active
    ? "当前 " + mb.name + "，有效期至 " + String(mb.expires_at).slice(0, 10) + "。续费顺延；Pro 升级 Ultra 时剩余天数按月费比例折算。"
    : "当前是免费用户。" + (need ? "这个软件需要 " + (need === "ultra" ? "Ultra" : "Pro") + " 会员。" : "");
  const actName = { "new": "开通", renew: "续费", upgrade: "升级" };
  $("memberTiers").innerHTML = (mb.tiers || []).map((t) => {
    let buys = "";
    if (!t.open) buys = '<span class="muted small">暂未开放</span>';
    else if (!t.action) buys = '<span class="muted small">当前等级更高，无需购买</span>';
    else {
      if (t.month_price) buys += '<button class="primary sm" data-buy-tier="' + esc(t.tier) + '" data-period="month" data-price="' + esc(t.month_price) + '">' + actName[t.action] + " 1 个月 ¥" + esc(t.month_price) + "</button>";
      if (t.year_price) buys += '<button class="sm" data-buy-tier="' + esc(t.tier) + '" data-period="year" data-price="' + esc(t.year_price) + '">' + actName[t.action] + " 1 年 ¥" + esc(t.year_price) + "</button>";
    }
    const cur = mb.active && mb.tier === t.tier;
    return '<div class="tier' + (cur || need === t.tier ? " cur" : "") + '"><h3>' + esc(t.name) + (cur ? '<span class="pill blue">当前</span>' : need === t.tier ? '<span class="pill warn">需要</span>' : "") + "</h3>" +
      '<div class="price">' + (t.month_price ? "<b>¥" + esc(t.month_price) + "</b> / 月" : "") + (t.year_price ? '<span class="muted"> · ¥' + esc(t.year_price) + " / 年</span>" : "") + "</div>" +
      "<ul>" + (t.perks || []).map((p) => "<li>" + esc(p) + "</li>").join("") + "</ul>" +
      '<div class="buys">' + buys + "</div></div>";
  }).join("");
  $("memberDlg").hidden = false;
}

let membershipBuying = false;
async function buyMember(tier, period, price) {
  if (membershipBuying) return;
  membershipBuying = true;
  try {
  const name = tier === "ultra" ? "Ultra" : "Pro";
  const bal = profile && profile.user ? profile.user.balance : "";
  if (!(await confirmBox("确认购买", name + " 会员 " + (period === "year" ? "1 年" : "1 个月") + "，从余额扣 ¥" + price + (bal ? "（当前余额 ¥" + bal + "）" : "") + "。", "确认支付", "取消"))) return;
  let err = "";
  try { err = await api().BuyMembership(tier, period); } catch (e) { err = String(e); }
  if (err) { toast(err); return; }
  $("memberDlg").hidden = true;
  toast(name + " 会员已生效");
  await refresh();
  } finally { membershipBuying = false; }
}

let blockApp = null;
function showBlock(a) {
  if (!a) return;
  blockApp = a;
  $("blockTitle").textContent = "暂时不能下载 " + a.name;
  $("blockText").textContent = a.blockText || "需要购买后才能下载。";
  $("blockMember").hidden = !a.needTier;
  $("blockMember").textContent = "开通 " + (a.needTier === "ultra" ? "Ultra" : "Pro") + " 会员";
  $("blockBuy").hidden = !a.buyPath;
  $("blockDlg").hidden = false;
}
$("blockClose").onclick = () => { $("blockDlg").hidden = true; };
$("blockMember").onclick = () => { $("blockDlg").hidden = true; openMemberDlg(blockApp && blockApp.needTier); };
$("blockBuy").onclick = () => {
  $("blockDlg").hidden = true;
  if (!blockApp) return;
  api().OpenWeb(blockApp.buyPath || "/user/platform-mall");
  toast("已在浏览器打开购买页，买好后回来点「刷新」再安装" + blockApp.name);
};
$("memberDlgClose").onclick = () => { $("memberDlg").hidden = true; };
$("memberTiers").addEventListener("click", (ev) => {
  const b = ev.target.closest("[data-buy-tier]");
  if (b) buyMember(b.dataset.buyTier, b.dataset.period, b.dataset.price);
});
$("appSearch").addEventListener("input",renderStore);
document.addEventListener("click",ev=>{const b=ev.target.closest(".scope-tabs [data-scope]");if(b){scope=b.dataset.scope;setTab("all");}});
document.addEventListener("click", (ev) => {
  if (ev.target.closest("[data-member]")) openMemberDlg("");
});

// ---------------------------------------------------------------------------
// 操作
// ---------------------------------------------------------------------------
// 历史版本：网站下载目录里还留着的旧版（每个软件只留最近几版）
function showHistory(a) {
  if (!a) return;
  const list = a.history || [];
  $("histTitle").textContent = a.name + " · 历史版本";
  $("histHint").textContent = list.length
    ? "网站只保留最近几个版本，更早的已经不能下载。装旧版会覆盖本机现在的版本；软件自己的自动更新之后可能会再升回新版。" +
      (a.channel === "beta" ? "这里列的是测试版。" : "")
    : "这个软件现在只有最新版，没有可以下载的历史版本。";
  const off = state.offline || !!busyOf(a);
  $("histRows").innerHTML = list.map((h) => {
    let btn;
    if (h.current) btn = '<span class="pill ok">本机正在用</span>';
    else if (!h.canGet) btn = '<span class="pill warn">' + (a.action === "buy" ? "购买后可装" : "登录后可装") + "</span>";
    else btn = '<button class="sm" data-act="histInstall" data-key="' + esc(a.key) + '" data-ver="' + esc(h.version) + '"' + (off ? " disabled" : "") + ">安装这个版本</button>";
    return '<div class="hist-row"><span class="v">' + esc(ver(h.version)) + '</span><span class="m">' + esc(h.publishedAt || "") +
      (h.sizeMb ? " · " + h.sizeMb.toFixed(1) + " MB" : "") + "</span>" + btn + "</div>";
  }).join("");
  $("histDlg").hidden = false;
}
$("histClose").addEventListener("click", () => { $("histDlg").hidden = true; });

async function installVersion(key, version) {
  const a = find(key);
  if (!a || a.managementOnly || running[key]) return;
  if (a.installed && a.current && !(await confirmBox("退回 " + ver(version) + "？", a.name + " 现在是 " + ver(a.current) + "，装 " + ver(version) + " 会覆盖它。", "安装 " + ver(version), "取消"))) return;
  if (!a.installed && catOf(a) === "server" && !(await confirmBox("这台电脑是专机吗？", "「" + a.name + "」是服务端，只装在一直开着、存放项目文件或接着打印机的那台电脑上。员工自己用的电脑不要装。", "是专机，继续安装", "取消"))) return;
  $("histDlg").hidden = true;
  running[key] = "download";
  progress[key] = { phase: "download", done: 0, total: 0 };
  render();
  let err = "";
  try { err = await api().InstallVersion(key, version); } catch (e) { err = String(e); }
  delete running[key];
  delete progress[key];
  toast(err || a.name + " 已安装 " + ver(version));
  await refresh();
}

async function doInstall(key) {
  const a = find(key);
  if (!a || a.managementOnly || running[key]) return;
  // 服务端第一次装到这台电脑上，先确认是专机
  if (catOf(a) === "server" && !a.installed) {
    const ok = await confirmBox("这台电脑是专机吗？", "「" + a.name + "」是服务端，只装在一直开着、存放项目文件或接着打印机的那台电脑上。员工自己用的电脑不要装，请改装对应的用户端。", "是专机，继续安装", "取消");
    if (!ok) return;
  }
  running[key] = "download";
  progress[key] = { phase: "download", done: 0, total: 0 };
  render();
  let err = "";
  try { err = await api().Install(key); } catch (e) { err = String(e); }
  delete running[key];
  delete progress[key];
  toast(err || a.name + " 已" + (a.action === "update" ? "更新到 " + ver(a.latest) : "安装好"));
  await refresh();
}

async function doUninstall(key) {
  const a = find(key);
  if (!a) return;
  const ok = await confirmBox("卸载 " + a.name + "？", a.channel === "beta" ? "将卸载本机的测试版。" : "卸载后可随时在盒子里重新安装，软件里的设置一般会保留。");
  if (!ok) return;
  running[key] = "uninstall";
  render();
  let err = "";
  try { err = await api().Uninstall(key); } catch (e) { err = String(e); }
  delete running[key];
  toast(err || a.name + " 已卸载");
  await refresh();
}

// 正式版和测试版都装着：问要不要卸载旧的那份。auto=刷新后自动问（选过「保留」的组合、本次已问过的不再问）
const dupAsked = {};
const chName = (ch) => (ch === "beta" ? "测试版" : "正式版");
async function askDup(a, auto) {
  const d = a && a.dup;
  if (!d || busyOf(a) || (auto && (d.kept || dupAsked[a.key] === d.sig))) return;
  dupAsked[a.key] = d.sig;
  let text = "本机同时装了" + a.name + "的" + chName(d.newChannel) + " " + ver(d.newVersion) + " 和" + chName(d.oldChannel) + " " + ver(d.oldVersion) +
    "。是否卸载旧版本（" + chName(d.oldChannel) + " " + ver(d.oldVersion) + "）？会弹一次管理员确认。";
  if (a.key === "assist" && d.oldChannel === "beta") text += "\n\n测试版卸载时会一并移除远程协助后台服务。远程协助已不在 XT盒子里，需要时请安装单独的远程修复助手。";
  const ok = await confirmBox("删除旧版本？", text, "卸载旧版本", "保留两个");
  if (!ok) { await api().KeepBoth(a.key, d.sig); await refresh(); return; }
  running[a.key] = "uninstall";
  render();
  let err = "";
  try { err = await api().RemoveOld(a.key); } catch (e) { err = String(e); }
  delete running[a.key];
  toast(err || "已卸载" + a.name + "的" + chName(d.oldChannel) + " " + ver(d.oldVersion));
  await refresh();
}
// 装了安装版，开机自启却是绿色版：问要不要删绿色版、自启改成安装版
const portableAsked = {};
async function askPortable(a, auto) {
  const p = a && a.portable;
  if (!p || busyOf(a) || (auto && (p.kept || portableAsked[a.key] === p.sig))) return;
  portableAsked[a.key] = p.sig;
  const text = "本机已装" + a.name + "安装版 " + ver(a.current) + "，开机自启却是绿色版：\n" + p.exe +
    "\n\n删除绿色版后，开机会自动启动安装版；绿色版正在运行会先关闭，再打开安装版。";
  const ok = await confirmBox("删除绿色版？", text, "删除绿色版", "保留");
  if (!ok) { await api().KeepPortable(a.key, p.sig); await refresh(); return; }
  running[a.key] = "uninstall";
  render();
  let err = "";
  try { err = await api().RemovePortable(a.key); } catch (e) { err = String(e); }
  delete running[a.key];
  toast(err || "已删除绿色版，开机自启改为安装版");
  await refresh();
}

// 刷新后自动问一个：两个版本优先，其次绿色版自启
async function askDupAll() {
  for (const a of state.apps) {
    if (a.dup && !a.dup.kept && dupAsked[a.key] !== a.dup.sig) { await askDup(a, true); return; }
  }
  for (const a of state.apps) {
    if (a.portable && !a.portable.kept && portableAsked[a.key] !== a.portable.sig) { await askPortable(a, true); return; }
  }
}

async function updateAll() {
  for (const a of state.apps.filter((x) => x.installed && x.action === "update" && (view !== "store" || catOf(x) === scope))) {
    await doInstall(a.key);
  }
}

function confirmBox(title, text, okText, noText) {
  return new Promise((resolve) => {
    $("confirmTitle").textContent = title;
    $("confirmText").textContent = text;
    $("confirmOk").textContent = okText || "确定";
    $("confirmNo").textContent = noText || "取消";
    $("confirmDlg").hidden = false;
    const done = (v) => { $("confirmDlg").hidden = true; $("confirmOk").onclick = $("confirmNo").onclick = null; resolve(v); };
    $("confirmOk").onclick = () => done(true);
    $("confirmNo").onclick = () => done(false);
  });
}

function isProjectsManualAvailable() {
  return typeof projectsManualAvailable === "function" && projectsManualAvailable();
}

const projectsManualDialog = $("projectsManualDialog");
const projectsManualFrame = $("projectsManualFrame");

window.addEventListener("xt:network-change", () => {
  const available = isProjectsManualAvailable();
  const button = document.querySelector("[data-projects-manual]");
  if (button) button.hidden = !available;
  if (!available && projectsManualDialog.open) projectsManualDialog.close();
});
projectsManualDialog.addEventListener("close", () => {
  if (!projectsManualDialog.open) projectsManualFrame.removeAttribute("src");
});

function closeMenus() { document.querySelectorAll(".menu .pop").forEach((p) => p.remove()); }

// 全局点击：导航、跳页、网页链接、软件按钮
document.addEventListener("click", async (ev) => {
  const b = ev.target.closest("button");
  if (!ev.target.closest(".menu")) closeMenus();
  if (!b) return;
  if (b.hasAttribute("data-projects-manual")) {
    if (!isProjectsManualAvailable() || projectsManualDialog.open) return;
    projectsManualDialog.showModal();
    projectsManualFrame.src = "/projects-manual.html";
    return;
  }
  if (b.dataset.view) { showView(b.dataset.view, null, b.dataset.scope); return; }
  if (b.dataset.goto) { showView(b.dataset.goto, b.dataset.tab, b.dataset.scope || (b.dataset.goto === "store" ? "client" : "")); return; }
  if (b.dataset.tab && b.closest(".tabs")) { setTab(b.dataset.tab); return; }
  if (b.dataset.web) {
    b.disabled = true;
    try { await api().OpenWeb(b.dataset.web); }
    catch { toast("无法打开浏览器，请重试"); }
    finally { b.disabled = false; }
    return;
  }
  if (b.hasAttribute("data-refresh")) {
    if (b.disabled) return;
    const accountPage = view === "me";
    b.disabled = true;
    try {
      if (view === "store") refreshNetwork();
      const result = await refresh();
      if (result) {
        if (accountPage && state.loggedIn) {
          toast(result.account ? "会员权益已刷新" : "会员权益刷新失败，请重试或在网站查看");
        } else {
          toast(result.catalog ? "应用清单已刷新" : "应用清单刷新失败，暂用上次的清单");
        }
      }
    } finally { b.disabled = false; }
    return;
  }
  if (b.hasAttribute("data-login")) { showView("me"); return; }
  const key = b.dataset.key;
  if (b.dataset.ch) {
    await api().SetChannel(key, b.dataset.ch);
    await refresh();
    return;
  }
  switch (b.dataset.act) {
    case "install": doInstall(key); break;
    case "login": showView("me"); break;
    case "buy": showBlock(find(key)); break;
    case "stop": stopAppFromBox(key);break;
    case "open": {
      const a=find(key);if(!a||a.managementOnly)return;
      const openingAccount=state.email;const err = await api().Open(key);
      if (err) toast(err);else if(openingAccount===state.email){setTimeout(()=>{if(typeof refreshRunningApps==='function')refreshRunningApps();},800);const p=homePreferences();p.recent[key]=Date.now();saveHomePreferences(p);renderHome();}
      break;
    }
    case "pin": {const a=find(key);if(!a||!a.installed||!a.canOpen||a.managementOnly||a.key==='zerotier'||catOf(a)==='server')return;const p=homePreferences();if(p.pins.includes(key))p.pins=p.pins.filter(k=>k!==key);else{if(p.pins.length>=4){toast('最多固定四个应用，请先取消一个');return;}p.pins.push(key);}saveHomePreferences(p);closeMenus();renderHome();break;}
    case "menu": {
      ev.stopPropagation();
      const had = b.parentElement.querySelector(".pop");
      closeMenus();
      if (had) return;
      const pop = document.createElement("div");
      pop.className = "pop";
      const ma = find(key);
      pop.innerHTML = (ma && ma.installed && ma.canOpen && !ma.managementOnly && ma.key!=='zerotier' && catOf(ma)!=='server' ? '<button data-act="pin" data-key="'+esc(key)+'">'+(homePreferences().pins.includes(key)?'取消首页固定':'固定到首页')+'</button>' : '') + (ma && ma.installed ? '<button class="bad" data-act="uninstall" data-key="' + esc(key) + '">卸载</button><button data-act="reinstall" data-key="' + esc(key) + '">重新安装</button>' : "") +
        '<button data-act="history" data-key="' + esc(key) + '">历史版本</button>';
      b.parentElement.appendChild(pop);
      return;
    }
    case "uninstall": closeMenus(); doUninstall(key); break;
    case "dedup": askDup(find(key), false); break;
    case "deportable": askPortable(find(key), false); break;
    case "reinstall": closeMenus(); doInstall(key); break;
    case "history": closeMenus(); showHistory(find(key)); break;
    case "histInstall": installVersion(key, b.dataset.ver); break;
  }
});

$("homeLogin").addEventListener("click", () => showView("me"));
$("updateAll").addEventListener("click", async () => { $("updateAll").disabled = true; await updateAll(); $("updateAll").disabled = false; });

// 登录 / 退出
$("registerBtn").addEventListener("click", () => api().OpenWeb("register"));
$("loginForm").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  $("loginBtn").disabled = true;
  $("loginErr").hidden = true;
  let err = "";
  try { err = await api().Login($("email").value, $("password").value); } catch(e) { err = "登录失败，请重试：" + e; }
  $("loginBtn").disabled = false;
  if (err) { $("loginErr").textContent = err; $("loginErr").hidden = false; return; }
  $("password").value = "";
  state.loggedIn = false;
  profile = null;
  toast("已登录");
  await refresh();
  showView("home");
});
$("logoutBtn").addEventListener("click", async () => {
  const ok = await confirmBox("退出盒子登录？", "退出后，盒子及内置组网将退出登录。已登录的独立软件不受影响。");
  if (!ok) return;
  ++refreshGeneration;
  profile = null;profileReadError="";profileUpdatedAt=0;
  await api().Logout();
  refresh();
});

// 进度：下载中频繁触发，合并到下一帧再重画
let paintQueued = false;
if (window.runtime && window.runtime.EventsOn) {
  window.runtime.EventsOn("box:progress", (p) => {
    if (!p || !p.key) return;
    progress[p.key] = p;
    if (running[p.key]) running[p.key] = p.phase;
    if (paintQueued) return;
    paintQueued = true;
    requestAnimationFrame(() => { paintQueued = false; renderHome(); renderStore(); });
  });
  window.runtime.EventsOn("update:progress", (p) => {
    if (p && p.total > 0) $("updatePct").textContent = Math.floor((p.done * 100) / p.total) + "%";
  });
}

// 盒子自己的更新
const boxUpdateChannel = api().UpdateChannel();

function boxVersionLabel(version, channel) {
  return (channel === "beta" ? "cs-v" : "v") + version;
}

async function checkSelf(manual) {
  const [u, channel] = await Promise.all([api().CheckUpdate(), boxUpdateChannel]);
  if (u.available) {
    $("updateText").textContent = "XT盒子有新版本 " + boxVersionLabel(u.version, channel) + "（" + u.sizeMb.toFixed(1) + " MB），当前 " + boxVersionLabel(u.current, channel);
    $("updateBar").hidden = false;
  } else if (manual) {
    toast(u.error ? "检查更新失败：" + u.error : "已是最新版本");
  }
}
$("updateBtn").addEventListener("click", async () => {
  $("updateBtn").disabled = true;
  const err = await api().DoUpdate();
  if (err) { toast(err); $("updateBtn").disabled = false; }
});
$("updateLater").addEventListener("click", () => { $("updateBar").hidden = true; });
$("checkUpd").addEventListener("click", () => checkSelf(true));

(async () => {
  const [version, channel] = await Promise.all([api().Version(), boxUpdateChannel]);
  const label = boxVersionLabel(version, channel);
  const edition = channel === "beta" ? "测试版" : channel === "stable" ? "正式版" : "";
  for (const id of ["titleVersion", "ver"]) {
    $(id).textContent = label;
    $(id).title = edition;
  }
  $("aboutVer").textContent = "当前版本 " + label + (edition ? "（" + edition + "）" : "");
  await refresh();
  checkSelf(false);
  // 窗口重新激活时刷新（比如在浏览器买完回来、在别处卸载了软件）
  let lastFocus = Date.now();
  window.addEventListener("focus", () => {
    if (Object.keys(running).length || Date.now() - lastFocus < 5000) return;
    lastFocus = Date.now();
    refresh();
  });
})();

let stopRequestPending=false;
async function stopAppFromBox(key){const a=find(key);if(!a||a.managementOnly||a.key==='zerotier'||running[key]||stopRequestPending)return;stopRequestPending=true;try{if(!(await confirmBox('停止 '+a.name+'？',(key==='usbbridge-host'||key==='usbbridge-client'?'停止将断开 USB 远程连接，请先完成签章和 USB 操作。盒子会请求管理员权限正常停止后台服务，再退出桌面窗口。':(['printer','printer-paid','printer-paid-client'].includes(key)?'请先完成正在进行的打印。盒子会请求管理员权限，先退出打印窗口，再停止对应的远程打印后台服务。停止后无法收取或转发打印任务，重新打开应用可恢复。':'请先保存工作并完成传输。盒子会先请求当前 Windows 会话中的该应用正常退出。')),'请求退出','取消')))return;running[key]='stop';render();try{let result=await api().StopApp(key,false);if(result.needsForce){if(await confirmBox('应用仍在运行','如果应用正在显示保存或退出确认，请先处理。强制停止会直接结束当前会话中的该应用，未保存内容和正在进行的任务可能丢失。','确认强制停止','保留运行'))result=await api().StopApp(key,true);else return;}toast(result.message||'停止操作已完成');}catch(e){toast('停止失败，请在应用内退出');}finally{delete running[key];if(typeof refreshRunningApps==='function')await refreshRunningApps();render();}}finally{stopRequestPending=false;}}
