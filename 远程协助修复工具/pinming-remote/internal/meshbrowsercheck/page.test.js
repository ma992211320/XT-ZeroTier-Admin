const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source=fs.readFileSync(__dirname+'/page.html','utf8').match(/<script nonce="NONCE_TOKEN">([\s\S]*)<\/script>/)[1].replace('COUNTRY_JSON','"KR"');
async function run(candidates, failTrace){
  const elements=new Map();const el=id=>{if(!elements.has(id))elements.set(id,{textContent:''});return elements.get(id);};
  let saved;
  const fetch=async(url,options)=>{
    if(url==='result'){saved=JSON.parse(options.body);return {ok:true};}
    if(url.includes('ipify'))return {ok:true,text:async()=>JSON.stringify({ip:url.includes('api4.')?'203.0.113.11':'2001:4860:4860::8888'})};
    if(failTrace&&url.includes('claude.ai'))throw Error('CORS');
    return {ok:true,text:async()=> 'ip=203.0.113.11\nloc=KR\nwarp=off\n'};
  };
  class RTC {
    createDataChannel(){}
    async createOffer(){return {};}
    async setLocalDescription(){for(const address of candidates)this.onicecandidate({candidate:{address,candidate:'candidate:1 1 udp 1 '+address+' 1000 typ srflx'}});this.onicecandidate({candidate:null});}
    close(){}
  }
  vm.runInNewContext(source,{document:{getElementById:el},navigator:{languages:['zh-CN'],userAgent:'Test Chrome',webdriver:false},Intl,RTCPeerConnection:RTC,AbortController,fetch,setTimeout,clearTimeout});
  await el('run').onclick();return {el,saved};
}
(async()=>{
  let result=await run([],true);
  assert.match(result.el('traces').textContent,/未知：三个域名/);
  assert.match(result.el('leaks').textContent,/未确认/);
  assert.equal(result.saved.traces[0].state,'unknown');assert.equal(result.saved.traces[0].ip,undefined);
  assert.equal(result.saved.iceState,'complete');assert.equal(result.el('run').disabled,false);
  result=await run(['122.234.107.214'],false);
  assert.match(result.el('leaks').textContent,/发现其他公网地址：122\.234\.107\.214/);
  result=await run(['203.0.113.11'],false);
  assert.match(result.el('leaks').textContent,/同协议族的已测出口相符/);
  console.log('browser check unknown/leak observations passed');
})().catch(error=>{console.error(error);process.exitCode=1;});
