const fs=require('fs'),path=require('path'),assert=require('assert');
const {JSDOM,ResourceLoader}=require('jsdom');
const dir=path.dirname(path.resolve(process.argv[2])),errors=[];
let apps=[{key:'client',name:'项目用户端',category:'client',installed:true,current:'1.0.72',latest:'1.0.73',action:'update',canOpen:true},{key:'zerotier',name:'ZeroTier',category:'common',installed:true,action:'none',canOpen:true},{key:'storaged',name:'储存端',category:'server',action:'buy',blocked:'purchase',installed:false,latest:'1.0.72'},{key:'printer-paid-client',name:'收费打印用户端',category:'client',action:'install',latest:'1.1.2'},{key:'assist',name:'协助<script>',category:'common',action:'install',latest:'1.2.0'}];
let user='张三',tier='free',overviewHook=null,profileHook=null;const calls=[];
const App={Overview:async()=>overviewHook?overviewHook():({loggedIn:true,username:user,email:'u@example.com',apps}),Profile:async()=>profileHook?profileHook():({user:{username:user,email:'u@example.com',balance:'12.50'},membership:{tier,name:tier==='ultra'?'Ultra':'普通会员',active:tier==='ultra',can_buy:true,tiers:[{tier:'ultra',name:'Ultra',open:true,action:'new',month_price:'99.00',perks:['收费打印']} ]},devices:{items:[{key:'router-1',kind:'router',name:'真实账号路由器',status:'在线',online:true,ips:['192.168.43.13/24'],connection:'XT网络管理'}],unavailable:[]},services:[{name:'出口流量',ok:true,status:'本月已用 36 / 100 GB',quota_bytes:107374182400,remaining_bytes:68719476736,path:'/user/platform-mall'}]}),RunningApps:async()=>({ok:true,apps:apps.filter(a=>a.installed&&!a.managementOnly).map(a=>({key:a.key,running:a.key==='client',known:true}))}),Version:async()=>'2.0.0',CheckUpdate:async()=>({available:false}),NetworkStatus:async()=>({host:'测试电脑',installed:true,service:'Running',address:'1234567890',version:'1.16.2',online:true,networks:[{id:'0123456789abcdef',name:'办公网络',status:'OK',canPause:true,paused:false,assignedAddresses:['192.168.43.13/24']}]}),Install:async key=>{calls.push(['install',key]);return ''},ChangeNetwork:async(id,action)=>{calls.push([action,id]);return ''},OpenWeb:()=>{},AuthorizeNetwork:async()=>'',BuyMembership:async()=>'',Logout:async()=>{}};
const testChannel = process.env.XTBOX_TEST_CHANNEL || 'beta';
App.UpdateChannel = async () => testChannel;
App.Version = async () => '2.2.9';
const defaultDirs={downloadDir:'D:/XTBox/downloads',installDir:'D:/XTBox/apps'};
let installDirs={...defaultDirs};
App.InstallLocations=async()=>installDirs;
App.BrowseInstallLocation=async()=> 'E:/XT Downloads';
App.SaveInstallLocations=async(downloadDir,installDir)=>{
  installDirs={downloadDir:downloadDir||defaultDirs.downloadDir,installDir:installDir||defaultDirs.installDir};
};
let standaloneMesh=true,failMeshPanel=false,meshStartCalls=0,meshPanelReads=0;
App.StandaloneMeshInstalled=async()=>standaloneMesh;
App.StartEmbeddedMesh=async()=>{meshStartCalls++; return '';};
let meshAccount={needsBoxLogin:true},meshOverview={zt:{installed:false},joined:[],networks:[],status:{}};
const meshAPI={Account:async()=>meshAccount,Overview:async()=>meshOverview,RuleSettings:async()=>({})};
class MeshAssets extends ResourceLoader {
  fetch(url) {
    const match=new URL(url).pathname.match(/^\/mesh\/([a-z.-]+)$/);
    return match?Promise.resolve(fs.readFileSync(path.join(dir,'mesh',match[1]))):null;
  }
}
const html=fs.readFileSync(path.join(dir,'index.html'),'utf8').replace(/<script src="[^"]+"><\/script>/g,'');
const dom=new JSDOM(html,{runScripts:'dangerously',resources:new MeshAssets(),url:'https://box.local/',pretendToBeVisual:true,beforeParse(w){w.__intervals=[];const interval=w.setInterval.bind(w);w.setInterval=(fn,ms)=>{w.__intervals.push({fn,ms});return interval(fn,ms);};w.go={main:{App},meshdesk:{App:meshAPI}};w.fetch=async url=>{
  assert.equal(url,'mesh/panel.html');meshPanelReads++;
  return {ok:!failMeshPanel,text:async()=>fs.readFileSync(path.join(dir,'mesh','panel.html'),'utf8')};
};w.__events={};w.runtime={EventsOn:(name,handler)=>{w.__events[name]=handler;},WindowMinimise:()=>calls.push(['min']),WindowToggleMaximise:()=>calls.push(['max']),Quit:()=>calls.push(['close'])};w.matchMedia=()=>({matches:false});w.HTMLCanvasElement.prototype.getContext=()=>null;w.addEventListener('error',e=>errors.push(String(e.error)));}});const w=dom.window,d=w.document;
const click=q=>{const el=d.querySelector(q);assert(el,'missing '+q);el.click();};const wait=()=>new Promise(r=>setTimeout(r,25));
(async()=>{try{for(const f of ['app.js','network-ui.js','network-scene.js','window-chrome.js','running-ui.js','mesh-boot.js']){const script=d.createElement('script');script.textContent=fs.readFileSync(path.join(dir,f),'utf8');d.body.appendChild(script);};await wait();
const prefix = testChannel === 'beta' ? 'cs-v' : 'v';
const edition = testChannel === 'beta' ? '测试版' : '正式版';
for (const id of ['titleVersion', 'ver']) {
  assert.equal(d.getElementById(id).textContent, prefix + '2.2.9');
  assert.equal(d.getElementById(id).title, edition);
}
assert.equal(d.querySelector('#aboutVer').textContent, '当前版本 ' + prefix + '2.2.9（' + edition + '）');
const originalCheckUpdate = App.CheckUpdate;
App.CheckUpdate = async () => ({available:true, version:'2.2.10', current:'2.2.9', sizeMb:10});
click('#checkUpd'); await wait();
assert(d.querySelector('#updateText').textContent.includes('新版本 ' + prefix + '2.2.10'));
assert(d.querySelector('#updateText').textContent.includes('当前 ' + prefix + '2.2.9'));
click('#updateLater');
App.CheckUpdate = originalCheckUpdate;

assert(d.querySelector('#windowTitlebar').contains(d.querySelector('#topMember')));click('#windowMin');click('#windowMax');click('#windowClose');assert.deepEqual(calls.splice(0),[['min'],['max'],['close']]);assert.equal(d.querySelector('#topMember').textContent,'普通会员');assert(d.querySelector('#serverScope').hidden);assert(!d.querySelector('#grid').textContent.includes('储存端'));assert(d.querySelector('#grid').textContent.includes('收费打印用户端'));assert.equal(d.querySelector('#nodeAddress').textContent,'1234567890');assert.equal(d.querySelectorAll('#deviceGrid .device-card').length,2);assert(d.querySelector('#deviceGrid').textContent.includes('测试电脑'));assert(d.querySelector('#deviceGrid').textContent.includes('真实账号路由器'));assert(d.querySelector('#deviceGrid').textContent.includes('192.168.43.13/24'));assert(d.querySelector('#refreshDevices'));assert(d.querySelector('#homeNetworks').textContent.includes('办公网络'));assert(d.querySelector('#homeNetworks').textContent.includes('192.168.43.13'));assert(!d.querySelector('#view-home .stats'));assert(!d.querySelector('#recPanel'));assert(!d.querySelector('#updPanel'));assert(d.querySelector('#launch .home-shortcut'));assert(d.querySelectorAll('#launch .home-shortcut').length<=4);assert(!d.querySelector('#launch [data-key="zerotier"]'));assert(d.querySelector('#launch').textContent.includes('运行中'));assert(d.querySelector('#homeAppStatus').textContent.includes('运行中 1 个'));assert(d.querySelector('#homeArtLabels').textContent.includes('项目用户端'));assert(d.querySelector('#homeArtLabels .app-running-dot'));assert(!d.querySelector('#homeArtLabels').textContent.includes('ZeroTier'));assert(d.querySelector('#view-settings #aboutVer'));assert(d.querySelector('.side-foot #checkUpd'));assert(!d.querySelector('#sideWho'));assert(!d.querySelector('button.top-account'));assert(d.querySelector('#nodeIP').textContent.includes('192.168.43.13'));assert.equal(d.querySelector('#meBalance').textContent,'¥12.50');assert(d.querySelector('#svcList').textContent.includes('剩余 64.00 GB'));
for(const v of ['home','store','me','networks','devices','diagnostics','settings','mesh']){click('[data-view="'+v+'"]');assert(!d.querySelector('#view-'+v).hidden);}
await wait();
assert.equal(d.querySelector('#downloadLocation').value, defaultDirs.downloadDir);
click('#browseDownloadLocation');await wait();
assert.equal(d.querySelector('#downloadLocation').value, 'E:/XT Downloads');
d.querySelector('#appInstallLocation').value='E:/XT Apps';
click('#installLocationsForm button[type=submit]');await wait();
assert.deepEqual(installDirs,{downloadDir:'E:/XT Downloads',installDir:'E:/XT Apps'});
click('#resetInstallLocations');await wait();
assert.deepEqual(installDirs,defaultDirs);
assert.equal(d.querySelector('#appInstallLocation').value, defaultDirs.installDir);
const search=d.querySelector('#appSearch');search.value='不存在';search.dispatchEvent(new w.Event('input'));assert(d.querySelector('#grid').textContent.includes('暂无软件'));search.value='收费打印';search.dispatchEvent(new w.Event('input'));assert(d.querySelector('#grid').textContent.includes('收费打印用户端'));search.value='';search.dispatchEvent(new w.Event('input'));click('[data-scope="common"]');assert(d.querySelector('#grid').textContent.includes('协助<script>'));assert(!d.querySelector('#grid').querySelector('script'));assert(!d.querySelector('#grid').textContent.includes('收费打印用户端'));click('.tabs [data-tab="installed"]');assert(d.querySelector('#grid').textContent.includes('ZeroTier'));assert(!d.querySelector('#grid').textContent.includes('项目用户端'));
apps=apps.map(a=>a.key==='storaged'?{...a,action:'install',blocked:''}:a);tier='ultra';await w.refresh();assert.equal(d.querySelector('#topMember').textContent,'Ultra');assert(!d.querySelector('#serverScope').hidden);click('[data-scope="server"]');click('[data-act="install"][data-key="storaged"]');assert(!d.querySelector('#confirmDlg').hidden);click('#confirmNo');await wait();assert.equal(calls.length,0);click('[data-act="install"][data-key="storaged"]');click('#confirmOk');await wait();assert(calls.some(x=>x[0]==='install'&&x[1]==='storaged'));
click('#joinNetwork');const input=d.querySelector('[aria-label="网络 ID"]');input.value='invalid';input.parentElement.querySelector('button').click();assert(d.querySelector('[role="alert"]').textContent);input.value='0011223344556677';input.parentElement.querySelector('button').click();await wait();assert(calls.some(x=>x[0]==='join'&&x[1]==='0011223344556677'));
assert.equal(d.querySelectorAll('.network-table thead th').length,5);assert(d.querySelector('#networkList tr td').textContent.includes('办公网络'));assert(d.querySelector('#networkServiceInfo').textContent.includes('1.16.2'));assert(d.querySelector('#authorizeNetwork').hidden);
const normalStatus=App.NetworkStatus;

let relayService = 'Running';
const relayStates = [];
const relaySummary = {updated: Math.floor(Date.now()/1000), networks: 1, trials: 2, verified: 0, queued: 0};
App.NetworkStatus = async () => ({...await normalStatus(), relayService, relay: relaySummary});
App.SetRelayEnabled = async enabled => {
  relayStates.push(enabled);
  relayService = enabled ? 'Running' : 'Stopped';
  return '';
};
await w.refreshNetwork();
const relayText = d.querySelector('#relayServiceStatus');
assert(!d.querySelector('#relayServicePanel').hidden);
assert(relayText.textContent.includes('试用路径 2 条'));
assert(relayText.textContent.includes('业务已验证 0 条'));
let scans=0, finishScan;
App.RefreshRelayStatus=()=>{
  scans++;
  return new Promise(resolve=>{finishScan=resolve;});
};
const scanButton=d.querySelector('[data-network-refresh]');
const scanLabel=scanButton.textContent;
await w.refreshNetwork();
click('#runDiagnosis'); await wait();
assert.equal(scans,1);
assert(scanButton.disabled && scanButton.getAttribute('aria-busy')==='true');
assert(d.querySelector('#runDiagnosis').disabled);
assert(relayText.textContent.includes('正在重新扫描'));
scanButton.click();
click('#runDiagnosis');
await w.refreshNetwork();
assert.equal(scans,1);
assert(relayText.textContent.includes('正在重新扫描'));
relaySummary.localIssue='adapter_unavailable';
finishScan(''); await wait();
assert(!scanButton.disabled && !scanButton.hasAttribute('aria-busy'));
assert.equal(scanButton.textContent,scanLabel);
assert(relayText.textContent.includes('暂时无法读取本机 ZeroTier 虚拟网卡'));
assert(d.querySelector('#diagnosisRelayStatus').textContent.includes('暂时无法读取本机 ZeroTier 虚拟网卡'));
click('#runDiagnosis'); await wait();
assert.equal(scans,2);
finishScan('尚未收到本次扫描结果'); await wait();
assert(d.querySelector('#diagnosisFeedback').textContent.includes('尚未收到本次扫描结果'));
relaySummary.engines={identity_permissions_unverified:1};
await w.refreshNetwork();
let identityOpened=0;
App.OpenIdentityRepair=async()=>{identityOpened++;return '';};
click('#diagnosisIdentity'); await wait();
assert.equal(identityOpened,1);
assert(d.querySelector('#diagnosisFeedback').textContent.includes('工具已打开'));
assert.equal(scans,2);
w.showView('diagnostics');
w.dispatchEvent(new w.Event('focus')); await wait();
assert.equal(scans,3);
delete relaySummary.engines;
finishScan(''); await wait();
assert(d.querySelector('#diagnosisIdentity').hidden);
relayService='Stopped';
click('#runDiagnosis'); await wait();
assert.equal(scans,3);
assert(d.querySelector('#diagnosisRelayStatus').textContent.includes('已停止'));
relayService='Running';
for(const [issue,label] of [
  ['service_unavailable','ZeroTier 服务未运行'],['api_unavailable','无法读取本机 ZeroTier 接口'],
  ['invalid_response','返回了无效数据'],['no_eligible_network','等待已授权并分配 IPv4'],
]){
  relaySummary.localIssue=issue;
  await w.refreshNetwork();
  assert(relayText.textContent.includes(label));
}
relaySummary.localIssue='<unexpected-local-issue>';
relaySummary.localUnavailable=true;
await w.refreshNetwork();
assert(relayText.textContent.includes('本机 ZeroTier 状态暂不可读'));
assert(!relayText.textContent.includes(relaySummary.localIssue));
delete relaySummary.localIssue;
delete relaySummary.localUnavailable;
relaySummary.engines={driver_unavailable:2};
relaySummary.memberSetupIssues=[
  {interfaceIndex:7,stage:'udp_socket',windowsCode:10048},
  {interfaceIndex:8,stage:'private-raw-error',windowsCode:5}
];
await w.refreshNetwork();
assert(relayText.textContent.includes('网卡 7：成员中转 UDP 套接字初始化失败（Windows 错误 10048）'));
assert(relayText.textContent.includes('中转驱动暂不可用（1 个网络）'));
assert(!relayText.textContent.includes('private-raw-error'));
const statusWithRelay=App.NetworkStatus;
const namedAdapter={id:'aaaaaaaaaaaaaaaa',name:'测试网络',interfaceIndex:7,status:'OK',assignedAddresses:[]};
App.NetworkStatus=async()=>({...await statusWithRelay(),networks:[namedAdapter]});
await w.refreshNetwork();
assert(relayText.textContent.includes('测试网络（网卡 7）：成员中转 UDP'));
App.NetworkStatus=async()=>({...await statusWithRelay(),networks:[namedAdapter,{...namedAdapter,id:'bbbbbbbbbbbbbbbb',name:'重名映射'}]});
await w.refreshNetwork();
assert(relayText.textContent.includes('网卡 7：成员中转 UDP'));
assert(!relayText.textContent.includes('测试网络') && !relayText.textContent.includes('重名映射'));
App.NetworkStatus=statusWithRelay;
delete relaySummary.engines;
delete relaySummary.memberSetupIssues;
const handoffAt=Math.floor(Date.now()/1000);
for(const [result,label] of [
  ['wait_fresh_syn_timeout','等待应用重传 SYN 超时'],
  ['listener_synack_timeout','等待本机监听器回复 SYN-ACK 超时'],
  ['listener_accept_timeout','等待本机接受连接超时'],
  ['listener_accepted','本机监听器已接受连接'],
  ['gateway_failed','连接服务器网关失败'],
  ['listener_open_failed','本机监听或握手捕获初始化失败'],
  ['packet_inject_failed','注入握手包失败'],
  ['capture_failed','捕获握手包失败'],
  ['listener_accept_failed','本机监听器接受连接失败'],
  ['owner_changed','未能再次确认原应用的待连接套接字'],
]) {
  relaySummary.serverHandoff={interfaceIndex:7,result,at:handoffAt};
  await w.refreshNetwork();
  assert(relayText.textContent.includes('最近一次服务器 TCP 接管'));
  assert(relayText.textContent.includes('网卡 7）') && relayText.textContent.includes(label));
  assert(relayText.textContent.includes('业务已验证 0 条'));
}
relaySummary.serverHandoff.result='private-raw-error';
await w.refreshNetwork();
assert(!relayText.textContent.includes('最近一次服务器 TCP 接管') && !relayText.textContent.includes('private-raw-error'));
delete relaySummary.serverHandoff;
App.RefreshRelayStatus=async()=>{throw Error('service unavailable');};
scanButton.click(); await wait();
assert(!scanButton.disabled && !scanButton.hasAttribute('aria-busy'));
relaySummary.updated -= 60;
await w.refreshNetwork();
assert(relayText.textContent.includes('等待状态更新'));
click('#toggleRelayService'); await wait();
assert(relayText.textContent.includes('已停止'));
click('#toggleRelayService'); await wait();
assert.deepEqual(relayStates, [false, true]);
relayService = 'StartPending';
await w.refreshNetwork();
assert(d.querySelector('#toggleRelayService').disabled);
for (const [state, text] of [['unavailable','规则暂不可用'],['waiting_adapter','等待 ZeroTier 网卡']]) {
  App.NetworkStatus=async()=>({...await normalStatus(),relayService:'Running',relay:{updated:Date.now()/1000,firewallState:state}});
  await w.refreshNetwork();
  assert(relayText.textContent.includes(text));
}
for (const [state, text] of [['failed','重新运行测试版安装包'],['conflict','同名服务或文件']]) {
  App.NetworkStatus=async()=>({...await normalStatus(),relayInstall:state});
  await w.refreshNetwork();
  assert(!d.querySelector('#relayServicePanel').hidden);
  assert(d.querySelector('#toggleRelayService').hidden);
  assert(relayText.textContent.includes(text));
}
App.NetworkStatus = normalStatus;
await w.refreshNetwork();
assert(d.querySelector('#relayServicePanel').hidden);

w.showView('diagnostics');
const diagnosisStatus=()=>d.querySelector('#diagnosisList').textContent;
assert(!d.querySelector('#retryNetworkStatus'));
const diagnosisNetworks=[
  {id:'0123456789abcdef',name:'办公网络',status:'OK',canPause:true,assignedAddresses:['192.168.43.13/24']},
  {id:'0000000000000001',name:'储存端 <img>',status:'ACCESS_DENIED',assignedAddresses:[]},
  {id:'0000000000000002',name:'等待地址',status:'OK',canPause:true,assignedAddresses:[]},
  {id:'0000000000000003',name:'已停用',status:'OK',canPause:true,paused:true,assignedAddresses:['192.168.42.4/24']},
  {id:'0000000000000004',name:'网卡损坏',status:'PORT_ERROR',canPause:false,assignedAddresses:[]},
  {id:'0000000000000005',name:'网卡尚未识别',status:'OK',canPause:false,assignedAddresses:['192.168.22.3/24']},
];
const completeDiagnosis={nodeCheck:'ok',networkCheck:'ok'};
App.NetworkStatus=async()=>({...await normalStatus(),diagnosis:completeDiagnosis,networks:diagnosisNetworks});
await w.refreshNetwork();
const diagnosisRows=()=>[...d.querySelectorAll('#diagnosisList .diagnosis-network')];
assert.deepEqual(diagnosisRows().map(row=>row.querySelector('.pill').textContent),
  ['已授权并分配 IP','等待授权','已授权，未分配 IP','已暂停','虚拟网卡异常','虚拟网卡待确认']);
assert(diagnosisRows()[1].textContent.includes('储存端 <img>'));
assert(!diagnosisRows()[1].querySelector('img'));
assert(!d.querySelector('#diagnosisAuthorize'),'network membership requires administrator, not local auth');
assert.equal(d.querySelectorAll('[data-diagnosis-resume]').length,1);
const previousSetPaused=App.SetNetworkPaused;
App.SetNetworkPaused=async(id,paused)=>{
  assert.equal(id,'0000000000000003');
  assert.equal(paused,false);
  diagnosisNetworks.find(network=>network.id===id).paused=false;
  return '';
};
click('[data-diagnosis-resume]'); await wait();
assert(!d.querySelector('[data-diagnosis-resume]'));
assert.equal(diagnosisRows()[3].querySelector('.pill').textContent,'已授权并分配 IP');
App.SetNetworkPaused=previousSetPaused;

let needsAuthorization=true;
const previousAuth=App.AuthorizeNetwork;
App.NetworkStatus=async()=>needsAuthorization
  ?{...await normalStatus(),networks:[],diagnosis:{nodeCheck:'ok',networkCheck:'permission'},error:'需要权限'}
  :{...await normalStatus(),diagnosis:completeDiagnosis};
App.AuthorizeNetwork=async()=>{needsAuthorization=false;return '';};
await w.refreshNetwork();
assert(diagnosisStatus().includes('已安装')&&diagnosisStatus().includes('运行中')&&diagnosisStatus().includes('在线'));
assert(diagnosisStatus().includes('网络列表需要本机读取权限'));
click('#diagnosisAuthorize'); await wait();
assert(!d.querySelector('#diagnosisAuthorize'));
assert(diagnosisStatus().includes('办公网络'));
App.AuthorizeNetwork=previousAuth;
App.NetworkStatus=async()=>({...await normalStatus(),diagnosis:{nodeCheck:'unreadable',networkCheck:'ok'},error:'读取节点失败'});
await w.refreshNetwork();
assert(diagnosisStatus().includes('运行中')&&diagnosisStatus().includes('节点状态待确认'));
assert(!d.querySelector('#diagnosisAuthorize'));

let stopped=true;
App.NetworkStatus=async()=>stopped
  ?{installed:true,service:'Stopped',diagnosis:{},networks:[],error:'ZeroTier 服务未运行'}
  :{...await normalStatus(),diagnosis:completeDiagnosis};
App.StartNetworkService=async()=>{stopped=false;return '';};
await w.refreshNetwork();
click('#startNetworkService'); await wait();
assert(diagnosisStatus().includes('运行中'));
assert(!d.querySelector('#startNetworkService'));
App.NetworkStatus=async()=>{throw new Error('bridge rejected status');};
await w.refreshNetwork();
assert(diagnosisStatus().includes('待重新检查')&&!diagnosisStatus().includes('已授权并分配 IP'));
assert(!d.querySelector('#diagnosisAuthorize')&&!d.querySelector('[data-diagnosis-resume]'));
App.NetworkStatus=normalStatus;
await w.refreshNetwork();

w.showView('networks');
const moonNetworks=[
  {id:'aabbccdd0244e6a9',name:'远程打印',status:'OK'},
  {id:'aabbccdd02d2e5cc',name:'测试网络锁',status:'OK'},
  {id:'aabbccdd01987427',name:'示例网络',status:'OK'},
];
const moonStates={aabbccdd02:'not_joined','aabbccdd01':'unreachable'};
App.NetworkStatus=async()=>({...await normalStatus(),networks:moonNetworks,moons:moonStates});
let finishMoonJoin;
App.JoinNetworkMoon=id=>new Promise(resolve=>{calls.push(['join-moon',id]);finishMoonJoin=resolve;});
await w.refreshNetwork();
assert.equal(d.querySelectorAll('[data-join-moon]').length,2);
assert(d.querySelector('#diagnosisList').textContent.includes('无活动连接'));
click('[data-join-moon="aabbccdd0244e6a9"]');
assert.equal(d.querySelectorAll('[data-join-moon]').length,0,'both networks sharing a Moon must wait for the same join');
assert(d.querySelector('#diagnosisList').textContent.includes('等待加入'));
assert.equal(calls.filter(x=>x[0]==='join-moon').length,1);
finishMoonJoin('');
await wait();
assert(d.querySelector('#networkList').textContent.includes('等待加入'),'orbit acknowledgement alone must not show 已加入');
moonStates.aabbccdd02='normal';
w.showView('diagnostics');
click('#runDiagnosis');
await wait();
assert(d.querySelector('#diagnosisList').textContent.includes('已加入 · 正常'));
assert(d.querySelector('#networkList').textContent.includes('已加入 · 正常'));
delete moonStates['aabbccdd01'];
await w.refreshNetwork();
assert(d.querySelector('#networkList').textContent.includes('待检查'));
assert.equal(d.querySelectorAll('[data-join-moon]').length,0,'unknown status must not look unjoined');
App.NetworkStatus=normalStatus;
await w.refreshNetwork();
w.showView('store','all','client');
const projectsManual = () => d.querySelector('.app[data-key="client"] [data-projects-manual]');
assert(projectsManual().hidden, 'manual stays hidden outside the authorized network');
App.NetworkStatus=async()=>({...await normalStatus(),projectsManual:true});
await w.refreshNetwork();
assert(!projectsManual().hidden, 'the existing card shows the manual when network authorization arrives');
App.NetworkStatus=normalStatus;
await w.refreshNetwork();
assert(projectsManual().hidden, 'the manual is hidden again after authorization is lost');

App.NetworkStatus=async()=>({installed:true,service:'Running',online:false,networks:[{id:'0011223344556677',name:'离线测试',status:'OK',assignedAddresses:[]}]});await w.refreshNetwork();assert(d.querySelector('#networkList').textContent.includes('节点离线'));assert(!d.querySelector('#networkList').textContent.includes('已连接'));
App.NetworkStatus=async()=>({installed:true,service:'Running',online:true,error:'无法读取本机状态',networks:[]});await w.refreshNetwork();assert(!d.querySelector('#authorizeNetwork').hidden);assert(!d.querySelector('#networkReadError').hidden);assert.equal(d.querySelector('#networkList td').colSpan,5);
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
w.showView('me');
let finishEntitlements;
profileHook=()=>new Promise(resolve=>{finishEntitlements=resolve;});
const refreshEntitlements=d.querySelector('#view-me [data-refresh]');
d.querySelector('#toast').hidden=true;
refreshEntitlements.click();await wait();
assert(refreshEntitlements.disabled);
assert(d.querySelector('#toast').hidden);
finishEntitlements({error:'连不上服务器，请检查网络'});await wait();
assert(!refreshEntitlements.disabled);
assert(d.querySelector('#toast').textContent.includes('会员权益刷新失败'));
assert(d.querySelector('#topMember').textContent.includes('待刷新'));
assert(d.querySelector('[data-web="/user/membership"]'));

overviewHook=async()=>({loggedIn:true,offline:true,apps:null,message:'连不上服务器，请检查网络'});
profileHook=null;
refreshEntitlements.click();await wait();
assert(d.querySelector('#toast').textContent.includes('会员权益已刷新'));
assert(d.querySelector('#topMember').textContent.includes('Ultra'));
assert(!d.querySelector('#meBox').hidden);
assert(d.querySelector('#notice').textContent.includes('连不上服务器'));
overviewHook=null;
profileHook=null;await w.refresh();let buyCalls=0;App.BuyMembership=async()=>{buyCalls++;return '';};const firstBuy=w.buyMember('ultra','month','99.00');await w.buyMember('ultra','month','99.00');assert(!d.querySelector('#confirmDlg').hidden);click('#confirmOk');await firstBuy;assert.equal(buyCalls,1,'duplicate membership clicks must not charge twice');
profileHook=async()=>null;await w.refresh();assert(!d.querySelector('#meLogin').hidden);assert(!d.querySelector('#grid').textContent.includes('储存端'),'expired session clears restricted apps');assert(!d.querySelector('#deviceGrid').textContent.includes('真实账号路由器'),'expired session clears account devices');

w.showView('mesh');await wait();
assert(!d.querySelector('#view-mesh').hidden);
assert(d.querySelector('#view-home').hidden);
assert.equal(d.querySelector('#meshNoticeTitle').textContent,'已安装独立版 XT组网助手');
assert.equal(d.querySelector('#meshNoticeDetail').textContent,'请先卸载独立版，再使用 XT盒子内置组网。');
assert(d.querySelector('#meshHost').hidden);
assert.equal(meshStartCalls,0);
assert.equal(meshPanelReads,0);

standaloneMesh=false;
failMeshPanel=true;
click('#meshRecheck'); await w.xtMountMesh();
assert.equal(d.querySelector('#meshNoticeTitle').textContent,'组网暂时无法打开');
assert(!d.querySelector('#meshRecheck').hidden);
failMeshPanel=false;
click('#meshRecheck'); await w.xtMountMesh();
assert(d.querySelector('#meshNotice').hidden);
assert(!d.querySelector('#meshHost').hidden);
assert.equal(typeof w.xtStartMesh,'function');
await w.xtRefreshMeshAccount();
const mesh=d.querySelector('#meshHost').shadowRoot;
assert(!mesh.getElementById('meshAccountOpen').hidden);
assert(!mesh.querySelector('input[type="password"], input[type="email"]'));
mesh.getElementById('meshAccountOpen').click();
assert(!d.getElementById('view-me').hidden,'sign-in opens the Box account');
meshAccount={message:'连不上服务器，请检查网络'};
w.showView('mesh');await w.xtMountMesh();
assert(!mesh.getElementById('meshAccountRetry').hidden,'offline Box login can retry');
assert(mesh.getElementById('meshAccountOpen').hidden,'network failure does not prompt for login');
assert(mesh.getElementById('steps').hidden);
meshAccount={loggedIn:true,username:'张三'};
mesh.getElementById('meshAccountRetry').click();await w.xtRefreshMesh();
assert(mesh.getElementById('meshAccountCard').hidden);
assert(!mesh.getElementById('steps').hidden);
assert.equal(mesh.getElementById('whoName').textContent,'张三');
meshOverview={...meshOverview,error:'连不上服务器，请检查网络'};
await w.xtRefreshMesh();
assert(!mesh.getElementById('meshOverviewNotice').hidden,'configuration failure stays visible');
assert(mesh.getElementById('exitPick').hidden);
assert.equal(mesh.getElementById('whoName').textContent,'张三','configuration failure keeps the shared account');
meshOverview={...meshOverview,error:''};
mesh.getElementById('meshOverviewRetry').click();await wait();
assert(mesh.getElementById('meshOverviewNotice').hidden,'configuration retry clears the notice');
assert.equal(w.eval('$("view-mesh").id'),'view-mesh','embedded script must not override box globals');
assert.equal(meshStartCalls,1);
assert.equal(meshPanelReads,2);

standaloneMesh=true;
await w.xtMountMesh();
assert(d.querySelector('#meshHost').hidden);
assert.equal(d.querySelector('#meshNoticeTitle').textContent,'已安装独立版 XT组网助手');
assert.equal(meshStartCalls,1);
assert(!d.querySelector('#view-remote'));
assert(!d.querySelector('[data-view="remote"]'));
assert(d.querySelector('[data-view="mesh"]'));
assert(!d.querySelector('#remoteSafetyForm'));
assert(!d.querySelector('#openRepairTool'));
w.showView('diagnostics');await wait();
assert(!d.querySelector('#view-diagnostics').hidden);
click('#openMesh');await wait();
assert(!d.querySelector('#view-mesh').hidden,'diagnostics opens the built-in mesh page');

assert.deepEqual(errors,[]);console.log('PASS XTBox: built-in mesh page, remote assistance removed; real network binding, public print client, hidden unpurchased servers, scoped filters, install confirmation, membership/balance/quota, network validation, stale-account responses and profile errors');
}finally{w.close();}})().catch(e=>{console.error(e);process.exit(1)});

