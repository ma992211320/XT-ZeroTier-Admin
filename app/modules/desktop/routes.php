<?php
// 桌面端公共接口（登录、注册码、会话票）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';

return [
    '/api/desktop/register-code' => ['controller'=>'DesktopApiController','action'=>'registerEmailCode','method'=>'POST'],
        '/api/desktop/login' => [
            'controller' => 'DesktopApiController',
            'action' => 'login',
            'method' => 'POST'
        ],
        '/api/desktop/register' => [
            'controller' => 'DesktopApiController',
            'action' => 'register',
            'method' => 'POST'
        ],
        '/api/desktop/me' => [
            'controller' => 'DesktopApiController',
            'action' => 'me',
            'method' => 'GET'
        ],
        '/api/desktop/logout' => [
            'controller' => 'DesktopApiController',
            'action' => 'logout',
            'method' => 'POST'
        ],
        '/api/desktop/web-ticket' => [
            'controller' => 'DesktopApiController',
            'action' => 'webTicket',
            'method' => 'POST'
        ],
];
