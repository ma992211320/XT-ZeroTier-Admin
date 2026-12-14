const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const elements = new Map();
const el = id => {
  if (!elements.has(id)) elements.set(id, {value:'', checked:false, textContent:'', children:[], replaceChildren(){this.children=[];this.value='';}, appendChild(child){this.children.push(child);if(!this.value)this.value=child.value;}});
  return elements.get(id);
};
let load, refresh, saved, browserOpened;
const settings = {applications:[{id:'claude',paths:['C:\\Tools\\claude.exe']}]};
let status = {enabled:true, armed:true, applications:settings.applications, dnsReady:true};
let report = {updatedAt:new Date().toISOString(), label:'测试出口', gateway:'192.168.42.243', consistency:'unknown', checks:[{name:'WebRTC',state:'unknown',detail:'STUN 无应答，未验证'}], traces:[{domain:'claude.ai',state:'unknown',detail:'未取得 trace'}], processes:[{pid:7,path:'<script>not html</script>',detail:'未覆盖'}]};
const api = {
  RuleSettings:async()=>settings, ApplicationProtectionStatus:async()=>status, ApplicationRuleHits:async()=>'',
  BrowserCandidates:async()=>[{name:'Chrome',path:'C:\\Chrome\\chrome.exe'}],
  SaveApplicationPolicies:async raw=>{saved=JSON.parse(raw);return '';},
  ApplicationPreflight:async()=>report,
  OpenBrowserPreflight:async path=>{browserOpened=path;return '浏览器未保护';},
  PickApplicationExecutable:async()=> 'C:\\Tools\\child.exe',
  CoreStartupDiagnostics:async()=> '窗口 CS1.3.1\n后台 CS1.3.0\n<script>plain text</script>',
  OpenEnvironmentSettings:async()=>''
};
vm.runInNewContext(fs.readFileSync(__dirname+'/dist/application-policy.js','utf8'),{
  window:{go:{meshdesk:{App:api}},addEventListener:(_,fn)=>{load=fn;}},
  document:{getElementById:el,createElement:()=>({children:[],setAttribute(){},appendChild(child){this.children.push(child);}})}, setInterval:fn=>{refresh=fn;}, Date, String
});
(async()=>{
  await load();
  await el('inspectCoreStartup').onclick();
  assert.match(el('coreStartupDiagnostics').textContent,/后台 CS1\.3\.0/);
  assert.match(el('coreStartupDiagnostics').textContent,/<script>plain text<\/script>/);
  assert.match(el('appPolicyStatus').textContent,/无法确认/,'missing timestamp must not claim protection');
  status.updatedAt='invalid';await refresh();assert.match(el('appPolicyStatus').textContent,/无法确认/);
  status.updatedAt=new Date().toISOString();await refresh();assert.match(el('appPolicyStatus').textContent,/DNS 已由出口/);
  el('addProtectedBrowser').onclick();el('addProtectedBrowser').onclick();
  await el('pickClaudePath').onclick();await el('saveAppPolicy').onclick();
  assert.deepEqual(saved[0].paths,['C:\\Tools\\claude.exe','C:\\Chrome\\chrome.exe','C:\\Tools\\child.exe']);
  await el('openBrowserPreflight').onclick();assert.equal(browserOpened,'C:\\Chrome\\chrome.exe');assert.match(el('preflightStatus').textContent,/未保护/);
  await el('runPreflight').onclick();
  assert.match(el('preflightStatus').textContent,/1 项未验证/);
  assert.match(el('preflightReport').textContent,/claude.ai：未知/);
  assert.match(el('preflightReport').textContent,/<script>not html<\/script>/,'report is plain text');
  assert.equal(el('runPreflight').disabled,false);
  api.ApplicationPreflight=async()=>{throw Error('connection lost');};
  await el('runPreflight').onclick();assert.equal(el('preflightReport').textContent,'');assert.match(el('preflightStatus').textContent,/未知/);
  console.log('preflight UI interactions passed');
})().catch(error=>{console.error(error);process.exitCode=1;});
