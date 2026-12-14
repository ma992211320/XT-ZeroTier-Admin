const fs = require('fs'), assert = require('assert');
const { JSDOM } = require('../../远程协助修复工具/pinming-projects/tools/jsdom/node_modules/jsdom');
const dom = new JSDOM(fs.readFileSync(process.argv[2], 'utf8'), { url: 'https://example.test/admin/mesh-devices', runScripts: 'outside-only', pretendToBeVisual: true });
const w = dom.window, doc = w.document, intervals = new Map(), calls = [];
let timer = 0, output = { state: 'sent' }, pollFails = false, delayCommand;
w.setTimeout = () => ++timer;
w.clearTimeout = () => {};
w.setInterval = fn => { intervals.set(++timer, fn); return timer; };
w.clearInterval = id => intervals.delete(id);
w.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
w.fetch = async (url, options) => {
    calls.push({ url, body: new URLSearchParams(options.body) });
    if (url.endsWith('/live-status')) return { ok: true, json: async () => ({ ok: true, data: { devices: [], fetched_at: new Date().toISOString() } }) };
    if (url.endsWith('/command-status')) {
        if (pollFails) throw Error('network interrupted');
        return { json: async () => ({ ok: true, data: output }) };
    }
    if (delayCommand) await new Promise(resolve => { delayCommand.resolve = resolve; });
    return { json: async () => ({ ok: true, data: { id: 42 } }) };
};
const tick = () => new Promise(resolve => setImmediate(resolve));
const poll = async () => { assert.strictEqual(intervals.size, 1); [...intervals.values()][0](); await tick(); };
(async () => {
    w.eval([...doc.scripts].find(s => s.textContent.includes('function refreshLive()')).textContent);
    await tick();
    for (const type of ['diagnose', 'repair-proxy', 'proxy-off']) {
        const button = doc.querySelector(`button[data-cmd="${type}"]:not(:disabled)`);
        assert(button, `missing enabled ${type}`);
        button.click(); await tick();
        const request = calls.at(-1);
        assert.strictEqual(request.url, '/admin/mesh-devices/command');
        assert.strictEqual(request.body.get('node_id'), '2222222222');
        assert.strictEqual(request.body.get('type'), type);
        assert.strictEqual(request.body.get('csrf_token'), 'tok');
        output = { state: 'sent' }; await poll();
        assert(doc.getElementById('mdState').textContent.includes('正在执行'));
        pollFails = true; await poll();
        assert(doc.getElementById('mdState').textContent.includes('正在重试'));
        pollFails = false;
        output = { state: 'done', ok: type !== 'repair-proxy', output: '<img src=x> 端口占用或操作结果' };
        await poll();
        assert.strictEqual(doc.getElementById('mdState').textContent, type === 'repair-proxy' ? '失败' : '完成');
        assert.strictEqual(doc.querySelector('#mdOut img'), null);
        assert(doc.getElementById('mdOut').textContent.includes('<img src=x>'));
        assert.strictEqual(intervals.size, 0);
    }
    // Closing while the command is being sent must not restart polling later.
    delayCommand = {};
    doc.querySelector('[data-cmd="diagnose"]').click();
    await tick();
    doc.getElementById('mdDialog').dispatchEvent(new w.Event('close'));
    delayCommand.resolve(); await tick();
    assert.strictEqual(intervals.size, 0);
    console.log('PASS: Linux diagnosis/repair/disable commands, CSRF and target identity, pending/sent/done, repair failure, poll retry, safe output and close cancellation');
    w.close();
})().catch(error => { console.error(error); process.exitCode = 1; w.close(); });
