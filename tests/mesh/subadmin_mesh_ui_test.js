const fs = require('fs'), assert = require('assert');
const { JSDOM } = require('../../远程协助修复工具/pinming-projects/tools/jsdom/node_modules/jsdom');
const dom = new JSDOM(fs.readFileSync(process.argv[2], 'utf8'), {
    url: 'https://example.test/user/mesh-devices', runScripts: 'outside-only', pretendToBeVisual: true
});
const w = dom.window, document = w.document, calls = [], intervals = new Map();
let timer = 0;
w.setTimeout = () => ++timer;
w.clearTimeout = () => {};
w.setInterval = callback => { intervals.set(++timer, callback); return timer; };
w.clearInterval = id => intervals.delete(id);
w.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
w.fetch = async (url, options) => {
    calls.push({ url, body: new URLSearchParams(options.body) });
    let data;
    switch (url) {
        case '/user/mesh-devices/live-status':
            data = { devices: [{ node_id: '2222222222', online: true, idle_seconds: 0, last_seen: '2026-10-26 12:00:00',
                links: [{ name: '出口', state: 'measured', latency_ms: 32 }],
                traffic: { user_id: 10, state: 'none', month: '2026-10', used_percent: 0, used: 0, quota: 0, remaining: 0, active_plans: 0 }
            }] };
            break;
        case '/user/mesh-devices/command': data = { id: 42 }; break;
        case '/user/mesh-devices/command-status':
            data = { state: 'done', ok: true, output: '支持 · 延迟 238 ms <img src=x>' }; break;
        default: throw new Error('Unexpected or admin-only request: ' + url);
    }
    return { ok: true, json: async () => ({ ok: true, data }) };
};
const tick = () => new Promise(resolve => setImmediate(resolve));
(async () => {
    const script = Array.from(document.scripts).find(s => s.textContent.includes('function refreshLive()'));
    w.eval(script.textContent);
    await tick();
    assert.strictEqual(calls[0].url, '/user/mesh-devices/live-status');
    assert.strictEqual(calls[0].body.get('csrf_token'), 'scoped-csrf');
    assert(document.querySelector('[data-device="2222222222"] [data-latency]').textContent.includes('32 ms'));
    assert(Array.from(document.querySelectorAll('[data-traffic-link]')).every(link => link.hidden && !link.hasAttribute('href')));
    const test = document.querySelector('button[data-cmd="test"]:not(:disabled)');
    test.click(); await tick();
    assert.strictEqual(calls[1].url, '/user/mesh-devices/command');
    assert.strictEqual(calls[1].body.get('node_id'), '2222222222');
    assert.strictEqual(calls[1].body.get('type'), 'test');
    assert.strictEqual(calls[1].body.get('csrf_token'), 'scoped-csrf');
    assert.strictEqual(intervals.size, 1);
    [...intervals.values()][0](); await tick();
    assert.strictEqual(calls[2].url, '/user/mesh-devices/command-status');
    assert.strictEqual(calls[2].body.get('id'), '42');
    assert.strictEqual(document.getElementById('mdState').textContent, '完成');
    assert(document.getElementById('mdOut').textContent.includes('延迟 238 ms'));
    assert.strictEqual(document.querySelector('#mdOut img'), null);
    assert.strictEqual(intervals.size, 0);
    console.log('PASS: subadmin live refresh, CSRF, scoped remote commands/polling, hidden admin controls and safe output');
    w.close();
})().catch(error => { console.error(error); process.exitCode = 1; w.close(); });
