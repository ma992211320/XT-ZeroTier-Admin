'use strict';
(()=>{
 let remote=null,busy=false,reading=false,visiblePassword=false,favorites=false,history=[],revision=0; 
 let hostedAvailable=false;
 let revealRequest=0, revealed='';
 function hidePassword(){revealRequest++;revealed='';visiblePassword=false;}
 const panel=$('view-remote');
 function render(){
  const running=!!remote?.running,ready=!!remote?.ready;
  $('remoteServiceBadge').textContent=busy?'正在处理…':running?({online:'公网注册在线',offline:'公网注册离线',unknown:'公网状态待确认'}[remote.registration]||'公网状态待确认'):ready?'后台协助已停止':'尚未启用远程协助';
  $('remoteMessage').textContent=remote?.message||'点击启用，由盒子自动准备远程组件。';
  $('remoteID').textContent=remote?.id||'—';
  $('remotePassword').textContent=remote?.hasPassword?(visiblePassword?revealed:'••••••••'):'未设置';
  $('remoteShowPassword').textContent=visiblePassword?'隐藏':'显示';
  $('remoteShowPassword').hidden=hostedAvailable;
  $('remoteResetPassword').textContent=hostedAvailable?'设置安全密码':'更换密码';
  if(hostedAvailable)$('remotePassword').textContent='在设置 → 安全中管理';
  $('remoteEnable').hidden=ready&&running&&remote.background;
  $('remoteEnable').textContent=ready?'启用后台协助':'启用远程协助';
  $('remoteDisable').hidden=!running&&!remote?.background;
  ['remoteEnable','remoteDisable'].forEach(id=>$(id).disabled=busy||!remote&&reading);
  $('remoteRefresh').disabled=busy||reading;
  $('remoteDiagnostics').disabled=busy;
  ['remoteConnect','remoteFile','remoteInvite','remoteResetPassword'].forEach(id=>$(id).disabled=busy||!ready||!running||!remote?.id);
  if(hostedAvailable){
   $('remoteConnect').disabled=busy||!$('hostedRemoteSession').hidden;
   $('remoteFile').disabled=$('remoteConnect').disabled;
   $('remoteResetPassword').disabled=busy;
  }
  $('remoteShowPassword').disabled=busy||!remote?.hasPassword;
  renderHistory();
 }
 function renderHistory(){
  const rows=history.filter(p=>!favorites||p.favorite),container=$('remoteHistory');container.replaceChildren();
  if(!rows.length){const p=document.createElement('p');p.className='remote-history-empty';p.textContent=favorites?'暂无收藏设备':'还没有连接记录，输入对方 ID 开始协助';container.append(p);return;}
  rows.forEach(p=>{const row=document.createElement('div');row.className='remote-history-row';const info=document.createElement('div'),id=document.createElement('strong'),time=document.createElement('span');id.textContent=p.id;time.className='muted small';const date=new Date(p.attemptedAt);time.textContent=(p.kind==='file'?'文件传输':'远程桌面')+' · 发起于 '+(isNaN(date)?'未知':date.toLocaleString());info.append(id,time);const actions=document.createElement('div');actions.className='remote-actions';const connect=document.createElement('button');connect.textContent='填入 ID';connect.disabled=busy;connect.onclick=()=>{$('remotePeer').value=p.id;$('remotePeer').focus();};const star=document.createElement('button');star.textContent=p.favorite?'取消收藏':'收藏';star.disabled=busy;star.onclick=()=>operate(async()=>{await api().FavoriteRemote(p.id,!p.favorite);return {ok:true,message:p.favorite?'已取消收藏':'已收藏'}},false);actions.append(connect,star);row.append(info,actions);container.append(row);});
 }
 async function read(){
  if(reading||busy||panel.hidden)return;reading=true;const request=revision;render();
  try{hostedAvailable=!!(api().HasHostedRemoteEngine && await api().HasHostedRemoteEngine());const state=await api().RemoteStatus();if(request!==revision)return;if(!state?.running||!state?.hasPassword||remote?.id!==state.id)hidePassword();remote=state;const rows=await api().RemoteHistory()||[];if(request!==revision)return;history=rows;}catch(e){if(request!==revision)return;hidePassword();remote=null;history=[];toast('远程协助读取失败：'+String(e));}
  finally{reading=false;if(panel.hidden){hidePassword();}render();if(request!==revision&&!busy&&!panel.hidden)read();}
 }
 async function operate(fn,refresh=true){
  if(busy)return;busy=true;revision++;hidePassword();render();
  try{const result=await fn();if(result?.message)toast(result.message);if(result?.ok===false)return;if(!refresh)history=await api().RemoteHistory()||[];}
  catch(e){toast('操作失败：'+String(e));}
  finally{busy=false;$('remoteProgress').hidden=true;render();if(refresh)await read();}
 }
 let accountRequest=0, pendingAccountRequest=null;
 function requestPeerPassword(name){
  const dialog=document.createElement('dialog'),form=document.createElement('form');
  const label=document.createElement('label'),input=document.createElement('input');
  const submit=document.createElement('button'),cancel=document.createElement('button');
  label.textContent='输入「'+name+'」的安全密码，验证成功后记在这台电脑上';
  input.type='password';input.required=true;input.autocomplete='off';
  submit.textContent='连接';cancel.textContent='取消';cancel.type='button';
  label.append(input);form.append(label,submit,cancel);dialog.append(form);document.body.append(dialog);
  return new Promise(resolve=>{
   const finish=value=>{input.value='';window.removeEventListener('xt:view-change',leave);dialog.remove();resolve(value);};
   const leave=()=>finish('');
   form.onsubmit=e=>{e.preventDefault();finish(input.value);};
   cancel.onclick=leave;dialog.oncancel=e=>{e.preventDefault();leave();};
   window.addEventListener('xt:view-change',leave);dialog.showModal();input.focus();
  });
 }
 function accountDeviceStatus(device){
  if(device.identity==='changed')return '设备身份已变更，需重新验证';
  if(device.identity!=='verified')return '设备身份待确认';
  if(device.registration==='online')return '注册在线';
  if(device.registration==='offline')return '注册离线';
  return '公网状态待确认';
 }
 async function readAccountDevices(quiet=false){
  if(panel.hidden||pendingAccountRequest===accountRequest)return;
  const request=++accountRequest, list=$('remoteAccountList');
  pendingAccountRequest=request;
  if(!quiet)list.textContent='正在读取设备…';
  try {
   const [devices,accountEngine]=await Promise.all([
    api().RemoteAccountDevices(),
    api().HasAccountRemoteEngine ? api().HasAccountRemoteEngine() : false
   ]);
   if(request!==accountRequest||panel.hidden)return;
   list.replaceChildren();
   if(!devices?.length){list.textContent='此账号尚未绑定电脑';return;}
   for(const device of devices){
    const row=document.createElement('div');
    row.className='remote-history-row';
    row.textContent=device.name+' · '+device.device_id+' · '+accountDeviceStatus(device);
    if(accountEngine){
    for(const kind of ['desktop','file']){
     const button=document.createElement('button');button.textContent=kind==='file'?'文件传输':'远程桌面';
     const openSession=(...args)=>kind==='file'?api().OpenAccountFiles(...args):api().OpenAccountRemote(...args);
     button.disabled=device.identity!=='verified'||device.registration!=='online'||device.device_id===remote?.id;
     button.onclick=async()=>{
      if(!hosted.hidden)return;
      hosted.hidden=false;render();hosted.scrollIntoView({block:'center'});
      try{await openSession(device.device_id,'',...hostedBounds());layoutHosted();}
      catch(error){
       hosted.hidden=true;render();
       if(!String(error).includes('请输入目标电脑的安全密码')){toast('同账号连接失败：'+String(error));return;}
       const password=await requestPeerPassword(device.name);
       if(!password||panel.hidden)return;
       hosted.hidden=false;render();hosted.scrollIntoView({block:'center'});
       try{await openSession(device.device_id,password,...hostedBounds());layoutHosted();}
       catch(reason){hosted.hidden=true;render();toast('同账号连接失败：'+String(reason));}
      }
     };
     row.append(button);
    }
    }
    list.append(row);
   }
  } catch(e) {
   if(request===accountRequest&&!panel.hidden)list.textContent='设备列表暂不可用：'+String(e);
  } finally {
   if(pendingAccountRequest===request)pendingAccountRequest=null;
  }
 }
 window.addEventListener('xt:view-change',()=>{
  accountRequest++;
  $('remoteAccountList').replaceChildren();
  if(!panel.hidden)readAccountDevices();
 });
 $('bindRemoteDevice').onclick=async()=>{
  if(busy||!await confirmBox('绑定本机到当前 XT 账号？','绑定后可在此账号的设备列表看到本机。远程连接仍需授权。','绑定本机','取消'))return;
  await operate(()=>api().BindRemoteAccountDevice());
  if(!panel.hidden)await readAccountDevices();
 };
 $('remoteRefresh').onclick=()=>{read();readAccountDevices();};
 $('remoteDiagnostics').onclick=()=>operate(async()=>{await api().CopyRemoteDiagnostics();return {ok:true,message:'诊断信息已复制，不含密码或账号令牌'}},false);
 $('remoteEnable').onclick=async()=>{
  if(busy)return;
  if(!await confirmBox('启用远程协助？','盒子会自动准备组件并请求管理员权限。启用后开机自动运行，关闭盒子后仍可接受协助；对方需要你的确认或连接密码。首次安装或修复组件可能中断旧远程会话，请先结束会话。','启用','取消'))return;
  await operate(()=>api().EnableRemote());
 };
 $('remoteDisable').onclick=async()=>{
  if(busy||!await confirmBox('停用后台远程协助？','将结束本机远程组件的连接和文件传输，并关闭开机自动运行。请先保存对方电脑上的工作，完成传输。','停用并结束会话','取消'))return;
  await operate(()=>api().DisableRemote());
 };
 const clearSafetyFields=()=>{$('remoteSafetyPassword').value='';$('remoteSafetyConfirm').value='';};
 window.addEventListener('xt:view-change',clearSafetyFields);
 $('remoteSafetyForm').onsubmit=async event=>{
  event.preventDefault();
  if($('remoteSafetySave').disabled)return;
  const password=$('remoteSafetyPassword').value;
  if(password!==$('remoteSafetyConfirm').value){toast('两次输入的密码不同');return;}
  clearSafetyFields();
  $('remoteSafetySave').disabled=true;
  try{const result=await api().SetRemoteSafetyPassword(password);toast(result.message);}
  catch{toast('无法设置本机安全密码');}
  finally{$('remoteSafetySave').disabled=false;}
 };
 $('remoteResetPassword').onclick=async()=>{
  if(hostedAvailable){if(!busy){showView('settings');$('remoteSafetyPassword').focus();}return;}
  if(busy||!await confirmBox('更换连接密码？','旧密码将失效。已建立的会话不会因此自动断开。','更换','取消'))return;
  await operate(()=>api().ResetRemotePassword());
 };
 $('remoteShowPassword').onclick=async()=>{
  if(visiblePassword){hidePassword();render();return;}
  const request=++revealRequest;
  try{
   const value=await api().RevealRemotePassword();
   if(request!==revealRequest||panel.hidden||busy)return;
   revealed=value;visiblePassword=true;render();
  }catch(e){if(request===revealRequest)toast(String(e));}
 };
 $('remoteInvite').onclick=()=>operate(async()=>{await api().CopyRemoteInvitation();return {ok:true,message:'邀请信息已复制，不含连接密码'}},false);
 $('remoteMode').onchange=()=>{$('remotePeerPasswordRow').hidden=$('remoteMode').value!=='password';};
 const hosted=$('hostedRemoteSession'),surface=$('hostedRemoteSurface');
 function hostedBounds(){
  const rect=surface.getBoundingClientRect(),scale=window.devicePixelRatio||1;
  return [rect.left,rect.top,rect.width,rect.height].map(value=>Math.round(value*scale));
 }
 function layoutHosted(){
  if(hosted.hidden)return;
  const rect=surface.getBoundingClientRect();
  const visible=!panel.hidden&&!document.hidden&&rect.top>=0&&rect.bottom<=window.innerHeight;
  api().LayoutHostedRemote(...hostedBounds(),visible).catch(()=>{});
 }
 window.addEventListener('xt:view-change',layoutHosted);
 window.addEventListener('resize',layoutHosted);
 document.addEventListener('scroll',layoutHosted,true);
 document.addEventListener('visibilitychange',layoutHosted);
 $('closeHostedRemote').onclick=async()=>{await api().CloseHostedRemote();hosted.hidden=true;render();};
 async function connect(kind){
  const id=$('remotePeer').value.trim(),mode=$('remoteMode').value;
  if(!/^[0-9]{6,16}$/.test(id.replace(/[ \u00a0\u202f]/g,''))){toast('请输入对方 6–16 位数字设备 ID');return;}
  if(hostedAvailable){
   if(remote?.id===id.replace(/\s/g,'')){toast('不能连接本机设备 ID');return;}
   hosted.hidden=false;render();hosted.scrollIntoView({block:'center'});
   try{
    if(kind==='file')await api().OpenHostedFiles(id,...hostedBounds());
    else await api().OpenHostedRemote(id,...hostedBounds());
    layoutHosted();
   }
   catch(error){hosted.hidden=true;render();toast('远程会话启动失败：'+String(error));}
   return;
  }
  await operate(()=>api().ConnectRemote(id,mode,'',kind));
 }
 $('remoteConnect').onclick=()=>connect('desktop');$('remoteFile').onclick=()=>connect('file');
 $('remoteRecent').onclick=()=>setFilter(false);$('remoteFavorites').onclick=()=>setFilter(true);
 function setFilter(value){favorites=value;$('remoteRecent').classList.toggle('on',!value);$('remoteFavorites').classList.toggle('on',value);$('remoteRecent').setAttribute('aria-pressed',String(!value));$('remoteFavorites').setAttribute('aria-pressed',String(value));renderHistory();}
 $('remoteSource').onclick=()=>api().RemoteSourcePage();
 window.addEventListener('xt:view-change',()=>{hidePassword();render();if(!panel.hidden)read();});
 if(window.runtime?.EventsOn){
  window.runtime.EventsOn('box:remote-credential-error',()=>toast('无法更新本机保存的安全密码，请检查当前 Windows 用户的存储权限'));
  window.runtime.EventsOn('box:remote-password-rejected',()=>toast('目标电脑拒绝了安全密码。请结束此会话，再从同账号设备列表连接并输入当前密码。'));
 }
 if(window.runtime?.EventsOn)window.runtime.EventsOn('box:hosted-remote-exit',async()=>{
  if(!await api().HostedRemoteRunning()){hosted.hidden=true;render();}
 });
 if(window.runtime?.EventsOn)window.runtime.EventsOn('box:remote-progress',p=>{if(!busy)return;$('remoteProgress').hidden=false;$('remoteProgress').textContent=p.total>0?'正在准备组件 '+Math.min(100,Math.round(p.done/p.total*100))+'%':'正在下载远程组件…';});
 setInterval(()=>{
  if(panel.hidden||document.hidden)return;
  read();
  readAccountDevices(true);
 },15000);
 render();
})();
