const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const nodes=new Map(),el=id=>{if(!nodes.has(id))nodes.set(id,{});return nodes.get(id)};
let load,refresh,saved,settings={dnsProtection:false},status={updatedAt:new Date().toISOString(),mode:'global-dns',gateway:'192.168.43.99'},live={requested:'a',processed:'a',status:{active:true,mode:'global-dns',gateway:'192.168.43.99'}};
vm.runInNewContext(fs.readFileSync(__dirname+'/dist/dns-policy.js','utf8'),{document:{getElementById:el},window:{go:{meshdesk:{App:{RuleSettings:async()=>settings,LiveState:async()=>live,ApplicationProtectionStatus:async()=>status,SaveIndependentDNSProtection:async value=>{saved=value;return ''}}}},addEventListener:(_,fn)=>load=fn},setInterval:fn=>refresh=fn,Date,String});
(async()=>{
 await load();assert.match(el('independentDNSStatus').textContent,/已关闭/);
 el('independentDNSProtection').checked=true;await el('saveIndependentDNS').onclick();assert.equal(saved,true);
 settings.dnsProtection=true;await refresh();assert.match(el('independentDNSStatus').textContent,/尚未确认/);
 status.dnsBlocked=true;await refresh();assert.match(el('independentDNSStatus').textContent,/未确认接管/);status.dnsBlocked=false;
 status.dnsManaged=true;await refresh();assert.match(el('independentDNSStatus').textContent,/保持阻断/);
 status.dnsReady=true;status.browserPolicies=true;await refresh();assert.match(el('independentDNSStatus').textContent,/已就绪/);
 live.requested='b';await refresh();assert.doesNotMatch(el('independentDNSStatus').textContent,/已就绪/);live.processed='b';
 live.status.gateway='192.168.43.100';await refresh();assert.doesNotMatch(el('independentDNSStatus').textContent,/已就绪/);live.status.gateway=status.gateway;
 status.updatedAt='bad';await refresh();assert.match(el('independentDNSStatus').textContent,/无法确认/);
 status.updatedAt=new Date().toISOString();settings={applications:[{id:'claude'}]};await refresh();assert.match(el('independentDNSStatus').textContent,/已就绪/);
 settings={};await refresh();assert.match(el('independentDNSStatus').textContent,/等待后台恢复/);
 status.owner='clash';await refresh();assert.match(el('independentDNSStatus').textContent,/由 Clash/);assert.doesNotMatch(el('independentDNSStatus').textContent,/已就绪/);
 console.log('standalone DNS UI readiness and restoration passed');
})().catch(error=>{console.error(error);process.exitCode=1});
