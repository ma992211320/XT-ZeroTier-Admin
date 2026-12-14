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

// 用户端界面。后端方法由 Wails 绑定在 window.go.main.App 上。

const $ = (id) => document.getElementById(id);
const storageTabs = window.storageTabs;
const storageFrame = storageTabs?.isFrame === true;
let storageShell = false;
const api = () => storageFrame ? storageTabs.api : window.go.main.App;
const ev = () => storageFrame ? storageTabs.runtime : window.runtime;

const S = {
  state: null,
  shares: [],
  projects: [],
  files: [],
  share: null,     // 当前共享
  project: null,   // 当前项目
  category: '',    // 当前分类
  scanPath: '',    // 扫描共享当前相对路径
  scanSyncView: null,
  scanListNotice: '',
  scanFilesNotice: '',
  catPath: '',     // 项目分类内当前相对路径
  selected: new Set(),
  jobs: new Map(),
  projectQ: '',
  fileQ: '',
  fileKind: '', // '' | image | pdf | zip
  recycleOn: false,
  recycle: [],
  menuProject: null,
  menuFile: null,
  account: { loggedIn: false, user: {} },
  acctMode: 'login',
  placeByID: {},
  placeAlert: '',
  driveOn: false,
  driveServerOn: true,
  drivePath: '',
  drive: { files: [], used: 0, quota: 0, message: '' },
  viewMode: 'details',
  detailsPane: false,
  previewPane: false,
  menuKind: '',
  enterDir: null,
  lastConnectedServer: null,
  me: null,        // 储存端认定的身份 { accountId, name, role }
  view: 'files',   // files | tasks | settings
  setTab: 'window',
  typeFilter: {},  // shareId -> 业务类型筛选，空为全部，__none 为未分类
  lastType: {},
  mtFilter: 'todo',
  connLooked: false,
  foundServers: [],
  others: [],
  catalog: [],
  catalogRev: 0,
  catalogKey: '',
};

// ------------------------------------------------------------------ 工具

// verLabel 版本号显示：正式版 v1.0.68，测试版直接显示 CS1.0.12（标「测试版」）
function verLabel(v) {
  v = String(v || '');
  return /^cs/i.test(v) ? v.toUpperCase() + ' 测试版' : 'v' + v;
}

function toast(msg, isErr) {
  const t = $('toast');
  t.textContent = msg;
  t.className = 'toast show' + (isErr ? ' err' : '');
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { t.className = 'toast'; }, isErr ? 5200 : 2600);
}

async function call(fn, ...args) {
  try {
    return await fn(...args);
  } catch (e) {
    toast(String(e && e.message ? e.message : e), true);
    throw e;
  }
}

// 静默调用：用于轮询等场景，失败不弹提示
async function quiet(fn, ...args) {
  try { return await fn(...args); } catch (e) { return null; }
}

function setView(name, tab) {
  if (name === 'settings' && tab) S.setTab = tab;
  S.view = name;
  document.body.classList.toggle('view-tasks', name === 'tasks');
  document.body.classList.toggle('view-settings', name === 'settings');
  document.body.classList.toggle('view-cloud', name === 'cloud');
  if ($('taskPage')) $('taskPage').hidden = name !== 'tasks';
  if ($('settingsPage')) $('settingsPage').hidden = name !== 'settings';
  if ($('cloudPage')) $('cloudPage').hidden = name !== 'cloud';
  if ($('taskEntry')) $('taskEntry').classList.toggle('on', name === 'tasks');
  if ($('cloudEntry')) $('cloudEntry').classList.toggle('on', name === 'cloud');
  if (S.state?.configured && S.state.status === 'offline') renderOfflineStorage(S.state);
  if (name === 'settings') showSettingsTab(S.setTab || 'window');
  if (name === 'tasks') loadMyTasks();
  if (name === 'cloud') openCloud(true);
  if (name !== 'settings' && ztPoll) {
    clearInterval(ztPoll);
    ztPoll = null;
  }
}

function shareTypes() {
  return (S.share && S.share.types) || [];
}

function typeTagClass(name) {
  const list = shareTypes();
  const i = list.indexOf(name);
  return 'type-tag t' + (i >= 0 ? (i % 8) : 0);
}

function creatorShort(s) {
  const t = String(s || '').trim();
  if (!t) return '未知';
  return t.replace(/（[^）]*）/g, '').replace(/\([^)]*\)/g, '').trim() || t;
}

function dateShort(s) {
  const t = String(s || '');
  return t.length >= 10 ? t.slice(0, 10) : t;
}

function setUploadDisabled(on) {
  ['btnUpload', 'btnUploadDir', 'btnUploadMenu'].forEach((id) => {
    if ($(id)) $(id).disabled = !!on;
  });
}

function hideUploadMenu() {
  if ($('uploadMenu')) $('uploadMenu').hidden = true;
}

function startConnPoll() {
  if (ztPoll) clearInterval(ztPoll);
  ztPoll = setInterval(() => {
    if (S.view !== 'settings' || S.setTab !== 'conn') {
      clearInterval(ztPoll);
      ztPoll = null;
      return;
    }
    refreshZT();
  }, 2500);
}

function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => (
    { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
  ));
}

function fmtSize(n) {
  const v0 = Number(n);
  if (!Number.isFinite(v0) || v0 < 0) return '';
  if (!v0) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0, v = v0;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return (i === 0 ? v : v.toFixed(1)) + ' ' + u[i];
}

function fileExt(name) {
  const s = String(name || '');
  const i = s.lastIndexOf('.');
  return i < 0 ? '' : s.slice(i + 1).toLowerCase();
}

function fileKind(name) {
  const ext = fileExt(name);
  if (['jpg', 'jpeg', 'png', 'gif', 'bmp', 'webp', 'tif', 'tiff', 'heic'].includes(ext)) return 'image';
  if (ext === 'pdf') return 'pdf';
  if (['mp4', 'm4v', 'mov', 'webm'].includes(ext)) return 'video';
  if (['doc', 'docx'].includes(ext)) return 'word';
  if (['xls', 'xlsx', 'csv'].includes(ext)) return 'sheet';
  if (['ppt', 'pptx'].includes(ext)) return 'slide';
  if (['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'xz'].includes(ext)) return 'zip';
  return 'other';
}

function fileKindTitle(kind) {
  return { image: '图片', pdf: 'PDF', video: '视频', word: 'Word', sheet: '表格', slide: '演示', zip: '压缩包', other: '其他文件' }[kind] || '文件';
}

const FILE_ICONS = {
  dir: 'icons/dir.svg',
  image: 'icons/image.svg',
  pdf: 'icons/pdf.svg',
  video: 'icons/video.svg',
  word: 'icons/word.svg',
  sheet: 'icons/sheet.svg',
  slide: 'icons/slide.svg',
  zip: 'icons/zip.svg',
  other: 'icons/other.svg',
};

function fileIconSrc(kind) {
  return FILE_ICONS[kind] || FILE_ICONS.other;
}

function fileIconHTML(src, title) {
  return `<img class="ftype" src="${src}" alt="" title="${esc(title)}">`;
}

function dirCountTag(n) {
  if (n === null) return '';
  const c = Number(n) || 0;
  if (c <= 0) return '<span class="ftag dir-empty" title="没有可见文件">空</span>';
  return `<span class="ftag dir-count" title="${c} 个文件">${c}</span>`;
}

function fileNameCell(name, isDir, relPath, fileCount, syncMark = '') {
  const loc = relPath ? `<small class="fpath">${esc(relPath)}</small>` : '';
  const src = isDir ? FILE_ICONS.dir : fileIconSrc(fileKind(name));
  const title = isDir ? '文件夹' : fileKindTitle(fileKind(name));
  const count = isDir ? dirCountTag(fileCount) : '';
  const inner = `<span class="fname">${fileIconHTML(src, title)}<span class="fname-text">${esc(name)}</span>${count}${syncMark}</span>`;
  return loc ? `<span class="fname-wrap">${inner}${loc}</span>` : inner;
}

const VIEW_MODES = ['xlarge', 'large', 'medium', 'small', 'list', 'details', 'tiles', 'content'];

function loadFileView() {
  try {
    const v = JSON.parse(localStorage.getItem('xt.fileView') || '{}');
    if (VIEW_MODES.indexOf(v.mode) >= 0) S.viewMode = v.mode;
    S.detailsPane = !!v.detailsPane;
    S.previewPane = !!v.previewPane;
  } catch (e) { /* 忽略损坏的本地记录 */ }
}
function saveFileView() {
  localStorage.setItem('xt.fileView', JSON.stringify({
    mode: S.viewMode || 'details',
    detailsPane: !!S.detailsPane,
    previewPane: !!S.previewPane,
  }));
}
loadFileView();

function fileGlyph(f) {
  if (f && f.isDir) return { src: FILE_ICONS.dir, title: '文件夹' };
  const k = fileKind(f && f.name);
  return { src: fileIconSrc(k), title: fileKindTitle(k) };
}

function fileMod(f) {
  return (f && (f.modTime || f.mtime)) || '';
}

function fileCardHTML(f, id, syncMark = '') {
  const g = fileGlyph(f);
  const sel = S.selected.has(id) ? ' sel' : '';
  const chk = S.selected.has(id) ? 'checked' : '';
  const dir = f.isDir ? '1' : '';
  const mode = S.viewMode || 'details';
  const meta = f.isDir ? '文件夹' : fmtSize(f.size || 0);
  const loc = f.relPath ? `<small class="fpath">${esc(f.relPath)}</small>` : '';
  const title = loc ? `${esc(f.name)} ${loc}` : esc(f.name);
  const badges = (f.isDir ? dirCountTag(f.fileCount) : '') + syncMark;
  if (mode === 'list') {
    return `<div class="fv-item list-item${sel}" data-id="${esc(id)}" data-dir="${dir}">
      <input type="checkbox" ${chk} />
      ${fileIconHTML(g.src, g.title)}
      <span class="fname-text">${title}</span>${badges}
    </div>`;
  }
  if (mode === 'tiles') {
    return `<div class="fv-item tile${sel}" data-id="${esc(id)}" data-dir="${dir}">
      <input type="checkbox" ${chk} />
      ${fileIconHTML(g.src, g.title)}
      <span class="fv-tile-text"><b>${esc(f.name)}</b>${badges}<small>${loc ? esc(f.relPath) + ' · ' : ''}${meta}</small></span>
    </div>`;
  }
  if (mode === 'content') {
    return `<div class="fv-item content-row${sel}" data-id="${esc(id)}" data-dir="${dir}">
      <input type="checkbox" ${chk} />
      ${fileIconHTML(g.src, g.title)}
      <span class="fname-text">${title}</span>${badges}
      <span class="muted">${esc(fileMod(f))}</span>
      <span class="num">${f.isDir ? '' : fmtSize(f.size || 0)}</span>
    </div>`;
  }
  return `<div class="fv-item icon-item${sel}" data-id="${esc(id)}" data-dir="${dir}">
    <input type="checkbox" ${chk} />
    ${fileIconHTML(g.src, g.title)}
    <span class="fname-text">${esc(f.name)}</span>${badges}
    ${loc}
  </div>`;
}

function fileViewWrap(inner) {
  const mode = S.viewMode || 'details';
  if (mode === 'details') return inner;
  return `<div class="file-view ${esc(mode)}">${inner}</div>`;
}

function upItemHTML() {
  if ((S.viewMode || 'details') === 'details') {
    return `<tr data-up="1"><td></td><td><b>..</b> 返回上一级</td><td></td><td></td><td></td></tr>`;
  }
  return `<div class="fv-item up-item" data-up="1"><b>..</b> 返回上一级</div>`;
}

let previewSeq = 0;
let fileLoadSeq = 0;
function syncFilePanes() {
  const hide = !!(S.recycleOn);
  const det = $('detailsPane');
  const pre = $('previewPane');
  if (det) det.hidden = hide || !S.detailsPane;
  if (pre) pre.hidden = hide || !S.previewPane;
  if ($('btnView')) $('btnView').hidden = hide;
  if (hide) return;
  fillDetailsPane();
  fillPreviewPane();
}

function focusedFile() {
  const sel = selectedFiles();
  if (sel.length === 1) return sel[0];
  return null;
}

function fillDetailsPane() {
  const box = $('detailsPaneBody');
  if (!box || !S.detailsPane || S.recycleOn) return;
  const f = focusedFile();
  if (!f) {
    box.innerHTML = '<div class="pane-empty">选择一项查看详细信息</div>';
    return;
  }
  const typ = f.isDir ? '文件夹' : fileKindTitle(fileKind(f.name));
  box.innerHTML = `<div class="pane-name">${fileNameCell(f.name, !!f.isDir, '', f.fileCount)}</div>
    <div class="pane-kv"><span>类型</span><b>${esc(typ)}</b></div>
    <div class="pane-kv"><span>大小</span><b>${f.isDir ? '—' : fmtSize(f.size || 0)}</b></div>
    <div class="pane-kv"><span>修改时间</span><b>${esc(fileMod(f) || '—')}</b></div>` +
    (iAmManager() ? `<div class="pane-kv"><span>历史版本</span><b>${f.isDir ? '—' : ((f.versions || 0) + ' 个')}</b></div>` : '');
}

function fillPreviewPane() {
  const box = $('previewPaneBody');
  if (!box || !S.previewPane || S.recycleOn) return;
  const f = focusedFile();
  const seq = ++previewSeq;
  if (!f) {
    box.innerHTML = '<div class="pane-empty">选择一项预览</div>';
    return;
  }
  if (f.isDir) {
    box.innerHTML = `<div class="pane-empty">${fileNameCell(f.name, true, '', f.fileCount)}</div>`;
    return;
  }
  if (!S.driveOn && fileKind(f.name) === 'image' && f.id && typeof api().PreviewImageData === 'function') {
    box.innerHTML = '<div class="pane-empty">正在载入预览…</div>';
    api().PreviewImageData(f.id, f.name, f.size || 0).then((url) => {
      if (seq !== previewSeq) return;
      if (url) box.innerHTML = `<img class="pane-img" alt="${esc(f.name)}" src="${url}" />`;
      else showPreviewFallback(box, f);
    }).catch(() => {
      if (seq !== previewSeq) return;
      showPreviewFallback(box, f);
    });
    return;
  }
  showPreviewFallback(box, f);
}

function showPreviewFallback(box, f) {
  box.innerHTML = `<div class="pane-empty">${fileNameCell(f.name, false)}<div style="margin-top:12px"><button class="btn sm" type="button" id="btnPaneOpen">用系统程序打开</button></div></div>`;
  const b = $('btnPaneOpen');
  if (b) b.onclick = () => previewItem(f);
}

function noFileMatchMsg() {
  const kind = S.fileKind ? fileKindTitle(S.fileKind) : '';
  if (S.fileQ && kind) return `没有同时匹配「${esc(S.fileQ)}」和${kind}的文件`;
  if (kind) return `这一层没有${kind}`;
  return `没有匹配「${esc(S.fileQ)}」的文件`;
}

function syncFileTypeFilter() {
  const box = $('fileTypeFilter');
  if (!box) return;
  const counts = { image: 0, pdf: 0, zip: 0 };
  (S.files || []).forEach((f) => {
    const k = fileKind(f.name);
    if (counts[k] != null) counts[k]++;
  });
  box.querySelectorAll('button').forEach((b) => {
    const k = b.dataset.kind || '';
    b.classList.toggle('on', k === (S.fileKind || ''));
    if (k === 'image') b.textContent = counts.image ? '图片 ' + counts.image : '图片';
    else if (k === 'pdf') b.textContent = counts.pdf ? 'PDF ' + counts.pdf : 'PDF';
    else if (k === 'zip') b.textContent = counts.zip ? '压缩包 ' + counts.zip : '压缩包';
    else b.textContent = '全部';
  });
}

// ------------------------------------------------------------------ 连接状态

let stateBusy = false;
let stateProbeSeq = 0;
let viewRefreshSeq = 0;
let viewRefreshBusy = false;
let viewNeedsRefresh = true;
let scanCloudKey = '', scanCloudChecked = 0, scanCloudPending = null;
let scanCloudActive = false, scanCloudUnconfirmed = false;
function usingScanCloud(st = S.state) {
  return scanCloudActive && st?.status === 'offline' && scanCloudKey === scanSyncContextKey();
}
async function refreshScanCloud(st, force) {
  if (st.status !== 'offline' || !st.configured || typeof api().ScanCloudShares !== 'function') return false;
  const key = scanSyncContextKey();
  if (!force && scanCloudKey === key && Date.now() - scanCloudChecked < 15000) {
    if (scanCloudPending) await scanCloudPending;
    return usingScanCloud();
  }
  scanCloudKey = key;
  scanCloudChecked = Date.now();
  const seq = ++viewRefreshSeq;
  const current = () => seq === viewRefreshSeq && key === scanSyncContextKey() && S.state?.status === 'offline';
  const run = (async () => {
    const shares = await quiet(api().ScanCloudShares);
    if (!current()) return;
    const active = scanCloudActive;
    const wasUnconfirmed = scanCloudUnconfirmed;
    scanCloudUnconfirmed = !Array.isArray(shares);
    if (scanCloudUnconfirmed) {
      // A timeout is not a permission decision. The next poll repeats the
      // lookup and the gateway authorizes every new read in the meantime.
      renderOfflineStorage(st);
      return;
    }
    scanCloudActive = shares.length > 0;
    if (!scanCloudActive) {
      if (active || wasUnconfirmed) {
        ++fileLoadSeq;
        S.shares=[]; S.share=null; S.projects=[]; S.files=[]; S.selected.clear();
        renderShares(); renderProjects(); renderFiles(); applyFindBox(st); parkPlaces();
      }
      renderOfflineStorage(st);
      return;
    }
    const changed = !active || !shares.some(sh => sh.id === S.share?.id);
    if ((S.shares || []).some(old => !shares.some(sh => sh.id === old.id))) {
      S.catalogKey = '';
    }
    S.shares = shares;
    const selected = shares.find(sh => sh.id === S.share?.id);
    if (!selected) { S.scanPath = ''; S.selected.clear(); }
    S.share = selected || shares[0];
    S.project=null; S.driveOn=false; S.recycleOn=false; S.driveServerOn=false; applyDriveAvailability();
    renderShares(); renderOfflineStorage(st); applyFindBox(st);
    // Share permissions are fetched on every check, while an in-progress transfer keeps its own source.
    if (changed || force) { S.selected.clear(); await loadShareContent(); }
    if (current()) { refreshScanSyncSettings(); await syncPlaces(current, true); }
  })();
  scanCloudPending=run;
  try { await run; } finally { if (scanCloudPending===run) scanCloudPending=null; }
  return usingScanCloud();
}


async function refreshState(force) {
  if (stateBusy && !force) return;
  stateBusy = true;
  const seq = ++stateProbeSeq;
  let st;
  try {
    st = await quiet(api().GetState);
  } finally {
    if (seq === stateProbeSeq) stateBusy = false;
  }
  if (!st || seq !== stateProbeSeq) return;
  const prev = S.state ? S.state.status : null;
  const prevConfigured = S.state ? !!S.state.configured : null;
  S.state = st;
  if (scanCloudKey && (st.status !== 'offline' || scanCloudKey !== scanSyncContextKey())) {
    ++viewRefreshSeq;
    if (scanCloudActive && scanCloudKey !== scanSyncContextKey()) {
      ++fileLoadSeq;
      S.shares = []; S.share = null; S.projects = []; S.files = []; S.selected.clear();
      renderShares(); renderProjects(); renderFiles();
    }
    scanCloudActive = false; scanCloudUnconfirmed = false; scanCloudKey = ''; scanCloudChecked = 0; scanCloudPending = null;
  }
  if (scanSyncSettingsVisible() && ((!force && prev === st.status) || st.status !== 'ok')) refreshScanSyncSettings();
  if ($('titleVer') && st.version) $('titleVer').textContent = verLabel(st.version);
  applyConnUI(st);
  applyFindBox(st);
  const wasDriveShown = S.driveServerOn !== false;
  if (st.status === 'ok') S.driveServerOn = st.driveEnabled !== false;
  const showDrive = S.driveServerOn !== false;
  applyDriveAvailability();
  if (wasDriveShown && !showDrive && S.driveOn) {
    S.driveOn = false;
    S.drivePath = '';
    setDriveChrome(false);
  }

  // Cloud availability can recover without the storage connection changing state.
  // Keep checking locally; successful backend results retain their own two-minute cache.
  if ((st.status === 'ok' || st.status === 'offline') && st.configured !== false &&
      (force || cloudAvailabilityKey !== cloudContextKey() ||
       (!cloudAvailabilityBusy && Date.now() - cloudAvailabilityAt >= 15000))) {
    refreshCloudAvailability(!!force || !C.view || !C.view.available);
  }
  if (st.status === 'ok') {
    if (force || prev !== 'ok' || viewNeedsRefresh) return refreshConnectedView(force || prev !== 'ok');
    if (wasDriveShown && !showDrive) {
      if (!S.share && S.shares.length) S.share = S.shares[0];
      renderShares();
      if (S.share) await loadShareContent();
      else { renderProjects(); renderFiles(); }
    } else if (!wasDriveShown && showDrive) {
      renderShares();
    }
    return;
  }

  if (await refreshScanCloud(st, !!force || prev !== st.status)) return;
  if (seq !== stateProbeSeq) return;
  const first = prev == null;
  const leftOk = prev === 'ok';
  if (force || first || leftOk) {
    ++viewRefreshSeq;
    ++fileLoadSeq;
    viewRefreshBusy = false;
    viewNeedsRefresh = true;
    S.scanListNotice = ''; S.scanFilesNotice = '';
    S.shares = []; S.projects = []; S.files = []; S.recycleOn = false; S.recycle = [];
    renderShares(); renderProjects(); renderFiles();
    if (!(st.configured && st.status === 'offline' && scanCloudUnconfirmed && scanCloudKey === scanSyncContextKey())) parkPlaces();
  }
  if (!st.configured && (first || prevConfigured)) openConn();
}

async function refreshConnectedView(force) {
  if (viewRefreshBusy && !force) return;
  const seq = ++viewRefreshSeq;
  ++fileLoadSeq;
  const current = () => seq === viewRefreshSeq && S.state?.status === 'ok';
  viewRefreshBusy = true;
  try {
    const loaded = await loadShares(current);
    if (!current()) return;
    viewNeedsRefresh = !loaded;
    if (loaded) {
      await syncPlaces(current);
      if (current()) refreshMyRole().then(() => refreshTaskEntry());
    }
  } finally {
    if (seq === viewRefreshSeq) viewRefreshBusy = false;
  }
}

function setOfflineMask(on, title) {
  const el = $('offlineMask');
  if (!el) return;
  el.hidden = !on || S.view !== 'files';
  const t = $('offlineMaskText');
  if (t && title) t.textContent = title;
}

function renderOfflineStorage(st) {
  if (usingScanCloud(st)) {
    if (storageFrame) storageTabs.cloudAccess('available');
    $('connDot').className='dot ok'; $('connText').textContent=(connectionName(st) || '储存端') + ' · 云端';
    setOfflineMask(false);
    return;
  }
  const access = cloudAccessForStorage(st);
  const title = $('offlineMaskText');
  const cloud = $('offlineCloud');
  if (title) title.hidden = access === 'available';
  if (cloud) cloud.hidden = access !== 'available';
  if (storageFrame) storageTabs.cloudAccess(access);
  $('connDot').className = 'dot ' + (access === 'available' ? 'ok' : access === 'denied' ? 'offline' : 'wait');
  $('connText').textContent = access === 'available' ? '云端可用' :
    access === 'denied' ? connectionFailureText(st) :
    access === 'unknown' ? '暂时无法检查云端权限' : '正在检查云端权限…';
  if (access === 'denied') setOfflineMask(true, '储存端已下线');
  else setOfflineMask(true, access === 'unknown' ? '暂时无法检查云端权限' : '正在检查云端权限…');
}

function applyConnUI(st) {
  const dot = $('connDot'), txt = $('connText'), notice = $('notice');
  if (st.status === 'ok' && st.serverName) {
    S.lastConnectedServer = { host: st.host, port: st.port, name: st.serverName };
  }

  if (st.status === 'ok') {
    dot.className = 'dot ok';
    // 只显示名字和线路，不显示 IP：线路由用户端自己挑最快的
    const route = st.route === 'lan' ? ' · 局域网直连' : (st.route === 'zt' ? ' · ZeroTier' : '');
    txt.textContent = `${st.serverName || st.host}${route}`;
    notice.hidden = true;
    setOfflineMask(false);
    finishConnUI(st);
    return;
  }
  if ($('connPendingBox')) $('connPendingBox').hidden = st.status !== 'pending';
  if (st.status === 'pending') {
    const who = connectionName(st) || '储存端';
    dot.className = 'dot wait';
    txt.textContent = '等待批准';
    notice.className = 'banner warn';
    notice.textContent = `已申请使用「${who}」，等待管理员通过，请联系管理员授权。　（本机：${st.machine} / ${st.user}）`;
    if ($('connPendingText')) $('connPendingText').textContent = `已向「${who}」提交使用申请。请联系储存端管理员在「权限」里批准，通过后会自动连接。`;
    notice.hidden = false;
    setOfflineMask(false);
    finishConnUI(st);
    return;
  }
  if (st.configured && st.status === 'offline') {
    notice.hidden = true;
    renderOfflineStorage(st);
    finishConnUI(st);
    return;
  }
  dot.className = 'dot bad';
  txt.textContent = '未连接';
  notice.className = 'banner err';
  notice.textContent = st.message + `　（本机：${st.machine} / ${st.user}）`;
  notice.hidden = false;
  setOfflineMask(false);
  finishConnUI(st);
}

function peerWatchOn(st) {
  st = st || S.state;
  if (!st || !st.configured) return false;
  return st.status === 'ok' || st.status === 'pending' || st.status === 'offline';
}

function samePeer(host, port, otherHost, otherPort) {
  const p1 = parseInt(port, 10) || 7820;
  const p2 = parseInt(otherPort, 10) || 7820;
  return String(host || '') === String(otherHost || '') && p1 === p2;
}

function connectionName(st) {
  if (!st) return '';
  if (st.serverName) return st.serverName;
  const last = S.lastConnectedServer;
  if (last && samePeer(last.host, last.port, st.host, st.port)) return last.name;
  return st.host || '';
}

function connectionFailureText(st) {
  const name = connectionName(st);
  return name ? `储存端已下线（${name}）` : '储存端已下线';
}

function hideConnMenu() {
  if ($('connMenu')) $('connMenu').hidden = true;
}

function finishConnUI(st) {
  if (storageFrame) return;
  if (!peerWatchOn(st)) {
    S.others = [];
    stopPeerPoll();
  } else {
    startPeerPoll();
  }
  renderConnPeers();
}

function startPeerPoll() {
  if (peerPoll) return;
  peerPoll = setInterval(scanPeers, 30000);
  scanPeers();
}

function stopPeerPoll() {
  if (peerPoll) {
    clearInterval(peerPoll);
    peerPoll = null;
  }
}

async function scanPeers() {
  if (!peerWatchOn() || peerBusy || connBusy) return;
  if (S.view === 'settings' && S.setTab === 'conn') return;
  if (typeof api().Discover !== 'function') return;
  peerBusy = true;
  // 新版：连过的 + 网里找得到的，按储存端身份合并，界面只认名字
  const servers = typeof api().ServerList === 'function' ? await quiet(api().ServerList) : null;
  const list = Array.isArray(servers) ? null : await quiet(api().Discover);
  peerBusy = false;
  if (!peerWatchOn()) return;
  const cur = S.state || {};
  if (Array.isArray(servers)) {
    S.others = servers.filter((s) => !s.current).map((s) => ({
      installId: s.installId, serverName: s.name, host: s.host, apiPort: s.port,
      online: !!s.online, discovered: !!s.discovered, known: !!s.known, version: s.version,
    }));
  } else {
    const rows = Array.isArray(list) ? list : [];
    S.others = rows.filter((s) => !samePeer(cur.host, cur.port, s.host, s.apiPort))
      .map((s) => ({ ...s, discovered: true }));
  }
  renderConnPeers();
}

function peerSub(s) {
  const parts = [];
  if (s.online) parts.push('在线');
  else if (s.discovered) parts.push('已发现');
  else if (s.known) parts.push('未验证');
  if (s.known === false) parts.push('首次连接需管理员批准');
  if (s.version) parts.push(verLabel(s.version));
  return parts.join(' · ');
}

function renderConnPeers() {
  const others = S.others || [];
  const more = $('connOthers');
  const btn = $('connText');
  const menu = $('connMenu');
  const on = others.length > 0 && peerWatchOn();
  if (btn) btn.classList.toggle('on', on);
  if (more) {
    more.hidden = !on;
    more.textContent = on ? ('还有 ' + others.length + ' 台') : '';
  }
  if (!menu) return;
  if (!on) {
    menu.hidden = true;
    menu.innerHTML = '';
    return;
  }
  const cur = S.state || {};
  const curName = connectionName(cur) || '当前';
  const route = cur.route === 'lan' ? '局域网直连' : (cur.route === 'zt' ? 'ZeroTier' : '');
  const curLine = `<button type="button" class="cur" disabled>${esc(curName)}<span class="sub">当前${route ? ' · ' + route : ''}</span></button>`;
  // 不显示 IP：用户只认名字，线路由用户端自己挑最快的
  const rest = others.map((s) => `<button type="button" data-id="${esc(s.installId || '')}" data-host="${esc(s.host)}" data-port="${s.apiPort || 7820}" data-name="${esc(s.serverName || s.host)}">${esc(s.serverName || s.host)}<span class="sub">${esc(peerSub(s))}</span></button>`).join('');
  menu.innerHTML = curLine + rest;
  menu.querySelectorAll('button[data-host]').forEach((b) => {
    b.onclick = (e) => {
      e.stopPropagation();
      hideConnMenu();
      if (b.dataset.id && typeof api().SwitchServer === 'function') {
        switchServer(b.dataset.id, b.dataset.host, b.dataset.port, b.dataset.name);
      } else {
        connectTo(b.dataset.host, b.dataset.port, b.dataset.name);
      }
    };
  });
}

function toggleConnMenu(e) {
  if (e) e.stopPropagation();
  const menu = $('connMenu');
  if (!menu || !$('connText') || !$('connText').classList.contains('on')) return;
  $('scanFolderMenu').hidden = true;
  menu.hidden = !menu.hidden;
}

let findIdx = 0;
let findOpen = false;
let findState = newFindState();

function newFindState() {
  return { request: null, error: false, projects: new Map(), pending: new Set(),
    roots: new Set(), visible: [], remote: false, query: '', rev: 0, timer: 0, refreshing: false };
}

function hideFindMenu() {
  findOpen = false;
  if ($('findMenu')) $('findMenu').hidden = true;
}

function findPath(it) {
  if (!it) return '';
  if (it.kind === 'drive') return ['我的网盘', it.rel, it.name].filter(Boolean).join(' / ');
  if (it.kind === 'scan') return [it.shareName, it.rel, it.name].filter(Boolean).join(' / ');
  return [it.shareName, it.type, it.projectRoot ? '' : it.projectName, it.category, it.rel, it.name].filter(Boolean).join(' / ');
}

function filterFind(q) {
  q = String(q || '').trim().toLowerCase();
  if (!q) return [];
  const ranked = [[], [], [], []];
  const seen = new Set();
  const add = (it) => {
    const name = String(it.name || '').toLowerCase();
    let rank;
    if (name === q) rank = 0;
    else if (name.startsWith(q)) rank = 1;
    else if (name.includes(q)) rank = 2;
    else if (findPath(it).toLowerCase().includes(q)) rank = 3;
    else return;
    const key = JSON.stringify([it.kind, it.shareId || '', it.projectId || '', it.category || '',
      it.rel || '', it.name, !!it.isDir, !!it.projectRoot]);
    if (seen.has(key)) return;
    seen.add(key);
    ranked[rank].push(it);
  };
  for (const it of S.catalog || []) add(it);
  for (const it of findState.visible) if (S.shares.some((share) => share.id === it.shareId)) add(it);
  for (const share of S.shares || []) {
    if (isScanShare(share)) continue;
    for (const p of findState.projects.get(share.id) || []) {
      if (!p.id || !p.name || findState.roots.has(JSON.stringify([share.id, p.id]))) continue;
      add({ kind: 'project', shareId: share.id, shareName: share.name, projectId: p.id,
        projectName: p.name, type: p.type, name: p.name, isDir: true, projectRoot: true });
    }
  }
  const hits = [];
  for (const group of ranked) {
    group.sort((a, b) => Number(!!b.isDir) - Number(!!a.isDir) || natCmp(findPath(a), findPath(b)));
    hits.push(...group.slice(0, 30 - hits.length));
    if (hits.length === 30) break;
  }
  return hits;
}

function applyFindBox(st) {
  const box = $('findBox');
  const cloud = usingScanCloud(st);
  const on = cloud || !!(st && st.status === 'ok' && (st.catalogQuery || st.catalogRev > 0));
  if (box) box.hidden = !on;
  const key = on ? (st.host || '') + ':' + (st.port || '') + (cloud ? ':cloud:' + scanCloudKey : '') : '';
  const remote = cloud || !!st?.catalogQuery;
  if (S.catalogKey !== key || !on || findState.remote !== remote) {
    clearTimeout(findState.timer);
    S.catalogKey = key;
    S.catalog = [];
    S.catalogRev = 0;
    findState = newFindState();
    findState.remote = remote;
    hideFindMenu();
  }
  if (!on) return;
  if (remote) {
    findState.rev = st.catalogRev || 0;
    const wasRefreshing = findState.refreshing;
    findState.refreshing = !!st.catalogRefreshing;
    scheduleFindQuery();
    if (wasRefreshing !== findState.refreshing) renderFind();
  } else if (st.catalogRev !== S.catalogRev && !findState.request) {
    loadFindCatalog(st.catalogRev);
  }
}

async function loadFindCatalog(rev) {
  const state = findState;
  state.error = false;
  const request = quiet(api().SearchCatalog);
  state.request = request;
  renderFind();
  const resp = await request;
  if (state !== findState) return;
  state.request = null;
  if (!resp || !Array.isArray(resp.items)) {
    state.error = true;
  } else {
    S.catalog = resp.items;
    S.catalogRev = resp.rev || rev;
    state.roots = new Set(resp.items.filter((it) => it.projectRoot)
      .map((it) => JSON.stringify([it.shareId, it.projectId])));
  }
  renderFind();
}

function scheduleFindQuery(refresh = false) {
  const state = findState;
  if (!state.remote || !findOpen) return;
  const query = $('findQ').value.trim();
  const changed = state.query !== query;
  if (!changed && (state.timer || state.request || (!refresh && !state.error && state.queryRev === state.rev))) return;
  clearTimeout(state.timer);
  state.timer = 0;
  state.request = null;
  state.query = query;
  state.queryRev = state.rev;
  state.error = false;
  if (changed) {
    state.roots.clear();
    S.catalog = [];
  }
  if (!query) return;
  const revision = state.rev;
  state.timer = setTimeout(async () => {
    state.timer = 0;
    const request = quiet(usingScanCloud() ? api().ScanCloudFind : api().SearchCatalogFor, query, refresh);
    state.request = request;
    const resp = await request;
    if (state !== findState || state.request !== request) return;
    state.request = null;
    if (!resp || !Array.isArray(resp.items)) {
      state.error = true;
    } else {
      S.catalog = resp.items;
      state.queryRev = typeof resp.rev === 'number' ? resp.rev : revision;
      state.refreshing = !!resp.refreshing;
    }
    renderFind();
  }, 250);
}

function rememberFindVisible(base, rel, entries) {
  findState.visible = entries.filter((entry) => entry.name).map((entry) => ({
    ...base, rel: entry.relPath ? joinScanPath(rel, entry.relPath) : rel,
    name: entry.name, isDir: !!entry.isDir, fileId: entry.id,
  }));
  renderFind();
}

function rememberFindProjects(state, shareId, projects) {
  if (state !== findState || !Array.isArray(projects)) return;
  state.projects.set(shareId, projects);
  renderFind();
}

function loadFindProjects() {
  const state = findState;
  if (!S.catalogKey || !findOpen || !$('findQ')?.value.trim() || state.roots.size) return;
  for (const share of S.shares || []) {
    if (state.pending.size >= 3) return;
    if (isScanShare(share) || state.projects.has(share.id) || state.pending.has(share.id)) continue;
    state.pending.add(share.id);
    quiet(api().Projects, share.id).then((projects) => {
      if (state !== findState) return;
      state.pending.delete(share.id);
      if (Array.isArray(projects) || !state.projects.has(share.id)) {
        state.projects.set(share.id, projects || []);
      }
      loadFindProjects();
      renderFind();
    });
  }
}

function renderFind() {
  const menu = $('findMenu');
  const input = $('findQ');
  if (!menu || !input) return;
  if (!findOpen || !input.value.trim() || $('findBox').hidden) {
    menu.hidden = true;
    menu.innerHTML = '';
    return;
  }
  const hits = filterFind(input.value);
  if (!hits.length) {
    const status = findState.error ? '搜索暂时无法完成，正在等待重试。' :
      findState.refreshing ? '正在更新索引，结果会自动刷新…' :
      (findState.timer || findState.request || findState.pending.size || (findState.remote && findState.rev === 0))
        ? '正在查找文件和文件夹…' : '没有找到匹配的文件或文件夹。';
    menu.innerHTML = `<div class="find-status" role="status">${status}</div>`;
    menu.hidden = false;
    return;
  }
  if (findIdx >= hits.length) findIdx = hits.length - 1;
  if (findIdx < 0) findIdx = 0;
  menu.innerHTML = hits.map((it, i) => `<button type="button" data-i="${i}" class="${i === findIdx ? 'on' : ''}">${esc(it.name)}<span class="sub">${it.isDir ? '文件夹 · ' : ''}${esc(findPath(it))}</span></button>`).join('');
  if (findState.refreshing) {
    menu.insertAdjacentHTML('beforeend', '<div class="find-status" role="status">正在更新索引，结果会自动刷新…</div>');
  }
  menu.hidden = false;
  menu.querySelectorAll('button').forEach((b) => {
    b.onclick = (e) => {
      e.stopPropagation();
      openFindHit(hits[Number(b.dataset.i)]);
    };
  });
}

async function openFindHit(hit) {
  hideFindMenu();
  if ($('findQ')) $('findQ').value = '';
  if (!hit) return;
  S.scanSyncView = null;
  setView('files');
  S.recycleOn = false;
  S.selected.clear();
  S.fileQ = '';
  if ($('fileQ')) $('fileQ').value = '';
  if (hit.kind === 'scan') {
    const share = (S.shares || []).find((s) => s.id === hit.shareId);
    if (!share) return toast('找不到这个共享', true);
    S.driveOn = false;
    S.share = share;
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.scanPath = hit.isDir ? joinScanPath(hit.rel, hit.name) : (hit.rel || '');
    renderShares();
    await loadScan();
    if (!hit.isDir && hit.fileId) {
      S.selected.add(hit.fileId);
      renderFiles();
    }
    return;
  }
  if (hit.kind === 'drive') {
    S.driveOn = true;
    S.share = null;
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.scanPath = '';
    S.drivePath = hit.isDir ? joinScanPath(hit.rel, hit.name) : (hit.rel || '');
    renderShares();
    await loadDriveFiles();
    if (!hit.isDir && hit.fileId) {
      S.selected.add(hit.fileId);
      renderDriveFiles();
    }
    return;
  }
  const share = (S.shares || []).find((s) => s.id === hit.shareId);
  if (!share) return toast('找不到这个共享', true);
  S.driveOn = false;
  S.share = share;
  S.scanPath = '';
  S.project = { id: hit.projectId };
  S.category = hit.category || '';
  S.catPath = hit.isDir ? '' : (hit.rel || '');
  if (hit.isDir && !hit.projectRoot) enterProjectDir({ name: hit.name, relPath: hit.rel });
  renderShares();
  await loadProjects();
  if (!hit.isDir) {
    const files = S.files || [];
    const file = files.find((f) => !f.isDir && f.id === hit.fileId) || files.find((f) => !f.isDir && f.name === hit.name);
    if (file) {
      S.selected.add(file.id);
      renderFiles();
    }
  }
}

// ------------------------------------------------------------------ 第 1 层：共享

async function loadShares(current) {
  const list = await quiet(api().Shares);
  if (!current() || !list) return false;
  S.shares = list;
  loadFindProjects();
  // 之前选中的共享还在就保持，避免刷新后跳回第一个
  if (S.share) S.share = list.find((x) => x.id === S.share.id) || null;
  if (!S.share && list.length) S.share = list[0];
  renderShares();
  refreshScanSyncSettings();
  if (S.recycleOn) {
    await loadRecycle();
    return true;
  }
  if (S.driveOn) {
    renderShares();
    await loadDriveFiles();
    return true;
  }
  return (await loadShareContent()) !== false;
}

function isScanShare(s) {
  return !!(s && s.kind === 'scan');
}

let scanSyncKey = '';
let scanSyncSettings = new Map();
let scanSyncLoadSeq = 0;
let scanSyncBusy = false;
let scanSyncHTML = '';
const scanSyncRuleTabs = new Map();
let scanSyncLocationFocus = null;

function scanSyncContextKey() {
  const user = S.account?.loggedIn ? S.account.user : null;
  return JSON.stringify([cloudContextKey(), user?.id || user?.email || user?.username || '']);
}

function scanSyncAvailable() {
  return typeof api().ScanSyncSettings === 'function' && typeof api().SetScanSyncTarget === 'function' &&
    typeof api().SetScanFolderSync === 'function' && typeof api().PickScanSyncDirectory === 'function';
}

function canScanSync(share) {
  return scanSyncAvailable() && isScanShare(share) && !!share.canDownload;
}

function scanSyncShare(id) {
  return scanSyncKey === scanSyncContextKey() ? scanSyncSettings.get(id) : undefined;
}

function scanSyncSettingsVisible() {
  return S.view === 'settings' && S.setTab === 'scanSync';
}

function scanSyncRules(setting, kind = 'folders') {
  return new Map(Object.entries(setting?.[kind] || {}).map(([path, enabled]) => [path.toLowerCase(), enabled]));
}

function scanSyncRule(rules, path) {
  let rel = path.toLowerCase();
  while (true) {
    if (rules.has(rel)) return { path: rel, enabled: rules.get(rel) };
    if (!rel) return null;
    rel = parentScanPath(rel);
  }
}

function scanSyncFileEnabled(path, fileRules, folderRules) {
  return fileRules.get(path.toLowerCase()) ?? !!scanSyncRule(folderRules, parentScanPath(path))?.enabled;
}

function scanEntryPath(f) {
  const dir = f.relPath ? joinScanPath(S.scanPath, f.relPath) : S.scanPath;
  return joinScanPath(dir, f.name);
}

function localScanFileTarget(f) {
  if (!f || f.isDir || S.driveOn || S.recycleOn || !canScanSync(S.share)) return null;
  const shareId = S.share.id;
  const folder = S.scanPath;
  const context = scanSyncContextKey();
  return {
    shareId, path: scanEntryPath(f),
    current: () => S.view === 'files' && !S.driveOn && !S.recycleOn && canScanSync(S.share) &&
      S.share.id === shareId && S.scanPath === folder && scanSyncContextKey() === context,
  };
}

function scanSyncFolderStatus(setting) {
  if (setting?.running) return [' running', '正在同步'];
  if (setting?.error || setting?.conflicts > 0) return [' pending', '同步有待处理'];
  if (setting?.lastSync) return [' done', '同步完成'];
  return [' pending', '等待同步'];
}

function scanSyncMark(rules, path, setting) {
  if (!rules) return '';
  const [cls, label] = scanSyncRule(rules, path)?.enabled ? scanSyncFolderStatus(setting) : ['', '未开启同步'];
  return `<span class="scan-sync-mark${cls}" title="${label}" aria-label="${label}" role="img">
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M20 7v5h-5M4 17v-5h5M20 12a8 8 0 0 0-13.5-5.8M4 12a8 8 0 0 0 13.5 5.8"/>
    </svg>
  </span>`;
}

function scanSyncMarkKey(setting) {
  return JSON.stringify([setting?.localRoot, setting?.folders, setting?.files, setting?.lastSync,
    setting?.downloaded, setting?.removed, ...scanSyncFolderStatus(setting)]);
}

async function refreshScanSyncSettings() {
  if (!scanSyncAvailable()) return;
  const key = scanSyncContextKey();
  const seq = ++scanSyncLoadSeq;
  let list;
  try {
    list = await api().ScanSyncSettings();
  } catch (e) {
    if (seq === scanSyncLoadSeq && key === scanSyncContextKey() && scanSyncSettingsVisible()) {
      renderScanSyncSettings(String(e?.message || e));
    }
    return;
  }
  if (seq !== scanSyncLoadSeq || key !== scanSyncContextKey()) return;
  const shareId = S.share?.id;
  const oldMarkKey = scanSyncMarkKey(scanSyncSettings.get(shareId));
  const oldKey = scanSyncKey;
  scanSyncSettings = new Map((Array.isArray(list) ? list : []).map((setting) => [setting.shareId, setting]));
  scanSyncKey = key;
  if (scanSyncSettingsVisible()) renderScanSyncSettings();
  if (canScanSync(S.share) && !S.driveOn && !S.recycleOn &&
      (oldKey !== key || oldMarkKey !== scanSyncMarkKey(scanSyncShare(shareId)))) {
    renderProjects();
    renderFiles();
  }
}

function scanSyncSettingsCard(id) {
  return [...$('scanSyncList').querySelectorAll('[data-share-id]')].find((card) => card.dataset.shareId === id);
}

function renderScanSyncSettings(error = '') {
  const el = $('scanSyncList');
  const ready = scanSyncKey === scanSyncContextKey();
  const configured = ready ? scanSyncSettings : new Map();
  const downloadable = new Map(S.shares.filter(canScanSync).map((share) => [share.id, share.name]));
  const shares = new Map(downloadable);
  configured.forEach((setting, id) => {
    if (!shares.has(id)) shares.set(id, setting.name || id);
  });
  const online = S.state?.status === 'ok' || usingScanCloud();
  const fileSyncSupported = typeof api().SetScanFileSync === 'function';
  let canRun = false;
  let html = '';
  if (error) html += `<p class="scan-sync-branch-status err" role="status">${esc(error)}</p>`;
  if (!scanSyncAvailable()) {
    html += '<p class="hint">当前版本不支持下载同步。</p>';
  } else if (!S.account?.loggedIn) {
    html += '<p class="hint">请先登录本站账号，再设置下载同步。</p>';
  } else if (!ready && !error) {
    html += '<p class="hint" role="status">正在读取同步设置…</p>';
  } else if (!shares.size) {
    html += `<p class="hint">${online ? '当前没有可下载的扫描共享。' : '连接储存端后可设置扫描共享。'}</p>`;
  } else {
    shares.forEach((name, id) => {
      const setting = configured.get(id) || {};
      const canStart = online && downloadable.has(id);
      const localRoot = setting.localRoot || '';
      const folders = setting.folders || {};
      const files = setting.files || {};
      const active = Object.values(folders).some(Boolean) || Object.values(files).some(Boolean);
      canRun ||= canStart && active;
      const rootEnabled = !!folders[''];
      const fileTab = fileSyncSupported && scanSyncRuleTabs.get(id) === 'files';
      const rules = fileTab ? files : folders;
      const children = Object.keys(rules).filter(Boolean).sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }));
      const lastSync = setting.lastSync ? new Date(setting.lastSync) : null;
      const time = lastSync && Number.isFinite(lastSync.getTime()) ? lastSync.toLocaleString('zh-CN', { hour12: false }) : '';
      const summary = setting.running ? '正在同步…' : active && !online ? '等待连接储存端' :
        active && !canStart ? '共享当前不可访问' : time ?
          `最近同步 ${time} · 下载 ${setting.downloaded || 0} · 清除 ${setting.removed || 0}` :
          active ? '等待首次同步' : '';
      const conflicts = setting.conflicts > 0 ? ` · 已保留 ${setting.conflicts} 个有冲突的本机文件` : '';
      html += `<section class="scan-sync-card" data-share-id="${esc(id)}">
        <h3>${esc(name)}</h3>
        <div class="row">
          <input type="text" class="mono scan-sync-folder" value="${esc(localRoot)}" readonly aria-label="${esc(name)}的本机同步位置" placeholder="未选择本机位置">
          <button class="btn sm" type="button" data-action="pick">${localRoot ? '更改位置' : '选择位置'}</button>
          ${localRoot ? '<button class="btn sm" type="button" data-action="open">打开</button>' : ''}
        </div>
        <div class="row">
          <label class="chk"><input type="checkbox" data-action="keep" ${setting.keepDeleted ? 'checked' : ''} ${localRoot ? '' : 'disabled'}> 储存端删除文件时，保留本机副本</label>
        </div>
        ${summary ? `<span class="scan-sync-branch-status">${esc(summary + conflicts)}</span>` : ''}
        ${setting.notice ? `<span class="scan-sync-branch-status">${esc(setting.notice)}</span>` : ''}
        ${setting.error ? `<span class="scan-sync-branch-status err" role="status">${esc(setting.error)}</span>` : ''}
        ${fileSyncSupported ? `<div class="scan-sync-rule-tabs" role="group" aria-label="${esc(name)}的同步分类">
          <button class="btn sm" type="button" data-action="rule-tab" data-rule-kind="folders" aria-pressed="${!fileTab}">文件夹同步</button>
          <button class="btn sm" type="button" data-action="rule-tab" data-rule-kind="files" aria-pressed="${fileTab}">文件同步</button>
        </div>` : ''}
        ${fileTab ? '' : `<div class="row">
          <label class="chk"><input type="checkbox" data-action="root" ${rootEnabled ? 'checked' : ''} ${rootEnabled || (canStart && localRoot) ? '' : 'disabled'}> 同步整个共享</label>
        </div>`}
        ${children.length ? `<div class="scan-sync-branches">${children.map((rel) => `
          <div class="scan-sync-branch">
            <div class="scan-sync-branch-text">${esc(rel)}
              <span class="scan-sync-branch-status">${rules[rel] ? '已开启同步' : '已停止同步'}</span>
            </div>
            <button class="btn sm" type="button" data-action="branch" data-rule-kind="${fileTab ? 'files' : 'folders'}" data-path="${esc(rel)}" ${rules[rel] || (canStart && localRoot) ? '' : 'disabled'}>${rules[rel] ? '停止同步' : '继续同步'}</button>
          </div>`).join('')}</div>` : fileTab ? '<p class="hint scan-sync-rule-empty">尚未设置单独同步的文件。</p>' : ''}
      </section>`;
    });
  }
  if (canRun && typeof api().RunScanSync === 'function') {
    html += '<div><button class="btn sm" type="button" data-action="run">立即同步</button></div>';
  }
  if (html !== scanSyncHTML) {
    scanSyncHTML = html;
    el.innerHTML = html;
  }
  if (scanSyncLocationFocus?.key === scanSyncContextKey() && scanSyncSettingsVisible()) {
    const button = scanSyncSettingsCard(scanSyncLocationFocus.id)?.querySelector('[data-action="pick"]');
    if (button) {
      scanSyncLocationFocus = null;
      button.scrollIntoView?.({ block: 'nearest' });
      button.focus();
    }
  }
}

async function mutateScanSync(action) {
  if (scanSyncBusy) return;
  const key = scanSyncContextKey();
  scanSyncBusy = true;
  try {
    await action(() => key === scanSyncContextKey());
  } catch (e) { /* call 已显示错误 */ }
  finally {
    try { await refreshScanSyncSettings(); }
    finally { scanSyncBusy = false; }
  }
}

function toggleScanSyncRule(id, path, kind, enabled) {
  if (!S.account?.loggedIn) {
    toast('请先登录本站账号，再开启下载同步', true);
    return;
  }
  return mutateScanSync(async (current) => {
    if (scanSyncKey !== scanSyncContextKey()) await refreshScanSyncSettings();
    if (!current()) return;
    const setting = scanSyncShare(id);
    if (enabled === undefined) {
      const folders = scanSyncRules(setting);
      enabled = kind === 'files' ? !scanSyncFileEnabled(path, scanSyncRules(setting, 'files'), folders) : !scanSyncRule(folders, path)?.enabled;
    }
    if (enabled && !setting?.localRoot) {
      scanSyncRuleTabs.set(id, kind);
      scanSyncLocationFocus = { id, key: scanSyncContextKey() };
      setView('settings', 'scanSync');
      toast('请先为此共享选择本机同步位置');
      return;
    }
    const setRule = kind === 'files' ? api().SetScanFileSync : api().SetScanFolderSync;
    await call(setRule, id, path, enabled);
    toast(enabled ? '已开启下载同步' : '已停止同步，已下载的文件继续保留');
  });
}

function applyScanSyncMenu(menu, path, kind = 'folders') {
  const sync = menu.querySelector('[data-act="sync"]');
  const local = menu.querySelector('[data-act="open-local"]');
  sync.hidden = path === null;
  local.hidden = true;
  if (sync.hidden) return;
  const shareId = S.share.id;
  const scanPath = S.scanPath;
  const key = scanSyncContextKey();
  const setting = scanSyncShare(shareId);
  const folders = scanSyncRules(setting);
  const enabled = kind === 'files' ? scanSyncFileEnabled(path, scanSyncRules(setting, 'files'), folders) : scanSyncRule(folders, path)?.enabled;
  sync.textContent = enabled ? '停止同步' : '下载并同步';
  local.hidden = kind === 'files' || !enabled || !setting?.localRoot || typeof api().OpenScanSyncFolder !== 'function';

  const current = () => key === scanSyncContextKey() && S.share?.id === shareId &&
    S.scanPath === scanPath && !S.driveOn && !S.recycleOn && canScanSync(S.share);
  const close = menu.id === 'fileMenu' ? hideFileMenu : () => { menu.hidden = true; };
  sync.onclick = () => {
    close();
    if (current()) toggleScanSyncRule(shareId, path, kind);
  };
  local.onclick = () => {
    if (local.hidden) return;
    close();
    if (current()) call(api().OpenScanSyncFolder, shareId, path).catch(() => {});
  };
}

function openScanFolderMenu(name, e) {
  const share = S.share;
  if (!share || (!canScanSync(share) && !share.canUpload)) return;
  hideMenus();
  const menu = $('scanFolderMenu');
  menu.querySelector('[data-act="list-synced"]').hidden = true;
  const path = joinScanPath(S.scanPath, name);
  const key = scanSyncContextKey();
  const current = () => key === scanSyncContextKey() && S.share?.id === share.id && path === joinScanPath(S.scanPath, name);
  applyScanSyncMenu(menu, canScanSync(share) ? path : null);
  const rename = menu.querySelector('[data-act="rename"]');
  rename.hidden = !share.canUpload;
  rename.onclick = () => {
    menu.hidden = true;
    if (current()) renameItem({ name, isDir: true }).catch(() => {});
  };
  placeMenu(menu, e);
}

function openScanShareMenu(share, e) {
  hideMenus();
  if (!canScanSync(share) || typeof api().OpenScanSyncFolder !== 'function') return;
  e.preventDefault();
  const key = scanSyncContextKey();
  const menu = $('scanFolderMenu');
  applyScanSyncMenu(menu, null);
  menu.querySelector('[data-act="rename"]').hidden = true;
  const list = menu.querySelector('[data-act="list-synced"]');
  list.hidden = false;
  list.onclick = () => {
    menu.hidden = true;
    if (key === scanSyncContextKey()) browseShare(share.id, true);
  };
  placeMenu(menu, e);
}

function currentScanSyncView() {
  const view = S.scanSyncView;
  if (view && view.shareId === S.share?.id && view.key === scanSyncContextKey() && canScanSync(S.share)) return view;
  return null;
}

function renderSyncedFolders(view, el) {
  const setting = scanSyncShare(view.shareId);
  const rules = scanSyncRules(setting);
  const paths = Object.entries(setting?.folders || {}).filter(([, enabled]) => enabled).map(([path]) => path);
  paths.sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }));
  const items = paths.filter((path) => matchName(path || '整个共享', view.query));
  if (!items.length) {
    el.innerHTML = `<div class="empty">${paths.length ? '没有匹配的同步文件夹' : '此共享还没有开启同步的文件夹'}</div>`;
    return;
  }
  el.innerHTML = items.map((path) => `<button type="button" class="item scan-sync-folder-link" data-synced-path="${esc(path)}">
    <span class="scan-folder-label"><span>${esc(path || '整个共享')}</span>${scanSyncMark(rules, path, setting)}</span>
  </button>`).join('');
  el.querySelectorAll('[data-synced-path]').forEach((button) => {
    button.onclick = () => {
      if (currentScanSyncView() === view) call(api().OpenScanSyncFolder, view.shareId, button.dataset.syncedPath).catch(() => {});
    };
  });
}

async function loadShareContent() {
  if (isScanShare(S.share)) {
    S.project = null;
    S.category = '';
    S.catPath = '';
    return loadScan();
  }
  S.scanPath = '';
  await loadProjects();
}

function shareCanCreate(s) {
  if (!s || !s.canUpload) return false;
  if (Object.prototype.hasOwnProperty.call(s, 'canCreateProject')) return !!s.canCreateProject;
  return true;
}

function shareCanDelete(s) {
  if (!s) return false;
  if (Object.prototype.hasOwnProperty.call(s, 'canDelete')) return !!s.canDelete;
  return !!s.canUpload;
}

function shareCanMove(s) {
  if (!s || s.kind === 'scan') return false;
  return !!s.canMove;
}

function sharePermText(s) {
  const parts = [];
  if (s.kind === 'scan') parts.push('扫描');
  if (s.canUpload) parts.push(s.kind === 'scan' ? '可上传/建夹/改名' : '可上传');
  if (s.canDownload) parts.push('可下载');
  if (shareCanDelete(s)) parts.push('可删除');
  if (shareCanMove(s)) parts.push('可移动');
  return parts.length ? parts.join(' · ') : '无权限';
}

function applyDriveAvailability() {
  const on = S.driveServerOn !== false;
  if ($('driveEntry')) $('driveEntry').hidden = !on;
  const tab = document.querySelector('#setTabs [data-set="drive"]');
  if (tab) tab.hidden = !on;
  if (!on && $('set-drive') && !$('set-drive').hidden) showSettingsTab('window');
}

function renderShares() {
  const el = $('shareList');
  const canPlace = !!(S.account && S.account.loggedIn);
  bindDriveEntry();
  if ($('driveEntry')) {
    $('driveEntry').hidden = S.driveServerOn === false;
    $('driveEntry').classList.toggle('on', !!S.driveOn && !S.recycleOn && S.driveServerOn !== false);
  }
  if (!S.shares.length) {
    el.innerHTML = '<div class="empty">没有可访问的共享<br><span style="font-size:12px">' +
      '请让管理员在储存端给你开权限</span></div>';
    if ($('btnRecycle')) $('btnRecycle').classList.toggle('on', !!S.recycleOn);
    return;
  }
  el.innerHTML = S.shares.map((s) => {
    const on = !!S.placeByID[s.id];
    const pin = canPlace
      ? `<button type="button" class="place-tog${on ? ' on' : ''}${S.placeAlert ? ' bad' : ''}" data-place="${esc(s.id)}" title="${S.placeAlert || (on ? '已在此电脑显示，点击取消' : '挂到此电脑的网络位置')}">此电脑</button>`
      : '';
    return `
    <div class="item share-item${!S.recycleOn && S.share && s.id === S.share.id ? ' on' : ''}" data-id="${esc(s.id)}">
      <div class="share-main">${esc(s.name)}<div class="meta">${sharePermText(s)}</div></div>
      <div class="share-place">${pin}${usingScanCloud() ? '<span class="scan-cloud-badge">云端</span>' : ''}</div>
    </div>`;
  }).join('');
  el.querySelectorAll('.item[data-id]').forEach((d) => {
    d.onclick = () => browseShare(d.dataset.id);
    d.oncontextmenu = (e) => openScanShareMenu(S.shares.find((x) => x.id === d.dataset.id), e);
  });
  el.querySelectorAll('[data-place]').forEach((b) => {
    b.onclick = async (e) => {
      e.stopPropagation();
      if (typeof api().SetShareNetworkPlace !== 'function') return;
      const id = b.dataset.place;
      const r = await call(api().SetShareNetworkPlace, id, !S.placeByID[id]);
      applyPlaceStatus(r);
      if (r && r.message) toast(r.message, !!r.warning);
    };
  });
  if ($('btnRecycle')) $('btnRecycle').classList.toggle('on', !!S.recycleOn);
}

async function browseShare(id, syncedFolders = false) {
  const share = S.shares.find((x) => x.id === id);
  if (!share || (syncedFolders && !canScanSync(share))) return;
  S.scanSyncView = syncedFolders ? { shareId: id, key: scanSyncContextKey(), query: '' } : null;
  if (syncedFolders && !S.driveOn && !S.recycleOn && S.share?.id === id) {
    renderProjects();
    return;
  }
  if (syncedFolders) {
    S.fileQ = '';
    $('fileQ').value = '';
  }
  S.driveOn = false;
  S.share = share;
  S.recycleOn = false; S.recycle = [];
  S.project = null; S.category = ''; S.scanPath = ''; S.catPath = ''; S.selected.clear();
  setView('files');
  renderShares();
  await loadShareContent();
}

function bindDriveEntry() {
  const btn = $('driveEntry');
  if (!btn || btn._bound) return;
  btn._bound = true;
  btn.onclick = async () => {
    if (S.driveServerOn === false) return;
    S.scanSyncView = null;
    S.driveOn = true;
    S.drivePath = '';
    S.share = null;
    S.recycleOn = false; S.recycle = [];
    S.project = null; S.category = ''; S.scanPath = ''; S.catPath = ''; S.selected.clear();
    setView('files');
    renderShares();
    await loadDriveFiles();
  };
}

function setDriveChrome(on) {
  const proj = document.querySelector('.col.projects');
  if (proj) proj.hidden = !!on;
  document.body.classList.toggle('drive-mode', !!on);
  if ($('driveEntry')) {
    $('driveEntry').hidden = S.driveServerOn === false;
    $('driveEntry').classList.toggle('on', !!on && !S.recycleOn && S.driveServerOn !== false);
  }
  if ($('btnZip')) $('btnZip').hidden = !!on;
  if (on) {
    setRecycleChrome(false);
    if ($('btnMove')) $('btnMove').hidden = true;
    if ($('fileTypeFilter')) $('fileTypeFilter').hidden = true;
  }
}

async function loadDriveFiles() {
  if (typeof api().DriveList !== 'function') {
    S.drive = { files: [], used: 0, quota: 0, message: '当前用户端过旧，请检查更新' };
    return renderDriveFiles();
  }
  try {
    const r = await call(api().DriveList);
    S.drive = {
      files: (r && r.files) || [],
      used: (r && r.used) || 0,
      quota: (r && r.quota) || 0,
      locks: (r && r.locks) || [],
      message: '',
    };
  } catch (e) {
    S.drive = { files: [], used: 0, quota: 0, message: String(e && e.message ? e.message : e) };
  }
  renderDriveFiles();
}

// natTokens 把名字拆成文本段和编号段，「1.2.10」这类连续编号整体算一段。
function natTokens(s) {
  const out = [];
  const re = /\d+(?:\.\d+)*/g;
  let last = 0, m;
  while ((m = re.exec(s))) {
    if (m.index > last) out.push(s.slice(last, m.index));
    out.push(m[0].split('.').map((d) => d.replace(/^0+(?=\d)/, '')));
    last = re.lastIndex;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

// natCmp 按编号自然排序：1、1.1、1.2、2、9、10、11。
function natCmp(a, b) {
  a = String(a || ''); b = String(b || '');
  const ta = natTokens(a), tb = natTokens(b);
  for (let i = 0; i < ta.length && i < tb.length; i++) {
    const x = ta[i], y = tb[i];
    const xn = Array.isArray(x), yn = Array.isArray(y);
    if (xn !== yn) return xn ? -1 : 1;
    if (!xn) {
      const c = x.localeCompare(y, 'zh');
      if (c) return c;
      continue;
    }
    for (let j = 0; j < x.length && j < y.length; j++) {
      if (x[j].length !== y[j].length) return x[j].length - y[j].length;
      if (x[j] !== y[j]) return x[j] < y[j] ? -1 : 1;
    }
    if (x.length !== y.length) return x.length - y.length;
  }
  if (ta.length !== tb.length) return ta.length - tb.length;
  return a < b ? -1 : a > b ? 1 : 0;
}

function driveNorm(p) {
  return String(p || '').replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
}

function driveEntries(files, prefix) {
  prefix = driveNorm(prefix);
  const pre = prefix ? prefix + '/' : '';
  const folders = new Map();
  const items = [];
  (files || []).forEach((f) => {
    const path = driveNorm(f.path);
    if (!path) return;
    if (prefix) {
      if (path === prefix) return;
      if (!path.startsWith(pre)) return;
    }
    const rest = prefix ? path.slice(pre.length) : path;
    const slash = rest.indexOf('/');
    if (slash >= 0 || f.isDir) {
      const name = slash >= 0 ? rest.slice(0, slash) : rest;
      if (!name) return;
      const full = prefix ? prefix + '/' + name : name;
      if (!folders.has(full)) {
        folders.set(full, { id: full, path: full, name, isDir: true, size: 0, mtime: '', fileCount: 0 });
      }
      return;
    }
    items.push({
      id: path, path, name: rest, isDir: false,
      size: f.size, mtime: f.mtime, lock: f.lock,
    });
  });
  const dirs = [...folders.values()].sort((a, b) => natCmp(a.name, b.name));
  dirs.forEach((d) => {
    const pre = d.path + '/';
    let n = 0;
    (files || []).forEach((f) => {
      if (f.isDir) return;
      const p = driveNorm(f.path);
      if (!p.startsWith(pre)) return;
      n++;
    });
    d.fileCount = n;
  });
  items.sort((a, b) => natCmp(a.name, b.name));
  return dirs.concat(items);
}

function driveSearchEntries(files, prefix, q) {
  prefix = driveNorm(prefix);
  const pre = prefix ? prefix + '/' : '';
  const out = [];
  (files || []).forEach((f) => {
    const path = driveNorm(f.path);
    if (!path) return;
    if (prefix) {
      if (path === prefix) return;
      if (!path.startsWith(pre)) return;
    }
    const rest = prefix ? path.slice(pre.length) : path;
    const slash = rest.lastIndexOf('/');
    const name = slash >= 0 ? rest.slice(slash + 1) : rest;
    const relPath = slash >= 0 ? rest.slice(0, slash) : '';
    if (!matchName(name, q)) return;
    out.push({
      id: path, path, name, isDir: !!f.isDir,
      size: f.size, mtime: f.mtime, lock: f.lock, relPath,
    });
  });
  out.sort((a, b) => {
    const pa = natCmp(a.relPath, b.relPath);
    if (pa) return pa;
    if (!!a.isDir !== !!b.isDir) return a.isDir ? -1 : 1;
    return natCmp(a.name, b.name);
  });
  return out;
}

function renderDriveFiles() {
  stopScanFilePresence?.();
  setDriveChrome(true);
  if ($('catTabs')) { $('catTabs').hidden = true; $('catTabs').innerHTML = ''; }
  const can = !!(S.account && S.account.loggedIn);
  const used = S.drive.used || 0;
  const quota = S.drive.quota || (10 * 1024 * 1024 * 1024);
  const parts = driveNorm(S.drivePath).split('/').filter(Boolean);
  let crumb = `<a href="#" data-drivep="">我的网盘</a>　${fmtSize(used)} / ${fmtSize(quota)}`;
  let acc = '';
  parts.forEach((name) => {
    acc = acc ? acc + '/' + name : name;
    crumb += ` / <a href="#" data-drivep="${esc(acc)}">${esc(name)}</a>`;
  });
  $('crumb').innerHTML = crumb;
  $('crumb').querySelectorAll('[data-drivep]').forEach((a) => {
    a.onclick = (e) => {
      e.preventDefault();
      S.drivePath = a.getAttribute('data-drivep') || '';
      S.selected.clear();
      renderDriveFiles();
    };
  });
  const files = S.fileQ
    ? driveSearchEntries(S.drive.files, S.drivePath, S.fileQ)
    : driveEntries(S.drive.files, S.drivePath);
  const hasSel = S.selected.size > 0;
  setUploadDisabled(!can);
  $('btnDownload').disabled = !(can && hasSel);
  $('btnDelete').disabled = !(can && hasSel);
  const area = $('fileArea');
  if (S.drive.message) {
    area.innerHTML = `<div class="empty"><b>${esc(S.drive.message)}</b></div>`;
    syncFilePanes();
    return;
  }
  if (!files.length) {
    area.innerHTML = S.fileQ
      ? `<div class="empty"><b>没有匹配「${esc(S.fileQ)}」的文件</b></div>`
      : `<div class="empty"><b>${S.drivePath ? '这一层还没有文件' : '网盘还是空的'}</b>` +
        (can ? '点「上传文件」或「上传文件夹」，也可在设置里打开同步。' : '请先登录。') +
        '</div>';
    syncFilePanes();
    return;
  }
  const mode = S.viewMode || 'details';
  if (mode === 'details') {
    area.innerHTML = `<table>
      <thead><tr>
        <th style="width:34px"><input type="checkbox" id="chkAll" ${allVisibleSelected(files) ? 'checked' : ''} /></th>
        <th>文件名</th>
        <th style="width:100px">大小</th>
        <th style="width:150px">修改时间</th>
        <th style="width:160px">锁</th>
        <th style="width:70px"></th>
      </tr></thead>
      <tbody>${files.map((f) => {
        const lock = f.lock ? (esc((f.lock.name || '') + ' @ ' + (f.lock.machine || ''))) : '';
        return `<tr data-id="${esc(f.path)}" data-dir="${f.isDir ? '1' : ''}" class="${S.selected.has(f.path) ? 'sel' : ''}">
          <td><input type="checkbox" ${S.selected.has(f.path) ? 'checked' : ''} /></td>
          <td>${fileNameCell(f.name, !!f.isDir, f.relPath, f.fileCount)}</td>
          <td class="num">${f.isDir ? '' : fmtSize(f.size)}</td>
          <td>${esc(f.mtime || '')}</td>
          <td>${lock}</td>
          <td>${f.isDir ? '' : `<button class="link" data-open="${esc(f.path)}">打开</button>`}</td>
        </tr>`;
      }).join('')}</tbody></table>`;
  } else {
    const up = S.drivePath ? upItemHTML() : '';
    area.innerHTML = fileViewWrap(up + files.map((f) => fileCardHTML(f, f.path)).join(''));
  }
  bindListedFiles(area, files, {
    onUp: () => {
      S.drivePath = parentScanPath(S.drivePath);
      S.selected.clear();
      renderDriveFiles();
    },
    onEnter: (f) => {
      S.drivePath = f.path;
      S.selected.clear();
      renderDriveFiles();
    },
    onOpenFile: (f) => {
      if (fileKind(f.name) === 'video') return watchVideo(f);
      openDriveFile(f.path);
    },
  });
  area.querySelectorAll('[data-open]').forEach((b) => {
    b.onclick = (e) => {
      e.stopPropagation();
      const f = files.find((x) => x.path === b.dataset.open);
      if (f && fileKind(f.name) === 'video') return watchVideo(f);
      openDriveFile(b.dataset.open);
    };
  });
}

async function openDriveFile(path) {
  if (typeof api().DriveOpen !== 'function') return toast('请升级用户端', true);
  try {
    await call(api().DriveOpen, path);
  } catch (e) {
    toast(String(e && e.message ? e.message : e), true);
  }
}

// ------------------------------------------------------------------ 第 2 层：项目

async function loadProjects() {
  if (!S.share) { S.projects = []; renderProjects(); return renderFiles(); }
  const share = S.share;
  const search = findState;
  const storage = cloudContextKey();
  const list = await quiet(api().Projects, share.id);
  if (storage !== cloudContextKey() || S.share?.id !== share.id) return;
  S.projects = list || [];
  if (S.project) S.project = S.projects.find((x) => x.id === S.project.id) || null;
  renderProjects();
  rememberFindProjects(search, share.id, list);
  loadCloudRetain();
  await loadFiles();
}

// 哪些项目开了云端保留（项目卡片上标「云端」）。后端缓存两分钟，不会每次都问网站。
async function loadCloudRetain(force) {
  if (typeof api().CloudStatus !== 'function') return;
  const v = await quiet(api().CloudStatus, !!force);
  if (!v) return;
  const ids = [];
  if (v.available) (v.shares || []).forEach((sh) => (sh.projects || []).forEach((p) => { if (p.retain) ids.push(p.id); }));
  const key = ids.sort().join(',');
  if (key === (S.cloudRetainKey || '')) return;
  S.cloudRetainKey = key;
  S.cloudRetain = new Set(ids);
  renderProjects();
}

function matchName(name, q) {
  if (!q) return true;
  return String(name || '').toLowerCase().includes(q.toLowerCase());
}

function visibleProjects() {
  const typ = S.share ? S.typeFilter[S.share.id] : '';
  return (S.projects || []).filter((p) => {
    if (!matchName(p.name, S.projectQ)) return false;
    if (!typ) return true;
    if (typ === '__none') return !p.type;
    return p.type === typ;
  }).slice().sort((a, b) => {
    const at = a.type || '￿';
    const bt = b.type || '￿';
    if (at !== bt) return at.localeCompare(bt, 'zh');
    return natCmp(a.name, b.name);
  });
}

function fillTypeFilter() {
  const sel = $('projTypeFilter');
  if (!sel) return;
  const types = shareTypes();
  const scan = isScanShare(S.share);
  sel.hidden = scan || !S.share || types.length === 0;
  if (sel.hidden) return;
  const cur = S.typeFilter[S.share.id] || '';
  const counts = {};
  let none = 0;
  (S.projects || []).forEach((p) => {
    if (p.type) counts[p.type] = (counts[p.type] || 0) + 1;
    else none++;
  });
  let html = `<option value="">全部 ${(S.projects || []).length}</option>`;
  types.forEach((t) => {
    html += `<option value="${esc(t)}">${esc(t)} ${counts[t] || 0}</option>`;
  });
  html += `<option value="__none">未分类 ${none}</option>`;
  sel.innerHTML = html;
  sel.value = cur;
}

function visibleFiles() {
  return (S.files || []).filter((f) => {
    if (f.isDir) return !S.fileQ || matchName(f.name, S.fileQ);
    if (!matchName(f.name, S.fileQ)) return false;
    if (S.fileKind && fileKind(f.name) !== S.fileKind) return false;
    return true;
  });
}

function hideProjMenu() {
  $('projMenu').hidden = true;
  S.menuProject = null;
}

function hideFileMenu() {
  $('fileMenu').hidden = true;
  S.menuFile = null;
  S.menuKind = '';
}

function hideViewMenu() {
  if ($('viewMenu')) $('viewMenu').hidden = true;
}

function hideMenus() {
  hideProjMenu();
  hideFileMenu();
  $('scanFolderMenu').hidden = true;
  hideViewMenu();
  hideUploadMenu();
  hideConnMenu();
  hideFindMenu();
}

function placeMenu(menu, e) {
  menu.hidden = false;
  const x = Math.max(0, Math.min(e.clientX, window.innerWidth - menu.offsetWidth - 4));
  const y = Math.max(0, Math.min(e.clientY, window.innerHeight - menu.offsetHeight - 4));
  menu.style.left = x + 'px';
  menu.style.top = y + 'px';
}

function parentScanPath(rel) {
  const p = String(rel || '').replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
  const i = p.lastIndexOf('/');
  return i < 0 ? '' : p.slice(0, i);
}

function joinScanPath(dir, name) {
  const a = String(dir || '').replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
  if (!a) return name;
  return a + '/' + name;
}

function enterProjectDir(f) {
  const extra = String(f.relPath || '').split('/').filter(Boolean);
  extra.push(f.name);
  if (!S.category) {
    S.category = extra[0] || '';
    S.catPath = extra.slice(1).join('/');
    return;
  }
  extra.forEach((p) => { S.catPath = joinScanPath(S.catPath, p); });
}

function enterScanDir(f) {
  const extra = String(f.relPath || '').split('/').filter(Boolean);
  extra.push(f.name);
  extra.forEach((p) => { S.scanPath = joinScanPath(S.scanPath, p); });
}

function catCrumbHTML() {
  const sep = ' › ';
  let html = `<b>${esc(S.share.name)}</b>`;
  if (S.project && S.project.type) html += sep + esc(S.project.type);
  html += sep;
  if (!S.category) {
    html += `<b>${esc(S.project.name)}</b>`;
    return html;
  }
  html += `<a href="#" data-projroot="1">${esc(S.project.name)}</a>` + sep;
  html += S.catPath
    ? `<a href="#" data-catroot="1">${esc(S.category)}</a>`
    : esc(S.category);
  const parts = String(S.catPath || '').split('/').filter(Boolean);
  let acc = '';
  parts.forEach((p, i) => {
    acc = acc ? acc + '/' + p : p;
    if (i === parts.length - 1) html += sep + esc(p);
    else html += sep + `<a href="#" data-catp="${esc(acc)}">${esc(p)}</a>`;
  });
  return html;
}

async function loadScan() {
  if (!isScanShare(S.share)) { S.projects = []; S.files = []; renderProjects(); return renderFiles(); }
  const seq = ++fileLoadSeq;
  const shareID = S.share.id;
  const rel = S.scanPath || '';
  const q = S.fileQ || '';
  const current = () => seq === fileLoadSeq && S.share?.id === shareID &&
    (S.scanPath || '') === rel && !S.driveOn && !S.recycleOn &&
    (!S.state || S.state.status === 'ok' || usingScanCloud());
  S.projects = [];
  S.files = [];
  S.scanListNotice = '正在读取文件夹…';
  S.scanFilesNotice = '';
  renderProjects();
  renderFiles();
  let entries;
  try {
    entries = await (usingScanCloud() ? api().ScanCloudBrowse : api().ScanList)(shareID, rel, '');
  } catch (e) {
    if (!current()) return;
    const message = String(e?.message || e);
    S.scanListNotice = '读取目录失败：' + message;
    renderProjects();
    renderFiles();
    if (/连不上储存端|储存端响应超时|储存端已下线/.test(message)) {
      viewNeedsRefresh = true;
      return false;
    }
    return true;
  }
  if (!current()) return;
  const ents = entries || [];
  rememberFindVisible({ kind: 'scan', shareId: shareID, shareName: S.share.name }, rel, ents);
  S.projects = ents.filter((e) => e.isDir).map((e) => ({
    id: e.id, name: e.name, scan: true, createdBy: '', createdAt: e.modTime || '', categories: [],
    fileCount: e.fileCount || null,
  }));
  S.scanListNotice = '';
  if (!q) {
    S.files = ents.filter((e) => !e.isDir).map((e) => ({
      id: e.id, name: e.name, size: e.size, modTime: e.modTime, versions: 0,
    }));
  }
  S.scanFilesNotice = q ? '正在搜索下级文件夹…' : '';
  renderProjects();
  renderFiles();
  const crumb = rel ? `${S.share.name} / ${rel}` : S.share.name;
  if (!usingScanCloud() && typeof api().SetScanLocation === 'function') {
    api().SetScanLocation(shareID, rel, crumb, !!S.share.canUpload);
  }
  if (q) {
    const hits = usingScanCloud()
      ? await quiet(api().ScanCloudBrowse, S.share.id, S.scanPath || '', q)
      : await quiet(api().ScanList, S.share.id, S.scanPath || '', q);
    if (!current() || (S.fileQ || '') !== q) return;
    S.files = (hits || []).map((e) => ({
      id: e.id, name: e.name, size: e.size, modTime: e.modTime, versions: 0,
      isDir: !!e.isDir, relPath: e.relPath || '', fileCount: e.fileCount || null,
    }));
    S.scanFilesNotice = hits ? '' : '搜索失败，请刷新后重试。';
    renderFiles();
  }
}

async function loadScanFolderCount(folder, button) {
  const shareID = S.share.id;
  const rel = joinScanPath(S.scanPath, folder.name);
  const current = () => S.share?.id === shareID && !S.driveOn && !S.recycleOn && S.projects.includes(folder);
  folder.countPending = true;
  button.disabled = true;
  button.textContent = '统计中…';
  try {
    const count = await api().ScanFolderCount(shareID, rel);
    if (!current()) return;
    if (!Number.isSafeInteger(count) || count < 0) throw new Error('无法获取文件数');
    folder.fileCount = count;
  } catch (e) {
    if (current()) toast(String(e?.message || e), true);
  } finally {
    folder.countPending = false;
    if (current()) renderProjects();
  }
}

async function loadRecycle() {
  const list = await quiet(api().ListRecycle);
  S.recycle = list || [];
  renderRecycle();
}

function visibleRecycle() {
  return (S.recycle || []).filter((e) => matchName(e.name, S.fileQ) || matchName(e.where, S.fileQ));
}

function selectedRecycle() {
  return visibleRecycle().filter((e) => e.canPurge && S.selected.has(e.id));
}

function purgeableRecycle() {
  return (S.recycle || []).filter((e) => e.canPurge);
}

function setRecycleChrome(on) {
  if ($('btnDelete')) $('btnDelete').textContent = on ? '彻底删除所选' : '删除所选';
  if ($('btnPurgeAll')) $('btnPurgeAll').hidden = !on;
}

function syncRecycleToolbar() {
  setRecycleChrome(true);
  setUploadDisabled(true);
  $('btnDownload').disabled = true;
  $('btnZip').disabled = true;
  if ($('btnMove')) $('btnMove').hidden = true;
  $('btnDelete').disabled = selectedRecycle().length === 0;
  if ($('btnPurgeAll')) $('btnPurgeAll').disabled = purgeableRecycle().length === 0;
}

async function purgeRecycleIds(ids) {
  let ok = 0;
  let fail = 0;
  for (const id of ids) {
    try {
      await api().PurgeRecycle(id);
      ok++;
    } catch (e) {
      fail++;
    }
  }
  S.selected.clear();
  await loadRecycle();
  if (fail && ok) toast(`已彻底删除 ${ok} 条，${fail} 条失败`, true);
  else if (fail) toast(`彻底删除失败（${fail} 条）`, true);
  else toast(`已彻底删除 ${ok} 条`);
}

function renderRecycle() {
  stopScanFilePresence?.();
  setDriveChrome(false);
  if ($('btnRecycle')) $('btnRecycle').classList.toggle('on', true);
  if ($('projColTitle')) $('projColTitle').textContent = '回收站';
  $('btnBackScanBrowse').hidden = true;
  if ($('btnNewProject')) {
    $('btnNewProject').hidden = true;
    $('btnNewProject').disabled = true;
  }
  if ($('btnMkdir')) {
    $('btnMkdir').hidden = true;
    $('btnMkdir').disabled = true;
  }
  $('projectList').innerHTML = '<div class="empty">只显示你自己删除的<br><span style="font-size:12px">可还原或彻底删除，默认保留 30 天</span></div>';
  $('catTabs').innerHTML = '';
  if ($('fileTypeFilter')) $('fileTypeFilter').hidden = true;
  syncRecycleToolbar();
  $('crumb').innerHTML = '<b>回收站</b>　只显示你删除的；别人删的只有储存端管理员能看';
  const area = $('fileArea');
  const rows = visibleRecycle();
  if (!S.recycle.length) {
    area.innerHTML = '<div class="empty"><b>回收站是空的</b>你删除的项目文件会出现在这里，默认保留 30 天。</div>';
    return;
  }
  if (!rows.length) {
    area.innerHTML = `<div class="empty"><b>没有匹配「${esc(S.fileQ)}」的条目</b></div>`;
    return;
  }
  const purgeRows = rows.filter((e) => e.canPurge);
  area.innerHTML = `<table>
    <thead><tr>
      <th style="width:34px"><input type="checkbox" id="chkAll" ${allVisibleSelected(purgeRows) ? 'checked' : ''} /></th>
      <th>名称</th>
      <th>原位置</th>
      <th style="width:70px">类型</th>
      <th style="width:90px">大小</th>
      <th style="width:150px">删除时间</th>
      <th style="width:100px">谁</th>
      <th style="width:140px"></th>
    </tr></thead>
    <tbody>${rows.map((e) => `
      <tr data-id="${esc(e.id)}" class="${S.selected.has(e.id) ? 'sel' : ''}">
        <td>${e.canPurge ? `<input type="checkbox" ${S.selected.has(e.id) ? 'checked' : ''} />` : ''}</td>
        <td>${esc(e.name)}</td>
        <td>${esc(e.where || '')}</td>
        <td>${e.isDir ? '项目' : '文件'}</td>
        <td class="num">${e.size ? fmtSize(e.size) : ''}</td>
        <td>${esc(e.deletedAt || '')}</td>
        <td>${esc(e.deletedBy || '')}</td>
        <td>
          ${e.canRestore ? `<button class="link" data-restore="${esc(e.id)}">还原</button>` : ''}
          ${e.canPurge ? `<button class="link" data-purge="${esc(e.id)}" style="color:var(--danger)">彻底删除</button>` : ''}
        </td>
      </tr>`).join('')}
    </tbody></table>`;
  area.querySelectorAll('tr[data-id]').forEach((tr) => {
    const e = rows.find((x) => x.id === tr.dataset.id);
    if (!e || !e.canPurge) return;
    const box = tr.querySelector('input[type="checkbox"]');
    if (box) {
      box.onclick = (ev) => {
        ev.stopPropagation();
        toggleSel(e.id);
      };
    }
    tr.onclick = (ev) => {
      if (ev.target.closest('button')) return;
      toggleSel(e.id);
    };
  });
  area.querySelectorAll('[data-restore]').forEach((b) => {
    b.onclick = async (ev) => {
      ev.stopPropagation();
      await call(api().RestoreRecycle, b.dataset.restore);
      toast('已还原');
      await loadRecycle();
    };
  });
  area.querySelectorAll('[data-purge]').forEach((b) => {
    b.onclick = async (ev) => {
      ev.stopPropagation();
      if (!confirm('彻底删除后无法找回。确定吗？')) return;
      await call(api().PurgeRecycle, b.dataset.purge);
      toast('已彻底删除');
      S.selected.delete(b.dataset.purge);
      await loadRecycle();
    };
  });
  bindChkAll(purgeRows);
  syncFilePanes();
}

function renderProjects() {
  if (S.recycleOn || S.driveOn) return;
  if ($('fileTypeFilter')) $('fileTypeFilter').hidden = false;
  const scan = isScanShare(S.share);
  const synced = currentScanSyncView();
  if ($('projColTitle')) $('projColTitle').textContent = synced ? '已同步文件夹' : scan ? '文件夹' : '项目';
  $('btnBackScanBrowse').hidden = !synced;
  const search = $('projectQ');
  const query = synced ? synced.query : S.projectQ;
  search.placeholder = synced ? '搜索同步文件夹' : '搜索项目名称';
  if (search.value.trim() !== query) search.value = query;
  if ($('btnNewProject')) $('btnNewProject').hidden = scan;
  if ($('btnMkdir')) {
    const showMk = !synced && (scan || !!S.project);
    $('btnMkdir').hidden = !showMk;
    $('btnMkdir').disabled = !(showMk && S.share && S.share.canUpload);
  }
  $('btnNewProject').disabled = !shareCanCreate(S.share);
  fillTypeFilter();
  const el = $('projectList');
  if (!S.share) { el.innerHTML = ''; return; }
  if (synced) return renderSyncedFolders(synced, el);
  if (isScanShare(S.share)) {
    const folders = visibleProjects();
    const syncSetting = scanSyncShare(S.share.id);
    const syncFolders = canScanSync(S.share) ? scanSyncRules(syncSetting) : null;
    let html = '';
    if (S.scanPath) {
      html += `<div class="item" data-up="1"><b>..</b><div class="meta">返回上一级</div></div>`;
    }
    if (!folders.length && !S.scanPath && !S.scanListNotice) {
      html += '<div class="empty">这一层还没有文件夹' +
        (S.share.canUpload ? '<br><span style="font-size:12px">点上方「新建文件夹」</span>' : '') +
        '</div>';
    }
    let prevGroup = null;
    html += folders.map((p) => {
      const m = /^(\s*)(\d+(?:\.\d+)*)(.*)$/s.exec(p.name);
      let cls = 'item';
      let label = esc(p.name);
      if (m) {
        // 按开头的大号（1.0、1.1 → 1）分颜色，同一大号一个色，换大号时留个间隔
        const g = Number(m[2].split('.')[0]);
        cls += ' scan-g g' + (g % 8) + (prevGroup !== null && g !== prevGroup ? ' g-start' : '');
        label = `${esc(m[1])}<span class="scan-no">${esc(m[2])}</span>${esc(m[3])}`;
        prevGroup = g;
      } else {
        if (prevGroup !== null) cls += ' g-start';
        prevGroup = null;
      }
      const count = p.fileCount === null
        ? `<button type="button" class="link" data-scan-count title="统计此文件夹及其下级的文件" ${p.countPending ? 'disabled' : ''}>${p.countPending ? '统计中…' : '统计文件数'}</button>`
        : (p.fileCount > 0 ? p.fileCount + ' 个文件' : '空');
      const rel = joinScanPath(S.scanPath, p.name);
      return `
      <div class="${cls}" data-id="${esc(p.id)}" data-name="${esc(p.name)}">
        <div class="scan-folder-label"><span>${label}</span>${scanSyncMark(syncFolders, rel, syncSetting)}</div>
        <div class="meta">${count}</div>
      </div>`;
    }).join('');
    el.innerHTML = html;
    el.querySelectorAll('.item').forEach((d) => {
      const countButton = d.querySelector('[data-scan-count]');
      if (countButton) countButton.onclick = (e) => {
        e.stopPropagation();
        const folder = S.projects.find((p) => p.id === d.dataset.id);
        if (folder && !folder.countPending) loadScanFolderCount(folder, countButton);
      };
      d.onclick = async () => {
        if (d.dataset.up) S.scanPath = parentScanPath(S.scanPath);
        else S.scanPath = joinScanPath(S.scanPath, d.dataset.name);
        S.selected.clear();
        await loadScan();
      };
      d.oncontextmenu = (e) => {
        e.preventDefault();
        if (!d.dataset.name) return;
        openScanFolderMenu(d.dataset.name, e);
      };
    });
    return;
  }
  if (!S.projects.length) {
    el.innerHTML = '<div class="empty">这个共享下还没有项目' +
      (shareCanCreate(S.share) ? '<br><span style="font-size:12px">点上方「新建」建一个</span>' : '') +
      '</div>';
    return;
  }
  const list = visibleProjects();
  if (!list.length) {
    el.innerHTML = '<div class="empty">没有匹配「' + esc(S.projectQ) + '」的项目</div>';
    return;
  }
  const retain = S.cloudRetain || new Set();
  el.innerHTML = list.map((p) => {
    const cloud = retain.has(p.id)
      ? '<span class="cloud-tag" title="云端保留了最新版，储存端离线时也能下载">云端</span>'
      : '';
    const tag = p.type
      ? `<span class="${typeTagClass(p.type)}">${esc(p.type)}</span>`
      : (isManagerRole((S.me && S.me.role) || '') ? '<span class="type-tag none" data-settype="1">设类型</span>' : '');
    const tip = [p.createdBy || '', p.createdAt || ''].filter(Boolean).join(' ');
    return `
    <div class="item${S.project && p.id === S.project.id ? ' on' : ''}" data-id="${esc(p.id)}" title="${esc(tip)}">
      <div class="proj-card-top"><b>${esc(p.name)}</b>${cloud ? `<span class="proj-tags">${tag}${cloud}</span>` : tag}</div>
      <div class="meta">${esc(creatorShort(p.createdBy))} · ${(p.categories || []).length} 个分类 · ${esc(dateShort(p.createdAt))}</div>
      <div class="meta">${p.taskState ? projectTaskText(p) : ''}</div>
    </div>`;
  }).join('');
  el.querySelectorAll('.item').forEach((d) => {
    let skipClick = false;
    d.querySelectorAll('[data-settype]').forEach((sp) => {
      sp.onclick = (e) => {
        e.stopPropagation();
        const p = S.projects.find((x) => x.id === d.dataset.id);
        if (p) openSetType(p);
      };
    });
    d.onclick = async () => {
      if (skipClick) { skipClick = false; return; }
      hideMenus();
      S.project = S.projects.find((x) => x.id === d.dataset.id);
      S.category = '';
      S.catPath = '';
      S.selected.clear();
      T.barFor = '';
      renderProjects();
      await loadFiles();
    };
    if (S.share && S.share.canDownload) {
      const p = S.projects.find((x) => x.id === d.dataset.id);
      if (p) {
        d.title = '拖到桌面或文件夹即可下载整个项目';
        enableDragOut(d, () => {
          skipClick = true;
          return api().DragOutProject(p.id, p.name, p.categories || []);
        });
      }
    }
    d.oncontextmenu = (e) => {
      e.preventDefault();
      hideFileMenu();
      const p = S.projects.find((x) => x.id === d.dataset.id);
      if (!p) return;
      S.menuProject = p;
      const renameBtn = $('projMenu').querySelector('[data-act="rename"]');
      const typeBtn = $('projMenu').querySelector('[data-act="type"]');
      const moveBtn = $('projMenu').querySelector('[data-act="move"]');
      const zipBtn = $('projMenu').querySelector('[data-act="zip"]');
      const delBtn = $('projMenu').querySelector('[data-act="delete"]');
      const archiveBtn = $('projMenu').querySelector('[data-act="archive"]');
      if (archiveBtn) {
        archiveBtn.hidden = !(S.cloudRetain && S.cloudRetain.has(p.id)) || typeof api().CloudArchiveProject !== 'function' ||
          !((S.share && S.share.canCloud) || isManagerRole((S.me && S.me.role) || ''));
      }
      if (renameBtn) renameBtn.disabled = !p.canRename;
      if (typeBtn) typeBtn.hidden = shareTypes().length === 0;
      if (typeBtn) typeBtn.disabled = !(shareCanMove(S.share) || isManagerRole((S.me && S.me.role) || ''));
      if (moveBtn) moveBtn.disabled = !shareCanMove(S.share) || !moveProjectTargets().length;
      if (zipBtn) zipBtn.disabled = !(S.share && S.share.canDownload);
      if (delBtn) delBtn.disabled = !shareCanDelete(S.share);
      placeMenu($('projMenu'), e);
    };
  });
}

// ------------------------------------------------------------------ 第 3 层：分类与文件

async function loadFiles() {
  if (isScanShare(S.share)) return loadScan();
  if (!S.project) { S.files = []; return renderFiles(); }
  const seq = ++fileLoadSeq;
  const list = await quiet(api().Files, S.project.id, S.category || '', S.catPath || '', S.fileQ || '');
  if (seq !== fileLoadSeq) return;
  S.files = list || [];
  if (list) {
    rememberFindVisible({ kind: 'project', shareId: S.share.id, shareName: S.share.name,
      projectId: S.project.id, projectName: S.project.name, type: S.project.type, category: S.category },
      S.catPath || '', S.files);
  }
  renderFiles();
  const loc = [S.share.name, S.project.name, S.category, S.catPath].filter(Boolean).join(' / ');
  api().SetLocation(
    S.share ? S.share.id : '', S.project.id, S.category || '',
    loc, !!(S.share && S.share.canUpload), S.catPath || '');
}

const scanFilePresenceText = {
  local: '本机已有', missing: '本机没有', unavailable: '无法确认', unset: '未设置同步位置',
};
let stopScanFilePresence;

function scanFilePresenceBadge(f) {
  const path = scanEntryPath(f);
  return `<span class="scan-file-presence" data-scan-file-path="${esc(path)}" title="正在检查本机副本">…</span>`;
}

function watchScanFilePresence(area, shareID, syncing) {
  const badges = area.querySelectorAll('[data-scan-file-path]');
  if (!badges.length) return;
  const content = area.firstElementChild;
  const context = scanSyncContextKey();
  const folder = S.scanPath;
  const visible = new Set();
  const pending = new Set();
  let active = true;
  let checking = false;
  let scheduled = 0;

  const sameView = () => active && content.isConnected && area.firstElementChild === content &&
    S.share?.id === shareID && S.scanPath === folder && scanSyncContextKey() === context;
  const current = () => sameView() && S.view === 'files' && !S.driveOn && !S.recycleOn;

  function schedule() {
    if (!checking && !scheduled && pending.size && current()) scheduled = setTimeout(check, 0);
  }

  async function check() {
    scheduled = 0;
    if (!current()) return;
    const batch = Array.from(pending).slice(0, 64);
    batch.forEach((badge) => pending.delete(badge));
    if (!batch.length) return;
    const paths = Array.from(new Set(batch.map((badge) => badge.dataset.scanFilePath)));
    checking = true;
    const statuses = await quiet(api().ScanSyncFileStatus, shareID, paths);
    checking = false;
    if (!current()) return;
    for (const badge of batch) {
      const status = statuses?.[badge.dataset.scanFilePath];
      const known = Object.hasOwn(scanFilePresenceText, status) ? status : 'unavailable';
      badge.dataset.presence = known;
      badge.textContent = scanFilePresenceText[known];
      badge.removeAttribute('title');
    }
    schedule();
  }

  function refresh() {
    if (!current()) return;
    visible.forEach((badge) => pending.add(badge));
    schedule();
  }

  const observer = new IntersectionObserver((entries) => {
    if (!sameView()) return;
    for (const { target, isIntersecting } of entries) {
      if (isIntersecting) {
        visible.add(target);
        pending.add(target);
      } else {
        visible.delete(target);
        pending.delete(target);
      }
    }
    schedule();
  }, { root: area });

  const poll = syncing ? setInterval(() => {
    if (!sameView()) dispose();
    else refresh();
  }, 2500) : 0;
  function dispose() {
    active = false;
    observer.disconnect();
    clearTimeout(scheduled);
    clearInterval(poll);
    window.removeEventListener('focus', refresh);
    if (stopScanFilePresence === dispose) stopScanFilePresence = null;
  }
  stopScanFilePresence = dispose;
  window.addEventListener('focus', refresh);
  badges.forEach((badge) => observer.observe(badge));
}

function syncScanFileSelection(canDown, canDel) {
  const hasSel = S.selected.size > 0;
  $('btnDownload').disabled = !(canDown && hasSel);
  $('btnDelete').disabled = !(canDel && hasSel);
}

function renderFiles() {
  stopScanFilePresence?.();
  refreshTaskBar();
  if (S.driveOn) return renderDriveFiles();
  setDriveChrome(false);
  if (S.recycleOn) return renderRecycle();
  setRecycleChrome(false);
  if ($('fileTypeFilter')) $('fileTypeFilter').hidden = false;
  const canUp = !!(S.share && S.share.canUpload);
  const canDel = shareCanDelete(S.share);
  const canDown = !!(S.share && S.share.canDownload);

  if (isScanShare(S.share)) {
    const syncSetting = scanSyncShare(S.share.id);
    const syncFolders = canScanSync(S.share) ? scanSyncRules(syncSetting) : null;
    const showPresence = !!syncFolders && typeof api().ScanSyncFileStatus === 'function' &&
      typeof window.IntersectionObserver === 'function';
    if ($('catTabs')) { $('catTabs').hidden = true; $('catTabs').innerHTML = ''; }
    $('crumb').innerHTML = S.scanPath
      ? `<b>${esc(S.share.name)}</b> / ${esc(S.scanPath)}`
      : `<b>${esc(S.share.name)}</b>`;
    setUploadDisabled(!canUp);
    syncScanFileSelection(canDown, canDel);
    $('btnZip').disabled = !canDown;
    if ($('btnMove')) $('btnMove').hidden = true;
    syncFileTypeFilter();
    const area = $('fileArea');
    const notice = S.scanListNotice || S.scanFilesNotice;
    if (notice) {
      area.innerHTML = `<div class="empty" role="status">${esc(notice)}</div>`;
      syncFilePanes();
      return;
    }
    if (!S.files.length && !S.fileQ && !S.fileKind) {
      area.innerHTML = `<div class="empty"><b>这一层还没有文件</b>` +
        (canUp ? '点「上传文件」，或把文件拖到这里。同名时会提示改名或替换。' : '你对这个共享只有下载权限。') +
        '</div>';
      syncFilePanes();
      return;
    }
    const files = visibleFiles();
    if (!files.length) {
      area.innerHTML = `<div class="empty"><b>${noFileMatchMsg()}</b></div>`;
      syncFilePanes();
      return;
    }
    const mode = S.viewMode || 'details';
    if (mode === 'details') {
      area.innerHTML = `<table>
        <thead><tr>
          <th style="width:34px"><input type="checkbox" id="chkAll" ${allVisibleSelected(files) ? 'checked' : ''} /></th>
          <th>文件名</th>
          ${showPresence ? '<th class="scan-file-presence-col">同步状态</th>' : ''}
          <th style="width:100px">大小</th>
          <th style="width:150px">修改时间</th>
          <th style="width:80px"></th>
        </tr></thead>
        <tbody>${files.map((f) => `
          <tr data-id="${esc(f.id)}" data-dir="${f.isDir ? '1' : ''}" class="${S.selected.has(f.id) ? 'sel' : ''}">
            <td><input type="checkbox" ${S.selected.has(f.id) ? 'checked' : ''} /></td>
            <td>${fileNameCell(f.name, !!f.isDir, f.relPath, f.fileCount, f.isDir ? scanSyncMark(syncFolders, scanEntryPath(f), syncSetting) : '')}</td>
            ${showPresence ? `<td>${f.isDir ? '—' : scanFilePresenceBadge(f)}</td>` : ''}
            <td class="num">${f.isDir ? '文件夹' : fmtSize(f.size)}</td>
            <td>${esc(f.modTime)}</td>
            <td>${canUp && !f.isDir ? `<button class="link" data-ren="${esc(f.id)}">改名</button>` : ''}</td>
          </tr>`).join('')}
        </tbody></table>`;
    } else {
      area.innerHTML = fileViewWrap(files.map((f) => {
        const badge = f.isDir ? scanSyncMark(syncFolders, scanEntryPath(f), syncSetting) : (showPresence ? scanFilePresenceBadge(f) : '');
        return fileCardHTML(f, f.id, badge);
      }).join(''));
    }
    if (showPresence) watchScanFilePresence(area, S.share.id, syncSetting?.running);
    bindListedFiles(area, files, {
      canDown,
      onEnter: async (f) => {
        enterScanDir(f);
        S.selected.clear();
        await loadScan();
      },
      onOpenFile: (f) => openListedScanFile(f),
      onFileSelectionChanged: () => syncScanFileSelection(canDown, canDel),
    });
    area.querySelectorAll('[data-ren]').forEach((b) => {
      b.onclick = (e) => {
        e.stopPropagation();
        const f = files.find((x) => x.id === b.dataset.ren);
        if (f) renameItem(f);
      };
    });
    return;
  }

  // 项目根按文件夹列出分类，不再用页签
  if ($('catTabs')) {
    $('catTabs').hidden = true;
    $('catTabs').innerHTML = '';
  }

  $('crumb').innerHTML = S.project ? catCrumbHTML() : '请先在左侧选择共享和项目';
  $('crumb').querySelectorAll('[data-projroot]').forEach((a) => {
    a.onclick = async (e) => { e.preventDefault(); S.category = ''; S.catPath = ''; S.selected.clear(); await loadFiles(); };
  });
  $('crumb').querySelectorAll('[data-catroot]').forEach((a) => {
    a.onclick = async (e) => { e.preventDefault(); S.catPath = ''; S.selected.clear(); await loadFiles(); };
  });
  $('crumb').querySelectorAll('[data-catp]').forEach((a) => {
    a.onclick = async (e) => { e.preventDefault(); S.catPath = a.dataset.catp || ''; S.selected.clear(); await loadFiles(); };
  });

  const hasSel = S.selected.size > 0;
  const fileSel = S.files.filter((f) => S.selected.has(f.id) && !f.isDir);
  setUploadDisabled(!(canUp && S.project));
  $('btnDownload').disabled = !(canDown && fileSel.length);
  $('btnZip').disabled = !(canDown && S.project);
  $('btnDelete').disabled = !(canDel && hasSel);
  if ($('btnMove')) {
    const moveFiles = selectedMoveFiles();
    const cats = (S.project && S.project.categories) || [];
    const destCats = S.category ? cats.filter((c) => c !== S.category) : cats;
    $('btnMove').hidden = false;
    $('btnMove').disabled = !(canUp && moveFiles.length && destCats.length);
  }
  syncFileTypeFilter();

  const area = $('fileArea');
  if (!S.project) {
    area.innerHTML = '<div class="empty"><b>先选一个项目</b>左边两列依次是共享和项目。</div>';
    syncFilePanes();
    return;
  }
  if (!S.files.length && !S.catPath && !S.category && !S.fileQ && !S.fileKind) {
    area.innerHTML = `<div class="empty"><b>这个项目还是空的</b>` +
      (canUp ? '点「上传文件」或「新建文件夹」，或把文件、文件夹拖到这里。' : '你对这个共享只有下载权限。') +
      '</div>';
    syncFilePanes();
    return;
  }
  const files = visibleFiles();
  const needUp = !!(S.category || S.catPath);
  if (!files.length && !needUp) {
    area.innerHTML = `<div class="empty"><b>${S.fileQ || S.fileKind ? noFileMatchMsg() : '这一层还没有文件'}</b></div>`;
    syncFilePanes();
    return;
  }
  const mode = S.viewMode || 'details';
  if (mode === 'details') {
    const showVer = iAmManager();
    const upRow = needUp
      ? `<tr data-up="1"><td></td><td><b>..</b> 返回上一级</td><td></td><td></td>${showVer ? '<td></td>' : ''}</tr>`
      : '';
    area.innerHTML = `<table>
      <thead><tr>
        <th style="width:34px"><input type="checkbox" id="chkAll" ${allVisibleSelected(files) ? 'checked' : ''} /></th>
        <th>文件名</th>
        <th style="width:100px">大小</th>
        <th style="width:150px">修改时间</th>
        ${showVer ? '<th style="width:120px">历史版本</th>' : ''}
      </tr></thead>
      <tbody>${upRow}${files.map((f) => `
        <tr data-id="${esc(f.id)}" data-dir="${f.isDir ? '1' : ''}" class="${S.selected.has(f.id) ? 'sel' : ''}">
          <td><input type="checkbox" ${S.selected.has(f.id) ? 'checked' : ''} /></td>
          <td>${fileNameCell(f.name, f.isDir, f.relPath, f.fileCount)}</td>
          <td class="num">${f.isDir ? '文件夹' : fmtSize(f.size)}</td>
          <td>${esc(f.modTime || '')}</td>
          ${showVer ? `<td>${f.isDir ? '—' : (f.versions ? `<button class="link" data-ver="${esc(f.id)}">${f.versions} 个版本</button>` : '—')}</td>` : ''}
        </tr>`).join('')}
      </tbody></table>`;
  } else {
    area.innerHTML = fileViewWrap((needUp ? upItemHTML() : '') + files.map((f) => fileCardHTML(f, f.id)).join(''));
  }

  bindListedFiles(area, files, {
    canDown,
    onUp: async () => {
      if (S.catPath) S.catPath = parentScanPath(S.catPath);
      else S.category = '';
      S.selected.clear();
      await loadFiles();
    },
    onEnter: async (f) => {
      enterProjectDir(f);
      S.selected.clear();
      await loadFiles();
    },
    onOpenFile: (f) => openListedFile(f),
    dragOut: (f, id) => {
      const pack = (S.selected.has(id) && S.selected.size > 1) ? selectedMoveFiles() : [f];
      return api().DragOutFiles(
        pack.map((x) => x.id),
        pack.map((x) => x.name),
        pack.map((x) => x.size || 0),
      );
    },
  });
}

function itemSelId(f) {
  return f && (f.id || f.path);
}

function toggleSel(id, onChanged = renderFiles) {
  if (S.selected.has(id)) S.selected.delete(id); else S.selected.add(id);
  onChanged();
}

function selectedFiles() {
  return S.files.filter((f) => S.selected.has(itemSelId(f)));
}

function selectedMoveFiles() {
  return selectedFiles().filter((f) => !f.isDir);
}

function selectableRows(files) {
  if (S.driveOn) return files || [];
  if (isScanShare(S.share)) return (files || []).filter((f) => !f.isDir);
  return files || [];
}

function allVisibleSelected(files) {
  const only = selectableRows(files);
  return only.length > 0 && only.every((f) => S.selected.has(itemSelId(f)));
}

function bindChkAll(files) {
  const el = $('chkAll');
  if (!el) return;
  const rows = selectableRows(files);
  const allOn = allVisibleSelected(files);
  el.checked = allOn;
  el.indeterminate = !allOn && (files || []).some((f) => S.selected.has(itemSelId(f)));
  el.onclick = (e) => {
    e.stopPropagation();
    if (el.checked) rows.forEach((f) => S.selected.add(itemSelId(f)));
    else (files || []).forEach((f) => S.selected.delete(itemSelId(f)));
    renderFiles();
  };
}

function bindListedFiles(area, files, opts) {
  opts = opts || {};
  S.enterDir = typeof opts.onEnter === 'function' ? opts.onEnter : null;
  const up = area.querySelector('[data-up]');
  if (up && opts.onUp) up.onclick = opts.onUp;
  area.querySelectorAll('[data-id]').forEach((el) => {
    const id = el.dataset.id;
    const f = files.find((x) => itemSelId(x) === id);
    let skipClick = false;
    const chk = el.querySelector('input[type="checkbox"]');
    // Keep the scan file row in place between the two clicks of a double-click.
    const onSelectionChanged = f && !f.isDir && opts.onFileSelectionChanged ? () => {
      const selected = S.selected.has(id);
      el.classList.toggle('sel', selected);
      if (chk) chk.checked = selected;
      opts.onFileSelectionChanged();
      bindChkAll(files);
      syncFilePanes();
    } : undefined;
    if (chk) {
      chk.onclick = (e) => { e.stopPropagation(); toggleSel(id, onSelectionChanged); };
    }
    el.onclick = () => {
      if (skipClick) { skipClick = false; return; }
      toggleSel(id, onSelectionChanged);
    };
    el.ondblclick = async (e) => {
      if (!f || (onSelectionChanged && e.target.closest('input, button'))) return;
      e.preventDefault();
      if (f.isDir && opts.onEnter) {
        await opts.onEnter(f);
        return;
      }
      if (opts.onOpenFile) opts.onOpenFile(f);
    };
    if (f && f.isDir) {
      el.title = '双击打开文件夹；勾选后可整夹删除到回收站';
    } else if (opts.canDown && f && !f.isDir && opts.dragOut) {
      el.title = '拖到桌面或文件夹即可下载；右键可在线查看或下载';
      enableDragOut(el, () => {
        skipClick = true;
        return opts.dragOut(f, id);
      });
    }
    el.oncontextmenu = (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (!f) return;
      openItemMenu(f, e);
    };
  });
  area.querySelectorAll('[data-ver]').forEach((b) => {
    b.onclick = (ev) => { ev.stopPropagation(); openVersions(b.dataset.ver); };
  });
  bindChkAll(files);
  syncFilePanes();
}

let scanFileMenuRequest = 0;

function applyScanFileOpenMenu(menu, f, event) {
  const request = ++scanFileMenuRequest;
  const open = menu.querySelector('[data-act="open-local-file"]');
  const reveal = menu.querySelector('[data-act="reveal-local-file"]');
  open.hidden = true;
  reveal.hidden = true;
  const target = localScanFileTarget(f);
  if (!target) return;
  const canOpen = typeof api().OpenScanSyncFile === 'function';
  const canReveal = typeof api().RevealScanSyncFile === 'function';
  if (!canOpen && !canReveal) return;

  open.onclick = async () => {
    if (open.hidden || !target.current()) return;
    hideFileMenu();
    try {
      if (!(await call(api().OpenScanSyncFile, target.shareId, target.path))) toast('本机副本已不存在或无法访问', true);
    } catch (e) { /* call 已显示错误 */ }
  };
  reveal.onclick = () => {
    if (reveal.hidden || !target.current()) return;
    hideFileMenu();
    call(api().RevealScanSyncFile, target.shareId, target.path).catch(() => {});
  };
  const show = () => {
    open.hidden = !canOpen;
    reveal.hidden = !canReveal;
  };
  const badge = event?.currentTarget?.querySelector('[data-scan-file-path]');
  if (badge?.dataset.scanFilePath === target.path && badge.dataset.presence === 'local') {
    show();
    return;
  }
  if (typeof api().ScanSyncFileStatus !== 'function') return;
  quiet(api().ScanSyncFileStatus, target.shareId, [target.path]).then((status) => {
    if (status?.[target.path] !== 'local' || request !== scanFileMenuRequest || menu.hidden || !target.current()) return;
    show();
    placeMenu(menu, event);
  });
}

function applyFileMenuKind(kind, f, event) {
  const menu = $('fileMenu');
  if (!menu) return;
  const canUp = !!(S.share && S.share.canUpload) || !!(S.driveOn && S.account && S.account.loggedIn);
  const canDel = S.driveOn ? !!(S.account && S.account.loggedIn) : shareCanDelete(S.share);
  const canDown = S.driveOn ? !!(S.account && S.account.loggedIn) : !!(S.share && S.share.canDownload);
  const show = (act, on) => {
    const b = menu.querySelector('[data-act="' + act + '"]');
    if (!b) return;
    b.hidden = !on;
  };
  const enable = (act, on) => {
    const b = menu.querySelector('[data-act="' + act + '"]');
    if (b) b.disabled = !on;
  };
  show('open', kind === 'dir' && typeof S.enterDir === 'function');
  show('mkdir', kind === 'blank');
  show('refresh', kind === 'blank');
  show('zip', kind === 'blank' || kind === 'dir');
  const scanItem = f && !S.driveOn && !S.recycleOn && canScanSync(S.share) &&
    (kind === 'dir' || (kind === 'file' && typeof api().SetScanFileSync === 'function'));
  applyScanSyncMenu(menu, scanItem ? scanEntryPath(f) : null, kind === 'file' ? 'files' : 'folders');
  applyScanFileOpenMenu(menu, f, event);
  show('preview', kind === 'file');
  show('rename', kind === 'file' || kind === 'dir');
  show('download', kind === 'file');
  show('delete', kind === 'file' || kind === 'dir');
  const prev = menu.querySelector('[data-act="preview"]');
  if (prev) prev.textContent = (f && fileKind(f.name) === 'video') ? '在线观看' : '在线查看';
  enable('mkdir', canUp && !S.recycleOn && (!!S.project || isScanShare(S.share) || S.driveOn));
  enable('refresh', true);
  enable('zip', canDown && !S.driveOn && !S.recycleOn && !!(S.project || isScanShare(S.share)));
  enable('preview', canDown && f && !f.isDir);
  enable('rename', canUp && f && !(S.driveOn));
  enable('download', canDown && f && !f.isDir);
  enable('delete', canDel && !!f);
}

function openBlankMenu(e) {
  if (S.recycleOn) return;
  hideProjMenu();
  hideViewMenu();
  $('scanFolderMenu').hidden = true;
  S.menuFile = null;
  S.menuKind = 'blank';
  applyFileMenuKind('blank', null);
  placeMenu($('fileMenu'), e);
}

function openItemMenu(f, e) {
  hideProjMenu();
  hideViewMenu();
  $('scanFolderMenu').hidden = true;
  S.menuFile = f;
  S.menuKind = f.isDir ? 'dir' : 'file';
  applyFileMenuKind(S.menuKind, f, e);
  placeMenu($('fileMenu'), e);
}

function otherCategories() {
  const cats = (S.project && S.project.categories) || [];
  if (!S.category) return cats;
  return cats.filter((c) => c !== S.category);
}

function openMoveDialog(files) {
  if (!files || !files.length) return toast('请先选中要移动的文件', true);
  if (!S.share || !S.share.canUpload) return toast('没有该共享的上传权限，不能移动文件', true);
  const cats = otherCategories();
  if (!cats.length) return toast('这个项目没有其他分类可移入', true);
  S.moveFiles = files;
  $('moveHint').textContent = `把 ${files.length} 个文件移到本项目的另一个分类。不进回收站，历史版本跟着走。`;
  $('moveCats').innerHTML = cats.map((c) =>
    `<button type="button" class="chip" data-cat="${esc(c)}">${esc(c)}</button>`).join('');
  $('moveCats').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => moveFilesTo(el.dataset.cat);
  });
  $('dlgMove').hidden = false;
}

async function moveFilesTo(cat) {
  const files = S.moveFiles || [];
  $('dlgMove').hidden = true;
  S.moveFiles = null;
  if (!cat || !files.length) return;
  if (!confirm(`把选中的 ${files.length} 个文件移到「${cat}」？`)) return;
  let n = 0;
  for (const f of files) {
    try {
      await api().MoveFile(f.id, cat, false);
      n++;
    } catch (e) {
      const msg = String(e && e.message ? e.message : e);
      if (msg.includes('同名')) {
        if (!confirm(`「${f.name}」在「${cat}」已有同名文件。覆盖？\n\n目标分类里的当前文件会进版本库。`)) continue;
        await call(api().MoveFile, f.id, cat, true);
        n++;
      } else {
        toast(msg, true);
      }
    }
  }
  S.selected.clear();
  if (n) toast(`已移动 ${n} 个文件到「${cat}」`);
  await loadFiles();
}

// 按住左键移出阈值再启动 OLE 拖出。不用 HTML5 dragstart，避免和 WebView 抢手势。
function enableDragOut(el, start) {
  el.draggable = false;
  el.addEventListener('dragstart', (e) => {
    e.preventDefault();
    e.stopPropagation();
  });
  const thresh = 6;
  el.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    if (e.target && e.target.closest && e.target.closest('input, button, a, label')) return;
    const ox = e.clientX;
    const oy = e.clientY;
    let started = false;
    const onMove = (ev) => {
      if (started) return;
      if (!(ev.buttons & 1)) {
        cleanup();
        return;
      }
      const dx = ev.clientX - ox;
      const dy = ev.clientY - oy;
      if (dx * dx + dy * dy < thresh * thresh) return;
      started = true;
      cleanup();
      openTray();
      Promise.resolve(start()).catch((err) => {
        toast(String(err && err.message ? err.message : err), true);
      });
    };
    const cleanup = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', cleanup);
      window.removeEventListener('pointercancel', cleanup);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', cleanup);
    window.addEventListener('pointercancel', cleanup);
  });
}

// ------------------------------------------------------------------ 操作

if ($('btnRecycle')) {
  $('btnRecycle').onclick = async () => {
    if (!S.state || S.state.status !== 'ok') {
      toast('请先连接储存端', true);
      return;
    }
    S.scanSyncView = null;
    S.recycleOn = true;
    S.driveOn = false;
    S.selected.clear();
    setView('files');
    renderShares();
    await loadRecycle();
  };
}
$('btnReload').onclick = () => refreshState(true);

$('btnUpload').onclick = async () => {
  if (S.driveOn) {
    if (typeof api().PickDriveUploadFiles !== 'function') return toast('请升级用户端', true);
    const paths = await call(api().PickDriveUploadFiles);
    if (!paths || !paths.length) return;
    const n = await call(api().DriveUploadFiles, paths, S.drivePath || '');
    if (n > 0) { toast(`已上传 ${n} 个文件`); await loadDriveFiles(); }
    return;
  }
  if (isScanShare(S.share)) {
    const paths = await call(api().PickScanFiles, S.scanPath || '');
    await uploadScanPaths(paths, S.share.id, S.scanPath || '');
    return;
  }
  const n = await call(api().PickAndUpload, S.share.id, S.project.id, S.category || '', true, S.catPath || '');
  if (n > 0) { toast(`已加入 ${n} 个文件到上传队列`); openTray(); }
};

$('btnUploadDir').onclick = async () => {
  if (S.driveOn) {
    if (typeof api().PickDriveUploadDir !== 'function') return toast('请升级用户端', true);
    const n = await call(api().PickDriveUploadDir, S.drivePath || '');
    if (n > 0) { toast(`已上传 ${n} 个文件`); await loadDriveFiles(); }
    else if (n < 0) { toast('已创建文件夹'); await loadDriveFiles(); }
    return;
  }
  if (isScanShare(S.share)) {
    const paths = await call(api().PickScanFolder);
    await uploadScanPaths(paths, S.share.id, S.scanPath || '');
    return;
  }
  const n = await call(api().PickFolderAndUpload, S.share.id, S.project.id, S.category || '', true, S.catPath || '');
  if (n > 0) { toast(`已加入 ${n} 个文件到上传队列`); openTray(); }
  else if (n < 0) toast('已创建文件夹');
};

if ($('btnUploadMenu')) {
  $('btnUploadMenu').onclick = (e) => {
    e.stopPropagation();
    const m = $('uploadMenu');
    if (!m) return;
    m.hidden = !m.hidden;
  };
}
if ($('uploadWrap')) $('uploadWrap').onclick = (e) => e.stopPropagation();
if ($('uploadMenu')) {
  $('uploadMenu').onclick = () => hideUploadMenu();
}

function selectedDriveDownloadPaths() {
  const layer = driveEntries(S.drive.files, S.drivePath);
  const picked = layer.filter((f) => S.selected.has(f.path));
  const out = [];
  const seen = new Set();
  const add = (p) => {
    const n = driveNorm(p);
    if (!n || seen.has(n)) return;
    seen.add(n);
    out.push(n);
  };
  picked.forEach((f) => {
    if (!f.isDir) {
      add(f.path);
      return;
    }
    const pre = driveNorm(f.path) + '/';
    (S.drive.files || []).forEach((x) => {
      if (x.isDir) return;
      const p = driveNorm(x.path);
      if (p === driveNorm(f.path) || p.startsWith(pre)) add(p);
    });
  });
  return out;
}

$('btnDownload').onclick = async () => {
  if (S.driveOn) {
    const paths = selectedDriveDownloadPaths();
    if (!paths.length) return toast('请先选中文件或文件夹', true);
    const n = await call(api().DriveDownloadFiles, paths);
    if (n > 0) { toast(`已加入 ${n} 个文件到下载`); openTray(); }
    return;
  }
  const sel = selectedMoveFiles();
  if (!sel.length) return toast('请先选中文件', true);
  const n = await call((sel.every(f=>String(f.id).startsWith('scan-cloud:')) ? api().DownloadScanCloudFiles : api().DownloadFiles), sel.map((f) => f.id), sel.map((f) => f.name));
  if (n > 0) { toast(`已加入 ${n} 个文件到下载队列`); openTray(); }
};

function zipSaveLabel(name) {
  const s = String(name || '打包').replace(/[\\/:*?"<>|]/g, '_').trim();
  return s || '打包';
}

function scopedZipLabel(items, fallback) {
  if (items && items.length === 1) return items[0].name || fallback;
  if (items && items.length > 1) return (fallback || '打包') + '-所选';
  return fallback || '打包';
}

async function startProjectZip(projectID, category, relPath, label, fileIDs) {
  if (!S.share || !S.share.canDownload) {
    toast('没有该共享的下载权限', true);
    return;
  }
  await call(api().DownloadZip, projectID, category || '', relPath || '', zipSaveLabel(label), fileIDs || []);
  toast('已加入打包下载队列');
  openTray();
}

async function startScanZip(rel, label, fileIDs) {
  if (!S.share || !S.share.canDownload) {
    toast('没有该共享的下载权限', true);
    return;
  }
  await call(usingScanCloud() ? api().DownloadScanCloudZip : api().DownloadScanZip, S.share.id, rel || '', zipSaveLabel(label), fileIDs || []);
  toast('已加入打包下载队列');
  openTray();
}

async function zipByScope(only) {
  if (S.driveOn) return toast('网盘请用下载所选', true);
  if (S.recycleOn) return;
  if (isScanShare(S.share)) {
    if (only && only.isDir) {
      await startScanZip(S.scanPath || '', only.name, [only.id]);
      return;
    }
    const sel = selectedFiles();
    if (sel.length) {
      await startScanZip(S.scanPath || '', scopedZipLabel(sel, S.share.name || '扫描'), sel.map((f) => f.id));
      return;
    }
    const label = S.scanPath ? S.scanPath.split('/').filter(Boolean).pop() : S.share.name;
    await startScanZip(S.scanPath || '', label, []);
    return;
  }
  if (!S.project) return toast('请先打开一个项目', true);
  if (only && only.isDir) {
    await startProjectZip(S.project.id, S.category || '', S.catPath || '', only.name, [only.id]);
    return;
  }
  const sel = selectedFiles();
  if (sel.length) {
    await startProjectZip(
      S.project.id, S.category || '', S.catPath || '',
      scopedZipLabel(sel, S.project.name), sel.map((f) => f.id));
    return;
  }
  if (S.category || S.catPath) {
    const path = S.catPath || '.';
    let label = S.category;
    if (S.catPath) {
      const parts = String(S.catPath).split('/').filter(Boolean);
      label = parts.length ? parts[parts.length - 1] : S.category;
    }
    await startProjectZip(S.project.id, S.category || '', path, label, []);
    return;
  }
  await startProjectZip(S.project.id, '', '', S.project.name, []);
}

$('btnZip').onclick = () => zipByScope();

$('projectQ').oninput = () => {
  const view = currentScanSyncView();
  if (view) view.query = $('projectQ').value.trim();
  else S.projectQ = $('projectQ').value.trim();
  renderProjects();
};
$('btnBackScanBrowse').onclick = () => {
  S.scanSyncView = null;
  renderProjects();
};
if ($('projTypeFilter')) {
  $('projTypeFilter').onchange = () => {
    if (!S.share) return;
    S.typeFilter[S.share.id] = $('projTypeFilter').value;
    renderProjects();
  };
}
$('fileQ').oninput = () => {
  S.fileQ = $('fileQ').value.trim();
  renderFiles();
  scheduleFileReload();
};
let fileSearchTimer = 0;
function scheduleFileReload() {
  if (S.driveOn || S.recycleOn) return;
  clearTimeout(fileSearchTimer);
  fileSearchTimer = setTimeout(() => {
    if (isScanShare(S.share)) loadScan();
    else if (S.project) loadFiles();
  }, 280);
}
if ($('fileTypeFilter')) {
  $('fileTypeFilter').onclick = (e) => {
    const b = e.target.closest('button[data-kind]');
    if (!b) return;
    S.fileKind = b.dataset.kind || '';
    renderFiles();
  };
}

if ($('btnView')) {
  $('btnView').onclick = (e) => {
    e.stopPropagation();
    hideFileMenu();
    hideProjMenu();
    $('scanFolderMenu').hidden = true;
    const m = $('viewMenu');
    if (!m) return;
    if (!m.hidden) { m.hidden = true; return; }
    m.querySelectorAll('[data-view]').forEach((b) => {
      b.classList.toggle('on', b.dataset.view === (S.viewMode || 'details'));
    });
    const dp = m.querySelector('[data-pane="detailsPane"]');
    const pp = m.querySelector('[data-pane="previewPane"]');
    if (dp) dp.classList.toggle('on', !!S.detailsPane);
    if (pp) pp.classList.toggle('on', !!S.previewPane);
    const r = $('btnView').getBoundingClientRect();
    m.hidden = false;
    m.style.left = Math.min(r.left, window.innerWidth - 200) + 'px';
    m.style.top = (r.bottom + 4) + 'px';
  };
}
if ($('viewMenu')) {
  $('viewMenu').onclick = (e) => e.stopPropagation();
  $('viewMenu').querySelectorAll('[data-view]').forEach((b) => {
    b.onclick = () => {
      S.viewMode = b.dataset.view || 'details';
      saveFileView();
      hideViewMenu();
      renderFiles();
    };
  });
  $('viewMenu').querySelectorAll('[data-pane]').forEach((b) => {
    b.onclick = () => {
      if (b.dataset.pane === 'detailsPane') S.detailsPane = !S.detailsPane;
      if (b.dataset.pane === 'previewPane') S.previewPane = !S.previewPane;
      saveFileView();
      hideViewMenu();
      syncFilePanes();
    };
  });
}
if ($('fileArea')) {
  $('fileArea').oncontextmenu = (e) => {
    if (e.target.closest('[data-id]')) return;
    e.preventDefault();
    openBlankMenu(e);
  };
}

$('projMenu').onclick = (e) => e.stopPropagation();
if ($('projMenu').querySelector('[data-act="archive"]')) {
  $('projMenu').querySelector('[data-act="archive"]').onclick = async () => {
    const p = S.menuProject;
    hideProjMenu();
    if (!p) return;
    if (!confirm(`「${p.name}」已存档？\n\n会先把云端还没取回的文件收回储存端，然后关闭云端快照、删掉云端副本。储存端本地文件不受影响。`)) return;
    toast('正在取回云端文件并关闭云端快照…');
    try {
      await call(api().CloudArchiveProject, p.id);
    } catch (e) { return; /* call 已 toast */ }
    toast('已存档，云端快照已关闭');
    await loadCloudRetain(true);
  };
}
$('projMenu').querySelector('[data-act="rename"]').onclick = async () => {
  const p = S.menuProject;
  hideProjMenu();
  if (!p) return;
  if (!p.canRename) {
    toast('只有建这个项目的人或有删除权限的人可以改名', true);
    return;
  }
  const name = prompt('改项目名为：', p.name);
  if (!name || name.trim() === p.name) return;
  await call(api().RenameProject, p.id, name.trim());
  toast('项目已改名');
  await loadProjects();
};
function moveProjectTargets() {
  return (S.shares || []).filter((s) =>
    s && s.kind !== 'scan' && S.share && s.id !== S.share.id && s.canUpload);
}
function openMoveProjectDialog(p) {
  const targets = moveProjectTargets();
  if (!shareCanMove(S.share)) return toast('没有该共享的移动权限，不能移动项目', true);
  if (!targets.length) return toast('没有其他可移入的项目共享', true);
  $('moveProjectHint').textContent = `把项目「${p.name}」搬到所选共享。操作记录和历史版本跟着走。`;
  $('moveProjectShares').innerHTML = targets.map((s) =>
    `<button type="button" class="chip" data-share="${esc(s.id)}">${esc(s.name)}</button>`).join('');
  if ($('moveProjectTypeRow')) $('moveProjectTypeRow').hidden = true;
  $('moveProjectShares').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => pickMoveProjectShare(p, el.dataset.share, el.textContent);
  });
  $('dlgMoveProject').hidden = false;
}
function pickMoveProjectShare(p, shareID, shareName) {
  const dest = (S.shares || []).find((s) => s.id === shareID);
  const types = (dest && dest.types) || [];
  if (!types.length) return moveProjectTo(p, shareID, shareName, '');
  $('moveProjectHint').textContent = `项目「${p.name}」将移到「${shareName}」，请选择业务类型。`;
  if ($('moveProjectTypeRow')) $('moveProjectTypeRow').hidden = false;
  const pref = types.includes(p.type) ? p.type : types[0];
  $('moveProjectTypes').innerHTML = types.map((t) =>
    `<button type="button" class="chip${t === pref ? ' on' : ''}" data-type="${esc(t)}">${esc(t)}</button>`).join('');
  $('moveProjectTypes').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => moveProjectTo(p, shareID, shareName, el.dataset.type);
  });
}
async function moveProjectTo(p, shareID, shareName, destType) {
  $('dlgMoveProject').hidden = true;
  if (!p || !shareID) return;
  const typeTip = destType ? `，业务类型「${destType}」` : '';
  if (!confirm(`把项目「${p.name}」移动到「${shareName}」${typeTip}？`)) return;
  await call(api().MoveProject, p.id, shareID, destType || '');
  if (S.project && S.project.id === p.id) {
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.files = [];
    S.selected.clear();
    renderFiles();
  }
  toast('项目已移动到「' + shareName + '」');
  await loadProjects();
}
$('projMenu').querySelector('[data-act="type"]').onclick = () => {
  const p = S.menuProject;
  hideProjMenu();
  if (p) openSetType(p);
};
$('projMenu').querySelector('[data-act="move"]').onclick = () => {
  const p = S.menuProject;
  hideProjMenu();
  if (!p) return;
  openMoveProjectDialog(p);
};
if ($('btnMoveProjectCancel')) $('btnMoveProjectCancel').onclick = () => { $('dlgMoveProject').hidden = true; };
$('projMenu').querySelector('[data-act="zip"]').onclick = async () => {
  const p = S.menuProject;
  hideProjMenu();
  if (!p) return;
  await startProjectZip(p.id, '', '', p.name, []);
};
$('projMenu').querySelector('[data-act="delete"]').onclick = async () => {
  const p = S.menuProject;
  hideProjMenu();
  if (!p) return;
  if (!shareCanDelete(S.share)) {
    toast('没有该共享的删除权限，不能删除项目', true);
    return;
  }
  if (!confirm(`删除项目「${p.name}」？\n\n整个项目会进入回收站，默认保留 30 天，可在左侧「回收站」还原。`)) return;
  await call(api().DeleteProject, p.id);
  if (S.project && S.project.id === p.id) {
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.files = [];
    S.selected.clear();
  }
  toast('项目已删除');
  await loadProjects();
};
$('fileMenu').onclick = (e) => e.stopPropagation();
$('scanFolderMenu').onclick = (e) => e.stopPropagation();
$('fileMenu').querySelector('[data-act="open"]').onclick = async () => {
  const f = S.menuFile;
  const enter = S.enterDir;
  hideFileMenu();
  if (!f || !f.isDir || typeof enter !== 'function') return;
  await enter(f);
};
$('fileMenu').querySelector('[data-act="mkdir"]').onclick = () => { hideFileMenu(); mkdirHere(); };
$('fileMenu').querySelector('[data-act="refresh"]').onclick = () => { hideFileMenu(); refreshHere(); };
$('fileMenu').querySelector('[data-act="zip"]').onclick = () => {
  const only = (S.menuKind === 'dir' && S.menuFile && S.menuFile.isDir) ? S.menuFile : null;
  hideFileMenu();
  zipByScope(only);
};
$('fileMenu').querySelector('[data-act="preview"]').onclick = () => {
  const f = S.menuFile;
  hideFileMenu();
  openListedFile(f);
};
$('fileMenu').querySelector('[data-act="rename"]').onclick = () => { const f = S.menuFile; hideFileMenu(); renameItem(f); };
$('fileMenu').querySelector('[data-act="download"]').onclick = () => { const f = S.menuFile; hideFileMenu(); downloadItem(f); };
$('fileMenu').querySelector('[data-act="delete"]').onclick = () => { const f = S.menuFile; hideFileMenu(); deleteItem(f); };
document.addEventListener('click', hideMenus);
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape' || $('userManualDialog')?.open) return;
  if ($('findMenu') && !$('findMenu').hidden) { hideFindMenu(); return; }
  if ($('connMenu') && !$('connMenu').hidden) { hideConnMenu(); return; }
  if (!$('scanFolderMenu').hidden) { $('scanFolderMenu').hidden = true; return; }
  if (document.querySelector('.overlay:not([hidden])')) return;
  if (S.view === 'settings' || S.view === 'tasks') setView('files');
});
if ($('connText')) $('connText').onclick = toggleConnMenu;
if ($('connOthers')) $('connOthers').onclick = toggleConnMenu;
if ($('connMenu')) $('connMenu').onclick = (e) => e.stopPropagation();
if ($('findBox')) $('findBox').onclick = (e) => e.stopPropagation();
if ($('findQ')) {
  const showFind = () => {
    findOpen = true;
    findIdx = 0;
    loadFindProjects();
    scheduleFindQuery(true);
    renderFind();
  };
  $('findQ').addEventListener('input', (event) => { if (!event.isComposing) showFind(); });
  $('findQ').addEventListener('focus', showFind);
  $('findQ').addEventListener('keydown', (e) => {
    const menu = $('findMenu');
    const open = menu && !menu.hidden;
    if (e.key === 'ArrowDown' && open) {
      e.preventDefault();
      findIdx++;
      renderFind();
    } else if (e.key === 'ArrowUp' && open) {
      e.preventDefault();
      findIdx--;
      renderFind();
    } else if (e.key === 'Enter' && open) {
      e.preventDefault();
      const btn = menu.querySelector('button.on') || menu.querySelector('button');
      if (btn) btn.click();
    }
  });
}
window.addEventListener('blur', hideMenus);

async function mkdirHere() {
  if ($('btnMkdir')) $('btnMkdir').click();
}

async function refreshHere() {
  if (S.driveOn) return loadDriveFiles();
  if (isScanShare(S.share)) return loadScan();
  if (S.recycleOn) return loadRecycle();
  await loadFiles();
}


async function openListedFile(f) {
  if (!f || f.isDir) return;
  if (fileKind(f.name) === 'video') return watchVideo(f);
  if (S.driveOn) return openDriveFile(f.path || f.id);
  return previewItem(f);
}

async function openListedScanFile(f) {
  const target = localScanFileTarget(f);
  if (!target || typeof api().OpenScanSyncFile !== 'function') return openListedFile(f);
  try {
    if (await call(api().OpenScanSyncFile, target.shareId, target.path)) return;
  } catch (e) { return; /* call 已显示错误 */ }
  if (target.current()) return openListedFile(f);
}

function videoPosStore() {
  try { return JSON.parse(localStorage.getItem('xt.videoPos') || '{}'); } catch (e) { return {}; }
}

function videoPosKey(f) {
  const prefix = storageFrame ? storageTabs.id + ':' : '';
  return prefix + String((f && (f.id || f.path)) || '') + ':' + String((f && f.size) || 0);
}

function fmtClock(sec) {
  const s = Math.max(0, Math.floor(Number(sec) || 0));
  const m = Math.floor(s / 60);
  const r = s % 60;
  return m + ':' + (r < 10 ? '0' : '') + r;
}

let videoWatch = null;

function rememberVideoPos() {
  const v = $('videoEl');
  if (!videoWatch || !v) return;
  const t = v.currentTime || 0;
  if (t < 5) return;
  const all = videoPosStore();
  all[videoWatch.key] = { t: t, size: videoWatch.size || 0 };
  localStorage.setItem('xt.videoPos', JSON.stringify(all));
}

function closeVideo() {
  rememberVideoPos();
  const v = $('videoEl');
  if (v) {
    v.pause();
    v.removeAttribute('src');
    v.load();
  }
  if ($('dlgVideo')) $('dlgVideo').hidden = true;
  videoWatch = null;
}

async function watchVideo(f) {
  if (!f || f.isDir) return;
  if (!S.driveOn && (!S.share || !S.share.canDownload)) return toast('没有该共享的下载权限', true);
  const key = videoPosKey(f);
  const saved = videoPosStore()[key];
  let start = 0;
  if (saved && saved.t > 5 && Number(saved.size) === Number(f.size || 0)) {
    const goOn = confirm('上次看到 ' + fmtClock(saved.t) + '。\n\n确定 = 从这里继续\n取消 = 从头播放');
    if (goOn) start = saved.t;
  }
  const fileID = S.driveOn ? '' : (f.id || '');
  const drivePath = S.driveOn ? (f.path || f.id || '') : '';
  const url = await call(api().VideoURL, fileID, drivePath, f.name || '');
  if (!url) return;
  videoWatch = { key: key, size: f.size || 0 };
  if ($('videoTitle')) $('videoTitle').textContent = f.name || '在线观看';
  const v = $('videoEl');
  v.src = url;
  $('dlgVideo').hidden = false;
  const jump = () => {
    if (start > 0 && v.duration && start < v.duration - 1) v.currentTime = start;
    v.play().catch(() => {});
  };
  v.onloadedmetadata = jump;
  v.onpause = rememberVideoPos;
  v.ontimeupdate = () => {
    if (!videoWatch) return;
    const now = Date.now();
    if (videoWatch.savedAt && now - videoWatch.savedAt < 2000) return;
    videoWatch.savedAt = now;
    rememberVideoPos();
  };
  if ($('btnVideoPlay')) $('btnVideoPlay').textContent = '暂停';
}

function seekVideo(delta) {
  const v = $('videoEl');
  if (!v) return;
  const next = Math.max(0, (v.currentTime || 0) + delta);
  v.currentTime = v.duration ? Math.min(next, v.duration) : next;
}

if ($('btnVideoBack')) $('btnVideoBack').onclick = () => seekVideo(-10);
if ($('btnVideoFwd')) $('btnVideoFwd').onclick = () => seekVideo(10);
if ($('btnVideoPlay')) $('btnVideoPlay').onclick = () => {
  const v = $('videoEl');
  if (!v) return;
  if (v.paused) {
    v.play();
    $('btnVideoPlay').textContent = '暂停';
  } else {
    v.pause();
    $('btnVideoPlay').textContent = '播放';
  }
};
if ($('btnVideoClose')) $('btnVideoClose').onclick = closeVideo;

async function previewItem(f) {
  if (!f || f.isDir) return;
  if (S.driveOn) return openDriveFile(f.path || f.id);
  if (!S.share || !S.share.canDownload) return toast('没有该共享的下载权限', true);
  const instant = await call(api().PreviewFile, f.id, f.name, f.size || 0);
  if (instant) toast('已用系统默认程序打开');
  else { toast('正在下载预览，完成后会自动打开'); openTray(); }
}

async function renameItem(f) {
  if (!f) return;
  if (S.driveOn) return toast('网盘暂不支持改名', true);
  const name = prompt(f.isDir ? '改文件夹名为：' : '改文件名为：', f.name);
  if (!name || name.trim() === f.name) return;
  if (isScanShare(S.share)) {
    await call(api().ScanRename, S.share.id, S.scanPath || '', f.name, name.trim());
    toast('已改名');
    await loadScan();
    return;
  }
  if (typeof api().RenameFile !== 'function') return toast('请升级用户端和储存端', true);
  await call(api().RenameFile, f.id, name.trim());
  if (f.isDir && !S.category && S.project && S.project.categories) {
    S.project.categories = S.project.categories.map((c) => (c === f.name ? name.trim() : c));
  }
  toast('已改名');
  await loadFiles();
}

async function downloadItem(f) {
  if (!f || f.isDir) return;
  if (S.driveOn) {
    const n = await call(api().DriveDownloadFiles, [f.path || f.id]);
    if (n > 0) toast(`已下载 ${n} 个文件`);
    return;
  }
  const n = await call((String(f.id).startsWith('scan-cloud:') ? api().DownloadScanCloudFiles : api().DownloadFiles), [f.id], [f.name]);
  if (n > 0) { toast(`已加入 ${n} 个文件到下载队列`); openTray(); }
}

async function deleteItem(f) {
  if (!f) return;
  if (S.driveOn) {
    if (!confirm(`删除「${f.name}」？\n\n文件夹会整夹进入网盘回收站。`)) return;
    await call(api().DriveDelete, f.path || f.id);
    S.selected.delete(itemSelId(f));
    toast('已删除');
    await loadDriveFiles();
    return;
  }
  if (isScanShare(S.share)) {
    if (!confirm(`删除「${f.name}」？\n\n扫描共享不进回收站，会从本机绑定目录直接删除。`)) return;
    await call(api().ScanDelete, f.id);
    toast('已删除');
    await loadScan();
    return;
  }
  if (!shareCanDelete(S.share)) return toast('没有该共享的删除权限', true);
  const msg = f.isDir
    ? `删除文件夹「${f.name}」？\n\n整夹进入回收站，默认保留 30 天，可在左侧「回收站」还原。`
    : `删除文件「${f.name}」？\n\n将进入回收站，默认保留 30 天，可在左侧「回收站」还原。`;
  if (!confirm(msg)) return;
  await call(api().DeleteFile, f.id);
  if (f.isDir && !S.category && S.project && S.project.categories) {
    S.project.categories = (S.project.categories || []).filter((c) => c !== f.name);
  }
  S.selected.delete(itemSelId(f));
  toast('已删除');
  await loadFiles();
}

$('btnDelete').onclick = async () => {
  if (S.driveOn) {
    const paths = [...S.selected];
    if (!paths.length) return toast('请先选中文件或文件夹', true);
    if (!confirm(`删除选中的 ${paths.length} 项？\n\n文件夹会整夹进入网盘回收站，与项目回收站分开。`)) return;
    for (const p of paths) await call(api().DriveDelete, p);
    S.selected.clear();
    toast('已删除');
    await loadDriveFiles();
    return;
  }
  if (S.recycleOn) {
    const sel = selectedRecycle();
    if (!sel.length) {
      toast('请先勾选要彻底删除的条目', true);
      return;
    }
    if (!confirm(`彻底删除后无法找回。将删除 ${sel.length} 条。`)) return;
    await purgeRecycleIds(sel.map((e) => e.id));
    return;
  }
  if (!shareCanDelete(S.share)) {
    toast('没有该共享的删除权限', true);
    return;
  }
  const sel = selectedFiles();
  if (isScanShare(S.share)) {
    if (!confirm(`删除选中的 ${sel.length} 个文件？\n\n扫描共享不进回收站，会从本机绑定目录直接删除。`)) return;
    for (const f of sel) await call(api().ScanDelete, f.id);
    S.selected.clear();
    toast('已删除');
    await loadScan();
    return;
  }
  if (!confirm(`删除选中的 ${sel.length} 项？\n\n文件和文件夹都会进入回收站（整夹带走），默认保留 30 天，可在左侧「回收站」还原。`)) return;
  const goneDirs = sel.filter((f) => f.isDir).map((f) => f.name);
  for (const f of sel) await call(api().DeleteFile, f.id);
  if (!S.category && S.project && goneDirs.length) {
    S.project.categories = (S.project.categories || []).filter((c) => goneDirs.indexOf(c) < 0);
  }
  S.selected.clear();
  toast('已删除');
  await loadFiles();
};

if ($('btnPurgeAll')) {
  $('btnPurgeAll').onclick = async () => {
    if (!S.recycleOn) return;
    const all = purgeableRecycle();
    if (!all.length) {
      toast('回收站没有可彻底删除的条目', true);
      return;
    }
    if (!confirm(`将清空回收站全部 ${all.length} 条，不可恢复。`)) return;
    await purgeRecycleIds(all.map((e) => e.id));
  };
}
if ($('btnMove')) {
  $('btnMove').onclick = () => openMoveDialog(selectedMoveFiles());
}
if ($('btnMoveCancel')) {
  $('btnMoveCancel').onclick = () => {
    $('dlgMove').hidden = true;
    S.moveFiles = null;
  };
}

// ------------------------------------------------------------------ 扫描共享同名处理

// 扫描共享上传：先查同名，逐个问改名另存（默认「名字 (1).ext」）、替换或跳过，再入队。
async function uploadScanPaths(paths, shareId, scanPath) {
  if (!paths || !paths.length || !shareId) return;
  const plan = await call(api().PlanScanUpload, paths, shareId, scanPath || '');
  let decisions = {};
  if (plan && plan.conflicts && plan.conflicts.length) {
    decisions = await askSameNames(plan);
    if (!decisions) return;
  }
  const n = await call(api().UploadScanResolved, paths, shareId, scanPath || '', decisions);
  if (n > 0) { toast(`已加入 ${n} 个文件到上传队列`); openTray(); }
  else if (n < 0) toast('已创建文件夹');
  else toast('同名文件已全部跳过');
}

const BAD_FILE_NAME = /[\\/:*?"<>|]/;

// 「名字 (n).ext」从 1 往上找第一个可用的
function suggestSameName(name, free) {
  const dot = name.lastIndexOf('.');
  const stem = dot > 0 ? name.slice(0, dot) : name;
  const ext = dot > 0 ? name.slice(dot) : '';
  for (let n = 1; n < 10000; n++) {
    const c = `${stem} (${n})${ext}`;
    if (free(c)) return c;
  }
  return name;
}

// 逐个弹窗处理撞名，返回 { 本机路径: {action, name} }；取消返回 null。
function askSameNames(plan) {
  return new Promise((resolve) => {
    const list = plan.conflicts;
    const taken = {};
    Object.keys(plan.taken || {}).forEach((d) => { taken[d] = new Set(plan.taken[d]); });
    const chosen = {}; // 本轮已定下的新名字，避免两个文件改成同一个名
    const free = (dir, name) => {
      const k = name.toLowerCase();
      return !(taken[dir] && taken[dir].has(k)) && !(chosen[dir] && chosen[dir].has(k));
    };
    const reserve = (dir, name) => { (chosen[dir] = chosen[dir] || new Set()).add(name.toLowerCase()); };
    const suggest = (c) => suggestSameName(c.name, (n) => free(c.dir, n));
    const out = {};
    let i = 0;

    const finish = (res) => {
      $('dlgSameName').hidden = true;
      document.removeEventListener('keydown', onKey, true);
      resolve(res);
    };
    const show = () => {
      const c = list[i];
      $('snCount').textContent = list.length > 1 ? `（${i + 1}/${list.length}）` : '';
      $('snHint').textContent = `「${c.dir || '根目录'}」里已经有${c.isDir ? '同名文件夹' : '同名文件'}「${c.name}」。`;
      $('snName').value = suggest(c);
      $('btnSnReplace').disabled = !!c.isDir;
      $('snAllRow').hidden = i >= list.length - 1;
      $('snAll').checked = false;
      $('dlgSameName').hidden = false;
      const box = $('snName');
      box.focus();
      const dot = box.value.lastIndexOf('.');
      box.setSelectionRange(0, dot > 0 ? dot : box.value.length);
    };
    const apply = (c, action, name) => {
      if (action === 'replace' && c.isDir) action = 'rename'; // 同名文件夹替换不了，改名
      if (action === 'rename') {
        name = name || suggest(c);
        reserve(c.dir, name);
        out[c.path] = { action, name };
      } else {
        out[c.path] = { action, name: '' };
      }
    };
    const decide = (action) => {
      const c = list[i];
      let name = '';
      if (action === 'rename') {
        name = $('snName').value.trim();
        if (!name) return toast('请填写新文件名', true);
        if (BAD_FILE_NAME.test(name) || /[. ]$/.test(name)) return toast('文件名不能包含 \\ / : * ? " < > |，也不能以点或空格结尾', true);
        if (name.toLowerCase() === c.name.toLowerCase() || !free(c.dir, name)) return toast('这个名字也已存在，请换一个', true);
      }
      apply(c, action, name);
      if ($('snAll').checked) {
        for (i++; i < list.length; i++) apply(list[i], action, '');
      } else {
        i++;
      }
      if (i >= list.length) finish(out);
      else show();
    };
    const onKey = (e) => {
      if ($('dlgSameName').hidden) return;
      if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); decide('rename'); }
      else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); finish(null); }
    };
    document.addEventListener('keydown', onKey, true);
    $('btnSnRename').onclick = () => decide('rename');
    $('btnSnReplace').onclick = () => decide('replace');
    $('btnSnSkip').onclick = () => decide('skip');
    $('btnSnCancel').onclick = () => finish(null);
    show();
  });
}

// ------------------------------------------------------------------ 新建项目

if ($('btnMkdir')) {
  $('btnMkdir').onclick = async () => {
    if (S.driveOn) {
      const name = prompt('新建文件夹名称：');
      if (!name || !name.trim()) return;
      if (typeof api().DriveMkdir !== 'function') return toast('请升级用户端和储存端', true);
      await call(api().DriveMkdir, joinScanPath(S.drivePath, name.trim()));
      toast('已建文件夹');
      await loadDriveFiles();
      return;
    }
    if (!S.share || !S.share.canUpload) {
      toast('没有上传权限，不能建文件夹', true);
      return;
    }
    const name = prompt('新建文件夹名称：');
    if (!name || !name.trim()) return;
    if (isScanShare(S.share)) {
      await call(api().ScanMkdir, S.share.id, S.scanPath || '', name.trim());
      toast('已建文件夹');
      await loadScan();
      return;
    }
    if (!S.project) {
      toast('请先打开一个项目', true);
      return;
    }
    await call(api().MkdirCategory, S.project.id, S.category || '', S.catPath || '', name.trim());
    if (!S.category && S.project.categories && !S.project.categories.includes(name.trim())) {
      S.project.categories = S.project.categories.concat([name.trim()]);
    }
    toast('已建文件夹');
    await loadFiles();
  };
}

// 新建项目对话框也给云端页用：NP_CLOUD 是云端的共享（储存端离线时在云端建）
let NP_CLOUD = null;
function npShare() { return NP_CLOUD || S.share; }
function npTypes() { const sh = npShare(); return (sh && sh.types) || []; }

function npSelectedType() {
  const el = $('npTypes') && $('npTypes').querySelector('.chip.on');
  return el ? (el.dataset.type || '') : '';
}

function updateNpPath() {
  const sh = npShare();
  if (!$('npPath') || !sh) return;
  const types = npTypes();
  const name = ($('npName') && $('npName').value.trim()) || '名称';
  const parts = [sh.name];
  if (types.length) parts.push(npSelectedType() || '业务类型');
  parts.push(name);
  $('npPath').textContent = '路径预览：' + parts.join(' \\ ');
}

function fillNpTypes() {
  const sh = npShare();
  const types = npTypes();
  if ($('npTypeRow')) $('npTypeRow').hidden = types.length === 0;
  if (!types.length) {
    if ($('npPath')) $('npPath').textContent = sh ? ('路径预览：' + sh.name + ' \\ 名称') : '';
    return;
  }
  const last = S.lastType[sh.id] || S.typeFilter[sh.id] || '';
  const sel = types.includes(last) ? last : types[0];
  $('npTypes').innerHTML = types.map((t) =>
    `<span class="chip${t === sel ? ' on' : ''}" data-type="${esc(t)}">${esc(t)}</span>`).join('');
  $('npTypes').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => {
      $('npTypes').querySelectorAll('.chip').forEach((x) => x.classList.remove('on'));
      el.classList.add('on');
      updateNpPath();
    };
  });
  updateNpPath();
}

function openNewProject(cloudShare) {
  NP_CLOUD = cloudShare || null;
  const sh = npShare();
  $('npName').value = '';
  const cats = sh.categories || [];
  $('npCats').innerHTML = cats.map((c) =>
    `<span class="chip on" data-cat="${esc(c)}">${esc(c)}</span>`).join('');
  $('npCats').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => el.classList.toggle('on');
  });
  fillNpTypes();
  if ($('npHint')) {
    $('npHint').textContent = NP_CLOUD
      ? (C.view && C.view.storageOnline
        ? '项目建在云端，储存端会在十几秒内自动建出同名项目；传进去的文件储存端会自动收回。'
        : '储存端离线，项目先建在云端，可以直接往里传文件；储存端上线后会自动建出同名项目并收回文件。')
      : '勾选这个项目需要哪些分类，建好后会在储存端生成对应的文件夹。';
  }
  $('dlgProject').hidden = false;
  $('npName').focus();
}

$('btnNewProject').onclick = () => {
  if (!shareCanCreate(S.share)) {
    toast('该共享不允许新建项目', true);
    return;
  }
  openNewProject(null);
};

if ($('npName')) $('npName').oninput = updateNpPath;
$('btnNpCancel').onclick = () => { $('dlgProject').hidden = true; NP_CLOUD = null; };

$('btnNpOK').onclick = async () => {
  const name = $('npName').value.trim();
  if (!name) return toast('请填写项目名称', true);
  const cats = [...$('npCats').querySelectorAll('.chip.on')].map((el) => el.dataset.cat);
  if (!cats.length) return toast('至少勾选一个分类', true);
  const types = npTypes();
  const typ = npSelectedType();
  if (types.length && !typ) return toast('请选择业务类型', true);
  if (NP_CLOUD) {
    const sid = NP_CLOUD.id;
    const cp = await call(api().CloudCreateProject, sid, name, typ || '', cats);
    if (typ) S.lastType[sid] = typ;
    $('dlgProject').hidden = true;
    NP_CLOUD = null;
    toast(C.view && C.view.storageOnline ? '项目已建好，储存端马上会在本地建出来' : '项目已建在云端，储存端上线后自动建出来');
    C.shareId = sid; C.projectId = cp.id; C.category = (cp.categories || [])[0] || ''; C.rel = '';
    await openCloud(true);
    return;
  }
  const p = await call(api().CreateProject, S.share.id, name, cats, typ || '');
  if (typ && S.share) S.lastType[S.share.id] = typ;
  $('dlgProject').hidden = true;
  toast('项目已创建');
  await loadProjects();
  S.project = S.projects.find((x) => x.id === p.id) || S.project;
  S.category = '';
  renderProjects();
  await loadFiles();
};

S.setTypeProject = null;
function openSetType(p) {
  if (!p) return;
  const types = shareTypes();
  if (!types.length) return toast('这个共享还没有业务类型', true);
  S.setTypeProject = p;
  if ($('stHint')) $('stHint').textContent = `把项目「${p.name}」改到哪个业务类型。`;
  const cur = p.type || '';
  $('stTypes').innerHTML = ['', ...types].map((t) => {
    const on = (t || '') === cur;
    return `<span class="chip${on ? ' on' : ''}" data-type="${esc(t)}">${esc(t || '未分类')}</span>`;
  }).join('');
  $('stTypes').querySelectorAll('.chip').forEach((el) => {
    el.onclick = () => {
      $('stTypes').querySelectorAll('.chip').forEach((x) => x.classList.remove('on'));
      el.classList.add('on');
    };
  });
  $('dlgSetType').hidden = false;
}
if ($('btnStCancel')) $('btnStCancel').onclick = () => { $('dlgSetType').hidden = true; };
if ($('btnStOK')) {
  $('btnStOK').onclick = async () => {
    const p = S.setTypeProject;
    if (!p) return;
    const el = $('stTypes').querySelector('.chip.on');
    const typ = el ? (el.dataset.type || '') : '';
    await call(api().SetProjectType, p.id, typ);
    $('dlgSetType').hidden = true;
    toast(typ ? ('已设为「' + typ + '」') : '已改为未分类');
    await loadProjects();
  };
}

// ------------------------------------------------------------------ 历史版本

async function openVersions(fileID) {
  if (!iAmManager()) return toast('只有管理员和副管理员可以查看历史版本', true);
  const f = S.files.find((x) => x.id === fileID);
  const vers = await call(api().Versions, fileID);
  $('verTitle').textContent = '历史版本 · ' + (f ? f.name : '');
  const canDown = !!(S.share && S.share.canDownload);
  const origName = f ? f.name : '文件';
  $('verList').innerHTML = vers.length ? `<table>
    <thead><tr><th class="ver-time">存档时间</th><th style="width:88px">大小</th><th class="ver-ops">操作</th></tr></thead>
    <tbody>${vers.map((v) => `<tr>
      <td class="ver-time">${esc(v.savedAt)}</td>
      <td class="num">${fmtSize(v.size)}</td>
      <td class="ver-ops">
        <button type="button" class="btn sm" data-vprev="${esc(v.id)}" data-size="${esc(v.size)}" ${canDown ? '' : 'disabled'}>在线查看</button>
        <button type="button" class="btn sm" data-vdown="${esc(v.id)}" data-saved="${esc(v.savedAt)}" ${canDown ? '' : 'disabled'}>下载</button>
        <button type="button" class="btn sm primary" data-restore="${esc(v.id)}">还原为当前版本</button>
      </td>
    </tr>`).join('')}</tbody></table>` : '<div class="empty">没有历史版本</div>';

  $('verList').querySelectorAll('[data-vprev]').forEach((b) => {
    b.onclick = async () => {
      if (typeof api().PreviewVersion !== 'function') return toast('请升级用户端', true);
      const instant = await call(api().PreviewVersion, b.dataset.vprev, origName, Number(b.dataset.size) || 0);
      if (instant) toast('已用系统默认程序打开');
      else { toast('正在下载预览，完成后会自动打开'); openTray(); }
    };
  });
  $('verList').querySelectorAll('[data-vdown]').forEach((b) => {
    b.onclick = async () => {
      if (typeof api().DownloadVersion !== 'function') return toast('请升级用户端', true);
      await call(api().DownloadVersion, b.dataset.vdown, origName, b.dataset.saved || '');
      toast('已加入下载队列');
      openTray();
    };
  });
  $('verList').querySelectorAll('[data-restore]').forEach((b) => {
    b.onclick = async () => {
      if (!confirm('把这个历史版本还原为当前文件？当前文件会先被存进版本库。')) return;
      await call(api().RestoreVersion, b.dataset.restore);
      $('dlgVersions').hidden = true;
      toast('已还原');
      await loadFiles();
    };
  });
  $('dlgVersions').hidden = false;
}

$('btnVerClose').onclick = () => { $('dlgVersions').hidden = true; };

// ------------------------------------------------------------------ 连接对话框

let placesTold = false;

function applyPlaceMap(r) {
  S.placeByID = {};
  ((r && r.shares) || []).forEach((s) => { S.placeByID[s.id] = !!s.mounted; });
}

function applyPlaceStatus(r) {
  applyPlaceMap(r);
  applyPlaceHint(r);
  renderShares();
  renderPlaceShareList(r);
}

function renderPlaceShareList(r) {
  const el = $('placeShareList');
  if (!el) return;
  const shares = (r && r.shares) || [];
  if (!shares.length) {
    el.innerHTML = '<div class="empty">连上储存端后，可按共享勾选是否出现在此电脑</div>';
    return;
  }
  el.innerHTML = shares.map((s) => `
    <label class="place-row chk">
      <input type="checkbox" data-place-chk="${esc(s.id)}" ${s.mounted ? 'checked' : ''} />
      <span class="nm">${esc(s.name)}</span>
    </label>`).join('');
  el.querySelectorAll('[data-place-chk]').forEach((box) => {
    box.onchange = async () => {
      if (typeof api().SetShareNetworkPlace !== 'function') return;
      const r2 = await call(api().SetShareNetworkPlace, box.dataset.placeChk, box.checked);
      applyPlaceStatus(r2);
      if (r2 && r2.message) toast(r2.message, !!r2.warning);
    };
  });
}

async function syncPlaces(current = () => true, silent = false) {
  if (typeof api().SyncPlaces !== 'function') return;
  const r = await quiet(api().SyncPlaces);
  if (!current() || !r) return;
  applyPlaceStatus(r);
  if (r.live && r.count > 0 && !placesTold) {
    if (silent) { placesTold = true; return; }
    placesTold = true;
    toast(r.message || '已添加到此电脑的网络位置');
    if (r.warning) toast(r.warning, true);
  }
}

function parkPlaces() {
  placesTold = false;
  if (!storageFrame && !S.account.loggedIn && typeof api().ClearPlaces === 'function') {
    api().ClearPlaces().catch(() => {});
    return;
  }
  if (typeof api().ParkPlaces === 'function') {
    api().ParkPlaces().catch(() => {});
  }
}

function applyPlaceHint(r) {
  const el = $('placeHint');
  if (!el || !r) return;
  if (!r.loggedIn) {
    el.textContent = '请先登录后再添加网络位置。';
    return;
  }
  let t = r.message || '勾选后会在「此电脑 → 网络位置」出现带储存端名称的共享入口。关掉软件后入口还在，点开会提示先打开用户端。超过 4 GB 的文件 Windows 网络位置拷不进去，请用用户端的「上传文件」或拖进用户端窗口。';
  if (r.count === 0 && !r.message) t = '还没有勾选共享。在左侧点「此电脑」，或在上面勾选。';
  if (r.warning) t += ' ' + r.warning;
  el.textContent = t;
}

let ztPoll = null;
let connBusy = false;
let peerPoll = null;
let peerBusy = false;

function setConnReady(ready) {
  $('btnDiscover').disabled = !ready;
  $('btnDoConnect').disabled = !ready;
  $('connHost').disabled = !ready;
  $('connPort').disabled = !ready;
}

async function refreshZT() {
  if (typeof api().ZTConnStatus !== 'function') return;
  const nwid = ($('ztNwid') && $('ztNwid').value) || '';
  let st;
  try {
    st = await api().ZTConnStatus(nwid);
  } catch (e) {
    return;
  }
  const phase = st.phase || '';
  const ready = phase === 'ready';
  setConnReady(ready);
  if ($('ztHint')) $('ztHint').textContent = st.hint || '';
  // 已加入、等管理员在 ZeroTier 里放行：给出一句可复制的授权申请
  const waitAuth = phase === 'waiting' && /^[0-9a-f]{10}$/.test(st.address || '');
  if ($('ztAuthBox')) $('ztAuthBox').hidden = !waitAuth;
  if (waitAuth && $('ztAuthMsg')) $('ztAuthMsg').value = ztAuthText(st.address);
  if (S.ztPhase === 'waiting' && ready) toast('ZeroTier 已授权通过，正在查找储存端并申请使用…');
  S.ztPhase = phase;
  if ($('ztNwid') && st.networkId && !$('ztNwid').value) $('ztNwid').value = st.networkId;
  if ($('ztNwidRow')) $('ztNwidRow').hidden = ready;
  if ($('btnZTInstall')) $('btnZTInstall').hidden = phase !== 'missing';
  if ($('btnZTJoin')) $('btnZTJoin').hidden = phase !== 'need-join';
  if (ready && S.view === 'settings' && S.setTab === 'conn' && !S.connLooked) {
    discoverServers();
  }
}

function openConn() {
  setView('settings', 'conn');
}

$('btnConnDlg').onclick = openConn;

function ztAuthText(addr) {
  return '我的ZeroTier ID为：' + addr + '，请麻烦授权。';
}

async function copyText(text) {
  if (typeof ev()?.ClipboardSetText === 'function') {
    try { if (await ev().ClipboardSetText(text)) return true; } catch (e) { /* 换下一种 */ }
  }
  if (navigator.clipboard && navigator.clipboard.writeText) {
    try { await navigator.clipboard.writeText(text); return true; } catch (e) { /* 换下一种 */ }
  }
  const el = $('ztAuthMsg');
  if (!el) return false;
  el.focus();
  el.select();
  try { return document.execCommand('copy'); } catch (e) { return false; }
}

if ($('btnCopyZTMsg')) {
  $('btnCopyZTMsg').onclick = async () => {
    const text = ($('ztAuthMsg') && $('ztAuthMsg').value) || '';
    if (!text) return;
    if (await copyText(text)) toast('已复制，发给管理员即可');
    else toast('复制失败，请手动选中文字复制', true);
  };
}

if ($('btnZTInstall')) {
  $('btnZTInstall').onclick = async () => {
    const nwid = ($('ztNwid') && $('ztNwid').value.trim()) || '';
    $('ztHint').textContent = '正在下载并安装 ZeroTier，请在弹出的窗口确认管理员权限…';
    try {
      const msg = await call(api().ZTInstall, nwid);
      if (msg) toast(msg);
    } catch (e) { /* call 已 toast */ }
    await refreshZT();
  };
}
if ($('btnZTJoin')) {
  $('btnZTJoin').onclick = async () => {
    const nwid = ($('ztNwid') && $('ztNwid').value.trim()) || '';
    $('ztHint').textContent = '正在加入网络，请在弹出的窗口确认管理员权限…';
    try {
      const msg = await call(api().ZTJoin, nwid);
      if (msg) toast(msg);
    } catch (e) { /* call 已 toast */ }
    await refreshZT();
  };
}

function applyPlaceDoctor(r) {
  const el = $('placeDoctor');
  const fixBtn = $('btnFixWebClient');
  if (!el || !r) return;
  el.hidden = false;
  el.innerHTML = (r.checks || []).map((c) => `
    <div class="doc-row ${c.ok ? 'ok' : 'bad'}">
      <span class="doc-dot"></span>
      <div>
        <div class="doc-name">${esc(c.name)}</div>
        <div class="doc-detail">${esc(c.detail)}</div>
        ${c.hint ? `<div class="doc-hint">${esc(c.hint)}</div>` : ''}
      </div>
    </div>`).join('');
  const wc = (r.checks || []).find((c) => c.id === 'webclient');
  S.placeAlert = (wc && !wc.ok) ? (wc.detail || 'WebClient 异常') : '';
  if (fixBtn) fixBtn.hidden = !(wc && wc.canFix);
  renderShares();
}

async function runPlaceDoctor() {
  if (typeof api().PlaceDoctor !== 'function') return;
  try {
    applyPlaceDoctor(await api().PlaceDoctor());
  } catch (e) { /* 忽略 */ }
}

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

function showSettingsTab(name) {
  S.setTab = name || S.setTab || 'window';
  const panes = { conn: 'set-conn', window: 'set-window', drive: 'set-drive', places: 'set-places', scanSync: 'set-scan-sync', members: 'set-members' };
  if (S.setTab === 'members') loadMembers();
  Object.keys(panes).forEach((k) => {
    const el = $(panes[k]);
    if (el) el.hidden = k !== S.setTab;
  });
  if ($('setTabs')) {
    $('setTabs').querySelectorAll('[data-set]').forEach((b) => {
      b.classList.toggle('on', b.dataset.set === S.setTab);
    });
  }
  if (S.setTab === 'scanSync') {
    renderScanSyncSettings();
    refreshScanSyncSettings();
  }
  if (S.setTab === 'conn') {
    if (S.state) {
      if ($('connHost')) $('connHost').value = S.state.host || '';
      if ($('connPort')) $('connPort').value = S.state.port || 7820;
    }
    setConnReady(false);
    refreshZT();
    startConnPoll();
  } else {
    S.connLooked = false;
    if (ztPoll) {
      clearInterval(ztPoll);
      ztPoll = null;
    }
  }
}

async function fillDriveSettings() {
  if (typeof api().DriveSettings !== 'function') return;
  let v = {};
  try { v = await api().DriveSettings(); } catch (e) { v = {}; }
  if ($('driveFolder')) $('driveFolder').value = v.folder || '';
  if ($('btnClearDrive')) $('btnClearDrive').hidden = !v.folder;
  if ($('driveSyncOn')) $('driveSyncOn').checked = !!v.syncOn;
  if ($('driveNeedLogin')) $('driveNeedLogin').hidden = !!v.loggedIn;
  if ($('driveStatus')) {
    const parts = [];
    if (v.loggedIn && !v.folder) parts.push('请先选择本机目录');
    if (v.message) parts.push(v.message);
    if (v.quota) parts.push('占用 ' + fmtSize(v.used || 0) + ' / ' + fmtSize(v.quota));
    const locks = v.locks || [];
    if (locks.length) {
      parts.push('锁：' + locks.map((l) => (l.name || '') + ' @ ' + (l.machine || '') + ' · ' + (l.path || '')).join('；'));
    }
    $('driveStatus').textContent = parts.join('　');
  }
  if ($('driveDeleteGuard')) {
    const n = (v.pendingDeleteLocal || 0) + (v.pendingDeleteRemote || 0);
    $('driveDeleteGuard').hidden = !v.deletePaused && n === 0;
    if ($('driveDeleteHint')) {
      $('driveDeleteHint').textContent = v.deletePaused
        ? ('本机待删 ' + (v.pendingDeleteLocal || 0) + ' 个，远端待删 ' + (v.pendingDeleteRemote || 0) + ' 个（已暂停）')
        : '';
    }
  }
}

// ------------------------------------------------------------------ 项目任务

const TASK_TEXT = { pending: '未开始', doing: '进行中', done: '已完成', unassigned: '未分配' };
const TASK_QUICK = ['看现场', '资料扫描', '出初稿', '终稿', '存档'];
// barFor：当前进度条对应的项目；data：该项目的进度；mine：我的任务；edit：编辑中的进度表
const T = { barFor: '', data: null, loading: '', mine: [], edit: null, editProject: null, people: [] };

function taskApiOk() { return typeof api().ProjectTasksJSON === 'function'; }

function projectTaskText(p) {
  if (!p || !p.taskState) return '';
  if (p.taskState === 'none') return '<span class="task-sum none">未排期</span>';
  if (p.taskState === 'done') return `<span class="task-sum done">${p.taskTotal}/${p.taskTotal} · 已完成</span>`;
  return `<span class="task-sum">${p.taskDone}/${p.taskTotal} · ${esc(p.taskCurrent || '')}</span>`;
}

function myAccountId() { return (S.me && S.me.accountId) || 0; }
function iAmManager() { return !!(S.me && isManagerRole(S.me.role)); }

function taskBarVisible() {
  return taskApiOk() && !S.driveOn && !S.recycleOn && !!S.project && !!S.share && !isScanShare(S.share);
}

async function refreshTaskBar(force) {
  const bar = $('taskBar');
  if (!bar) return;
  if (!taskBarVisible()) { bar.hidden = true; return; }
  const pid = S.project.id;
  if (!force && T.barFor === pid && T.data) return renderTaskBar();
  if (T.loading === pid) return;
  T.loading = pid;
  let data = null;
  try { data = JSON.parse(await api().ProjectTasksJSON(pid) || 'null'); } catch (e) { data = null; }
  T.loading = '';
  if (!S.project || S.project.id !== pid) return;
  T.barFor = pid;
  T.data = data || { steps: [] }; // 旧储存端没有任务接口时不再反复请求
  renderTaskBar();
}

function taskRowButtons(pid, a) {
  const mine = a.accountId && a.accountId === myAccountId();
  const btns = [];
  if (mine && a.status === 'pending') btns.push(`<button class="btn sm" data-task="${esc(a.id)}" data-from="pending" data-to="doing" data-pid="${esc(pid)}">开始</button>`);
  if (mine && a.status === 'doing') btns.push(`<button class="btn sm primary" data-task="${esc(a.id)}" data-from="doing" data-to="done" data-pid="${esc(pid)}">完成</button>`);
  if (iAmManager() && a.status !== 'pending') {
    const back = a.status === 'done' ? 'doing' : 'pending';
    btns.push(`<button class="btn sm" data-task="${esc(a.id)}" data-from="${esc(a.status)}" data-to="${back}" data-pid="${esc(pid)}" title="退回到「${TASK_TEXT[back]}」">退回</button>`);
  }
  return btns.join('');
}

function renderTaskBar() {
  const bar = $('taskBar');
  const d = T.data;
  if (!bar || !taskBarVisible() || !d) { if (bar) bar.hidden = true; return; }
  const sum = d.summary || {};
  const steps = d.steps || [];
  if (!steps.length) {
    if (!d.canEdit) { bar.hidden = true; return; }
    bar.innerHTML = '<div class="tb-head"><span class="tb-title">项目进度</span><span class="hint" style="margin:0">还没排任务</span>' +
      '<span class="spacer" style="flex:1"></span><button class="btn sm primary" id="btnTaskEdit">创建任务</button></div>';
    bar.hidden = false;
    $('btnTaskEdit').onclick = () => openTaskEditor();
    return;
  }
  const pct = sum.total ? Math.round((sum.done / sum.total) * 100) : 0;
  const head = `<div class="tb-head">
    <span class="tb-title">项目进度</span>
    <span class="tb-prog"><i style="width:${pct}%"></i></span>
    <span>${sum.done}/${sum.total}${sum.state === 'done' ? ' · 已完成' : (sum.current ? ' · 当前：' + esc(sum.current) : '')}</span>
    ${sum.startedAt ? `<span class="hint" style="margin:0">开始于 ${esc(sum.startedAt)}</span>` : ''}
    ${sum.state === 'done' && sum.completedAt ? `<span class="hint" style="margin:0">完成于 ${esc(sum.completedAt)}</span>` : ''}
    <span class="spacer" style="flex:1"></span>
    <button class="btn sm" id="btnTaskRefresh">刷新</button>
    ${d.canEdit ? '<button class="btn sm primary" id="btnTaskEdit">编辑任务</button>' : ''}
  </div>`;
  const cards = steps.map((st, i) => {
    const rows = (st.assignments || []).map((a) => {
      const mine = a.accountId && a.accountId === myAccountId();
      const t = a.status === 'done' ? a.completedAt : (a.status === 'doing' ? a.startedAt : '');
      return `<div class="tb-row${mine ? ' mine' : ''}">
        ${a.role ? esc(a.role) + '：' : ''}${esc(a.accountName || '')}${mine ? '（我）' : ''}
        <span class="task-tag ${esc(a.status)}" title="${esc(t || '')}">${TASK_TEXT[a.status] || esc(a.status)}</span>
        ${taskRowButtons(d.projectId, a)}
      </div>`;
    }).join('') || '<div class="tb-row"><span class="task-tag unassigned">未分配</span></div>';
    return `<div class="tb-step ${esc(st.state)}">
      <div class="tb-name">${i + 1}. ${esc(st.name)} <span class="task-tag ${esc(st.state)}">${TASK_TEXT[st.state] || ''}</span></div>
      ${rows}
    </div>`;
  }).join('');
  bar.innerHTML = head + `<div class="tb-steps">${cards}</div>`;
  bar.hidden = false;
  $('btnTaskRefresh').onclick = () => refreshTaskBar(true);
  if ($('btnTaskEdit')) $('btnTaskEdit').onclick = () => openTaskEditor();
  bar.querySelectorAll('[data-task]').forEach((b) => { b.onclick = () => changeTaskStatus(b); });
}

async function changeTaskStatus(b) {
  const pid = b.dataset.pid, aid = b.dataset.task, from = b.dataset.from, to = b.dataset.to;
  if (to === 'done' && !confirm('确认标记为已完成？会写入项目操作记录。')) return;
  if (b.textContent === '退回' && !confirm(`退回到「${TASK_TEXT[to]}」？`)) return;
  b.disabled = true;
  let data = null;
  try {
    data = JSON.parse(await call(api().SetTaskStatus, pid, aid, from, to) || 'null');
  } catch (e) {
    b.disabled = false;
    if (S.project && S.project.id === pid) refreshTaskBar(true);
    if (S.view === 'tasks') loadMyTasks();
    return;
  }
  toast(to === 'done' ? '已完成' : (to === 'doing' ? '已开始' : '已退回'));
  if (S.project && S.project.id === pid) { T.barFor = pid; T.data = data; renderTaskBar(); }
  updateProjectSummary(pid, data && data.summary);
  if (S.view === 'tasks') loadMyTasks();
  else refreshTaskEntry();
}

function updateProjectSummary(pid, sum) {
  if (!sum) return;
  const p = (S.projects || []).find((x) => x.id === pid);
  if (!p) return;
  p.taskDone = sum.done; p.taskTotal = sum.total; p.taskCurrent = sum.current; p.taskState = sum.state;
  renderProjects();
}

// ---- 我的任务

async function refreshTaskEntry() {
  const btn = $('taskEntry');
  if (!btn) return;
  const connected = S.state && S.state.status === 'ok';
  if (!connected || typeof api().MyTasks !== 'function') { btn.hidden = true; return; }
  if (!S.me) await refreshMyRole();
  if (!S.me || !S.me.accountId) { btn.hidden = true; return; }
  let list = null;
  try { list = await api().MyTasks(); } catch (e) { list = null; }
  if (!list) { btn.hidden = true; return; }
  T.mine = list;
  btn.hidden = false;
  const n = list.filter((t) => t.status !== 'done').length;
  $('taskBadge').textContent = String(n);
  $('taskBadge').hidden = n === 0;
}

function myTaskRow(t) {
  const when = t.status === 'done' ? ('完成于 ' + (t.completedAt || '')) : (t.startedAt ? '开始于 ' + t.startedAt : '');
  const sub = [t.shareName || '', t.type || '未分类'].filter(Boolean).join(' · ');
  return `<tr>
    <td>${esc(t.projectName)}<div class="sub">${esc(sub)}</div></td>
    <td>第 ${t.stepSort}/${t.stepTotal} 步 · <b>${esc(t.stepName)}</b>${t.role ? `<div class="sub">分工：${esc(t.role)}</div>` : ''}</td>
    <td><span class="task-tag ${esc(t.status)}">${TASK_TEXT[t.status] || esc(t.status)}</span></td>
    <td><div class="sub">${esc(when)}</div></td>
    <td class="act-cell">
      ${taskRowButtons(t.projectId, { id: t.assignmentId, accountId: myAccountId(), status: t.status })}
      <button class="btn sm" data-open="${esc(t.projectId)}" data-share="${esc(t.shareId)}">打开项目</button>
    </td>
  </tr>`;
}

function visibleMyTasks() {
  const all = T.mine || [];
  if (S.mtFilter === 'done') return all.filter((t) => t.status === 'done');
  if (S.mtFilter === 'all') return all;
  return all.filter((t) => t.status !== 'done');
}

function syncMtTabs() {
  if (!$('mtTabs')) return;
  $('mtTabs').querySelectorAll('[data-mt]').forEach((b) => {
    b.classList.toggle('on', b.dataset.mt === (S.mtFilter || 'todo'));
  });
}

async function loadMyTasks() {
  await refreshTaskEntry();
  const todo = (T.mine || []).filter((t) => t.status !== 'done');
  const done = (T.mine || []).filter((t) => t.status === 'done');
  if ($('mtTodoN')) $('mtTodoN').textContent = todo.length ? `${todo.length}` : '';
  if ($('mtDoneN')) $('mtDoneN').textContent = done.length ? `${done.length}` : '';
  syncMtTabs();
  const rows = visibleMyTasks();
  const empty = S.mtFilter === 'done' ? '还没有完成的任务。' : (S.mtFilter === 'all' ? '还没有派给你的任务。' : '没有未完成的任务。');
  const body = $('mtBody') || $('mtTodo');
  if (body) body.innerHTML = rows.map(myTaskRow).join('') || `<tr><td class="sub" colspan="5">${empty}</td></tr>`;
  const root = $('taskPage') || document;
  root.querySelectorAll('[data-task]').forEach((b) => { b.onclick = () => changeTaskStatus(b); });
  root.querySelectorAll('[data-open]').forEach((b) => {
    b.onclick = async () => {
      T.barFor = '';
      setView('files');
      await openUploadDest({ shareId: b.dataset.share, projectId: b.dataset.open });
    };
  });
}

if ($('taskEntry')) {
  $('taskEntry').onclick = () => setView('tasks');
}
if ($('btnMtReload')) $('btnMtReload').onclick = loadMyTasks;
if ($('mtTabs')) {
  $('mtTabs').querySelectorAll('[data-mt]').forEach((b) => {
    b.onclick = () => {
      S.mtFilter = b.dataset.mt || 'todo';
      loadMyTasks();
    };
  });
}

// ---- 创建 / 编辑任务

function personOptions(selected) {
  const opts = ['<option value="0">选择负责人</option>'];
  let found = !selected;
  T.people.forEach((p) => {
    if (p.accountId === selected) found = true;
    opts.push(`<option value="${p.accountId}" ${p.accountId === selected ? 'selected' : ''}>${esc(p.name)}${p.role === 'owner' ? '（管理员）' : (p.role === 'deputy' ? '（副管理员）' : '')}</option>`);
  });
  if (!found) {
    const old = T.edit && T.edit.flatMap((s) => s.assignments).find((a) => a.accountId === selected);
    opts.push(`<option value="${selected}" selected>${esc((old && old.accountName) || ('账号 ' + selected))}（已不在名单）</option>`);
  }
  return opts.join('');
}

function syncTaskEditor() {
  if (!T.edit) return;
  $('teSteps').querySelectorAll('.te-step').forEach((el) => {
    const st = T.edit[Number(el.dataset.i)];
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

function renderTaskEditor() {
  const html = T.edit.map((st, i) => {
    const rows = st.assignments.map((a, j) => `<div class="te-row" data-j="${j}">
      <input type="text" data-f="role" maxlength="20" placeholder="分工（可不填）" value="${esc(a.role || '')}" />
      <select data-f="who">${personOptions(a.accountId)}</select>
      ${a.status && a.status !== 'pending' ? `<span class="task-tag ${esc(a.status)}" title="换人后该行重新开始">${TASK_TEXT[a.status]}</span>` : ''}
      <button class="btn sm" data-act="rm-row" title="移除这个人">移除</button>
    </div>`).join('');
    return `<div class="te-step" data-i="${i}">
      <div class="te-head">
        <span class="te-idx">${i + 1}.</span>
        <input type="text" data-f="name" maxlength="40" placeholder="进度名称，如 看现场" value="${esc(st.name || '')}" />
        <button class="btn sm" data-act="up" ${i === 0 ? 'disabled' : ''} title="上移">↑</button>
        <button class="btn sm" data-act="down" ${i === T.edit.length - 1 ? 'disabled' : ''} title="下移">↓</button>
        <button class="btn sm danger" data-act="rm-step">删除</button>
      </div>
      ${rows}
      <div class="te-add"><button class="btn sm" data-act="add-row">${st.assignments.length ? '再加一人' : '指定负责人'}</button></div>
    </div>`;
  }).join('') || '<p class="hint">还没有进度，点下方「添加进度」或常用名称。</p>';
  $('teSteps').innerHTML = html;
  $('teSteps').querySelectorAll('button[data-act]').forEach((b) => {
    b.onclick = () => {
      syncTaskEditor();
      const i = Number(b.closest('.te-step').dataset.i);
      const act = b.dataset.act;
      if (act === 'up' && i > 0) [T.edit[i - 1], T.edit[i]] = [T.edit[i], T.edit[i - 1]];
      if (act === 'down' && i < T.edit.length - 1) [T.edit[i + 1], T.edit[i]] = [T.edit[i], T.edit[i + 1]];
      if (act === 'rm-step') {
        const st = T.edit[i];
        if (st.assignments.some((a) => a.status && a.status !== 'pending') &&
            !confirm(`「${st.name}」已有人开始或完成，删除后记录一并清掉。确定删除？`)) return;
        T.edit.splice(i, 1);
      }
      if (act === 'add-row') T.edit[i].assignments.push({ id: '', role: '', accountId: 0 });
      if (act === 'rm-row') T.edit[i].assignments.splice(Number(b.closest('.te-row').dataset.j), 1);
      renderTaskEditor();
    };
  });
}

function addTaskStep(name) {
  syncTaskEditor();
  T.edit.push({ id: '', name: name || '', assignments: [{ id: '', role: '', accountId: 0 }] });
  renderTaskEditor();
  const inputs = $('teSteps').querySelectorAll('[data-f="name"]');
  if (inputs.length && !name) inputs[inputs.length - 1].focus();
}

async function openTaskEditor() {
  if (!S.project || !T.data) return;
  if (!iAmManager()) return toast('只有管理员和副管理员可以创建任务', true);
  let people = [];
  try { people = JSON.parse(await call(api().AssigneesJSON) || '[]'); } catch (e) { return; }
  T.people = people || [];
  T.editProject = { id: T.data.projectId, rev: T.data.rev, name: S.project.name };
  T.edit = (T.data.steps || []).map((st) => ({
    id: st.id, name: st.name,
    assignments: (st.assignments || []).map((a) => ({
      id: a.id, role: a.role, accountId: a.accountId, accountName: a.accountName, status: a.status,
    })),
  }));
  $('teTitle').textContent = (T.edit.length ? '编辑任务：' : '创建任务：') + S.project.name;
  $('teErr').hidden = true;
  $('teQuick').innerHTML = TASK_QUICK.map((n) => `<button type="button" class="chip" data-quick="${esc(n)}">${esc(n)}</button>`).join('');
  $('teQuick').querySelectorAll('[data-quick]').forEach((b) => { b.onclick = () => addTaskStep(b.dataset.quick); });
  if (!T.people.length) {
    $('teErr').textContent = '本储存端还没有已登录本站的成员，暂时只能建进度、不能指定负责人。';
    $('teErr').hidden = false;
  }
  renderTaskEditor();
  $('dlgTaskEdit').hidden = false;
}

$('btnTeAddStep').onclick = () => addTaskStep('');
$('btnTeCancel').onclick = () => { $('dlgTaskEdit').hidden = true; };
$('btnTeSave').onclick = async () => {
  syncTaskEditor();
  const steps = [];
  for (let i = 0; i < T.edit.length; i++) {
    const st = T.edit[i];
    const name = (st.name || '').trim();
    if (!name) return showTeErr(`第 ${i + 1} 条进度没有名称`);
    const rows = st.assignments.filter((a) => a.accountId || (a.role || '').trim());
    if (rows.some((a) => !a.accountId)) return showTeErr(`「${name}」有一行没选负责人`);
    steps.push({ id: st.id || '', name, assignments: rows.map((a) => ({ id: a.id || '', role: (a.role || '').trim(), accountId: a.accountId })) });
  }
  const pid = T.editProject.id;
  let data = null;
  try {
    data = JSON.parse(await api().SaveProjectSteps(pid, T.editProject.rev, JSON.stringify(steps)) || 'null');
  } catch (e) {
    return showTeErr(String((e && e.message) || e));
  }
  $('dlgTaskEdit').hidden = true;
  toast('任务已保存');
  if (S.project && S.project.id === pid) { T.barFor = pid; T.data = data; renderTaskBar(); }
  updateProjectSummary(pid, data && data.summary);
  refreshTaskEntry();
};

function showTeErr(msg) {
  $('teErr').textContent = msg;
  $('teErr').hidden = false;
}

// ------------------------------------------------------------------ 成员（管理员、副管理员）

const ROLE_TEXT = { owner: '管理员', deputy: '副管理员', member: '成员', unverified: '未验证' };
const PERM_KINDS = [['download', '下'], ['upload', '上'], ['delete', '删'], ['move', '移'], ['cloud', '云']];
// 扫描共享没有项目：移动项目、关闭云端都不适用
const permNA = (k, s) => (k === 'move' || k === 'cloud') && s.kind === 'scan';
const M = { page: null, sel: new Set(), selDev: new Set(), deputies: new Set() };

async function refreshMyRole() {
  if (typeof api().RefreshMe !== 'function') { S.me = null; return null; }
  try { S.me = await api().RefreshMe(); } catch (e) { S.me = null; }
  return S.me;
}

function isManagerRole(r) { return r === 'owner' || r === 'deputy'; }

function memPermText(perms, shares) {
  if (!shares.length) return '<span class="sub">还没有共享</span>';
  return shares.map((s) => {
    const p = (perms && perms[s.id]) || {};
    const t = PERM_KINDS.filter(([k]) => p[k] && !permNA(k, s)).map(([, v]) => v).join('');
    return `${esc(s.name)}：${t || '无'}`;
  }).join(' · ');
}

function canEditMember(m) {
  const my = M.page && M.page.myRole;
  if (my === 'owner') return m.role !== 'owner';
  return m.role === 'member';
}

function clearMembersPage() {
  M.page = null;
  M.sel.clear();
  M.selDev.clear();
  M.deputies = new Set();
  if ($('memRoleLine')) $('memRoleLine').textContent = '';
  if ($('memPending')) $('memPending').innerHTML = '';
  if ($('memRows')) $('memRows').innerHTML = '';
  if ($('memUnver')) $('memUnver').innerHTML = '';
  if ($('memPendingSec')) $('memPendingSec').hidden = true;
  if ($('memUnverSec')) $('memUnverSec').hidden = true;
  if ($('memEditor')) $('memEditor').hidden = true;
  if ($('btnMemBatch')) $('btnMemBatch').disabled = true;
  if ($('btnMemSaveDeputies')) $('btnMemSaveDeputies').hidden = true;
  if ($('memSel')) $('memSel').textContent = '';
  if ($('memAll')) $('memAll').checked = false;
}

async function loadMembers() {
  $('memErr').hidden = true;
  clearMembersPage();
  if (typeof api().MembersJSON !== 'function') return;
  let page = null;
  try {
    page = JSON.parse(await api().MembersJSON() || 'null');
  } catch (e) {
    $('memErr').textContent = String((e && e.message) || e);
    $('memErr').hidden = false;
    return;
  }
  if (!page) return;
  page.members = page.members || [];
  page.pending = page.pending || [];
  page.unverified = page.unverified || [];
  page.shares = page.shares || [];
  M.page = page;
  M.sel.clear();
  M.selDev.clear();
  M.deputies = new Set(page.deputyIds || []);
  const owner = page.members.find((m) => m.role === 'owner');
  const ownerName = page.ownerName || (owner && owner.name) || (page.ownerId ? '账号 ' + page.ownerId : '');
  $('memRoleLine').textContent = (ownerName ? `管理员：${ownerName}（激活储存端的账号）。` : '储存端尚未激活，暂无管理员。') +
    `你是${ROLE_TEXT[page.myRole] || page.myRole}。` +
    (page.myRole === 'owner' ? '可设副管理员、改所有人的权限。' : '可批准设备、改普通成员的权限；副管理员名单只有管理员能改。');
  renderMembers();
}

function renderMembers() {
  const page = M.page;
  const isOwner = page.myRole === 'owner';
  $('memDeputyHead').hidden = false;
  $('btnMemSaveDeputies').hidden = !isOwner;

  $('memPendingSec').hidden = !page.pending.length;
  $('memPending').innerHTML = page.pending.map((d) => `<tr data-id="${esc(d.id)}">
    <td>${esc(d.name || d.machine)}<div class="sub">${esc(d.machine)} · ${esc(d.ip || '')}${d.verified ? '' : ' · 未登录本站'}</div></td>
    <td class="act-cell">
      <button class="btn sm primary" data-act="approve" title="按该账号其他电脑的权限批准">批准</button>
      <button class="btn sm" data-act="approve-edit">设权限后批准</button>
      <button class="btn sm danger" data-act="reject">拒绝</button>
    </td></tr>`).join('');
  $('memPending').querySelectorAll('button').forEach((b) => {
    b.onclick = () => onPendingAct(b.closest('tr').dataset.id, b.dataset.act);
  });

  $('memRows').innerHTML = page.members.map((m) => {
    const can = canEditMember(m);
    const depCell = m.role === 'owner'
      ? '<span class="sub">—</span>'
      : `<label><input type="checkbox" data-dep="${m.accountId}" ${M.deputies.has(m.accountId) ? 'checked' : ''} ${isOwner ? '' : 'disabled'} /> 副管理员</label>`;
    const meta = `${esc(m.machines || '')}${m.devices > 1 ? `（${m.devices} 台）` : ''}` +
      (m.permsUpdatedBy ? ` · ${esc(m.permsUpdatedBy)} 于 ${esc(m.permsUpdatedAt || '')} 修改` : '');
    return `<tr>
      <td><input type="checkbox" data-acc="${m.accountId}" ${can ? '' : 'disabled'} /></td>
      <td>${esc(m.name)}<div class="sub">${meta}</div></td>
      <td><span class="mem-role ${esc(m.role)}">${ROLE_TEXT[m.role] || esc(m.role)}</span></td>
      <td>${isManagerRole(m.role) ? '<span class="sub">全部共享</span>' : memPermText(m.perms, page.shares)}${m.permsMixed ? '<div class="sub">名下电脑权限不一致，批量设置后统一</div>' : ''}</td>
      <td>${depCell}</td>
    </tr>`;
  }).join('') || '<tr><td colspan="5" class="sub">还没有登录过本站账号的成员。</td></tr>';

  $('memUnverSec').hidden = !page.unverified.length;
  $('memUnver').innerHTML = page.unverified.map((d) => `<tr>
    <td style="width:28px"><input type="checkbox" data-dev="${esc(d.id)}" /></td>
    <td>${esc(d.name || d.machine)}<div class="sub">${esc(d.machine)} · ${esc(d.ip || '')}${d.legacyAdmin ? ' · 旧版管理员' : ''}</div></td>
    <td>${memPermText(d.perms, page.shares)}</td>
  </tr>`).join('');

  $('memRows').querySelectorAll('input[data-acc]').forEach((cb) => {
    cb.onchange = () => {
      const id = Number(cb.dataset.acc);
      if (cb.checked) M.sel.add(id); else M.sel.delete(id);
      updateMemSel();
    };
  });
  $('memRows').querySelectorAll('input[data-dep]').forEach((cb) => {
    cb.onchange = () => {
      const id = Number(cb.dataset.dep);
      if (cb.checked) M.deputies.add(id); else M.deputies.delete(id);
    };
  });
  $('memUnver').querySelectorAll('input[data-dev]').forEach((cb) => {
    cb.onchange = () => {
      if (cb.checked) M.selDev.add(cb.dataset.dev); else M.selDev.delete(cb.dataset.dev);
      updateMemSel();
    };
  });
  $('memAll').checked = false;
  updateMemSel();
}

function updateMemSel() {
  const n = M.sel.size + M.selDev.size;
  $('btnMemBatch').disabled = n === 0;
  $('memSel').textContent = n ? `已选 ${M.sel.size} 人${M.selDev.size ? ' + ' + M.selDev.size + ' 台未登录设备' : ''}` : '';
}

$('memAll').onchange = () => {
  const on = $('memAll').checked;
  $('memRows').querySelectorAll('input[data-acc]:not(:disabled)').forEach((cb) => {
    cb.checked = on;
    const id = Number(cb.dataset.acc);
    if (on) M.sel.add(id); else M.sel.delete(id);
  });
  updateMemSel();
};

// openMemEditor 在成员页下方展开权限表。onOk(permsJSON) 负责提交。
function openMemEditor(title, base, onOk) {
  const shares = M.page.shares;
  if (!shares.length) return toast('储存端还没有共享', true);
  $('memEditorTitle').textContent = title;
  $('memEditorRows').innerHTML = shares.map((s) => {
    const p = (base && base[s.id]) || {};
    return `<tr><td>${esc(s.name)}</td>` + PERM_KINDS.map(([k]) => permNA(k, s)
      ? '<td></td>'
      : `<td><input type="checkbox" data-share="${esc(s.id)}" data-kind="${k}" ${p[k] ? 'checked' : ''} /></td>`).join('') + '</tr>';
  }).join('');
  const root = $('memEditor');
  root.querySelectorAll('input[data-mem-all]').forEach((all) => {
    const boxes = () => root.querySelectorAll(`input[data-share][data-kind="${all.dataset.memAll}"]`);
    const sync = () => {
      const b = boxes();
      let n = 0;
      b.forEach((x) => { if (x.checked) n++; });
      all.checked = b.length > 0 && n === b.length;
      all.indeterminate = n > 0 && n < b.length;
    };
    all.onchange = () => { boxes().forEach((x) => { x.checked = all.checked; }); all.indeterminate = false; };
    boxes().forEach((x) => x.addEventListener('change', sync));
    sync();
  });
  root.hidden = false;
  root.scrollIntoView({ block: 'nearest' });
  $('btnMemEditCancel').onclick = () => { root.hidden = true; };
  $('btnMemEditOk').onclick = async () => {
    const perms = {};
    $('memEditorRows').querySelectorAll('input[data-share]').forEach((cb) => {
      const s = cb.dataset.share;
      perms[s] = perms[s] || { download: false, upload: false, delete: false, move: false, cloud: false };
      perms[s][cb.dataset.kind] = cb.checked;
    });
    await onOk(JSON.stringify(perms));
    root.hidden = true;
    loadMembers();
  };
}

$('btnMemBatch').onclick = () => {
  if (!M.page) return;
  const accs = [...M.sel];
  const devs = [...M.selDev];
  const first = M.page.members.find((m) => m.accountId === accs[0]);
  const firstDev = M.page.unverified.find((d) => d.id === devs[0]);
  const base = (first && first.perms) || (firstDev && firstDev.perms) || {};
  const who = accs.length + devs.length === 1
    ? ((first && first.name) || (firstDev && (firstDev.name || firstDev.machine)) || '')
    : `所选 ${accs.length + devs.length} 项`;
  openMemEditor(`设置权限：${who}`, base, async (permsJSON) => {
    const n = await call(api().SetMemberPerms, accs, devs, permsJSON);
    toast(`已更新 ${n} 台电脑的权限`);
  });
};

$('btnMemSaveDeputies').onclick = async () => {
  if (!M.page) return;
  await call(api().SetDeputies, [...M.deputies]);
  toast('副管理员已保存');
  await refreshMyRole();
  loadMembers();
};

$('btnMemReload').onclick = loadMembers;

async function onPendingAct(id, act) {
  if (!M.page) return;
  const d = M.page.pending.find((x) => x.id === id);
  if (!d) return;
  const who = d.name || d.machine;
  if (act === 'reject') {
    if (!confirm(`拒绝「${who}」的连接申请？`)) return;
    await call(api().RejectMember, id);
    toast('已拒绝');
    return loadMembers();
  }
  if (act === 'approve') {
    await call(api().ApproveMember, id, '');
    toast(d.verified ? '已批准，权限沿用该账号其他电脑' : '已批准（未登录本站，暂无权限，请再设权限）');
    return loadMembers();
  }
  const same = d.accountId ? M.page.members.find((m) => m.accountId === d.accountId) : null;
  openMemEditor(`批准并设置权限：${who}`, (same && same.perms) || {}, async (permsJSON) => {
    await call(api().ApproveMember, id, permsJSON);
    toast('已批准并保存权限');
  });
}

async function applyMembersTab() {
  const me = await refreshMyRole();
  const show = !!(me && isManagerRole(me.role));
  if ($('setTabMembers')) $('setTabMembers').hidden = !show;
  return show;
}

async function openSettings(tab) {
  applyMembersTab();
  await fillWindowPrefs();
  const driveOk = S.driveServerOn !== false;
  if (driveOk) await fillDriveSettings();
  const logged = !!(S.account && S.account.loggedIn);
  applyDriveAvailability();
  if ($('winNeedLogin')) $('winNeedLogin').hidden = logged;
  if ($('placeNeedLogin')) $('placeNeedLogin').hidden = logged;
  if ($('placeBlock')) $('placeBlock').hidden = !logged;
  const next = tab || (logged && driveOk ? 'drive' : 'window');
  setView('settings', next);
  if (!logged) return;
  if (typeof api().PlaceSettings !== 'function') return;
  try {
    applyPlaceStatus(await api().PlaceSettings());
  } catch (e) { /* 忽略 */ }
  await runPlaceDoctor();
}

$('btnUserManual').onclick = () => {
  const dialog = $('userManualDialog');
  const frame = $('userManualFrame');
  if (!frame.hasAttribute('src')) frame.src = 'manual/guide.html';
  dialog.showModal();
};
$('btnSettings').onclick = () => openSettings();
if ($('btnBackFiles')) $('btnBackFiles').onclick = () => setView('files');
if ($('setTabs')) {
  $('setTabs').querySelectorAll('[data-set]').forEach((b) => {
    b.onclick = () => showSettingsTab(b.dataset.set);
  });
}
$('scanSyncList').onclick = (e) => {
  const button = e.target.closest('button[data-action]');
  if (!button) return;
  if (button.dataset.action === 'run') {
    mutateScanSync(async () => {
      await call(api().RunScanSync);
      toast('已请求同步');
    });
    return;
  }
  const id = button.closest('[data-share-id]').dataset.shareId;
  const setting = scanSyncShare(id);
  switch (button.dataset.action) {
    case 'rule-tab': {
      const kind = button.dataset.ruleKind;
      scanSyncRuleTabs.set(id, kind);
      renderScanSyncSettings();
      scanSyncSettingsCard(id)?.querySelector('[data-action="rule-tab"][aria-pressed="true"]')?.focus();
      break;
    }
    case 'pick':
      mutateScanSync(async (current) => {
        const dir = await call(api().PickScanSyncDirectory);
        if (!dir || !current()) return;
        await call(api().SetScanSyncTarget, id, dir, !!setting?.keepDeleted);
        toast(setting?.localRoot && setting.localRoot !== dir ? '已更改同步位置，原位置的文件保留' : '已保存同步位置');
      });
      break;
    case 'open':
      if (setting?.localRoot) call(api().OpenFolder, setting.localRoot).catch(() => {});
      break;
    case 'branch':
      toggleScanSyncRule(id, button.dataset.path, button.dataset.ruleKind);
      break;
  }
};
$('scanSyncList').onchange = (e) => {
  const input = e.target;
  const card = input.closest('[data-share-id]');
  if (!card) return;
  const id = card.dataset.shareId;
  const setting = scanSyncShare(id);
  const checked = input.checked;
  const action = input.dataset.action;
  if (action === 'keep') {
    input.checked = !!setting?.keepDeleted;
    if (setting?.localRoot) mutateScanSync(() => call(api().SetScanSyncTarget, id, setting.localRoot, checked));
  }
  if (action === 'root') {
    input.checked = !!setting?.folders?.[''];
    if (!checked || confirm('将同步整个共享及其下级文件夹，首次同步可能需要较多时间和磁盘空间。继续吗？')) {
      toggleScanSyncRule(id, '', 'folders', checked);
    }
  }
};
if ($('btnPickDrive')) {
  $('btnPickDrive').onclick = async () => {
    if (typeof api().PickDriveFolder !== 'function') return toast('请升级用户端', true);
    await call(api().PickDriveFolder);
    await fillDriveSettings();
  };
}
if ($('btnClearDrive')) {
  $('btnClearDrive').onclick = async () => {
    if (typeof api().ClearDriveFolder !== 'function') return toast('请升级用户端', true);
    if (!confirm('清除同步目录后将停止双向同步。\n远端网盘和本机文件夹里的文件都不会删。')) return;
    await call(api().ClearDriveFolder);
    await fillDriveSettings();
    toast('已清除同步目录');
  };
}
if ($('btnConfirmDriveDeletes')) {
  $('btnConfirmDriveDeletes').onclick = async () => {
    if (typeof api().ConfirmDriveDeletes !== 'function') return toast('请升级用户端', true);
    if (!confirm('确认后，下一轮同步将执行已暂停的删除。\n本机删除会先移入同步目录下的 .xt-trash，远端删除进网盘回收站。')) return;
    await call(api().ConfirmDriveDeletes);
    await fillDriveSettings();
    toast('已确认，下一轮同步将执行删除');
  };
}
if ($('driveSyncOn')) {
  $('driveSyncOn').onchange = async () => {
    if (typeof api().SetDriveSync !== 'function') return;
    try {
      await call(api().SetDriveSync, $('driveSyncOn').checked);
    } catch (e) {
      $('driveSyncOn').checked = false;
    }
    await fillDriveSettings();
  };
}
$('btnOpenPC').onclick = async () => {
  if (typeof api().OpenThisPC !== 'function') return toast('当前程序过旧，请检查更新', true);
  await call(api().OpenThisPC);
};
if ($('btnPlaceDoctor')) {
  $('btnPlaceDoctor').onclick = () => runPlaceDoctor();
}
if ($('btnFixWebClient')) {
  $('btnFixWebClient').onclick = async () => {
    if (typeof api().FixWebClient !== 'function') return;
    const msg = await call(api().FixWebClient);
    if (msg) toast(msg);
    await runPlaceDoctor();
  };
}

function mergeFoundServers(replies) {
  const previous = new Map();
  for (const server of S.foundServers) {
    previous.set(server, { host: server.host, apiPort: server.apiPort });
    server.responded = false;
  }
  for (const reply of replies) {
    const byId = reply.installId && S.foundServers.find((s) => s.installId === reply.installId);
    const byAddress = S.foundServers.find((s) => samePeer(s.host, s.apiPort, reply.host, reply.apiPort));
    const server = byId || byAddress;
    if (byId && byAddress && byId !== byAddress) S.foundServers.splice(S.foundServers.indexOf(byAddress), 1);
    if (!server) {
      S.foundServers.push({ ...reply, responded: true });
      continue;
    }
    const old = previous.get(server);
    const sameAsPrevious = old && samePeer(old.host, old.apiPort, reply.host, reply.apiPort);
    if (!server.responded || byAddress === server || sameAsPrevious) {
      Object.assign(server, reply, { installId: reply.installId || server.installId, responded: true });
    }
  }
}

async function discoverServers() {
  if (connBusy) return false;
  if (!$('btnDiscover') || $('btnDiscover').disabled) return false;
  if (typeof api().Discover !== 'function') return false;
  connBusy = true;
  S.connLooked = true;
  $('discoverNote').textContent = '正在广播查找…';
  let replies = [];
  let error = '';
  try {
    replies = await api().Discover() || [];
  } catch (e) {
    error = e && e.message || String(e || '查找储存端失败');
  }
  mergeFoundServers(replies);
  const rows = S.foundServers;
  const responded = rows.filter((s) => s.responded).length;
  // 还没连过储存端：只找到一台就直接申请使用，多台让用户点选
  const fresh = !(S.state && S.state.configured);
  const count = error && rows.length === 0 ? '' : `找到 ${rows.length} 台`;
  const round = responded < rows.length ? `，本次 ${responded} 台响应` : '';
  $('discoverNote').textContent = count + round + (fresh && rows.length > 1 ? '，点一台申请使用' : '');
  const banner = error ? `<div class="banner err">${esc(error)}</div>` : '';
  $('foundList').innerHTML = banner + rows.map((s) => `
    <div class="item" data-host="${esc(s.host)}" data-port="${esc(s.apiPort)}">
      ${esc(s.serverName || s.host)}
      <div class="meta mono">${esc(s.host)}:${esc(s.apiPort)} · v${esc(s.version)} · ${s.responded ? '本次已响应' : '本次未响应'}</div>
    </div>`).join('');
  $('foundList').querySelectorAll('.item').forEach((d) => {
    d.onclick = () => {
      $('connHost').value = d.dataset.host;
      $('connPort').value = d.dataset.port;
      $('btnDoConnect').click();
    };
  });
  connBusy = false;
  if (fresh && rows.length === 1 && rows[0].responded) {
    const server = rows[0];
    $('connHost').value = server.host;
    $('connPort').value = server.apiPort;
    await connectTo(server.host, server.apiPort, server.serverName);
  }
  return !error;
}

$('btnDiscover').onclick = async () => {
  if ($('btnDiscover').disabled) {
    toast(($('ztHint') && $('ztHint').textContent) || '请先安装并加入 ZeroTier，等待授权后再查找', true);
    return;
  }
  if (connBusy) return;
  S.connLooked = false;
  await discoverServers();
};

// switchConfirm 有传输时先问：任务会暂停，切回来自动继续
function switchConfirm(label) {
  const busy = [...S.jobs.values()].some((j) => j.state === 'running' || j.state === 'waiting');
  if (!busy) return true;
  const curName = connectionName(S.state) || '当前储存端';
  return confirm('正在传输的任务会先暂停，切回「' + curName + '」后自动继续。切换到「' + label + '」？');
}

// switchServer 按名字切换储存端，地址和线路由用户端自己处理
async function switchServer(id, host, port, label) {
  if (!switchConfirm(label || '另一台')) return;
  const st = await call(api().SwitchServer, id, host || '', parseInt(port, 10) || 0);
  await afterConnect(st, label || host);
}

async function connectTo(host, port, label) {
  host = String(host || '').trim();
  port = parseInt(port, 10) || 7820;
  if (!host) return toast('请填写储存端 IP', true);
  if (!switchConfirm(label || host)) return;
  const st = await call(api().Connect, host, port);
  await afterConnect(st, host);
}

async function afterConnect(st, host) {
  S.state = st;
  if (st.status === 'ok') {
    S.me = null;
    clearMembersPage();
    if (S.view === 'settings' && S.setTab === 'members') await loadMembers();
    setView('files');
    toast('已连接到 ' + (st.serverName || host));
  } else {
    const unreachable = st.status === 'offline' && /^储存端已下线(?:（|$)/.test(st.message || '');
    if (unreachable) {
      await refreshCloudAvailability(false);
      const access = cloudAccessForStorage(st);
      if (access === 'available') setView('files');
      else if (access === 'denied') toast(connectionFailureText(st), true);
    } else {
      toast(st.message, st.status !== 'pending');
    }
  }
  await refreshState(true);
  scanPeers();
}

$('btnDoConnect').onclick = () => {
  if ($('btnDoConnect').disabled) {
    toast(($('ztHint') && $('ztHint').textContent) || '请先安装并加入 ZeroTier，等待授权后再连接', true);
    return;
  }
  connectTo($('connHost').value.trim(), parseInt($('connPort').value, 10) || 7820);
};

// ------------------------------------------------------------------ 传输队列

function openTray() {
  if (storageFrame) {
    if (storageTabs.isActive()) storageTabs.openTray();
    return;
  }
  $('tray').classList.remove('collapsed');
  $('trayArrow').textContent = '▼';
}

$('trayHead').onclick = (e) => {
  if (e.target.tagName === 'BUTTON') return;
  const t = $('tray');
  t.classList.toggle('collapsed');
  $('trayArrow').textContent = t.classList.contains('collapsed') ? '▲' : '▼';
};

$('btnClearJobs').onclick = async () => {
  await api().ClearFinished();
  S.jobs.clear();
  await loadJobs();
};

$('btnPauseAll').onclick = () => {
  [...S.jobs.values()].forEach((j) => {
    if (j.state === 'running' || j.state === 'waiting') {
      if (typeof api().PauseTransfer === 'function') api().PauseTransfer(j.id);
    }
  });
};

$('btnCancelAll').onclick = () => {
  const ids = [...S.jobs.values()]
    .filter((j) => j.state === 'running' || j.state === 'waiting' || j.state === 'paused')
    .map((j) => j.id);
  if (!ids.length) return;
  if (!confirm('取消这些传输？\n\n正在传、排队中和已暂停的都会取消，取消后不再自动续传。已完成的不动。')) return;
  ids.forEach((id) => api().CancelTransfer(id));
};

function syncBatchJobButtons() {
  const jobs = [...S.jobs.values()];
  const canPause = jobs.some((j) => j.state === 'running' || j.state === 'waiting');
  const canCancel = jobs.some((j) => j.state === 'running' || j.state === 'waiting' || j.state === 'paused');
  if ($('btnPauseAll')) $('btnPauseAll').disabled = !canPause;
  if ($('btnCancelAll')) $('btnCancelAll').disabled = !canCancel;
}

$('btnOpenDir').onclick = () => call(api().OpenFolder, '');

const JOB_STATE = {
  waiting: '排队中', running: '传输中', paused: '已暂停', done: '完成',
  failed: '失败', canceled: '已取消',
};

async function loadJobs() {
  const list = await quiet(storageShell && typeof api().ListTransfers === 'function' ? api().ListTransfers : api().Transfers);
  S.jobs.clear();
  (list || []).forEach((j) => S.jobs.set(j.id, j));
  renderJobs();
}

// 传输列表：按任务 ID 原地更新，进度只改文字和进度条，按钮只在状态变化时重建。
// 以前每个进度事件都整块重写 innerHTML，按钮在按下和松开之间就被换掉了，
// 浏览器不触发 click——局域网上一秒几十个进度事件，「取消」「暂停」基本点不中。
const JOB_RENDER_GAP = 120;
let jobRenderAt = 0;
let jobRenderTimer = null;

function renderJobs() {
  const wait = JOB_RENDER_GAP - (Date.now() - jobRenderAt);
  if (wait <= 0) {
    renderJobsNow();
    return;
  }
  if (!jobRenderTimer) {
    jobRenderTimer = setTimeout(() => {
      jobRenderTimer = null;
      renderJobsNow();
    }, wait);
  }
}

// ------------------------------------------------------------------ 上传慢时提示改传云端

const SLOW_ETA_SECONDS = 600;    // 按现在的速度还要 10 分钟以上才测云端速度、考虑建议改传
const SLOW_ASK_QUIET_MS = 30 * 60 * 1000; // 拒绝后半小时内不再弹
const SLOW_CHECK_GAP_MS = 5000;  // 进度很密，5 秒算一次
S.slowAsked = new Set();
S.slowQuietUntil = 0;
S.slowCheckedAt = 0;

function jobEta(j) {
  if (!j || !(j.total > 0) || !(j.speed > 0)) return 0;
  return Math.max(0, (j.total - (j.done || 0)) / j.speed);
}

// 这个直传能不能改传云端：项目里的文件、云端可写；储存端在线时还要网站开放了在线上传
function cloudSwitchOK(j) {
  const v = C.view;
  if (!j || j.kind !== 'upload' || j.cloud || !j.projectId || !j.shareId) return false;
  if (typeof api().SwitchUploadToCloud !== 'function') return false;
  if (!v || !v.available || v.canUpload === false) return false;
  if (!v.storageOnline) return true;
  const t = v.traffic;
  return !!(t && t.online_enabled && t.up_left >= (j.total || 0));
}

function isSlowDirect(j) {
  return j && j.state === 'running' && cloudSwitchOK(j) && jobEta(j) > SLOW_ETA_SECONDS;
}

// 还在直传的项目文件（含排队的），按实时速度算这一批还要多久：剩余总量 ÷ 正在传的总速度
function directBatch() {
  const list = [...S.jobs.values()].filter((j) => (j.state === 'running' || j.state === 'waiting') && cloudSwitchOK(j) && !S.slowAsked.has(j.id));
  let left = 0, speed = 0, total = 0;
  list.forEach((j) => {
    total += j.total || 0;
    left += Math.max(0, (j.total || 0) - (j.done || 0));
    if (j.state === 'running') speed += j.speed || 0;
  });
  return { list, left, total, speed, eta: speed > 0 ? left / speed : 0 };
}

async function switchToCloud(ids) {
  let n = 0;
  for (const id of ids) {
    const j = S.jobs.get(id);
    try {
      await api().SwitchUploadToCloud(id, (j && j.total) || 0);
      n++;
    } catch (e) {
      toast(`${(j && j.name) || ''}：${e && e.message ? e.message : e}`, true);
    }
  }
  if (n) toast(`已改传云端 ${n} 个文件，储存端会自动收回`);
}

function fmtMinutes(sec) {
  const m = Math.max(1, Math.round(sec / 60));
  return m >= 60 ? `${Math.floor(m / 60)} 小时 ${m % 60} 分钟` : `${m} 分钟`;
}

// 收到直传进度时实时算剩余时间；超过 10 分钟就测一下云端上传速度，
// 改传云端（从头传）明显更快才问；同意就把这一批一起改传，拒绝后半小时内不再问。
async function maybeOfferCloud(p) {
  if (storageFrame && !storageTabs.isActive()) return;
  if (!p || p.kind !== 'upload' || p.cloud || p.state !== 'running') return;
  if (S.slowAsking || Date.now() < S.slowQuietUntil || Date.now() - S.slowCheckedAt < SLOW_CHECK_GAP_MS) return;
  if (typeof api().CloudSpeedTest !== 'function') return;
  S.slowCheckedAt = Date.now();
  const b = directBatch();
  if (!b.list.length || b.eta <= SLOW_ETA_SECONDS) return;
  const v = C.view || {};
  // 储存端在线时改传要用上传流量：只挑流量够的
  let pick = b.list;
  if (v.storageOnline && v.traffic) {
    let room = v.traffic.up_left || 0;
    pick = b.list.filter((j) => { if ((j.total || 0) > room) return false; room -= j.total || 0; return true; });
    if (!pick.length) return;
  }
  S.slowAsking = true;
  let sp = null;
  try { sp = await api().CloudSpeedTest(); } catch (e) { sp = null; }
  if (storageFrame && !storageTabs.isActive()) {
    S.slowAsking = false;
    return;
  }
  const bps = sp && sp.bytesPerSec;
  if (!(bps > 0)) {
    S.slowAsking = false;
    S.slowQuietUntil = Date.now() + 10 * 60 * 1000; // 测不了就过 10 分钟再说
    return;
  }
  const bytes = pick.reduce((n, j) => n + (j.total || 0), 0);
  const cloudEta = bytes / bps + pick.length * 2; // 改传是从头传，每个文件再留点比对时间
  const save = b.eta - cloudEta;
  if (cloudEta >= b.eta * 0.8 || save < 120) {
    // 云端也快不了多少，不打扰
    S.slowAsking = false;
    S.slowQuietUntil = Date.now() + 10 * 60 * 1000;
    return;
  }
  pick.forEach((j) => S.slowAsked.add(j.id));
  const fee = v.storageOnline ? `\n储存端在线，改传会用云端流量 ${fmtSize(bytes)}（本月上传还剩 ${fmtSize((v.traffic && v.traffic.up_left) || 0)}）。` : '';
  const ok = confirm(`上传较慢：还剩 ${fmtSize(b.left)}，按现在 ${fmtSize(b.speed)}/s 的速度预计还要 ${fmtMinutes(b.eta)}。\n\n` +
    `刚测了这台电脑传到云端的速度：${fmtSize(bps)}/s。改传云端（${pick.length} 个文件共 ${fmtSize(bytes)}，从头传）约需 ${fmtMinutes(cloudEta)}，能快约 ${fmtMinutes(save)}。` +
    `传完储存端会自动收回到原来的位置。${fee}\n\n要改传云端吗？`);
  S.slowAsking = false;
  if (!ok) {
    S.slowQuietUntil = Date.now() + SLOW_ASK_QUIET_MS;
    return;
  }
  await switchToCloud(pick.map((j) => j.id));
}

function jobButtons(j) {
  if (j.state === 'done' && j.kind === 'upload' && (j.shareId || j.scanPath || j.drivePath)) {
    return `<button class="btn sm" data-open-dest="${esc(j.id)}">打开</button>`;
  }
  if (j.state === 'done' && j.localPath && (j.kind === 'download' || j.kind === 'zip')) {
    return `<button class="btn sm" data-open="${esc(j.localPath)}">打开文件</button>` +
      `<button class="btn sm" data-reveal="${esc(j.localPath)}">打开位置</button>`;
  }
  if (j.state === 'running' || j.state === 'waiting') {
    const slow = isSlowDirect(j) ? `<button class="btn sm" data-to-cloud="${esc(j.id)}" title="预计还要 ${Math.ceil(jobEta(j) / 60)} 分钟，改传云端通常更快">改传云端</button>` : '';
    return slow + `<button class="btn sm" data-pause="${esc(j.id)}">暂停</button>` +
      `<button class="btn sm" data-cancel="${esc(j.id)}">取消</button>`;
  }
  if (j.state === 'paused') {
    return `<button class="btn sm" data-resume="${esc(j.id)}">继续</button>` +
      `<button class="btn sm" data-cancel="${esc(j.id)}">取消</button>`;
  }
  return '';
}

// 剩余时间：按当前速度算，传输中才显示
function fmtLeft(sec) {
  if (!(sec > 0) || !isFinite(sec)) return '';
  if (sec < 60) return '还剩不到 1 分钟';
  const m = Math.round(sec / 60);
  if (m < 60) return `还剩约 ${m} 分钟`;
  return `还剩约 ${Math.floor(m / 60)} 小时 ${m % 60} 分钟`;
}

function jobNote(j) {
  const speed = j.speed ? fmtSize(j.speed) + '/s' : '';
  if (j.state === 'running' && j.total > 0 && (j.done > 0 || j.speed > 0)) {
    // 传输中：已传 / 总大小 · 速度 · 还剩多久（走云端的前面带上「正在传到云端」）
    const parts = [`${fmtSize(j.done || 0)} / ${fmtSize(j.total)}`];
    if (speed) parts.push(speed);
    const left = fmtLeft(jobEta(j));
    if (left) parts.push(left);
    const msg = j.message && !/^(正在上传|正在下载)/.test(j.message) ? j.message + ' · ' : '';
    return msg + parts.join(' · ');
  }
  if (j.message) return j.message;
  if (j.total > 0) return `${fmtSize(j.done)} / ${fmtSize(j.total)} ${speed}`.trim();
  if (j.kind === 'upload') return `${fmtSize(j.done || 0)} ${speed}`.trim();
  return `已下载 ${fmtSize(j.done || 0)}${speed ? ' ' + speed : ''}`;
}

function renderJobsNow() {
  jobRenderAt = Date.now();
  const rank = { running: 0, paused: 1, waiting: 2, failed: 3, canceled: 4, done: 5 };
  const jobs = [...S.jobs.values()].sort((a, b) => (rank[a.state] ?? 9) - (rank[b.state] ?? 9));
  const running = jobs.filter((j) => j.state === 'running' || j.state === 'waiting' || j.state === 'paused').length;
  // 整批还剩多久：没传完的剩余总量 ÷ 正在传的总速度
  let leftBytes = 0, nowSpeed = 0;
  jobs.forEach((j) => {
    if ((j.state === 'running' || j.state === 'waiting') && j.total > 0) leftBytes += Math.max(0, j.total - (j.done || 0));
    if (j.state === 'running') nowSpeed += j.speed || 0;
  });
  const allLeft = nowSpeed > 0 ? fmtLeft(leftBytes / nowSpeed) : '';
  $('trayTitle').textContent = running
    ? `传输队列（进行中 ${running}${allLeft ? '，全部' + allLeft : ''}）`
    : `传输队列（共 ${jobs.length} 项）`;

  const body = $('trayBody');
  bindJobClicks(body);
  if (!jobs.length) {
    body.innerHTML = '<div class="empty" style="padding:18px">还没有传输任务</div>';
    syncBatchJobButtons();
    return;
  }
  const empty = body.querySelector(':scope > .empty');
  if (empty) empty.remove();

  const rows = new Map();
  body.querySelectorAll(':scope > .job[data-id]').forEach((el) => rows.set(el.dataset.id, el));
  const order = [];
  jobs.forEach((j) => {
    let row = rows.get(j.id);
    if (!row) {
      row = document.createElement('div');
      row.dataset.id = j.id;
      row.innerHTML = '<span class="nm"></span><span class="pb"><i></i></span><span class="st"></span><span class="ops"></span>';
    }
    rows.delete(j.id);
    row.className = 'job ' + (j.state || '');
    const nm = row.querySelector('.nm');
    const server = storageShell && j.serverName ? `[${j.serverName}] ` : '';
    const label = (j.kind === 'upload' ? '↑' : '↓') + ' ' + server + (j.name || '');
    if (nm.textContent !== label) {
      nm.textContent = label;
      nm.title = server + (j.name || '');
    }
    const pct = Math.max(0, Math.min(100, j.percent || 0));
    row.querySelector('.pb i').style.width = pct + '%';
    row.querySelector('.st').textContent = `${JOB_STATE[j.state] || j.state}　${jobNote(j)}`;
    const btns = jobButtons(j);
    const ops = row.querySelector('.ops');
    if (ops.dataset.html !== btns) {
      ops.innerHTML = btns;
      ops.dataset.html = btns;
    }
    order.push(row);
  });
  rows.forEach((el) => el.remove());
  // 只在顺序真的变了时才挪：挪动鼠标下的行也会让这一下点击落空
  const cur = [...body.querySelectorAll(':scope > .job[data-id]')];
  const same = cur.length === order.length && cur.every((el, i) => el === order[i]);
  if (!same) order.forEach((el) => body.appendChild(el));
  syncBatchJobButtons();
}

// bindJobClicks 整个列表只挂一个点击处理（事件委托），行和按钮怎么更新都不影响
function bindJobClicks(body) {
  if (body.dataset.bound) return;
  body.dataset.bound = '1';
  body.addEventListener('click', (e) => {
    const b = e.target.closest('button');
    if (!b || !body.contains(b)) return;
    const d = b.dataset;
    if (d.cancel) {
      api().CancelTransfer(d.cancel);
      const j = S.jobs.get(d.cancel);
      if (j) { // 先在界面上标成已取消，不等后台回报
        j.state = 'canceled';
        j.message = '已取消';
        renderJobsNow();
      }
    } else if (d.pause) {
      if (api().PauseTransfer) api().PauseTransfer(d.pause);
    } else if (d.resume) {
      if (api().ResumeTransfer) api().ResumeTransfer(d.resume);
    } else if (d.open) {
      call(api().OpenFile, d.open);
    } else if (d.reveal) {
      call(api().RevealFile, d.reveal);
    } else if (d.openDest) {
      openUploadDest(S.jobs.get(d.openDest));
    } else if (d.toCloud) {
      switchToCloud([d.toCloud]);
    }
  });
}

async function openUploadDest(j) {
  if (!j) return;
  if (storageShell) return storageTabs.openJob(j);
  S.scanSyncView = null;
  setView('files');
  S.recycleOn = false;
  S.selected.clear();
  S.fileQ = '';
  if ($('fileQ')) $('fileQ').value = '';
  if (j.drivePath) {
    S.driveOn = true;
    S.share = null;
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.scanPath = '';
    S.drivePath = j.drivePath === '.' ? '' : j.drivePath;
    renderShares();
    await loadDriveFiles();
    return;
  }
  const share = (S.shares || []).find((s) => s.id === j.shareId);
  if (!share) return toast('找不到上传所在的共享', true);
  S.driveOn = false;
  S.share = share;
  if (!j.projectId) {
    S.project = null;
    S.category = '';
    S.catPath = '';
    S.scanPath = j.scanPath || '';
    renderShares();
    await loadScan();
    return;
  }
  S.scanPath = '';
  S.project = { id: j.projectId };
  S.category = j.category || '';
  S.catPath = j.relDir || '';
  renderShares();
  await loadProjects();
  if (!S.project) toast('找不到上传所在的项目', true);
}

// ------------------------------------------------------------------ 自动更新

// 升级会中断传输，所以只提示不自动装；启动静默检查，由用户选立即更新或稍后。
let updLaterVer = '';
let updLastVer = '';

async function checkUpdate(silent) {
  if (silent && $('dlgUpdate') && !$('dlgUpdate').hidden) return;
  const r = await api().CheckUpdate();
  if (r.error) {
    if (!silent) toast('检查更新失败：' + r.error, true);
    return;
  }
  if (!r.available) {
    if (!silent) {
      const kind = r.channel === 'setup' ? '安装版' : '绿色版';
      toast('已是最新版本 v' + r.current + '（' + kind + '）');
    }
    return;
  }
  if (silent && r.version === updLaterVer) return;
  updLastVer = r.version || '';

  const busy = [...S.jobs.values()].some((j) => j.state === 'running' || j.state === 'queued' || j.state === 'waiting');
  const warn = busy ? ' 当前还有传输任务，升级会中断它们。' : '';
  const kind = r.channel === 'setup' ? '安装版' : '绿色版';
  $('updateText').textContent = `发现新版本 v${r.version}（当前 v${r.current}，${kind}，${r.sizeMb.toFixed(1)} MB）${warn}`;
  if ($('btnDoUpdate')) {
    $('btnDoUpdate').disabled = false;
    $('btnDoUpdate').textContent = '立即更新';
  }
  if ($('dlgUpdate')) $('dlgUpdate').hidden = false;
}

async function doUpdate() {
  const btn = $('btnDoUpdate');
  btn.disabled = true;
  btn.textContent = '下载中…';
  const err = await api().DoUpdate();
  if (err) {
    toast(err, true);
    btn.disabled = false;
    btn.textContent = '立即更新';
  }
}

function winAPI() {
  return ev() || {};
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
function hideCloseDlg() {
  if ($('dlgClose')) $('dlgClose').hidden = true;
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
  if ($('dlgClose')) {
    if ($('closeRemember')) $('closeRemember').checked = false;
    $('dlgClose').hidden = false;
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
$('titleDrag').ondblclick = toggleWinMax;

$('btnUpdate').onclick = () => checkUpdate(false);
$('btnDoUpdate').onclick = () => doUpdate();
$('btnUpdateLater').onclick = () => {
  updLaterVer = updLastVer;
  if ($('dlgUpdate')) $('dlgUpdate').hidden = true;
};

// ------------------------------------------------------------------ 本站注册 / 登录

async function loadAccount() {
  if (typeof api().AccountStatus !== 'function') return;
  const syncKey = scanSyncContextKey();
  try {
    S.account = await api().AccountStatus();
  } catch (e) {
    S.account = { loggedIn: false, user: {} };
  }
  const bar = $('acctBar');
  if (!bar) return;
  const u = S.account.user || {};
  if (S.account.loggedIn) {
    bar.classList.add('on');
    bar.textContent = '已登录 · ' + (u.username || '');
    bar.title = '查看账号 / 退出登录';
  } else {
    bar.classList.remove('on');
    bar.textContent = '注册/登录';
    bar.title = '注册或登录本站账号';
  }
  if (storageShell) return;
  if ($('btnSettings')) $('btnSettings').hidden = false;
  renderShares();
  if (syncKey !== scanSyncContextKey()) refreshScanSyncSettings();
}

const registrationEmail = window.createRegistrationEmail({ api, onError: showAcctErr });
let acctSubmitting = false;

function setAcctMode(mode) {
  S.acctMode = mode;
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

// 会员一行：Ultra · 到 2027-10-27（剩 365 天）
function memberText(m) {
  if (!m) return '—';
  if (m.tier === 'admin') return '管理员（按 Ultra）';
  if (m.active) return `${m.name} · 到 ${String(m.expires_at || '').slice(0, 10)}（剩 ${m.days_left} 天）`;
  return '免费';
}

$('acctBar').onclick = () => {
  if (S.account.loggedIn) {
    const u = S.account.user || {};
    const m = u.membership;
    $('acctMeName').textContent = u.username || '';
    $('acctMeEmail').textContent = u.email || '';
    $('acctMeMember').textContent = memberText(m);
    $('acctMeMember').classList.toggle('member-on', !!(m && m.active));
    $('acctMeBal').textContent = '¥' + (u.balance || '0.00');
    if ($('acctMeMemberBtn')) {
      $('acctMeMemberBtn').hidden = typeof api().OpenMembership !== 'function';
      $('acctMeMemberBtn').textContent = m && m.active ? '会员续费 / 升级' : '开通会员';
    }
    $('dlgAcctMe').hidden = false;
    return;
  }
  setAcctMode('login');
  $('dlgAcct').hidden = false;
  fillSavedLogin();
};

if ($('regType')) {
  $('regType').onchange = () => {
    if ($('regCompanyRow')) $('regCompanyRow').hidden = $('regType').value !== 'company';
  };
}
$('acctCancel').onclick = () => { registrationEmail.activate(false); $('dlgAcct').hidden = true; };
$('acctSwitch').onclick = () => setAcctMode(S.acctMode === 'login' ? 'reg' : 'login');
$('acctOk').onclick = async () => {
  if (acctSubmitting) return;
  try {
    const proof = S.acctMode === 'login' ? null : registrationEmail.credentials();
    acctSubmitting = true;
    for (const id of ['acctOk', 'acctSwitch', 'acctCancel']) $(id).disabled = true;
    registrationEmail.setSubmitting(true);
    if (S.acctMode === 'login') {
      await call(api().AccountLogin, $('acctEmail').value.trim(), $('acctPass').value);
      await persistSavedLogin();
    } else {
      await call(api().AccountRegister, $('regName').value.trim(), $('regEmail').value.trim(),
        $('regPass').value, $('regPass2').value, $('regInvite').value.trim(),
        ($('regType') && $('regType').value) || 'personal',
        ($('regCompany') && $('regCompany').value.trim()) || '',
        proof.emailCode, proof.verificationToken);
    }
    registrationEmail.activate(false);
    $('dlgAcct').hidden = true;
    await loadAccount();
    toast('已登录');
    if (storageShell) storageTabs.accountChanged();
    else await syncPlaces();
  } catch (e) {
    showAcctErr(String(e && e.message ? e.message : e));
  } finally {
    acctSubmitting = false;
    for (const id of ['acctOk', 'acctSwitch', 'acctCancel']) $(id).disabled = false;
    registrationEmail.setSubmitting(false);
  }
};
$('acctMeClose').onclick = () => { $('dlgAcctMe').hidden = true; };
if ($('acctMeMemberBtn')) {
  $('acctMeMemberBtn').onclick = () => call(api().OpenMembership);
}
$('acctMeSite').onclick = async () => {
  if (!api().OpenSiteAccount) return;
  await call(api().OpenSiteAccount);
};
$('acctMeOut').onclick = async () => {
  try {
    await call(api().AccountLogout);
    $('dlgAcctMe').hidden = true;
    await loadAccount();
    toast('已退出登录');
    if (storageShell) storageTabs.accountChanged();
    else {
      parkPlaces();
      setView('settings', 'window');
    }
  } catch (e) { /* call 已 toast */ }
};

// ------------------------------------------------------------------ 云端（储存端离线时用）

const C = { view: null, shareId: '', projectId: '', category: '', rel: '', list: null, sel: new Set(), seq: 0 };

function cloudShares() { return (C.view && C.view.shares) || []; }
function cloudShare() { return cloudShares().find((x) => x.id === C.shareId) || null; }
function cloudProject() {
  const sh = cloudShare();
  return sh ? ((sh.projects || []).find((x) => x.id === C.projectId) || null) : null;
}

// Refresh independent of online/offline transitions; never paint another storage's response.
let cloudAvailabilityAt = 0, cloudAvailabilityKey = '', cloudAvailabilityBusy = false, cloudAvailabilitySeq = 0;
let cloudAvailabilityRequest = null;
function cloudContextKey(st = S.state || {}) {
  return JSON.stringify([st.host || '', st.port || 0, connectionName(st)]);
}
function cloudCanUse(v) {
  return !!v?.available && (v.shares || []).some((share) =>
    (share.upload && v.canUpload !== false) || (share.download && v.canDownload !== false));
}
function cloudAccessForStorage(st) {
  if (cloudAvailabilityKey !== cloudContextKey(st) || (cloudAvailabilityBusy && !C.view)) return 'checking';
  if (!C.view || C.view.permissionUnknown) return 'unknown';
  return cloudCanUse(C.view) ? 'available' : 'denied';
}
function refreshCloudAvailability(force) {
  const key = cloudContextKey();
  if (cloudAvailabilityBusy && key === cloudAvailabilityKey) return cloudAvailabilityRequest;
  if (key !== cloudAvailabilityKey) {
    C.view = null;
    if ($('cloudEntry')) $('cloudEntry').hidden = true;
  }
  const seq = ++cloudAvailabilitySeq;
  cloudAvailabilityKey = key;
  cloudAvailabilityAt = Date.now();
  cloudAvailabilityBusy = true;
  if (S.state?.configured && S.state.status === 'offline') renderOfflineStorage(S.state);
  cloudAvailabilityRequest = (async () => {
    const v = await quiet(api().CloudStatus, !!force);
    if (seq !== cloudAvailabilitySeq || key !== cloudContextKey()) return null;
    C.view = v;
    cloudAvailabilityBusy = false;
    const online = S.state?.status === 'ok';
    const onlineOK = !!v?.traffic?.online_enabled;
    const usable = cloudCanUse(v);
    if ($('cloudEntry')) $('cloudEntry').hidden = !usable || (online && !onlineOK && S.view !== 'cloud');
    if (!usable && S.view === 'cloud') {
      ++C.seq;
      C.list = null;
      C.sel.clear();
      renderCloudHead();
      renderCloudPickers();
      renderCloudList();
    }
    if (S.state?.configured && S.state.status === 'offline') renderOfflineStorage(S.state);
    return v;
  })();
  return cloudAvailabilityRequest;
}

async function openCloud(force) {
  const key = cloudContextKey();
  const request = refreshCloudAvailability(force);
  const sequence = cloudAvailabilitySeq;
  const v = await request;
  if (sequence !== cloudAvailabilitySeq || S.view !== 'cloud' || key !== cloudContextKey()) return;
  renderCloudHead();
  if (!cloudCanUse(v)) {
    C.list = null;
    renderCloudPickers();
    renderCloudList();
    return;
  }
  if (!cloudShare()) {
    const pref = S.share && cloudShares().find((x) => x.id === S.share.id);
    C.shareId = (pref || cloudShares()[0] || {}).id || '';
    C.projectId = '';
  }
  if (!cloudProject()) {
    const sh = cloudShare();
    const ps = (sh && sh.projects) || [];
    const pref = S.project && ps.find((x) => x.id === S.project.id);
    C.projectId = (pref || ps[0] || {}).id || '';
    C.category = '';
    C.rel = '';
  }
  const p = cloudProject();
  if (p && !(p.categories || []).includes(C.category)) {
    C.category = (p.categories || [])[0] || '';
    C.rel = '';
  }
  renderCloudPickers();
  await loadCloudList();
}

function renderCloudHead() {
  const v = C.view;
  const note = $('cloudNote');
  if (!v || !v.available) {
    $('cloudSummary').textContent = '';
    note.className = 'cloud-note warn';
    note.textContent = (v && v.message) || '云端暂时不可用';
    return;
  }
  $('cloudSummary').textContent = v.quota > 0 ? `已用 ${fmtSize(v.used)} / ${fmtSize(v.quota)}` : `已用 ${fmtSize(v.used)}`;
  if (v.notice) {
    note.className = 'cloud-note warn';
    note.textContent = v.notice;
  } else if (v.storageOnline) {
    const t = v.traffic;
    if (t && t.online_enabled) {
      note.className = t.up_left > 0 ? 'cloud-note' : 'cloud-note warn';
      note.textContent = `储存端在线。传到这里会用云端流量：本月上传还剩 ${fmtSize(t.up_left)}、收回用的下载还剩 ${fmtSize(t.down_left)}（每月 1 号清零）。` +
        (t.up_left > 0 ? '储存端会自动收回这些文件。' : '上传流量用完了，请机主在网站「储存端 · 项目云端」购买流量包。');
    } else {
      note.className = 'cloud-note warn';
      note.textContent = '储存端在线，请直接在「文件」里上传。在线时的云端上传还没开放。';
    }
  } else {
    note.className = 'cloud-note';
    note.textContent = '可以下载云端保留的文件。上传的文件先保存在云端，之后会自动同步到储存端。';
  }
}

function renderCloudPickers() {
  const shSel = $('cloudShare'), pSel = $('cloudProject'), cats = $('cloudCats');
  const shares = cloudShares();
  shSel.innerHTML = shares.length
    ? shares.map((x) => `<option value="${esc(x.id)}"${x.id === C.shareId ? ' selected' : ''}>${esc(x.name)}</option>`).join('')
    : '<option value="">没有可用的共享</option>';
  const sh = cloudShare();
  const ps = (sh && sh.projects) || [];
  pSel.innerHTML = ps.length
    ? ps.map((x) => `<option value="${esc(x.id)}"${x.id === C.projectId ? ' selected' : ''}>${esc(x.name)}${x.pending ? '（云端新建，等储存端建出）' : x.retain ? '（云端保留）' : ''}</option>`).join('')
    : '<option value="">没有项目</option>';
  if ($('btnCloudNewProject')) {
    // 在线、离线都能在云端建：在线时储存端十几秒内就在本地建出来
    $('btnCloudNewProject').hidden = !(sh && sh.can_create) || (C.view && C.view.canUpload === false);
  }
  const p = cloudProject();
  cats.innerHTML = ((p && p.categories) || []).map((c) =>
    `<button type="button" data-cat="${esc(c)}" class="${c === C.category ? 'on' : ''}">${esc(c)}</button>`).join('');
  cats.querySelectorAll('button').forEach((b) => {
    b.onclick = () => { C.category = b.dataset.cat; C.rel = ''; renderCloudPickers(); loadCloudList(); };
  });
}

async function loadCloudList() {
  const seq = ++C.seq;
  const key = cloudContextKey();
  const current = () => seq === C.seq && key === cloudContextKey() && S.view === 'cloud';
  C.sel.clear();
  if (!cloudCanUse(C.view) || !C.shareId || !C.projectId || !C.category) {
    C.list = null;
    renderCloudList();
    return;
  }
  let l = null;
  try {
    l = await api().CloudList(C.shareId, C.projectId, C.category, C.rel);
  } catch (e) {
    if (current()) toast(String(e && e.message ? e.message : e), true);
  }
  if (!current()) return;
  C.list = l;
  renderCloudList();
}

let cloudListTimer = null;
function loadCloudListSoon() {
  clearTimeout(cloudListTimer);
  cloudListTimer = setTimeout(() => { loadCloudList(); }, 800);
}

function renderCloudList() {
  const body = $('cloudBody'), empty = $('cloudEmpty');
  const sh = cloudShare();
  const crumb = [esc(C.category || '')];
  const segs = C.rel ? C.rel.split('/') : [];
  segs.forEach((seg) => crumb.push(esc(seg)));
  $('cloudCrumb').innerHTML = C.category ? crumb.join(' / ') : '';
  const v = C.view;
  const onlineBlocked = !!(v && v.storageOnline && !(v.traffic && v.traffic.online_enabled && v.traffic.up_left > 0));
  $('btnCloudUpload').disabled = !(sh && sh.upload && C.category) || (v && v.canUpload === false) || onlineBlocked;
  const l = C.list;
  if (!l) {
    body.innerHTML = '';
    empty.hidden = false;
    empty.textContent = C.view && C.view.available ? '选一个项目和分类' : '';
    updateCloudSel();
    return;
  }
  const rows = [];
  if (C.rel) rows.push('<tr class="dir" data-up="1"><td></td><td class="name">↩ 上一级</td><td></td><td></td><td></td><td></td></tr>');
  (l.dirs || []).forEach((d) => {
    rows.push(`<tr class="dir" data-dir="${esc(d)}"><td></td><td class="name">📁 ${esc(d)}</td><td></td><td></td><td></td><td></td></tr>`);
  });
  (l.files || []).forEach((f) => {
    const st = f.pending ? '<span class="st-pending">等储存端收回</span>' : '<span class="st-mirror">云端副本</span>';
    rows.push(`<tr data-id="${f.id}"><td><input type="checkbox" data-id="${f.id}"${C.sel.has(f.id) ? ' checked' : ''} /></td>`
      + `<td>${esc(f.name)}</td><td>${fmtSize(f.size)}</td><td>${st}</td><td>${esc(f.by || '')}</td><td>${esc(String(f.time || '').slice(0, 16))}</td></tr>`);
  });
  body.innerHTML = rows.join('');
  const none = !(l.dirs || []).length && !(l.files || []).length;
  empty.hidden = !none;
  if (none) {
    empty.textContent = l.retain
      ? '这个目录在云端还没有文件'
      : '这个项目没开「云端保留」，这里只显示离线期间新传的文件。机主可以在网站「储存端」页里给项目开启。';
  }
  body.querySelectorAll('tr.dir').forEach((tr) => {
    tr.onclick = () => {
      if (tr.dataset.up) {
        const parts = C.rel.split('/');
        parts.pop();
        C.rel = parts.join('/');
      } else {
        C.rel = C.rel ? C.rel + '/' + tr.dataset.dir : tr.dataset.dir;
      }
      loadCloudList();
    };
  });
  body.querySelectorAll('input[type=checkbox]').forEach((cb) => {
    cb.onchange = () => {
      const id = Number(cb.dataset.id);
      if (cb.checked) C.sel.add(id); else C.sel.delete(id);
      updateCloudSel();
    };
  });
  updateCloudSel();
}

function updateCloudSel() {
  const files = (C.list && C.list.files) || [];
  $('btnCloudDownload').disabled = C.sel.size === 0 || !cloudShare()?.download || C.view?.canDownload === false;
  $('cloudAll').checked = files.length > 0 && files.every((f) => C.sel.has(f.id));
}

if ($('cloudEntry')) $('cloudEntry').onclick = () => setView('cloud');
if ($('btnOfflineCloud')) $('btnOfflineCloud').onclick = () => setView('cloud');
if ($('btnCloudBack')) $('btnCloudBack').onclick = () => setView('files');
if ($('btnCloudReload')) $('btnCloudReload').onclick = () => openCloud(true);
if ($('cloudShare')) $('cloudShare').onchange = () => {
  C.shareId = $('cloudShare').value; C.projectId = ''; C.category = ''; C.rel = '';
  openCloud(false);
};
if ($('cloudProject')) $('cloudProject').onchange = () => {
  C.projectId = $('cloudProject').value; C.category = ''; C.rel = '';
  openCloud(false);
};
if ($('cloudAll')) $('cloudAll').onchange = () => {
  const files = (C.list && C.list.files) || [];
  C.sel.clear();
  if ($('cloudAll').checked) files.forEach((f) => C.sel.add(f.id));
  renderCloudList();
};
if ($('btnCloudUpload')) $('btnCloudUpload').onclick = async () => {
  try {
    const n = await call(api().CloudPickUpload, C.shareId, C.projectId, C.category, C.rel);
    if (n > 0) {
      toast(`已加入 ${n} 个文件，传到云端后储存端恢复时自动收回`);
      openTray();
    }
  } catch (e) { /* call 已 toast */ }
};
if ($('btnCloudNewProject')) $('btnCloudNewProject').onclick = () => {
  const sh = cloudShare();
  if (!sh || !sh.can_create) return toast('这个共享不能在云端新建项目', true);
  if (typeof api().CloudCreateProject !== 'function') return toast('请升级用户端', true);
  openNewProject(sh);
};
if ($('btnCloudDownload')) $('btnCloudDownload').onclick = async () => {
  const files = ((C.list && C.list.files) || []).filter((f) => C.sel.has(f.id));
  try {
    const n = await call(api().CloudDownload, files);
    if (n > 0) openTray();
  } catch (e) { /* call 已 toast */ }
};

// ------------------------------------------------------------------ 启动

function bindStorageDrop() {
  const files = $('fileArea');
  const isExternal = (e) => Array.from(e.dataTransfer?.types || []).includes('Files');
  const canDrop = (e) => files.contains(e.target) && storageTabs.isActive() &&
    getComputedStyle(e.target).getPropertyValue('--wails-drop-target').trim() === 'drop';
  window.addEventListener('dragover', (e) => {
    if (!isExternal(e)) return;
    e.preventDefault();
    const allowed = canDrop(e);
    e.dataTransfer.dropEffect = allowed ? 'copy' : 'none';
    files.classList.toggle('wails-drop-target-active', allowed);
  });
  window.addEventListener('dragleave', (e) => {
    if (!files.contains(e.relatedTarget)) files.classList.remove('wails-drop-target-active');
  });
  window.addEventListener('drop', (e) => {
    if (!isExternal(e)) return;
    e.preventDefault();
    files.classList.remove('wails-drop-target-active');
    if (!canDrop(e)) return;
    if (!storageTabs.resolveDrop([...e.dataTransfer.files])) toast('无法识别拖入的文件，请用「上传文件」。', true);
  });
}

window.addEventListener('DOMContentLoaded', () => {
  storageShell = storageTabs?.start?.({
    toast, openTray, loadJobs,
    hasTransfers: (id) => [...S.jobs.values()].some((j) => j.storageTabId === id &&
      ['running', 'waiting', 'paused'].includes(j.state)),
  }) === true;
  ev().EventsOn('transfer', (p) => {
    const old = S.jobs.get(p.id);
    if (old) {
      if (old.localPath && !p.localPath) p.localPath = old.localPath;
      if (old.shareId && !p.shareId) p.shareId = old.shareId;
      if (old.projectId && !p.projectId) p.projectId = old.projectId;
      if (old.category && !p.category) p.category = old.category;
      if (old.relDir && !p.relDir) p.relDir = old.relDir;
      if (old.scanPath && !p.scanPath) p.scanPath = old.scanPath;
      if (old.drivePath && !p.drivePath) p.drivePath = old.drivePath;
    }
    S.jobs.set(p.id, p);
    renderJobs();
    if (storageShell) return;
    maybeOfferCloud(p);
    if (p.state === 'done' && p.kind === 'upload') {
      if (S.view === 'cloud') loadCloudListSoon();
      else if (S.driveOn) loadDriveFiles();
      else loadFiles();
    }
    if (p.state === 'failed') {
      const m = String(p.message || '');
      if (/context canceled/i.test(m)) {
        p.state = 'canceled';
        p.message = '已取消';
        S.jobs.set(p.id, p);
        renderJobs();
        return;
      }
      toast(`${p.name}：${p.message}`, true);
    }
  });
  ev().EventsOn('toast', (d) => { toast(d.msg, d.err); openTray(); });
  if (storageShell) ev().EventsOn('storage-transfers', loadJobs);
  ev().EventsOn('update:progress', (p) => {
    if (p && p.total > 0) {
      $('btnDoUpdate').textContent = '下载中 ' + Math.floor((p.done / p.total) * 100) + '%';
    }
  });
  loadJobs();
  loadAccount();
  setInterval(loadAccount, 60000);
  if (!storageFrame) {
    setTimeout(() => { checkUpdate(true).catch(() => {}); }, 3000);
    setInterval(() => { checkUpdate(true).catch(() => {}); }, 60000);
  }
  if (storageShell) {
    if (typeof api().Version === 'function') {
      quiet(api().Version).then((version) => { if (version) $('titleVer').textContent = verLabel(version); });
    }
    return;
  }
  ev().EventsOn('scan:drop', (d) => {
    uploadScanPaths(d.paths, d.shareId, d.scanPath).catch(() => {});
  });
  ev().EventsOn('scan-sync:changed', refreshScanSyncSettings);
  const onDrop = (paths) => {
    if (typeof api().DropUpload !== 'function') return;
    api().DropUpload(paths || []).catch((e) => toast(String(e && e.message ? e.message : e), true));
  };
  if (storageFrame) {
    ev().EventsOn('storage:drop', onDrop);
    ev().EventsOn('storage:job-location', openUploadDest);
    ev().EventsOn('storage:account-changed', async () => {
      S.me = null;
      clearMembersPage();
      applyFindBox(null);
      ++cloudAvailabilitySeq;
      ++C.seq;
      cloudAvailabilityBusy = false;
      cloudAvailabilityKey = '';
      C.view = C.list = null;
      C.sel.clear();
      if ($('cloudEntry')) $('cloudEntry').hidden = true;
      if (S.state?.configured && S.state.status === 'offline') renderOfflineStorage(S.state);
      await loadAccount();
      await refreshState(true);
    });
    bindStorageDrop();
    storageTabs.ready();
  } else if (typeof ev().OnFileDrop === 'function') {
    ev().OnFileDrop((_x, _y, paths) => onDrop(paths), true);
  }

  refreshState();
  setInterval(() => { refreshMyRole().then(() => refreshTaskEntry()); }, 60000);
  // 等批准、探下线都靠轮询；状态没变时 refreshState 不会改网络位置
  setInterval(() => { refreshState(); }, 5000);
});
