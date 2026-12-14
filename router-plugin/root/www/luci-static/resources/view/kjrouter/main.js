'use strict';
'require view';
'require rpc';

var methods={
    status:rpc.declare({object:'kjrouter',method:'status',expect:{}}),
    login:rpc.declare({object:'kjrouter',method:'login',params:['email','password','name'],expect:{}}),
    configure:rpc.declare({object:'kjrouter',method:'configure',params:['mode','networks'],expect:{}}),
    sync:rpc.declare({object:'kjrouter',method:'sync',expect:{}}),
    logout:rpc.declare({object:'kjrouter',method:'logout',expect:{}}),
    update:rpc.declare({object:'kjrouter',method:'update',expect:{}})
};
function loadUI(){
    if(window.XTRouterUI)return Promise.resolve();
    return new Promise(function(resolve,reject){
        var script=document.createElement('script');script.src=L.resource('kjrouter-ui.js?v=1.1.9');
        script.onload=resolve;script.onerror=function(){reject(new Error('XT网络管理界面加载失败，请刷新重试'));};document.head.appendChild(script);
    });
}
return view.extend({
    load:function(){return Promise.all([methods.status(),loadUI()]);},
    render:function(result){
        if(!document.getElementById('xtnet-css')){var css=document.createElement('link');css.id='xtnet-css';css.rel='stylesheet';css.href=L.resource('kjrouter.css?v=1.1.9');document.head.appendChild(css);}
        var root=E('div');
        window.XTRouterUI.mount(root,{call:function(method,data){
            data=data||{};var pending;
            if(method==='login')pending=methods.login(data.email,data.password,data.name);
            else if(method==='configure')pending=methods.configure(data.mode,data.networks);
            else pending=methods[method]();
            return pending.then(function(response){if(!response.ok)throw new Error(response.message||'操作未完成');return response.data||{};});
        }},result[0].data||{});
        return root;
    },
    handleSave:null,handleSaveApply:null,handleReset:null
});
