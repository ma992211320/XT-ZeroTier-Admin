(function(){
  const el=id=>document.getElementById(id),app=()=>window.go.meshdesk.App;
  async function refresh(){
    try{
      const [settings,status,live]=await Promise.all([app().RuleSettings(),app().ApplicationProtectionStatus(),app().LiveState()]);
      const desired=!!settings.dnsProtection||(settings.applications||[]).length>0;
      const age=Date.now()-Date.parse(status.updatedAt||'');
      const sameExit=live.requested===live.processed&&live.status?.active&&status.mode===live.status.mode&&status.gateway===live.status.gateway&&(status.regionalDNSAddress||'')===(live.status.regionalDNSAddress||'')&&(status.regionalDNSPort||0)===(live.status.regionalDNSPort||0);
      let message;
      if(!Number.isFinite(age)||age>90000||age< -5000)message='后台状态过期或无效，无法确认 DNS 防护状态';
      else if(status.error)message='DNS / 应用保护异常：'+status.error;
      else if(status.owner==='clash')message='当前由 Clash Verge 负责网络和 DNS，XT 已让出接管；请检查 Clash 的 DNS 设置并重新做泄漏检测';
      else if(desired&&status.dnsBlocked&&!status.dnsReady)message='DNS 阻断已安装，XT 解析入口尚未就绪；当前未确认接管系统 DNS';
      else if(desired&&!status.dnsManaged)message='已请求接管 DNS，等待后台安装防护；当前尚未确认';
      else if(desired&&sameExit&&status.dnsReady&&status.browserPolicies)message='系统 DNS 接管和本地解析入口已就绪；请重启浏览器并检查实际 DNS 解析路径';
      else if(desired)message='DNS 防护规则已安装，等待所选出口和本地解析入口就绪；DNS 保持阻断';
      else if(status.dnsManaged)message='已请求关闭，等待后台恢复原 DNS 和浏览器策略';
      else message='独立 DNS 防护已关闭，未接管系统 DNS';
      if(desired&&status.owner==='xt'){
        if(sameExit&&status.dnsReady&&status.regionalDNSPort)message+='；公网 DNS：当前出口地区递归 '+status.regionalDNSAddress;
        if(status.zeroTierPending?.length)message+='；ZeroTier 路由未就绪：'+status.zeroTierPending.join('、');
        if(status.zeroTierDNS?.length)message+='；ZeroTier 内网 DNS：'+status.zeroTierDNS.join('、');
      }
      el('independentDNSStatus').textContent=message;
      const current=Number.isFinite(age)&&age<=90000&&age>=-5000;
      const ready=current&&sameExit&&!status.error&&desired&&status.dnsManaged&&status.dnsReady&&status.browserPolicies;
      window.meshUI?.summary('overviewDNS', !current?'状态待确认':status.error?'保护异常':status.owner==='clash'?'由 Clash 负责':ready?'已就绪':desired?'等待就绪':'已关闭', ready?'ok':desired||!current?'warn':'');
    }catch(error){el('independentDNSStatus').textContent='无法确认 DNS 防护状态：'+String(error);window.meshUI?.summary('overviewDNS','状态读取失败','warn')}
  }
  async function start(){
    try{const settings=await app().RuleSettings();el('independentDNSProtection').checked=!!settings.dnsProtection}catch(_){}
    el('saveIndependentDNS').onclick=async()=>{
      el('saveIndependentDNS').disabled=true;
      try{const error=await app().SaveIndependentDNSProtection(!!el('independentDNSProtection').checked);el('independentDNSStatus').textContent=error||'已保存，等待后台接管或恢复 DNS…';if(!error)window.meshUI?.saved()}
      catch(error){el('independentDNSStatus').textContent=String(error)}finally{el('saveIndependentDNS').disabled=false}
    };
    await refresh();setInterval(refresh,2000);
  }
  window.addEventListener('load',start);
})();
