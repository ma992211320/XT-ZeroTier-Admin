<?php
// 路由器插件 QWRT（设备代理接口、后台与用户页、远程后台）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/router/controllers/RouterController.php';

return [
    '/router-resource/{grant}/{resource}' => ['controller'=>'RouterController','action'=>'consoleResource','method'=>['GET','OPTIONS']],
    '/router-access/{grant}/(.*)' => ['controller'=>'RouterController','action'=>'consoleAccess','method'=>['GET','POST','OPTIONS']],
    '/api/router/login' => ['controller'=>'RouterController','action'=>'login','method'=>'POST'],
    '/api/router/aiCheck' => ['controller'=>'RouterController','action'=>'aiCheck','method'=>'POST'],
    '/api/router/aiResult' => ['controller'=>'RouterController','action'=>'aiResult','method'=>'POST'],
    '/api/router/heartbeat' => ['controller'=>'RouterController','action'=>'heartbeat','method'=>'POST'],
    '/api/router/configure' => ['controller'=>'RouterController','action'=>'configure','method'=>'POST'],
    '/api/router/authorize' => ['controller'=>'RouterController','action'=>'authorize','method'=>'POST'],
    '/api/router/siteRoutes' => ['controller'=>'RouterController','action'=>'siteRoutes','method'=>'POST'],
    '/api/router/logout' => ['controller'=>'RouterController','action'=>'logout','method'=>'POST'],
    '/api/router/release' => ['controller'=>'RouterController','action'=>'release','method'=>'GET'],
    '/api/router/deviceRelease' => ['controller'=>'RouterController','action'=>'deviceRelease','method'=>'GET'],
    '/api/router/deviceUpdatePackage' => ['controller'=>'RouterController','action'=>'deviceUpdatePackage','method'=>'GET'],
    '/api/router/routeLists' => ['controller'=>'RouterController','action'=>'routeLists','method'=>'GET'],
    '/api/router/relayPoll' => ['controller'=>'RouterController','action'=>'relayPoll','method'=>'GET'],
    '/api/router/relayResult' => ['controller'=>'RouterController','action'=>'relayResult','method'=>'POST'],
    '/admin/routers' => ['controller'=>'RouterController','action'=>'page','method'=>'GET','middleware'=>'admin'],
    '/admin/routers/save' => ['controller'=>'RouterController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/user/routers' => ['controller'=>'RouterController','action'=>'page','method'=>'GET','middleware'=>'auth'],
    '/user/routers/save' => ['controller'=>'RouterController','action'=>'save','method'=>'POST','middleware'=>'auth'],
    '/user/routers/diagnose' => ['controller'=>'RouterController','action'=>'diagnose','method'=>'POST','middleware'=>'auth'],
    '/router-console/{id}/(.*)' => ['controller'=>'RouterController','action'=>'console','method'=>['GET','POST'],'middleware'=>'auth'],
];
