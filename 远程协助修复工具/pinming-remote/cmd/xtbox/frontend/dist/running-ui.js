"use strict";
let runningReadBusy=false,runningUpdatedAt=0;
async function refreshRunningApps(){if(runningReadBusy||!api().RunningApps)return;runningReadBusy=true;const generation=refreshGeneration,email=state.email;try{const snapshot=await api().RunningApps();if(generation!==refreshGeneration||email!==state.email)return;const rows=new Map((snapshot.apps||[]).map(x=>[x.key,x]));state.apps.forEach(a=>{const r=rows.get(a.key);a.runningKnown=!!(snapshot.ok&&r&&r.known);a.running=!!(a.runningKnown&&r.running);});runningUpdatedAt=Date.now();renderHome();if(view==='store')renderStore();}catch(e){if(generation===refreshGeneration){state.apps.forEach(a=>{a.runningKnown=false;a.running=false;});renderHome();if(view==='store')renderStore();}}finally{runningReadBusy=false;}}
setInterval(()=>{if(!document.hidden&&(view==='home'||view==='store'))refreshRunningApps();},5000);
window.addEventListener('xt:view-change',()=>{if(!document.hidden&&(view==='home'||view==='store')&&Date.now()-runningUpdatedAt>2000)refreshRunningApps();});
window.addEventListener('focus',()=>{if(!document.hidden)refreshRunningApps();});
refreshRunningApps();
