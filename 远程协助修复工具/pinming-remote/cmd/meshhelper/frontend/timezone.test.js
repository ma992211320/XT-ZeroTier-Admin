const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const elements=new Map();const el=id=>{if(!elements.has(id))elements.set(id,{checked:false,textContent:'',disabled:false});return elements.get(id)};
let load,refresh,saved;
let settings={followExitTimeZone:false},status={enabled:false,state:'disabled',updatedAt:new Date().toISOString(),current:{id:'China Standard Time'},detail:'原时区已恢复'};
const api={RuleSettings:async()=>settings,ExitTimeZoneStatus:async()=>status,SaveExitTimeZoneFollow:async enabled=>{saved=enabled;settings={followExitTimeZone:enabled};return ''}};
vm.runInNewContext(fs.readFileSync(__dirname+'/dist/timezone.js','utf8'),{document:{getElementById:el},window:{go:{main:{App:api}},addEventListener:(_,fn)=>load=fn},setInterval:fn=>refresh=fn,Date,String});
(async()=>{
  await load();assert.equal(el('followExitTimeZone').checked,false);assert.match(el('timeZoneFollowStatus').textContent,/已关闭/);
  el('followExitTimeZone').checked=true;await el('saveExitTimeZoneFollow').onclick();assert.equal(saved,true);
  await refresh();assert.match(el('timeZoneFollowStatus').textContent,/等待后台/);
  status={enabled:true,state:'managed',updatedAt:new Date().toISOString(),current:{id:'Korea Standard Time'},country:'KR',ip:'203.0.113.11',source:'https://api.anthropic.com/cdn-cgi/trace',owner:'xt',iana:'Asia/Seoul',detail:'请重启应用核对'};
  await refresh();assert.match(el('timeZoneFollowStatus').textContent,/Asia\/Seoul/);assert.match(el('timeZoneFollowStatus').textContent,/Korea Standard Time/);assert.match(el('timeZoneFollowStatus').textContent,/203\.0\.113\.11/);assert.match(el('timeZoneFollowStatus').textContent,/检测来源/);
  status.updatedAt='invalid';await refresh();assert.match(el('timeZoneFollowStatus').textContent,/无法确认/);
  status.updatedAt=new Date().toISOString();status.state='error';status.detail='原时区恢复失败，记录保留';await refresh();assert.match(el('timeZoneFollowStatus').textContent,/记录保留/);
  console.log('timezone follow/save/restore UI passed');
})().catch(error=>{console.error(error);process.exitCode=1});
