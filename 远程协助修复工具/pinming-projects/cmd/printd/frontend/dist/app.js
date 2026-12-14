// XT远程打印设置界面。后端方法由 Wails 绑定在 window.go.main.App 上。
'use strict';

const api = () => window.go.main.App;
const $ = (id) => document.getElementById(id);

const S = {
  state: null,
  statuses: {},
  hosts: [],
  busy: false,
  shareDirty: false,
};

function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

function fmtSize(n) {
  n = Number(n || 0);
  if (n < 1024) return n + ' B';
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
  if (n < 1024 * 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + ' MB';
  return (n / 1024 / 1024 / 1024).toFixed(2) + ' GB';
}

function fmtMs(ms) {
  ms = Number(ms || 0);
  return ms < 1000 ? ms + ' 毫秒' : (ms / 1000).toFixed(1) + ' 秒';
}

function showErr(msg) {
  $('err').textContent = msg || '';
  $('err').hidden = !msg;
}

function setMsg(id, text, kind) {
  const el = $(id);
  el.textContent = text || '';
  el.className = 'progress' + (kind ? ' ' + kind : '');
}

// ------------------------------------------------------------------ 导航

document.querySelectorAll('.nav button').forEach((b) => {
  b.onclick = () => {
    document.querySelectorAll('.nav button').forEach((x) => x.classList.toggle('on', x === b));
    document.querySelectorAll('.page').forEach((p) => { p.hidden = p.id !== 'page-' + b.dataset.page; });
    if (b.dataset.page === 'jobs') refresh();
    if (b.dataset.page === 'users') loadUsers();
  };
});

function showPage(name) {
  const b = document.querySelector('.nav button[data-page="' + name + '"]');
  if (b) b.onclick();
}

// ------------------------------------------------------------------ 状态

async function refresh() {
  try {
    S.state = await api().State();
  } catch (e) {
    showErr('读取状态失败：' + e);
    return;
  }
  const st = S.state;
  showErr(st.error);
  $('ver').textContent = 'v' + st.version;
  $('machine').textContent = st.machine;
  $('ztAddr').textContent = (st.ztAddrs && st.ztAddrs.length) ? st.ztAddrs.join('、') : '未连接';
  $('svc').textContent = st.service;
  $('svc').className = st.service === '运行中' ? 'ok-text' : 'bad-text';
  $('btnRepairSvc').hidden = st.service === '运行中';
  if (st.paid) {
    const title = st.role === 'server' ? 'XT远程打印收费版服务端' : st.role === 'client' ? 'XT远程打印收费版用户端' : 'XT远程打印收费版';
    document.title = title;
    $('productName').textContent = title;
    $('paidAccountCard').hidden = false;
    if (!S.roleApplied) {
      S.roleApplied = true;
      if (st.role === 'server') {
        // 服务端只共享打印机：不添加远程打印机，多一页用户列表。
        // 从 1.0.0（一个程序两用）升级上来、本机还有远程打印机的，留着页签只供查看和删除
        const legacy = (st.remotes || []).length > 0;
        $('navUse').hidden = !legacy;
        $('navUse').textContent = '旧的远程打印机';
        $('addRemoteCard').hidden = true;
        $('navUsers').hidden = false;
        $('paidHint').textContent = '登录收款账户后开启共享。用户在用户端添加你的打印机、打印并付款，扣除平台手续费后记入这个账户。';
        showPage('share');
      } else if (st.role === 'client') {
        $('navShare').hidden = true;
        $('paidHint').textContent = '登录付款账户后添加服务端的打印机。每次打印按页扣款，双面算两页，余额不足时请先充值。';
      }
    }
    $('upd').hidden = true;
    document.querySelectorAll('.paid-only').forEach((e) => { e.hidden = false; });
    if (!S.paidInitialized) { S.paidInitialized = true; refreshPaidAccount(); }
  }
  renderRemotes();
  if (!S.shareDirty) renderShare();
  renderJobs();
}

async function refreshStatuses() {
  if (!S.state || !(S.state.remotes || []).length) return;
  try {
    S.statuses = await api().RemoteStatuses();
  } catch (e) {
    return;
  }
  renderRemotes();
}

// ------------------------------------------------------------------ 已添加的远程打印机

function renderRemotes() {
  const list = (S.state && S.state.remotes) || [];
  const el = $('remoteList');
  if (!list.length) {
    el.innerHTML = '<div class="empty">还没有添加远程打印机，在下面搜索并添加。</div>';
    return;
  }
  el.innerHTML = list.map((r) => {
    const st = S.statuses[r.id];
    let pill = '<span class="pill">检查中…</span>';
    if (st) {
      const cls = st.online ? 'ok' : (st.via ? 'warn' : 'bad');
      pill = `<span class="pill ${cls}">${esc(st.online ? '在线 · ' + st.status : st.status)}</span>`;
    }
    if (!r.exists) pill = '<span class="pill bad">本机打印机已被删除</span>';
    const via = st && st.via ? ` · 经 ${esc(st.via)}，延迟 ${st.latency} 毫秒` : '';
    return `
      <div class="remote">
        <div class="ico">🖨</div>
        <div class="body">
          <div class="title">${esc(r.localName)}${pill}</div>
          <div class="sub">${esc(r.hostName)} 上的「${esc(r.printer)}」 · 驱动 ${esc(r.driver)}${r.paid ? " · ¥" + esc(r.paid.unit_price) + "/页" : ""}${via}</div>
        </div>
        <div class="ops">
          ${r.paid ? `<label>单双面 <select data-paid-sides="${esc(r.id)}" aria-label="${esc(r.localName)}的单双面设置"><option value="" ${!r.paidSides ? 'selected' : ''}>跟随打印任务</option><option value="one-sided" ${r.paidSides === 'one-sided' ? 'selected' : ''}>单面</option>${r.paid.duplex ? `<option value="two-sided-long-edge" ${r.paidSides === 'two-sided-long-edge' ? 'selected' : ''}>双面（长边）</option><option value="two-sided-short-edge" ${r.paidSides === 'two-sided-short-edge' ? 'selected' : ''}>双面（短边）</option>` : ''}</select></label>` : ''}
          ${r.exists
            ? `<button class="btn small ghost" data-test="${esc(r.id)}">打印测试页</button>`
            : `<button class="btn small" data-repair="${esc(r.id)}">重新添加</button>`}
          <button class="btn small danger" data-del="${esc(r.id)}">删除</button>
        </div>
      </div>`;
  }).join('');
  el.querySelectorAll('[data-paid-sides]').forEach((select) => {
    select.onchange = async () => {
      select.disabled = true;
      try { const err = await api().PaidSetSides(select.dataset.paidSides, select.value); if (err) showErr(err); await refresh(); }
      finally { select.disabled = false; }
    };
  });
  el.querySelectorAll('[data-test]').forEach((b) => {
    b.onclick = async () => {
      b.disabled = true;
      if (S.state.paid && !confirm('打印测试页也会按此打印机的单价收费，确定打印？')) { b.disabled = false; return; }
      const err = await api().TestPage(b.dataset.test);
      b.disabled = false;
      if (err) showErr(err);
      else { b.textContent = '已发送'; setTimeout(() => { b.textContent = '打印测试页'; refresh(); }, 3000); }
    };
  });
  el.querySelectorAll('[data-del]').forEach((b) => {
    b.onclick = async () => {
      const r = list.find((x) => x.id === b.dataset.del);
      if (!r || !confirm(`删除远程打印机「${r.localName}」？\n\n本机打印机列表里的这台也会一起删掉，对方电脑不受影响。`)) return;
      b.disabled = true;
      const err = await api().RemoveRemote(r.id);
      if (err) showErr(err);
      await refresh();
    };
  });
  el.querySelectorAll('[data-repair]').forEach((b) => {
    b.onclick = async () => {
      b.disabled = true;
      b.textContent = '正在添加…';
      const err = await api().RepairRemote(b.dataset.repair);
      if (err) showErr(err);
      await refresh();
    };
  });
}

// ------------------------------------------------------------------ 搜索与添加

$('btnScan').onclick = async () => {
  if (S.busy) return;
  S.busy = true;
  $('btnScan').disabled = true;
  setMsg('scanMsg', '正在搜索 ZeroTier 网络和局域网，大约 5～10 秒…');
  $('hostList').innerHTML = '';
  let res;
  try {
    res = await api().Scan($('manualAddr').value, $('scanKey').value);
  } catch (e) {
    res = { error: String(e) };
  }
  S.busy = false;
  $('btnScan').disabled = false;
  if (res.error) { setMsg('scanMsg', res.error, 'bad'); return; }
  S.hosts = res.hosts || [];
  if (!S.hosts.length) {
    setMsg('scanMsg', '没有找到开着共享的电脑。请确认：对方电脑开机、装了 XT远程打印 并开启了「共享本机打印机」、两边 ZeroTier 都已连上。也可以直接填对方的 ZeroTier IP 再搜。', 'bad');
    return;
  }
  setMsg('scanMsg', `找到 ${S.hosts.length} 台电脑`, 'good');
  renderHosts();
};

function renderHosts() {
  const added = new Set(((S.state && S.state.remotes) || []).map((r) => r.hostName + '|' + r.printer));
  $('hostList').innerHTML = S.hosts.map((h, hi) => {
    const info = h.info;
    let body;
    if (!info.authorized) {
      body = '<div class="sub" style="color:var(--warn);padding-top:6px">这台电脑设置了访问口令。在上面填好口令后重新搜索。</div>';
    } else if (!(info.printers || []).length) {
      body = '<div class="sub" style="color:var(--muted);padding-top:6px">开着共享，但没有勾选任何打印机。</div>';
    } else {
      body = info.printers.map((p, pi) => {
        const done = added.has(info.name + '|' + p.name);
        const cls = p.online ? 'ok' : 'bad';
        return `
          <div class="prn">
            <div class="pname">${esc(p.name)}<span class="pill ${cls}">${esc(p.status)}</span><small>${esc(p.driver)}${p.paid ? " · ¥" + esc(p.paid.unit_price) + "/页 · 双面算两页" : ""}</small></div>
            ${done ? '<span class="pill ok">已添加</span>' : `
              <input data-name="${hi}-${pi}" value="${esc(p.name + '（' + info.name + '）')}" title="本机显示的名字" />
              <button class="btn small" data-add="${hi}-${pi}">添加</button>`}
          </div>`;
      }).join('');
    }
    return `
      <div class="host">
        <span class="hname">${esc(info.name)}</span><span class="haddr">${esc(h.addr)} · v${esc(info.version)}</span>
        ${body}
      </div>`;
  }).join('');
  $('hostList').querySelectorAll('[data-add]').forEach((b) => {
    b.onclick = () => addRemote(b);
  });
}

async function addRemote(btn) {
  if (S.busy) return;
  const [hi, pi] = btn.dataset.add.split('-').map(Number);
  const h = S.hosts[hi];
  const p = h.info.printers[pi];
  const name = $('hostList').querySelector(`[data-name="${hi}-${pi}"]`).value.trim();
  if (S.state.paid && (!S.paidAccount || !S.paidAccount.loggedIn)) { showErr('请先登录收费打印账户再添加打印机'); return; }
  if (S.state.paid && !confirm(`添加「${name}」，单价 ¥${p.paid ? p.paid.unit_price : '未知'}/页，双面算两页。之后从 Word、WPS、CAD 提交打印将按页扣款，是否添加？`)) return;
  S.busy = true;
  document.querySelectorAll('[data-add]').forEach((x) => { x.disabled = true; });
  btn.textContent = '添加中…';
  setMsg('scanMsg', S.state.paid
    ? `正在添加「${name}」。首次将自动准备 Windows 打印组件和驱动，可能需要数分钟，请保持联网并稍候…`
    : `正在添加「${name}」。第一次要从对方电脑拷驱动，可能要一两分钟，请不要关闭窗口…`);
  let err;
  try {
    err = await api().AddRemote(h.addr, $('scanKey').value, p.name, name);
  } catch (e) {
    err = String(e);
  }
  S.busy = false;
  if (err) {
    setMsg('scanMsg', err, 'bad');
  } else {
    setMsg('scanMsg', `已添加「${name}」。现在可以在 Word、WPS 等软件里选它打印了，建议先点上面的「打印测试页」试一下。`, 'good');
  }
  await refresh();
  renderHosts();
  refreshStatuses();
}

if (window.runtime && window.runtime.EventsOn) {
  window.runtime.EventsOn('progress', (msg) => setMsg('scanMsg', msg));
  window.runtime.EventsOn('svc-down', () => {
    showErr('后台打印服务没在运行，关掉窗口后就不能打印了，所以窗口只是最小化了。\n请点左下角「重新启动服务」；还是不行的话，重启电脑或重新安装 XT远程打印。');
    refresh();
  });
  window.runtime.EventsOn('update:progress', (p) => {
    const pct = p.total > 0 ? Math.floor(p.done * 100 / p.total) : 0;
    $('updMsg').textContent = `下载中 ${pct}%`;
  });
}

// ------------------------------------------------------------------ 共享本机打印机

function renderShare() {
  const st = S.state;
  const share = st.share || {};
  $('shareOn').checked = !!share.enabled;
  $('shareKey').value = share.key || '';
  if (S.paidAccount) renderShareGate(S.paidAccount);
  const zt = (st.ztAddrs || []).join('、');
  const lan = (st.lanAddrs || []).join('、');
  $('shareAddrs').innerHTML = zt
    ? `本机 ZeroTier IP：<b>${esc(zt)}</b>${lan ? '　局域网 IP：' + esc(lan) : ''}。搜不到时把 ZeroTier IP 告诉对方，手动填上即可。`
    : '<span class="bad-text">本机没有连上 ZeroTier 网络，外面的电脑连不进来（局域网内仍可用）。</span>';
  const shared = new Set((share.printers || []).map((x) => x.toLowerCase()));
  const list = st.printers || [];
  $('localPrinters').innerHTML = list.length ? list.map((p) => `
    <tr>
      <td><input type="checkbox" data-share="${esc(p.name)}" ${shared.has(p.name.toLowerCase()) ? 'checked' : ''} /></td>
      <td>${esc(p.name)}${p.default ? '<span class="pill">默认</span>' : ''}</td>
      <td>${esc(p.driver)}</td>
      ${st.paid ? `<td><input type="number" min="0.01" max="10000" step="0.01" data-price="${esc(p.name)}" value="${esc((share.prices && share.prices[p.name] && share.prices[p.name].unit_price) || '')}" placeholder="每页价格" aria-label="${esc(p.name)}的每页价格" style="width:110px" /></td>` : ''}
      <td><span class="${p.online ? 'ok-text' : 'bad-text'}">${esc(p.status)}</span>${p.jobs ? '，' + p.jobs + ' 份' : ''}</td>
    </tr>`).join('') : '<tr><td colspan="4" class="empty">本机没有打印机</td></tr>';
}

$('page-share').addEventListener('input', () => { S.shareDirty = true; });
$('page-share').addEventListener('change', () => { S.shareDirty = true; });

$('btnSaveShare').onclick = async () => {
  if (S.state.role === 'server' && $('shareOn').checked && !(S.paidAccount && S.paidAccount.share && S.paidAccount.share.allowed)) {
    setMsg('shareMsg', (S.paidAccount && S.paidAccount.share && S.paidAccount.share.message) || '开启收款共享需要购买共享端使用权或开通 Ultra 会员', 'bad');
    return;
  }
  const printers = [...document.querySelectorAll('[data-share]')].filter((x) => x.checked).map((x) => x.dataset.share);
  $('btnSaveShare').disabled = true;
  setMsg('shareMsg', '正在保存…');
  let err;
  try {
    if (S.state.paid) {
      const prices = Object.fromEntries([...document.querySelectorAll('[data-price]')].map((x) => [x.dataset.price, x.value]));
      err = await api().SavePaidShare($('shareOn').checked, printers, $('shareKey').value, prices);
    } else {
      err = await api().SaveShare($('shareOn').checked, printers, $('shareKey').value);
    }
  } catch (e) {
    err = String(e);
  }
  $('btnSaveShare').disabled = false;
  if (err) { setMsg('shareMsg', err, 'bad'); return; }
  S.shareDirty = false;
  setMsg('shareMsg', $('shareOn').checked ? `已开启共享（${printers.length} 台打印机）。` : '已关闭共享。', 'good');
  refresh();
};

// ------------------------------------------------------------------ 打印记录

function renderJobs() {
  const jobs = (S.state && S.state.jobs) || [];
  $('jobList').innerHTML = jobs.length ? jobs.map((j) => {
    const size = j.wire && j.bytes ? `${fmtSize(j.bytes)} → 传输 ${fmtSize(j.wire)}` : fmtSize(j.bytes);
    return `
      <tr class="${j.ok ? '' : 'dim'}">
        <td>${esc(j.time)}</td>
        <td>${j.dir === 'in' ? '收到' : '发出'}</td>
        <td>${esc(j.printer)}</td>
        <td>${esc(j.doc || '—')}${j.billingId ? `<small style="display:block">${j.pages || 0} 页 · ¥${esc(j.amount || '—')}<br>任务 ${esc(j.billingId)}</small>` : ''}</td>
        <td>${esc(j.peer)}</td>
        <td>${esc(size)}</td>
        <td>${fmtMs(j.ms)}</td>
        <td>${j.ok ? '<span class="ok-text">成功</span>' : `<span class="bad-text" title="${esc(j.error)}">${esc(j.error || '失败')}</span>`}</td>
      </tr>`;
  }).join('') : '<tr><td colspan="8" class="empty">还没有打印记录</td></tr>';
}

$('btnLogs').onclick = () => api().OpenLogDir();

// ------------------------------------------------------------------ ZeroTier

S.ztForce = false; // 用户点了「ZeroTier 设置」，已连上也显示
S.ztNwidTouched = false;

async function refreshZT() {
  let z;
  try {
    z = await api().ZTState(S.ztNwidTouched ? $('ztNwid').value : '');
  } catch (e) {
    return;
  }
  const show = S.ztForce || !z.ready || z.busy;
  $('ztCard').hidden = !show;
  $('ztHint').textContent = z.hint;
  if (!S.ztNwidTouched && z.networkId) $('ztNwid').value = z.networkId;
  $('btnZt').textContent = z.installed ? '加入网络' : '安装并加入';
  $('btnZt').disabled = z.busy;
  $('ztForm').hidden = z.ready && !S.ztForce;
  if (z.msg) setMsg('ztMsg', z.msg, z.busy ? '' : (z.msgOk ? 'good' : 'bad'));
  if (z.busy) setTimeout(refreshZT, 2000);
}

$('ztNwid').addEventListener('input', () => { S.ztNwidTouched = true; });
$('btnShowZt').onclick = () => { S.ztForce = !S.ztForce; refreshZT(); };
$('btnZt').onclick = async () => {
  const err = await api().ZTSetup($('ztNwid').value.trim().toLowerCase());
  if (err) { setMsg('ztMsg', err, 'bad'); return; }
  setMsg('ztMsg', '已开始，请稍等…');
  refreshZT();
};

// ------------------------------------------------------------------ 服务与更新

$('btnRepairSvc').onclick = async () => {
  const err = await api().RepairService();
  if (err) showErr('启动服务失败：' + err);
  refresh();
};

$('btnCheckUpd').onclick = async () => {
  $('updMsg').textContent = '检查中…';
  const r = await api().CheckUpdate();
  if (r.error) { $('updMsg').textContent = '检查失败'; $('updMsg').title = r.error; return; }
  if (!r.available) { $('updMsg').textContent = '已是最新'; return; }
  $('updMsg').textContent = `新版本 ${r.version}`;
  $('btnDoUpd').hidden = false;
};

$('btnDoUpd').onclick = async () => {
  $('btnDoUpd').disabled = true;
  const err = await api().DoUpdate();
  if (err) { $('updMsg').textContent = err; $('btnDoUpd').disabled = false; }
};

// ------------------------------------------------------------------ 启动

refresh().then(refreshStatuses);
refreshZT();
setInterval(refreshZT, 15000);
setInterval(() => { if (!S.busy) refresh(); }, 5000);
setInterval(refreshStatuses, 15000);


// ------------------------------------------------------------------ 收费版服务端：用户列表

const U = { user: 0, name: '', page: 1 };

async function loadUsers() {
  if (!S.state || S.state.role !== 'server') return;
  setMsg('usersMsg', '正在读取…');
  let v;
  try { v = await api().PaidUsers(); } catch (e) { setMsg('usersMsg', String(e), 'bad'); return; }
  const list = v.users || [];
  $('userList').innerHTML = list.map((u) => `<tr>
      <td><b>${esc(u.username)}</b><br><small class="muted">${esc(u.email)}</small></td>
      <td>${esc(u.printers || '—')}</td>
      <td>${esc(u.added_at || '')}</td>
      <td>${esc(u.jobs)}</td>
      <td>${esc(u.pages)}</td>
      <td>¥${esc(u.gross)}</td>
      <td>¥${esc(u.income)}</td>
      <td>${esc(u.last_print_at || '—')}</td>
      <td><button class="link" data-user="${esc(u.user_id)}" data-name="${esc(u.username)}">明细</button></td>
    </tr>`).join('') || '<tr><td colspan="9" class="muted">还没有用户添加你的收费打印机。</td></tr>';
  $('userList').querySelectorAll('[data-user]').forEach((b) => {
    b.onclick = () => loadUserJobs(Number(b.dataset.user), b.dataset.name, 1);
  });
  setMsg('usersMsg', v.error || (list.length ? `共 ${list.length} 个用户` : ''), v.error ? 'bad' : '');
  if (!v.error) loadUserJobs(U.user, U.name, 1);
}

async function loadUserJobs(user, name, page) {
  U.user = user; U.name = name || ''; U.page = page;
  $('userJobsTitle').textContent = user ? `打印明细 · ${U.name}` : '打印明细 · 全部用户';
  $('btnJobsAll').hidden = !user;
  setMsg('userJobsMsg', '正在读取…');
  let v;
  try { v = await api().PaidUserJobs(user, page); } catch (e) { setMsg('userJobsMsg', String(e), 'bad'); return; }
  const rows = (v.jobs || []).map((j) => {
    const cls = j.status === 'succeeded' ? 'ok' : j.status === 'refunded' ? '' : 'warn';
    return `<tr>
      <td>${esc(j.created_at)}</td>
      <td>${esc(j.username)}</td>
      <td title="${esc(j.document)}">${esc(j.document)}</td>
      <td>${esc(j.printer)}</td>
      <td>${j.pages_per_copy == null ? '—' : esc(j.pages_per_copy)}</td>
      <td>${j.copies == null ? '—' : esc(j.copies)}</td>
      <td>${esc(j.pages)}</td>
      <td>¥${esc(j.unit_price)}</td>
      <td>¥${esc(j.gross)}</td>
      <td><span class="pill ${cls}">${esc(j.status_text)}</span></td>
    </tr>`;
  }).join('');
  if (page === 1) $('userJobs').innerHTML = rows || '<tr><td colspan="10" class="muted">没有打印记录。</td></tr>';
  else $('userJobs').insertAdjacentHTML('beforeend', rows);
  $('btnJobsMore').hidden = (v.jobs || []).length < 200;
  setMsg('userJobsMsg', v.error || '份数显示「—」的是旧版用户端打的，计费页数已含份数。', v.error ? 'bad' : '');
}

$('btnUsersRefresh').onclick = loadUsers;
$('btnJobsAll').onclick = () => loadUserJobs(0, '', 1);
$('btnJobsMore').onclick = () => loadUserJobs(U.user, U.name, U.page + 1);

function renderPaidAccount(v) {
  S.paidAccount = v;
  $('paidLoginForm').hidden = !!v.loggedIn;
  $('paidLoggedIn').hidden = !v.loggedIn;
  $('paidAccountInfo').textContent = v.loggedIn ? `${v.name} · 可用余额 ¥${v.balance || '—'} · 收入尾数 ¥${v.remainder || '0.000000'} · 合计 ¥${v.total || '—'}` : '';
  setMsg('paidAccountMsg', v.error || (v.loggedIn ? '不足一分钱的收入累计满 0.01 元后自动转入可用余额。' : '未登录，无法添加或使用收费打印机。'), v.error ? 'bad' : '');
  renderShareGate(v);
}
/* 服务端收款共享：要 Ultra 会员或买了共享端使用权；没有就不能打开共享 */
function renderShareGate(v) {
  if (!S.state || S.state.role !== 'server') return;
  const sh = v.loggedIn ? v.share : null;
  const allowed = !!(sh && sh.allowed);
  let text = '';
  if (!v.loggedIn) text = '请先在上方登录收费打印账户。开启收款共享需要购买共享端使用权或开通 Ultra 会员。';
  else if (!sh) text = '暂时查不到共享端权限，请点「已购买，重新检查」。';
  else if (!allowed) text = sh.message || '开启收款共享需要购买共享端使用权或开通 Ultra 会员。';
  $('shareGate').hidden = allowed;
  $('shareGateText').textContent = text;
  $('btnShareBuy').hidden = $('btnShareMember').hidden = !v.loggedIn;
  const on = $('shareOn');
  // 没权限：不能打开；已开着的允许关掉
  on.disabled = !allowed && !on.checked;
  if (allowed && sh.source !== 'admin') {
    setMsg('shareMsg', sh.source === 'ultra' ? `Ultra 会员，可开启收款共享（会员到期 ${sh.expires_at || ''}）。` : `共享端使用权有效期至 ${sh.expires_at || ''}。`);
  }
}
async function refreshPaidAccount() {
  if (!S.state || !S.state.paid) return;
  try { renderPaidAccount(await api().PaidAccount()); } catch (e) { setMsg('paidAccountMsg', String(e), 'bad'); }
}
$('paidLoginForm').onsubmit = async (e) => {
  e.preventDefault(); $('btnPaidLogin').disabled = true;
  try { const v = await api().PaidLogin($('paidEmail').value, $('paidPassword').value); $('paidPassword').value = ''; renderPaidAccount(v); } catch (e) { setMsg('paidAccountMsg', String(e), 'bad'); }
  finally { $('btnPaidLogin').disabled = false; }
};
$('btnPaidLogout').onclick = async () => {
  $('btnPaidLogout').disabled = true;
  try { const err = await api().PaidLogout(); if (err) setMsg('paidAccountMsg', err, 'bad'); else await refreshPaidAccount(); }
  finally { $('btnPaidLogout').disabled = false; }
};
$('btnPaidBalance').onclick = refreshPaidAccount;
$('btnPaidRecharge').onclick = () => api().PaidRecharge();
$('btnShareBuy').onclick = () => api().PaidOpenBuy(false);
$('btnShareMember').onclick = () => api().PaidOpenBuy(true);
$('btnShareRecheck').onclick = () => refreshPaidAccount();
$('btnPaidLedger').onclick = () => api().PaidOpenAccount();
setInterval(refreshPaidAccount, 30000);
