"""Real Chromium UI regression with mocked Wails bindings; no network changes.
Requires Playwright in the test environment. Screenshots use representative data.
"""
import argparse
import json
from pathlib import Path
from playwright.sync_api import sync_playwright

parser = argparse.ArgumentParser()
parser.add_argument('--output', required=True, type=Path)
args = parser.parse_args()
args.output.mkdir(parents=True, exist_ok=True)
frontend = Path(__file__).resolve().parents[2] / 'cmd/meshhelper/frontend/dist'
mock = r'''
(() => {
 const settings={mode:'smart',items:['203.0.113.16/32'],dnsProtection:true,followExitTimeZone:true,applications:[]};
 const status={active:true,mode:'smart',label:'新加坡',gateway:'192.168.43.191',since:'2026-11-06 13:53:18',error:'',updatedAt:new Date().toISOString()};
 const net={network_id:'1111111111000002',name:'远程打印',chosen_exit_id:1,can_choose:true,is_exit:false,exits:[{id:1,label:'新加坡',gateway:'192.168.43.191',ready:true},{id:2,label:'首尔',gateway:'192.168.42.243',ready:true}],traffic:{up:1224065679,down:6990053376}};
 const state={settings,status,requested:'initial',processed:'initial',overviewCalls:0,liveCalls:0,saves:[],deferLive:false};
 const save=kind=>{state.requested=kind+'-'+Date.now();state.saves.push(kind);return ''};
 state.finish=()=>{state.processed=state.requested;status.mode=settings.mode;status.updatedAt=new Date().toISOString()};
 const app={
 Account:async()=>({loggedIn:true,username:'sample_owner'}),
 Overview:async()=>{state.overviewCalls++;return {zt:{installed:true,serviceRunning:true,nodeId:'22aa22aa22'},joined:[net.network_id],networks:[net],status:{...status},quota:{quota:1395864371200,used:10737418240,allowed:true,expires_at:'2027-10-27'}}},
 LiveState:async()=>{state.liveCalls++;return {status:{...status},requested:state.requested,processed:state.processed}},
 RuleSettings:async()=>JSON.parse(JSON.stringify(settings)),
 SaveRules:async(mode,items)=>{settings.mode=mode;settings.items=items.split('\n');return save('rules')},
 ApplicationProtectionStatus:async()=>({owner:'xt',enabled:settings.applications.length>0,armed:settings.applications.length>0,applications:settings.applications,dnsRequested:true,dnsManaged:true,dnsReady:true,browserPolicies:true,updatedAt:new Date().toISOString()}),
 ApplicationRuleHits:async()=>'',
 DiscoverApplications:async()=>({candidates:[{id:'claude',name:'Claude Code',path:'C:\\Users\\demo\\.local\\bin\\claude.exe',source:'用户安装目录',running:true,autoSelect:true},{id:'codex',name:'Codex',path:'C:\\Tools\\codex.exe',source:'PATH / CLI 安装目录',autoSelect:true},{id:'codex',name:'Node.js CLI（共享运行时）',path:'C:\\Program Files\\nodejs\\node.exe',source:'已安装官方 npm CLI',autoSelect:false,sharedRuntime:true}]}),
 BrowserCandidates:async()=>[{name:'Chrome',path:'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe'}],
 SaveApplicationPolicies:async raw=>{settings.applications=JSON.parse(raw);return save('apps')},
 SaveIndependentDNSProtection:async enabled=>{settings.dnsProtection=enabled;return save('dns')},
 ClashCoordinationStatus:async()=>({owner:'xt',state:'absent',detail:'Clash 内核未运行，XT 管理所选出口',updatedAt:new Date().toISOString(),failures:0,successes:0}),
 SaveClashCoordination:async enabled=>{settings.disableClashCoordination=!enabled;return save('clash')},
 ExitTimeZoneStatus:async()=>({enabled:settings.followExitTimeZone,state:settings.followExitTimeZone?'managed':'disabled',current:{id:'Singapore Standard Time'},country:'SG',ip:'203.0.113.11',source:'https://api.anthropic.com/cdn-cgi/trace',owner:'xt',iana:'Asia/Singapore',updatedAt:new Date().toISOString(),detail:'已跟随当前出口切换到 Asia/Singapore，请重启浏览器核对。'}),
 SaveExitTimeZoneFollow:async enabled=>{settings.followExitTimeZone=enabled;return save('timezone')},
 Latency:async()=>({'192.168.43.191':319,'192.168.42.243':192}),
 Speed:async()=>({active:true,up:42803,down:5662}),
 Apply:async()=>save('apply'),Choose:async(n,id)=>{net.chosen_exit_id=id;return save('choose')},
 CheckUpdate:async()=>({current:'CS1.3.9',available:false}),UnlockNames:async()=>['ChatGPT','Claude','Gemini'],
 CoreStartupDiagnostics:async()=> '窗口版本：CS1.3.9\n后台版本：CS1.3.9\n当前内核已就绪',
 DNSProtectionDiagnostics:async()=>({probeOK:true,adapters:[{name:'以太网',active:true,servers:['198.19.16.2']}],policies:[]}),
 ApplicationPreflight:async()=>({updatedAt:new Date().toISOString(),label:'新加坡',gateway:status.gateway,checks:[{name:'DNS',state:'observed',detail:'入口已就绪'}],traces:[],processes:[],consistency:'unknown'}),
 OpenBrowserPreflight:async()=>'',OpenEnvironmentSettings:async()=>'',OpenMall:async()=>{},OpenNetwork:async()=>{}
 };
 window.mock=state;window.go={main:{App:app}};
})();
'''
errors=[]
report={}
with sync_playwright() as p:
 browser=p.chromium.launch(args=['--no-sandbox'])
 page=browser.new_page(viewport={'width':885,'height':661},device_scale_factor=1)
 page.on('pageerror', lambda error: errors.append(str(error)))
 page.add_init_script(mock)
 def route_handler(route):
  name=route.request.url.split('https://xt-ui.test/',1)[-1].split('?',1)[0] or 'index.html'
  path=frontend/name
  if path.parent==frontend and path.is_file():route.fulfill(path=str(path))
  else:route.fulfill(status=404,body='Not found')
 page.route('https://xt-ui.test/**', route_handler)
 page.goto('https://xt-ui.test/')
 page.wait_for_function("document.getElementById('exitPill').textContent==='智能分流' && document.getElementById('overviewDNS').textContent==='已就绪'")
 def shot(name):page.screenshot(path=str(args.output/(name+'.png')))
 def overflow():return page.evaluate("document.documentElement.scrollWidth>innerWidth || document.querySelector('main').scrollWidth>document.querySelector('main').clientWidth")
 assert not overflow(),'horizontal overflow at original window size'
 report['overviewMainScroll']=page.locator('main').evaluate('(e)=>({height:e.clientHeight,content:e.scrollHeight})')
 shot('overview-885x661')
 for name in ['routing','protection','apps','diagnostics','nets','zt','unlock','about']:
  page.locator('#side [data-page="'+name+'"]').click()
  assert page.locator('#steps > section:not([hidden])').count()>0,name
  assert not overflow(),name+' overflow'
  if name in ['routing','apps','diagnostics']:shot(name+'-885x661')
 page.locator('#side [data-page="protection"]').click()
 page.locator('[data-protection-tab="dns"]').click()
 shot('dns-885x661')
 page.locator('[data-protection-tab="dns"]').press('ArrowRight')
 assert page.locator('#clashCoordinationBox').is_visible()
 assert not page.locator('#dnsPolicyBox').is_visible()
 page.locator('[data-protection-tab="clash"]').press('End')
 assert page.locator('#timeZoneFollowStatus').is_visible()
 shot('timezone-885x661')
 # Switching pages must retain unsaved input.
 page.locator('#side [data-page="routing"]').click()
 page.locator('#ruleItems').fill('example.com\n203.0.113.16/32')
 page.locator('#side [data-page="exit"]').click()
 page.locator('#side [data-page="routing"]').click()
 assert page.locator('#ruleItems').input_value().startswith('example.com')
 before=page.evaluate('mock.overviewCalls')
 page.locator('#saveRulesBtn').click()
 page.wait_for_function("document.getElementById('applyProgress').dataset.state==='working'")
 page.wait_for_timeout(2200)
 assert page.locator('#applyProgress').get_attribute('data-state')=='working','old active status acknowledged new save'
 assert page.evaluate('mock.overviewCalls')==before,'progress must not poll remote overview'
 page.evaluate('mock.finish()')
 page.wait_for_function("document.getElementById('applyProgress').dataset.state==='done'")
 report['progress']={'pendingNotMisreported':True,'remoteOverviewNotPolled':True,'completedRoundAcknowledged':True}
 for tab,checkbox,button,kind in [('dns','independentDNSProtection','saveIndependentDNS','dns'),('clash','clashCoordination','saveClashCoordination','clash'),('timezone','followExitTimeZone','saveExitTimeZoneFollow','timezone')]:
  page.locator('#side [data-page="protection"]').click();page.locator('[data-protection-tab="'+tab+'"]').click()
  page.locator('#'+checkbox).uncheck();page.locator('#'+button).click()
  page.wait_for_function('(kind)=>mock.saves.includes(kind)',arg=kind)
  page.evaluate('mock.finish()')
 page.locator('#side [data-page="apps"]').click()
 assert 'claude.exe' in page.locator('#claudePaths').input_value()
 assert 'node.exe' not in page.locator('#codexPaths').input_value()
 assert not page.locator('#claudePaths').is_visible(),'manual path entry must be advanced'
 page.locator('#addProtectedBrowser').click()
 assert 'chrome.exe' in page.locator('#claudePaths').input_value()
 page.locator('#saveAppPolicy').click()
 page.wait_for_function("mock.saves.includes('apps')")
 page.evaluate('mock.finish()')
 page.locator('#side [data-page="diagnostics"]').click()
 page.locator('#runPreflight').click()
 page.wait_for_function("document.getElementById('preflightStatus').textContent.startsWith('检查完成')")
 assert 'DNS：入口已就绪' in page.locator('#preflightReport').inner_text()
 # Smallest supported native window, plus user enlarged content.
 page.set_viewport_size({'width':760,'height':560})
 for name in ['exit','routing','apps','protection','diagnostics']:
  page.locator('#side [data-page="'+name+'"]').click()
  assert not overflow(),name+' overflow at minimum size'
 shot('minimum-760x560')
 page.set_viewport_size({'width':885,'height':661})
 page.add_style_tag(content='body { font-size: 16px; }')
 page.locator('#side [data-page="apps"]').click()
 assert not overflow(),'enlarged text overflow'
 report.update({'errors':errors,'sizes':['885x661','760x560'],'saves':page.evaluate('mock.saves'),'liveCalls':page.evaluate('mock.liveCalls'),'result':'passed'})
 assert not errors,errors
 browser.close()
(args.output/'ui-verification.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(report,ensure_ascii=False,indent=2))
