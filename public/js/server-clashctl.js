(function () {
    'use strict';
    var app = document.getElementById('clashctl-app');
    if (!app) return;
    var base = '/admin/servers/' + app.dataset.server + '/clashctl';
    var busy = false, sending = false, fresh = false, installed = false, lastSnapshot = '', snapshot = null, loadGeneration = 0;
    var labels = { install: '安装 clashctl', refresh: '刷新状态', start: '启动代理', stop: '停止代理', node: '切换线路', delay: '线路测速', mode: '保存模式', 'sub-add': '添加订阅', 'sub-use': '启用订阅', 'sub-update': '更新订阅', 'sub-delete': '删除订阅' };
    function el(id) { return document.getElementById(id); }
    function node(tag, text, cls) { var e = document.createElement(tag); if (text != null) e.textContent = text; if (cls) e.className = cls; return e; }
    function message(text, bad) { var e = el('cp-message'); e.textContent = text; e.className = 'admin-alert ' + (bad ? 'admin-alert-error' : 'admin-alert-success'); e.hidden = !text; }
    function request(url, options) {
        var abort = new AbortController(), timer = setTimeout(function () { abort.abort(); }, 20000);
        return fetch(url, Object.assign({ credentials: 'same-origin', cache: 'no-store', signal: abort.signal, headers: { Accept: 'application/json' } }, options || {}))
            .then(function (r) { return r.json(); }).then(function (r) { if (!r.ok) throw new Error(r.message || '操作失败'); return r.data; })
            .finally(function () { clearTimeout(timer); });
    }
    function disabled() {
        app.querySelectorAll('button, select, input').forEach(function (e) {
            e.disabled = busy || sending || !fresh || (e.dataset.active === '1');
        });
    }
    function button(label, action, params, active) {
        var b = node('button', label, 'btn btn-sm btn-outline'); b.type = 'button';
        if (active) b.dataset.active = '1';
        b.addEventListener('click', function () { submit(action, params); }); return b;
    }
    function renderControls(s) {
        el('cp-mode').value = s.mode || 'rule';
        var groups = el('cp-groups'); groups.replaceChildren();
        (s.groups || []).forEach(function (g) {
            var box = node('div', null, 'cp-group'); var label = node('label', g.name);
            var row = node('div', null, 'cp-actions'), select = node('select', null, 'form-control');
            select.setAttribute('aria-label', g.name + ' 的线路');
            (g.all || []).forEach(function (name) { var opt = node('option', name); opt.value = name; select.appendChild(opt); });
            select.value = g.now || ''; label.appendChild(select); box.appendChild(label);
            if (g.type === 'Selector') {
                var use = node('button', '切换线路', 'btn btn-primary'); use.type = 'button';
                use.addEventListener('click', function () { submit('node', { group: g.name, node: select.value }); }); row.appendChild(use);
            } else { select.dataset.active = '1'; box.appendChild(node('p', '自动策略组 · 当前：' + (g.now || '—'), 'help-text')); }
            row.appendChild(button('测速', 'delay', { group: g.name })); box.appendChild(row); groups.appendChild(box);
        });
        if (!groups.children.length) groups.appendChild(node('p', s.running ? '暂未读取到线路，请检查订阅与代理状态。' : '代理未运行，添加并启用订阅后启动代理即可选择线路。', 'help-text'));
        var profiles = el('cp-profiles'); profiles.replaceChildren();
        (s.profiles || []).forEach(function (p) {
            var active = p.name === s.current, box = node('div', null, 'cp-profile'), info = node('div');
            info.appendChild(node('div', p.name + (active ? ' · 使用中' : ''), 'cp-profile-name'));
            info.appendChild(node('p', '更新于 ' + (p.updated || '—'), 'help-text'));
            var actions = node('div', null, 'cp-actions');
            actions.appendChild(button('启用', 'sub-use', { name: p.name }, active));
            actions.appendChild(button('更新', 'sub-update', { name: p.name }));
            actions.appendChild(button('删除', 'sub-delete', { name: p.name }, active));
            box.appendChild(info); box.appendChild(actions); profiles.appendChild(box);
        });
        if (!profiles.children.length) profiles.appendChild(node('p', '尚未添加订阅。', 'help-text'));
    }
    function render(data) {
        snapshot = data.snapshot;
        installed = !!(snapshot && snapshot.installed === true);
        fresh = !!(snapshot && typeof snapshot.installed === 'boolean' && !data.stale && (!data.realtime || data.realtime_connected));
        var cmd = data.command;
        busy = !!(cmd && (cmd.state === 'pending' || cmd.state === 'sent'));
        el('cp-state').textContent = !snapshot ? '等待检测' : snapshot.installed === null ? '检测异常' : !installed ? '未安装' : snapshot.running ? '运行中' : '已停止';
        el('cp-detail').textContent = !snapshot ? '等待采集服务更新并上报检测结果。未安装监控的服务器请先安装监控。' :
            (data.stale ? '服务器上报已过期，显示最后一次检测结果。' : '上报于 ' + data.reported_at) +
            (snapshot.error ? ' · ' + snapshot.error : '') + (installed ? ' · 当前订阅：' + (snapshot.current || '未选择') : '');
        el('cp-channel').textContent = data.realtime_connected ? '实时通道在线 · 指令和输出按秒更新' :
            data.realtime ? '实时通道已断开，服务器正在重连…' : '等待采集服务自动升级实时通道，当前仍使用原下发方式。';
        el('cp-install').hidden = !snapshot || snapshot.installed !== false;
        el('cp-monitor').hidden = fresh;
        el('cp-controls').hidden = !installed;
        app.querySelectorAll('[data-installed]').forEach(function (e) { e.hidden = !installed; });
        var fingerprint = JSON.stringify(snapshot);
        // Keep edited selections intact while polling unchanged state.
        if (installed && fingerprint !== lastSnapshot) { renderControls(snapshot); lastSnapshot = fingerprint; }
        el('cp-command').hidden = !cmd;
        if (cmd) {
            el('cp-command-state').textContent = (labels[cmd.action] || cmd.action) + ' · ' +
                (cmd.state === 'pending' ? '等待服务器领取' : cmd.state === 'sent' ?
                    (cmd.phase === 'running' ? '正在执行 · 输出实时更新' : cmd.phase === 'received' ? '服务器已收到' : '已下发，等待服务器确认') : Number(cmd.ok) === 1 ? '已完成' : '执行失败');
            var out = el('cp-output'), follow = out.scrollTop + out.clientHeight >= out.scrollHeight - 30;
            if (out.textContent !== (cmd.output || '')) {
                out.textContent = cmd.output || '';
                if (follow) out.scrollTop = out.scrollHeight;
            }
        }
        disabled();
    }
    function load() {
        var generation = ++loadGeneration;
        return request(base + '/status').then(function (data) {
            if (generation !== loadGeneration) return;
            if (connectionError) { message(''); connectionError = false; }
            render(data);
        }).catch(function (e) { if (generation !== loadGeneration) return; connectionError = true; fresh = false; disabled(); message('读取状态失败，正在重连：' + e.message, true); });
    }
    function submit(action, params) {
        if (busy || sending || !fresh) return;
        if (action === 'sub-delete' && !window.confirm('删除订阅“' + params.name + '”？')) return;
        if (action === 'stop' && !window.confirm('停止这台服务器的代理服务？使用该服务的程序会断开代理连接。')) return;
        sending = true; disabled();
        ++loadGeneration;
        var body = new URLSearchParams(Object.assign({ action: action, csrf_token: app.dataset.csrf }, params || {}));
        request(base + '/command', { method: 'POST', body: body }).then(function () {
            busy = true; message('操作已下发，等待服务器执行。');
            if (action === 'sub-add') el('cp-sub-url').value = '';
            return load();
        }).catch(function (e) { message(e.message, true); }).finally(function () { sending = false; disabled(); });
    }
    app.querySelectorAll('[data-action]').forEach(function (b) { b.addEventListener('click', function () { submit(b.dataset.action); }); });
    el('cp-mode-form').addEventListener('submit', function (e) { e.preventDefault(); submit('mode', { mode: el('cp-mode').value }); });
    el('cp-sub-form').addEventListener('submit', function (e) { e.preventDefault(); submit('sub-add', { name: el('cp-sub-name').value, url: el('cp-sub-url').value }); });
    var polling = false, connectionError = false;
    load();
    setInterval(function () { if (document.hidden || polling) return; polling = true; load().finally(function () { polling = false; }); }, 1000);
    document.addEventListener('visibilitychange', function () { if (!document.hidden && !polling) { polling = true; load().finally(function () { polling = false; }); } });
})();
