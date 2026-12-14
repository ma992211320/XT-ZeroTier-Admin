const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {JSDOM} = require('jsdom');

const dom = new JSDOM(fs.readFileSync(path.join(__dirname, 'dist/index.html'), 'utf8'), {runScripts:'outside-only',pretendToBeVisual:true});
const {window} = dom;
const get = id => window.document.getElementById(id);
let poll, calls = 0, pending;
let view = {
  available:true, source:'XT', programCount:2, active:3, upload:2048, download:10485760,
  programs:[
    {id:'browser',name:'chrome.exe',path:'C:\\Browser\\chrome.exe',up:1024,down:1048576,upload:1024,download:8388608,active:2,connectionCount:3,
      connections:[{id:'one',host:'download.example.test',ip:'203.0.113.10',port:'443',network:'TCP',route:'出口',start:'2026-11-12T00:00:00Z',upload:1024,download:8388608,down:1048576,active:true}]},
    {id:'editor',name:'<img src=x onerror=alert(1)>.exe',path:'C:\\Tools\\<script>test</script>.exe',up:4096,down:512,upload:1024,download:2097152,active:1,connectionCount:1,
      connections:[{id:'two',host:'<script>host</script>',ip:'203.0.113.20',port:'443',network:'TCP',route:'DIRECT',upload:1024,download:2097152,active:true}]}
  ]
};
window.go = {meshdesk:{App:{ProgramTraffic:async()=>{calls++;return pending ? pending : structuredClone(view);}}}};
window.setInterval = callback => {poll=callback;};
window.eval(fs.readFileSync(path.join(__dirname, 'dist/program-traffic.js'), 'utf8'));
get('speedBox').hidden = false;
get('steps').hidden = false;
const flush = () => new Promise(resolve => setImmediate(resolve));

(async () => {
  await flush();
  assert.equal(calls,0);
  get('trafficToggle').click();
  await flush();
  assert.equal(get('programTrafficPanel').hidden,false);
  assert.equal(get('trafficToggle').getAttribute('aria-expanded'),'true');
  assert.match(get('trafficSummary').textContent,/2 个程序.*3 个活动连接/);
  assert.equal(get('trafficPrograms').children.length,2);
  const browser = get('trafficPrograms').firstElementChild;
  assert.match(browser.textContent,/chrome\.exe.*1.00 MB\/s.*8.00 MB/s);
  assert.match(browser.textContent,/download.example.test:443/);
  assert.equal(get('trafficPrograms').querySelectorAll('script,img').length,0,'metadata must remain text');
  assert.match(get('trafficPrograms').textContent,/<script>host<\/script>/);
  browser.open=true;
  const summary = browser.querySelector('summary');
  summary.focus();
  view.programs[0].down=2097152;
  await poll();
  assert.equal(get('trafficPrograms').firstElementChild,browser);
  assert.equal(browser.open,true);
  assert.equal(window.document.activeElement,summary);
  assert.match(browser.querySelector('.traffic-down').textContent,/2.00 MB\/s/);
  get('trafficSearch').value='203.0.113.20';
  get('trafficSearch').dispatchEvent(new window.Event('input'));
  assert.equal(get('trafficPrograms').children.length,1);
  assert.equal(get('trafficPrograms').firstElementChild.dataset.programId,'editor');
  get('trafficSearch').value='missing.test';
  get('trafficSearch').dispatchEvent(new window.Event('input'));
  assert.equal(get('trafficTable').hidden,true);
  assert.match(get('trafficEmpty').textContent,/没有匹配/);
  get('trafficSearch').value='';
  get('trafficSort').value='up';
  get('trafficSort').dispatchEvent(new window.Event('change'));
  assert.equal(get('trafficPrograms').firstElementChild.dataset.programId,'editor');
  view={available:false,message:'暂时无法读取程序流量'};
  await poll();
  assert.equal(get('trafficTable').hidden,true);
  assert.equal(get('trafficPrograms').children.length,0,'stale rows must be removed');
  let resolve;
  pending=new Promise(done=>{resolve=done;});
  const request=poll();
  get('trafficToggle').click();
  resolve({available:true,programs:[]});
  await request;
  assert.equal(get('programTrafficPanel').hidden,true);
  const before=calls;
  await poll();
  assert.equal(calls,before,'collapsed panel must not poll the bridge');
  dom.window.close();
  console.log('program traffic expand, live counters, filtering, sorting, safe metadata and stale responses passed');
})().catch(error=>{dom.window.close();console.error(error);process.exitCode=1;});
