"use strict";
(() => {
 let running=false, prepared=false, ready=false, loggedIn=false;
 function message(text){$("connectMessage").textContent=text||"";}
 function lock(value){running=value;["assistRetry","assistLogout"].forEach(id=>$(id).disabled=value);document.querySelectorAll(".quick-form button").forEach(b=>b.disabled=value);}
 function show(r){
  loggedIn=!!r.loggedIn;
  $("assistLoginForm").hidden=loggedIn;
  $("assistLogout").hidden=!loggedIn;
  $("loginText").textContent=r.username||"未登录";
  $("connectAccount").textContent=loggedIn?`当前账号：${r.username}（仅记录登录与激活归属）`:"已有授权可直接修复；客户请登录网站账号。";
  $("connectNode").textContent=r.nodeId?`ZeroTier ID：${r.nodeId} · 节点身份：${r.userType==="admin"?"管理员节点":r.userType==="employee"?"员工":"客户"}`:"节点身份根据本机 ZeroTier ID 识别，与登录账号角色无关。";
  const staff=r.userType==="employee"||r.userType==="admin";
  $("assistActivateForm").hidden=!loggedIn||staff;
  $("connectExpiry").textContent=r.expiresAt?`客户授权到期：${r.expiresAt}（服务器时间）`:r.valid&&staff?"该节点不受客户激活期限限制":"";
  $("stepActivate").classList.toggle("done",!!r.valid);
  if(!r.valid&&r.accessType==="customer"){ready=false;$("stepConfigure").classList.remove("done");}
  if(r.state==="ready"){ready=true;$("stepConfigure").classList.add("done");}
  $("connectTitle").textContent=ready?"配置完成，可以打开品茗":"自动连接与配置";
  $("connectPill").textContent=ready?"已就绪":r.valid?"授权有效":"等待处理";
  if(!ready||r.state==="ready")message(r.message);
 }
 async function refresh(){const r=await backend().AssistStatus();show(r);return r;}
 async function connect(code=""){
  const r=await backend().ActivateAndConnect(code);show(r);
  if(!r.ok){ready=false;message(r.message||"连接尚未完成，请稍后重试");}
  if(r.ok&&code)$("assistCode").value="";
  return r;
 }
 async function prepare(){
  message("正在准备网络，首次安装请允许管理员权限提示…");
  const r=await backend().PrepareAssist();prepared=!!r.ok;message(r.message);
  $("stepPrepare").classList.toggle("done",prepared);
  if(!prepared){$("connectPill").textContent="网络准备失败";return false;}
  return true;
 }
 async function start(){
  if(running)return;lock(true);
  try{if(await prepare()){const r=await refresh();if(r.valid||!r.loggedIn)await connect();}}
  catch(e){message("操作失败，请点击重试："+e);}finally{lock(false);}
 }
 window.addEventListener("DOMContentLoaded",()=>{
  $("assistLoginForm").addEventListener("submit",async e=>{
   e.preventDefault();if(running)return;lock(true);
   try{
    const r=await backend().AssistLogin($("assistEmail").value,$("assistPassword").value);$("assistPassword").value="";show(r);
    if(r.ok){if(!prepared&&!await prepare())return;const s=await refresh();if(s.valid)await connect();}
   }catch(e){message("登录失败："+e);}finally{lock(false);}
  });
  $("assistActivateForm").addEventListener("submit",async e=>{
   e.preventDefault();if(running)return;const code=$("assistCode").value.trim();if(!code){message("请先输入激活码");return;}lock(true);
   try{if(!prepared&&!await prepare())return;await connect(code);}catch(e){message("激活失败，请重试："+e);}finally{lock(false);}
  });
  $("assistRetry").onclick=async()=>{
   if(running)return;lock(true);try{if(await prepare()){await refresh();await connect();}}catch(e){message("连接失败："+e);}finally{lock(false);}
  };
  $("assistAdvanced").onclick=()=>switchPage("pageOverview");
  $("assistRegister").onclick=()=>backend().OpenAssistRegister();
  $("assistLogout").onclick=async()=>{if(running)return;lock(true);try{const r=await backend().AssistLogout();if(r.ok){ready=false;show(r);}else message(r.message);}catch(e){message(String(e));}finally{lock(false);}};
  if(window.runtime&&window.runtime.EventsOn)window.runtime.EventsOn("connect:progress",message);
  start();
  setInterval(async()=>{if(running||!prepared||!loggedIn)return;try{await refresh();}catch(e){message("暂时无法检查授权，请检查网络；服务器仍按原期限处理。");}},60000);
 });
})();
