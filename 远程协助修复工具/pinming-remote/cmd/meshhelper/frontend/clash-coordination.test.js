const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const nodes=new Map(),el=id=>{if(!nodes.has(id))nodes.set(id,{});return nodes.get(id)};
let load,refresh,saved,status={owner:'clash',detail:'代理链路已检测',updatedAt:new Date().toISOString(),failures:0,successes:1};
vm.runInNewContext(fs.readFileSync(__dirname+'/dist/clash-coordination.js','utf8'),{document:{getElementById:el},window:{go:{meshdesk:{App:{RuleSettings:async()=>({}),ClashCoordinationStatus:async()=>status,SaveClashCoordination:async enabled=>{saved=enabled;return ''}}}},addEventListener:(_,fn)=>load=fn},setInterval:fn=>refresh=fn,Date,String});
(async()=>{await load();assert.equal(el('clashCoordination').checked,true);assert.match(el('clashCoordinationStatus').textContent,/Clash Verge/);
 status={...status,owner:'xt',detail:'Clash 连续失败，XT 接手',failures:3};await refresh();assert.match(el('clashCoordinationStatus').textContent,/XT 接手/);
 status={...status,owner:'transition',fallbackReady:true,detail:'验证中'};await refresh();assert.match(el('clashCoordinationStatus').textContent,/交接中/);assert.match(el('clashCoordinationStatus').textContent,/切换时仍需实测/);
 status.updatedAt='bad';await refresh();assert.match(el('clashCoordinationStatus').textContent,/无法确认/);
 el('clashCoordination').checked=false;await el('saveClashCoordination').onclick();assert.equal(saved,false);console.log('Clash owner, failover status and opt-out UI passed');})().catch(error=>{console.error(error);process.exitCode=1});
