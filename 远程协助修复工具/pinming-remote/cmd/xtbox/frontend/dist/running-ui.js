"use strict";
let runningReadBusy=false,runningUpdatedAt=0;
function applyRunningApps(snapshot) {
    const rows = new Map((snapshot.apps || []).map(row => [row.key, row]));
    let changed = false;
    for (const app of state.apps) {
        const row = rows.get(app.key);
        const known = !!(snapshot.ok && row?.known);
        const running = known && !!row.running;
        if (app.runningKnown !== known || app.running !== running) {
            changed = true;
            app.runningKnown = known;
            app.running = running;
        }
    }
    if (changed) {
        renderHome();
        if (view === 'store') renderStore();
    }
}
async function refreshRunningApps() {
    if (runningReadBusy || !api().RunningApps) return;
    runningReadBusy = true;
    const generation = refreshGeneration;
    const email = state.email;
    try {
        const snapshot = await api().RunningApps();
        if (generation !== refreshGeneration || email !== state.email) return;
        runningUpdatedAt = Date.now();
        applyRunningApps(snapshot);
    } catch (e) {
        if (generation === refreshGeneration && email === state.email) applyRunningApps({});
    } finally {
        runningReadBusy = false;
    }
}
setInterval(()=>{if(!document.hidden&&(view==='home'||view==='store'))refreshRunningApps();},5000);
window.addEventListener('xt:view-change',()=>{if(!document.hidden&&(view==='home'||view==='store')&&Date.now()-runningUpdatedAt>2000)refreshRunningApps();});
window.addEventListener('focus',()=>{if(!document.hidden)refreshRunningApps();});
refreshRunningApps();
