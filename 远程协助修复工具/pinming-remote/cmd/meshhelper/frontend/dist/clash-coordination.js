(function(){
 const el=id=>document.getElementById(id),app=()=>window.go.meshdesk.App;
 async function refresh(){try{
  const status=await app().ClashCoordinationStatus();const age=Date.now()-Date.parse(status.updatedAt||'');
  if(!Number.isFinite(age)||age>90000||age< -5000){el('clashCoordinationStatus').textContent='尚无有效后台交接状态，无法确认接管方';return}
  el('clashCoordinationStatus').textContent='当前负责：'+({clash:'Clash Verge',xt:'XT',unknown:'未确认',transition:'交接中'}[status.owner]||'未确认')+'\n'+(status.detail||'')+'\n连续失败：'+(status.failures||0)+'；连续成功：'+(status.successes||0);
  if(status.fallbackReady!==undefined)el('clashCoordinationStatus').textContent+='\nXT 备用出口配置：'+(status.fallbackReady?'已准备（切换时仍需实测）':'尚未就绪')+(status.fallbackError?' / '+status.fallbackError:'');
  const attempts=(status.attempts||[]).filter(x=>x.transport);
  if(attempts.length)el('clashCoordinationStatus').textContent+='\n接口探测：\n'+attempts.map(x=>x.transport+' '+x.target+'：'+x.result).join('\n');
 }catch(error){el('clashCoordinationStatus').textContent='读取交接状态失败：'+String(error)}}
 async function start(){try{const settings=await app().RuleSettings();el('clashCoordination').checked=!settings.disableClashCoordination}catch(_){}
 el('saveClashCoordination').onclick=async()=>{el('saveClashCoordination').disabled=true;try{const error=await app().SaveClashCoordination(!!el('clashCoordination').checked);el('clashCoordinationStatus').textContent=error||'已保存，等待后台检查并交接…';if(!error)window.meshUI?.saved()}catch(error){el('clashCoordinationStatus').textContent=String(error)}finally{el('saveClashCoordination').disabled=false}};
 await refresh();setInterval(refresh,2000)}
 window.addEventListener('load',start);
})();
