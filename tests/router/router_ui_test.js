const fs=require('fs'),vm=require('vm'),assert=require('assert');
class Element{
 constructor(tag){this.tagName=tag.toUpperCase();this.children=[];this.listeners={};this.attributes={};this.className='';this._text='';this.checked=false;this.value='';this.classList={toggle:(name,on)=>{let set=new Set(this.className.split(' '));if(on)set.add(name);else set.delete(name);this.className=[...set].join(' ');}};}
 appendChild(node){this.children.push(node);return node;}
 set textContent(v){this._text=String(v);this.children=[];}
 get textContent(){return this._text+this.children.map(c=>c.textContent).join('');}
 setAttribute(k,v){this.attributes[k]=v;}
 addEventListener(name,fn){(this.listeners[name]||(this.listeners[name]=[])).push(fn);}
 emit(name){for(const fn of this.listeners[name]||[])fn({preventDefault(){},stopPropagation(){}});}
 querySelectorAll(selector){return all(this).filter(n=>selector==='input:checked'&&n.tagName==='INPUT'&&n.checked);}
 reportValidity(){return this.required?!!this.value:true;}
}
function all(root){return root.children.flatMap(c=>[c,...all(c)]);}
const document={createElement:tag=>new Element(tag),documentElement:{contains:()=>true}};
const window={setInterval:()=>1,clearInterval:()=>{},confirm:()=>true};
vm.runInNewContext(fs.readFileSync('router-plugin/root/www/luci-static/resources/kjrouter-ui.js','utf8'),{window,document,Promise,Date,Object,Array,String});
let state={logged_in:true,version:'0.1.0-beta8',device_name:'办公室',model:'JDCloud AX1800 Pro',address:'abcdef1234',config:{mode:'main',networks:['1111111111111111','2222222222222222']},available_networks:[{name:'办公网络',network_id:'1111111111111111',expiry_date:'2099-01-01',lifecycle_status:'active'},{name:'<img src=x onerror=alert(1)>',network_id:'2222222222222222',expiry_date:'2099-01-01',lifecycle_status:'active'}],network_status:[{id:'1111111111111111',ip:'192.168.43.13/24'},{id:'2222222222222222',ip:'192.168.42.13/24'}],network_diagnostics:{'1111111111111111':{state:'active',reason:''},'2222222222222222':{state:'partial',reason:'已忽略与 br-lan 重叠的 192.168.8.0/24'}},message:'正常转发 2 个网络'};
const calls=[];
const transport={call:(method,data)=>{calls.push({method,data});if(method==='configure')state.config={mode:data.mode,networks:data.networks};return Promise.resolve(state);}};
const root=new Element('div');const ui=window.XTRouterUI.mount(root,transport,state);
assert(root.textContent.includes('XT网络管理'));assert(root.textContent.includes('192.168.43.13/24'));assert(root.textContent.includes('192.168.42.13/24'));assert(root.textContent.includes('部分路由已自动忽略'));
assert(!all(root).some(n=>n.tagName==='IMG'));
const boxes=all(root).filter(n=>n.tagName==='INPUT'&&n.type==='checkbox');assert.strictEqual(boxes.length,2);
boxes[1].checked=false;boxes[1].emit('change');
(async()=>{
 state.network_status[0].ip='192.168.43.99/24';
 state.network_diagnostics['1111111111111111']={state:'paused',reason:'实时连接错误'};
 const mode=all(root).find(n=>n.tagName==='SELECT');mode.value='bypass';mode.emit('change');
 await ui.refresh();
 assert.strictEqual(root.querySelectorAll('input:checked').length,1,'polling overwrote unsaved selection');
 assert.strictEqual(mode.value,'bypass','polling overwrote unsaved mode');
 assert(root.textContent.includes('192.168.43.99/24'),'editing froze the live IP');
 assert(root.textContent.includes('实时连接错误'),'editing froze diagnostics');
 assert(!root.textContent.includes('192.168.43.13/24'),'old IP remained after refresh');
 for(const label of ['同步 / 诊断','检查更新']){
  all(root).find(n=>n.tagName==='BUTTON'&&n.textContent===label).emit('click');
  await new Promise(resolve=>setImmediate(resolve));
  assert.strictEqual(root.querySelectorAll('input:checked').length,1,label+' overwrote unsaved selection');
 }
 all(root).find(n=>n.tagName==='BUTTON'&&n.textContent==='保存并连接').emit('click');
 await new Promise(resolve=>setImmediate(resolve));
 const save=calls.find(c=>c.method==='configure');assert(save);assert.deepStrictEqual(Array.from(save.data.networks),['1111111111111111']);assert.strictEqual(save.data.mode,'bypass');
 const currentBoxes=all(root).filter(n=>n.tagName==='INPUT'&&n.type==='checkbox');currentBoxes[0].emit('change');
 state.available_networks[0].expiry_date='2000-01-01';
 await ui.refresh();
 const expired=all(root).find(n=>n.tagName==='INPUT'&&n.value==='1111111111111111');
 assert(expired.disabled&&!expired.checked,'expired network remained selectable while editing');
 assert.strictEqual(root.attributes['aria-busy'],'false');
 console.log('PASS: shared UI renders IP/status/details safely, preserves unsaved choices during polling and sends intended network selection');
})().catch(error=>{console.error(error);process.exitCode=1;});
