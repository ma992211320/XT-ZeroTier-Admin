(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const param = new URLSearchParams(window.location.search);
  const frameId = window.parent !== window ? param.get('storageTab') : '';
  const frameMethods = new Set([
    'AccountStatus', 'AccountLogin', 'AccountLogout', 'AccountRegister', 'RegistrationEmailCode',
    'SavedLogin', 'RememberLogin', 'ForgetLogin', 'OpenSiteAccount', 'OpenMembership',
    'WindowPrefs', 'SetCloseAction', 'SetAutoStart', 'HideToTray', 'QuitApp',
    'Version', 'CheckUpdate', 'DoUpdate', 'ZTConnStatus', 'ZTInstall', 'ZTJoin',
    'OpenFile', 'RevealFile', 'OpenThisPC', 'FixWebClient',
    'PauseTransfer', 'ResumeTransfer', 'CancelTransfer', 'ClearFinished',
  ]);
  const oldConnectionMethods = new Set(['Connect', 'SwitchServer', 'Discover', 'ServerList']);

  if (frameId) {
    const bridge = () => window.parent.storageTabs;
    const listeners = new Map();
    window.storageTabs = {
      isFrame: true,
      id: frameId,
      api: new Proxy({}, {
        get(_target, method) {
          if (typeof method !== 'string' || oldConnectionMethods.has(method)) return undefined;
          if (!bridge()?.hasMethod(method)) return undefined;
          return (...args) => bridge().call(frameId, window, method, args, frameMethods.has(method));
        },
      }),
      runtime: {
        EventsOn(name, fn) {
          if (!listeners.has(name)) listeners.set(name, new Set());
          listeners.get(name).add(fn);
          return () => listeners.get(name)?.delete(fn);
        },
        ClipboardSetText(text) { return window.parent.runtime?.ClipboardSetText?.(text); },
      },
      receive(name, data) {
        for (const listener of listeners.get(name) || []) listener(data);
      },
      ready() { bridge()?.ready(frameId, window); },
      isActive() { return bridge()?.isActive(frameId, window) === true; },
      cloudAccess(access) { bridge()?.cloudAccess?.(frameId, window, access); },
      openTray() { bridge()?.openTray(); },
      resolveDrop(files) { return bridge()?.resolveDrop(frameId, window, files) === true; },
    };
    document.body.classList.add('storage-frame');
    return;
  }

  const backend = () => window.go?.main?.App;
  const views = new Map();
  const lastOpened = new Map();
  const dropRequests = new Map();
  const statuses = {
    ok: ['已连接', 'ok'], online: ['已连接', 'ok'], pending: ['待批准', 'wait'],
    offline: ['储存端已下线', 'offline'], error: ['连接异常', 'bad'], connecting: ['连接中', 'wait'],
    revoked: ['权限已撤销', 'bad'], suspended: ['已暂停', 'wait'],
  };
  let tabs = [];
  let active = '';
  let revision = -1;
  let sequence = 0;
  let dropSequence = 0;
  let hooks;
  let backupEdited = false;
  let activating = false;
  let closing = '';
  let choosing = false;
  let searchSequence = 0;
  let candidates = [];
  const selected = new Set();

  function statusFor(tab, access = views.get(tab.id)?.cloudAccess) {
    if (tab.status === 'offline') {
      if (access === 'available') return ['云端可用', 'ok'];
      if (access === 'unknown') return ['云端权限待确认', 'wait'];
      if (access !== 'denied') return ['正在检查云端权限', 'wait'];
    }
    return statuses[tab.status] || ['正在连接', 'wait'];
  }

  function paintStatus(tab, view) {
    const [status, color] = statusFor(tab, view.cloudAccess);
    const route = tab.route === 'lan' ? '局域网直连' : (tab.route === 'zt' ? 'ZeroTier' : '');
    view.status.textContent = status;
    view.dot.className = 'dot ' + color;
    view.select.title = [tabName(tab), status, route].filter(Boolean).join(' · ');
  }

  function endpoint({ host, port }) {
    const h = String(host || '').trim().replace(/^\[(.*)\]$/, '$1').toLowerCase();
    return `${h.includes(':') ? '[' + h + ']' : h}:${Number(port) || 7820}`;
  }

  function sameTarget(a, b) {
    return a.installId && b.installId ? a.installId === b.installId : endpoint(a) === endpoint(b);
  }

  function tabName(tab) {
    return tab.name || tab.host || '储存端';
  }

  function errorText(error) {
    return String(error?.message || error || '操作失败，请重试');
  }

  function showError(id, message) {
    const el = $(id);
    el.textContent = message;
    el.hidden = !message;
  }

  function showDialog(dialog) {
    if (dialog.open) return;
    if (typeof dialog.showModal === 'function') dialog.showModal();
    else dialog.setAttribute('open', '');
  }

  function closeDialog(dialog) {
    if (typeof dialog.close === 'function') dialog.close();
    else dialog.removeAttribute('open');
  }

  function createView(tab) {
    const number = ++sequence;
    const item = document.createElement('div');
    item.setAttribute('role', 'presentation');
    const select = document.createElement('button');
    select.type = 'button';
    select.id = `storage-tab-${number}`;
    select.className = 'storage-tab-select';
    select.setAttribute('role', 'tab');
    const dot = document.createElement('span');
    dot.setAttribute('aria-hidden', 'true');
    const name = document.createElement('span');
    name.className = 'storage-tab-name';
    const status = document.createElement('span');
    status.className = 'storage-tab-state';
    select.append(dot, name, status);
    select.onclick = () => { void activate(tab.id); };
    select.onkeydown = (e) => onTabKey(e, tab.id);

    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'storage-tab-close';
    close.textContent = '×';
    close.onclick = () => askDisconnect(tab.id);
    item.append(select, close);

    const panel = document.createElement('div');
    panel.id = `storage-panel-${number}`;
    panel.className = 'storage-tab-panel';
    panel.setAttribute('role', 'tabpanel');
    panel.setAttribute('aria-labelledby', select.id);
    select.setAttribute('aria-controls', panel.id);
    const frame = document.createElement('iframe');
    frame.src = `index.html?storageTab=${encodeURIComponent(tab.id)}`;
    panel.appendChild(frame);
    const view = { item, select, name, dot, status, close, panel, frame, ready: false };
    views.set(tab.id, view);
    $('storageTabList').appendChild(item);
    $('storageTabStage').appendChild(panel);
    return view;
  }

  function updateTabs(snapshot) {
    if (!snapshot || !Array.isArray(snapshot.tabs)) return;
    if (Number.isSafeInteger(snapshot.revision)) {
      if (snapshot.revision < revision) return;
      revision = snapshot.revision;
    }
    const next = snapshot.tabs;
    const kept = new Set(next.map((tab) => tab.id));
    const membershipChanged = kept.size !== views.size || next.some((tab) => !views.has(tab.id));
    const wasActive = active;
    tabs = next;
    active = kept.has(snapshot.active) ? snapshot.active : (next[0]?.id || '');
    for (const [id, view] of views) {
      if (kept.has(id)) continue;
      view.item.remove();
      view.panel.remove();
      views.delete(id);
    }
    for (const tab of tabs) {
      lastOpened.set(tab.id, tab);
      const view = views.get(tab.id) || createView(tab);
      const on = tab.id === active;
      const label = tabName(tab);
      view.name.textContent = label;
      paintStatus(tab, view);
      view.select.setAttribute('aria-selected', String(on));
      view.select.tabIndex = on ? 0 : -1;
      view.close.title = `关闭 ${label}`;
      view.close.setAttribute('aria-label', view.close.title);
      view.frame.title = label;
      view.item.classList.toggle('active', on);
      view.panel.hidden = !on;
      view.panel.inert = !on;
    }
    $('storageTabEmpty').hidden = tabs.length > 0;
    if (wasActive !== active) send(active, 'storage:shown');
    if (membershipChanged) hooks.loadJobs();
    if ($('storagePicker').open) renderCandidates();
  }

  async function activate(id, focus = false) {
    if (id === active) {
      if (focus) views.get(id)?.select.focus();
      return true;
    }
    if (!views.has(id) || activating) return false;
    activating = true;
    try {
      updateTabs(await backend().ActivateStorageTab(id));
      if (focus) views.get(active)?.select.focus();
      return active === id;
    } catch (error) {
      hooks.toast(errorText(error), true);
      return false;
    } finally {
      activating = false;
    }
  }

  function onTabKey(e, id) {
    const index = tabs.findIndex((tab) => tab.id === id);
    const choices = {
      ArrowLeft: (index + tabs.length - 1) % tabs.length,
      ArrowRight: (index + 1) % tabs.length,
      Home: 0, End: tabs.length - 1,
    };
    if (e.key === 'Delete') {
      e.preventDefault();
      askDisconnect(id);
    } else if (Object.hasOwn(choices, e.key) && tabs[choices[e.key]]) {
      e.preventDefault();
      void activate(tabs[choices[e.key]].id, true);
    }
  }

  function askDisconnect(id) {
    const tab = tabs.find((t) => t.id === id);
    if (!tab || closing) return;
    closing = id;
    const dialog = $('storageDisconnect');
    const note = hooks.hasTransfers(id) ? ' 此页正在进行的传输会暂停，重新添加后可继续。' : '';
    $('storageDisconnectText').textContent = `断开「${tabName(tab)}」并关闭它的标签页？${note}`;
    showError('storageDisconnectError', '');
    showDialog(dialog);
    $('storageDisconnectCancel').focus();
  }

  function dismissDisconnect() {
    const id = closing;
    closing = '';
    closeDialog($('storageDisconnect'));
    (views.get(id)?.close || views.get(active)?.select || $('storageAdd')).focus();
  }

  async function disconnect(e) {
    e.preventDefault();
    if (!closing || $('storageDisconnectConfirm').disabled) return;
    const submit = $('storageDisconnectConfirm');
    const cancel = $('storageDisconnectCancel');
    submit.disabled = cancel.disabled = true;
    try {
      updateTabs(await backend().DisconnectStorageTab(closing));
      dismissDisconnect();
    } catch (error) {
      showError('storageDisconnectError', errorText(error));
    } finally {
      submit.disabled = cancel.disabled = false;
    }
  }

  function selectionKey(candidate) {
    return candidate.installId || endpoint(candidate);
  }

  function updatePickerSubmit() {
    const submit = $('storagePickerOpen');
    const manual = { host: $('storageManualHost').value.trim(), port: Number($('storageManualPort').value) };
    const manualKnown = manual.host && [...tabs, ...candidates].some((entry) => sameTarget(entry, manual) && (entry.id || entry.known));
    const needsApplication = (manual.host && !manualKnown) ||
      candidates.some((entry) => selected.has(selectionKey(entry)) && !entry.known);
    submit.textContent = choosing ? '正在连接…' : (needsApplication ? '申请连接' : '打开所选');
    submit.disabled = choosing || (!selected.size && !manual.host);
  }

  function updateManualStorage() {
    if (!backupEdited) {
      const manual = { host: $('storageManualHost').value, port: $('storageManualPort').value };
      const existing = tabs.find((tab) => sameTarget(tab, manual));
      $('storageManualBackups').value = existing?.backupHosts?.join(', ') || '';
    }
    updatePickerSubmit();
  }

  function renderCandidates() {
    const list = $('storagePickerList');
    list.replaceChildren();
    for (const candidate of candidates) {
      const opened = tabs.find((tab) => sameTarget(candidate, tab));
      const row = document.createElement('label');
      row.className = 'storage-picker-row';
      const box = document.createElement('input');
      box.type = 'checkbox';
      box.checked = Boolean(opened) || selected.has(selectionKey(candidate));
      box.disabled = Boolean(opened) || choosing;
      box.onchange = () => {
        if (box.checked) selected.add(selectionKey(candidate));
        else selected.delete(selectionKey(candidate));
        updatePickerSubmit();
      };
      const text = document.createElement('span');
      const label = document.createElement('b');
      label.textContent = candidate.name || '未命名储存端';
      const sub = document.createElement('small');
      sub.textContent = opened?.status === 'pending' ? '等待批准' :
        opened ? statusFor(opened)[0] : (candidate.online ? '已连接' : (candidate.known ? '可重新连接' : '可申请连接'));
      text.append(label, sub);
      row.append(box, text);
      list.appendChild(row);
    }
    updatePickerSubmit();
  }

  async function refreshPicker() {
    const generation = ++searchSequence;
    const status = $('storagePickerStatus');
    const refresh = $('storagePickerRefresh');
    status.textContent = '正在查找储存端…';
    refresh.disabled = true;
    try {
      const found = await backend().ServerList();
      if (generation !== searchSequence) return;
      candidates.forEach((s) => { s.discovered = false; s.online = false; s.discoveredHosts = undefined; });
      for (const entry of found || []) {
        if (!entry.host) continue;
        const previous = candidates.find((s) => sameTarget(s, entry));
        if (previous) {
          const key = selectionKey(previous);
          Object.assign(previous, entry);
          if (selected.delete(key)) selected.add(selectionKey(previous));
        } else candidates.push({ ...entry });
      }
      status.textContent = candidates.length ? `找到 ${candidates.length} 台储存端` : '没有找到储存端，可以手动输入地址。';
      renderCandidates();
    } catch (error) {
      if (generation === searchSequence) status.textContent = errorText(error);
    } finally {
      if (generation === searchSequence) refresh.disabled = false;
    }
  }

  function openPicker() {
    const dialog = $('storagePicker');
    if (dialog.open) return;
    backupEdited = false;
    $('storageManualHost').value = '';
    $('storageManualBackups').value = '';
    $('storageManualPort').value = '7820';
    showError('storagePickerError', '');
    selected.clear();
    renderCandidates();
    showDialog(dialog);
    $('storagePickerRefresh').focus();
    void refreshPicker();
  }

  function dismissPicker() {
    ++searchSequence;
    closeDialog($('storagePicker'));
    (views.get(active)?.select || $('storageAdd')).focus();
  }

  async function openChosen(e) {
    e.preventDefault();
    if (choosing) return;
    const chosen = candidates.filter((s) => selected.has(selectionKey(s)) && !tabs.some((t) => sameTarget(t, s)));
    const host = $('storageManualHost').value.trim().replace(/^\[(.*)\]$/, '$1');
    const port = Number($('storageManualPort').value);
    const backupHosts = $('storageManualBackups').value.split(/[,，]/).map((value) => value.trim()).filter(Boolean);
    if (backupHosts.length && !host) {
      showError('storagePickerError', '填写主 IP 后才能设置备用 IP。');
      return;
    }
    if (host) {
      if (!/^[0-9a-f:.]+$/i.test(host) || !Number.isInteger(port) || port < 1 || port > 65535) {
        showError('storagePickerError', '请输入有效的 IP 地址和 1–65535 之间的端口。');
        return;
      }
      const index = chosen.findIndex((s) => sameTarget(s, { host, port }));
      const backups = backupHosts.length || backupEdited ? backupHosts : undefined;
      if (index < 0) chosen.push({ host, port, backupHosts: backups });
      else if (backups) chosen[index] = { ...chosen[index], backupHosts: backups, discoveredHosts: undefined };
    }
    if (!chosen.length) return;
    choosing = true;
    showError('storagePickerError', '');
    renderCandidates();
    $('storagePickerCancel').disabled = true;
    try {
      const request = chosen.map((s) => ({
        installId: s.installId || '', host: s.host, port: Number(s.port) || 7820, name: s.name || '',
        backupHosts: s.backupHosts, discoveredHosts: s.discoveredHosts,
      }));
      updateTabs(await backend().OpenStorageTabs(request));
      dismissPicker();
    } catch (error) {
      showError('storagePickerError', errorText(error));
    } finally {
      choosing = false;
      $('storagePickerCancel').disabled = false;
      renderCandidates();
    }
  }

  function send(id, name, data) {
    const view = views.get(id);
    if (!view?.ready) return false;
    view.frame.contentWindow.storageTabs.receive(name, data);
    return true;
  }

  function owner(id, source) {
    const view = views.get(id);
    return !!view && view.frame.contentWindow === source;
  }

  async function openJob(j) {
    let id = j.storageTabId || tabs.find((tab) => tab.id === j.server || tab.installId === j.server || endpoint(tab) === j.server)?.id;
    if (!views.has(id)) {
      try {
        const server = lastOpened.get(id) || (await backend().ServerList()).find((s) => s.installId === j.server || endpoint(s) === j.server);
        if (!server) return hooks.toast('找不到这个任务所属的储存端', true);
        updateTabs(await backend().OpenStorageTabs([server]));
        id = tabs.find((tab) => sameTarget(tab, server))?.id;
      } catch (error) {
        return hooks.toast(errorText(error), true);
      }
    }
    if (!(await activate(id))) return;
    if (!send(id, 'storage:job-location', j)) views.get(id).job = j;
  }

  function start(callbacks) {
    const api = backend();
    if (typeof api?.ListStorageTabs !== 'function' || typeof api.CallStorageTab !== 'function') return false;
    hooks = callbacks;
    $('app').classList.add('storage-shell');
    $('storageTabsBar').hidden = $('storageTabStage').hidden = false;
    $('storageAdd').onclick = $('storageAddFirst').onclick = openPicker;
    $('storageUpdate').onclick = () => $('btnUpdate').click();
    $('storagePickerRefresh').onclick = refreshPicker;
    $('storageManualHost').oninput = $('storageManualPort').oninput = updateManualStorage;
    $('storageManualBackups').oninput = () => { backupEdited = true; };
    $('storagePickerCancel').onclick = dismissPicker;
    $('storagePickerForm').onsubmit = openChosen;
    $('storagePicker').addEventListener('cancel', (e) => {
      e.preventDefault();
      if (!choosing) dismissPicker();
    });
    $('storageDisconnectCancel').onclick = dismissDisconnect;
    $('storageDisconnectForm').onsubmit = disconnect;
    $('storageDisconnect').addEventListener('cancel', (e) => {
      e.preventDefault();
      if (!$('storageDisconnectConfirm').disabled) dismissDisconnect();
    });
    const runtime = window.runtime;
    runtime.EventsOn('storage-tabs', updateTabs);
    runtime.EventsOn('storage-event', ({ id, name, data }) => {
      if (name !== 'transfer') send(id, name, data);
    });
    runtime.EventsOn('transfer', (job) => {
      const id = job.storageTabId || tabs.find((t) => t.installId === job.server || endpoint(t) === job.server)?.id;
      if (id) send(id, 'transfer', { ...job });
    });
    runtime.EventsOn('wails:file-drop', (request, _unused, paths) => {
      const id = dropRequests.get(request);
      dropRequests.delete(request);
      if (id) send(id, 'storage:drop', paths);
    });
    Promise.resolve(api.ListStorageTabs()).then(updateTabs).catch((error) => hooks.toast(errorText(error), true));
    return true;
  }

  window.storageTabs = {
    start, openJob,
    openTray() { hooks?.openTray(); },
    hasMethod(method) { return typeof backend()?.[method] === 'function'; },
    accountChanged() {
      lastOpened.clear();
      candidates = [];
      selected.clear();
      for (const id of views.keys()) send(id, 'storage:account-changed');
    },
    call(id, source, method, args, direct) {
      if (!owner(id, source)) return Promise.reject(new Error('储存端标签页已关闭'));
      const api = backend();
      if (direct && frameMethods.has(method)) return api[method](...args);
      return api.CallStorageTab(id, method, args);
    },
    ready(id, source) {
      if (!owner(id, source)) return;
      const view = views.get(id);
      view.ready = true;
      if (id === active) send(id, 'storage:shown');
      if (view.job) {
        send(id, 'storage:job-location', view.job);
        delete view.job;
      }
    },
    cloudAccess(id, source, access) {
      if (!owner(id, source) || !['available', 'denied', 'checking', 'unknown'].includes(access)) return;
      const view = views.get(id);
      const tab = tabs.find((item) => item.id === id);
      view.cloudAccess = access;
      if (tab) paintStatus(tab, view);
    },
    isActive(id, source) { return id === active && owner(id, source); },
    resolveDrop(id, source, files) {
      const runtime = window.runtime;
      if (id !== active || !owner(id, source) || typeof runtime?.ResolveFilePaths !== 'function') return false;
      if (typeof runtime.CanResolveFilePaths === 'function' && !runtime.CanResolveFilePaths()) return false;
      // The runtime echoes these coordinates. Use the first as a drop ID so tab switches cannot redirect it.
      const request = ++dropSequence;
      dropRequests.set(request, id);
      setTimeout(() => dropRequests.delete(request), 15000);
      try {
        runtime.ResolveFilePaths(request, 0, files);
        return true;
      } catch {
        dropRequests.delete(request);
        return false;
      }
    },
  };
})();
