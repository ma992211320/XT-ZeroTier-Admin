'use strict';
const $=id=>document.getElementById(id);
const token=location.hash.slice(1)||sessionStorage.getItem('xtmesh-token')||'';
if(token)sessionStorage.setItem('xtmesh-token',token);
history.replaceState(null,'',location.pathname);
let state=null,loading=false,rulesLoaded=false,uiVersion='',updating=false,updateTimer=null;
async function api(path,body){
 const r=await fetch('/api/'+path,{method:body===undefined?'GET':'POST',headers:{'Content-Type':'application/json','X-XTMesh-Token':token},body:body===undefined?undefined:JSON.stringify(body)});
 if(!r.ok)throw new Error(await r.text());return r.json();
}
function message(s){$('message').textContent=s||'';}
function option(value,text){const o=document.createElement('option');o.value=value;o.textContent=text;return o;}
function newer(a,b){const x=a.split('.').map(Number),y=b.split('.').map(Number);for(let i=0;i<3;i++){if(x[i]!==y[i])return x[i]>y[i];}return false;}
function render(s){
 state=s;$('installCard').hidden=!(uiVersion&&newer(uiVersion,s.version));$('installTitle').textContent='更新后台服务';$('install').textContent='将后台升级至 '+uiVersion;$('accountCard').hidden=false;$('content').hidden=false;
 $('helperVersion').textContent=s.version;
 $('account').textContent=s.loggedIn?(s.username||s.email):'使用网站账号登录，已有套餐和出口选择可以继续使用。';
 $('login').hidden=s.loggedIn;$('logout').hidden=!s.loggedIn;$('version').textContent=s.version;
 const clash=s.status.mode==='clash';
 $('active').textContent=s.status.active?'正在生效':(clash?'已让路':'未连接');$('active').className='pill'+(s.status.active||clash?' on':'');
 $('current').replaceChildren(document.createTextNode(clash?'Clash Verge':(s.status.active?s.status.label:'本机直连')));
 const small=document.createElement('small');small.textContent=clash?(s.status.error||'Clash Verge 已连接，组网助手已关闭'):(s.status.active?s.status.gateway+' · '+({global:'全局',smart:'智能分流',list:'指定网站'}[s.status.mode]||''):s.status.error||'选择出口后应用');$('current').append(small);
 $('ztStatus').textContent=s.zt.online?'在线':'未连接';$('node').textContent=s.zt.node?'本机节点 '+s.zt.node:s.zt.error||'请先安装 ZeroTier';
 $('networks').replaceChildren();for(const n of s.zt.networks||[]){const p=document.createElement('div');p.className='net';p.textContent=(n.name||n.id)+' · '+n.status+'\n'+(n.assignedAddresses||[]).join(', ');$('networks').append(p);}
 const old=$('exit').value;$('exit').replaceChildren();
 for(const n of s.networks||[])for(const e of n.exits||[]){const o=option(n.network_id+':'+e.id,e.label+' · '+n.name+(e.ready?'':'（未就绪）'));o.disabled=!e.ready;$('exit').append(o);}
 if([...$('exit').options].some(o=>o.value===old))$('exit').value=old;
 else for(const n of s.networks||[]){if(n.chosen_exit_id){$('exit').value=n.network_id+':'+n.chosen_exit_id;break;}}
 if(!rulesLoaded&&s.rules){$('mode').value=s.rules.mode;$('items').value=(s.rules.items||[]).join('\n');rulesLoaded=true;}
 $('quota').textContent=s.quota?(s.quota.unlimited?'出口流量不限额':'本月已用 '+(s.quota.used/1073741824).toFixed(2)+' GB / '+(s.quota.quota/1073741824).toFixed(2)+' GB'):'登录后读取出口流量套餐';
 message(s.error||s.zt.error||'');
}
async function refresh(){if(loading)return;loading=true;try{render(await api('state'));}catch(e){$('installCard').hidden=!!state;message(state?'暂时无法读取后台状态，请稍后刷新，无需重复安装。 '+e.message:e.message);}finally{loading=false;}}
async function act(button,path,body){button.disabled=true;message('正在处理…');try{await api(path,body);message('已提交，后台正在检查。');await refresh();}catch(e){message(e.message);}finally{button.disabled=false;}}
$('install').onclick=e=>act(e.target,'install',{});
$('login').onsubmit=async e=>{e.preventDefault();await act(e.submitter,'login',{email:$('email').value,password:$('password').value});$('password').value='';};
$('logout').onclick=e=>act(e.target,'logout',{});
$('choose').onclick=e=>{const [network_id,id]=($('exit').value||'').split(':');if(!network_id)return message('没有可用出口，请确认账号、网络授权和套餐。');act(e.target,'choose',{network_id,exit_id:Number(id)});};
$('disconnect').onclick=e=>{const n=(state?.networks||[]).find(n=>n.chosen_exit_id)||(state?.networks||[])[0];if(!n)return message('当前没有选择出口');act(e.target,'choose',{network_id:n.network_id,exit_id:0});};
$('refresh').onclick=e=>act(e.target,'apply',{});
$('join').onsubmit=e=>{e.preventDefault();act(e.submitter,'join',{network_id:$('networkID').value.trim()});};
$('rules').onsubmit=e=>{e.preventDefault();act(e.submitter,'rules',{mode:$('mode').value,items:$('items').value});};
$('diagnose').onclick=async()=>{try{$('diagnostics').textContent=JSON.stringify(await api('diagnostics'),null,2);$('diagnostics').hidden=false;}catch(e){message(e.message);}};
const phases={idle:'已就绪',checking:'检查发布清单…',downloading:'下载更新包…',verifying:'校验并解压更新包…',installing:'安装新版本，请在 macOS 提示中授权…',restarting:'正在接续管理页面…'};
function renderUpdate(s){
 $('latestVersion').textContent=s.version||'—';$('updateNotes').textContent=s.notes||'';
 $('updateStatus').textContent=s.error||(s.running?phases[s.phase]||s.phase:s.available?'有可用更新':s.version?'已是最新版本':'点击检查更新');
 $('updateProgress').hidden=!s.running;$('updateProgress').value=s.progress||0;
 $('checkUpdate').disabled=s.running;$('doUpdate').disabled=s.running;
 $('install').disabled=s.running;
 $('doUpdate').hidden=!(s.available||s.error&&s.phase==='restarting');
 $('doUpdate').textContent=s.error&&s.phase==='restarting'?'重试重启管理页面':'升级到 '+(s.version||'最新版本');
 if(uiVersion&&s.current!==uiVersion){location.reload();return;}
 if(s.running&&!updateTimer)updateTimer=setInterval(pollUpdate,1000);
 if(!s.running){if(updateTimer)clearInterval(updateTimer);updateTimer=null;updating=false;}
}
async function pollUpdate(){try{renderUpdate(await api('update/status'));}catch(e){$('updateStatus').textContent='等待管理页面重新连接…';}}
async function checkUpdate(){if(updating)return;$('checkUpdate').disabled=true;$('updateStatus').textContent='正在检查更新…';try{renderUpdate(await api('update/check'));}catch(e){$('updateStatus').textContent=e.message;}finally{if(!updating)$('checkUpdate').disabled=false;}}
$('checkUpdate').onclick=checkUpdate;
$('doUpdate').onclick=async()=>{if(updating)return;updating=true;$('doUpdate').disabled=true;try{renderUpdate(await api('update/start',{}));}catch(e){updating=false;$('doUpdate').disabled=false;$('updateStatus').textContent=e.message;}};
api('version').then(s=>{uiVersion=s.version;$('uiVersion').textContent=uiVersion;refresh();checkUpdate();}).catch(e=>message(e.message));
setInterval(()=>{if(!updating)refresh();},5000);
