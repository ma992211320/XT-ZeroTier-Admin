(function(){
  const el=id=>document.getElementById(id);
  const app=()=>window.go.main.App;
  async function refresh(){
    try{
      const [settings,status]=await Promise.all([app().RuleSettings(),app().ExitTimeZoneStatus()]);
      const age=Date.now()-Date.parse(status.updatedAt||'');
      let message;
      if(!status.updatedAt||status.enabled!==!!settings.followExitTimeZone) message='已保存，等待后台处理时区跟随或恢复原时区…';
      else if(!Number.isFinite(age)||age>90000||age< -5000) message='后台时区状态过期或无效，无法确认当前设置';
      else message=({managed:'已跟随出口',disabled:'自动跟随已关闭',unknown:'尚未确认',error:'时区操作异常'}[status.state]||'未知')+'：'+(status.detail||'');
      if(status.current&&status.current.id) message+='\n当前 Windows 时区：'+status.current.id;
      if(status.ip)message+='\n实测公网 IP：'+status.ip+' · '+(status.owner==='clash'?'Clash 代理':'XT 所选出口');
      if(status.source)message+='\n检测来源：'+status.source;
      if(status.country)message+='\n已确认的出口地区：'+status.country+(status.iana?' / '+status.iana:'');
      el('timeZoneFollowStatus').textContent=message;
      const current=Number.isFinite(age)&&age<=90000&&age>=-5000&&status.enabled===!!settings.followExitTimeZone;
      window.meshUI?.summary('overviewTimeZone', !current?'状态待确认':status.state==='managed'?(status.iana||'已跟随出口'):status.state==='error'?'操作异常':settings.followExitTimeZone?'等待出口确认':'已关闭',current&&status.state==='managed'?'ok':settings.followExitTimeZone?'warn':'');
    }catch(error){el('timeZoneFollowStatus').textContent='无法读取时区跟随状态：'+String(error);window.meshUI?.summary('overviewTimeZone','状态读取失败','warn')}
  }
  async function start(){
    try{const settings=await app().RuleSettings();el('followExitTimeZone').checked=!!settings.followExitTimeZone}catch(_){}
    el('saveExitTimeZoneFollow').onclick=async()=>{
      el('saveExitTimeZoneFollow').disabled=true;
      try{
        const error=await app().SaveExitTimeZoneFollow(!!el('followExitTimeZone').checked);
        el('timeZoneFollowStatus').textContent=error||'已保存，等待后台确认出口后切换，或恢复原时区。';if(!error)window.meshUI?.saved();
      }catch(error){el('timeZoneFollowStatus').textContent=String(error)}finally{el('saveExitTimeZoneFollow').disabled=false}
    };
    await refresh();setInterval(refresh,2000);
  }
  window.addEventListener('load',start);
})();
