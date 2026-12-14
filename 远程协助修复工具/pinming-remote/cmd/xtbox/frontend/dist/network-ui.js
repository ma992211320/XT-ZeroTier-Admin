"use strict";
let localNetwork=null,networkRequest=null,networkStale=true,lastNetworkAt=0;
const joiningMoons = new Set();
let relayChanging=false;
let relayScanning=false;
let relayScanRequest=null;
let networkReadFailed=true;
let diagnosisChecking=false;
let diagnosisRepairRunning=false;
let diagnosisFeedback='';
let identityCheckPending=false;
$('toggleRelayService')?.addEventListener('click',async()=>{
  if(relayChanging||!localNetwork)return;
  const enabled=localNetwork.relayService!=='Running';
  relayChanging=true;
  $('toggleRelayService').disabled=true;
  try{
    const err=await api().SetRelayEnabled(enabled);
    toast(err||(enabled?'已启用本机中转':'已停用本机中转'));
  }catch(e){toast('中转服务操作失败，请重新读取状态');}
  finally{relayChanging=false;await refreshNetwork();}
});
const moonJoinRequested = new Map();
const moonLabels = {
  normal: '已加入 · 正常',
  unreachable: '已加入 · 无活动连接',
  joined_unknown: '已加入 · 连接待检查',
  not_joined: '未加入',
  joining: '等待加入',
  local: '本机节点',
  unknown: '待检查',
};
function networkMoonID(networkID) {
  return /^[0-9a-f]{16}$/i.test(networkID) ? networkID.slice(0,10).toLowerCase() : '';
}
function networkMoonState(id, fresh) {
  if (!fresh) return 'unknown';
  const status = localNetwork?.moons?.[id] || 'unknown';
  const requestedUntil = moonJoinRequested.get(id);
  if (status === 'not_joined') {
    if (joiningMoons.has(id) || requestedUntil > Date.now()) return 'joining';
    moonJoinRequested.delete(id);
  } else if (status !== 'unknown') {
    moonJoinRequested.delete(id);
  }
  return status;
}
function renderMoonStatus(id, fresh) {
  const status = networkMoonState(id, fresh);
  const tone = {normal:'ok', local:'off'}[status] || 'warn';
  return '<span class="pill '+tone+'">'+esc(moonLabels[status] || moonLabels.unknown)+'</span>';
}
function renderMoonCell(network, fresh) {
  const id = networkMoonID(network.id);
  if (!id) return '<td>—</td>';
  const canJoin = networkMoonState(id, fresh) === 'not_joined';
  return '<td class="moon-cell">'+renderMoonStatus(id,fresh)+'<small>'+esc(id)+'</small>'+
    (canJoin ? '<button class="sm" data-join-moon="'+esc(network.id)+'">加入 Moon</button>' : '')+'</td>';
}
const homeStartedAt=Date.now();
function projectsManualAvailable() {
  return !networkStale && Date.now() - lastNetworkAt < 45000 && localNetwork?.projectsManual === true;
}
let removalUntil=0,removalTimer=0;
function removalUnlocked(){return Date.now()<removalUntil;}
function lockRemoval(){removalUntil=0;clearTimeout(removalTimer);const button=$("unlockNetworkRemoval");button.textContent="🔒 解锁移除";if(api().LockNetworkRemoval)Promise.resolve(api().LockNetworkRemoval()).catch(()=>{});if(localNetwork)renderNetwork();}
function stamp(value){return value?new Date(value).toLocaleTimeString('zh-CN',{hour12:false}):'从未读取';}
function refreshNetwork() {
  if (!networkRequest) {
    networkRequest = readNetworkStatus().finally(()=>{
      networkRequest=null;
      window.dispatchEvent(new Event('xt:network-change'));
    });
  }
  return networkRequest;
}

function scanRelayAndRefresh() {
  if (relayScanRequest) return relayScanRequest;
  relayScanning=true;
  if (localNetwork) renderNetwork();
  relayScanRequest=runRelayScan().finally(()=>{
    relayScanning=false;
    relayScanRequest=null;
    if (localNetwork) renderNetwork();
  });
  return relayScanRequest;
}
async function runRelayScan() {
  let warning='';
  try {
    warning=await api().RefreshRelayStatus();
  } catch {
    warning='无法请求中转服务扫描，请稍后再试';
  }
  // A passive read already in flight can contain the pre-scan snapshot.
  await networkRequest;
  await refreshNetwork();
  return warning || '';
}

const serverHandoffLabels = new Map([
  ['wait_fresh_syn_timeout','等待应用重传 SYN 超时'],
  ['listener_synack_timeout','已注入 SYN，等待本机监听器回复 SYN-ACK 超时'],
  ['listener_accept_timeout','已收到监听器的 SYN-ACK，等待本机接受连接超时'],
  ['listener_accepted','本机监听器已接受连接'],
  ['gateway_failed','连接服务器网关失败'],
  ['listener_open_failed','本机监听或握手捕获初始化失败'],
  ['packet_inject_failed','注入握手包失败'],
  ['capture_failed','捕获握手包失败'],
  ['listener_accept_failed','本机监听器接受连接失败'],
  ['owner_changed','未能再次确认原应用的待连接套接字'],
]);
const relayLocalIssues = new Map([
  ['service_unavailable','本机 ZeroTier 服务未运行或尚未就绪'],
  ['config_unavailable','暂时无法打开本机 ZeroTier 数据目录'],
  ['token_unavailable','本机 ZeroTier 接口凭据暂不可读'],
  ['port_unavailable','本机 ZeroTier 接口端口文件不可读，默认端口也未响应'],
  ['endpoint_unverified','暂时无法核验本机 ZeroTier 接口所属进程'],
  ['api_unavailable','暂时无法读取本机 ZeroTier 接口'],
  ['adapter_unavailable','暂时无法读取本机 ZeroTier 虚拟网卡'],
  ['invalid_response','本机 ZeroTier 接口返回了无效数据'],
  ['no_eligible_network','等待已授权并分配 IPv4 的 ZeroTier 网络'],
]);
async function readNetworkStatus(){
  try {
    const snapshot=await api().NetworkStatus();
    if (!snapshot || typeof snapshot.installed!=='boolean') throw new Error();
    localNetwork=snapshot;
    lastNetworkAt=Date.now();
    networkReadFailed=false;
    networkStale=!!(snapshot.error&&snapshot.installed&&snapshot.service==='Running');
    renderNetwork();
  } catch {
    networkReadFailed=true;
    networkStale=true;
    if (localNetwork) renderNetwork();
    else renderDiagnosis();
    $('networkSummary').textContent='状态已过期 · 最近读取 '+stamp(lastNetworkAt);
    $('networkReadError').hidden=false;
    $('networkReadError').textContent='读取本机网络失败，最近成功读取 '+stamp(lastNetworkAt)+'，请重试。';
    $('networkServiceStatus').textContent='状态已过期';
  }
}
function renderNetwork(){const n=localNetwork;if(!n)return;const nets=n.networks||[],fresh=!networkStale&&Date.now()-lastNetworkAt<45000,online=fresh&&n.online,connected=nets.filter(x=>x.status==='OK'&&!x.paused);const elapsed=Math.max(0,Math.floor((Date.now()-homeStartedAt)/1000));const uptime=[Math.floor(elapsed/3600),Math.floor(elapsed/60)%60,elapsed%60].map(v=>String(v).padStart(2,'0')).join(':');$("networkSummary").textContent=n.error||(online?'● 已连接 '+connected.length+' 个网络  |  本次运行 '+uptime:'ZeroTier 离线，等待连接');$('homeServiceStatus').textContent=n.service==='Running'?'● ZeroTier 服务运行中':n.installed?'ZeroTier 服务未运行':'ZeroTier 未安装';$('homeEngineStatus').textContent=online?'● 网络引擎就绪 · 本地优先':'网络引擎等待连接';
$('homeNetworks').innerHTML=nets.slice(0,2).map(x=>'<button class="home-network-card" data-goto="networks"><span class="home-network-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><rect x="9" y="3" width="6" height="5" rx="1"/><rect x="3" y="16" width="6" height="5" rx="1"/><rect x="15" y="16" width="6" height="5" rx="1"/><path d="M12 8v4M6 16v-4h12v4"/></svg></span><span class="home-network-info"><strong>'+esc(x.name||x.id)+'</strong><small>'+esc(x.paused?'已暂停分配的虚拟网卡':(x.assignedAddresses||[]).join(' / ')||'等待分配 IP')+'</small></span><span class="pill '+(x.status==='OK'&&!x.paused&&online?'ok':'warn')+'">'+esc(!fresh?'状态已过期':x.paused?'已暂停':x.status==='OK'?(online?'已连接':'节点离线'):x.status==='ACCESS_DENIED'?'等待授权':x.status)+'</span></button>').join('')||'<p class="muted">'+esc(n.error||'尚未加入网络，请到网络管理添加。')+'</p>';$("nodeAddress").textContent=n.address||'—';$("nodeIP").textContent=connected.flatMap(x=>x.assignedAddresses||[]).join(' / ')||'未分配';renderDevices();$("authorizeNetwork").hidden=!(n.installed&&n.service==='Running'&&n.error);
$('networkServiceStatus').textContent=$('homeServiceStatus').textContent;
$('networkServiceBadge').textContent=!n.installed?'未安装':n.service==='Running'?'运行中':'未运行';$('networkServiceBadge').className='pill '+(n.service==='Running'?'ok':'warn');
$('networkServiceInfo').textContent='节点 ID '+(n.address||'未读取')+' · 版本 '+(n.version||'未读取');$('networkReadError').hidden=!n.error;$('networkReadError').textContent=n.error||'';
const statusText=x=>!fresh?'状态已过期':!fresh?'状态已过期':x.paused?'已暂停':x.status==='OK'?(online?'已连接':'节点离线'):({ACCESS_DENIED:'等待授权',REQUESTING_CONFIGURATION:'获取网络配置中',NOT_FOUND:'网络不存在',PORT_ERROR:'虚拟网卡异常',CLIENT_TOO_OLD:'客户端版本过旧'}[x.status]||x.status||'未知状态');
$('networkList').innerHTML=nets.map(x=>'<tr><td><strong>'+esc(x.name||'未命名网络')+'</strong><small>'+esc(x.id)+'</small></td>'+renderMoonCell(x,fresh)+'<td class="network-ip">'+esc(x.paused?'已暂停分配的虚拟网卡':(x.assignedAddresses||[]).join(' / ')||'等待分配 IP')+'</td><td><span class="pill '+(x.status==='OK'&&!x.paused&&online?'ok':'warn')+'">'+esc(statusText(x))+'</span></td><td><div class="network-row-actions"><button class="sm" data-pause-network="'+esc(x.id)+'" data-paused="'+String(!!x.paused)+'"'+(!x.canPause||!fresh?' disabled':'')+' title="'+(!x.canPause?'未识别对应虚拟网卡，请刷新状态或授权读取':'保留网络配置，仅暂停或恢复此虚拟网卡')+'">'+(x.paused?'恢复连接':'暂停连接')+'</button><button class="sm danger-text" data-leave-network="'+esc(x.id)+'"'+(!removalUnlocked()?' disabled':'')+'>退出并移除</button></div></td></tr>').join('')||'<tr><td colspan="5" class="network-table-empty">'+esc(n.error||'尚未加入网络，点击右上角加入网络。')+'</td></tr>';
if(!fresh){$('networkSummary').textContent='状态已过期 · 最近读取 '+stamp(lastNetworkAt);$('homeServiceStatus').textContent='状态已过期';$('networkServiceStatus').textContent='状态已过期';$('networkServiceBadge').textContent='状态已过期';$('networkServiceBadge').className='pill warn';$('homeEngineStatus').textContent='网络状态待刷新';}
const refreshButton=document.querySelector('[data-network-refresh]');
refreshButton.disabled=relayScanning;
refreshButton.textContent=relayScanning?'正在刷新…':'刷新状态';
if (relayScanning) refreshButton.setAttribute('aria-busy','true');
else refreshButton.removeAttribute('aria-busy');
renderLeftNetworks(n);
const repairIdentity=$('repairRelayIdentity');
if(repairIdentity) repairIdentity.hidden=!relayIdentityNeedsCheck(n);
const relayStatus=$('relayServiceStatus');
if(relayStatus){
  $('relayServicePanel').hidden=!n.relayService&&!n.relayInstall;
  $('toggleRelayService').hidden=!!n.relayInstall;
  $('toggleRelayService').textContent=n.relayService==='Running'?'停用本机中转':'启用本机中转';
  $('toggleRelayService').disabled=relayChanging || !['Running','Stopped'].includes(n.relayService);
  const r=n.relay;
  const freshRelay=r && Date.now()/1000-r.updated<=45;
  if(relayScanning && n.relayService==='Running') relayStatus.textContent='正在重新扫描本机 ZeroTier 网络…';
  else if(n.relayInstall==='failed') relayStatus.textContent='本机自动中转未安装。盒子和 ZeroTier 可照常使用，重新运行测试版安装包可重试。';
  else if(n.relayInstall==='conflict') relayStatus.textContent='检测到同名服务或文件，本机暂未安装自动中转。请联系管理员查看安装日志。';
  else if(n.relayService==='Stopped') relayStatus.textContent='自动中转服务已停止';
  else if(n.relayService!=='Running') relayStatus.textContent='服务状态正在切换';
  else if(!freshRelay) relayStatus.textContent='自动中转服务正在运行，等待状态更新';
  else if(r.firewallState==='unavailable') relayStatus.textContent='中转防火墙规则暂不可用，盒子会自动重试。';
  else if(r.firewallState==='waiting_adapter') relayStatus.textContent='等待 ZeroTier 网卡，盒子会自动重试。';
  else {
    const details=['已认证 '+r.networks+' 个网络','试用路径 '+r.trials+' 条','业务已验证 '+r.verified+' 条','待上报 '+r.queued+' 条'];
    const engineLabels={no_peers:'等待其他成员',directory_unavailable:'成员目录暂不可用',identity_unavailable:'本机 ZeroTier 身份校验未完成',identity_directory_unavailable:'ZeroTier 身份目录无法打开',identity_file_unavailable:'ZeroTier 身份文件无法读取',identity_permissions_unverified:'ZeroTier 身份目录或文件权限校验失败',identity_key_mismatch:'ZeroTier 身份与当前节点不匹配或格式异常',driver_unavailable:'中转驱动暂不可用',engine_unavailable:'中转引擎暂不可用'};
    const setupLabels=new Map([
      ['capture_filter','成员中转捕获过滤器无效'],
      ['udp_socket','成员中转 UDP 套接字初始化失败'],
      ['udp_receive_buffer','成员中转 UDP 接收缓冲区设置失败'],
      ['udp_send_buffer','成员中转 UDP 发送缓冲区设置失败'],
      ['driver_load','WinDivert 驱动组件校验或加载失败'],
      ['driver_open','WinDivert 无法打开捕获句柄'],
      ['driver_queue','WinDivert 捕获队列设置失败'],
    ]);
    const setupDetails=[];
    if(Array.isArray(r.memberSetupIssues)) {
      for(const issue of r.memberSetupIssues.slice(0,64)) {
        const label=setupLabels.get(issue?.stage);
        if(!label || setupDetails.length>=(r.engines?.driver_unavailable || 0)) continue;
        let adapter='';
        if(Number.isInteger(issue.interfaceIndex) && issue.interfaceIndex>0) {
          const matches=fresh ? nets.filter(net=>net.interfaceIndex===issue.interfaceIndex) : [];
          const name=matches.length===1 && typeof matches[0].name==='string' ? matches[0].name.trim() : '';
          adapter=name ? name+'（网卡 '+issue.interfaceIndex+'）：' : '网卡 '+issue.interfaceIndex+'：';
        }
        const code=Number.isInteger(issue.windowsCode) && issue.windowsCode>0 && issue.windowsCode<=4294967295 ? '（Windows 错误 '+issue.windowsCode+'）' : '';
        setupDetails.push(adapter+label+code);
      }
    }
    for(const [key,label] of Object.entries(engineLabels)){
      const count=(r.engines?.[key] || 0)-(key==='driver_unavailable' ? setupDetails.length : 0);
      if(count>0) details.push(label+'（'+count+' 个网络）');
    }
    details.push(...setupDetails);
    if(r.lastAt){
      const events={direct_failed:'直连失效',relay_selected:'已选中转路径',relay_failed:'中转路径失效',direct_restored:'已恢复直连',capacity_limited:'已达到中转上限',route_unavailable:'暂无可用路径',candidate_tried:'正在尝试候选',probe_failed:'业务探测失败',business_restored:'业务已实测恢复'};
      const reasons={timeout:'超时',unreachable:'无法到达',offline:'离线',busy:'繁忙',rate_limit:'已限速',auth:'授权失败',expired:'已到期',route_conflict:'路由冲突',io:'收发失败'};
      if(events[r.lastKind]) details.push(new Date(r.lastAt*1000).toLocaleTimeString()+' '+events[r.lastKind]+(reasons[r.lastReason]?'（'+reasons[r.lastReason]+'）':''));
    }
    relayStatus.textContent=details.join(' · ');
  }
  if(!relayScanning && n.relayService==='Running' && freshRelay && !n.relayInstall){
    const issue=relayLocalIssues.get(r.localIssue) || (r.localUnavailable?'本机 ZeroTier 状态暂不可读':'');
    if(issue) relayStatus.textContent+=' · '+issue;
    const handoff=r.serverHandoff;
    const label=serverHandoffLabels.get(handoff?.result);
    if(label && Number.isInteger(handoff.interfaceIndex) && handoff.interfaceIndex>0 &&
       Number.isSafeInteger(handoff.at) && handoff.at>0 && handoff.at<=8640000000000) {
      const when=new Date(handoff.at*1000).toLocaleString('zh-CN',{hour12:false});
      relayStatus.textContent+=' · 最近一次服务器 TCP 接管（'+when+'，网卡 '+handoff.interfaceIndex+'）：'+label;
    }
  }
}
renderDiagnosis();
}

function diagnosisSnapshotFresh() {
  return !networkReadFailed && Date.now()-lastNetworkAt<45000;
}
function relayIdentityNeedsCheck(n) {
  const r=n?.relay;
  if (!r) return false;
  return diagnosisSnapshotFresh() && n.relayService==='Running' && !n.relayInstall &&
    Date.now()/1000-r.updated<=45 &&
    (r.engines?.identity_permissions_unverified || r.engines?.identity_unavailable);
}
function diagnosisPill(text,tone='warn') {
  return '<span class="pill '+tone+'">'+esc(text)+'</span>';
}
function diagnosisNetworkState(network, nodeCheck, online) {
  if (network.paused) return ['已暂停','恢复此网络的虚拟网卡后再试。'];
  switch (network.status) {
    case 'ACCESS_DENIED': return ['等待授权','请让网络管理员授权此设备。'];
    case 'REQUESTING_CONFIGURATION': return ['正在获取配置','稍后重新检查。'];
    case 'NOT_FOUND': return ['网络不存在','请向网络管理员核对网络 ID。'];
    case 'PORT_ERROR': return ['虚拟网卡异常','请检查 Windows 中的 ZeroTier 虚拟网卡。'];
    case 'CLIENT_TOO_OLD': return ['ZeroTier 版本过旧','请在通用工具更新 ZeroTier。'];
    case 'OK':
      if (!network.assignedAddresses?.length) return ['已授权，未分配 IP','请让网络管理员检查 IP 分配。'];
      if (network.canPause===false) return ['虚拟网卡待确认','未能识别此网络的虚拟网卡。'];
      if (nodeCheck!=='ok') return ['节点状态待确认','已分配 IP，尚无法确认节点在线。'];
      if (!online) return ['节点离线','请检查这台电脑的网络连接后重试。'];
      return ['已授权并分配 IP','','ok'];
    default: return ['状态待确认',network.status || 'ZeroTier 未返回此网络的状态。'];
  }
}
function renderDiagnosis() {
  const n=localNetwork;
  const busy=diagnosisChecking||diagnosisRepairRunning||relayScanning;
  const button=$('runDiagnosis');
  button.disabled=busy;
  button.textContent=diagnosisChecking?'正在检查…':'重新检查';
  button.setAttribute('aria-busy',String(diagnosisChecking));
  const feedback=$('diagnosisFeedback');
  feedback.hidden=!diagnosisFeedback;
  feedback.textContent=diagnosisFeedback;
  if (!n) {
    if (networkReadFailed) $('diagnosisList').innerHTML='<p class="muted">无法读取本机状态，请重新检查。</p>';
    return;
  }
  const fresh=diagnosisSnapshotFresh();
  const localReady=fresh&&n.installed&&n.service==='Running';
  const nodeCheck=localReady?(n.diagnosis?.nodeCheck || (n.error?'unreadable':'ok')):'';
  const networkCheck=localReady?(n.diagnosis?.networkCheck || (n.error?'unreadable':'ok')):'';
  const readLabel=check=>check==='permission'?'需要本机读取权限':check?'读取失败':'待检查';
  const disabled=busy?' disabled':'';
  const install='<button class="sm" data-goto="store" data-scope="common">打开通用工具</button>';
  const retryAuth=nodeCheck==='permission'||networkCheck==='permission';
  const serviceError=n.diagnosis?.serviceError;
  const serviceLabel=localReady?'运行中':serviceError==='missing'?'服务缺失':
    serviceError?'读取失败':n.service==='Stopped'?'已停止':n.service==='Paused'?'已暂停':
    n.service?.endsWith('Pending')?'状态切换中':'待检查';
  const serviceAction=fresh&&n.installed&&(n.service==='Stopped'
    ?'<button class="sm" id="startNetworkService"'+disabled+'>启动 ZeroTier 服务</button>'
    :serviceError==='missing'?install:'');
  const checks=[
    ['ZeroTier',n.installed?'已安装':'未安装',n.installed?'ok':'warn',fresh&&!n.installed?install:''],
    ['ZeroTier 服务',serviceLabel,localReady?'ok':'warn',serviceAction],
    ['节点',nodeCheck==='ok'?(n.online?'在线':'离线'):readLabel(nodeCheck),nodeCheck==='ok'&&n.online?'ok':'warn',
      retryAuth?'<button class="sm" id="diagnosisAuthorize"'+disabled+'>授权读取本机状态</button>':''],
  ];
  const rows=checks.map(([title,label,tone,action])=>'<div class="diagnosis-check"><span>'+title+
    '</span><div class="diagnosis-actions">'+(fresh?diagnosisPill(label,tone):diagnosisPill('待重新检查'))+(action||'')+'</div></div>').join('');
  const networks=networkCheck==='ok'?(n.networks||[]):[];
  const networkRows=networks.map(network=>{
    const [status,help,tone]=diagnosisNetworkState(network,nodeCheck,n.online);
    const canResume=network.paused&&network.canPause&&/^[a-f0-9]{16}$/i.test(network.id);
    const action=canResume?'<button class="sm" data-diagnosis-resume="'+esc(network.id)+'"'+disabled+'>恢复此网络</button>'
      :network.status==='CLIENT_TOO_OLD'?install:'';
    const moonID=networkMoonID(network.id);
    const addresses=network.assignedAddresses?.join(' / ');
    return '<article class="diagnosis-network"><div class="diagnosis-network-head"><h3>'+esc(network.name||network.id)+
      '</h3>'+diagnosisPill(status,tone)+'</div><p class="muted small diagnosis-network-meta">'+esc(network.id)+
      (addresses?'<span>'+esc(addresses)+'</span>':'')+
      (moonID?'<span>Moon '+renderMoonStatus(moonID,true)+'</span>':'')+'</p>'+
      (help?'<p class="muted small">'+esc(help)+'</p>':'')+
      (action?'<div class="diagnosis-actions">'+action+'</div>':'')+'</article>';
  }).join('');
  const networkEmpty=!fresh?'本机状态待重新检查。':networkCheck==='ok'?'尚未加入网络。':
    networkCheck==='permission'?'网络列表需要本机读取权限。':networkCheck?'无法读取网络列表。':'等待 ZeroTier 服务就绪。';
  $('diagnosisList').innerHTML='<section class="panel"><h2>本机检查</h2>'+rows+
    '</section><section class="panel"><h2>已加入的网络</h2>'+
    (networkRows||'<p class="muted small">'+networkEmpty+'</p>')+'</section>';
  $('diagnosisRelay').hidden=!(n.relayService||n.relayInstall);
  $('diagnosisRelayStatus').textContent=fresh?$('relayServiceStatus').textContent:'中转状态待重新检查。';
  const identity=$('diagnosisIdentity');
  identity.hidden=!relayIdentityNeedsCheck(n);
  identity.disabled=busy;
}

async function checkDiagnosis() {
  await networkRequest;
  await refreshNetwork();
  if (!networkReadFailed&&localNetwork.relayService==='Running'&&!localNetwork.relayInstall) {
    return await scanRelayAndRefresh();
  }
  return networkReadFailed?'未能读取本机状态，请重试。':'';
}
async function runDiagnosis() {
  if (diagnosisChecking||diagnosisRepairRunning||relayScanning) return;
  diagnosisChecking=true;
  identityCheckPending=false;
  diagnosisFeedback='';
  renderDiagnosis();
  try {
    diagnosisFeedback=await checkDiagnosis();
  } catch {
    diagnosisFeedback='本次检查未完成，请重试。';
  } finally {
    diagnosisChecking=false;
    renderDiagnosis();
  }
}
async function repairDiagnosis(action, message, opensHelper=false) {
  if (diagnosisChecking||diagnosisRepairRunning||relayScanning||!diagnosisSnapshotFresh()) return;
  diagnosisRepairRunning=true;
  diagnosisFeedback='';
  renderDiagnosis();
  try {
    const error=await action();
    if (opensHelper && !error) {
      identityCheckPending=true;
      diagnosisFeedback='身份权限工具已打开，完成后返回此页复查。';
    } else {
      const warning=await checkDiagnosis();
      diagnosisFeedback=[error||message,warning].filter(Boolean).join(' · ');
    }
  } catch {
    diagnosisFeedback='操作未完成，请重新检查。';
  } finally {
    diagnosisRepairRunning=false;
    renderDiagnosis();
  }
}
$('runDiagnosis').addEventListener('click',runDiagnosis);
$('diagnosisIdentity').addEventListener('click',()=>{
  if (relayIdentityNeedsCheck(localNetwork)) repairDiagnosis(()=>api().OpenIdentityRepair(),'',true);
});
window.addEventListener('focus',()=>{
  if (identityCheckPending && view==='diagnostics' && !document.hidden && !diagnosisRepairRunning) {
    identityCheckPending=false;
    runDiagnosis();
  }
});
$('diagnosisList').addEventListener('click',event=>{
  const button=event.target.closest('button');
  if (!button||button.disabled) return;
  if (button.id==='startNetworkService'&&localNetwork?.service==='Stopped') {
    repairDiagnosis(()=>api().StartNetworkService(),'已重新检查服务状态。');
  }
  const diagnosis=localNetwork?.diagnosis;
  if (button.id==='diagnosisAuthorize'&&(diagnosis?.nodeCheck==='permission'||diagnosis?.networkCheck==='permission')) {
    repairDiagnosis(()=>api().AuthorizeNetwork(),'已重新读取 ZeroTier 状态。');
  }
  if (button.dataset.diagnosisResume) {
    const id=button.dataset.diagnosisResume;
    const network=localNetwork?.networks?.find(item=>item.id===id);
    if (network?.canPause&&network.paused) {
      repairDiagnosis(()=>api().SetNetworkPaused(id,false),'已重新检查此网络的连接状态。');
    }
  }
});

document.addEventListener('click',async event=>{
  const button=event.target.closest('[data-join-moon]');
  if (!button) return;
  const networkID=button.dataset.joinMoon;
  const id=networkMoonID(networkID);
  const fresh=!networkStale&&Date.now()-lastNetworkAt<45000;
  if (!id || networkMoonState(id,fresh)!=='not_joined') return;
  joiningMoons.add(id);
  renderNetwork();
  try {
    const error=await api().JoinNetworkMoon(networkID);
    if (error) {
      toast(error);
      return;
    }
    moonJoinRequested.set(id,Date.now()+45000);
    toast('加入 Moon 请求已提交，等待 ZeroTier 确认');
    await networkRequest;
    await refreshNetwork();
  } catch {
    toast('加入 Moon 失败，请刷新后重试');
  } finally {
    joiningMoons.delete(id);
    renderNetwork();
  }
});
document.addEventListener('click',async ev=>{const b=ev.target.closest('button');if(!b)return;if(b.hasAttribute('data-network-refresh')){const warning=await scanRelayAndRefresh();if(warning)toast(warning);return;}if(b.id==='openMesh'){showView('mesh');return;}if(b.id==='authorizeNetwork'){b.disabled=true;try{const err=await api().AuthorizeNetwork();if(err)toast(err);else await refreshNetwork();}catch(e){toast(String(e));}finally{b.disabled=false;}return;}let id=b.dataset.leaveNetwork,action='leave';if(b.dataset.rejoinNetwork){id=b.dataset.rejoinNetwork;action='join';}else if(b.id==='joinNetwork'){action='join';id=await networkIdDialog();if(!id)return;}else if(!id)return;if(!/^[0-9a-f]{16}$/i.test(id)){toast('请输入 16 位十六进制网络 ID');return;}if(action==='leave'&&!removalUnlocked()){toast('请先点击“解锁移除”');return;}if(action==='leave'&&!(await confirmBox('退出并移除网络？','退出 '+id+' 后，本机将无法通过此网络访问远程设备。网络会保留在下方“已退出的网络”，可点击“重新加入”；重新加入仍可能需要管理员授权。','退出并移除','取消')))return;b.disabled=true;try{const err=await api().ChangeNetwork(id,action);toast(err||(action==='join'?'加入请求已提交，等待网络授权':'已退出网络'));await refreshNetwork();}catch(e){toast(String(e));}finally{if(action==='leave')lockRemoval();b.disabled=false;}});
function networkIdDialog(){return new Promise(resolve=>{const mask=document.createElement('div');mask.className='mask';mask.innerHTML='<div class="dlg" role="dialog" aria-modal="true" aria-labelledby="joinTitle"><h2 id="joinTitle">加入 ZeroTier 网络</h2><p class="muted">输入网络 ID，加入后仍需管理员授权。</p><input aria-label="网络 ID" maxlength="16" placeholder="16 位网络 ID"><p class="err" role="alert"></p><div class="row"><button class="primary">加入网络</button><button>取消</button></div></div>';document.body.appendChild(mask);const input=mask.querySelector('input'),buttons=mask.querySelectorAll('button');input.focus();buttons[0].onclick=()=>{const value=input.value.trim();if(!/^[0-9a-f]{16}$/i.test(value)){mask.querySelector('.err').textContent='请输入有效的 16 位十六进制网络 ID';return;}mask.remove();resolve(value.toLowerCase());};buttons[1].onclick=()=>{mask.remove();resolve('');};mask.addEventListener('keydown',e=>{if(e.key==='Escape')buttons[1].click();});});}
$("sceneAnimation").checked=localStorage.getItem('xtbox-animation')!=='off';$("sceneAnimation").onchange=()=>localStorage.setItem('xtbox-animation',$("sceneAnimation").checked?'on':'off');
refreshNetwork();setInterval(()=>{if(!document.hidden&&!Object.keys(running).length)refreshNetwork();},20000);

function renderDevices(){
 const n=localNetwork,remote=profile&&profile.devices,items=[];
 if(n)items.push({key:'local',kind:'local',name:n.host||'本机',description:'当前电脑 · Windows',status:networkStale?'状态已过期':n.online?'节点在线':n.error?'待检查':'节点离线',online:networkStale?null:!!n.online,ips:(n.networks||[]).filter(x=>!x.paused).flatMap(x=>x.assignedAddresses||[]),connection:'ZeroTier',address:n.address});
 if(state.loggedIn&&remote&&Array.isArray(remote.items)){const stale=!!profileReadError||Date.now()-profileUpdatedAt>60000;items.push(...remote.items.filter(x=>$('showDisabledDevices').checked||!x.disabled).map(x=>stale&&x.online!==null?{...x,online:null,status:'状态已过期'}:x));}
 const shapes={local:'<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M12 17v4M8 21h8"/>',storage:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 10h18M7 7h1M7 15h1M12 15h5"/>',router:'<rect x="3" y="11" width="18" height="9" rx="2"/><path d="M6 11V4M18 11V4M7 16h1M12 16h1"/>',printer:'<path d="M6 8V3h12v5M6 17H3V8h18v9h-3M6 14h12v7H6z"/>'};
 $('deviceGrid').innerHTML=items.map(x=>'<article class="device-card"><div class="device-card-head"><span class="device-icon"><svg viewBox="0 0 24 24" aria-hidden="true">'+(shapes[x.kind]||shapes.local)+'</svg></span><div><h2>'+esc(x.name)+'</h2><p>'+esc(x.description||'')+'</p></div><span class="pill '+(x.online===true?'ok':x.online===false?'warn':'')+'">'+esc(x.status||'状态未知')+'</span></div><div class="device-card-meta"><div><span>虚拟 IP</span><strong>'+esc((x.ips||[]).join(' / ')||'未上报')+'</strong></div><div><span>连接方式</span><strong>'+esc(x.connection||'未上报')+'</strong></div></div>'+(x.last_seen_at?'<p class="device-last-seen">最近上报 '+esc(x.last_seen_at)+'</p>':'')+'</article>').join('')||'<p class="muted">正在读取设备…</p>';
 let message=profileReadError?'设备数据已过期 · 最近读取 '+stamp(profileUpdatedAt)+'；'+profileReadError:!state.loggedIn?'登录后可查看账号下已绑定的设备。':profile&&profile.error?'账号设备读取失败，请刷新重试。':!remote?'账号设备信息暂未获取，请刷新重试。':(remote.unavailable||[]).length?'部分设备来源暂不可用：'+remote.unavailable.join('、'):remote.items&&remote.items.filter(x=>$('showDisabledDevices').checked||!x.disabled).length===0?'暂无其他启用的设备。':'';
 $('deviceNotice').hidden=!message;$('deviceNotice').textContent=message;
}
$('refreshDevices').addEventListener('click',async()=>{const b=$('refreshDevices');b.disabled=true;try{await Promise.all([refresh(),refreshNetwork()]);renderDevices();}finally{b.disabled=false;}});

$('showDisabledDevices').addEventListener('change',renderDevices);
let deviceRefreshBusy=false;
async function refreshAccountDevices(){if(deviceRefreshBusy||!state.loggedIn)return;deviceRefreshBusy=true;const generation=refreshGeneration,email=state.email;try{const result=await api().Profile();if(generation!==refreshGeneration||email!==state.email||!state.loggedIn)return;if(!result){profile=null;profileReadError='登录状态已失效';state.loggedIn=false;state.apps=[];render();return;}if(result.error){profileReadError=result.error;}else{profile=result;profileReadError='';profileUpdatedAt=Date.now();}renderSide();renderMe();renderDevices();}catch(e){if(generation===refreshGeneration&&email===state.email){profileReadError='刷新失败，请重试';renderDevices();}}finally{deviceRefreshBusy=false;}}
setInterval(()=>{
  if(view==='devices'&&!document.hidden&&!Object.keys(running).length) refreshAccountDevices();
  if(localNetwork&&Date.now()-lastNetworkAt>=45000) {
    if (!networkStale) {
      networkStale=true;
      renderNetwork();
      window.dispatchEvent(new Event('xt:network-change'));
    } else if (view==='diagnostics') {
      renderDiagnosis();
    }
  }
},15000);
window.addEventListener('xt:view-change',()=>{
  if(view==='devices'&&!document.hidden){
    renderDevices();
    if(Date.now()-profileUpdatedAt>15000) refreshAccountDevices();
  }
  if(view==='diagnostics'){
    renderDiagnosis();
    if(!diagnosisSnapshotFresh()) refreshNetwork();
  }
});

function renderLeftNetworks(n){const joined=new Set((n.networks||[]).map(x=>x.id.toLowerCase()));const records=(n.leftNetworks||[]).filter(x=>/^[a-f0-9]{16}$/i.test(x.id)&&!joined.has(x.id.toLowerCase()));$('leftNetworksSection').hidden=!records.length;$('leftNetworksList').innerHTML=records.map(x=>'<article class="left-network-card"><div><strong>'+esc(x.name||'未命名网络')+'</strong><small>'+esc(x.id)+'</small></div><span class="pill off">'+(n.error||networkStale?'本机记录 · 待确认':'已退出')+'</span><button class="sm" data-rejoin-network="'+esc(x.id)+'">重新加入</button></article>').join('');}

$('unlockNetworkRemoval').addEventListener('click',async()=>{const b=$('unlockNetworkRemoval');if(b.disabled)return;if(removalUnlocked()){lockRemoval();return;}b.disabled=true;if(!(await confirmBox('解锁移除操作？','日常请使用暂停/恢复连接。解锁后 60 秒内可移除一个网络，移除前仍需再次确认。','解锁 60 秒','取消'))){b.disabled=false;return;}try{const err=await api().UnlockNetworkRemoval();if(err){toast(err);return;}if(view!=='networks'){lockRemoval();return;}removalUntil=Date.now()+60000;b.textContent='已解锁 · 点击锁定';removalTimer=setTimeout(lockRemoval,60000);if(localNetwork)renderNetwork();}catch(e){toast('解锁失败，请重试');}finally{b.disabled=false;}});
window.addEventListener('xt:view-change',()=>{if(view!=='networks'&&removalUntil)lockRemoval();});
document.addEventListener('click',async e=>{const b=e.target.closest('[data-pause-network]');if(!b||b.disabled)return;const id=b.dataset.pauseNetwork;if(!/^[a-f0-9]{16}$/i.test(id))return;const paused=b.dataset.paused==='true';b.disabled=true;try{const err=await api().SetNetworkPaused(id,!paused);toast(err||(paused?'已恢复该网络连接':'已暂停该网络连接，配置已保留'));await refreshNetwork();}catch(e){toast('网络操作失败，请刷新后重试');}finally{b.disabled=false;}});

$('repairRelayIdentity')?.addEventListener('click', async () => {
  try {
    const error = await api().OpenIdentityRepair();
    if (error) toast(error);
  } catch {
    toast('身份权限工具打开失败');
  }
});
