<?php
// 出口与分流（出口订阅、clashctl、出口流量）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/exit/controllers/ExitSubscriptionController.php';
require_once APP_DIR . '/modules/exit/controllers/ServerClashctlController.php';
require_once APP_DIR . '/modules/exit/controllers/NetworkExitController.php';
require_once APP_DIR . '/modules/account/controllers/UserAdminController.php';
require_once APP_DIR . '/modules/server/controllers/EnrollServerController.php';
require_once APP_DIR . '/modules/server/controllers/ServerMetricsController.php';

return [
    '/user/exit-subscription' => ['controller'=>'ExitSubscriptionController','action'=>'page','method'=>'GET','middleware'=>'auth'],
    '/user/exit-subscription/change' => ['controller'=>'ExitSubscriptionController','action'=>'change','method'=>'POST','middleware'=>'auth'],
    '/subscribe/clash/{userId}/{token}' => ['controller'=>'ExitSubscriptionController','action'=>'download','method'=>'GET'],
    '/api/server-agent/exit-subscription/config' => ['controller'=>'ExitSubscriptionController','action'=>'agentConfig','method'=>'GET'],
    '/api/server-agent/exit-subscription' => ['controller'=>'ExitSubscriptionController','action'=>'agentSync','method'=>'POST'],
    '/server-subscription.sh' => ['controller'=>'ExitSubscriptionController','action'=>'installer','method'=>'GET'],
    '/admin/servers/{id}/clashctl' => ['controller'=>'ServerClashctlController','action'=>'page','method'=>'GET','middleware'=>'admin'],
    '/admin/servers/{id}/clashctl/status' => ['controller'=>'ServerClashctlController','action'=>'status','method'=>'GET','middleware'=>'admin'],
    '/admin/servers/{id}/clashctl/command' => ['controller'=>'ServerClashctlController','action'=>'command','method'=>'POST','middleware'=>'admin'],
    '/api/server-agent/clashctl' => ['controller'=>'ServerClashctlController','action'=>'sync','method'=>'POST'],
    '/admin/network-exit/mark' => ['controller'=>'NetworkExitController','action'=>'mark','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/enroll' => ['controller'=>'NetworkExitController','action'=>'enroll','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/linux-enroll' => ['controller'=>'NetworkExitController','action'=>'linuxEnroll','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/linux-enroll-status' => ['controller'=>'NetworkExitController','action'=>'linuxEnrollStatus','method'=>'POST','middleware'=>'admin'],
    '/user/network-exit/mode' => ['controller'=>'NetworkExitController','action'=>'mode','method'=>'POST','middleware'=>'auth'],
    '/admin/network-exit/enroll-status' => ['controller'=>'NetworkExitController','action'=>'enrollStatus','method'=>'POST','middleware'=>'admin'],
    '/user/network-exit/choose' => ['controller'=>'NetworkExitController','action'=>'choose','method'=>'POST','middleware'=>'auth'],
        '/admin/user-exit-traffic/{id}' => [
            'controller' => 'UserAdminController',
            'action' => 'exitTraffic',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/user-exit-traffic/post' => [
            'controller' => 'UserAdminController',
            'action' => 'exitTrafficPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/install-exit.sh' => [
            'controller' => 'EnrollServerController',
            'action' => 'installExitScript',
            'method' => 'GET'
        ],
        '/api/exit-enroll' => [
            'controller' => 'EnrollServerController',
            'action' => 'enrollExit',
            'method' => 'POST'
        ],
        '/api/server-agent/exit-ready' => [
            'controller' => 'ServerMetricsController',
            'action' => 'exitReady',
            'method' => 'POST'
        ],
        '/api/server-agent/exits' => [
            'controller' => 'ServerMetricsController',
            'action' => 'exits',
            'method' => ['GET', 'POST']
        ],
];
