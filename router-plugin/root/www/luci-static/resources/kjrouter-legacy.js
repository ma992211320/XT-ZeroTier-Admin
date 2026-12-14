(function(){
    'use strict';
    var root=document.getElementById('kjrouter-legacy');
    if(!root||!window.XTRouterUI)return;
    window.XTRouterUI.mount(root,{
        call:function(method,payload){
            return fetch(root.getAttribute('data-api'),{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:'token='+encodeURIComponent(root.getAttribute('data-token'))+'&method='+encodeURIComponent(method)+'&payload='+encodeURIComponent(JSON.stringify(payload||{}))}).then(function(response){return response.json();}).then(function(response){if(!response.ok)throw new Error(response.message||'操作未完成');return response.data||{};});
        }
    });
})();
