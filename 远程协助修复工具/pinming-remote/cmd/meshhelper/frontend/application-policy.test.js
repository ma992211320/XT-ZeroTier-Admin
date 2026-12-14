const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const elements = new Map();
const el = id => { if (!elements.has(id)) elements.set(id, { value: '', checked: false, textContent: '' }); return elements.get(id); };
let load, interval, saved;
let settings = { applications: [{ id: 'claude', paths: ['C:\\Tools\\claude.exe'] }] };
let status = { enabled: false, armed: false };
const api = {
  DNSProtectionDiagnostics: async () => ({ adapters: [{ name: 'Wi-Fi', active: true, servers: ['127.0.0.1'], dhcp: false }], policies: [{key:'Chrome',name:'DnsOverHttpsMode',applied:true}] }),
  RuleSettings: async () => settings,
  ApplicationProtectionStatus: async () => status,
  ApplicationRuleHits: async () => '[TCP] <script> is plain text',
  SaveApplicationPolicies: async raw => { saved = JSON.parse(raw); return ''; }
};
vm.runInNewContext(fs.readFileSync(__dirname + '/dist/application-policy.js', 'utf8'), {
  window: { go: { meshdesk: { App: api } }, addEventListener: (_, fn) => { load = fn; } },
  document: { getElementById: el }, setInterval: fn => { interval = fn; }, Date, String
});
(async () => {
  await load();
  assert.equal(el('claudeEnabled').checked, true);
  assert.equal(el('claudePaths').value, 'C:\\Tools\\claude.exe');
  assert.match(el('appPolicyStatus').textContent, /尚未确认受保护/);
  assert.equal(el('appRuleHits').textContent, '[TCP] <script> is plain text');
  el('codexEnabled').checked = true;
  el('codexPaths').value = ' C:\\Tools\\codex.exe \n';
  await el('saveAppPolicy').onclick();
  assert.equal(saved[1].paths[0], 'C:\\Tools\\codex.exe');
  assert.match(el('appPolicyStatus').textContent, /等待后台应用/);
  status = { enabled: true, armed: true, applications: settings.applications, updatedAt: new Date().toISOString() };
  await interval();
  assert.match(el('appPolicyStatus').textContent, /DNS 等待出口/);
  status.dnsReady = true;
  await interval();
  assert.match(el('appPolicyStatus').textContent, /DNS 已由出口接管/);
  await el('inspectDNS').onclick();
  assert.match(el('dnsDiagnostics').textContent, /127.0.0.1/);
  assert.match(el('dnsDiagnostics').textContent, /DnsOverHttpsMode/);
  status.applications = [{ id: 'claude', paths: ['C:\\Other\\claude.exe'] }];
  await interval();
  assert.match(el('appPolicyStatus').textContent, /尚未确认受保护/);
  status = { enabled: true, armed: true, updatedAt: '2020-01-01T00:00:00Z' };
  await interval();
  assert.match(el('appPolicyStatus').textContent, /无法确认/);
  console.log('application policy UI interactions passed');
})().catch(error => { console.error(error); process.exitCode = 1; });
