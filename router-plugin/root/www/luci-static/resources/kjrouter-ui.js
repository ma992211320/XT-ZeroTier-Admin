(function(global){
    'use strict';
    function node(tag,cls,text){var e=document.createElement(tag);if(cls)e.className=cls;if(text!==undefined)e.textContent=String(text);return e;}
    function append(parent){Array.prototype.slice.call(arguments,1).forEach(function(child){parent.appendChild(child);});return parent;}
    function field(text,input){return append(node('label','xt-field'),node('span','',text),input);}
    function input(type,placeholder){var e=node('input','xt-input');e.type=type;e.placeholder=placeholder||'';return e;}
    function button(text,cls){var e=node('button','xt-btn '+(cls||''),text);e.type='button';return e;}
    function badge(text,tone){var e=node('span','xt-badge',text);if(tone)e.setAttribute('data-tone',tone);return e;}
    function card(title,body,extra){var head=append(node('div','xt-card-head'),node('h3','',title));if(extra)head.appendChild(extra);return append(node('section','xt-card'),head,body);}
    function mount(root,transport,initial){
        root.className='xtnet';root.textContent='';
        var busy=false,dirty=false,state=initial||{},buttons=[];
        var header=append(node('div','xt-header'),append(node('div','xt-brand'),node('div','xt-logo','XT'),append(node('div'),node('h2','','XT网络管理'),node('p','xt-muted','连接你的网络，让设备协作更简单'))));
        var web=node('a','xt-btn','网站设备管理 ↗');web.href='https://zero.kj1001.top/user/routers';web.target='_blank';web.rel='noopener';header.appendChild(web);
        var stats=node('div','xt-card xt-stats'),values={};
        [['binding','设备绑定'],['model','路由器型号'],['address','ZeroTier ID'],['version','插件版本']].forEach(function(pair){var value=node('div','xt-stat-value'+(pair[0]==='address'?' xt-mono':''),'—');values[pair[0]]=value;stats.appendChild(append(node('div','xt-stat'),node('div','xt-muted',pair[1]),value));});
        var notice=node('div','xt-notice','正在读取设备状态…');notice.setAttribute('role','status');notice.setAttribute('aria-live','polite');
        function message(text,kind){notice.textContent=text;notice.setAttribute('data-kind',kind||'info');}
        var loginPanel=node('div','xt-login-layout'),intro=node('div','xt-intro');intro.appendChild(node('h3','','登录后，一处管理所有连接'));
        [['登录账号','使用网站邮箱登录，自动绑定这台路由器。'],['选择网络','查看购买或获分配的网络，支持同时连接多个。'],['自动连接','自动应用连接配置，在网站也能查看设备状态。']].forEach(function(step,i){intro.appendChild(append(node('div','xt-step'),node('div','xt-step-number',i+1),append(node('div'),node('strong','',step[0]),node('p','',step[1]))));});
        var loginForm=node('form','xt-card-body'),name=input('text','例如：办公室路由器'),email=input('email','输入网站账号邮箱'),password=input('password','输入网站登录密码');
        name.maxLength=100;name.value=state.device_name||'QWRT 路由器';email.autocomplete='username';email.required=true;password.autocomplete='current-password';password.required=true;
        var loginButton=button('登录并绑定','xt-btn-primary xt-full');loginButton.type='submit';
        append(loginForm,field('设备名称',name),field('登录邮箱',email),field('登录密码',password),loginButton,node('p','xt-muted','登录后仅保存设备凭据，便于在网站管理此路由器。'));
        append(loginPanel,intro,card('登录 XT 账号',loginForm));
        var content=node('div','xt-columns'),networkList=node('div','xt-card-body xt-grid'),count=node('span','xt-count','—');
        var main=card('我的网络',networkList,count),side=node('aside','xt-side');
        var mode=node('select','xt-input');append(mode,node('option','','主路由'),node('option','','旁路由'));mode.children[0].value='main';mode.children[1].value='bypass';
        var modeHelp=node('p','xt-mode-help');
        function modeText(){modeHelp.textContent=mode.value==='bypass'?'旁路由模式需要主路由静态路由，或将终端网关指向本设备。':'适用于本设备作为终端默认网关的场景，连接后可访问所选网络。';}
        var selected=node('span','xt-count'),save=button('保存并连接','xt-btn-primary xt-full'),sync=button('同步 / 诊断'),update=button('检查更新'),logout=button('退出账号并断开','xt-btn-danger xt-full'),upgrade=node('p','xt-upgrade');
        var modeBody=append(node('div','xt-card-body'),field('当前工作模式',mode),modeHelp,node('div','xt-divider'),node('p','xt-muted','模式选择只用于连接配置，不更改现有 LAN、WAN 或 DHCP。'));
        var actions=append(node('div','xt-card-body'),node('p','xt-muted','确认网络选择后保存，设备会自动完成连接。'),save,append(node('div','xt-actions'),sync,update),selected,upgrade,node('div','xt-divider'),logout);
        append(side,card('连接设置',modeBody),card('设备操作',actions));append(content,main,side);
        var footer=append(node('div','xt-footer'),node('span','','XT网络管理 · QWRT 正式版'),node('span','','状态每 10 秒刷新'));
        append(root,header,stats,notice,loginPanel,content,footer);
        buttons=[loginButton,save,sync,update,logout];
        function selectedIds(){return Array.prototype.map.call(networkList.querySelectorAll('input:checked'),function(e){return e.value;});}
        function selectionCount(){selected.textContent='已选择 '+selectedIds().length+' 个网络';}
        function renderNetworks(data){
            var chosen=dirty?selectedIds():((data.config||{}).networks||[]);
            networkList.textContent='';var available=data.available_networks||[],config=data.config||{},diagnostics=data.network_diagnostics||{},live={};
            (data.network_status||[]).forEach(function(n){live[n.id]=n;});
            count.textContent=available.length+' 个可见网络';
            available.forEach(function(network){
                var expiryText=(network.expiry_date||'').replace(' ','T');
                if(/^\d{4}-\d{2}-\d{2}$/.test(expiryText))expiryText+='T00:00:00';
                var expiry=expiryText?Date.parse(expiryText+(/[zZ]$|[+-]\d{2}:\d{2}$/.test(expiryText)?'':'+08:00')):Infinity;
                var active=(!network.lifecycle_status||network.lifecycle_status==='active')&&expiry>Date.now(),detail=diagnostics[network.network_id]||{},current=live[network.network_id]||{};
                var check=node('input');check.type='checkbox';check.value=network.network_id;check.checked=active&&chosen.indexOf(network.network_id)>=0;check.disabled=!active;
                var statusLabel=!active?'已到期':detail.state==='partial'?'已连接 · 路由优化':detail.state==='active'?'已连接':detail.state==='paused'||detail.state==='error'?'转发暂停':check.checked?'等待同步':'未连接';
                var tone=detail.state==='active'?'success':(detail.reason?'warning':'');
                var tile=node('div','xt-network'+(check.checked?' is-selected':'')+(!active?' is-disabled':''));
                append(tile,append(node('label','xt-network-top'),check,node('span','xt-network-name',network.name||'未命名网络'),badge(statusLabel,tone)),node('div','xt-network-id xt-mono',network.network_id),node('div','xt-ip-label','ZeroTier IP'),node('div','xt-ip xt-mono',current.ip||'等待地址上报'),node('div','xt-expiry','有效期：'+(network.expiry_date||'长期有效')));
                if(detail.reason){var explanation=append(node('details','xt-detail'),node('summary','',detail.state==='partial'?'部分路由已自动忽略 · 查看原因':'连接需要处理 · 查看原因'),node('p','',detail.reason));tile.appendChild(explanation);explanation.addEventListener('click',function(event){event.stopPropagation();});}
                check.addEventListener('change',function(){dirty=true;tile.classList.toggle('is-selected',check.checked);selectionCount();});
                networkList.appendChild(tile);
            });
            if(!available.length)networkList.appendChild(append(node('div','xt-empty'),node('strong','','暂无可用网络'),node('p','','购买网络或由管理员分配后，点击“同步 / 诊断”刷新。')));
            selectionCount();
        }
        function paint(data){
            state=data;
            if(!data.logged_in)dirty=false;
            loginPanel.hidden=!!data.logged_in;content.hidden=!data.logged_in;
            values.binding.textContent=data.logged_in?'已绑定':'未登录';values.model.textContent=data.model||'QWRT 路由器';values.address.textContent=data.address||'登录后显示';values.version.textContent=data.version||'—';
            upgrade.textContent=data.update_state?'升级状态：'+data.update_state:'';
            var details=Object.keys(data.network_diagnostics||{}).map(function(id){return data.network_diagnostics[id];});
            var paused=details.filter(function(d){return d.state==='paused'||d.state==='error';}).length,partial=details.filter(function(d){return d.state==='partial';}).length,connected=details.filter(function(d){return d.state==='active'||d.state==='partial';}).length;
            if(!busy){
                if(!data.logged_in)message('登录账号后，选择你需要连接的网络。');
                else if(paused||partial)message(connected+' 个网络正常转发'+(partial?'，'+partial+' 个网络已自动忽略冲突路由':'')+(paused?'，'+paused+' 个网络转发暂停':'')+'。详情可在网络卡片中展开。','warning');
                else message(data.message||'设备已绑定，请选择网络并保存连接。');
            }
            if(!dirty){mode.value=(data.config||{}).mode||'main';modeText();}
            renderNetworks(data);
        }
        function perform(method,payload){
            if(busy)return Promise.resolve();busy=true;buttons.forEach(function(b){b.disabled=true;});root.setAttribute('aria-busy','true');message(method==='update'?'正在检查插件更新，请稍候…':'正在处理，请稍候…');
            return transport.call(method,payload||{}).then(function(){if(method==='configure'||method==='login'||method==='logout')dirty=false;return transport.call('status',{});}).then(function(data){busy=false;paint(data);}).catch(function(error){message(error.message||'操作未完成，请稍后重试。','error');}).finally(function(){busy=false;buttons.forEach(function(b){b.disabled=false;});root.setAttribute('aria-busy','false');});
        }
        loginForm.addEventListener('submit',function(event){event.preventDefault();if(!email.reportValidity()||!password.reportValidity())return;var data={email:email.value,password:password.value,name:name.value};password.value='';perform('login',data);});
        mode.addEventListener('change',function(){dirty=true;modeText();});save.addEventListener('click',function(){perform('configure',{mode:mode.value,networks:selectedIds()});});sync.addEventListener('click',function(){perform('sync');});
        update.addEventListener('click',function(){if(global.confirm('检查并升级兼容的新版本？升级期间连接可能短暂中断。'))perform('update');});
        logout.addEventListener('click',function(){if(global.confirm('退出账号并断开此插件连接的网络？'))perform('logout');});
        function refresh(){if(!busy)return transport.call('status',{}).then(paint).catch(function(){message('暂时无法读取设备状态，稍后会自动重试。','error');});}
        paint(state);
        if(!initial)refresh();
        var timer=global.setInterval(function(){if(!document.documentElement.contains(root)){global.clearInterval(timer);return;}refresh();},10000);
        return {refresh:refresh,destroy:function(){global.clearInterval(timer);}};
    }
    global.XTRouterUI={mount:mount};
})(window);
