(function(){
  const el=id=>document.getElementById(id);
  const app=()=>window.go.meshdesk.App;
  async function refresh(){
    try{
      const [settings,status]=await Promise.all([app().RuleSettings(),app().ExitTimeZoneStatus()]);
      const age=Date.now()-Date.parse(status.updatedAt||'');
      let message;
      const languageEnabled=!!(settings.followExitTimeZone&&settings.followExitLanguage);
      const browser=settings.followExitTimeZone?settings.followBrowserLanguage||'':'';
      const saved=status.enabled===!!settings.followExitTimeZone&&!!status.languageEnabled===languageEnabled&&(status.browserLanguage||'')===browser;
      if(!status.updatedAt||!saved) message='已保存，等待后台处理时区或显示语言…';
      else if(!Number.isFinite(age)||age>90000||age< -5000) message='后台时区状态过期或无效，无法确认当前设置';
      else message=({managed:'已跟随出口',disabled:'自动跟随已关闭',direct:'直连',unknown:'尚未确认',locating:'出口时区尚未确认',unsupported:'暂不支持该出口时区',error:'语言或时区操作异常'}[status.state]||'未知')+'：'+(status.detail||'');
      if(status.current&&status.current.id) message+='\n当前 Windows 时区：'+status.current.id;
      if(status.ip)message+='\n实测公网 IP：'+status.ip+' · '+(status.owner==='clash'?'Clash 代理':'XT 所选出口');
      if(status.source)message+='\n检测来源：'+status.source;
      if(status.country)message+='\n已确认的出口地区：'+status.country+(status.iana?' / '+status.iana:'');
      if(status.languageDetail&&saved)message+='\n'+status.languageDetail;
      const current=Number.isFinite(age)&&age<=90000&&age>=-5000&&saved;
      if(status.browserDetail&&current)message+='\n'+status.browserDetail;
      el('timeZoneFollowStatus').textContent=message;
      const notice=el('localeReloginNotice');
      notice.textContent=current?status.reloginNotice||'':'';
      notice.hidden=!notice.textContent;
      const summary=({managed:status.iana||'已跟随出口',disabled:'已关闭',direct:'直连已恢复',unknown:'等待出口确认',locating:'等待时区定位',unsupported:'暂不支持该时区',error:'操作异常'})[status.state]||'状态待确认';
      window.meshUI?.summary('overviewTimeZone',current?summary:'状态待确认',current&&status.state==='managed'?'ok':settings.followExitTimeZone?'warn':'');
    }catch(error){el('timeZoneFollowStatus').textContent='无法读取时区跟随状态：'+String(error);window.meshUI?.summary('overviewTimeZone','状态读取失败','warn')}
  }
  async function start(){
    const timezone=el('followExitTimeZone'), language=el('followExitLanguage'), browser=el('followBrowserLanguage');
    try{const settings=await app().RuleSettings();timezone.checked=!!settings.followExitTimeZone;language.checked=!!settings.followExitLanguage;browser.value=settings.followBrowserLanguage||''}catch(_){}
    const syncOptions=()=>{
      language.disabled=browser.disabled=!timezone.checked;
      if(!timezone.checked){language.checked=false;browser.value=''}
    };
    timezone.onchange=syncOptions;
    syncOptions();
    el('saveExitTimeZoneFollow').onclick=async()=>{
      el('saveExitTimeZoneFollow').disabled=true;
      try{
        const error=await app().SaveExitTimeZoneFollow(timezone.checked,language.checked,browser.value);
        el('timeZoneFollowStatus').textContent=error||'已保存，等待后台应用时区和显示语言设置。';if(!error)window.meshUI?.saved();
      }catch(error){el('timeZoneFollowStatus').textContent=String(error)}finally{el('saveExitTimeZoneFollow').disabled=false}
    };
    await refresh();setInterval(refresh,2000);
  }
  window.addEventListener('load',start);
})();
