const fs = require('fs'), vm = require('vm'), assert = require('assert');
const source = fs.readFileSync('app/modules/router/views/admin/routers.php', 'utf8').split('<script>')[1].split('</script>')[0];
const summary = { textContent: '', classList: { toggle() {} } };
const switches = [], requests = [];
const form = {
    querySelector: () => ({ value: 'csrf-fixture' }),
    querySelectorAll: () => switches.filter(btn => btn.checked === 'true')
};
function makeSwitch(networkId, checked = false, enableReason = '') {
    const label = { textContent: '' }, status = { textContent: '' };
    const btn = {
        checked: String(checked), disabled: false,
        dataset: { networkId, routerId: '7', memberId: 'abcdef1234', enableReason },
        getAttribute() { return this.checked; },
        setAttribute(name, value) { this.checked = value; },
        querySelector() { return label; },
        closest(selector) { return selector === 'form' ? form : { querySelector: () => status }; },
        addEventListener(name, callback) { this.click = callback; },
        status, label
    };
    switches.push(btn);
    return btn;
}
const first = makeSwitch('12'), second = makeSwitch('13', true, '网络已失效');
const context = {
    URLSearchParams, location: { hash: '' },
    document: {
        getElementById: id => id === 'kr-exit-summary-7' ? summary : null,
        querySelectorAll: selector => selector === '.kr-exit-switch' ? switches : []
    },
    fetch(url, options) {
        return new Promise((resolve, reject) => requests.push({ url, options, resolve, reject }));
    }
};
vm.runInNewContext(source, context);
const tick = () => new Promise(resolve => setImmediate(resolve));
const succeed = request => request.resolve({ json: async () => ({ ok: true, data: { exit_id: 42 } }) });
(async () => {
    first.click();
    assert(first.disabled, 'must block duplicate requests');
    first.click();
    assert.strictEqual(requests.length, 1);
    const request = requests[0];
    assert.strictEqual(request.url, '/admin/network-exit/mark');
    assert.strictEqual(request.options.method, 'POST');
    assert.strictEqual(request.options.credentials, 'same-origin');
    assert.deepStrictEqual(Object.fromEntries(request.options.body), {
        csrf_token: 'csrf-fixture', network_id: '12', member_id: 'abcdef1234', enabled: '1'
    });
    assert.strictEqual(first.checked, 'false', 'must await server success');
    succeed(request); await tick();
    assert.strictEqual(first.checked, 'true');
    assert(!first.disabled);
    assert.strictEqual(first.label.textContent, '已开启');
    assert(first.status.textContent.includes('等待路由器生效'));
    assert.strictEqual(summary.textContent, '已开启 2 个网络');

    first.click();
    assert.strictEqual(requests[1].options.body.get('enabled'), '0');
    requests[1].resolve({ json: async () => ({ ok: false, message: '页面已过期，请刷新后重试' }) });
    await tick();
    assert.strictEqual(first.checked, 'true', 'server rejection must keep existing state');
    assert(first.status.textContent.includes('页面已过期'));
    assert(!first.disabled);

    first.click(); requests[2].reject(new Error('请求失败')); await tick();
    assert.strictEqual(first.checked, 'true', 'network error must keep existing state');
    assert(!first.disabled);

    first.click(); succeed(requests[3]); await tick();
    assert.strictEqual(first.checked, 'false');
    assert.strictEqual(second.checked, 'true', 'must not alter other network');
    assert.strictEqual(summary.textContent, '已开启 1 个网络');

    second.click(); succeed(requests[4]); await tick();
    assert.strictEqual(second.checked, 'false');
    assert(second.disabled, 'must not re-enable an unavailable network after switching off');
    assert(second.status.textContent.includes('网络已失效'));
    assert.strictEqual(summary.textContent, '未开启');
    console.log('PASS: admin exit switches save immediately with CSRF, prevent duplicate requests, reflect success, preserve state on failure and isolate networks');
})().catch(error => { console.error(error); process.exitCode = 1; });
