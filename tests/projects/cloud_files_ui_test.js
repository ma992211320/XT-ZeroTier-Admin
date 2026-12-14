// 用户中心「云端文件」页的前端逻辑：纯函数 + 用手写 DOM shim 挂载页面，假 fetch，不连服务器。
// 运行：node tests/projects/cloud_files_ui_test.js
const fs = require('fs'), vm = require('vm'), assert = require('assert');

class Element {
    constructor(tag, doc) {
        this.tagName = tag.toUpperCase(); this.ownerDocument = doc; this.children = []; this.parentNode = null;
        this.attrs = {}; this.listeners = {}; this.className = ''; this._text = ''; this.style = {};
        this.hidden = false; this.disabled = false; this._value = undefined; this.focused = false;
    }
    get firstChild() { return this.children[0] || null; }
    appendChild(n) { if (n.parentNode) { n.parentNode.removeChild(n); } n.parentNode = this; this.children.push(n); return n; }
    removeChild(n) { const i = this.children.indexOf(n); if (i >= 0) { this.children.splice(i, 1); n.parentNode = null; } return n; }
    set textContent(v) { this.children = []; this._text = String(v); }
    get textContent() { return this._text + this.children.map(c => c.textContent).join(''); }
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
const document = {
    createElement: tag => new Element(tag, document),
    createTextNode: text => { const e = new Element('#text', document); e._text = String(text); return e; },
    getElementById: () => null,
    addEventListener: (t, fn) => { (docListeners[t] = docListeners[t] || []).push(fn); },
    emit: (t, ev) => (docListeners[t] || []).forEach(fn => fn(ev)),
    documentElement: new Element('html', null)
};

function walk(root) { return root.children.reduce((a, c) => a.concat([c], walk(c)), []); }
function byTag(root, tag) { return walk(root).filter(n => n.tagName === tag.toUpperCase()); }
function byClass(root, cls) { return walk(root).filter(n => n.className.split(/\s+/).includes(cls)); }
function text(node) { return node ? node.textContent : ''; }
const tick = () => new Promise(resolve => setImmediate(resolve));
const settle = async (n = 6) => { for (let i = 0; i < n; i++) { await tick(); } };

function load(fetchMock) {
    const ctx = {
        setTimeout, clearTimeout, Promise, Date, Array, Object, String, JSON, Error, Math, Number, encodeURIComponent, AbortController,
        fetch: (url, init) => fetchMock(url, init),
        URL: { createObjectURL: () => 'blob:test', revokeObjectURL() {} },
        Blob: class { constructor(parts, opts) { this.parts = parts; this.type = opts && opts.type; } },
        document
    };
    ctx.window = ctx;
    vm.runInNewContext(fs.readFileSync('public/js/cloud-files.js', 'utf8'), ctx);
    return ctx.XTCloudFiles;
}

const CF = load(() => Promise.reject(new Error('unused')));
// ---------------------------------------------------------------- 纯函数
assert.strictEqual(CF.previewKind('效果图.PNG'), 'image');
assert.strictEqual(CF.previewKind('施工图.pdf'), 'pdf');
assert.strictEqual(CF.previewKind('施工记录.mp4'), 'video');
assert.strictEqual(CF.previewKind('会议.m4a'), 'audio');
assert.strictEqual(CF.previewKind('说明.txt', 100), 'text');
assert.strictEqual(CF.previewKind('index.html', 100), 'text', 'html 按文本显示源码');
assert.strictEqual(CF.previewKind('大.txt', 2 * 1048576), 'none', '太大的文本不读');
assert.strictEqual(CF.previewKind('图纸.dwg'), 'none');
assert.strictEqual(CF.previewKind('logo.svg'), 'none', 'svg 永不内联');
assert.strictEqual(CF.previewKind('没有扩展名'), 'none');
assert.strictEqual(CF.fmtSize(0), '0 B');
assert.strictEqual(CF.fmtSize(1536), '1.5 KB');
assert.strictEqual(CF.fmtSize(5 * 1073741824), '5.0 GB');
assert.strictEqual(CF.fmtTime('2026-12-02 10:20:30'), '2026-12-02 10:20');
assert.match(CF.fmtTime(1700000000), /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/);
// 另一个 vm 上下文里产生的数组原型不同，数组比较用 deepEqual
assert.deepEqual(CF.crumbParts({ kind: 'scan', share: 'sc1', segs: ['docs', '2026'], status: { scan_shares: [{ id: 'sc1', name: '合同扫描' }], shares: [] } }).map(p => p[0]), ['合同扫描', 'docs', '2026']);
assert.deepEqual(CF.crumbParts({ kind: 'project', share: 'sh1', segs: ['2026'], category: '图纸', project: 'p1', status: { shares: [{ id: 'sh1', name: '一号楼', projects: [{ id: 'p1', name: '一号楼' }] }], scan_shares: [] } }).map(p => p[0]), ['一号楼', '一号楼', '图纸', '2026']);

// ---------------------------------------------------------------- 页面
(async () => {
    const calls = [];
    const status = {
        storage_online: true, storage_seen_at: '2026-12-02 18:00:00', quota: 20 * 1073741824, used: 3 * 1073741824, can_download: true, notice: '', role: 'owner',
        shares: [
            { id: 'sh1', name: '一号楼', download: true, upload: false, projects: [{ id: 'p1', name: '设计楼', categories: ['图纸', '合同'], retain: true }, { id: 'p2', name: '施工楼', categories: ['照片'], retain: false, pending: true }] },
            { id: 'sh2', name: '二号楼', download: true, upload: false, projects: [] }
        ],
        scan_shares: [{ id: 'sc1', name: '合同扫描', snapshot: 'rev1' }, { id: 'sc2', name: '竣工资料', snapshot: 'rev9', syncing: true, files_done: 11, files_total: 20 }],
        scan_waiting: [{ id: 'sc3', name: '旧图纸' }]
    };
    let scanFailOnce = false, listFail = null, textBody = '第一行\n<b>不是标签</b>', zipReply = null, extraProj = null;
    // sc2 首次同步中：第一页 2 条（还有更多），第二页因为清单变长而错位，重复带回上一页的 b；scan2Published 后不再带 syncing
    let scan2Published = false;
    const fetchMock = (url, init) => {
        const body = init && init.body ? JSON.parse(init.body) : {};
        calls.push({ url, body, headers: init && init.headers });
        if (url.endsWith('/api')) {
            if (body.op === 'licenses') { return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true, data: { licenses: [] } }) }); }
            if (body.op === 'status') { return Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data: status }) }); }
            if (body.op === 'zip') {   // 打包：默认成功并给出领取地址；zipReply 是 { ok: false, ... } 时报错，是函数时由测试决定何时回应
                const r = zipReply; zipReply = null;
                if (typeof r === 'function') { return new Promise(resolve => { r(resolve); }); }
                return Promise.resolve({ status: r && r.ok === false ? r.status : 200, json: () => Promise.resolve(r || { ok: true, data: { token: 'ab12', folder: 'docs', size: 10, count: 2, url: '/user/cloud-files/zip?token=ab12' } }) });
            }
            assert.strictEqual(body.op, 'list');
            if (listFail) { const c = listFail; listFail = null; return Promise.resolve({ status: c.status, json: () => Promise.resolve({ ok: false, code: c.code, message: c.message }) }); }
            if (body.kind === 'project') {
                const key = body.share_id + '|' + body.project_id + '|' + body.category + '|' + body.rel_dir;
                const data = (extraProj && extraProj[key]) || {   // extraProj：测试里临时换掉某个目录的内容
                    'sh1|p1|图纸|': { retain: true, dirs: ['2026'], files: [{ id: 11, name: '效果图.png', size: 4800, sha256: 'x', pending: false, by: '小李', time: '2026-12-02 14:23:00' }, { id: 12, name: '说明.docx', size: 2202009, pending: false, by: '', time: '2026-12-02 14:22:00' }, { id: 14, name: '备注.txt', size: 12, pending: true, by: '老王', time: '2026-12-02 14:21:00' }] },
                    'sh1|p1|图纸|2026': { retain: true, dirs: [], files: [{ id: 13, name: '施工图.pdf', size: 5242880, pending: false, by: '', time: '2026-12-01 09:00:00' }] },
                    'sh1|p1|合同|': { retain: true, dirs: [], files: [] }
                }[key];
                return Promise.resolve({ status: 200, json: () => Promise.resolve(data ? { ok: true, data } : { ok: false, code: 'NOT_FOUND', message: '没有这个目录' }) });
            }
            if (body.share_id === 'sc1') {
                if (scanFailOnce) { scanFailOnce = false; return Promise.resolve({ status: 409, json: () => Promise.resolve({ ok: false, code: 'SCAN_CHANGED', message: '目录已更新，请刷新' }) }); }
                const data = body.path === ''
                    ? { snapshot: 'rev1', has_more: false, entries: [{ path: 'docs', name: 'docs', is_dir: 1, mtime: 1700000000, file_id: 0, size: null }] }
                    : { snapshot: 'rev1', has_more: body.query === '', entries: [{ path: 'docs/s1.jpg', name: 's1.jpg', is_dir: 0, mtime: 1700000000, file_id: 21, size: 2048 }] };
                return Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data }) });
            }
            if (body.share_id === 'sc2') {
                const dir = { path: 'a', name: 'a', is_dir: 1, mtime: 1700000000, file_id: 0, size: null };
                const f = (path, id) => ({ path, name: path.split('/')[1], is_dir: 0, mtime: 1700000000, file_id: id, size: 100 });
                const page = body.offset >= 2 ? [f('a/b.pdf', 32), f('a/c.pdf', 33)] : [dir, f('a/b.pdf', 32)];
                const data = { snapshot: 'rev9', has_more: body.offset < 2, entries: page };
                if (!scan2Published) { data.syncing = true; data.files_done = body.offset >= 2 ? 15 : 13; data.files_total = 20; }
                return Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data }) });
            }
            return Promise.resolve({ status: 200, json: () => Promise.resolve({ ok: true, data: {} }) });
        }
        // 文本预览走下载地址；Blob 回退也走内联地址再取一次
        const hit = calls[calls.length - 1];
        if (url.indexOf('/download?') !== -1) { assert.ok(url.indexOf('file_id=14') !== -1, '文本预览应取下载地址'); }
        return Promise.resolve({ ok: true, status: 200, text: () => Promise.resolve(textBody), blob: () => { hit.blob = true; return Promise.resolve({ parts: [], type: '' }); } });
    };

    const CF2 = load(fetchMock);
    const root = new Element('div', document);
    root.setAttribute('data-cf-base', '/user/cloud-files');
    root.setAttribute('data-cf-csrf', 'tok');
    const ui = CF2.mount(root, { licenses: [{ id: 1, name: '设计院专机', role: 'owner', bound: true }] });
    const E = ui.elements;
    await settle();
    assert.strictEqual(calls[0].headers['X-CSRF-Token'], 'tok');
    assert.deepStrictEqual([calls[0].body.op, calls[0].body.license_id], ['status', '1']);
    assert.deepStrictEqual([calls[1].body.kind, calls[1].body.share_id, calls[1].body.project_id, calls[1].body.category, calls[1].body.rel_dir], ['project', 'sh1', 'p1', '图纸', '']);
    // 左栏：项目共享、扫描共享；首次同步中的可以点并标「同步中」，还没有任何版本的不可点
    const navItems = byClass(E.nav, 'cf-li');
    assert.deepStrictEqual(navItems.map(n => text(n.children[1])), ['一号楼', '二号楼', '合同扫描', '竣工资料', '旧图纸']);
    assert.strictEqual(navItems[0].className.split(/\s+/).includes('is-on'), true, '当前共享高亮');
    assert.strictEqual(navItems[3].disabled, false, '同步中的扫描共享可以点');
    assert.ok(text(navItems[3]).includes('同步中'));
    assert.strictEqual(navItems[4].disabled, true);
    assert.ok(text(navItems[4]).includes('等待同步'));
    assert.ok(text(E.onlineText).includes('储存端在线'));
    assert.ok(text(E.quotaText).includes('3.0 GB / 20.0 GB'), text(E.quotaText));
    assert.strictEqual(byTag(E.project, 'option').length, 2);
    assert.ok(text(byTag(E.project, 'option')[1]).includes('云端新建'), '待建项目的提示');
    assert.deepStrictEqual(byClass(E.cats, 'cf-chip').map(text), ['图纸', '合同']);

    // 列表：文件夹在前，行里是名称、大小、时间、状态、操作
    const rows = () => byTag(E.body, 'tr');
    let r = rows();
    assert.strictEqual(r.length, 4, '1 个文件夹 + 3 个文件');
    assert.strictEqual(text(byTag(r[0], 'span')[0]), '2026');
    assert.ok(r[0].className.includes('is-dir'));
    assert.strictEqual(text(byTag(r[1], 'td')[1]), '4.7 KB');
    assert.strictEqual(text(byTag(r[1], 'td')[2]), '2026-12-02 14:23');
    assert.strictEqual(text(byTag(r[1], 'td')[3]), '云端副本');
    assert.strictEqual(text(byTag(r[3], 'td')[3]), '等储存端收回');
    const link = byTag(r[1], 'a')[0];
    assert.strictEqual(link.getAttribute('href'), '/user/cloud-files/download?license_id=1&kind=project&file_id=11');
    assert.strictEqual(link.getAttribute('download'), '效果图.png');
    const acts = r => byTag(r, 'td')[4];
    assert.deepStrictEqual(byTag(acts(r[1]), 'button').map(text), ['查看']);
    assert.strictEqual(text(byTag(acts(r[1]), 'a')[0]), '下载');
    assert.deepStrictEqual(byTag(acts(r[2]), 'button'), [], 'docx 没有查看按钮');
    assert.strictEqual(text(byTag(acts(r[2]), 'a')[0]), '下载');
    assert.strictEqual(text(E.crumb), '一号楼设计楼图纸');

    // 进文件夹、回上一级
    byTag(r[0], 'button')[0].emit('click');
    await settle();
    r = rows();
    assert.strictEqual(r.length, 2);
    assert.ok(text(r[0]).includes('上一级'));
    // 「上一级」的占位格子和文件行用同样的列 class，窄屏按 class 隐藏列时才对得齐
    assert.deepStrictEqual(byTag(r[0], 'td').map(c => c.className), byTag(r[1], 'td').map(c => c.className), '上一级行的列 class');
    assert.strictEqual(text(byTag(r[1], 'span')[0]), '施工图.pdf');
    assert.ok(text(E.crumb).includes('2026'));
    assert.strictEqual(calls[calls.length - 1].body.rel_dir, '2026');
    byTag(r[0], 'button')[0].emit('click');
    await settle();
    assert.strictEqual(rows().length, 4);

    // 分类、项目切换都重新取目录
    byClass(E.cats, 'cf-chip')[1].emit('click');
    await settle();
    const last = calls[calls.length - 1].body;
    assert.deepStrictEqual([last.category, last.rel_dir], ['合同', '']);
    E.project.value = 'p2'; E.project.emit('change');
    await settle();
    assert.deepStrictEqual([calls[calls.length - 1].body.project_id, calls[calls.length - 1].body.category], ['p2', '照片']);

    // 扫描共享：按文件夹、搜索、快照变化自动重读
    ui.selectShare('scan', 'sc1');
    await settle();
    assert.strictEqual(E.searchWrap.hidden, false);
    assert.strictEqual(E.project.hidden, true);
    assert.strictEqual(text(byTag(rows()[0], 'span')[0]), 'docs');
    byTag(rows()[0], 'button')[0].emit('click');
    await settle();
    assert.deepStrictEqual([calls[calls.length - 1].body.path, calls[calls.length - 1].body.snapshot], ['docs', 'rev1']);
    assert.strictEqual(text(byTag(rows()[1], 'span')[0]), 's1.jpg');
    E.search.value = ' s1 '; E.search.emit('input');
    await new Promise(resolve => setTimeout(resolve, 400));
    assert.strictEqual(calls[calls.length - 1].body.query, 's1');
    assert.ok(text(E.crumb).includes('清除搜索「s1」'));
    const before = calls.filter(c => c.body.op === 'status').length;
    scanFailOnce = true;
    ui.selectShare('project', 'sh1');
    ui.selectShare('scan', 'sc1');
    await settle();
    assert.deepStrictEqual(rows().map(x => text(byTag(x, 'span')[0])), ['docs'], '快照变化后重读成功');
    assert.ok(calls.filter(c => c.body.op === 'status').length > before, 'SCAN_CHANGED 后重新取状态');

    // 预览：图片走内联地址，上一个/下一个按钮的可用状态
    byTag(rows()[0], 'button')[0].emit('click');
    await settle();
    ui.openPreview(0);
    assert.strictEqual(E.modal.hidden, false);
    assert.strictEqual(text(E.modalTitle), 's1.jpg');
    assert.strictEqual(E.modalOpen.getAttribute('href'), '/user/cloud-files/inline?license_id=1&kind=scan&file_id=21');
    assert.strictEqual(E.modalDownload.getAttribute('href'), '/user/cloud-files/download?license_id=1&kind=scan&file_id=21');
    assert.strictEqual(E.modalDownload.getAttribute('download'), 's1.jpg');
    const img = byTag(E.modalBody, 'img')[0];
    assert.strictEqual(img.getAttribute('src'), '/user/cloud-files/inline?license_id=1&kind=scan&file_id=21');
    assert.strictEqual(img.hidden, true, '加载完成前不显示');
    img.emit('load');
    assert.strictEqual(img.hidden, false);
    assert.strictEqual(E.modalPrev.disabled, true);
    assert.strictEqual(E.modalNext.disabled, true);
    document.emit('keydown', { key: 'Escape' });
    assert.strictEqual(E.modal.hidden, true);
    assert.strictEqual(document.documentElement.classList.contains('cf-lock'), false);

    // 不能在线看的格式：只有下载，没有「新窗口打开」
    ui.selectShare('project', 'sh1');
    await settle();
    ui.openPreview(2);
    assert.strictEqual(text(E.modalTitle), '说明.docx');
    assert.strictEqual(E.modalOpen.hidden, true);
    assert.ok(text(E.modalBody).includes('这个格式不能在线查看'));
    ui.closePreview();

    // 文本：取回来按纯文本显示，标签不被当成页面
    ui.openPreview(3);
    await settle();
    const pre = byTag(E.modalBody, 'pre')[0];
    assert.strictEqual(pre.textContent, textBody, 'html 标签应原样显示');
    assert.strictEqual(byTag(E.modalBody, 'b').length, 0);
    ui.closePreview();

    // 图片内联地址加载失败且文件不大：改为取到内存再用 Blob 显示
    ui.selectShare('scan', 'sc1');
    await settle();
    byTag(rows()[0], 'button')[0].emit('click');
    await settle();
    ui.openPreview(0);
    const img2 = byTag(E.modalBody, 'img')[0];
    img2.emit('error');
    await settle();
    const img3 = byTag(E.modalBody, 'img');
    assert.strictEqual(img3.length, 1);
    assert.strictEqual(img3[0].getAttribute('src'), 'blob:test');
    assert.ok(calls.some(c => c.url.indexOf('/inline?') !== -1 && c.url.indexOf('file_id=21') !== -1 && c.blob), '应再取一次内联地址的内容');
    ui.closePreview();

    // 首次同步中的扫描共享：能进去看已经同步到的部分，列表上方有提示；翻页遇到错位的重复条目按路径去重
    ui.selectShare('scan', 'sc2');
    await settle();
    assert.strictEqual(E.syncNote.hidden, false);
    assert.ok(text(E.syncNote).includes('已同步 13 / 共 20 个文件'), text(E.syncNote));
    assert.strictEqual(E.syncBar.hidden, false, '知道总数时显示进度条');
    assert.strictEqual(E.syncFill.style.width, '65%', '进度条按已同步比例');
    assert.deepStrictEqual(rows().map(x => text(byTag(x, 'span')[0])), ['a', 'b.pdf']);
    assert.strictEqual(E.more.hidden, false, '还有更多');
    byTag(E.more, 'button')[0] ? null : E.more.emit('click');
    await settle();
    assert.strictEqual(calls[calls.length - 1].body.offset, 2, '第二页从上一页的条数处接着取');
    assert.deepStrictEqual(rows().map(x => text(byTag(x, 'span')[0])), ['a', 'b.pdf', 'c.pdf'], '重复带回的 b.pdf 只留一条');
    assert.ok(text(E.syncNote).includes('已同步 15 / 共 20 个文件'), '提示里的进度跟着更新');
    assert.strictEqual(E.syncFill.style.width, '75%');
    assert.strictEqual(E.more.hidden, true);
    // 同步完成：版本号不变，只是返回里不再带 syncing，提示和左栏标记收起，不用重取状态
    const statusCalls = calls.filter(c => c.body.op === 'status').length;
    scan2Published = true;
    byTag(rows()[0], 'button')[0].emit('click');
    await settle();
    assert.strictEqual(E.syncNote.hidden, true, '同步完成后提示收起');
    assert.strictEqual(text(byClass(E.nav, 'cf-li')[3]).includes('同步中'), false, '左栏的同步中标记收起');
    assert.strictEqual(calls.filter(c => c.body.op === 'status').length, statusCalls);
    assert.strictEqual(calls[calls.length - 1].body.snapshot, 'rev9', '接着用同一个版本号');

    // 业务错误：显示说明和重试；重试后恢复
    ui.selectShare('project', 'sh1');
    await settle();
    listFail = { code: 'FORBIDDEN', status: 403, message: '没有这个共享的下载权限' };
    byClass(E.cats, 'cf-chip')[1].emit('click');
    await settle();
    assert.strictEqual(rows().length, 0);
    assert.ok(text(E.empty).includes('暂时不能查看') && text(E.empty).includes('没有这个共享的下载权限'));
    byTag(E.empty, 'button')[0].emit('click');
    await settle();
    assert.strictEqual(rows().length, 0, '合同分类为空');
    assert.ok(text(E.empty).includes('这个目录在云端还没有文件'), '重试后显示空目录');

    // 打包下载：只有末端文件夹（里面没有子文件夹）有按钮，共享的根目录没有。点了先问服务器打包，拿到领取地址后让隐藏的框架去下载，页面不跳走
    assert.strictEqual(E.zip.hidden, true, '项目共享根目录不显示打包下载');
    ui.selectShare('scan', 'sc1');
    await settle();
    assert.strictEqual(E.zip.hidden, true, '扫描共享根目录不显示打包下载');
    byTag(rows()[0], 'button')[0].emit('click');   // 进 docs：只有文件的末端文件夹
    assert.strictEqual(E.zip.hidden, true, '换了目录、新列表还没读到时不显示');
    await settle();
    assert.strictEqual(E.zip.hidden, false, '末端文件夹显示打包下载');
    assert.ok(text(E.crumb).includes('docs') && E.zip.parentNode.children[0] === E.crumb, '按钮在面包屑这一行');
    assert.strictEqual(E.zipLine.hidden, true);
    let release;
    zipReply = resolve => { release = () => resolve({ status: 200, json: () => Promise.resolve({ ok: true, data: { token: 'ab12', folder: 'docs', size: 10, count: 2, url: '/user/cloud-files/zip?token=ab12' } }) }); };
    E.zip.emit('click');
    await settle();
    const zc = calls[calls.length - 1];
    assert.deepStrictEqual([zc.body.op, zc.body.kind, zc.body.license_id, zc.body.share_id, zc.body.path, zc.body.snapshot], ['zip', 'scan', '1', 'sc1', 'docs', 'rev1']);
    assert.strictEqual(E.zip.disabled, true, '打包期间按钮不可再点');
    assert.strictEqual(text(E.zipText), '正在打包…');
    assert.strictEqual(byTag(root, 'iframe').length, 0, '打包完成前不去领');
    release();
    await settle();
    const frame = byTag(root, 'iframe')[0];
    assert.strictEqual(frame.getAttribute('src'), '/user/cloud-files/zip?token=ab12', '领取地址交给隐藏的框架');
    assert.strictEqual(frame.hidden, true);
    assert.strictEqual(E.zip.disabled, false, '打包完成后按钮恢复');
    assert.ok(text(E.zipText).includes('下载'), text(E.zipText));
    assert.strictEqual(E.zipLine.hidden, true, '成功时不显示提示');
    // 太大：按钮恢复，原因显示在按钮下面，列表不受影响
    zipReply = { ok: false, status: 413, code: 'ZIP_TOO_LARGE', message: '这个文件夹有 3.2 GB，一次最多打包 1 GB' };
    E.zip.emit('click');
    await settle();
    assert.strictEqual(E.zip.disabled, false);
    assert.strictEqual(text(E.zipText), '打包下载');
    assert.strictEqual(E.zipLine.hidden, false);
    assert.ok(text(E.zipNote).includes('一次最多打包 1 GB'), text(E.zipNote));
    assert.ok(rows().length >= 2, '列表还在');
    assert.strictEqual(byTag(root, 'iframe').length, 1, '失败时不再去领');
    // 扫描共享刚好发布了新版本：刷新页面数据，让用户再点一次
    const statusesBefore = calls.filter(c => c.body.op === 'status').length;
    zipReply = { ok: false, status: 409, code: 'SCAN_CHANGED', message: '目录已更新，请刷新后再打包' };
    E.zip.emit('click');
    await settle();
    assert.ok(calls.filter(c => c.body.op === 'status').length > statusesBefore, 'SCAN_CHANGED 后重新取状态');
    assert.ok(text(E.zipNote).includes('再点一次'), text(E.zipNote));
    // 搜索时列表是搜索结果，不是这个文件夹的内容：按钮收起；清除搜索后再出现
    E.search.value = 's1'; E.search.emit('input');
    await new Promise(resolve => setTimeout(resolve, 400));
    assert.strictEqual(E.zip.hidden, true, '搜索时不显示打包下载');
    byTag(E.crumb, 'button').slice(-1)[0].emit('click');
    await settle();
    assert.strictEqual(E.zip.hidden, false, '清除搜索后恢复');
    // 里面有子文件夹的不是末端：没有按钮（sc2 的列表里一直有一个文件夹和文件）
    ui.selectShare('scan', 'sc2');
    await settle();
    byTag(rows()[0], 'button')[0].emit('click');
    await settle();
    assert.deepStrictEqual(rows().slice(1).map(x => text(byTag(x, 'span')[0])), ['a', 'b.pdf'], '进入后的列表里有文件夹 a');
    assert.strictEqual(E.zip.hidden, true, '有子文件夹的文件夹不显示打包下载');
    // 项目共享：带项目、分类、子目录；有子目录的目录同样没有按钮，进到末端才有
    ui.selectShare('project', 'sh1');
    await settle();
    assert.strictEqual(E.zip.hidden, true, '项目根目录不显示');
    assert.strictEqual(E.zipLine.hidden, true, '换目录后上次的提示收起');
    extraProj = {
        'sh1|p1|图纸|2026': { retain: true, dirs: ['资料'], files: [{ id: 13, name: '施工图.pdf', size: 5242880, pending: false, by: '', time: '2026-12-01 09:00:00' }] },
        'sh1|p1|图纸|2026/资料': { retain: true, dirs: [], files: [{ id: 15, name: '大样图.pdf', size: 10, pending: false, by: '', time: '' }] }
    };
    byTag(rows()[0], 'button')[0].emit('click');   // 进 2026：有文件，也有子目录
    await settle();
    assert.strictEqual(E.zip.hidden, true, '项目目录里有子目录时不显示');
    byTag(rows()[1], 'button')[0].emit('click');   // 进 2026/资料
    await settle();
    assert.strictEqual(E.zip.hidden, false, '项目目录的末端文件夹显示');
    zipReply = { ok: false, status: 503, code: 'ZIP_BUSY', message: '正在打包的人太多，请过几分钟再试' };
    E.zip.emit('click');
    await settle();
    const zp = calls[calls.length - 1].body;
    assert.deepStrictEqual([zp.op, zp.kind, zp.share_id, zp.project_id, zp.category, zp.rel_dir, zp.path, zp.snapshot], ['zip', 'project', 'sh1', 'p1', '图纸', '2026/资料', undefined, undefined]);
    assert.ok(text(E.zipNote).includes('过几分钟再试'));

    // 没有任何可访问的储存端
    const root2 = new Element('div', document);
    root2.setAttribute('data-cf-csrf', 'tok');
    CF2.mount(root2, {});
    await settle();
    assert.ok(text(root2).includes('还没有可访问的储存端'));

    // 首屏不等容量和进度统计；切换储存端时，上一台尚未返回的请求不应覆盖新页面。
    const pending = [];
    const CF3 = load((url, init) => new Promise(resolve => {
        const finish = data => resolve({ status: 200, json: () => Promise.resolve({ ok: true, data }) });
        pending.push({ body: JSON.parse(init.body), signal: init.signal, finish });
    }));
    const root3 = new Element('div', document);
    const fast = CF3.mount(root3, { licenses: [{ id: 1, name: '第一台' }, { id: 2, name: '第二台' }] });
    const F = fast.elements;
    const draft = snapshot => ({
        shares: [], used: null, quota: 4096,
        scan_shares: [{ id: 'scan', name: '扫描', syncing: true, snapshot, files_done: null, files_total: 100 }]
    });
    const directory = (snapshot, name) => ({
        snapshot, syncing: true, files_done: null, files_total: 100,
        entries: [{ path: name, name, is_dir: 1 }]
    });
    assert.match(text(F.empty), /正在读取储存端和共享/);
    assert.strictEqual(pending[0].body.include_metrics, false);
    pending[0].finish(draft('first'));
    await settle();
    assert.match(text(F.empty), /正在读取目录/);
    assert.strictEqual(pending[1].body.include_progress, false);
    assert.strictEqual(pending[1].body.snapshot, 'first');
    pending[1].finish(directory('first', '第一台的目录'));
    await settle();
    assert.match(text(F.body), /第一台的目录/);
    assert.doesNotMatch(text(F.syncNote), /已同步 0/);
    assert.strictEqual(pending[2].body.op, 'metrics');
    byTag(F.body, 'button')[0].emit('click');
    F.license.value = '2';
    F.license.emit('change');
    assert.strictEqual(pending[2].signal.aborted, true);
    assert.strictEqual(pending[3].signal.aborted, true);
    assert.strictEqual(text(F.body), '');
    pending[2].finish({ used: 999, scan_progress: [{ id: 'scan', snapshot: 'first', files_done: 99, files_total: 100 }] });
    pending[3].finish(directory('first', '不应显示'));
    pending[4].finish(draft('second'));
    await settle();
    pending[5].finish(directory('second', '第二台的目录'));
    await settle();
    assert.match(text(F.body), /第二台的目录/);
    assert.doesNotMatch(text(F.body), /不应显示/);
    pending[6].finish({ used: 2048, scan_progress: [{ id: 'scan', snapshot: 'second', files_done: 51, files_total: 100 }] });
    await settle();
    assert.match(text(F.quotaText), /2\.0 KB \/ 4\.0 KB/);
    assert.match(text(F.syncNote), /已同步 51 \/ 共 100 个文件/);

    const requests = [];
    const alias = '项目根目录 / 未分类文件';
    const projectRoot = load((url, init) => {
        const b = JSON.parse(init.body);
        let data = {};
        if (b.op === 'status') {
            data = { role:'member', can_download:true, shares:[{id:'sh', name:'项目', download:true, projects:[{id:'p', name:'项目一', categories:[alias], retain:true}]}] };
        } else if (b.op === 'list') {
            requests.push(b);
            const name = b.query ? '搜索.pdf' : '同名.pdf';
            const path = (b.offset ? '乙/' : '甲/') + name;
            data = {retain:true, dirs:[], files:[{id:b.offset ? 22 : 11, name, path, size:7}], has_more:!b.offset};
        }
        return Promise.resolve({status:200, json:() => Promise.resolve({ok:true,data})});
    });
    const location = new Element('div',document);
    const P = projectRoot.mount(location,{licenses:[{id:1,name:'专机'}]}).elements;
    await settle();
    assert.strictEqual(requests[0].limit,200);
    assert.strictEqual(requests[0].category,alias);
    assert.strictEqual(P.more.hidden,false);
    P.more.emit('click');
    await settle();
    assert.strictEqual(requests[1].offset,1);
    assert.strictEqual(byTag(P.body,'tr').length,2,'same basename from two paths remains visible');
    P.search.value='搜索'; P.search.emit('input');
    await new Promise(resolve=>setTimeout(resolve,330)); await settle();
    assert.strictEqual(requests[2].query,'搜索');
    assert.strictEqual(requests[2].offset,0);
    assert.match(text(P.body),/甲\/搜索.pdf/);

    console.log('PASS: cloud files page renders shares, folders, search and preview within permissions, zips a leaf folder only, and recovers from stale snapshots and errors');
})().catch(error => { console.error(error); process.exitCode = 1; });
