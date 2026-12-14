const fs=require('fs'),vm=require('vm'),assert=require('assert'),{webcrypto}=require('crypto');
const prefix='/router-access/'+'a'.repeat(64),terminal=prefix+'/cgi-bin/luci/__kj_ttyd/';
const calls=[],timers=[];
class Event{constructor(type,options={}){this.type=type;Object.assign(this,options);}}
class Native{constructor(url){this.url=url;}}
const window={location:{href:'https://zero.kj1001.top'+terminal},crypto:webcrypto,WebSocket:Native,addEventListener(){},fetch:async(url,options)=>{
 const data=JSON.parse(options.body);calls.push({url,data});
 const result=data.action==='open'?{protocol:'tty'}:data.action==='send'?{events:[{type:'binary',data:Buffer.from([0,65,66]).toString('base64')}]}:{events:[]};
 return {ok:true,json:async()=>result};
}};
const context={window,document:{currentScript:{getAttribute:()=>prefix}},URL,Promise,ArrayBuffer,Uint8Array,TextEncoder,TextDecoder,Blob,DOMException,Event,MessageEvent:Event,CloseEvent:Event,console,setTimeout:fn=>{timers.push(fn);return timers.length;},clearTimeout(){},btoa:s=>Buffer.from(s,'binary').toString('base64'),atob:s=>Buffer.from(s,'base64').toString('binary')};
vm.runInNewContext(fs.readFileSync('public/js/router-websocket.js','utf8'),context);
const tick=()=>new Promise(resolve=>setImmediate(resolve));
(async()=>{
 const socket=new window.WebSocket('wss://zero.kj1001.top'+terminal+'ws',['tty']);
 socket.binaryType='arraybuffer';let opened=false,message,closed;
 socket.addEventListener('open',()=>{opened=true;});socket.onmessage=e=>{message=e.data;};socket.onclose=e=>{closed=e.code;};
 assert.throws(()=>socket.send('early'),/connecting/);
 await tick();assert(opened);assert.strictEqual(socket.protocol,'tty');assert.strictEqual(socket.readyState,window.WebSocket.OPEN);
 socket.send(new Uint8Array([0,228,184,173]));socket.send('resize');await tick();
 timers.shift()();await tick();
 const sent=calls.find(c=>c.data.action==='send');assert(sent);assert.strictEqual(sent.data.messages.length,2);
 assert.deepStrictEqual([...Buffer.from(sent.data.messages[0].data,'base64')],[0,228,184,173]);
 assert.strictEqual(Buffer.from(sent.data.messages[1].data,'base64').toString(),'resize');
 assert.deepStrictEqual([...new Uint8Array(message)],[0,65,66]);assert.strictEqual(socket.bufferedAmount,0);
 assert(calls.every(c=>c.url===terminal+'bridge'));assert.strictEqual(calls[0].data.path,'/ws');
 assert(new window.WebSocket('wss://other.example/socket') instanceof Native);
 socket.close();await tick();assert.strictEqual(closed,1000);assert.strictEqual(socket.readyState,3);
 console.log('PASS: ttyd WebSocket facade open/protocol, ordered binary/text input, output, buffering, close and native fallback');
})().catch(error=>{console.error(error);process.exitCode=1;});
