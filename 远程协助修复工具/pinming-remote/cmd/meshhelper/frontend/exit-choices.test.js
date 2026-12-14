const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const nodes = new Map();
const context = vm.createContext({
  window: { addEventListener() {} },
  document: { getElementById(id) {
    if (!nodes.has(id)) nodes.set(id, { dataset: {} });
    return nodes.get(id);
  } },
  calls: [],
});
vm.runInContext(fs.readFileSync(__dirname + '/dist/app.js', 'utf8'), context);
vm.runInContext(`
  const first = { network_id: 'a', can_choose: true, chosen_exit_id: 1,
    exits: [{ id: 1, exit_member: 'seoul', label: '首尔', gateway: 'a1', ready: true }] };
  const second = { network_id: 'b', can_choose: true, chosen_exit_id: 2, chosen_fallback: true,
    exits: [{ id: 2, exit_member: 'seoul', label: '首尔', gateway: 'b1', ready: true },
      { id: 3, exit_member: 'seoul-home', label: '首尔家庭', gateway: 'b2', ready: true }] };
  lastOverview = { networks: [second, first], status: { active: true, networkId: 'b', gateway: 'b1' } };
  latency = { a1: -1, b1: 30, b2: 40 };
  renderPick(lastOverview);
  choose = async (net, id) => calls.push([net, id]);
`, context);
const picker = nodes.get('exitSelect');
assert.match(picker.innerHTML, /value="a\|1" selected>首尔 · 30 ms/);
assert.match(picker.innerHTML, /首尔家庭 · 40 ms/);
assert.equal((picker.innerHTML.match(/>首尔 ·/g) || []).length, 1);
assert.equal(nodes.get('exitLat').textContent, '延迟 30 ms');
picker.value = 'b|3';
vm.runInContext('onPick()', context).then(() => {
  assert.deepEqual(JSON.parse(JSON.stringify(context.calls)), [['b', 3]]);
}).catch(error => {
  console.error(error);
  process.exitCode = 1;
});
