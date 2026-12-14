const fs=require('fs'),vm=require('vm'),assert=require('assert');
const prefix='/router-access/'+'a'.repeat(64),base='https://zero.kj1001.top';
function Element(){}
Element.prototype.setAttribute=function(name,value){this[name]=value;};
function XHR(){}
XHR.prototype.open=function(method,url){this.url=url;};
const constructors={};
for(const name of ['HTMLScriptElement','HTMLLinkElement','HTMLImageElement','HTMLAnchorElement','HTMLFormElement','HTMLIFrameElement']){
    const C=function(){};
    for(const prop of ['src','href','action'])Object.defineProperty(C.prototype,prop,{configurable:true,get(){return this['_'+prop];},set(v){this['_'+prop]=v;}});
    constructors[name]=C;
}
let submitListener;
constructors.HTMLFormElement.prototype.submit=function(){this.submitted=this.enctype;};
let fetched;
const context={URL,Request,XMLHttpRequest:XHR,Element,...constructors,btoa:s=>Buffer.from(s,'binary').toString('base64'),document:{currentScript:{getAttribute:()=>prefix},addEventListener:(type,fn)=>{if(type==='submit')submitListener=fn;}},window:{location:{href:base+prefix+'/cgi-bin/luci/admin/wizard'},fetch:(input)=>{fetched=input;}}};
Object.defineProperty(context.document,'cookie',{configurable:true,get(){throw new Error('sandboxed');}});
vm.runInNewContext(fs.readFileSync('public/js/router-console.js','utf8'),context);
function decode(url){return Buffer.from(url.split('?')[0].split('#')[0].split('/').pop(),'base64url').toString();}
context.window.fetch('/luci-static/resources/view/system.js?v=3');
assert.strictEqual(decode(fetched),'/luci-static/resources/view/system.js');assert(fetched.endsWith('?v=3'));
context.window.fetch(prefix+'/luci-static/resources/rpc.js');assert.strictEqual(decode(fetched),'/luci-static/resources/rpc.js');
const xhr=new XHR();xhr.open('POST','/cgi-bin/luci/admin/services/kjrouter/api');assert.strictEqual(xhr.url,prefix+'/cgi-bin/luci/admin/services/kjrouter/api');
const image=new constructors.HTMLImageElement();image.src='/luci-static/argon/logo.png';assert.strictEqual(decode(image.src),'/luci-static/argon/logo.png');
const element=new Element();element.setAttribute('src','/luci-static/resources/x.js');assert.strictEqual(decode(element.src),'/luci-static/resources/x.js');
context.window.fetch('https://example.test/app.js');assert.strictEqual(fetched,'https://example.test/app.js');
context.window.fetch('/api/router/heartbeat');assert.strictEqual(fetched,'/api/router/heartbeat');
const iframe=new constructors.HTMLIFrameElement();iframe.src='http://zero.kj1001.top:7681/';
assert.strictEqual(iframe.src,prefix+'/cgi-bin/luci/__kj_ttyd/');
iframe.src='http://zero.kj1001.top:8888/terminal/';
assert.strictEqual(iframe.src,prefix+'/cgi-bin/luci/__kj_ttyd/terminal/');
context.window.localStorage.setItem('theme','dark');assert.strictEqual(context.window.localStorage.getItem('theme'),'dark');
context.document.cookie='theme=dark; path=/';assert.strictEqual(context.document.cookie,'theme=dark');
function form(files){const f=new constructors.HTMLFormElement();f.method='post';f.enctype='multipart/form-data';f.querySelectorAll=()=>[{files:files}];return f;}
const plain=form([]);submitListener({target:plain});assert.strictEqual(plain.enctype,'application/x-www-form-urlencoded');
const upload=form([{}]);submitListener({target:upload});assert.strictEqual(upload.enctype,'multipart/form-data');
const scripted=form([]);scripted.submit();assert.strictEqual(scripted.submitted,'application/x-www-form-urlencoded');
console.log('PASS: multipart LuCI forms without files are sent urlencoded, uploads stay multipart');
console.log('PASS: dynamic fetch/XHR/DOM asset mapping, LuCI endpoints, query strings, external URLs and isolated storage');
