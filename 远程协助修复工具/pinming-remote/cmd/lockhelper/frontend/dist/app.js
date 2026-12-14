/* XT网络锁助手 —— 前端逻辑（原生 JS，经 Wails 绑定调用 Go）
   打开后自动走一遍：登录 → ZeroTier 没装就装、没加网就加 → 查租用 →
   已租用时自动把品茗盒子和各软件的锁主机改成 192.168.42.41。 */
"use strict";

const $ = (id) => document.getElementById(id);
const api = () => window.go.main.App;

let busy = false;
let autoZtTried = false;
let autoFixDone = false;
let lease = null;
let toastTimer = null;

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

/* 同一时间只跑一个会改系统的操作；返回值为空串表示成功 */
async function run(fn, doing, done) {
  if (busy) { toast("上一个操作还没完成，请稍候"); return false; }
  busy = true;
  document.querySelectorAll("#steps button, #logoutBtn").forEach((b) => (b.disabled = true));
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
    document.querySelectorAll("#steps button, #logoutBtn").forEach((b) => (b.disabled = false));
  }
}

function onProgress(event, boxId) {
  if (!window.runtime || !window.runtime.EventsOn) return;
  window.runtime.EventsOn(event, (p) => {
    const box = $(boxId);
    if (!box || !p) return;
    box.hidden = false;
    const bar = box.querySelector("progress");
    const txt = box.querySelector("span");
    if (p.total > 0) {
      const pct = Math.min(100, Math.floor((p.done / p.total) * 100));
      bar.value = pct;
      txt.textContent = pct >= 100 ? "下载完成，正在安装…" : `下载 ${pct}%`;
    } else {
      bar.removeAttribute("value");
      txt.textContent = `已下载 ${(p.done / 1048576).toFixed(1)} MB`;
    }
  });
}

/* ---------------- 账号 ---------------- */

async function loadAccount() {
  const a = await api().Account();
  $("loginCard").hidden = a.loggedIn;
  $("steps").hidden = !a.loggedIn;
  $("who").hidden = !a.loggedIn;
  if (!a.loggedIn) {
    if (a.message) toast(a.message);
    return false;
  }
  $("whoName").textContent = a.username || a.email;
  $("whoBalance").textContent = a.balance;
  return true;
}

/* ---------------- ZeroTier + 租用 ---------------- */

function renderZt(zt) {
  const ok = zt.installed && zt.serviceRunning && zt.joined;
  $("ztBtn").hidden = ok;
  $("ztBtn").textContent = zt.installed ? "加入网络" : "安装并加入网络";
  $("ztCatBtn").hidden = !(ok && zt.authorized && !zt.categoryOk);
  if (!zt.installed) {
    pill("ztPill", "未安装", "bad");
    $("ztText").textContent = "本机还没安装 ZeroTier，点按钮自动下载安装并加入网络（会弹一次管理员确认）。";
  } else if (!zt.serviceRunning) {
    pill("ztPill", "服务未运行", "bad");
    $("ztText").textContent = "ZeroTier 服务没有运行，点按钮重新加入网络；仍不行请重启电脑。";
  } else if (!zt.joined) {
    pill("ztPill", "未加入网络", "warn");
    $("ztText").textContent = `已安装 ZeroTier，还没加入品茗网络锁网络 ${lease ? lease.networkId : ""}。`;
  } else if (!zt.authorized) {
    pill("ztPill", "等待授权", "warn");
    $("ztText").textContent = `已加入网络（本机地址 ${zt.nodeId}），购买后自动授权。`;
  } else {
    pill("ztPill", "已连通", "ok");
    $("ztText").textContent = `已加入并已授权（本机地址 ${zt.nodeId}，IP ${(zt.ips || []).join("、") || "分配中"}）。`
      + (zt.categoryOk ? "" : " 网卡类别是「公用」，建议点「修复网卡类别」。");
  }
}

function renderLease(l) {
  const info = $("leaseInfo");
  const p = l.product;
  const price = p ? `¥${p.price} / ${p.duration_days} 天` : "";
  // 永久授权不用买、不用激活；充值保留
  $("buyBtn").hidden = !p || !!l.permanent;
  $("buyBtn").textContent = l.active ? `续费 ${price}` : `购买 ${price}`;
  $("activateToggle").hidden = !!l.permanent;
  if (l.permanent) $("activateForm").hidden = true;
  $("whoBalance").textContent = l.balance || $("whoBalance").textContent;
  if (l.message) {
    pill("leasePill", "查询失败", "bad");
    info.innerHTML = `<dt>提示</dt><dd>${esc(l.message)}</dd>`;
    return;
  }
  $("switchBtn").hidden = !(l.bound === "other" && l.canSwitch);
  // 会员：自动放行，按会员规则显示；不是会员时给「开通会员」入口
  const m = l.source === "membership" ? l.member : null;
  $("memberBtn").hidden = !!l.permanent || !!m;
  $("memberDevs").hidden = !m;
  if (m) {
    renderMember(l, m);
    return;
  }
  if (l.active && l.permanent) {
    pill("leasePill", "永久使用", "ok");
    info.innerHTML = `<dt>授权</dt><dd class="big">永久</dd>`
      + `<dt>来源</dt><dd>${l.source === "owner" ? "网络管理员账号" : "网络管理中已永久授权本机"}</dd>`
      + `<dt>锁主机</dt><dd>${esc(l.lockHost)}</dd>`;
  } else if (l.active) {
    pill("leasePill", "使用中", "ok");
    info.innerHTML = `<dt>剩余时间</dt><dd class="big">${esc(l.leftText)}</dd>`
      + `<dt>到期时间</dt><dd>${esc(l.expiryAt)}</dd>`
      + `<dt>锁主机</dt><dd>${esc(l.lockHost)}</dd>`;
  } else if (l.bound === "other" && l.leftText) {
    pill("leasePill", "在其他电脑使用", "warn");
    info.innerHTML = `<dt>正在使用的电脑</dt><dd>${esc(deviceLabel(l.boundDevice))}</dd>`
      + `<dt>剩余时间</dt><dd>${esc(l.leftText)}</dd>`
      + `<dt>换到本机</dt><dd>${l.canSwitch
        ? `会解绑那台电脑，并扣除 ${l.switchDays} 天使用时间`
        : `剩余不足 ${l.switchDays} 天，不能换电脑，请先续费`}</dd>`;
  } else {
    pill("leasePill", l.expiryAt ? "已到期" : "未购买", "warn");
    info.innerHTML = p
      ? `<dt>价格</dt><dd>${esc(price)}</dd><dt>当前余额</dt><dd>¥${esc(l.balance)}</dd>`
      : `<dt>提示</dt><dd>网络锁租用暂未开放购买，请联系客服。</dd>`;
  }
}

/* 会员网络锁：每月第一次用时开始计时，最多登记几台电脑，同一时间一台在用，换电脑不扣时间 */
function renderMember(l, m) {
  const info = $("leaseInfo");
  const head = `<dt>会员</dt><dd>${esc(m.name)}（至 ${esc(m.expires_at)}）</dd>`
    + `<dt>本月额度</dt><dd>${m.month_days} 天，每月第一次使用时开始计时</dd>`;
  if (m.state === "device_limit") {
    pill("leasePill", "电脑已满", "warn");
    info.innerHTML = head + `<dt>提示</dt><dd>会员最多登记 ${m.device_limit} 台电脑，请先解绑下面一台，再在本机使用</dd>`;
  } else if (m.state === "month_used") {
    pill("leasePill", "本月已用完", "warn");
    info.innerHTML = head + `<dt>提示</dt><dd>本月会员时长已用完，下月 1 号起自动恢复；急用可以购买或用激活码</dd>`;
  } else if (l.active) {
    pill("leasePill", "会员使用中", "ok");
    info.innerHTML = head + `<dt>剩余时间</dt><dd class="big">${esc(l.leftText)}</dd>`
      + `<dt>到期时间</dt><dd>${esc(l.expiryAt)}</dd><dt>锁主机</dt><dd>${esc(l.lockHost)}</dd>`;
  } else if (l.bound === "other" && l.leftText) {
    pill("leasePill", "在其他电脑使用", "warn");
    info.innerHTML = head + `<dt>正在使用的电脑</dt><dd>${esc(deviceLabel(l.boundDevice))}</dd>`
      + `<dt>剩余时间</dt><dd>${esc(l.leftText)}</dd><dt>换到本机</dt><dd>那台电脑会断开，不扣时间</dd>`;
  } else {
    pill("leasePill", "会员", "warn");
    info.innerHTML = head;
  }
  const box = $("memberDevs");
  box.innerHTML = `<p class="muted">已登记的电脑（最多 ${m.device_limit} 台）</p>` + (m.devices || []).map((d) =>
    `<div class="dev"><span>${esc(deviceLabel(d.name))}${d.this ? "（本机）" : ""}</span><em>${d.active ? "正在使用" : "最近 " + esc(d.last_seen_at)}</em>`
    + `<button class="sm" data-unbind="${d.id}">解绑</button></div>`).join("");
  box.querySelectorAll("[data-unbind]").forEach((b) => {
    b.onclick = async () => {
      if (!confirm("解绑这台电脑？正在使用时会立即断开它的网络锁。")) return;
      await run(() => api().Unbind(Number(b.dataset.unbind)), "正在解绑…", "已解绑");
      await refreshLease();
    };
  });
}

/* 服务器上的设备名带「XT网络锁助手 」前缀，只显示电脑名 */
function deviceLabel(name) {
  return String(name || "另一台电脑").replace(/^XT网络锁助手\s*/, "") || "另一台电脑";
}

/* 账号正在另一台电脑使用：确认后换到本机（扣 3 天，那台电脑撤权并自动恢复配置） */
let switchAsked = false;
async function switchHere() {
  if (!lease || lease.bound !== "other") return;
  if (!lease.canSwitch) {
    toast(`剩余时间不足 ${lease.switchDays} 天，不能换电脑，请先续费`, 6000);
    return;
  }
  const member = lease.source === "membership";
  if (!confirm(`本账号正在「${deviceLabel(lease.boundDevice)}」上使用（剩余 ${lease.leftText}）。\n\n`
    + (member ? "在本机使用后那台电脑会断开网络锁（会员换电脑不扣时间）。继续？"
      : `在本机使用将解绑那台电脑，并扣除 ${lease.switchDays} 天使用时间。继续？`))) return;
  const ok = await run(() => api().Switch(), "正在换到本机…", member ? "已换到本机使用" : `已换到本机使用，扣除 ${lease.switchDays} 天`);
  await refreshLease();
  if (ok) {
    autoPaused = false;
    autoFixDone = false;
    if (!lease.zt.installed || !lease.zt.joined) await ztSetup();
    await autoFix();
  }
}

async function refreshLease() {
  lease = await api().Lease();
  renderZt(lease.zt);
  renderLease(lease);
  return lease;
}

async function ztSetup() {
  $("ztProgress").hidden = true;
  const ok = await run(() => api().ZtSetup(), "正在安装/加入 ZeroTier，弹出管理员确认请点「是」…", "已加入品茗网络锁网络");
  $("ztProgress").hidden = true;
  if (ok) autoPaused = false;
  await refreshLease();
  return ok;
}

async function buy() {
  if (!lease || !lease.product) return;
  const p = lease.product;
  const what = lease.active ? "续费" : "购买";
  if (!confirm(`将从余额扣 ¥${p.price}，${what} ${p.duration_days} 天网络锁使用权。继续？`)) return;
  const ok = await run(() => api().Buy(), `正在${what}…`, `${what}成功，已授权本机`);
  await loadAccount();
  await refreshLease();
  if (!ok && lease && lease.product && Number(lease.balance) < Number(lease.product.price)) {
    $("rechargeForm").hidden = false;
    $("rechargeCode").focus();
  }
  if (ok) { autoPaused = false; autoFixDone = false; if (lease.bound === "other") await switchHere(); else await autoFix(); }
}

async function activate(e) {
  e.preventDefault();
  const code = $("activateCode").value.trim();
  if (!code) { toast("请输入激活码"); return; }
  const ok = await run(() => api().Activate(code), "正在激活，首次会先加入网络…", "激活成功，已授权本机");
  if (ok) {
    $("activateCode").value = "";
    $("activateForm").hidden = true;
  }
  await refreshLease();
  if (ok) { autoPaused = false; autoFixDone = false; if (lease.bound === "other") await switchHere(); else await autoFix(); }
}

async function redeem(e) {
  e.preventDefault();
  const code = $("rechargeCode").value.trim();
  if (!code) { toast("请输入充值码"); return; }
  const ok = await run(() => api().Redeem(code), "正在兑换…", "充值成功");
  if (ok) {
    $("rechargeCode").value = "";
    $("rechargeForm").hidden = true;
    await loadAccount();
    await refreshLease();
  }
}

/* ---------------- 品茗盒子 ---------------- */

async function refreshBox() {
  const r = await api().BoxStatus();
  const found = !!r.exePath;
  $("boxInstallBtn").hidden = found;
  $("boxOpenBtn").hidden = !found;
  $("boxFixBtn").hidden = !(found && r.needRepair);
  if (!found) {
    pill("boxPill", "未安装", "bad");
    $("boxText").textContent = "没找到品茗盒子+。可点「安装品茗盒子」自动下载安装（安装包较大，请耐心等待）。";
  } else if (r.needRepair) {
    pill("boxPill", "需要修改", "warn");
    $("boxText").textContent = (r.summary || "锁主机地址不对") + (r.running ? "（品茗盒子正在运行，请先退出它再修改）" : "");
  } else {
    pill("boxPill", "已配置", "ok");
    $("boxText").textContent = `锁主机已指向 ${lease ? lease.lockHost : "192.168.42.41"}。` + (r.tcpOk ? "锁主机连接正常。" : "暂时连不上锁主机，请确认 ZeroTier 已授权。");
  }
  return r;
}

async function boxFix() {
  await run(() => api().BoxRepair(), "正在修改品茗盒子的锁主机地址…", "已改为锁主机地址");
  await refreshBox();
}

/* ---------------- 品茗软件 ---------------- */

let prods = [];

/* 只自动修复网络锁授权里有的软件（后端按软件编号/名称判断）；其他软件照常列出，需要时手动点修复 */
function lockCovered(p) {
  return !!p.lockCovered;
}

function renderProducts() {
  const list = $("prodList");
  if (!prods.length) {
    pill("prodPill", "未检测到", "warn");
    list.innerHTML = `<p class="muted">没有检测到已安装的品茗软件。装好后点「重新检测」。</p>`;
    return;
  }
  const bad = prods.filter((p) => p.needRepair && lockCovered(p)).length;
  pill("prodPill", bad ? `${bad} 个需修复` : `${prods.length} 个可用`, bad ? "warn" : "ok");
  list.innerHTML = prods.map((p, i) => {
    const cls = p.needRepair ? (lockCovered(p) ? "bad" : "muted") : "ok";
    const note = p.needRepair && !lockCovered(p) ? "（网络锁未授权此软件，未自动修改）" : "";
    const fix = p.needRepair && p.canRepair ? `<button class="sm primary" data-act="fix" data-i="${i}">修复</button>` : "";
    const tool = p.needRepair && !p.canRepair ? `<button class="sm primary" data-act="tool" data-i="${i}">下载修复</button>` : "";
    return `<div class="prod"><div class="info"><div class="name">${esc(p.name)}</div>`
      + `<div class="sum ${cls}">${esc(p.summary || (p.needRepair ? "网络锁配置需要修复" : "网络锁配置正常")) + note}</div></div>`
      + `<div class="btns">${fix}${tool}<button class="sm" data-act="open" data-i="${i}">打开</button></div></div>`;
  }).join("");
}

async function refreshProducts() {
  pill("prodPill", "检测中");
  $("prodList").innerHTML = `<p class="muted">正在检测已安装的品茗软件…</p>`;
  prods = (await api().Products()) || [];
  renderProducts();
}

async function productAction(act, p) {
  if (act === "open") {
    const msg = await api().Launch(p.exePath);
    toast(msg || `已打开 ${p.name}`);
    return;
  }
  if (act === "fix") {
    await run(() => api().ProductRepair(p.exePath), `正在修复 ${p.name}…`, `${p.name} 已修复`);
  } else if (act === "tool") {
    await run(() => api().ProductConfigTool(p.exePath), "正在下载并打开官方配置程序…", "已打开配置程序，请在其中选择网络锁并填锁主机 192.168.42.41");
    $("toolProgress").hidden = true;
  }
  await refreshProducts();
}

/* 已租用时自动修改盒子与锁授权内软件的锁主机（每次打开只自动做一次，都会先备份） */
async function autoFix() {
  if (autoFixDone || !lease || !lease.active) return;
  autoFixDone = true;
  const box = await refreshBox();
  if (box.exePath && box.needRepair && box.canRepair && !box.running) await boxFix();
  await refreshProducts();
  const todo = prods.filter((x) => x.needRepair && x.canRepair && lockCovered(x));
  for (const p of todo) {
    await run(() => api().ProductRepair(p.exePath), `正在修复 ${p.name}…`);
  }
  if (todo.length) await refreshProducts();
}

/* ---------------- 一键恢复 ---------------- */

let autoPaused = false;

async function restore() {
  if (busy) { toast("上一个操作还没完成，请稍候"); return; }
  toast("正在检查要恢复的内容…", 60000);
  const plan = await api().RestorePlan();
  if (plan.blockers && plan.blockers.length) {
    toast(plan.blockers.join("；"), 8000);
    return;
  }
  const items = plan.items || [];
  if (!items.length) {
    toast("没有需要恢复的内容");
    await api().Restore();
    autoPaused = true;
    return;
  }
  $("toast").hidden = true;
  const list = items.map((x) => "· " + x.detail).join("\n");
  if (!confirm(`将执行以下恢复，电脑上原来就有的软件不会卸载：\n\n${list}\n\n需要管理员确认，继续？`)) return;
  const ok = await run(() => api().Restore(), "正在恢复，卸载软件可能要几分钟，弹出管理员确认请点「是」…", "已恢复，助手不会再自动修改；需要时可在上面各步手动开通");
  autoPaused = true;
  autoFixDone = true;
  if (ok) $("restoreText").textContent = "已恢复：打开助手不会再自动安装和修改。需要重新使用时，点上面「安装并加入网络」或购买/激活即可。";
  await refreshLease();
  await refreshBox();
  await refreshProducts();
}

/* ---------------- 自动更新 ---------------- */

async function checkUpdate() {
  try {
    const u = await api().CheckUpdate();
    if (!u.available) return;
    $("updateText").textContent = `发现新版本 v${u.version}（当前 v${u.current}，约 ${u.sizeMb.toFixed(1)} MB），更新只需几十秒，装完自动重新打开。`;
    $("updateBar").hidden = false;
  } catch (e) { /* 查不到更新不影响使用 */ }
}

async function doUpdate() {
  $("updateBtn").disabled = true;
  $("updateLater").hidden = true;
  $("updateText").textContent = "正在下载新版本…弹出管理员确认请点「是」";
  const msg = await api().DoUpdate();
  if (msg) {
    $("updateText").textContent = msg;
    $("updateBtn").disabled = false;
    $("updateLater").hidden = false;
    $("updatePct").textContent = "";
  }
}

/* 重新查一遍状态，不自动安装、不自动修改 */
async function refreshAll() {
  const btn = $("refreshBtn");
  if (btn.disabled) return;
  btn.disabled = true;
  btn.textContent = "刷新中…";
  try {
    if (!(await loadAccount())) return;
    await refreshLease();
    await refreshBox();
    await refreshProducts();
    toast("已刷新");
  } catch (e) {
    toast("刷新失败：" + (e && e.message ? e.message : e), 5000);
  } finally {
    btn.disabled = false;
    btn.textContent = "刷新";
  }
}

/* ---------------- 启动 ---------------- */

async function start() {
  if (!(await loadAccount())) return;
  autoPaused = await api().AutoPaused();
  await refreshLease();
  if (lease.bound === "other" && lease.leftText && !switchAsked) {
    switchAsked = true;
    await switchHere();
    if (lease.active) return;
  }
  if (autoPaused) {
    $("restoreText").textContent = "已恢复过：打开助手不会再自动安装和修改。需要重新使用时，点上面「安装并加入网络」或购买/激活即可。";
    await refreshBox();
    await refreshProducts();
    return;
  }
  if (!autoZtTried && (!lease.zt.installed || !lease.zt.joined)) {
    autoZtTried = true;
    await ztSetup();
  }
  if (lease.active) {
    await autoFix();
  } else {
    await refreshBox();
    await refreshProducts();
  }
}

window.addEventListener("DOMContentLoaded", () => {
  $("loginForm").onsubmit = async (e) => {
    e.preventDefault();
    $("loginBtn").disabled = true;
    try {
      const msg = await api().Login($("email").value, $("password").value);
      if (msg) { toast(msg, 5000); return; }
      $("password").value = "";
      await start();
    } finally {
      $("loginBtn").disabled = false;
    }
  };
  $("registerBtn").onclick = () => api().OpenRegister();
  $("refreshBtn").onclick = refreshAll;
  $("logoutBtn").onclick = async () => {
    await api().Logout();
    autoFixDone = false;
    await loadAccount();
  };
  $("ztBtn").onclick = ztSetup;
  $("ztCatBtn").onclick = async () => { await run(() => api().ZtFixCategory(), "正在修复网卡类别…", "已改为专用网络"); await refreshLease(); };
  $("buyBtn").onclick = buy;
  $("switchBtn").onclick = switchHere;
  $("memberBtn").onclick = () => api().OpenMembership();
  $("activateToggle").onclick = () => { $("activateForm").hidden = !$("activateForm").hidden; if (!$("activateForm").hidden) $("activateCode").focus(); };
  $("activateForm").onsubmit = activate;
  $("rechargeToggle").onclick = () => { $("rechargeForm").hidden = !$("rechargeForm").hidden; if (!$("rechargeForm").hidden) $("rechargeCode").focus(); };
  $("rechargeForm").onsubmit = redeem;
  $("boxFixBtn").onclick = boxFix;
  $("boxInstallBtn").onclick = async () => { await run(() => api().BoxInstall(), "正在下载安装品茗盒子…", "品茗盒子安装完成"); $("boxProgress").hidden = true; await refreshBox(); };
  $("boxOpenBtn").onclick = async () => { const m = await api().OpenBox(); toast(m || "已打开品茗盒子"); };
  $("prodRefresh").onclick = refreshProducts;
  $("restoreBtn").onclick = restore;
  $("prodList").onclick = (e) => {
    const b = e.target.closest("button[data-act]");
    if (b && prods[b.dataset.i]) productAction(b.dataset.act, prods[b.dataset.i]);
  };
  $("updateBtn").onclick = doUpdate;
  $("updateLater").onclick = () => { $("updateBar").hidden = true; };
  if (window.runtime && window.runtime.EventsOn) window.runtime.EventsOn("update:progress", (p) => {
    if (p && p.total > 0) $("updatePct").textContent = `${Math.min(100, Math.floor((p.done / p.total) * 100))}%`;
  });
  checkUpdate();
  onProgress("zt:progress", "ztProgress");
  onProgress("box:progress", "boxProgress");
  onProgress("tool:progress", "toolProgress");
  start();
});
