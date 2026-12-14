const fs=require('fs'),path=require('path'),assert=require('assert');
const {JSDOM}=require('jsdom');
const dir=path.dirname(path.resolve(process.argv[2])),errors=[];
let apps=[{key:'client',name:'项目用户端',category:'client',installed:true,current:'1.0.72',latest:'1.0.73',action:'update',canOpen:true},{key:'zerotier',name:'ZeroTier',category:'common',installed:true,action:'none',canOpen:true},{key:'storaged',name:'储存端',category:'server',action:'buy',blocked:'purchase',installed:false,latest:'1.0.72'},{key:'printer-paid-client',name:'收费打印用户端',category:'client',action:'install',latest:'1.1.2'},{key:'assist',name:'协助<script>',category:'common',action:'install',latest:'1.2.0'}];
let user='张三',tier='free',overviewHook=null,profileHook=null;const calls=[];
const App={Overview:async()=>overviewHook?overviewHook():({loggedIn:true,username:user,email:'u@example.com',apps}),Profile:async()=>profileHook?profileHook():({user:{username:user,email:'u@example.com',balance:'12.50'},membership:{tier,name:tier==='ultra'?'Ultra':'普通会员',active:tier==='ultra',can_buy:true,tiers:[{tier:'ultra',name:'Ultra',open:true,action:'new',month_price:'99.00',perks:['收费打印']} ]},devices:{items:[{key:'router-1',kind:'router',name:'真实账号路由器',status:'在线',online:true,ips:['192.168.43.13/24'],connection:'XT网络管理'}],unavailable:[]},services:[{name:'出口流量',ok:true,status:'本月已用 36 / 100 GB',quota_bytes:107374182400,remaining_bytes:68719476736,path:'/user/platform-mall'}]}),RunningApps:async()=>({ok:true,apps:apps.filter(a=>a.installed&&!a.managementOnly).map(a=>({key:a.key,running:a.key==='client',known:true}))}),Version:async()=>'2.0.0',CheckUpdate:async()=>({available:false}),NetworkStatus:async()=>({host:'测试电脑',installed:true,service:'Running',address:'1234567890',version:'1.16.2',online:true,networks:[{id:'0123456789abcdef',name:'办公网络',status:'OK',canPause:true,paused:false,assignedAddresses:['192.168.43.13/24']}]}),Install:async key=>{calls.push(['install',key]);return ''},ChangeNetwork:async(id,action)=>{calls.push([action,id]);return ''},OpenWeb:()=>{},AuthorizeNetwork:async()=>'',BuyMembership:async()=>'',Logout:async()=>{}};
const html=fs.readFileSync(path.join(dir,'index.html'),'utf8').replace(/<script src="[^"]+"><\/script>/g,'');
const dom=new JSDOM(html,{runScripts:'dangerously',url:'https://box.local/',pretendToBeVisual:true,beforeParse(w){w.__intervals=[];const interval=w.setInterval.bind(w);w.setInterval=(fn,ms)=>{w.__intervals.push({fn,ms});return interval(fn,ms);};w.go={main:{App}};w.__events={};w.runtime={EventsOn:(name,handler)=>{w.__events[name]=handler;},WindowMinimise:()=>calls.push(['min']),WindowToggleMaximise:()=>calls.push(['max']),Quit:()=>calls.push(['close'])};w.matchMedia=()=>({matches:false});w.HTMLCanvasElement.prototype.getContext=()=>null;w.addEventListener('error',e=>errors.push(String(e.error)));}});const w=dom.window,d=w.document;
const click=q=>{const el=d.querySelector(q);assert(el,'missing '+q);el.click();};const wait=()=>new Promise(r=>setTimeout(r,25));
(async()=>{try{for(const f of ['app.js','network-ui.js','network-scene.js','window-chrome.js','running-ui.js','remote-ui.js']){const script=d.createElement('script');script.textContent=fs.readFileSync(path.join(dir,f),'utf8');d.body.appendChild(script);};await wait();
assert(d.querySelector('#windowTitlebar').contains(d.querySelector('#topMember')));click('#windowMin');click('#windowMax');click('#windowClose');assert.deepEqual(calls.splice(0),[['min'],['max'],['close']]);assert.equal(d.querySelector('#topMember').textContent,'普通会员');assert(d.querySelector('#serverScope').hidden);assert(!d.querySelector('#grid').textContent.includes('储存端'));assert(d.querySelector('#grid').textContent.includes('收费打印用户端'));assert.equal(d.querySelector('#nodeAddress').textContent,'1234567890');assert.equal(d.querySelectorAll('#deviceGrid .device-card').length,2);assert(d.querySelector('#deviceGrid').textContent.includes('测试电脑'));assert(d.querySelector('#deviceGrid').textContent.includes('真实账号路由器'));assert(d.querySelector('#deviceGrid').textContent.includes('192.168.43.13/24'));assert(d.querySelector('#refreshDevices'));assert(d.querySelector('#homeNetworks').textContent.includes('办公网络'));assert(d.querySelector('#homeNetworks').textContent.includes('192.168.43.13'));assert(!d.querySelector('#view-home .stats'));assert(!d.querySelector('#recPanel'));assert(!d.querySelector('#updPanel'));assert(d.querySelector('#launch .home-shortcut'));assert(d.querySelectorAll('#launch .home-shortcut').length<=4);assert(!d.querySelector('#launch [data-key="zerotier"]'));assert(d.querySelector('#launch').textContent.includes('运行中'));assert(d.querySelector('#homeAppStatus').textContent.includes('运行中 1 个'));assert(d.querySelector('#homeArtLabels').textContent.includes('项目用户端'));assert(d.querySelector('#homeArtLabels .app-running-dot'));assert(!d.querySelector('#homeArtLabels').textContent.includes('ZeroTier'));assert(d.querySelector('#view-settings #aboutVer'));assert(d.querySelector('.side-foot #checkUpd'));assert(!d.querySelector('#sideWho'));assert(!d.querySelector('button.top-account'));assert(d.querySelector('#nodeIP').textContent.includes('192.168.43.13'));assert.equal(d.querySelector('#meBalance').textContent,'¥12.50');assert(d.querySelector('#svcList').textContent.includes('剩余 64.00 GB'));
for(const v of ['home','store','me','networks','devices','diagnostics','settings']){click('[data-view="'+v+'"]');assert(!d.querySelector('#view-'+v).hidden);}
const search=d.querySelector('#appSearch');search.value='不存在';search.dispatchEvent(new w.Event('input'));assert(d.querySelector('#grid').textContent.includes('暂无软件'));search.value='收费打印';search.dispatchEvent(new w.Event('input'));assert(d.querySelector('#grid').textContent.includes('收费打印用户端'));search.value='';search.dispatchEvent(new w.Event('input'));click('[data-scope="common"]');assert(d.querySelector('#grid').textContent.includes('协助<script>'));assert(!d.querySelector('#grid').querySelector('script'));assert(!d.querySelector('#grid').textContent.includes('收费打印用户端'));click('.tabs [data-tab="installed"]');assert(d.querySelector('#grid').textContent.includes('ZeroTier'));assert(!d.querySelector('#grid').textContent.includes('项目用户端'));
apps=apps.map(a=>a.key==='storaged'?{...a,action:'install',blocked:''}:a);tier='ultra';await w.refresh();assert.equal(d.querySelector('#topMember').textContent,'Ultra');assert(!d.querySelector('#serverScope').hidden);click('[data-scope="server"]');click('[data-act="install"][data-key="storaged"]');assert(!d.querySelector('#confirmDlg').hidden);click('#confirmNo');await wait();assert.equal(calls.length,0);click('[data-act="install"][data-key="storaged"]');click('#confirmOk');await wait();assert(calls.some(x=>x[0]==='install'&&x[1]==='storaged'));
click('#joinNetwork');const input=d.querySelector('[aria-label="网络 ID"]');input.value='invalid';input.parentElement.querySelector('button').click();assert(d.querySelector('[role="alert"]').textContent);input.value='0011223344556677';input.parentElement.querySelector('button').click();await wait();assert(calls.some(x=>x[0]==='join'&&x[1]==='0011223344556677'));
assert.equal(d.querySelectorAll('.network-table thead th').length,4);assert(d.querySelector('#networkList tr td').textContent.includes('办公网络'));assert(d.querySelector('#networkServiceInfo').textContent.includes('1.16.2'));assert(d.querySelector('#authorizeNetwork').hidden);
const normalStatus=App.NetworkStatus;
App.NetworkStatus=async()=>({installed:true,service:'Running',online:false,networks:[{id:'0011223344556677',name:'离线测试',status:'OK',assignedAddresses:[]}]});await w.refreshNetwork();assert(d.querySelector('#networkList').textContent.includes('节点离线'));assert(!d.querySelector('#networkList').textContent.includes('已连接'));
App.NetworkStatus=async()=>({installed:true,service:'Running',online:true,error:'无法读取本机状态',networks:[]});await w.refreshNetwork();assert(!d.querySelector('#authorizeNetwork').hidden);assert(!d.querySelector('#networkReadError').hidden);assert.equal(d.querySelector('#networkList td').colSpan,4);
App.NetworkStatus=normalStatus;await w.refreshNetwork();
// High/medium priority optimizations.
const disabledResult=await App.Profile();disabledResult.devices.items.push({key:'printer-old',kind:'printer',name:'停用打印机',disabled:true,status:'已停用',online:null,ips:[]});profileHook=async()=>disabledResult;await w.refresh();assert(!d.querySelector('#deviceGrid').textContent.includes('停用打印机'));click('#showDisabledDevices');assert(d.querySelector('#deviceGrid').textContent.includes('停用打印机'));click('#showDisabledDevices');profileHook=null;
App.NetworkStatus=async()=>{throw new Error('offline');};await w.refreshNetwork();assert(d.querySelector('#networkList').textContent.includes('状态已过期'));assert(!d.querySelector('#networkList').textContent.includes('已连接'));App.NetworkStatus=normalStatus;await w.refreshNetwork();
App.NetworkStatus=async()=>({installed:true,service:'Stopped',online:false,error:'ZeroTier 服务未运行',networks:[]});await w.refreshNetwork();assert(!d.querySelector('#startNetworkService').hidden);App.StartNetworkService=async()=>{calls.push(['start-service']);return '';};click('#startNetworkService');await wait();assert(calls.some(x=>x[0]==='start-service'));App.NetworkStatus=normalStatus;await w.refreshNetwork();
let automaticProfiles=0;profileHook=async()=>{automaticProfiles++;return disabledResult;};w.showView('devices');w.__intervals.find(x=>x.ms===15000).fn();await wait();assert.equal(automaticProfiles,1);w.showView('home');w.__intervals.find(x=>x.ms===15000).fn();await wait();assert.equal(automaticProfiles,1,'remote devices polling stops off-page');profileHook=null;
// A pending account refresh must retain the previous membership and balance.
let finishProfile;profileHook=()=>new Promise(r=>finishProfile=r);const pending=w.refresh();await wait();assert.equal(d.querySelector('#topMember').textContent,'Ultra');assert.equal(d.querySelector('#meBalance').textContent,'¥12.50');finishProfile(disabledResult);await pending;profileHook=null;
// Managed applications are hidden in the catalog but remain uninstallable on this computer.
apps.push({key:'expired-server',name:'到期服务端',category:'server',installed:true,managementOnly:true,action:'manage',canOpen:false});await w.refresh();w.showView('store','all','client');assert(!d.querySelector('#grid').textContent.includes('到期服务端'));click('.tabs [data-tab="installed"]');assert(d.querySelector('[data-act="uninstall"][data-key="expired-server"]'));assert(!d.querySelector('[data-act="install"][data-key="expired-server"]'));const beforeInstalls=calls.filter(x=>x[0]==='install').length;await w.doInstall('expired-server');assert.equal(calls.filter(x=>x[0]==='install').length,beforeInstalls);
// Successful opens update recency, and pinning is stored per account.
App.Open=async()=>'';w.showView('store','all','client');click('[data-act="menu"][data-key="client"]');click('[data-act="pin"][data-key="client"]');assert(d.querySelector('#launch').textContent.includes('已固定'));click('#launch [data-act="open"]');await wait();assert(JSON.parse(w.localStorage.getItem('xtbox-home:u@example.com')).recent.client);
App.NetworkStatus=async()=>({...(await normalStatus()),leftNetworks:[{id:'aabbccddeeff0011',name:'已退出的办公网'},{id:'0123456789abcdef',name:'已加入的网络不应重复'}]});await w.refreshNetwork();assert(!d.querySelector('#leftNetworksSection').hidden);assert(d.querySelector('#leftNetworksList').textContent.includes('已退出的办公网'));assert(!d.querySelector('#leftNetworksList').textContent.includes('不应重复'));click('[data-rejoin-network="aabbccddeeff0011"]');await wait();assert(calls.some(x=>x[0]==='join'&&x[1]==='aabbccddeeff0011'));App.NetworkStatus=normalStatus;await w.refreshNetwork();assert(d.querySelector('#leftNetworksSection').hidden);
// Pause and removal are separate operations; locked removal cannot be clicked.
w.showView('networks');await w.refreshNetwork();const leave=d.querySelector('[data-leave-network]');assert(leave.disabled);let pausedNetwork=false;App.NetworkStatus=async()=>{const n=await normalStatus();n.networks[0].paused=pausedNetwork;return n;};App.SetNetworkPaused=async(id,value)=>{calls.push(['pause',id,value]);pausedNetwork=value;return '';};const joinsBefore=calls.filter(x=>x[0]==='leave'||x[0]==='join').length;
click('[data-pause-network]');await wait();assert(calls.some(x=>x[0]==='pause'&&x[2]===true));assert(d.querySelector('[data-pause-network]').textContent.includes('恢复连接'));assert(d.querySelector('#networkList').textContent.includes('已暂停'));assert(d.querySelector('#networkSummary').textContent.includes('已连接 0 个网络'));assert.equal(calls.filter(x=>x[0]==='leave'||x[0]==='join').length,joinsBefore);
click('[data-pause-network]');await wait();assert(d.querySelector('[data-pause-network]').textContent.includes('暂停连接'));
App.UnlockNetworkRemoval=async()=>'';let locks=0;App.LockNetworkRemoval=async()=>{locks++;};click('#unlockNetworkRemoval');assert(!d.querySelector('#confirmDlg').hidden);click('#confirmOk');await wait();assert(!d.querySelector('[data-leave-network]').disabled);w.showView('home');assert(d.querySelector('[data-leave-network]').disabled);assert(locks>0);App.NetworkStatus=normalStatus;
const runningNormal=App.RunningApps;App.RunningApps=async()=>({ok:true,apps:apps.map(a=>({key:a.key,running:false,known:true}))});await w.refreshRunningApps();assert(d.querySelector('#homeAppStatus').textContent.includes('运行中 0 个'));assert.equal(d.querySelector('#homeArtLabels').children.length,0);assert(d.querySelector('#launch').textContent.includes('未运行'));App.RunningApps=async()=>{throw new Error('process scan failed')};await w.refreshRunningApps();assert(d.querySelector('#homeAppStatus').textContent.includes('状态待确认'));assert.equal(d.querySelector('#homeArtLabels').children.length,0);App.RunningApps=runningNormal;await w.refreshRunningApps();assert(d.querySelector('#homeArtLabels').textContent.includes('项目用户端'));
// Stop requires confirmation; declining force never terminates the application.
const stopCalls=[];App.StopApp=async(key,force)=>{stopCalls.push([key,force]);return force?{stopped:true,message:'应用已停止'}:{needsForce:true,message:'等待退出'};};w.showView('store','all','client');await w.refreshRunningApps();assert(d.querySelector('[data-act="stop"][data-key="client"]'));let stopping=w.stopAppFromBox('client');click('#confirmNo');await stopping;assert.equal(stopCalls.length,0);stopping=w.stopAppFromBox('client');click('#confirmOk');await wait();assert(d.querySelector('#confirmTitle').textContent.includes('仍在运行'));click('#confirmNo');await stopping;assert.deepEqual(stopCalls,[['client',false]]);stopping=w.stopAppFromBox('client');click('#confirmOk');await wait();click('#confirmOk');await stopping;assert.deepEqual(stopCalls.slice(-2),[['client',false],['client',true]]);await w.stopAppFromBox('zerotier');assert.equal(stopCalls.length,3);
// Printing stop warns about the background service before requesting elevation.
const printStop=w.stopAppFromBox('printer-paid-client');assert(d.querySelector('#confirmDlg').textContent.includes('先退出打印窗口'));assert(d.querySelector('#confirmDlg').textContent.includes('再停止'));click('#confirmNo');await printStop;

// The response of an older refresh must not replace a newer account.
let resolveOld;overviewHook=()=>new Promise(r=>resolveOld=r);const old=w.refresh();overviewHook=null;user='李四';await w.refresh();resolveOld({loggedIn:true,username:'旧用户',apps:[]});await old;assert.equal(d.querySelector('#topName').textContent,'李四');
// Profile errors are visible and do not create an infinite refresh loop.
profileHook=async()=>({error:'网络暂不可用'});await w.refresh();assert(d.querySelector('#profileRefreshNotice').textContent.includes('网络暂不可用'));assert(d.querySelector('#svcList').textContent.includes('剩余 64.00 GB'));
profileHook=null;await w.refresh();let buyCalls=0;App.BuyMembership=async()=>{buyCalls++;return '';};const firstBuy=w.buyMember('ultra','month','99.00');await w.buyMember('ultra','month','99.00');assert(!d.querySelector('#confirmDlg').hidden);click('#confirmOk');await firstBuy;assert.equal(buyCalls,1,'duplicate membership clicks must not charge twice');
profileHook=async()=>null;await w.refresh();assert(!d.querySelector('#meLogin').hidden);assert(!d.querySelector('#grid').textContent.includes('储存端'),'expired session clears restricted apps');assert(!d.querySelector('#deviceGrid').textContent.includes('真实账号路由器'),'expired session clears account devices');

w.showView('settings');
const safetyInput=d.querySelector('#remoteSafetyPassword'),safetyConfirm=d.querySelector('#remoteSafetyConfirm');
const submitSafety=()=>d.querySelector('#remoteSafetyForm').dispatchEvent(new w.Event('submit',{cancelable:true}));
let saveCalls=0, finishSave;
App.SetRemoteSafetyPassword=value=>{
 assert.equal(value,'test-password');saveCalls++;
 return new Promise(resolve=>{finishSave=resolve;});
};
safetyInput.value='test-password';safetyConfirm.value='different';submitSafety();
assert.equal(saveCalls,0,'mismatched passwords must not reach the engine');
safetyConfirm.value=safetyInput.value;submitSafety();submitSafety();
assert.equal(saveCalls,1,'duplicate save must not start a second password change');
assert.equal(safetyInput.value,'');assert.equal(safetyConfirm.value,'');
finishSave({ok:false,message:'引擎未就绪'});await wait();
assert(!d.querySelector('#remoteSafetySave').disabled,'failed change must allow retry');
safetyInput.value='unsubmitted';safetyConfirm.value='unsubmitted';w.showView('home');
assert.equal(safetyInput.value,'');assert.equal(safetyConfirm.value,'');

// The integrated page never starts the old assistant homepage.
let remoteEnabled=true,remoteCalls=[];
App.RemoteStatus=async()=>({ready:true,running:remoteEnabled,background:remoteEnabled,id:remoteEnabled?'123456789':'',hasPassword:remoteEnabled,message:remoteEnabled?'后台已启用':'后台已停用'});
App.CopyRemoteDiagnostics=async()=>{remoteCalls.push('diagnostics')};
App.RevealRemotePassword=async()=>'secret88';
App.RemoteHistory=async()=>[{id:'987654321',kind:'desktop',attemptedAt:'2026-11-02T12:00:00Z',favorite:false}];
App.DisableRemote=async()=>{remoteCalls.push('disable');remoteEnabled=false;return {ok:true,message:'已停用'}};
App.EnableRemote=async()=>{remoteCalls.push('enable');remoteEnabled=true;return {ok:true,message:'已启用'}};
App.ConnectRemote=async(...args)=>{remoteCalls.push(args);return {ok:true,message:'已发起'}};
App.FavoriteRemote=async()=>{};App.CopyRemoteInvitation=async()=>{};
w.showView('remote');await wait();assert(!d.querySelector('#view-remote').hidden);assert(d.querySelector('#view-home').hidden);assert.equal(d.querySelector('#remotePassword').textContent,'••••••••');click('#remoteShowPassword');await wait();assert.equal(d.querySelector('#remotePassword').textContent,'secret88');w.showView('home');assert(!d.querySelector('#remotePassword').textContent.includes('secret88'));w.showView('remote');await wait();
// Slow status polling must preserve usable controls and typed values.
let finishReveal;
App.RevealRemotePassword=()=>new Promise(resolve=>{finishReveal=resolve;});
click('#remoteShowPassword');w.showView('home');finishReveal('late-secret');await wait();
assert(!d.querySelector('#remotePassword').textContent.includes('late-secret'));
App.RevealRemotePassword=async()=>'secret88';w.showView('remote');await wait();
click('#remoteShowPassword');await wait();assert.equal(d.querySelector('#remotePassword').textContent,'secret88');
remoteEnabled=false;w.__intervals.filter(x=>x.ms===15000).at(-1).fn();await wait();
assert.equal(d.querySelector('#remotePassword').textContent,'未设置');
remoteEnabled=true;click('#remoteRefresh');await wait();assert.equal(d.querySelector('#remotePassword').textContent,'••••••••');
const originalRemoteStatus=App.RemoteStatus;
let finishStatus;
App.RemoteStatus=()=>new Promise(resolve=>{finishStatus=resolve;});
d.querySelector('#remotePeer').value='987654321';click('#remoteRefresh');
assert(!d.querySelector('#remoteConnect').disabled,'polling must not disable connection');
assert(d.querySelector('#remoteRefresh').disabled,'duplicate refresh is prevented');
assert.equal(d.querySelector('#remotePeer').value,'987654321');
w.showView('home');finishStatus(await originalRemoteStatus());await wait();
assert(!d.querySelector('#remotePassword').textContent.includes('secret88'));
App.RemoteStatus=originalRemoteStatus;w.showView('remote');await wait();
for(const [registration,label] of [['online','公网注册在线'],['offline','公网注册离线'],['unknown','公网状态待确认']]){
 App.RemoteStatus=async()=>({...await originalRemoteStatus(),registration});click('#remoteRefresh');await wait();assert.equal(d.querySelector('#remoteServiceBadge').textContent,label);
}
App.RemoteStatus=originalRemoteStatus;
click('#remoteDiagnostics');await wait();assert.equal(remoteCalls.pop(),'diagnostics');
let resolveOldDeviceList;
App.RemoteAccountDevices=()=>new Promise(resolve=>{resolveOldDeviceList=resolve;});
click('#remoteRefresh');await wait();w.showView('me');
App.RemoteAccountDevices=async()=>[{name:'Office B',device_id:'654321'}];
w.showView('remote');await wait();
resolveOldDeviceList([{name:'Office A',device_id:'123456'}]);await wait();
assert.equal(d.querySelector('#remoteAccountList').textContent,'Office B · 654321 · 设备身份待确认');
const pollRemote=w.__intervals.filter(x=>x.ms===15000).at(-1).fn;
let listReads=0,finishPoll;
App.RemoteAccountDevices=()=>{listReads++;return new Promise(resolve=>{finishPoll=resolve;});};
pollRemote();pollRemote();
assert.equal(listReads,1);
assert(d.querySelector('#remoteAccountList').textContent.includes('Office B'));
finishPoll([{name:'Office B',device_id:'654321',identity:'verified',registration:'offline'}]);await wait();
assert(d.querySelector('#remoteAccountList').textContent.includes('注册离线'));
for(const [identity,expected] of [['unknown','设备身份待确认'],['changed','设备身份已变更，需重新验证'],['verified','注册在线']]){
 App.RemoteAccountDevices=async()=>[{name:'Office B',device_id:'654321',identity,registration:'online'}];
 pollRemote();await wait();assert.equal(d.querySelector('#remoteAccountList').textContent,'Office B · 654321 · '+expected);
}
w.showView('home');pollRemote();assert.equal(listReads,1);
App.RemoteAccountDevices=async()=>[];w.showView('remote');await wait();
d.querySelector('#remotePeer').value='--service';click('#remoteConnect');await wait();assert.equal(remoteCalls.length,0);
d.querySelector('#remotePeer').value='987654321';click('#remoteFile');await wait();assert.deepEqual(remoteCalls[0],['987654321','consent','','file']);
click('#remoteDisable');click('#confirmNo');await wait();assert(!remoteCalls.includes('disable'));
click('#remoteDisable');click('#confirmOk');await wait();assert(remoteCalls.includes('disable'));assert(d.querySelector('#remoteConnect').disabled);assert(!d.querySelector('#remoteEnable').hidden);
click('#remoteEnable');click('#confirmOk');await wait();assert(remoteCalls.includes('enable'));assert(!d.querySelector('#remoteConnect').disabled);
w.showView('diagnostics');click('#openRepairTool');await wait();assert(!d.querySelector('#view-remote').hidden);
App.RemoteStatus=async()=>{throw new Error('read failed')};click('#remoteRefresh');await wait();assert(d.querySelector('#remoteConnect').disabled);assert.equal(d.querySelector('#remoteID').textContent,'—');

// Outbound hosted sessions can start even when the legacy service is unavailable.
App.HasHostedRemoteEngine=async()=>true;
let openedPeer='',closed=0;
App.OpenHostedRemote=async peer=>{openedPeer=peer;};
App.CloseHostedRemote=async()=>{closed++;};
App.LayoutHostedRemote=async()=>{};
d.querySelector('#hostedRemoteSession').scrollIntoView=()=>{};
click('#remoteRefresh');await wait();
assert(!d.querySelector('#remoteConnect').disabled);
assert(d.querySelector('#remoteShowPassword').hidden,'XT safety password must not expose the legacy secret');
let legacyResetCalls=0;App.ResetRemotePassword=async()=>{legacyResetCalls++;};
click('#remoteResetPassword');await wait();
assert(!d.querySelector('#view-settings').hidden);
assert.equal(d.activeElement.id,'remoteSafetyPassword');
assert.equal(legacyResetCalls,0,'XT safety settings must not reset the legacy engine password');
w.showView('remote');await wait();
d.querySelector('#remotePeer').value='987654321';click('#remoteConnect');await wait();
assert.equal(openedPeer,'987654321');assert(!d.querySelector('#hostedRemoteSession').hidden);
assert(d.querySelector('#remoteConnect').disabled);
let engineRunning=true;
App.HostedRemoteRunning=async()=>engineRunning;
await w.__events['box:hosted-remote-exit']();
assert(!d.querySelector('#hostedRemoteSession').hidden,'an old exit event must preserve the replacement session');
engineRunning=false;await w.__events['box:hosted-remote-exit']();
assert(d.querySelector('#hostedRemoteSession').hidden,'engine exit must release the surface');
assert(!d.querySelector('#remoteConnect').disabled,'engine exit must allow reconnection');
click('#remoteConnect');await wait();
click('#closeHostedRemote');await wait();assert.equal(closed,1);assert(d.querySelector('#hostedRemoteSession').hidden);
let hostedFilePeer='';App.OpenHostedFiles=async peer=>{hostedFilePeer=peer;};
const legacyCallsBeforeFile=remoteCalls.length;
click('#remoteFile');await wait();
assert.equal(hostedFilePeer,'987654321');
assert.equal(remoteCalls.length,legacyCallsBeforeFile,'hosted file transfer must not invoke the legacy engine');
assert(!d.querySelector('#hostedRemoteSession').hidden);
click('#closeHostedRemote');await wait();
// A missing saved secret must prompt once, while a successful cache hit opens directly.
App.HasAccountRemoteEngine=async()=>true;
App.RemoteStatus=originalRemoteStatus;
App.RemoteAccountDevices=async()=>[{name:'Office B',device_id:'654321',identity:'verified',registration:'online'}];
w.HTMLDialogElement.prototype.showModal=function(){this.open=true;};
const accountAttempts=[];let hasRemembered=false;
App.OpenAccountRemote=async(id,password)=>{
 accountAttempts.push([id,password]);
 if(!password&&!hasRemembered)throw new Error('请输入目标电脑的安全密码');
};
click('#remoteRefresh');await wait();
click('#remoteAccountList button');await wait();
const passwordDialog=d.querySelector('dialog[open]');
assert(passwordDialog,'first account connection must prompt for its target');
passwordDialog.querySelector('input').value='test-only-password';
passwordDialog.querySelector('form').dispatchEvent(new w.Event('submit',{cancelable:true}));await wait();
assert.deepEqual(accountAttempts,[['654321',''],['654321','test-only-password']]);
assert.equal(passwordDialog.querySelector('input').value,'');
assert(!d.contains(passwordDialog));click('#closeHostedRemote');await wait();
hasRemembered=true;click('#remoteAccountList button');await wait();
assert.equal(accountAttempts.length,3);assert.equal(accountAttempts[2][1],'');
click('#closeHostedRemote');await wait();
let accountFileArgs;App.OpenAccountFiles=async(...args)=>{accountFileArgs=args;};
const fileButton=[...d.querySelectorAll('#remoteAccountList button')].find(b=>b.textContent==='文件传输');
assert(fileButton,'same-account devices need a file transfer action');
fileButton.click();await wait();
assert.equal(accountFileArgs[0],'654321');assert.equal(accountFileArgs[1],'');
assert(!d.querySelector('#hostedRemoteSession').hidden);

assert(!d.querySelector('dialog[open]'));click('#closeHostedRemote');await wait();
assert.deepEqual(errors,[]);console.log('PASS XTBox 2.0.10: integrated remote assistance, password privacy, stop consent, file transfer routing, failure states; eight pages, real network binding, public print client, hidden unpurchased servers, scoped filters, install confirmation, membership/balance/quota, network validation, stale-account responses and profile errors');
}finally{w.close();}})().catch(e=>{console.error(e);process.exit(1)});

