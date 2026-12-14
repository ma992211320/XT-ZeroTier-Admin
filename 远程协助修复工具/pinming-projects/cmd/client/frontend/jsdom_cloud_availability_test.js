'use strict';
// Reproduce hidden cloud entry after one failed request while storage stays online.
const fs = require('fs');
const path = require('path');
const assert = require('assert');
const {JSDOM} = require('jsdom');
const dist = path.join(__dirname, 'dist');
const html = fs.readFileSync(path.join(dist, 'index.html'), 'utf8').replace(/<script src="app.js"><\/script>/, '');
const js = fs.readFileSync(process.env.XT_CLOUD_APP_JS || path.join(dist, 'app.js'), 'utf8');
const tick = () => new Promise(resolve => setTimeout(resolve, 30));

async function main() {
  const box = {available:false, cloudCalls:[], pending:null};
  const dom = new JSDOM(html, {url:'http://localhost/', pretendToBeVisual:true, runScripts:'dangerously'});
  const w = dom.window;
  let now = Date.now();
  w.Date.now = () => now;
  const api = new Proxy({}, {get(_target, method) {return async (...args) => {
    if(method === 'GetState') return {configured:true,status:'ok',host:'192.168.70.13',port:7820,serverName:'Storage A',version:'CS1.0.28'};
    if(method === 'CloudStatus') {
      box.cloudCalls.push(args);
      if(box.pending) return new Promise(resolve => box.pending.push(resolve));
      return {available:box.available,shares:[{ id: "s", upload:true }],traffic:{online_enabled:true}};
    }
    if(method === 'WindowPrefs') return {closeAction:'ask'};
    if(method === 'AccountStatus') return {loggedIn:true,user:{}};
    return null;
  };}});
  w.go = {main:{App:api}};
  w.runtime = {EventsOn(){},OnFileDrop(){}};
  w.confirm = () => true;
  const script = w.document.createElement('script');
  script.textContent = js+'\nwindow.S=S;window.C=C;window.refreshState=refreshState;window.refreshCloudAvailability=refreshCloudAvailability;';
  w.document.body.appendChild(script);
  const entry = w.document.getElementById('cloudEntry');
  try {
    await w.refreshState(true); await tick(); await tick();
    assert(entry.hidden, 'first unavailable result should hide cloud entry');
    box.available = true; now += 16000;
    await w.refreshState(false); await tick();
    assert(!entry.hidden, 'cloud entry must recover without reconnect or manual refresh');
    assert.strictEqual(box.cloudCalls.at(-1)[0], true, 'unavailable result must bypass stale backend failure cache');
    const count = box.cloudCalls.length; now += 5000;
    await w.refreshState(false); await tick();
    assert.strictEqual(box.cloudCalls.length,count,'poll must be throttled');
    box.pending = [];
    const old = w.refreshCloudAvailability(true); await tick();
    assert.strictEqual(box.pending.length,1);
    w.S.state = {configured:true,status:'ok',host:'192.168.8.20',port:7820,serverName:'Storage B'};
    const current = w.refreshCloudAvailability(true); await tick();
    assert.strictEqual(box.pending.length,2);
    box.pending[1]({available:true,shares:[{ id: 's', upload:true }],marker:'B',traffic:{online_enabled:true}});
    await current;
    box.pending[0]({available:false,shares:[],marker:'A',traffic:{online_enabled:true}});
    await old;
    assert.strictEqual(w.C.view.marker,'B','old storage response must not overwrite new storage');
    assert(!entry.hidden,'old unavailable response must not hide current cloud entry');
    box.pending = null;
    console.log('PASS: cloud entry recovers while online, bypasses failed cache, throttles polling, and rejects responses from previous storage');
  } finally {w.close();}
}
main().catch(error => {console.error(error); process.exit(1);});
