// 后台「项目云端 › 云端文件」页的前端逻辑：纯函数 + 用手写 DOM shim 挂载页面，假 fetch，不连服务器。
// 运行：node tests/projects/admin_cloud_files_ui_test.js
const fs = require('fs'), vm = require('vm'), assert = require('assert');

class Element {
    constructor(tag, doc) {
        this.tagName = tag.toUpperCase(); this.ownerDocument = doc; this.childNodes = []; this.children = []; this.parentNode = null;   // children 只有元素，childNodes 含文字节点（同浏览器）
        this.attrs = {}; this.listeners = {}; this.className = ''; this._text = ''; this.style = {};
        this.hidden = false; this.disabled = false; this.checked = false; this._value = undefined; this.focused = false;
    }
    get firstChild() { return this.childNodes[0] || null; }
    appendChild(n) { if (n.parentNode) { n.parentNode.removeChild(n); } n.parentNode = this; this.childNodes.push(n); if (n.tagName !== '#TEXT') { this.children.push(n); } return n; }
    removeChild(n) { let i = this.childNodes.indexOf(n); if (i >= 0) { this.childNodes.splice(i, 1); } i = this.children.indexOf(n); if (i >= 0) { this.children.splice(i, 1); } n.parentNode = null; return n; }
    set textContent(v) { this.children = []; this._text = String(v); }
    get textContent() { return this._text + this.childNodes.map(c => c.textContent).join(''); }
    setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'disabled') { this.disabled = true; } if (k === 'hidden') { this.hidden = true; } }
    getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
    get classList() {
        const self = this;
        return {
            add() { for (const c of arguments) { if (!self.className.split(/\s+/).includes(c)) { self.className = (self.className + ' ' + c).trim(); } } },
            remove() { for (const c of arguments) { self.className = self.className.split(/\s+/).filter(x => x && x !== c).join(' '); } },
            contains(c) { return self.className.split(/\s+/).includes(c); }
        };
    }
    addEventListener(t, fn) { (this.listeners[t] = this.listeners[t] || []).push(fn); }
    emit(t, ev) { (this.listeners[t] || []).forEach(fn => fn(Object.assign({ target: this, preventDefault() {} }, ev || {}))); }
    get href() { return this.attrs.href || ''; }
    set href(v) { this.attrs.href = String(v); }
    get src() { return this.attrs.src || ''; }
    set src(v) { this.attrs.src = String(v); }
    get options() { return this.children.filter(c => c.tagName === 'OPTION'); }
    get selectedIndex() { return this.options.findIndex(c => c.attrs.value === this.value); }
    get value() {
        if (this.tagName === 'SELECT') {
            const o = this.children.filter(c => c.tagName === 'OPTION');
            return (o.find(c => c._selected) || o[0] || { attrs: {} }).attrs.value || '';
        }
        return this._value === undefined ? (this.attrs.value || '') : this._value;
    }
    set value(v) {
        if (this.tagName === 'SELECT') { this.children.filter(c => c.tagName === 'OPTION').forEach(c => { c._selected = c.attrs.value === String(v); }); }
        else { this._value = String(v); }
    }
    focus() { this.focused = true; }
}

const docListeners = {};
let licenseSelect = null;
const document = {
    createElement: tag => new Element(tag, document),
    createTextNode: text => { const e = new Element('#TEXT', document); e._text = String(text); return e; },
    getElementById: id => (id === 'acfLicense' ? licenseSelect : null),
    addEventListener: (t, fn) => { (docListeners[t] = docListeners[t] || []).push(fn); },
    emit: (t, ev) => (docListeners[t] || []).forEach(fn => fn(ev)),
    documentElement: new Element('html', null)
};

function walk(root) { return root.children.reduce((a, c) => a.concat([c], walk(c)), []); }
function byTag(root, tag) { return walk(root).filter(n => n.tagName === tag.toUpperCase()); }
function byClass(root, cls) { return walk(root).filter(n => n.className.split(/\s+/).includes(cls)); }
function one(root, cls) { const r = byClass(root, cls); assert.strictEqual(r.length, 1, cls + ' 应该只有一个：' + r.length); return r[0]; }
function text(node) { return node ? node.textContent : ''; }
function lastCell(row) { return row.children[row.children.length - 1]; }   // 操作格永远在最后（中间的列随内容增减）
const tick = () => new Promise(resolve => setImmediate(resolve));
const settle = async (n = 8) => { for (let i = 0; i < n; i++) { await tick(); } };
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));

function load(fetchMock, opts) {
    licenseSelect = new Element('select', document);
    licenseSelect.setAttribute('id', 'acfLicense');
    [1, 2].forEach(id => {
        const o = new Element('option', document);
        o.setAttribute('value', String(id));
        o.setAttribute('data-acf-used', String(id * 3 * 1073741824));
        o.textContent = '专机' + id;
        licenseSelect.appendChild(o);
    });
    const calls = [], opened = [], copied = [], confirmations = [], tabs = [];
    const ctx = {
        setTimeout, clearTimeout, Promise, Date, Array, Object, String, JSON, Error, Math, Number, encodeURIComponent,
        fetch: (url, init) => fetchMock(url, init, calls),
        open: (url, name, rel) => { opened.push([url, name, rel]); return null; },
        document
    };
    ctx.window = ctx;
    vm.runInNewContext(fs.readFileSync('public/js/admin-cloud-files.js', 'utf8'), ctx);
    const root = new Element('div', document);
    root.setAttribute('data-acf-base', '/admin/project-cloud');
    root.setAttribute('data-acf-csrf', 'tok123');
    const api = ctx.XTAdminCloudFiles.mount(root, Object.assign({
        copy: t => { copied.push(t); return Promise.resolve(); },
        confirm: m => { confirmations.push(m); return confirmations.answer !== false; },
        showTab: name => tabs.push(name)
    }, opts || {}));
    return { ctx, root, api, calls, opened, copied, confirmations, tabs };
}
const last = calls => calls[calls.length - 1].body;

// ---------------------------------------------------------------- 假数据
const AT = '2026-12-02 21:00:00';
function summary(lid) {
    return {
        license: { id: lid, machine_name: '专机' + lid, username: 'boss', online: String(lid) === '1', storage_seen_at: AT, storage_version: 'CS2.9.0', used: 3 * 1073741824, quota: 20 * 1073741824, mode: 'test', download: true, notice: '' },
        shares: [   // 顺序同后台（按排序号）：第一个能看的共享自动进入
            { kind: 'scan', id: 'sc1', name: '合同扫描', state: 'syncing', snapshot: 'rev1', stats_at: '', files: 0, dirs: 0, bytes: 0, newest: 0, expected_files: 10, files_done: null },
            { kind: 'project', id: 'sh1', name: '一号楼', state: '', stats_at: AT, files: 3, dirs: 2, bytes: 500, newest: 1700000500, projects: 2, retain: 0 },
            { kind: 'scan', id: 'sc2', name: '旧图纸', state: 'waiting', stats_at: '', files: 0, dirs: 0, bytes: 0, newest: 0, expected_files: 0 }
        ]
    };
}
const NODE = (extra) => Object.assign({ kind: 'scan', share_id: 'sc1', snapshot: 'rev1', path: '', project_id: '', category: '', level: 3, label: '合同扫描', newest: 0, computed_at: AT }, extra);
const d = (label, path, files, dirs, bytes, extra) => Object.assign({ type: 'dir', label, path, project_id: '', category: '', files, dirs, bytes, newest: 1700000000 }, extra);
const LISTS = {
    // 扫描共享：根下有 docs（里面还有 sub）和空文件夹；docs 里有图片和还没传完的；sub 是末端
    'sc1|': { node: NODE({ files: 5, dirs: 2, bytes: 6000 }), syncing: true, files_done: null, files_total: 10,
        children: [d('docs', 'docs', 3, 1, 3000), d('empty', 'empty', 0, 0, 0)], files: [{ id: 1, name: '说明.pdf', size: 200, time: 1700000000, path: '', ready: true }] },
    'sc1|docs': { node: NODE({ path: 'docs', label: 'docs', files: 3, dirs: 1, bytes: 3000 }), syncing: true, files_done: null, files_total: 10,
        children: [d('sub', 'docs/sub', 1, 0, 1000)], files: [{ id: 2, name: '效果图.PNG', size: 2000, time: 1700000100, path: 'docs', ready: true }, { id: 3, name: '草稿.dwg', size: 999, time: 1700000200, path: 'docs', ready: false }] },
    'sc1|docs/sub': { node: NODE({ path: 'docs/sub', label: 'sub', files: 1, dirs: 0, bytes: 1000 }), children: [], files: [{ id: 4, name: 'a.jpg', size: 1000, time: 1700000300, path: 'docs/sub', ready: true }] },
    // 项目共享：共享 → 项目 → 分类 → 文件夹
    'sh1|0|||': { node: { kind: 'project', share_id: 'sh1', snapshot: '', path: '', project_id: '', category: '', level: 0, label: '一号楼', files: 3, dirs: 2, bytes: 500 },
        children: [d('设计楼', '', 3, 1, 500, { type: 'project', project_id: 'p1' }), d('施工楼', '', 0, 0, 0, { type: 'project', project_id: 'p2' })], files: [] },
    'sh1|1|p1||': { node: { kind: 'project', share_id: 'sh1', level: 1, project_id: 'p1', category: '', path: '', label: '设计楼', files: 3, dirs: 1, bytes: 500 },
        children: [d('图纸', '', 3, 1, 500, { type: 'category', project_id: 'p1', category: '图纸' })], files: [] },
    'sh1|2|p1|图纸|': { node: { kind: 'project', share_id: 'sh1', level: 2, project_id: 'p1', category: '图纸', path: '', label: '图纸', files: 3, dirs: 1, bytes: 500 },
        children: [d('2020', '2020', 3, 0, 500, { project_id: 'p1', category: '图纸' })], files: [{ id: 5, name: 'a.dwg', size: 100, time: 1700001000, pending: true, by: '小李', ready: true }] },
    'sh1|3|p1|图纸|2020': { node: { kind: 'project', share_id: 'sh1', level: 3, project_id: 'p1', category: '图纸', path: '2020', label: '2020', files: 3, dirs: 0, bytes: 500 },
        children: [], files: [{ id: 6, name: 'b.pdf', size: 500, time: 1700001100, pending: false, by: '', ready: true }] }
};
const listKey = b => (b.kind === 'scan' ? [b.share_id, b.path] : [b.share_id, b.level, b.project_id, b.category, b.rel]).join('|');   // 扫描：共享|路径；项目：共享|层级|项目|分类|子目录

const CF = load(() => Promise.reject(new Error('unused'))).ctx.XTAdminCloudFiles;
// ---------------------------------------------------------------- 纯函数
const scanRoot = { kind: 'scan', share: 'sc1', level: 0, project: '', category: '', rel: '', label: '合同扫描', parent: null };
assert.deepEqual(CF.nodeQuery(scanRoot), { kind: 'scan', share_id: 'sc1', path: '' });
const docs = CF.childNode(scanRoot, d('docs', 'docs', 3, 1, 3000));
assert.deepEqual(CF.nodeQuery(docs), { kind: 'scan', share_id: 'sc1', path: 'docs' });
const proj = { kind: 'project', share: 'sh1', level: 2, project: 'p1', category: '', rel: '', label: 'p1', parent: null };
const cat = CF.childNode(proj, d('图纸', '', 3, 1, 500, { type: 'category', project_id: 'p1', category: '图纸' }));
assert.deepEqual(CF.nodeQuery(cat), { kind: 'project', share_id: 'sh1', level: 3, project_id: 'p1', category: '图纸', rel: '' }, '分类的 level 比项目大 1，路径取分类');
assert.deepEqual(CF.chain(cat).map(x => x.label), ['p1', '图纸'], '面包屑顺着 parent 往上');
assert.strictEqual(CF.nodePath(CF.childNode(cat, d('2020', '2020', 3, 0, 500, { project_id: 'p1', category: '图纸' }))), '图纸/2020');
assert.notStrictEqual(CF.nodeKey(docs), CF.nodeKey(Object.assign({}, docs, { rel: 'empty' })));
assert.strictEqual(CF.canZip(scanRoot), false, '共享自己不能打包');
assert.strictEqual(CF.canZip(docs), true, '扫描共享的文件夹');
assert.strictEqual(CF.canZip(proj), false, '项目、分类这层不能打包');
assert.strictEqual(CF.canZip(Object.assign({}, proj, { level: 3 })), true);
assert.strictEqual(CF.fmtSize(1536), '1.5 KB');
assert.strictEqual(CF.fmtSize(64.87 * 1073741824), '64.9 GB');
assert.strictEqual(CF.fmtTime('2026-12-02 10:20:30'), '2026-12-02 10:20');
assert.match(CF.fmtTime(1700000000), /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/);
assert.strictEqual(CF.fmtTime(0), '', '没有时间就不显示');
assert.strictEqual(CF.fmtClock(AT), '12-02 21:00');
assert.strictEqual(CF.fmtNum(180000), '180,000');
assert.strictEqual(CF.canInline('效果图.PNG'), true);
assert.strictEqual(CF.canInline('施工图.pdf'), true);
assert.strictEqual(CF.canInline('index.html'), false, 'html 能带脚本，不内联');
assert.strictEqual(CF.canInline('logo.svg'), false);
assert.strictEqual(CF.canInline('图纸.dwg'), false);
assert.deepEqual(CF.sortRows([{ name: 'b', isDir: false, bytes: 2, time: 9 }, { name: 'z', isDir: true, bytes: 1, time: 1 }, { name: 'a', isDir: false, bytes: 30, time: 2 }], { key: '', dir: 1 }).map(r => r.name), ['z', 'a', 'b'], '默认：文件夹在前，各按名字');
assert.deepEqual(CF.sortRows([{ name: 'b', isDir: false, bytes: 2, time: 9 }, { name: 'z', isDir: true, bytes: 1, time: 1 }, { name: 'a', isDir: false, bytes: 30, time: 2 }], { key: 'size', dir: -1 }).map(r => r.name), ['z', 'a', 'b'], '按大小从大到小：文件夹仍在前面');
assert.deepEqual(CF.sortRows([{ name: 'b', isDir: false, bytes: 2, time: 9 }, { name: 'a', isDir: false, bytes: 30, time: 2 }], { key: 'time', dir: 1 }).map(r => r.name), ['a', 'b']);
assert.strictEqual(CF.fileUrl('/admin/project-cloud', 1, docs, { id: 4 }, true), '/admin/project-cloud/inline?license_id=1&kind=scan&file_id=4');
assert.strictEqual(CF.fileUrl('/admin/project-cloud', 1, docs, { id: 4 }, false), '/admin/project-cloud/file?license_id=1&kind=scan&file_id=4');

// ---------------------------------------------------------------- 页面
(async () => {
    const calls = [];
    let zipFail = null, summaryFail = false, listFail = null, recSaved = null, orphanReply = null;
    const rec = { at: '2026-12-02 20:30:00', seconds: 12, pages: 42, truncated: false, objects: 41440, bytes: 69580000000, live: 41438, pending: 0, recent: 0, extra: 2, extra_bytes: 3000, other: 0, missing: 0,
        extra_list: [{ key: 'pm/1/speedtest/' + '01234567' + '89abcdef', size: 1000, time: 1700000000, shape: 'speedtest', note: '数据库里没有记录' }, { key: 'pm/1/202612/' + 'a'.repeat(32) + '-abcdef01', size: 2000, time: 1700000000, shape: 'file', note: '数据库里已标记删除' }],
        missing_list: [], other_list: [] };
    const fetchMock = (url, init, log) => {
        const body = JSON.parse(init.body);
        log.push({ url, body, headers: init.headers });
        const ok = data => Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data }) });
        const bad = (code, message, status) => Promise.resolve({ status: status || 409, json: () => Promise.resolve({ ok: false, code, message }) });
        assert.strictEqual(url, '/admin/project-cloud/files', '接口地址');
        assert.strictEqual(init.headers['X-CSRF-Token'], 'tok123', '带 CSRF 令牌');
        if (body.op === 'summary') {
            if (summaryFail) { summaryFail = false; return bad('CLOUD_ERROR', '云端暂时不可用，请稍后再试', 502); }
            const data = summary(body.license_id);
            if (body.include_usage === false) { data.license.used = null; }
            return ok(data);
        }
        if (body.op === 'progress') { return ok({ scan_progress: [{ id: 'sc1', snapshot: 'rev1', state: 'syncing', files_done: 3, files_total: 10 }] }); }
        if (body.op === 'refresh') { return ok({ stats: { sh1: AT, sc1: AT } }); }
        if (body.op === 'tree') { return LISTS[listKey(body)] ? ok({ node: LISTS[listKey(body)].node, children: LISTS[listKey(body)].children }) : bad('NOT_FOUND', '这个目录已经不在了，请刷新页面'); }
        if (body.op === 'list') {
            if (listFail) { const c = listFail; listFail = null; return bad(c[0], c[1]); }
            if (body.query) { return ok({ node: NODE({ files: 5, dirs: 2, bytes: 6000 }), children: LISTS['sc1|'].children, syncing: true, files_done: null, files_total: 10, has_more: false, query: body.query, offset: body.offset, files: body.offset === 0 ? [{ id: 2, name: '效果图.PNG', size: 2000, time: 1700000100, path: 'docs', ready: true }] : [] }); }
            return LISTS[listKey(body)] ? ok(Object.assign({ has_more: listKey(body) === 'sc1|docs/sub' && body.offset === 0 }, LISTS[listKey(body)])) : bad('NOT_FOUND', '这个目录已经不在了，请刷新页面');
        }
        if (body.op === 'zip') {
            const r = zipFail; zipFail = null;
            return r ? bad(r, '目录已更新，请刷新后再打包') : ok({ token: 'ab12', folder: 'sub', size: 10, count: 1, url: '/admin/project-cloud/zip?token=ab12' });
        }
        if (body.op === 'reconcile') { return body.run ? ok(Object.assign({}, rec, { at: '2026-12-02 21:30:00' })) : ok(recSaved); }
        if (body.op === 'orphans') {
            const r = orphanReply; orphanReply = null;
            return r ? ok(r) : ok({ deleted: body.keys, bytes: 1000, refused: [], failed: [] });
        }
        throw new Error('unexpected op ' + body.op);
    };

    // ---- 打开页面：读概要，自动进入第一个能看的共享，列出内容
    const p = load(fetchMock);
    p.api.load();
    assert.strictEqual(text(one(p.root, 'acf-empty')), '正在读取共享和云端统计…', '有请求在等时不显示空状态');
    await settle();
    assert.deepEqual(p.calls.map(c => c.body.op), ['summary', 'list', 'progress', 'reconcile'], '第一次打开先读概要和文件，再读实时进度和上次的对账结果');
    assert.strictEqual(p.calls[0].body.license_id, '1', '默认选中第一台储存端');
    assert.strictEqual(p.calls[0].body.include_usage, false, '复用页面已统计的占用量');
    assert.strictEqual(p.calls[1].body.include_progress, false, '不让实时计数阻塞文件列表');
    assert.strictEqual(last(p.calls).run, undefined, '读上次的对账结果不带 run');
    assert.ok(text(one(p.root, 'acf-at')).indexOf('统计于 12-02 21:00') !== -1, '统计时间：' + text(one(p.root, 'acf-at')));
    const sum = text(one(p.root, 'acf-sum'));
    assert.ok(sum.indexOf('储存端在线') !== -1 && sum.indexOf('3.0 GB') !== -1 && sum.indexOf('20.0 GB') !== -1 && sum.indexOf('测试名单') !== -1, '概要条：' + sum);
    const chips = byClass(p.root, 'acf-chip');
    assert.deepEqual(chips.map(c => text(c)), ['合同扫描同步中 3 / 105.9 KB', '一号楼2 个项目500 B', '旧图纸等待同步'], '共享标签：' + chips.map(text).join(' | '));
    assert.strictEqual(chips[2].disabled, true, '等待同步的共享不能点');
    const rows = byClass(p.root, 'acf-row');
    assert.deepEqual(rows.map(r => text(r)), ['合同扫描同步中5.9 KB', 'docs2.9 KB', 'empty0 B', '一号楼500 B', '旧图纸等待同步'], '目录树的根（当前共享展开，带着刚列出来的下一层）：' + rows.map(text).join(' | '));
    assert.ok(rows[0].className.indexOf('is-on') !== -1, '当前共享高亮');
    // 列表：扫描共享，带同步进度
    assert.ok(one(p.root, 'acf-sync').hidden === false && text(one(p.root, 'acf-sync')).indexOf('3 个文件') !== -1 && text(one(p.root, 'acf-sync')).indexOf('10 个') !== -1, '同步进度：' + text(one(p.root, 'acf-sync')));
    const trs = byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY');
    // 表头是一行六格：名称、内容、大小、最新修改、状态、操作（以前每个格子各占一行）
    const thead = byTag(p.root, 'thead')[0];
    assert.deepEqual(thead.children.map(r => r.tagName), ['TR'], '表头只有一行');
    assert.deepEqual(thead.children[0].children.map(th => text(th)), ['名称', '内容', '大小', '最新修改', '操作'], '表头：有下一层文件夹时有「内容」，没有要标的文件就不占「状态」');
    assert.ok(thead.children[0].children[1].className.indexOf('acf-c-count') !== -1, '内容列的类名决定列宽');
    const dirRow = trs.find(t => t.className.indexOf('is-dir') !== -1 && text(t).indexOf('docs') === 0);
    assert.deepEqual(dirRow.children.map(text), ['docs', '3 个文件 · 1 个子文件夹', '2.9 KB', '2023-11-15 06:13', '打开'], '文件夹行：' + JSON.stringify(dirRow.children.map(text)));
    const fileRow = trs.find(t => text(t).indexOf('说明.pdf') !== -1);
    const acts = byClass(fileRow, 'acf-btn');
    assert.deepEqual(acts.map(a => a.tagName + ':' + text(a) + ':' + (a.href || '')), ['A:查看:/admin/project-cloud/inline?license_id=1&kind=scan&file_id=1', 'A:下载:/admin/project-cloud/file?license_id=1&kind=scan&file_id=1', 'BUTTON:复制路径:'], '文件的操作');
    assert.ok(text(one(p.root, 'acf-foot')).indexOf('2 个文件夹 · 1 个文件 · 整个目录合计 5 个文件、5.9 KB') !== -1, '底部汇总：' + text(one(p.root, 'acf-foot')));
    assert.strictEqual(one(p.root, 'acf-zip').hidden, true, '共享这层不能打包');
    assert.strictEqual(one(p.root, 'acf-search').hidden, false, '扫描共享有搜索框');
    assert.strictEqual(one(p.root, 'acf-rec').hidden, true, '对账结果默认收起');
    assert.strictEqual(text(byClass(p.root, 'btn-link-plain')[0]), '', '没有上次的对账结果就没有提示');
    // 复制路径
    acts[2].emit('click');
    await settle();
    assert.deepEqual(p.copied, ['合同扫描/说明.pdf']);
    // 点「查看」是链接（新标签页），点文件名也是打开新标签页
    fileRow.children[0].children[0].emit('click');
    assert.deepEqual(p.opened, [['/admin/project-cloud/inline?license_id=1&kind=scan&file_id=1', '_blank', 'noopener']]);
    // 还没传完的：没有「查看」，状态标出来，下载也照给（服务器会说明）
    // （在 docs 里，下一步进去看）

    // ---- 进入文件夹：一次请求拿到下一层和文件；目录树同时展开
    lastCell(dirRow).children[0].emit('click');   // 「打开」在最后一格
    assert.strictEqual(text(one(p.root, 'acf-empty')), '正在读取目录…');
    await settle();
    assert.deepEqual(p.calls.map(c => c.body.op).slice(-1), ['list']);
    assert.deepEqual(last(p.calls), { op: 'list', query: '', offset: 0, include_progress: false, kind: 'scan', share_id: 'sc1', path: 'docs', license_id: '1' }, '扫描共享按路径列：' + JSON.stringify(last(p.calls)));
    assert.ok(text(one(p.root, 'acf-sync')).includes('3 个文件'), '同一清单的目录切换保留已经取得的进度');
    assert.strictEqual(byClass(p.root, 'acf-row').length, 6, '目录树展开了 docs 的下一层（sub）：' + byClass(p.root, 'acf-row').map(text).join(' | '));
    assert.strictEqual(text(one(p.root, 'acf-crumb')), '合同扫描docs', '面包屑：' + text(one(p.root, 'acf-crumb')));
    const docsRows = byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY');
    assert.ok(text(docsRows[0]).indexOf('sub') === 0 && docsRows[1].children[0].children[0].className.indexOf('is-text') === -1, '文件夹在前，图片的文件名可以点开看');
    const png = docsRows.find(t => text(t).indexOf('效果图.PNG') !== -1), dwg = docsRows.find(t => text(t).indexOf('草稿.dwg') !== -1);
    assert.deepEqual(dwg.children.map(text).slice(2), ['999 B', '2023-11-15 06:16', '还没传完', '下载复制路径'], '还没传完的文件：' + JSON.stringify(dwg.children.map(text)));
    assert.deepEqual(png.children.map(text).slice(2), ['2.0 KB', '2023-11-15 06:15', '', '查看下载复制路径'], '同一页里正常的文件，状态格空着');
    byClass(png, 'acf-btn')[2].emit('click');
    await settle();
    assert.deepEqual(p.copied, ['合同扫描/说明.pdf', '合同扫描/docs/效果图.PNG'], '复制的路径带所在目录');
    assert.strictEqual(one(p.root, 'acf-zip').hidden, true, 'docs 里有子文件夹，不能打包');
    // 面包屑点回共享：重新列根目录（下一层有缓存，不再请求 tree）
    one(p.root, 'acf-crumb').children[0].emit('click');
    await settle();
    assert.ok(last(p.calls).path === '' && text(one(p.root, 'acf-crumb')) === '合同扫描', '回到共享：' + JSON.stringify(last(p.calls)));

    // ---- 末端文件夹：打包下载
    lastCell(byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0]).children[0].emit('click');   // 进 docs
    await settle();
    byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0].children[0].children[0].emit('click');   // 点名称进 sub
    await settle();
    assert.strictEqual(last(p.calls).path, 'docs/sub');
    assert.strictEqual(one(p.root, 'acf-zip').hidden, false, '末端文件夹出现打包下载');
    one(p.root, 'acf-zip').emit('click');
    await settle();
    assert.deepEqual(last(p.calls), { op: 'zip', kind: 'scan', share_id: 'sc1', path: 'docs/sub', snapshot: 'rev1', license_id: '1' }, '打包请求带版本号');
    assert.strictEqual(byTag(p.root, 'iframe')[0].src, '/admin/project-cloud/zip?token=ab12', '浏览器去领包');
    zipFail = 'SCAN_CHANGED';
    one(p.root, 'acf-zip').emit('click');
    await settle();
    assert.ok(last(p.calls).op === 'list' && one(p.root, 'acf-note').hidden === false && text(one(p.root, 'acf-note')).indexOf('再点一次') !== -1, '清单换了版本：刷新列表并提示');
    // 「加载更多」
    assert.strictEqual(one(p.root, 'acf-foot').children[0].hidden, false, '还有下一页');
    one(p.root, 'acf-foot').children[0].emit('click');
    await settle();
    assert.strictEqual(last(p.calls).offset, 200);
    assert.strictEqual(one(p.root, 'acf-foot').children[0].hidden, true, '第二页没有了');
    assert.strictEqual(byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY').length, 2, '第二页的文件接在后面（两次各一个）');
    assert.deepEqual(byTag(p.root, 'thead')[0].children[0].children.map(th => text(th)), ['名称', '大小', '最新修改', '操作'], '末端文件夹里只有文件：只留四列');

    // ---- 搜索（只有扫描共享有）：带位置，点位置进那个目录
    one(p.root, 'acf-crumb').children[0].emit('click');   // 面包屑回到共享根
    await settle();
    assert.strictEqual(last(p.calls).path, '');
    const search = one(p.root, 'acf-search').children[1];
    search.value = '效果'; search._value = '效果';
    search.emit('input');
    await settle();
    assert.ok(last(p.calls).path === '', '输入后先等一下再搜（防抖）');
    await wait(450);
    await settle();
    assert.ok(last(p.calls).op === 'list' && last(p.calls).query === '效果' && last(p.calls).path === '', '在共享根上搜：' + JSON.stringify(last(p.calls)));
    const hit = byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0];
    assert.ok(text(one(p.root, 'acf-crumb')).indexOf('搜索「效果」') !== -1 && text(hit).indexOf('效果图.PNG') !== -1 && text(hit).indexOf('docs') !== -1, '搜索结果带位置：' + text(hit));
    const thead2 = byTag(p.root, 'thead')[0];
    assert.deepEqual(thead2.children[0].children.map(th => text(th)), ['名称', '位置', '大小', '修改时间', '操作'], '搜索时表头改叫「位置」，列不变');
    assert.ok(thead2.children[0].children[1].className.indexOf('acf-c-count') !== -1 && byClass(hit, 'acf-where')[0].parentNode.className.indexOf('acf-c-count') !== -1, '位置和内容是同一列');
    assert.strictEqual(one(p.root, 'acf-zip').hidden, true, '搜索结果不能打包');
    one(p.root, 'acf-where').children[0].emit('click');
    await settle();
    assert.ok(last(p.calls).query === '' && last(p.calls).path === 'docs', '点位置进那个目录并清除搜索');
    assert.strictEqual(search.value, '', '搜索框清空');
    // 目录树筛选：只留名字符合的行（前面的目录已经展开）
    const filter = one(p.root, 'acf-filter').children[1];
    filter.value = 'su'; filter._value = 'su';
    filter.emit('input');
    const shown = byClass(p.root, 'acf-row').map(text);
    assert.deepEqual(shown, ['合同扫描同步中5.9 KB', 'docs2.9 KB', 'sub1000 B'], '筛选目录：匹配的和它的上级：' + shown.join(' | '));
    byClass(p.root, 'acf-row')[2].children[1].emit('click');   // 筛选状态下点 sub：照样进入
    assert.ok(last(p.calls).path === 'docs/sub', '筛选不影响进入');

    // ---- 等待同步的共享不能点；项目共享：共享 → 项目 → 分类 → 文件夹
    filter.value = ''; filter._value = '';
    filter.emit('input');
    const sh1Row = byClass(p.root, 'acf-row').find(r => text(r).indexOf('一号楼') === 0);
    sh1Row.children[1].emit('click');
    await settle();
    assert.deepEqual(last(p.calls), { op: 'list', query: '', offset: 0, include_progress: false, kind: 'project', share_id: 'sh1', level: 0, project_id: '', category: '', rel: '', license_id: '1' }, '项目共享的根：level 0');
    assert.strictEqual(one(p.root, 'acf-search').hidden, true, '项目共享没有搜索框');
    const pr = byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY');
    assert.deepEqual(pr.map(t => text(t.children[0])), ['施工楼', '设计楼'], '项目共享下是项目（按名字的编码顺序，和数据库一致）');
    pr[1].children[0].children[0].emit('click');   // 设计楼（p1）
    await settle();
    assert.ok(last(p.calls).level === 1 && last(p.calls).project_id === 'p1', '项目：level 1');
    byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0].children[0].children[0].emit('click');   // 分类
    await settle();
    assert.ok(last(p.calls).level === 2 && last(p.calls).category === '图纸', '分类：level 2');
    const catRows = byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY');
    assert.deepEqual(catRows[1].children.map(text).slice(2, 5), ['100 B', '2023-11-15 06:30', '离线传的 · 小李'], '离线传的文件标出来：' + JSON.stringify(catRows[1].children.map(text)));
    assert.deepStrictEqual(byClass(catRows[1], 'acf-btn').map(a => text(a)), ['下载', '复制路径'], 'dwg 不能在线看，只有下载和复制路径');
    byClass(catRows[1], 'acf-btn')[1].emit('click');
    await settle();
    assert.strictEqual(p.copied[p.copied.length - 1], '一号楼/设计楼/图纸/a.dwg', '项目共享的路径：共享/项目/分类/文件');
    catRows[0].children[0].children[0].emit('click');   // 文件夹 2020
    await settle();
    assert.ok(last(p.calls).level === 3 && last(p.calls).rel === '2020', '文件夹：level 3 带相对路径');
    assert.strictEqual(text(one(p.root, 'acf-crumb')), '一号楼设计楼图纸2020');
    assert.strictEqual(one(p.root, 'acf-zip').hidden, false, '项目共享的末端文件夹也能打包');
    one(p.root, 'acf-zip').emit('click');
    await settle();
    assert.deepEqual(last(p.calls), { op: 'zip', kind: 'project', share_id: 'sh1', project_id: 'p1', category: '图纸', rel_dir: '2020', license_id: '1' });
    byClass(byTag(p.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0], 'acf-btn')[0].emit('click');   // 查看 b.pdf
    // 点箭头只展开、不进入
    const before = p.calls.length;
    const p1Row = byClass(p.root, 'acf-row').find(r => text(r).indexOf('设计楼') === 0);
    assert.strictEqual(p.calls.length, before, '还没有新的请求');
    // 排序：点「大小」反过来
    const ths = byClass(p.root, 'acf-sort');
    ths[2].emit('click');
    assert.strictEqual(ths.length, 3, '末端文件夹里只有文件：名称、大小、时间可排序（没有「内容」列）');

    // ---- 对账：有上次结果时提示在旁边；点「对账」现算；勾选删除要先确认
    recSaved = rec;
    p.api.browse('1');
    await settle();
    assert.ok(p.tabs.indexOf('files') !== -1, '「浏览」切到这个标签');
    assert.ok(last(p.calls).op === 'reconcile', '读上次的对账结果');
    const hint = byClass(p.root, 'btn-link-plain')[0];
    assert.strictEqual(text(hint), '上次对账 2026-12-02 20:30:00：孤儿 2 · 缺失 0');
    hint.emit('click');
    assert.strictEqual(one(p.root, 'acf-rec').hidden, false, '点提示展开上次的结果');
    const recBtn = byClass(p.root, 'btn').filter(b => text(b).indexOf('对账') !== -1)[0];
    recBtn.emit('click');
    await settle();
    assert.deepEqual(last(p.calls), { op: 'reconcile', run: 1, license_id: '1' });
    const nums = byClass(p.root, 'acf-rec-nums')[0].children.map(text);
    assert.deepEqual(nums, ['桶里对象41,44064.8 GB', '对得上41,438数据库里有记录、可以下载', '孤儿对象22.9 KB', '缺失的文件0数据库里有、桶里没有'], '四个数：' + nums.join(' | '));
    const del = byClass(p.root, 'btn-danger')[0];
    assert.strictEqual(del.disabled, true, '没勾选时不能删');
    const boxes = byTag(p.root, 'input').filter(i => i.attrs.type === 'checkbox');
    assert.strictEqual(boxes.length, 3, '全选 + 两个孤儿');
    boxes[2].checked = true; boxes[2].emit('change');
    assert.strictEqual(text(del), ' 删除选中的（1 个 · 2.0 KB）');
    boxes[0].checked = true; boxes[0].emit('change');
    const boxes2 = byTag(p.root, 'input').filter(i => i.attrs.type === 'checkbox');
    assert.deepEqual(boxes2.map(b => b.checked), [true, true, true], '全选后各行都勾上');
    assert.strictEqual(text(byClass(p.root, 'btn-danger')[0]), ' 删除选中的（2 个 · 2.9 KB）');
    p.confirmations.answer = false;
    byClass(p.root, 'btn-danger')[0].emit('click');
    await settle();
    assert.ok(p.confirmations.length === 1 && p.confirmations[0].indexOf('2 个对象（2.9 KB）') !== -1 && last(p.calls).op === 'reconcile', '不确认就不发请求：' + p.confirmations[0]);
    p.confirmations.answer = true;
    byClass(p.root, 'btn-danger')[0].emit('click');
    await settle();
    assert.deepEqual(last(p.calls), { op: 'orphans', keys: rec.extra_list.map(x => x.key), license_id: '1' });
    assert.ok(text(one(p.root, 'acf-status')).indexOf('已删除 2 个对象') !== -1, '结果提示：' + text(one(p.root, 'acf-status')));
    orphanReply = { deleted: [rec.extra_list[0].key], bytes: 1000, refused: ['pm/1/202612/' + 'b'.repeat(32) + '-abcdef01'], failed: [{ key: 'x', error: 'COS 403' }], reconcile: Object.assign({}, rec, { extra: 0, extra_list: [], extra_bytes: 0 }) };
    recBtn.emit('click');
    await settle();
    boxes.checked = true;
    const b2 = byTag(p.root, 'input').filter(i => i.attrs.type === 'checkbox');
    b2[1].checked = true; b2[1].emit('change');
    byClass(p.root, 'btn-danger')[0].emit('click');
    await settle();
    const st = text(one(p.root, 'acf-status'));
    assert.ok(st.indexOf('已删除 1 个对象（1000 B）') !== -1 && st.indexOf('1 个没删') !== -1 && st.indexOf('1 个删除失败：COS 403') !== -1, '没删的、失败的都报出来：' + st);
    assert.strictEqual(byTag(p.root, 'input').filter(i => i.attrs.type === 'checkbox').length, 0, '清单里已经没有孤儿');

    // ---- 「浏览」另一台：换储存端，重新读概要；目录树的缓存清掉
    const link = new Element('a', document);
    link.setAttribute('data-acf-browse', '2');
    document.emit('click', { target: link });
    assert.strictEqual(text(one(p.root, 'acf-empty')), '正在读取共享和云端统计…');
    assert.strictEqual(one(p.root, 'acf-sum').hidden, true, '概要未读到时隐藏上一台的占用和共享');
    await settle();
    assert.strictEqual(p.calls[p.calls.length - 1].body.license_id, '2');
    assert.strictEqual(licenseSelect.value, '2');
    assert.strictEqual(byClass(p.root, 'acf-row').length, 5, '目录树重新开始：三个共享，自动进入的那个已展开（docs、empty）');
    assert.ok(text(one(p.root, 'acf-sum')).includes('储存端离线') && text(one(p.root, 'acf-sum')).includes('6.0 GB'), '另一台的概要和预置占用量');
    // 标签页切走再切回来不重复读
    const n = p.calls.length;
    document.emit('pa:tab-shown', { detail: 'files' });
    await settle();
    assert.strictEqual(p.calls.length, n, '已经读过就不再读');
    // 刷新统计：重算后统计时间变了，目录树的缓存作废
    const again = p.calls.length;
    byClass(p.root, 'btn').filter(b => text(b).indexOf('刷新统计') !== -1)[0].emit('click');
    await settle();
    assert.deepEqual(p.calls.slice(again).map(c => c.body.op), ['refresh', 'summary', 'list', 'progress'], '刷新统计：重算 → 概要 → 当前列表 → 实时进度');
    assert.strictEqual(p.calls[again + 1].body.include_usage, true, '手动刷新重新读取占用量');
    assert.ok(text(one(p.root, 'acf-sum')).includes('3.0 GB'), '手动刷新显示重新读取的占用量');

    // ---- 出错：概要失败有重试；列表 404 回到概要重来；没有能看的共享
    summaryFail = true;
    const q = load(fetchMock);
    delete licenseSelect.options[0].attrs['data-acf-used'];
    q.api.load();
    assert.strictEqual(q.calls[0].body.include_usage, true, '没有预置占用量时正常查询');
    await settle();
    const empty = one(q.root, 'acf-empty');
    assert.ok(text(empty).indexOf('云端暂时不可用') !== -1 && text(byClass(empty, 'btn')[0]) === '重试', '概要失败：' + text(empty));
    byClass(empty, 'btn')[0].emit('click');
    await settle();
    assert.deepEqual(q.calls.slice(-2).map(c => c.body.op), ['list', 'progress'], '重试成功');
    listFail = ['NOT_FOUND', '这个目录已经不在了，请刷新页面'];
    const qn = q.calls.length;
    byTag(q.root, 'tr').filter(t => t.parentNode.tagName === 'TBODY')[0].children[0].children[0].emit('click');
    await settle();
    assert.deepEqual(q.calls.slice(qn).map(c => c.body.op), ['list', 'summary', 'list', 'progress'], '目录没了：从概要重新来');
    const none = load((url, init) => { const body = JSON.parse(init.body); const s = summary(1); s.shares = [s.shares[2]]; return Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data: body.op === 'summary' ? s : null }) }); });
    none.api.load();
    await settle();
    assert.ok(text(one(none.root, 'acf-empty')).indexOf('还没有可以浏览的共享') !== -1, '全是等待同步的共享');

    // 默认打开另一共享时，读取实时进度不能挡住目录，也不能在等待时用旧统计或 0 冒充进度。
    const pending = {};
    const background = load((url, init, log) => {
        const body = JSON.parse(init.body);
        const ok = data => ({ status: 200, json: () => Promise.resolve({ ok: true, data }) });
        if (body.op === 'summary') {
            const data = summary(body.license_id);
            [data.shares[0], data.shares[1]] = [data.shares[1], data.shares[0]];
            Object.assign(data.shares[1], { bytes: 6000, files: 8500, expected_files: 180353 });
            log.push({ body });
            return Promise.resolve(ok(data));
        }
        if (body.op === 'progress') {
            log.push({ body });
            return new Promise(resolve => {
                pending[body.license_id] = (count, snapshot = 'rev1') => resolve(ok({ scan_progress: [
                    { id: 'sc1', snapshot, state: 'syncing', files_done: count, files_total: 180353 }
                ] }));
            });
        }
        return fetchMock(url, init, log);
    });
    const backgroundChip = () => text(byClass(background.root, 'acf-chip').find(chip => text(chip).startsWith('合同扫描')));
    background.api.load();
    await settle();
    assert.ok(byTag(background.root, 'tbody')[0].children.length > 0, '同步进度还没返回，但另一共享的目录已经渲染');
    assert.strictEqual(backgroundChip(), '合同扫描同步中5.9 KB', '旧目录大小独立显示，进度未知时只显示同步中');
    pending['1'](112500);
    await settle();
    assert.strictEqual(backgroundChip(), '合同扫描同步中 112,500 / 180,3535.9 KB', '未选中的共享也显示实时进度');
    background.api.browse('2');
    await settle();
    const previousDevice = pending['2'];
    background.api.browse('1');
    await settle();
    previousDevice(130000);
    pending['1'](99000, 'rev-old');
    await settle();
    assert.strictEqual(backgroundChip(), '合同扫描同步中5.9 KB', '忽略另一储存端和不同清单的迟到进度');

    let finishUsage;
    const deferredUsage = load(fetchMock, { readUsage: id => {
        assert.strictEqual(String(id), '1');
        return new Promise(resolve => { finishUsage = resolve; });
    } });
    delete licenseSelect.options[0].attrs['data-acf-used'];
    deferredUsage.api.load();
    await settle();
    assert.strictEqual(deferredUsage.calls[0].body.include_usage, false, '容量由页面汇总补充，首屏不重复扫描');
    assert.ok(byTag(deferredUsage.root, 'tbody')[0].children.length > 0, '容量没返回，目录也已经显示');
    assert.ok(text(one(deferredUsage.root, 'acf-quota')).includes('—'));
    finishUsage(2 * 1073741824);
    await settle();
    assert.ok(text(one(deferredUsage.root, 'acf-quota')).includes('2.0 GB'));

    console.log('PASS: admin cloud files page renders the summary, tree and folder sizes, lists and searches files, copies paths, zips leaf folders, reconciles and deletes orphans after confirmation, and recovers from errors');
    process.exit(0);   // 页面里有 60 秒后才清理下载框架的定时器，不主动退出进程会挂着
})().catch(e => { console.error(e); process.exit(1); });
