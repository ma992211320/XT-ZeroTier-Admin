/* 后台「项目云端 › 云端文件」（/admin/project-cloud#files）。只读：管理员按客户的目录结构浏览 COS 上的文件，
 * 查看 / 下载 / 打包，对账、清理孤儿对象。所有来自服务器的文字都用 textContent 写进页面，不拼 HTML。
 * 不用 ?. 和 ??：tests/projects 里的界面测试跑在 node 12 上。 */
(function (global) {
    'use strict';

    var INLINE = { jpg: 1, jpeg: 1, png: 1, gif: 1, webp: 1, avif: 1, bmp: 1, mp4: 1, webm: 1, mp3: 1, m4a: 1, wav: 1, ogg: 1, pdf: 1 };   // 和服务端的内联白名单一致（ProjectCloudService::$inlineTypes）；HTML / SVG 能带脚本，不在此列
    var MODE = { test: '测试名单', member: '会员', grace: '会员过期', paid: '会员过期', none: '未开通' };
    var UNCATEGORIZED = '（未分类）';

    function ext(name) { var m = /\.([a-z0-9]+)$/i.exec(String(name || '')); return m ? m[1].toLowerCase() : ''; }
    function canInline(name) { return !!INLINE[ext(name)]; }
    function pad(n) { return (n < 10 ? '0' : '') + n; }
    function mix(a, b) { var out = {}; [a, b].forEach(function (o) { for (var k in o) { out[k] = o[k]; } }); return out; }

    function fmtSize(b) {
        b = Number(b) || 0;
        var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
        while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
        return (i === 0 ? b : b.toFixed(1)) + ' ' + u[i];
    }
    function fmtNum(n) { return String(Number(n) || 0).replace(/\B(?=(\d{3})+(?!\d))/g, ','); }

    /** unix 秒或 'YYYY-MM-DD HH:MM:SS' → 'YYYY-MM-DD HH:MM' */
    function fmtTime(v) {
        if (!v) { return ''; }
        if (/^\d{1,12}$/.test(String(v))) {
            var d = new Date(Number(v) * 1000);
            return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
        }
        return String(v).slice(0, 16);
    }
    /** 'YYYY-MM-DD HH:MM:SS' → 'MM-DD HH:MM' */
    function fmtClock(v) { v = String(v || ''); return /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(v) ? v.slice(5, 16) : v; }

    // ---------------------------------------------------------------- 节点
    // 节点：{ kind: scan|project, share, level: 0~3, project, category, rel, label, parent }。
    // 扫描共享用 share + rel（共享里的路径）寻址；项目共享是 共享 › 项目 › 分类 › 文件夹，用 share + level + project + category + rel 寻址
    // （level 说明是哪一层，因为「（未分类）」的分类是空串，光看 category 分不清项目和分类）。

    function nodeQuery(n) {
        if (n.kind === 'scan') { return { kind: 'scan', share_id: n.share, path: n.rel }; }
        return { kind: 'project', share_id: n.share, level: n.level, project_id: n.project, category: n.category, rel: n.rel };
    }
    function nodeKey(n) { return n.kind + '|' + n.share + '|' + (n.kind === 'scan' ? n.rel : [n.level, n.project, n.category, n.rel].join('/')); }
    function shareNode(sh) { return { kind: sh.kind, share: sh.id, level: 0, project: '', category: '', rel: '', label: sh.name, parent: null }; }
    /** 接口返回的下一层（children 里的一项）变成节点。 */
    function childNode(parent, c) {
        var base = { label: c.label, rel: c.path, parent: parent, stat: c };
        if (parent.kind === 'scan') { return mix(base, { kind: 'scan', share: parent.share, level: 3, project: '', category: '' }); }
        return mix(base, { kind: 'project', share: parent.share, level: parent.level + 1, project: c.project_id, category: c.category });
    }
    function chain(n) { var out = []; for (var x = n; x; x = x.parent) { out.unshift(x); } return out; }
    /** 节点在共享里的完整路径（面包屑上各级的名字），共享自己是没有的。 */
    function nodePath(n) { var c = chain(n); return c.slice(1).map(function (x) { return x.label; }).join('/'); }
    function canZip(n) { return !!n && (n.kind === 'scan' ? n.rel !== '' : n.level === 3); }

    /** 文件在共享里的路径：扫描共享的文件带所在目录 path；项目共享的文件按当前节点拼。 */
    function filePath(share, n, f) {
        if (n.kind === 'scan') { return share.name + '/' + (f.path ? f.path + '/' : '') + f.name; }
        var c = chain(n), parts = c.slice(1).map(function (x) { return x.label; });
        // 搜索只对扫描共享开放，所以项目共享的文件一定在当前节点里
        return [share.name].concat(parts, [f.name]).join('/');
    }

    /** 排序：文件夹在前；同一列内按 key 排，默认各按名字。 */
    function sortRows(rows, sort) {
        var key = sort && sort.key, dir = sort && sort.dir < 0 ? -1 : 1;
        var val = function (r) {
            if (key === 'size') { return r.bytes; }
            if (key === 'time') { return r.time; }
            if (key === 'count') { return r.isDir ? r.count : r.bytes; }
            return r.name;
        };
        return rows.slice().sort(function (a, b) {
            if (a.isDir !== b.isDir) { return a.isDir ? -1 : 1; }
            var x = val(a), y = val(b), c = typeof x === 'string' ? (x < y ? -1 : x > y ? 1 : 0) : (x || 0) - (y || 0);
            return c * dir || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);
        });
    }

    function fileUrl(base, lid, n, f, inline) {
        return base + (inline ? '/inline' : '/file') + '?license_id=' + encodeURIComponent(lid) + '&kind=' + n.kind + '&file_id=' + encodeURIComponent(f.id);
    }

    // ---------------------------------------------------------------- 页面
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
        var kids = children === null || children === undefined ? [] : (Array.isArray(children) ? children : [children]);   // 单个节点也行
        kids.forEach(function (c) {
            if (c === null || c === undefined || c === false) { return; }
            n.appendChild(typeof c === 'string' ? doc.createTextNode(c) : c);
        });
        return n;
    }
    function clear(node) { while (node.firstChild) { node.removeChild(node.firstChild); } }
    function icon(doc, name) { return el(doc, 'i', { class: 'bi ' + name, 'aria-hidden': 'true' }); }
    function fileIcon(doc, name) {
        var e = ext(name);
        if (INLINE[e] && ['mp4', 'webm', 'mp3', 'm4a', 'wav', 'ogg'].indexOf(e) === -1 && e !== 'pdf') { return icon(doc, 'bi-file-earmark-image img'); }
        if (e === 'pdf') { return icon(doc, 'bi-file-earmark-pdf'); }
        if (['mp4', 'webm'].indexOf(e) !== -1) { return icon(doc, 'bi-file-earmark-play'); }
        if (['mp3', 'm4a', 'wav', 'ogg'].indexOf(e) !== -1) { return icon(doc, 'bi-file-earmark-music'); }
        if (['zip', 'rar', '7z', 'gz', 'tar'].indexOf(e) !== -1) { return icon(doc, 'bi-file-earmark-zip'); }
        return icon(doc, 'bi-file-earmark');
    }

    function mount(root, opts) {
        opts = opts || {};
        var doc = opts.document || root.ownerDocument || document;
        var fetcher = opts.fetch || function (url, init) { return global.fetch(url, init); };
        var copier = opts.copy || null;
        var ask = opts.confirm || function (message) { return global.confirm(message); };
        var showTab = opts.showTab || null;
        var readUsage = opts.readUsage || null;
        var base = root.getAttribute('data-acf-base') || '/admin/project-cloud';
        var csrf = root.getAttribute('data-acf-csrf') || '';

        var st = { license: '', loaded: false, summary: null, statsAt: {}, node: null, info: null, childNodes: [], files: [], query: '', offset: 0, hasMore: false,
                   kids: {}, open: {}, loading: {}, filter: '', sort: { key: '', dir: 1 }, rec: null, recSel: {}, fromSummary: false };
        var seq = 0, searchTimer = null, sayTimer = null, zipping = false, zipFrame = null, recRunning = false;

        // ---------------------------------------------------------------- 骨架
        var E = {};
        E.license = doc.getElementById('acfLicense') || el(doc, 'select', { id: 'acfLicense', class: 'form-select form-control-sm acf-select', 'aria-label': '储存端' });
        E.search = el(doc, 'input', { class: 'form-control form-control-sm', type: 'search', placeholder: '搜索文件名（含下级）', 'aria-label': '搜索文件名', autocomplete: 'off' });
        E.searchWrap = el(doc, 'div', { class: 'acf-search', hidden: true }, [icon(doc, 'bi-search'), E.search]);
        E.filter = el(doc, 'input', { class: 'form-control form-control-sm', type: 'search', placeholder: '筛选目录', 'aria-label': '筛选目录', autocomplete: 'off' });
        E.statsAt = el(doc, 'span', { class: 'acf-at' });
        E.refresh = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button' }, [icon(doc, 'bi-arrow-repeat'), ' 刷新统计']);
        E.recBtn = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button' }, [icon(doc, 'bi-collection'), ' 对账']);
        E.recHint = el(doc, 'button', { class: 'btn btn-sm btn-link-plain', type: 'button', hidden: true });
        E.status = el(doc, 'span', { class: 'acf-status', role: 'status', 'aria-live': 'polite' });
        E.dot = el(doc, 'i', { class: 'acf-dot' });
        E.online = el(doc, 'span');
        E.quotaBar = el(doc, 'i');
        // 下面的元素都留着自己用，不按 children 的序号去找：浏览器里 children 不含文字节点，夹在中间的文字会让序号错位
        E.usedText = el(doc, 'b');
        E.quotaText = el(doc, 'span');
        E.quota = el(doc, 'span', { class: 'acf-quota' }, [el(doc, 'span', { class: 'acf-quota-lab', text: '云端占用 ' }), E.usedText, ' / ', E.quotaText, el(doc, 'div', { class: 'acf-quota-bar' }, [E.quotaBar])]);
        E.mode = el(doc, 'span', { class: 'pa-badge' });
        E.notice = el(doc, 'div', { class: 'pa-muted' });
        E.shares = el(doc, 'div', { class: 'acf-shares', 'aria-label': '共享' });
        E.tree = el(doc, 'div', { class: 'acf-tree-body', role: 'tree', 'aria-label': '目录' });
        E.treeFoot = el(doc, 'div', { class: 'acf-tree-foot', text: '选一台储存端后，这里按 共享 → 项目 → 分类 → 文件夹 显示，点开才加载下一层' });
        E.crumb = el(doc, 'div', { class: 'acf-crumb', 'aria-label': '当前路径' });
        E.zipText = el(doc, 'span', { text: '打包下载' });
        E.zip = el(doc, 'button', { class: 'btn btn-sm btn-primary acf-zip', type: 'button', hidden: true, title: '把这个文件夹里的文件打成一个 zip 下载（只有里面没有子文件夹的末端文件夹能打）' }, [icon(doc, 'bi-file-earmark-zip'), ' ', E.zipText]);
        E.zipNote = el(doc, 'span', { role: 'status' });
        E.zipLine = el(doc, 'div', { class: 'acf-note', hidden: true }, [E.zipNote]);
        E.syncText = el(doc, 'span');
        E.syncFill = el(doc, 'i');
        E.syncBar = el(doc, 'div', { class: 'acf-sync-bar', hidden: true }, [E.syncFill]);
        E.sync = el(doc, 'div', { class: 'acf-sync', hidden: true }, [E.syncText, E.syncBar]);
        E.head = el(doc, 'thead');
        E.body = el(doc, 'tbody');
        E.empty = el(doc, 'div', { class: 'acf-empty', role: 'status', hidden: true });
        E.more = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button', text: '加载更多', hidden: true });
        E.count = el(doc, 'span');
        E.rec = el(doc, 'div', { class: 'acf-rec', hidden: true });
        E.top = el(doc, 'div', { class: 'acf-top' }, [
            E.license, E.searchWrap, E.status,
            E.statsAt, E.refresh, E.recBtn, E.recHint
        ]);
        E.sum = el(doc, 'div', { class: 'acf-sum', hidden: true }, [
            el(doc, 'span', null, [E.dot, E.online]), E.quota, E.mode, E.notice, E.shares
        ]);
        E.main = el(doc, 'section', { class: 'acf-main', 'aria-label': '文件列表' }, [
            el(doc, 'div', { class: 'acf-crumb-row' }, [E.crumb, E.zip]),
            E.zipLine, E.sync,
            el(doc, 'div', { class: 'acf-list-wrap' }, [el(doc, 'table', { class: 'acf-table' }, [E.head, E.body]), E.empty]),
            el(doc, 'div', { class: 'acf-foot' }, [E.more, E.count])
        ]);
        clear(root);
        root.appendChild(el(doc, 'div', { class: 'acf' }, [
            E.top, E.sum,
            el(doc, 'div', { class: 'acf-split' }, [
                el(doc, 'aside', { class: 'acf-tree', 'aria-label': '目录树' }, [el(doc, 'div', { class: 'acf-filter' }, [icon(doc, 'bi-search'), E.filter]), E.tree, E.treeFoot]),
                E.main
            ]),
            E.rec
        ]));

        // ---------------------------------------------------------------- 接口
        function api(body) {
            body.license_id = st.license;
            return fetcher(base + '/files', {
                method: 'POST', credentials: 'same-origin',
                headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
                body: JSON.stringify(body)
            }).then(function (r) {
                return r.json().then(function (j) {
                    if (!j || !j.ok) { throw { code: j && j.code, message: (j && j.message) || '云端暂时不可用', status: r.status }; }
                    return j.data;
                });
            });
        }
        function say(text, kind) {
            clearTimeout(sayTimer);
            E.status.className = 'acf-status' + (kind ? ' ' + kind : '');
            E.status.textContent = text || '';
            if (text) { sayTimer = setTimeout(function () { E.status.textContent = ''; }, 5000); }
        }
        function shares() { return (st.summary && st.summary.shares) || []; }
        function shareOf(n) { return n ? shares().filter(function (s) { return s.id === n.share && s.kind === n.kind; })[0] || null : null; }
        function browsable() { return shares().filter(function (s) { return s.state !== 'off' && s.state !== 'waiting'; }); }
        function isCur(n) { return st.node && nodeKey(st.node) === nodeKey(n); }

        function wipeShare(kind, id) {
            var prefix = kind + '|' + id + '|';
            for (var k in st.kids) { if (k.indexOf(prefix) === 0) { delete st.kids[k]; } }
            for (var k2 in st.open) { if (k2.indexOf(prefix) === 0) { delete st.open[k2]; } }
        }

        // ---------------------------------------------------------------- 概要
        function loadSummary(refreshUsage) {
            var my = ++seq;
            var currentSummary;
            var option = E.license.options[E.license.selectedIndex];
            var usage = option ? option.getAttribute('data-acf-used') : null;
            st.info = null;
            renderLoading('正在读取共享和云端统计…');
            return api({ op: 'summary', include_usage: refreshUsage === true || (usage === null && !readUsage) }).then(function (s) {
                if (my !== seq) { return; }
                if (s.license.used === null && usage !== null) {
                    s.license.used = Number(usage);
                } else if (option && s.license.used != null) {
                    option.setAttribute('data-acf-used', String(s.license.used));
                }
                // 统计重算过的共享，目录树里缓存的下一层作废
                s.shares.forEach(function (sh) {
                    if (st.statsAt[sh.id] !== sh.stats_at) { wipeShare(sh.kind, sh.id); }
                    st.statsAt[sh.id] = sh.stats_at;
                });
                st.summary = currentSummary = s;
                renderSummary();
                var sh = shareOf(st.node);
                if (!sh || sh.state === 'off' || sh.state === 'waiting') {
                    var first = browsable()[0];
                    if (!first) {
                        st.node = null;
                        st.query = '';
                        E.search.value = '';
                        E.searchWrap.hidden = true;
                        renderTree();
                        renderCrumb();
                        return renderNothing();
                    }
                    var p = select(shareNode(first));
                    st.fromSummary = true;   // 这个节点是概要选出来的：它列不出来就是真出问题了，不能再回到概要重来（会没完没了）
                    return p;
                }
                renderTree();
                st.fromSummary = true;   // 下面的列表再报「目录没了」就是真出问题了，不能再回到概要重来（会没完没了）
                return loadList(true);
            }).then(function () {
                if (!currentSummary || currentSummary !== st.summary) { return; }
                refreshScanProgress(currentSummary);
                if (readUsage && currentSummary.license.used === null) {
                    readUsage(currentSummary.license.id).then(function (value) {
                        if (currentSummary !== st.summary || currentSummary.license.used !== null || value == null) { return; }
                        currentSummary.license.used = value;
                        renderSummary();
                    }).catch(function () {});
                }
            }).catch(function (e) {
                if (my === seq) { showError(e, function () { loadSummary(refreshUsage); }); }
            });
        }

        // 文件列表先显示；按共享补上实时同步进度，不用可能过期的目录统计代替。
        function refreshScanProgress(summary) {
            var scans = summary.shares.filter(function (sh) { return sh.kind === 'scan' && sh.state === 'syncing'; });
            if (!scans.length) { return; }
            var expected = Object.create(null);
            scans.forEach(function (sh) {
                expected[sh.id] = { share: sh, snapshot: sh.snapshot, state: sh.state, done: sh.files_done, total: sh.expected_files };
            });
            api({ op: 'progress' }).then(function (data) {
                if (summary !== st.summary || !data || !Array.isArray(data.scan_progress)) { return; }
                var updated = false;
                data.scan_progress.forEach(function (progress) {
                    var saved = expected[progress.id];
                    if (!saved) { return; }
                    var sh = saved.share;
                    if (progress.snapshot !== saved.snapshot || sh.snapshot !== saved.snapshot || sh.state !== saved.state ||
                        sh.files_done !== saved.done || sh.expected_files !== saved.total) { return; }
                    sh.state = progress.state;
                    sh.files_done = progress.files_done;
                    sh.expected_files = progress.files_total;
                    updated = true;
                });
                if (updated) { renderSummary(); renderTree(); renderSync(); }
            }).catch(function () {});   // 读不到进度时仍可以正常浏览文件。
        }

        function renderSummary() {
            var s = st.summary, l = s.license, on = l.online === true;
            E.sum.hidden = false;
            E.dot.className = 'acf-dot ' + (on ? 'on' : 'off');
            E.online.textContent = on ? '储存端在线' : '储存端离线' + (l.storage_seen_at ? '，最后在线 ' + fmtTime(l.storage_seen_at) : '');
            E.online.title = '机主 ' + l.username + (l.storage_version ? ' · 储存端版本 ' + l.storage_version : '');
            E.usedText.textContent = l.used == null ? '—' : fmtSize(l.used);
            E.quotaText.textContent = l.quota > 0 ? fmtSize(l.quota) : '不限';
            var pct = l.quota > 0 ? Math.min(100, Math.round(l.used / l.quota * 100)) : 0;
            E.quotaBar.style.width = pct + '%';
            E.quotaBar.className = pct >= 90 ? 'hot' : '';
            E.quota.title = l.used != null && l.quota > 0 ? '已用 ' + pct + '%' : '';
            var mode = MODE[l.mode] || l.mode || '';
            E.mode.textContent = mode;
            E.mode.className = 'pa-badge' + (l.mode === 'test' || l.mode === 'member' ? ' ok' : l.mode === 'none' ? '' : ' warn');
            E.mode.title = l.mode === 'paid' && l.download ? '机主付费解锁过取回' : '';
            E.notice.textContent = l.notice || '';
            E.notice.hidden = !l.notice;
            E.notice.title = l.notice || '';
            var at = '';
            clear(E.shares);
            s.shares.forEach(function (sh) {
                var off = sh.state === 'off' || sh.state === 'waiting';
                var b = el(doc, 'button', { class: 'acf-chip' + (isCur(shareNode(sh)) ? ' is-on' : ''), type: 'button', disabled: off,
                    title: off ? '这个共享还没有可以看的清单' : fmtNum(sh.files) + ' 个文件' + (sh.stats_at ? '，统计于 ' + fmtTime(sh.stats_at) : '') });
                b.appendChild(icon(doc, sh.kind === 'scan' ? 'bi-hdd-network scan' : 'bi-folder2-open share'));
                b.appendChild(el(doc, 'span', { text: sh.name }));
                if (sh.error) { b.appendChild(el(doc, 'span', { class: 'pa-badge bad', text: '统计失败' })); b.title = sh.error; }
                else if (sh.state === 'syncing') {
                    var progress = sh.files_done == null ? '' : ' ' + fmtNum(sh.files_done) + (sh.expected_files ? ' / ' + fmtNum(sh.expected_files) : '');
                    b.appendChild(el(doc, 'span', { class: 'pa-badge warn', text: '同步中' + progress }));
                }
                else if (sh.state === 'waiting') { b.appendChild(el(doc, 'span', { class: 'pa-badge', text: '等待同步' })); }
                else if (sh.kind === 'project') { b.appendChild(el(doc, 'span', { class: 'pa-muted', text: sh.projects + ' 个项目' })); }
                if (!off) { b.appendChild(el(doc, 'span', { class: 'pa-muted', text: fmtSize(sh.bytes) })); }
                if (!off) { b.addEventListener('click', function () { select(shareNode(sh)); }); }
                E.shares.appendChild(b);
                if (sh.stats_at > at) { at = sh.stats_at; }
            });
            E.statsAt.textContent = at ? '统计于 ' + fmtClock(at) : '还没有统计';
            E.searchWrap.hidden = !st.node || st.node.kind !== 'scan';
        }

        function updateShareFromList(n, data) {
            var share = shareOf(n);
            if (!share) { return; }
            if (n.kind === 'scan') {
                var snapshot = data.node.snapshot;
                if (share.snapshot !== snapshot || !data.syncing) { share.files_done = null; }
                share.snapshot = snapshot;
                share.state = data.syncing ? 'syncing' : 'active';
                if (data.syncing) {
                    if (data.files_done != null) { share.files_done = data.files_done; }
                    share.expected_files = data.files_total;
                }
            }
            var stats = data.node;
            if (n.parent || !stats || !stats.computed_at) { return; }
            if (share.stats_at !== stats.computed_at) {
                wipeShare(n.kind, n.share);
                st.open[nodeKey(n)] = true;
                st.statsAt[n.share] = stats.computed_at;
                share.stats_at = stats.computed_at;
            }
            share.files = stats.files;
            share.dirs = stats.dirs;
            share.bytes = stats.bytes;
            share.newest = stats.newest;
        }

        // ---------------------------------------------------------------- 目录树
        function treeHit(n, f, memo) {
            var k = nodeKey(n);
            if (memo[k] !== undefined) { return memo[k]; }
            var hit = n.label.toLowerCase().indexOf(f) !== -1 || (st.kids[k] || []).some(function (c) { return treeHit(c, f, memo); });
            memo[k] = hit;
            return hit;
        }

        function renderTree() {
            clear(E.tree);
            var f = st.filter.trim().toLowerCase(), memo = {};
            var count = 0;
            function kids(n, depth) {
                var k = nodeKey(n);
                if (!st.open[k] && !(f && treeHit(n, f, memo))) { return; }
                (st.kids[k] || []).forEach(function (c) {
                    if (f && !treeHit(c, f, memo)) { return; }
                    E.tree.appendChild(treeRow(c, depth));
                    count++;
                    kids(c, depth + 1);
                });
            }
            shares().forEach(function (sh) {
                var n = shareNode(sh);
                if (f && !treeHit(n, f, memo)) { return; }
                E.tree.appendChild(treeRow(n, 0, sh));
                count++;
                kids(n, 1);
            });
            E.treeFoot.textContent = count ? (f ? '显示名称含「' + st.filter.trim() + '」的目录（只在前面的目录已展开的部分里找）' : '点名称进入，点箭头只展开下一层；每个目录后面的数字是合计大小（含子文件夹）') : '';
        }

        /** 目录树的一行。$share 有值就是共享自己（大小、状态取概要里的）；锁定 = 还没开始同步或没开云端，不能点。 */
        function treeRow(n, depth, share) {
            var k = nodeKey(n), isOpen = !!st.open[k], busy = !!st.loading[k];
            var stat = share || n.stat || {};
            var locked = !!share && (share.state === 'waiting' || share.state === 'off');
            // 共享总可以展开；别的节点看统计里的子目录数
            var hasKids = !locked && (!!share || (stat.dirs || 0) > 0);
            var tw = el(doc, 'button', { class: 'acf-tw' + (isOpen ? ' open' : '') + (busy ? ' busy' : ''), type: 'button', disabled: !hasKids,
                'aria-label': isOpen ? '收起' : '展开', 'aria-expanded': hasKids ? (isOpen ? 'true' : 'false') : null }, [icon(doc, busy ? 'bi-arrow-repeat' : 'bi-chevron-right')]);
            if (hasKids) { tw.addEventListener('click', function () { toggle(n); }); }
            var lab = el(doc, 'button', { class: 'acf-lab', type: 'button', disabled: locked,
                title: locked ? '这个共享还没有可以看的清单' : fmtNum(stat.files || 0) + ' 个文件，' + fmtSize(stat.bytes || 0) + (share && share.stats_at ? '，统计于 ' + fmtTime(share.stats_at) : '') }, [
                icon(doc, share ? (n.kind === 'scan' ? 'bi-hdd-network scan' : 'bi-folder2-open share') : 'bi-folder-fill'),
                el(doc, 'span', { class: 't', text: n.label })]);
            if (share && share.state === 'syncing') { lab.appendChild(el(doc, 'span', { class: 'pa-badge warn', text: '同步中' })); }
            if (share && share.state === 'waiting') { lab.appendChild(el(doc, 'span', { class: 'pa-badge', text: '等待同步' })); }
            if (share && share.error) { lab.appendChild(el(doc, 'span', { class: 'pa-badge bad', text: '统计失败' })); }
            if (!locked) {
                lab.appendChild(el(doc, 'span', { class: 's', text: fmtSize(stat.bytes) }));
                lab.addEventListener('click', function () { select(n); });
            }
            return el(doc, 'div', { class: 'acf-row' + (isCur(n) ? ' is-on' : ''), role: 'treeitem', 'aria-level': depth + 1, style: 'padding-left:' + (depth * 16) + 'px' }, [tw, lab]);
        }

        function toggle(n) {
            var k = nodeKey(n);
            if (st.open[k]) { st.open[k] = false; renderTree(); return; }
            st.open[k] = true;
            if (st.kids[k]) { renderTree(); return; }
            st.loading[k] = true;
            renderTree();
            var my = seq;
            api(mix({ op: 'tree' }, nodeQuery(n))).then(function (d) {
                if (my !== seq) { return; }
                st.kids[k] = (d.children || []).map(function (c) { return childNode(n, c); });
                delete st.loading[k];
                renderTree();
            }).catch(function (e) {
                delete st.loading[k];
                st.open[k] = false;
                renderTree();
                if (my === seq) { say((e && e.message) || '读取目录失败', 'bad'); }
            });
        }

        /** 接口返回的下一层存成节点（目录树也用这份缓存）。 */
        function remember(n, children) { var nodes = (children || []).map(function (c) { return childNode(n, c); }); st.kids[nodeKey(n)] = nodes; return nodes; }

        // ---------------------------------------------------------------- 列表
        /** 进入一个节点：清掉搜索，列出它的内容。 */
        function select(n) {
            if (!n) { return; }
            if (st.node && nodeKey(st.node) === nodeKey(n) && !st.query) { st.open[nodeKey(n)] = true; return loadList(true); }
            st.query = '';
            E.search.value = '';
            st.open[nodeKey(n)] = true;
            return openNode(n);
        }

        function openNode(n) {
            var my = ++seq;
            st.node = n;
            st.fromSummary = false;
            st.info = null; st.childNodes = []; st.files = []; st.offset = 0; st.hasMore = false;
            E.zipLine.hidden = true;
            renderSummary();
            renderTree();
            renderCrumb();
            return loadList(true, my);
        }

        function loadList(reset, my) {
            var n = st.node;
            if (!n) { return Promise.resolve(); }
            if (my === undefined) { my = ++seq; }
            if (reset) {
                st.info = null; st.offset = 0; st.files = []; st.childNodes = []; st.hasMore = false; E.zipLine.hidden = true;
                renderLoading('正在读取目录…');
            }
            E.more.disabled = true;
            return api(mix({ op: 'list', query: st.query, offset: st.offset, include_progress: false }, nodeQuery(n))).then(function (d) {
                if (my !== seq) { return; }
                updateShareFromList(n, d);
                st.info = d.node;
                var nodes = remember(n, d.children);
                if (reset) { st.childNodes = nodes; }
                st.files = st.files.concat(d.files || []);
                st.hasMore = !!d.has_more;
                renderAll();
            }).catch(function (e) {
                if (my !== seq) { return; }
                if (e && e.code === 'NOT_FOUND' && !st.fromSummary) {   // 目录没了（换版本）：从概要重新来
                    return loadSummary();
                }
                showError(e, function () { loadList(reset); });
            });
        }

        function renderAll() { renderSummary(); renderTree(); renderCrumb(); renderList(); }

        function renderCrumb() {
            clear(E.crumb);
            var n = st.node;
            if (!n) { return; }
            var c = chain(n);
            c.forEach(function (x, i) {
                if (i > 0) { E.crumb.appendChild(icon(doc, 'bi-chevron-right')); }
                if (i === c.length - 1 && !st.query) { E.crumb.appendChild(el(doc, 'span', { class: 'cur', text: x.label })); return; }
                var b = el(doc, 'button', { type: 'button', text: x.label });
                b.addEventListener('click', function () { select(x); });
                E.crumb.appendChild(b);
            });
            if (st.query) {
                E.crumb.appendChild(el(doc, 'span', { class: 'cur is-link', text: '搜索「' + st.query + '」' }));
                var x = el(doc, 'button', { type: 'button', text: '清除搜索' });
                x.addEventListener('click', function () { st.query = ''; E.search.value = ''; renderCrumb(); loadList(true); });
                E.crumb.appendChild(x);
            }
        }

        function renderListMessage(iconName) {
            clear(E.body);
            clear(E.head);
            E.more.hidden = true;
            E.count.textContent = '';
            E.zip.hidden = true;
            E.sync.hidden = true;
            E.empty.hidden = false;
            clear(E.empty);
            E.empty.appendChild(icon(doc, iconName));
        }

        function renderLoading(message) {
            renderListMessage('bi-arrow-repeat');
            E.empty.appendChild(el(doc, 'span', { text: message }));
        }

        function renderNothing() {
            renderListMessage('bi-cloud-slash');
            E.empty.appendChild(el(doc, 'b', { text: '还没有可以浏览的共享' }));
            E.empty.appendChild(el(doc, 'span', { text: '这台储存端的共享还没开始同步，或没开云端。' }));
        }

        function showError(e, retry) {
            renderListMessage('bi-exclamation-triangle');
            E.empty.appendChild(el(doc, 'b', { text: (e && e.message) || '云端暂时不可用，请稍后再试' }));
            var b = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button', text: '重试' });
            b.addEventListener('click', retry);
            E.empty.appendChild(b);
        }

        function renderSync() {
            var sh = shareOf(st.node);
            E.sync.hidden = !(st.info && sh && sh.state === 'syncing');
            if (E.sync.hidden) { return; }
            var done = sh.files_done, total = sh.expected_files;
            E.syncText.textContent = done == null ? '首次同步中，当前显示已同步的文件。' :
                '首次同步中，现在显示的是已经同步到的部分：' + fmtNum(done) + ' 个文件' + (total ? '，这一轮共 ' + fmtNum(total) + ' 个' : '');
            E.syncBar.hidden = done == null || !total;
            if (!E.syncBar.hidden) { E.syncFill.style.width = Math.min(100, Math.round(done / total * 100)) + '%'; }
        }

        function renderList() {
            var n = st.node, info = st.info, searching = !!st.query;
            clear(E.head);
            clear(E.body);
            renderSync();
            E.zip.hidden = !(info && !searching && info.dirs === 0 && info.files > 0 && canZip(n));
            var folders = searching ? [] : st.childNodes.map(function (c) { return { isDir: true, name: c.label, bytes: c.stat.bytes, count: c.stat.files, dirs: c.stat.dirs, time: c.stat.newest, child: c }; });
            var files = st.files.map(function (f) { return { isDir: false, name: f.name, bytes: f.size, count: f.size, time: f.time, file: f }; });
            // 「内容」只在有下一层文件夹或搜索时出现（搜索时显示文件所在的目录，还是同一列），「状态」只在有要标的文件时出现：把宽度留给名称
            var showCount = searching || folders.length > 0;
            var showState = files.some(function (r) { return stateText(r.file)[0] !== ''; });
            // 表头：点一下按这列排，再点反过来
            var hrow = el(doc, 'tr');
            [['name', '名称'], [showCount ? 'count' : '', searching ? '位置' : '内容'], ['size', '大小'], ['time', searching ? '修改时间' : '最新修改'], [showState ? 'state' : '', '状态'], ['acts', '操作']].forEach(function (col) {
                if (!col[0]) { return; }
                var sortable = col[0] !== 'state' && col[0] !== 'acts' && !(searching && col[0] === 'count');
                var th = el(doc, 'th', { class: 'acf-c-' + col[0] + (sortable ? ' acf-sort' : ''), scope: 'col' }, [col[1]]);
                if (sortable) {
                    if (st.sort.key === col[0]) { th.appendChild(icon(doc, st.sort.dir < 0 ? 'bi-chevron-down' : 'bi-chevron-up')); }
                    th.addEventListener('click', function () {
                        st.sort = { key: col[0], dir: st.sort.key === col[0] ? -st.sort.dir : 1 };
                        renderList();
                    });
                }
                hrow.appendChild(th);
            });
            E.head.appendChild(hrow);
            // 搜索时只列搜到的文件（带所在目录），不再列下一层文件夹
            var rows = sortRows(folders.concat(files), st.sort);
            var share = shareOf(n), bytes = 0, fileCount = 0, folderCount = 0;
            rows.forEach(function (r) {
                bytes += r.bytes || 0;
                if (r.isDir) { folderCount++; } else { fileCount++; }
                E.body.appendChild(r.isDir ? folderRow(share, r, showCount, showState) : fileRow(share, n, r.file, searching, showCount, showState));
            });
            E.empty.hidden = rows.length > 0;
            if (!rows.length) {
                clear(E.empty);
                E.empty.appendChild(icon(doc, 'bi-folder'));
                E.empty.appendChild(el(doc, 'b', { text: searching ? '没有匹配的文件' : info && info.dirs === 0 && info.files > 0 ? '这个文件夹里的文件都还没传完' : '这里还是空的' }));
                E.empty.appendChild(el(doc, 'span', { text: searching ? '换个关键词试试；搜索范围是这个文件夹和它的下级。' : '' }));
            }
            E.more.hidden = !st.hasMore;
            E.more.disabled = false;
            E.count.textContent = (searching ? '找到 ' + fmtNum(st.offset + rows.filter(function (r) { return !r.isDir; }).length) + ' 个文件' + (st.hasMore ? '（还有更多）' : '')
                : fmtNum(folderCount) + ' 个文件夹 · ' + fmtNum(fileCount) + ' 个文件' + (info ? ' · 整个目录合计 ' + fmtNum(info.files) + ' 个文件、' + fmtSize(info.bytes) : ''));
        }

        function folderRow(share, r, showCount, showState) {
            var b = el(doc, 'button', { class: 'acf-name', type: 'button', title: r.name }, [icon(doc, 'bi-folder-fill dir'), el(doc, 'span', { class: 't', text: r.name })]);
            b.addEventListener('click', function () { select(r.child); });
            var go = el(doc, 'button', { class: 'acf-btn', type: 'button' }, [icon(doc, 'bi-chevron-right'), '打开']);
            go.addEventListener('click', function () { select(r.child); });
            var cells = [el(doc, 'td', null, [b])];
            if (showCount) { cells.push(el(doc, 'td', { class: 'acf-c-count', text: fmtNum(r.count) + ' 个文件' + (r.dirs ? ' · ' + fmtNum(r.dirs) + ' 个子文件夹' : '') })); }
            cells.push(el(doc, 'td', { class: 'acf-c-size', text: fmtSize(r.bytes) }), el(doc, 'td', { class: 'acf-c-time', text: fmtTime(r.time) || '—' }));
            if (showState) { cells.push(el(doc, 'td', { class: 'acf-c-state' })); }
            cells.push(el(doc, 'td', { class: 'acf-c-acts' }, [go]));
            return el(doc, 'tr', { class: 'is-dir' }, cells);
        }

        function stateText(f) {
            if (f.ready === false) { return ['还没传完', 'warn']; }
            if (f.pending) { return ['离线传的 · ' + (f.by || ''), '']; }
            return ['', ''];
        }

        function fileRow(share, n, f, searching, showCount, showState) {
            var path = filePath(share, n, f);
            var name = el(doc, 'button', { class: 'acf-name' + (canInline(f.name) ? '' : ' is-text'), type: 'button', title: path }, [fileIcon(doc, f.name), el(doc, 'span', { class: 't', text: f.name })]);
            if (canInline(f.name)) {
                name.addEventListener('click', function () { global.open(fileUrl(base, st.license, n, f, true), '_blank', 'noopener'); });
            }
            var state = stateText(f);
            var acts = [];
            if (canInline(f.name)) { acts.push(el(doc, 'a', { class: 'acf-btn', href: fileUrl(base, st.license, n, f, true), target: '_blank', rel: 'noopener', title: '在新标签页里查看' }, [icon(doc, 'bi-eye'), el(doc, 'span', { class: 't', text: '查看' })])); }
            acts.push(el(doc, 'a', { class: 'acf-btn', href: fileUrl(base, st.license, n, f, false) }, [icon(doc, 'bi-download'), el(doc, 'span', { class: 't', text: '下载' })]));
            var cp = el(doc, 'button', { class: 'acf-btn', type: 'button', title: path }, [icon(doc, 'bi-clipboard'), el(doc, 'span', { class: 't', text: '复制路径' })]);
            cp.addEventListener('click', function () { copyText(path); });
            acts.push(cp);
            var where = el(doc, 'td', { class: 'acf-c-count' });
            if (searching && f.path) {
                // 搜索结果可能在下级目录里：位置可以点进去
                var wrap = el(doc, 'span', { class: 'acf-where' });
                var go = el(doc, 'button', { type: 'button', text: f.path, title: '打开 ' + share.name + '/' + f.path });
                go.addEventListener('click', function () {
                    var segs = f.path.split('/');
                    var node = shareNode(share);
                    segs.forEach(function (s, i) { node = { kind: 'scan', share: share.id, level: 3, project: '', category: '', rel: segs.slice(0, i + 1).join('/'), label: s, parent: node, stat: {} }; });
                    select(node);
                });
                wrap.appendChild(go);
                where.appendChild(wrap);
            }
            var cells = [el(doc, 'td', null, [name])];
            if (showCount) { cells.push(where); }
            cells.push(el(doc, 'td', { class: 'acf-c-size', text: fmtSize(f.size) }), el(doc, 'td', { class: 'acf-c-time', text: fmtTime(f.time) || '—' }));
            if (showState) { cells.push(el(doc, 'td', { class: 'acf-c-state' }, state[0] ? el(doc, 'span', { class: 'acf-state ' + state[1], text: state[0] }) : null)); }
            cells.push(el(doc, 'td', { class: 'acf-c-acts' }, acts));
            return el(doc, 'tr', null, cells);
        }

        function copyText(text) {
            var run = copier || function (t) {
                if (global.navigator && global.navigator.clipboard && global.navigator.clipboard.writeText) { return global.navigator.clipboard.writeText(t); }
                return new Promise(function (resolve, reject) {
                    var ta = el(doc, 'textarea', { style: 'position:fixed;left:-9999px;top:0' });
                    ta.value = t;
                    root.appendChild(ta);
                    var ok = false;
                    try { ta.select(); ok = doc.execCommand('copy'); } catch (e) { ok = false; }
                    root.removeChild(ta);
                    if (ok) { resolve(); } else { reject(new Error('copy')); }
                });
            };
            run(text).then(function () { say('已复制路径', 'ok'); }, function () { say('复制失败：这个浏览器不允许自动复制，请手动选择', 'bad'); });
        }

        // ---------------------------------------------------------------- 打包
        /** 打包当前文件夹：服务器先把 zip 拼好，返回领取地址，再让浏览器去领（nginx 发静态文件，页面不跳走）。 */
        function zipFolder() {
            var n = st.node, info = st.info;
            if (zipping || !info) { return; }
            var q = n.kind === 'scan' ? { kind: 'scan', share_id: n.share, path: n.rel, snapshot: info.snapshot } : { kind: 'project', share_id: n.share, project_id: n.project, category: n.category, rel_dir: n.rel };
            zipping = true;
            E.zip.disabled = true;
            E.zipLine.hidden = true;
            E.zipText.textContent = '正在打包…';
            api(mix({ op: 'zip' }, q)).then(function (d) {
                zipping = false;
                E.zip.disabled = false;
                E.zipText.textContent = '已开始下载';
                setTimeout(function () { E.zipText.textContent = '打包下载'; }, 4000);
                if (zipFrame) { root.removeChild(zipFrame); }
                zipFrame = el(doc, 'iframe', { src: d.url, hidden: true, title: '', tabindex: '-1' });
                root.appendChild(zipFrame);
                setTimeout(function () { if (zipFrame && zipFrame.parentNode === root) { root.removeChild(zipFrame); } zipFrame = null; }, 60000);
            }).catch(function (e) {
                zipping = false;
                E.zip.disabled = false;
                E.zipText.textContent = '打包下载';
                if (e && e.code === 'SCAN_CHANGED') {
                    var reloading = loadList(true);   // 重新列目录会顺手收起提示，所以提示放在它之后
                    E.zipNote.textContent = '目录刚更新过，已经刷新，请再点一次「打包下载」。';
                    E.zipLine.hidden = false;
                    return reloading;
                }
                E.zipNote.textContent = (e && e.message) || '打包没有完成，请稍后再试';
                E.zipLine.hidden = false;
            });
        }

        // ---------------------------------------------------------------- 对账
        /** $keep：重建表格时保留勾选（全选 / 取消全选）。 */
        function renderRec(r, keep) {
            clear(E.rec);
            st.rec = r;
            if (!keep) { st.recSel = {}; }
            E.rec.hidden = !r;
            if (!r) { return; }
            var head = el(doc, 'div', { class: 'acf-rec-head' }, [
                el(doc, 'b', { text: '对账' }),
                el(doc, 'span', { class: 'pa-muted', text: r.at + ' · 用时 ' + fmtNum(r.seconds) + ' 秒 · ' + fmtNum(r.pages) + ' 页' }),
                r.truncated ? el(doc, 'span', { class: 'pa-badge warn', text: '没列完' }) : null
            ]);
            var again = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button', text: '重新对账' });
            again.addEventListener('click', runRec);
            var close = el(doc, 'button', { class: 'btn btn-sm btn-outline', type: 'button', text: '收起' });
            close.addEventListener('click', function () { E.rec.hidden = true; });
            head.appendChild(again);
            head.appendChild(close);
            E.rec.appendChild(head);
            E.rec.appendChild(el(doc, 'div', { class: 'acf-rec-nums' }, [
                num('桶里对象', fmtNum(r.objects), fmtSize(r.bytes), ''),
                num('对得上', fmtNum(r.live), r.pending ? '另有 ' + fmtNum(r.pending) + ' 个等待删除' : '数据库里有记录、可以下载', 'ok'),
                num('孤儿对象', fmtNum(r.extra), fmtSize(r.extra_bytes), r.extra ? 'bad' : 'ok'),
                num('缺失的文件', fmtNum(r.missing), '数据库里有、桶里没有', r.missing ? 'warn' : 'ok')
            ]));
            var sub = '等待删除 ' + fmtNum(r.pending) + ' · 刚出现 ' + fmtNum(r.recent) + '（可能是记录还没到，不算孤儿）· 形状不对 ' + fmtNum(r.other) + '（不处理）';
            if (r.truncated) { sub += ' · 对象太多没列完，以上只是前面一部分'; }
            E.rec.appendChild(el(doc, 'p', { class: 'acf-rec-sub', text: sub }));

            var extra = r.extra_list || [], missing = r.missing_list || [], other = r.other_list || [];
            if (extra.length) {
                // 勾选要删的：selAll 全选；按钮上随时显示选了几个、多大
                var del = el(doc, 'button', { class: 'btn btn-sm btn-danger', type: 'button', disabled: true });
                var renderDel = function () {
                    var ks = extra.filter(function (it) { return st.recSel[it.key]; }), b = 0;
                    ks.forEach(function (it) { b += it.size; });
                    del.disabled = ks.length === 0;
                    clear(del);
                    del.appendChild(icon(doc, 'bi-trash3'));
                    del.appendChild(doc.createTextNode(' 删除选中的（' + ks.length + ' 个 · ' + fmtSize(b) + '）'));
                };
                var selAll = el(doc, 'input', { type: 'checkbox', 'aria-label': '全选孤儿对象' });
                var picked = function (it) { return !!st.recSel[it.key]; };
                selAll.checked = extra.length > 0 && extra.every(picked);
                selAll.addEventListener('change', function () {
                    st.recSel = {};
                    if (selAll.checked) { extra.forEach(function (it) { st.recSel[it.key] = true; }); }
                    // 重建表格让各行和全选框一致
                    renderRec(r, true);
                    E.rec.hidden = false;
                });
                del.addEventListener('click', function () {
                    deleteOrphans(extra.filter(picked).map(function (it) { return it.key; }), renderDel);
                });
                var rows = [el(doc, 'tr', null, [el(doc, 'th', { class: 'n' }, [selAll]), el(doc, 'th', { text: '对象键' }), el(doc, 'th', { class: 's', text: '大小' }), el(doc, 'th', { class: 't', text: '上传时间' }), el(doc, 'th', { text: '说明' })])];
                extra.forEach(function (it) {
                    var c = el(doc, 'input', { type: 'checkbox', 'aria-label': '选择 ' + it.key });
                    c.checked = picked(it);
                    c.addEventListener('change', function () { if (c.checked) { st.recSel[it.key] = true; } else { delete st.recSel[it.key]; } renderDel(); });
                    rows.push(el(doc, 'tr', null, [el(doc, 'td', { class: 'n' }, [c]), el(doc, 'td', { class: 'k', text: it.key }), el(doc, 'td', { class: 's', text: fmtSize(it.size) }),
                        el(doc, 'td', { class: 't', text: it.time ? fmtTime(it.time) : '—' }), el(doc, 'td', { text: it.note || '' })]));
                });
                renderDel();
                E.rec.appendChild(section('孤儿对象（桶里有、数据库里不要了，可以清理）', del, rows));
            }
            if (missing.length) {
                E.rec.appendChild(section('缺失的文件（数据库说有、桶里没有；只报告，不处理）', null, [el(doc, 'tr', null, [el(doc, 'th', { text: '文件' }), el(doc, 'th', { class: 's', text: '大小' }), el(doc, 'th', { class: 't', text: '就绪时间' }), el(doc, 'th', { text: '对象键' })])].concat(missing.map(function (it) {
                    return el(doc, 'tr', null, [el(doc, 'td', { text: '#' + it.id + ' ' + it.name + (it.role ? '（' + it.role + '）' : '') }), el(doc, 'td', { class: 's', text: fmtSize(it.size) }),
                        el(doc, 'td', { class: 't', text: it.ready_at || '—' }), el(doc, 'td', { class: 'k', text: it.key })]);
                }))));
            }
            if (other.length) {
                E.rec.appendChild(section('形状不对的对象（不是本系统写的键，不处理）', null, other.map(function (it) {
                    return el(doc, 'tr', null, [el(doc, 'td', { class: 'k', text: it.key }), el(doc, 'td', { class: 's', text: fmtSize(it.size) })]);
                })));
            }
        }
        function num(label, value, note, tone) {
            return el(doc, 'div', null, [el(doc, 'span', { text: label }), el(doc, 'b', { class: tone, text: value }), el(doc, 'span', { text: note })]);
        }
        function section(title, action, rows) {
            var h = el(doc, 'h3', null, [el(doc, 'span', { text: title })]);
            if (action) { h.appendChild(action); }
            return el(doc, 'div', { class: 'acf-rec-sec' }, [h, el(doc, 'div', { class: 'acf-rec-list' }, [el(doc, 'table', { class: 'pa-table acf-rec-table' }, [el(doc, 'tbody', null, rows)])])]);
        }

        function runRec() {
            if (recRunning) { return; }
            recRunning = true;
            E.recBtn.disabled = true;
            E.recHint.hidden = true;
            renderRec(null);
            E.rec.hidden = false;
            E.rec.appendChild(el(doc, 'div', { class: 'acf-rec-head' }, [icon(doc, 'bi-arrow-repeat'), el(doc, 'b', { text: '正在对账：把桶里这台储存端的对象列一遍，再和数据库逐个比，几十秒…' })]));
            api({ op: 'reconcile', run: 1 }).then(function (d) {
                recRunning = false;
                E.recBtn.disabled = false;
                renderRec(d);
                renderRecHint(d);
                say('对账完成：孤儿 ' + fmtNum(d.extra) + ' 个，缺失 ' + fmtNum(d.missing) + ' 个', d.extra || d.missing ? 'bad' : 'ok');
            }).catch(function (e) {
                recRunning = false;
                E.recBtn.disabled = false;
                renderRec(null);
                say((e && e.message) || '对账没有完成，请稍后再试', 'bad');
            });
        }

        function renderRecHint(r) {
            E.recHint.hidden = !r;
            E.recHint.textContent = r ? '上次对账 ' + r.at + '：孤儿 ' + fmtNum(r.extra) + ' · 缺失 ' + fmtNum(r.missing) : '';
            E.recHint.title = '点开看上次的结果；要看现在的，点「对账」';
        }

        function deleteOrphans(keys, rerender) {
            var bytes = 0;
            (st.rec.extra_list || []).forEach(function (it) { if (keys.indexOf(it.key) !== -1) { bytes += it.size; } });
            Promise.resolve(ask('从 COS 删除 ' + keys.length + ' 个对象（' + fmtSize(bytes) + '）？删除后找不回来。')).then(function (ok) {
                if (!ok) { return; }
                return api({ op: 'orphans', keys: keys }).then(function (d) {
                    var msg = '已删除 ' + d.deleted.length + ' 个对象（' + fmtSize(d.bytes) + '）';
                    if (d.refused.length) { msg += '；' + d.refused.length + ' 个没删（有记录在用，或不在上次对账的清单里）'; }
                    if (d.failed.length) { msg += '；' + d.failed.length + ' 个删除失败：' + d.failed[0].error; }
                    say(msg, d.failed.length ? 'bad' : 'ok');
                    if (d.reconcile) { renderRec(d.reconcile); renderRecHint(d.reconcile); } else { rerender(); }
                });
            }).catch(function (e) { say((e && e.message) || '删除没有完成，请稍后再试', 'bad'); });
        }

        // ---------------------------------------------------------------- 事件
        /** 上次的对账结果（只是读出来放在「对账」旁边；点「对账」才现算）。 */
        function loadStorage() {
            var license = st.license;
            return loadSummary().then(function () {
                if (license !== st.license) { return; }
                return api({ op: 'reconcile' }).then(function (r) {
                    if (license === st.license) { st.saved = r; renderRecHint(r); }
                }).catch(function () {});
            });
        }
        function load() {
            if (st.loaded) { return; }
            st.loaded = true;
            loadStorage();
        }
        /** 「储存端」表格里的「浏览」：切到这个标签、选中这台。 */
        function browse(id) {
            st.license = id;
            E.license.value = id;
            st.loaded = true;
            if (showTab) { showTab('files'); }
            st.node = null;
            st.summary = null;
            st.query = '';
            clearTimeout(searchTimer);
            E.search.value = '';
            E.searchWrap.hidden = true;
            E.sum.hidden = true;
            E.statsAt.textContent = '';
            clear(E.tree);
            clear(E.crumb);
            wipeAll();
            loadStorage();
        }
        function wipeAll() {
            st.kids = {}; st.open = {}; st.statsAt = {}; st.loading = {}; st.rec = null; st.saved = null;
            renderRec(null);
            renderRecHint(null);
        }

        E.license.addEventListener('change', function () { browse(E.license.value); });
        E.filter.addEventListener('input', function () { st.filter = E.filter.value; renderTree(); });
        E.search.addEventListener('input', function () {
            clearTimeout(searchTimer);
            searchTimer = setTimeout(function () {
                if (!st.node || st.node.kind !== 'scan') { return; }
                var q = E.search.value.trim();
                if (q === st.query) { return; }
                st.query = q;
                renderCrumb();
                loadList(true);
            }, 350);
        });
        E.refresh.addEventListener('click', function () {
            E.refresh.disabled = true;
            api({ op: 'refresh' }).then(function () { return loadSummary(true); }).then(function () { E.refresh.disabled = false; say('统计已刷新', 'ok'); })
                .catch(function (e) { E.refresh.disabled = false; say((e && e.message) || '刷新失败', 'bad'); });
        });
        E.recBtn.addEventListener('click', runRec);
        E.recHint.addEventListener('click', function () { if (st.rec || st.saved) { renderRec(st.rec || st.saved); } });
        E.zip.addEventListener('click', zipFolder);
        E.more.addEventListener('click', function () { st.offset += 200; loadList(false); });

        // 标签页切到这一页时再读数据（页面脚本在切换后派发 pa:tab-shown）
        doc.addEventListener('pa:tab-shown', function (e) { if (e && e.detail === 'files') { load(); } });
        // 「浏览」按钮在储存端表格里（root 之外），用事件委托
        doc.addEventListener('click', function (e) {
            var t = e && e.target;
            while (t && t.getAttribute) {
                var id = t.getAttribute('data-acf-browse');
                if (id) { if (e.preventDefault) { e.preventDefault(); } browse(String(id)); return; }
                t = t.parentNode;
            }
        });

        st.license = E.license.value;
        return { load: load, browse: browse, state: st };
    }

    global.XTAdminCloudFiles = { mount: mount, nodeQuery: nodeQuery, nodeKey: nodeKey, childNode: childNode, chain: chain, nodePath: nodePath, canZip: canZip,
        fmtSize: fmtSize, fmtTime: fmtTime, fmtClock: fmtClock, fmtNum: fmtNum, canInline: canInline, sortRows: sortRows, fileUrl: fileUrl };
})(typeof window !== 'undefined' ? window : globalThis);
