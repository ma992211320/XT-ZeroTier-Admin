/* 用户中心「云端文件」页（/user/cloud-files）。只读：在权限内浏览、预览、下载有云端副本的文件。
 * 所有来自服务器的文字都用 textContent 写进页面，不拼 HTML。 */
(function (global) {
    'use strict';

    var IMAGE = ['jpg', 'jpeg', 'png', 'gif', 'webp', 'avif', 'bmp'];
    var VIDEO = ['mp4', 'webm'];
    var AUDIO = ['mp3', 'm4a', 'wav', 'ogg'];
    var TEXT_EXTS = ['txt', 'log', 'md', 'csv', 'json', 'ini', 'conf', 'xml', 'yaml', 'yml', 'html', 'htm', 'sql', 'sh', 'bat', 'ps1'];
    var ARCHIVE = ['zip', 'rar', '7z', 'gz', 'tar'];
    var MIME = { jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', gif: 'image/gif', webp: 'image/webp', avif: 'image/avif', bmp: 'image/bmp', pdf: 'application/pdf' };
    var TEXT_MAX = 1048576;      // 1 MiB：文本读完再显示
    var BLOB_MAX = 104857600;    // 100 MiB：内联地址加载不了时，改为取到内存再显示的上限
    var ROLE = { owner: '机主', deputy: '副管理员', member: '成员' };

    function ext(name) { var m = /\.([a-z0-9]+)$/i.exec(String(name || '')); return m ? m[1].toLowerCase() : ''; }
    function inList(list, v) { return list.indexOf(v) !== -1; }
    function pad(n) { return (n < 10 ? '0' : '') + n; }

    function fmtSize(b) {
        b = Number(b) || 0;
        var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
        while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
        return (i === 0 ? b : b.toFixed(1)) + ' ' + u[i];
    }

    /** 'YYYY-MM-DD HH:MM:SS' 或 unix 秒 → 'YYYY-MM-DD HH:MM' */
    function fmtTime(v) {
        if (/^\d{1,12}$/.test(String(v))) {
            var d = new Date(Number(v) * 1000);
            return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
        }
        return String(v || '').slice(0, 16);
    }

    /** 这个文件怎么在线看：image / video / audio / pdf / text；none = 只能下载 */
    function previewKind(name, size) {
        var e = ext(name);
        if (inList(IMAGE, e)) { return 'image'; }
        if (inList(VIDEO, e)) { return 'video'; }
        if (inList(AUDIO, e)) { return 'audio'; }
        if (e === 'pdf') { return 'pdf'; }
        if (inList(TEXT_EXTS, e)) { return (Number(size) || 0) <= TEXT_MAX ? 'text' : 'none'; }
        return 'none';
    }

    function iconOf(entry) {
        if (entry.isDir) { return 'bi-folder-fill dir'; }
        switch (previewKind(entry.name, entry.size)) {
            case 'image': return 'bi-file-earmark-image img';
            case 'pdf': return 'bi-file-earmark-pdf';
            case 'video': return 'bi-file-earmark-play';
            case 'audio': return 'bi-file-earmark-music';
            case 'text': return 'bi-file-earmark-text';
        }
        return inList(ARCHIVE, ext(entry.name)) ? 'bi-file-earmark-zip' : 'bi-file-earmark';
    }

    function shareOf(st) {
        if (!st.status) { return null; }
        return ((st.kind === 'scan' ? st.status.scan_shares : st.status.shares) || []).filter(function (s) { return s.id === st.share; })[0] || null;
    }

    function projectOf(st) {
        var share = shareOf(st);
        return share ? ((share.projects || []).filter(function (p) { return p.id === st.project; })[0] || null) : null;
    }

    /** 面包屑：[名称, 点了之后保留几级子目录]。项目共享是 共享 › 项目 › 分类 › 子目录…，扫描共享是 共享 › 子目录… */
    function crumbParts(st) {
        var out = [], share = shareOf(st);
        if (!share) { return out; }
        out.push([share.name, 0]);
        if (st.kind === 'project') {
            var p = projectOf(st);
            if (!p) { return out; }
            out.push([p.name, 0]);
            if (st.category) { out.push([st.category, 0]); }
        }
        st.segs.forEach(function (seg, i) { out.push([seg, i + 1]); });
        return out;
    }

    function fileUrl(st, base, entry, inline) {
        return base + (inline ? '/inline' : '/download') + '?license_id=' + encodeURIComponent(st.license) + '&kind=' + st.kind + '&file_id=' + encodeURIComponent(entry.id);
    }

    function el(doc, tag, attrs, children) {
        var n = doc.createElement(tag);
        if (attrs) {
            for (var k in attrs) {
                var v = attrs[k];
                if (v === null || v === undefined || v === false) { continue; }
                if (k === 'class') { n.className = v; }
                else if (k === 'text') { n.textContent = v; }
                else { n.setAttribute(k, v === true ? '' : v); }
            }
            if (attrs.hidden) { n.hidden = true; }
        }
        (children || []).forEach(function (c) {
            if (c === null || c === undefined || c === false) { return; }
            n.appendChild(typeof c === 'string' ? doc.createTextNode(c) : c);
        });
        return n;
    }

    function clear(node) { while (node.firstChild) { node.removeChild(node.firstChild); } }
    function options(select) { return Array.prototype.slice.call(select.children).filter(function (c) { return c.tagName === 'OPTION'; }); }

    function mount(root, opts) {
        opts = opts || {};
        var doc = opts.document || root.ownerDocument || document;
        var fetcher = opts.fetch || function (url, init) { return global.fetch(url, init); };
        var base = root.getAttribute('data-cf-base') || '/user/cloud-files';
        var csrf = root.getAttribute('data-cf-csrf') || '';
        var st = { license: '', status: null, kind: 'project', share: '', project: '', category: '', segs: [], snapshot: '', query: '', offset: 0, hasMore: false, entries: [], retain: false };
        var seq = 0, searchTimer = null, retried = false;
        var readRequest = null, metricsRequest = null, backgroundMetrics = false, metricsAfter = 0;
        var zipping = false, zipFrame = null;
        var modal = { open: false, entries: [], index: 0, url: '' };

        // ---------------------------------------------------------------- 骨架
        var E = {};
        E.license = doc.getElementById('cfLicense') || el(doc, 'select', { class: 'u-select', id: 'cfLicense', 'aria-label': '储存端' });
        E.dot = el(doc, 'span', { class: 'cf-dot' });
        E.onlineText = el(doc, 'span');
        E.quotaBar = el(doc, 'i');
        E.quotaText = el(doc, 'span');
        E.meta = el(doc, 'div', { class: 'cf-side-meta', hidden: true }, [
            el(doc, 'div', null, [E.dot, E.onlineText]),
            el(doc, 'div', { class: 'cf-quota' }, [el(doc, 'div', { class: 'cf-quota-bar' }, [E.quotaBar]), E.quotaText])
        ]);
        E.notice = el(doc, 'div', { class: 'cf-note', hidden: true });
        E.nav = el(doc, 'nav', { class: 'cf-nav', 'aria-label': '共享' });
        E.side = el(doc, 'aside', { class: 'cf-side u-card', 'aria-label': '储存端与共享' }, [
            el(doc, 'label', { class: 'cf-lab', 'for': 'cfLicense', text: '储存端' }), E.license, E.meta, E.notice, E.nav
        ]);
        E.project = el(doc, 'select', { class: 'u-select', 'aria-label': '项目', hidden: true });
        E.cats = el(doc, 'div', { class: 'cf-chips', 'aria-label': '分类', hidden: true });
        E.search = el(doc, 'input', { class: 'u-input', type: 'search', placeholder: '搜索文件名', 'aria-label': '搜索文件名', autocomplete: 'off' });
        E.searchWrap = el(doc, 'div', { class: 'cf-search', hidden: true }, [el(doc, 'i', { class: 'bi bi-search', 'aria-hidden': 'true' }), E.search]);
        E.crumb = el(doc, 'div', { class: 'cf-crumb', 'aria-label': '当前路径' });
        // 进入末端文件夹（里面没有子文件夹）后出现：把这个文件夹里的文件打成一个 zip 下载
        E.zipText = el(doc, 'span', { text: '打包下载' });
        E.zip = el(doc, 'button', { class: 'cf-btn pri cf-zip', type: 'button', hidden: true, title: '把这个文件夹里的文件打成一个 zip 下载' }, [el(doc, 'i', { class: 'bi bi-file-earmark-zip', 'aria-hidden': 'true' }), E.zipText]);
        E.zipNote = el(doc, 'span', { class: 'cf-zip-note', role: 'status' });
        E.zipLine = el(doc, 'div', { class: 'cf-zip-line', hidden: true }, [E.zipNote]);
        E.syncText = el(doc, 'span', { class: 'cf-sync-text' });
        E.syncHint = el(doc, 'span', { class: 'cf-sync-hint', text: '文件按文件夹顺序陆续同步，还没同步到的内容暂时不显示；完成后自动补全。' });
        E.syncFill = el(doc, 'i');
        E.syncBar = el(doc, 'div', { class: 'cf-sync-bar', hidden: true }, [E.syncFill]);
        E.syncNote = el(doc, 'div', { class: 'cf-sync-note', hidden: true, role: 'status' }, [E.syncText, E.syncHint, E.syncBar]);
        E.body = el(doc, 'tbody');
        E.empty = el(doc, 'div', { class: 'cf-empty', hidden: true, 'aria-live': 'polite' });
        E.more = el(doc, 'button', { class: 'u-btn sm', type: 'button', text: '加载更多', hidden: true });
        E.count = el(doc, 'span', { class: 'muted' });
        E.main = el(doc, 'section', { class: 'cf-main u-card', 'aria-label': '文件列表' }, [
            el(doc, 'div', { class: 'cf-toolbar' }, [E.project, E.cats, E.searchWrap]),
            el(doc, 'div', { class: 'cf-crumb-row' }, [E.crumb, E.zip]),
            E.zipLine,
            E.syncNote,
            el(doc, 'div', { class: 'cf-list-wrap' }, [
                el(doc, 'table', { class: 'cf-table' }, [el(doc, 'thead', null, [el(doc, 'tr', null, [
                    el(doc, 'th', { class: 'cf-c-name', text: '名称' }), el(doc, 'th', { class: 'cf-c-size', text: '大小' }),
                    el(doc, 'th', { class: 'cf-c-time', text: '修改时间' }), el(doc, 'th', { class: 'cf-c-state', text: '状态' }), el(doc, 'th', { class: 'cf-c-acts', text: '操作' })
                ])]), E.body]),
                E.empty
            ]),
            el(doc, 'div', { class: 'cf-foot' }, [E.more, E.count])
        ]);
        E.modalTitle = el(doc, 'b', { id: 'cfModalTitle' });
        E.modalMeta = el(doc, 'span');
        E.modalDownload = el(doc, 'a', { class: 'u-btn sm', href: '#' }, [el(doc, 'i', { class: 'bi bi-download', 'aria-hidden': 'true' }), '下载']);
        E.modalOpen = el(doc, 'a', { class: 'u-btn sm', href: '#', target: '_blank', rel: 'noopener' }, [el(doc, 'i', { class: 'bi bi-box-arrow-up-right', 'aria-hidden': 'true' }), '新窗口打开']);
        E.modalPrev = el(doc, 'button', { class: 'u-btn sm', type: 'button', 'aria-label': '上一个' }, [el(doc, 'i', { class: 'bi bi-chevron-left', 'aria-hidden': 'true' })]);
        E.modalNext = el(doc, 'button', { class: 'u-btn sm', type: 'button', 'aria-label': '下一个' }, [el(doc, 'i', { class: 'bi bi-chevron-right', 'aria-hidden': 'true' })]);
        E.modalClose = el(doc, 'button', { class: 'u-btn sm', type: 'button', 'aria-label': '关闭' }, [el(doc, 'i', { class: 'bi bi-x-lg', 'aria-hidden': 'true' })]);
        E.modalBody = el(doc, 'div', { class: 'cf-modal-body' });
        E.modal = el(doc, 'div', { class: 'cf-modal', hidden: true, role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': 'cfModalTitle' }, [
            el(doc, 'div', { class: 'cf-modal-box' }, [
                el(doc, 'div', { class: 'cf-modal-head' }, [
                    el(doc, 'div', { class: 'cf-modal-title' }, [E.modalTitle, E.modalMeta]),
                    el(doc, 'div', { class: 'cf-modal-acts' }, [E.modalDownload, E.modalOpen, E.modalPrev, E.modalNext, E.modalClose])
                ]),
                E.modalBody
            ])
        ]);
        clear(root);
        root.appendChild(el(doc, 'div', { class: 'cf-split' }, [E.side, E.main]));
        root.appendChild(E.modal);

        // ---------------------------------------------------------------- 接口
        function api(body, request) {
            var init = {
                method: 'POST', credentials: 'same-origin',
                headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
                body: JSON.stringify(body)
            };
            if (request) { init.signal = request.signal; }
            return fetcher(base + '/api', init).then(function (r) {
                return r.json().then(function (j) {
                    if (!j || !j.ok) { throw { code: j && j.code, message: (j && j.message) || '云端暂时不可用', status: r.status }; }
                    return j.data;
                });
            });
        }

        function nextRead() {
            if (readRequest) { readRequest.abort(); }
            readRequest = typeof global.AbortController === 'function' ? new global.AbortController() : null;
            return readRequest;
        }

        // 文件先显示；用量和同步进度随后更新，快速切换目录时不重复统计。
        function loadMetrics() {
            if (!backgroundMetrics || !st.status || Date.now() < metricsAfter) { return; }
            var status = st.status, license = st.license;
            metricsAfter = Date.now() + 30000;
            if (metricsRequest) { metricsRequest.abort(); }
            metricsRequest = typeof global.AbortController === 'function' ? new global.AbortController() : null;
            api({ op: 'metrics', license_id: license }, metricsRequest).then(function (data) {
                if (st.status !== status || st.license !== license) { return; }
                status.used = data.used;
                (data.scan_progress || []).forEach(function (progress) {
                    var sh = (status.scan_shares || []).filter(function (s) {
                        return s.syncing && s.id === progress.id && s.snapshot === progress.snapshot;
                    })[0];
                    if (sh) { sh.files_done = progress.files_done; sh.files_total = progress.files_total; }
                });
                renderSide();
                renderSyncNote();
            }).catch(function () {
                // 统计失败只影响统计显示，目录和文件仍可浏览。
            });
        }

        function fillLicenses(list) {
            clear(E.license);
            (list || []).forEach(function (l) {
                E.license.appendChild(el(doc, 'option', { value: String(l.id), text: l.name + ' · ' + (ROLE[l.role] || l.role) + (l.bound ? '' : '（未激活）') }));
            });
        }

        function showNoStorage() {
            clear(root);
            root.appendChild(el(doc, 'div', { class: 'u-empty u-card' }, [
                el(doc, 'i', { class: 'bi bi-cloud-slash', 'aria-hidden': 'true' }),
                el(doc, 'b', { text: '还没有可访问的储存端' }),
                el(doc, 'span', { text: '请先在电脑上安装 XT 项目管理用户端，用本站账号登录并连接储存端；机主批准后，这里就能看到你有权限的共享。机主本人登录后可以直接查看全部共享。' }),
                el(doc, 'a', { class: 'u-btn primary', href: '/projects-download', text: '下载用户端' })
            ]));
        }

        // ---------------------------------------------------------------- 储存端 / 左栏
        function loadStatus() {
            var my = ++seq;
            if (metricsRequest) { metricsRequest.abort(); }
            metricsAfter = 0;
            renderLoading('正在读取储存端和共享…');
            return api({ op: 'status', license_id: st.license, include_metrics: false }, nextRead()).then(function (s) {
                if (my !== seq) { return; }
                backgroundMetrics = s.used === null;
                if (backgroundMetrics && st.status && st.status.used != null) { s.used = st.status.used; }
                st.status = s;
                // 换了储存端、或当前共享已不可用：保持当前类型，否则选第一个可用的
                var proj = s.shares || [], scan = s.scan_shares || [];
                var cur = st.kind === 'scan' ? scan : proj;
                if (!cur.some(function (x) { return x.id === st.share; })) {
                    var first = cur[0] || proj[0] || scan[0];
                    st.kind = first ? (proj.some(function (x) { return x.id === first.id; }) ? 'project' : 'scan') : 'project';
                    st.share = first ? first.id : '';
                    st.project = ''; st.category = ''; st.segs = []; st.query = ''; st.snapshot = '';
                    E.search.value = '';
                }
                renderSide();
                if (!st.share) {
                    renderToolbar();
                    showEmpty('bi-folder2', '还没有可查看的共享', '机主还没有给你任何共享的下载权限，请联系机主在「授权与成员」里开启。');
                    loadMetrics();
                    return;
                }
                if (st.kind === 'scan') { st.snapshot = shareOf(st).snapshot || ''; }
                renderToolbar();
                return loadList(true);
            }).catch(function (e) { if (my === seq) { showError(e, loadStatus); } });
        }

        function renderSide() {
            var s = st.status, on = s.storage_online === true;
            E.meta.hidden = false;
            E.dot.className = 'cf-dot ' + (on ? 'on' : 'off');
            E.onlineText.textContent = on ? '储存端在线' : '储存端离线' + (s.storage_seen_at ? '，最后在线 ' + fmtTime(s.storage_seen_at) : '');
            E.quotaBar.style.width = (s.quota > 0 ? Math.min(100, Math.round(s.used / s.quota * 100)) : 0) + '%';
            E.quotaText.textContent = s.used == null
                ? (s.quota > 0 ? '云端额度 ' + fmtSize(s.quota) : '')
                : '云端容量 ' + fmtSize(s.used) + (s.quota > 0 ? ' / ' + fmtSize(s.quota) : '');
            E.notice.hidden = !s.notice;
            E.notice.className = 'cf-note' + (s.can_download ? '' : ' bad');
            E.notice.textContent = s.notice || '';
            clear(E.nav);
            E.nav.appendChild(el(doc, 'div', { class: 'cf-nav-label', text: '项目共享' }));
            (s.shares || []).forEach(function (sh) { E.nav.appendChild(navItem(sh, 'project', null)); });
            var scan = s.scan_shares || [], waiting = s.scan_waiting || [];
            if (scan.length || waiting.length) {
                E.nav.appendChild(el(doc, 'div', { class: 'cf-nav-label', text: '扫描共享' }));
                // 首次同步中的扫描共享可以先看已经同步到的部分（标「同步中」）；开了云端但还没有任何版本的只能等
                scan.forEach(function (sh) { E.nav.appendChild(navItem(sh, 'scan', sh.syncing ? 'syncing' : null)); });
                waiting.forEach(function (sh) { E.nav.appendChild(navItem(sh, 'scan', 'waiting')); });
            }
        }

        /** state：null 正常；syncing 首次同步中（可点）；waiting 还没有任何版本（不可点）。 */
        function navItem(sh, kind, state) {
            var waiting = state === 'waiting', syncing = state === 'syncing';
            var a = el(doc, 'button', {
                class: 'cf-li' + (kind === st.kind && sh.id === st.share ? ' is-on' : ''), type: 'button',
                disabled: waiting, title: waiting ? '储存端还没有开始同步这个共享，同步后会出现在这里' : sh.name
            }, [el(doc, 'i', { class: 'bi ' + (kind === 'scan' ? 'bi-scan' : 'bi-folder2-open'), 'aria-hidden': 'true' }), el(doc, 'span', { text: sh.name })]);
            if (waiting) { a.appendChild(el(doc, 'span', { class: 'cf-badge', text: '等待同步' })); return a; }
            if (syncing) { a.appendChild(el(doc, 'span', { class: 'cf-badge', text: '同步中' })); }
            a.addEventListener('click', function () { selectShare(kind, sh.id); });
            return a;
        }

        function selectShare(kind, id) {
            if (st.kind === kind && st.share === id) { return; }
            st.kind = kind; st.share = id;
            st.project = ''; st.category = ''; st.segs = []; st.query = ''; st.snapshot = '';
            E.search.value = '';
            renderSide(); renderToolbar();
            loadList(true);
        }

        // ---------------------------------------------------------------- 工具条 / 面包屑
        function renderToolbar() {
            var share = shareOf(st), projects = (share && share.projects) || [];
            E.project.hidden = E.cats.hidden = st.kind !== 'project';
            E.searchWrap.hidden = !st.share;
            renderSyncNote();
            if (st.kind !== 'project') { return; }
            clear(E.project);
            projects.forEach(function (p) {
                E.project.appendChild(el(doc, 'option', { value: p.id, text: p.name + (p.pending ? '（云端新建，等储存端建出）' : p.retain ? '（云端保留）' : '') }));
            });
            if (!projects.some(function (p) { return p.id === st.project; })) { st.project = projects.length ? projects[0].id : ''; st.category = ''; }
            E.project.value = st.project;
            E.project.disabled = projects.length < 2;
            clear(E.cats);
            var cats = (projectOf(st) || {}).categories || [];
            if (!inList(cats, st.category)) { st.category = cats[0] || ''; st.segs = []; }
            cats.forEach(function (c) {
                var b = el(doc, 'button', { class: 'cf-chip' + (c === st.category ? ' is-on' : ''), type: 'button', text: c });
                b.addEventListener('click', function () { st.category = c; st.segs = []; st.query = ''; E.search.value = ''; renderToolbar(); renderCrumb(); loadList(true); });
                E.cats.appendChild(b);
            });
        }

        function renderCrumb() {
            clear(E.crumb);
            var parts = crumbParts(st);
            parts.forEach(function (part, i) {
                if (i > 0) { E.crumb.appendChild(el(doc, 'i', { class: 'bi bi-chevron-right', 'aria-hidden': 'true' })); }
                var last = i === parts.length - 1;
                if (last) { E.crumb.appendChild(el(doc, 'span', { class: 'cur', text: part[0] })); return; }
                var b = el(doc, 'button', { type: 'button', text: part[0] });
                b.addEventListener('click', function () { st.segs = st.segs.slice(0, part[1]); st.query = ''; E.search.value = ''; renderCrumb(); loadList(true); });
                E.crumb.appendChild(b);
            });
            if (st.query) {
                var x = el(doc, 'button', { type: 'button', text: '清除搜索「' + st.query + '」' });
                x.addEventListener('click', function () { st.query = ''; E.search.value = ''; renderCrumb(); loadList(true); });
                E.crumb.appendChild(x);
            }
            E.zip.hidden = !canZip();
        }

        /** 只有末端文件夹能打包（服务器也这么把关）：列表里读到文件夹就不是；搜索结果不是这个文件夹的内容，也不显示。
         *  两种列表都是文件夹在前，所以第一页里没有文件夹，后面就不会再有。 */
        function canZip() {
            return !!st.segs.length && !!shareOf(st) && !st.query && st.entries.length > 0 && !st.entries.some(function (e) { return e.isDir; });
        }

        /** 打包当前文件夹：服务器先把 zip 拼好，返回领取地址，再让浏览器去领（nginx 发静态文件，页面不跳走）。 */
        function zipFolder() {
            if (zipping) { return; }
            var q = { op: 'zip', kind: st.kind, license_id: st.license, share_id: st.share };
            if (st.kind === 'project') { q.project_id = st.project; q.category = st.category; q.rel_dir = st.segs.join('/'); }
            else { q.path = st.segs.join('/'); q.snapshot = st.snapshot; }
            zipping = true;
            E.zip.disabled = true;
            E.zipLine.hidden = true;
            E.zipText.textContent = '正在打包…';
            var finish = function (label) {
                zipping = false;
                E.zip.disabled = false;
                E.zipText.textContent = label;
                if (label !== '打包下载') { setTimeout(function () { E.zipText.textContent = '打包下载'; }, 4000); }
            };
            api(q).then(function (d) {
                if (zipFrame) { root.removeChild(zipFrame); }
                zipFrame = el(doc, 'iframe', { src: d.url, hidden: true, title: '', tabindex: '-1' });
                root.appendChild(zipFrame);
                setTimeout(function () { if (zipFrame && zipFrame.parentNode === root) { root.removeChild(zipFrame); } zipFrame = null; }, 60000);
                finish('已开始下载');
            }).catch(function (e) {
                finish('打包下载');
                if (e && e.code === 'SCAN_CHANGED') {
                    // 扫描共享刚发布了新版本：刷新后拿新的快照号，让用户再点一次
                    E.zipNote.textContent = '目录刚更新过，已经刷新，请再点一次「打包下载」。';
                    E.zipLine.hidden = false;
                    loadStatus();
                    return;
                }
                E.zipNote.textContent = (e && e.message) || '打包没有完成，请稍后再试';
                E.zipLine.hidden = false;
            });
        }

        // ---------------------------------------------------------------- 列表
        /** 首次同步中的扫描共享：列表上方说明这里只显示已同步到的部分，并显示进度（files_done / files_total）。
         *  新版储存端会报这一轮的文件总数；老版本不报，就只显示已同步多少个。 */
        function renderSyncNote() {
            var sh = shareOf(st), syncing = !!(sh && sh.syncing);
            E.syncNote.hidden = !syncing;
            if (!syncing) { return; }
            var done = sh.files_done, total = sh.files_total || 0;
            if (done == null) {
                E.syncText.textContent = total > 0 ? '首次同步中，共 ' + total + ' 个文件' : '首次同步中';
                E.syncBar.hidden = true;
                return;
            }
            E.syncText.textContent = total > 0
                ? '首次同步中，已同步 ' + done + ' / 共 ' + total + ' 个文件'
                : '首次同步中，已同步 ' + done + ' 个文件';
            E.syncBar.hidden = total <= 0;
            if (total > 0) { E.syncFill.style.width = Math.min(100, Math.round(done / total * 100)) + '%'; }
        }

        function loadList(reset) {
            if (!st.share) { return Promise.resolve(); }
            var my = ++seq, request = nextRead();
            if (st.kind === 'project' && !st.project) {
                if (reset) { st.entries = []; }
                renderCrumb(); renderList();
                loadMetrics();
                return Promise.resolve();
            }
            if (reset) { st.offset = 0; st.entries = []; E.zipLine.hidden = true; renderCrumb(); }   // 换了目录：上一次打包的提示不再适用，按钮等新列表到了再定
            var q = { op: 'list', kind: st.kind, license_id: st.license, share_id: st.share };
            if (st.kind === 'project') { q.project_id = st.project; q.category = st.category; q.rel_dir = st.segs.join('/'); q.query = st.query; q.offset = st.offset; q.limit = 200; }
            else { q.path = st.segs.join('/'); q.query = st.query; q.snapshot = st.snapshot; q.limit = 200; q.offset = st.offset; q.include_progress = false; }
            if (reset) { renderLoading('正在读取目录…'); } else { E.count.textContent = '正在读取…'; }
            E.more.disabled = true;
            return api(q, request).then(function (d) {
                if (my !== seq) { return; }
                var entries, sh = shareOf(st);
                if (st.kind === 'project') { st.retain = !!d.retain; st.hasMore = !!d.has_more; }
                else { st.retain = false; st.snapshot = d.snapshot; st.hasMore = !!d.has_more; }
                entries = normalize(d);
                st.offset = st.offset + entries.length;
                // 首次同步时清单边同步边变长，按名称排序分页会错位：追加时按路径去重
                var seen = Object.create(null);
                st.entries.forEach(function (e) { seen[e.path || e.name] = true; });
                entries = entries.filter(function (e) { var k = e.path || e.name; if (seen[k]) { return false; } seen[k] = true; return true; });
                st.entries = st.entries.concat(entries);
                if (st.kind === 'scan' && sh) {
                    // 同步完成时版本号不变，只是从草稿变成已发布：读到的 syncing 标志会消失，左栏标记和提示跟着收起
                    var syncing = d.syncing === true;
                    if (sh.snapshot !== d.snapshot) {
                        sh.snapshot = d.snapshot;
                        sh.files_done = null;
                        metricsAfter = 0;
                    }
                    if (d.files_done != null) { sh.files_done = d.files_done; }
                    if (d.files_total != null) { sh.files_total = d.files_total; }
                    if (!!sh.syncing !== syncing) { sh.syncing = syncing; renderSide(); }
                    renderSyncNote();
                }
                renderCrumb(); renderList();
                loadMetrics();
            }).catch(function (e) {
                if (my !== seq) { return; }
                if (e && e.code === 'SCAN_CHANGED' && !retried) {
                    retried = true;   // 扫描共享刚发布了新版本：拿新的快照号重来一次
                    return loadStatus().then(function () { retried = false; });
                }
                retried = false;
                showError(e, function () { loadList(true); });
            });
        }

        /** 两种接口的返回统一成 {isDir,name,id,size,time,pending,by}；文件夹在前 */
        function normalize(d) {
            if (st.kind === 'project') {
                return (d.dirs || []).map(function (name) { return { isDir: true, name: name }; })
                    .concat((d.files || []).map(function (f) { return { isDir: false, id: f.id, name: f.name, path: f.path || '', size: f.size, time: f.time, pending: !!f.pending, by: f.by }; }));
            }
            return (d.entries || []).map(function (e) {
                return e.is_dir ? { isDir: true, name: e.name, path: e.path } : { isDir: false, id: e.file_id, name: e.name, path: e.path, size: e.size, time: e.mtime };
            });
        }

        function renderList() {
            clear(E.body);
            E.more.disabled = false;
            var searching = !!st.query;
            if (st.segs.length || searching) { E.body.appendChild(rowUp(searching)); }
            var dirs = st.entries.filter(function (e) { return e.isDir; }), files = st.entries.filter(function (e) { return !e.isDir; });
            dirs.forEach(function (e) { E.body.appendChild(rowDir(e)); });
            files.forEach(function (e) { E.body.appendChild(rowFile(e)); });
            E.more.hidden = !st.hasMore;
            E.count.textContent = (dirs.length ? dirs.length + ' 个文件夹' : '') + (dirs.length && files.length ? ' · ' : '') + (files.length ? files.length + ' 个文件' : '') + (st.hasMore ? '（还有更多）' : '');
            if (dirs.length || files.length) { E.empty.hidden = true; return; }
            var share = shareOf(st);
            if (st.kind === 'project' && !(share && share.projects && share.projects.length)) {
                showEmpty('bi-folder2', '这个共享还没有云端文件', '储存端离线时用户端传到云端的文件、开了「云端保留」的项目文件会出现在这里。');
            } else if (searching) {
                showEmpty('bi-search', '没有匹配的文件', '换个关键词试试。');
            } else if (st.kind === 'project' && !st.retain) {
                showEmpty('bi-folder2', '这个目录在云端还没有文件', '这个项目没开「云端保留」，这里只显示离线期间新传的文件。机主可以在网站「储存端」页里给项目开启。');
            } else if (st.kind === 'scan' && share && share.syncing) {
                showEmpty('bi-hourglass-split', st.query ? '已同步的内容里没有匹配的文件' : '这个文件夹还没有同步到', '首次同步中，同步完成后会自动出现。');
            } else {
                showEmpty('bi-folder2', st.kind === 'scan' ? '这个文件夹在云端还没有文件' : '这个目录在云端还没有文件', '');
            }
        }

        function nameButton(e) {
            var label = st.query && st.kind === 'project' && e.path ? e.path : e.name;
            var b = el(doc, 'button', { class: 'cf-name', type: 'button', title: label }, [el(doc, 'i', { class: 'bi ' + iconOf(e), 'aria-hidden': 'true' }), el(doc, 'span', { text: label })]);
            b.addEventListener('click', function () {
                if (e.isDir) { st.query = ''; E.search.value = ''; st.segs.push(e.name); renderCrumb(); loadList(true); }
                else { openPreview(st.entries.indexOf(e)); }
            });
            return b;
        }

        function rowUp(searching) {
            var b = el(doc, 'button', { class: 'cf-name', type: 'button' }, [el(doc, 'i', { class: 'bi bi-arrow-90deg-up', 'aria-hidden': 'true' }), searching ? '清除搜索' : '上一级']);
            b.addEventListener('click', function () {
                if (searching) { st.query = ''; E.search.value = ''; } else { st.segs.pop(); }
                renderCrumb(); loadList(true);
            });
            // 占位格子和文件行用同样的列 class：窄屏按 class 隐藏「修改时间 / 状态」时这一行才不会多出两列
            var tr = el(doc, 'tr', { class: 'cf-up' }, [el(doc, 'td', null, [b])]);
            ['cf-c-size', 'cf-c-time', 'cf-c-state', 'cf-c-acts'].forEach(function (c) { tr.appendChild(el(doc, 'td', { class: c })); });
            return tr;
        }

        function rowDir(e) {
            return el(doc, 'tr', { class: 'cf-row is-dir' }, [
                el(doc, 'td', null, [nameButton(e)]), el(doc, 'td', { class: 'cf-c-size', text: '—' }),
                el(doc, 'td', { class: 'cf-c-time', text: e.time ? fmtTime(e.time) : '' }), el(doc, 'td', { class: 'cf-c-state' }), el(doc, 'td', { class: 'cf-c-acts' })
            ]);
        }

        function rowFile(e) {
            var state = e.pending ? ['pend', '等储存端收回'] : st.kind === 'project' ? ['mir', '云端副本'] : ['', ''];
            var acts = el(doc, 'td', { class: 'cf-c-acts' });
            if (previewKind(e.name, e.size) !== 'none') {
                var view = el(doc, 'button', { class: 'cf-btn', type: 'button', text: '查看' });
                view.addEventListener('click', function () { openPreview(st.entries.indexOf(e)); });
                acts.appendChild(view);
            }
            acts.appendChild(el(doc, 'a', { class: 'cf-btn pri', href: fileUrl(st, base, e, false), download: e.name }, [el(doc, 'i', { class: 'bi bi-download', 'aria-hidden': 'true' }), '下载']));
            return el(doc, 'tr', { class: 'cf-row' }, [
                el(doc, 'td', null, [nameButton(e)]),
                el(doc, 'td', { class: 'cf-c-size', text: fmtSize(e.size) }),
                el(doc, 'td', { class: 'cf-c-time', text: fmtTime(e.time) }),
                el(doc, 'td', { class: 'cf-c-state' }, [el(doc, 'span', { class: 'cf-state ' + state[0], text: state[1], title: e.by ? '由 ' + e.by + ' 上传' : '' })]),
                acts
            ]);
        }

        function showEmpty(icon, title, text) {
            E.empty.hidden = false;
            clear(E.empty);
            E.empty.appendChild(el(doc, 'i', { class: 'bi ' + icon, 'aria-hidden': 'true' }));
            E.empty.appendChild(el(doc, 'b', { text: title }));
            if (text) { E.empty.appendChild(el(doc, 'span', { text: text })); }
        }

        function renderLoading(title) {
            clear(E.body);
            E.more.hidden = E.zip.hidden = true;
            E.count.textContent = '';
            showEmpty('bi-hourglass-split', title, '');
        }

        function showError(e, retry) {
            clear(E.body);
            E.more.hidden = true;
            E.count.textContent = '';
            var msg = (e && e.message) || '云端暂时不可用';
            if (e && (e.code === 'CLOUD_OFF' || e.code === 'CLOUD_LOCKED' || e.code === 'FORBIDDEN')) { showEmpty('bi-lock', '暂时不能查看', msg); }
            else { showEmpty('bi-cloud-slash', '读取失败', msg); }
            var b = el(doc, 'button', { class: 'u-btn sm', type: 'button', text: '重试' });
            b.addEventListener('click', retry);
            E.empty.appendChild(b);
        }

        // ---------------------------------------------------------------- 预览
        function openPreview(index) {
            var entry = st.entries[index];
            if (!entry || entry.isDir) { return; }
            modal.entries = st.entries.filter(function (e) { return !e.isDir; });
            modal.index = modal.entries.indexOf(entry);
            modal.open = true;
            E.modal.hidden = false;
            doc.documentElement.classList.add('cf-lock');
            renderPreview();
            E.modalClose.focus();
        }

        function closePreview() {
            modal.open = false;
            dropUrl();
            E.modal.hidden = true;
            doc.documentElement.classList.remove('cf-lock');
            clear(E.modalBody);
        }

        function dropUrl() {
            if (modal.url) { URL.revokeObjectURL(modal.url); modal.url = ''; }
        }

        function renderPreview() {
            var e = modal.entries[modal.index];
            dropUrl();
            clear(E.modalBody);
            E.modalTitle.textContent = e.name;
            E.modalTitle.title = e.name;
            E.modalMeta.textContent = fmtSize(e.size) + (e.time ? ' · ' + fmtTime(e.time) : '') + (e.by ? ' · ' + e.by : '');
            var dl = fileUrl(st, base, e, false), inl = fileUrl(st, base, e, true);
            E.modalDownload.href = dl;
            E.modalDownload.setAttribute('download', e.name);
            E.modalPrev.disabled = modal.index <= 0;
            E.modalNext.disabled = modal.index >= modal.entries.length - 1;
            var kind = previewKind(e.name, e.size);
            E.modalOpen.hidden = kind === 'text' || kind === 'none';
            E.modalOpen.href = inl;
            if (kind === 'none') {
                E.modalBody.appendChild(el(doc, 'div', { class: 'cf-nopreview' }, [
                    el(doc, 'i', { class: 'bi bi-file-earmark-lock', 'aria-hidden': 'true' }),
                    el(doc, 'b', { text: '这个格式不能在线查看' }),
                    el(doc, 'span', { text: '点「下载」保存到电脑后用对应的软件打开。' })
                ]));
                return;
            }
            if (kind === 'text') {
                // 文本走下载地址取回来，按纯文本显示；HTML、XML 也只是显示源码，不会被当成页面执行
                var pre = el(doc, 'pre', { text: '正在读取…' });
                E.modalBody.appendChild(pre);
                fetcher(dl, { credentials: 'same-origin' }).then(function (r) { if (!r.ok) { throw new Error('bad'); } return r.text(); })
                    .then(function (t) { if (modal.open) { pre.textContent = t.length > 200000 ? t.slice(0, 200000) + '\n\n…（内容过长，只显示前面一部分）' : t; } })
                    .catch(function () { pre.textContent = '读取失败，请下载后再查看。'; });
                return;
            }
            renderMedia(kind, inl, e, false);
        }

        /** 图片 / PDF / 视频 / 音频走内联地址。加载不了（比如网关没透传类型）且是图片或 PDF、文件不大时，取到内存再用 Blob 显示。 */
        function renderMedia(kind, url, e, fallback) {
            var node = kind === 'image' ? el(doc, 'img', { alt: e.name })
                : kind === 'video' ? el(doc, 'video', { controls: true, preload: 'metadata' })
                : kind === 'audio' ? el(doc, 'audio', { controls: true, preload: 'metadata' })
                : el(doc, 'iframe', { title: e.name });
            var loading = kind === 'pdf' ? null : el(doc, 'div', { class: 'cf-nopreview', text: '正在加载…' });
            var holder = el(doc, 'div', { class: 'cf-media' });
            node.hidden = true;
            holder.appendChild(node);
            if (loading) { holder.appendChild(loading); }
            E.modalBody.appendChild(holder);
            var current = function () { return modal.open && modal.entries[modal.index] === e; };
            function show() { if (loading) { loading.hidden = true; } node.hidden = false; }
            function fail() {
                if (!fallback && (kind === 'image' || kind === 'pdf') && e.size <= BLOB_MAX) {
                    fetcher(url, { credentials: 'same-origin' }).then(function (r) { if (!r.ok) { throw new Error('bad'); } return r.blob(); })
                        .then(function (b) {
                            if (!current()) { return; }
                            dropUrl();
                            modal.url = URL.createObjectURL(new Blob([b], { type: MIME[ext(e.name)] || '' }));
                            clear(E.modalBody);
                            renderMedia(kind, modal.url, e, true);
                        })
                        .catch(function () { if (current()) { failed(holder, loading); } });
                    return;
                }
                failed(holder, loading);
            }
            node.addEventListener('load', show);
            if (kind === 'pdf') { node.src = url; return; }
            node.addEventListener('loadedmetadata', show);
            node.addEventListener('error', fail);
            node.src = url;
        }

        function failed(holder, loading) {
            if (loading) { loading.hidden = true; }
            holder.appendChild(el(doc, 'div', { class: 'cf-nopreview' }, [el(doc, 'b', { text: '无法在线显示' }), el(doc, 'span', { text: '点「下载」保存到电脑后查看。' })]));
        }

        // ---------------------------------------------------------------- 事件
        E.license.addEventListener('change', function () {
            if (searchTimer) { clearTimeout(searchTimer); }
            closePreview();
            st.license = E.license.value; st.kind = 'project'; st.share = ''; st.status = null;
            st.project = ''; st.category = ''; st.segs = []; st.query = ''; st.snapshot = '';
            st.entries = []; st.offset = 0; st.hasMore = false; st.retain = false;
            E.search.value = '';
            E.meta.hidden = E.notice.hidden = E.zipLine.hidden = true;
            clear(E.nav);
            renderToolbar();
            renderCrumb();
            loadStatus();
        });
        E.project.addEventListener('change', function () { st.project = E.project.value; st.category = ''; st.segs = []; st.query = ''; E.search.value = ''; renderToolbar(); renderCrumb(); loadList(true); });
        E.search.addEventListener('input', function () {
            if (searchTimer) { clearTimeout(searchTimer); }
            var v = E.search.value.trim();
            searchTimer = setTimeout(function () { if (v !== st.query) { st.query = v; renderCrumb(); loadList(true); } }, 300);
        });
        E.more.addEventListener('click', function () { loadList(false); });
        E.zip.addEventListener('click', zipFolder);
        E.modalClose.addEventListener('click', closePreview);
        E.modal.addEventListener('click', function (ev) { if (ev.target === E.modal) { closePreview(); } });
        E.modalPrev.addEventListener('click', function () { if (modal.index > 0) { modal.index--; renderPreview(); } });
        E.modalNext.addEventListener('click', function () { if (modal.index < modal.entries.length - 1) { modal.index++; renderPreview(); } });
        doc.addEventListener('keydown', function (ev) {
            if (!modal.open) { return; }
            if (ev.key === 'Escape') { closePreview(); }
            else if (ev.key === 'ArrowLeft' && modal.index > 0) { modal.index--; renderPreview(); }
            else if (ev.key === 'ArrowRight' && modal.index < modal.entries.length - 1) { modal.index++; renderPreview(); }
        });

        // ---------------------------------------------------------------- 启动：下拉里有储存端就直接读；没有再问一次（刚被批准的情况）
        if (!options(E.license).length && opts.licenses) { fillLicenses(opts.licenses); }
        function start() {
            var list = options(E.license);
            if (!list.length) { showNoStorage(); return; }
            st.license = E.license.value || list[0].getAttribute('value');
            loadStatus();
        }
        function loadLicenses() {
            renderLoading('正在读取储存端…');
            return api({ op: 'licenses' }, nextRead()).then(function (d) {
                fillLicenses(d.licenses);
                start();
            }).catch(function (e) { showError(e, loadLicenses); });
        }
        if (options(E.license).length) { start(); }
        else { loadLicenses(); }

        return {
            state: st, elements: E,
            refresh: loadStatus, selectShare: selectShare, openPreview: openPreview, closePreview: closePreview
        };
    }

    global.XTCloudFiles = { mount: mount, previewKind: previewKind, fmtSize: fmtSize, fmtTime: fmtTime, crumbParts: crumbParts };
    if (typeof module !== 'undefined' && module.exports) { module.exports = global.XTCloudFiles; }
})(typeof window !== 'undefined' ? window : this);
