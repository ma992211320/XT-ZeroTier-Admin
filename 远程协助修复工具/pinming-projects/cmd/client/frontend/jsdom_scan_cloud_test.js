'use strict';
const fs=require('fs'),path=require('path'),assert=require('assert');
const {JSDOM}=require('jsdom');
const dist=path.join(__dirname,'dist');
const html=fs.readFileSync(path.join(dist,'index.html'),'utf8').replace(/<script src="app.js"><\/script>/,'');
const dom=new JSDOM(html,{url:'http://localhost/',runScripts:'dangerously',pretendToBeVisual:true});
const w=dom.window;
const share={id:'s',kind:'scan',name:'公司资料',canDownload:true};
const file={id:'scan-cloud:1',name:'清单.xls',size:17};
let mode='ok',granted=true,siteTimeout=false;const calls=[];
const methods={
 GetState:async()=>({configured:true,status:mode,host:'127.0.0.12',port:7820,serverName:'STORE-B',route:'lan',catalogQuery:true}),
 Shares:async()=>[share],ScanList:async()=>[{...file,id:'direct-id'}],
 AccountStatus:async()=>({loggedIn:true,user:{id:3}}),
 ScanCloudShares:async()=>{if(siteTimeout)throw Error('temporary timeout');return granted?[share]:[]},ScanCloudBrowse:async(id,rel,query)=>{calls.push(['list',id,rel,query]);return [file]},
 ScanCloudFind:async(q)=>{calls.push(['find',q]);return {items:[]}},
 DownloadScanCloudFiles:async(ids)=>{calls.push(['download',...ids]);return 1},
 SyncPlaces:async()=>{calls.push(['places']);return {live:true,count:1}},
 ParkPlaces:async()=>{calls.push(['park'])},CloudStatus:async()=>({available:false,shares:[]})
};
w.go={main:{App:new Proxy(methods,{get:(o,k)=>o[k]|| (async()=>null)})}};
w.runtime={EventsOn(){},OnFileDrop(){}};
const script=w.document.createElement('script');
script.textContent=fs.readFileSync(path.join(dist,'app.js'),'utf8')+'\nwindow.state=S;window.refreshState=refreshState;window.loadScan=loadScan;';
w.document.body.appendChild(script);
const el=id=>w.document.getElementById(id);const tick=ms=>new Promise(ok=>setTimeout(ok,ms));
(async()=>{
 await tick(100);await w.refreshState(true);
 assert(el('connText').textContent.includes('局域网直连'));
 const parks=()=>calls.filter(x=>x[0]==='park').length;
 const directParks=parks();
 mode='offline';siteTimeout=true;await w.refreshState(true);
 assert.equal(parks(),directParks,'first timeout must not tear down a healthy local mount');
 siteTimeout=false;await w.refreshState(true);await tick(50);
 assert(el('offlineMask').hidden,'scans must be visible with no project cloud access');
 assert.match(el('connText').textContent,/STORE-B.*云端/);assert.equal(el('shareList').querySelector('.scan-cloud-badge').textContent,'云端');
 assert.match(el('fileArea').textContent,/清单.xls/);
 w.state.fileQ='清单';await w.loadScan();assert(calls.some(x=>x[0]==='list' && x[3]==='清单'));
 el('findQ').value='清单';el('findQ').dispatchEvent(new w.Event('input'));await tick(350);assert(calls.some(x=>x[0]==='find' && x[1]==='清单'));
 w.state.selected.add(file.id);await el('btnDownload').onclick();assert(calls.some(x=>x[0]==='download'&&x[1]===file.id));
 const beforeRecovery=parks();siteTimeout=true;
 await w.refreshState(true);
 assert(el('offlineMask').hidden && el('shareList').querySelector('.scan-cloud-badge'));
 assert.equal(parks(),beforeRecovery,'a failed directory poll must preserve the existing listener and leases');
 mode='ok';await w.refreshState(true);siteTimeout=false;assert.equal(parks(),beforeRecovery);assert.match(el('connText').textContent,/局域网直连/);assert(!el('shareList').querySelector('.scan-cloud-badge'));
 mode='offline';await w.refreshState(true);granted=false;await w.refreshState(true);
 assert(!el('shareList').querySelector('.scan-cloud-badge'));assert(!el('fileArea').textContent.includes(file.name));assert(el('findBox').hidden);assert(parks()>beforeRecovery,'definitive revocation must park');
 console.log('PASS cloud scan list, search, task source, cloud indicators, recovery and revoked access');
})().catch(e=>{console.error(e);process.exitCode=1}).finally(()=>w.close());
