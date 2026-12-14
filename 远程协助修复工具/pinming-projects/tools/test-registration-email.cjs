'use strict';
const fs=require('fs'),path=require('path'),assert=require('node:assert/strict');
const {JSDOM,VirtualConsole}=require(process.env.XT_JSDOM_MODULE||path.join(__dirname,'jsdom/node_modules/jsdom'));
const project=path.dirname(__dirname),shared=fs.readFileSync(path.join(project,'internal/registrationui/registration-email.js'),'utf8');
const flush=async()=>{for(let i=0;i<5;i++)await new Promise(resolve=>setImmediate(resolve));};
function fixture(kind){
 const dir=path.join(project,'cmd',kind,'frontend/dist'),source=fs.readFileSync(path.join(dir,'app.js'),'utf8');
 assert(source.startsWith(shared+'\n'),'shared registration logic must be bundled identically into '+kind);
 const start=source.indexOf('const registrationEmail = window.createRegistrationEmail('),handler=source.indexOf("$('acctOk').onclick = async () => {",start),end=source.indexOf('\n};',handler)+4;
 assert(start>0&&handler>start&&end>handler,'registration handlers not found');
 const failures=[],virtualConsole=new VirtualConsole();virtualConsole.on('jsdomError',e=>failures.push(e.message));
 const dom=new JSDOM(fs.readFileSync(path.join(dir,'index.html'),'utf8'),{url:'http://wails.localhost/',runScripts:'outside-only',virtualConsole}),w=dom.window,d=w.document,calls=[];
 let now=1800000000000,timerID=0;const timers=new Map();w.Date.now=()=>now;w.setTimeout=fn=>{timers.set(++timerID,fn);return timerID;};w.clearTimeout=id=>timers.delete(id);
 let send=async()=>({verification_token:'a'.repeat(64),retry_after:60,message:'验证码已发送'});
 const API={RegistrationEmailCode:async(...args)=>{calls.push(['send',...args]);return send(...args);},AccountRegister:async(...args)=>calls.push(['register',...args]),Register:async(...args)=>calls.push(['register',...args]),AccountLogin:async(...args)=>calls.push(['login',...args]),Login:async(...args)=>calls.push(['login',...args]),SavedLogin:async()=>({}),ForgetLogin:async()=>{},RememberLogin:async()=>{}};
 w.go={main:{App:API}};
 w.eval(shared+`\nconst $=id=>document.getElementById(id),api=()=>window.go.main.App;const S={acctMode:'login',account:{loggedIn:false}},state={acctMode:'login',account:{loggedIn:false}};async function call(fn,...args){return await fn(...args);}async function loadAccount(){}async function syncPlaces(){}function toast(){}\n`+source.slice(start,end)+`\nwindow.testSetMode=setAcctMode;`);
 const mask=d.getElementById(kind==='client'?'dlgAcct':'acctMask'),q=id=>d.getElementById(id);
 function open(){w.testSetMode('reg');mask.hidden=false;}
 function email(value){q('regEmail').value=value;q('regEmail').dispatchEvent(new w.Event('input',{bubbles:true}));}
 function fill(value='new@example.test'){email(value);q('regName').value='测试用户';q('regPass').value=q('regPass2').value='test-password';q('regType').value='company';q('regCompany').value='测试公司';q('regInvite').value='ref-code';}
 return {w,d,q,calls,failures,mask,open,fill,email,click:id=>q(id).click(),send:fn=>{send=fn;},advance:ms=>{now+=ms;for(const [id,fn] of [...timers]){timers.delete(id);fn();}},close:()=>{assert.deepEqual(failures,[]);w.close();}};
}
async function run(){
 for(const kind of ['client','storaged']){
  let f=fixture(kind);f.open();f.fill();f.click('acctOk');await flush();assert.equal(f.calls.length,0,'unverified registration must not reach the bridge');assert.match(f.q('acctErr').textContent,/获取验证码/);
  f.click('regEmailSend');await flush();assert(f.q('regEmailSend').disabled);assert.match(f.q('regEmailSend').textContent,/60/);f.q('regEmailCode').value='012345';f.click('acctOk');await flush();
  assert.deepEqual(f.calls.find(c=>c[0]==='register').slice(1),['测试用户','new@example.test','test-password','test-password','ref-code','company','测试公司','012345','a'.repeat(64)]);
  assert(f.mask.hidden);assert.equal(f.q('regEmailCode').value,'');assert.equal(f.q('regPass').value,'');assert.equal(f.w.localStorage.length,0);f.open();f.q('regEmailCode').value='012345';f.click('acctOk');await flush();assert.equal(f.calls.filter(c=>c[0]==='register').length,1,'closed dialog proof must not be reused');f.close();
  f=fixture(kind);f.open();f.fill();f.click('regEmailSend');await flush();f.q('regEmailCode').value='012345';f.email('changed@example.test');assert.equal(f.q('regEmailCode').value,'');f.q('regEmailCode').value='012345';f.click('acctOk');await flush();assert(!f.calls.some(c=>c[0]==='register'),'changing email invalidates proof');f.close();
  f=fixture(kind);f.open();f.fill();let resolveOld;f.send(()=>new Promise(resolve=>{resolveOld=resolve;}));f.click('regEmailSend');f.email('newer@example.test');f.send(async()=>({verification_token:'b'.repeat(64),retry_after:60}));f.click('regEmailSend');await flush();resolveOld({verification_token:'a'.repeat(64),retry_after:60});await flush();f.q('regEmailCode').value='123456';f.click('acctOk');await flush();assert.equal(f.calls.find(c=>c[0]==='register').at(-1),'b'.repeat(64),'late response must not replace a newer verification session');f.close();
  f=fixture(kind);f.open();f.fill();let resolveLate;f.send(()=>new Promise(resolve=>{resolveLate=resolve;}));f.click('regEmailSend');f.click('acctCancel');resolveLate({verification_token:'a'.repeat(64),retry_after:60});await flush();f.open();f.q('regEmailCode').value='012345';f.click('acctOk');await flush();assert(!f.calls.some(c=>c[0]==='register'),'cancel ignores late verification responses');f.close();
  f=fixture(kind);f.open();f.fill();f.send(async()=>({error:'邮件暂时发送失败',retry_after:47}));f.click('regEmailSend');await flush();assert.match(f.q('acctErr').textContent,/发送失败/);assert.match(f.q('regEmailSend').textContent,/47/);f.advance(48000);assert(!f.q('regEmailSend').disabled);f.close();
  f=fixture(kind);f.open();f.fill();f.click('regEmailSend');await flush();f.advance(61000);f.click('regEmailSend');await flush();assert.equal(f.calls.filter(c=>c[0]==='send').at(-1)[2],'a'.repeat(64),'resend must preserve its session binding');f.advance(300001);f.q('regEmailCode').value='012345';f.click('acctOk');await flush();assert.match(f.q('acctErr').textContent,/过期/);assert(!f.calls.some(c=>c[0]==='register'));f.close();
  f=fixture(kind);f.open();f.fill();f.click('regEmailSend');await flush();f.q('regEmailCode').value='012345';f.mask.hidden=true;await flush();assert.equal(f.q('regEmailCode').value,'','all overlay close paths clear verification');assert.equal(f.q('regPass').value,'');f.open();f.w.testSetMode('login');f.q('acctEmail').value='existing@example.test';f.q('acctPass').value='old-password';f.click('acctOk');await flush();assert(f.calls.some(c=>c[0]==='login'),'existing account login must not require registration OTP');f.close();
  console.log('PASS '+kind+': verified registration, six-digit code, company/invite fields, resend, expiry, email changes, stale replies, cancel, errors, cleanup and existing login');
 }
}
module.exports=run;
if(require.main===module)run().catch(e=>{console.error(e);process.exitCode=1;});
