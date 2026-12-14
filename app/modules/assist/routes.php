<?php
// 品茗远程协助（激活、下载与更新）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/assist/controllers/AssistAccessController.php';
require_once APP_DIR . '/modules/site/controllers/HomeController.php';
require_once APP_DIR . '/modules/assist/controllers/AssistApiController.php';
require_once APP_DIR . '/modules/assist/controllers/AssistUpdateController.php';
require_once APP_DIR . '/modules/assist/controllers/AssistTokenAdminController.php';

return [
    '/api/assist/access/bootstrap' => ['controller'=>'AssistAccessController','action'=>'bootstrap','method'=>'GET'],
    '/api/assist/access/login' => ['controller'=>'AssistAccessController','action'=>'login','method'=>'POST'],
    '/api/assist/access/logout' => ['controller'=>'AssistAccessController','action'=>'logout','method'=>'POST'],
    '/api/assist/access/status' => ['controller'=>'AssistAccessController','action'=>'status','method'=>'POST'],
    '/api/assist/access/activate' => ['controller'=>'AssistAccessController','action'=>'activate','method'=>'POST'],
    '/assist-activate' => ['controller'=>'AssistAccessController','action'=>'landing','method'=>'GET'],
    '/admin/assist-access' => ['controller'=>'AssistAccessController','action'=>'admin','method'=>'GET','middleware'=>'admin'],
    '/admin/assist-access/post' => ['controller'=>'AssistAccessController','action'=>'admin','method'=>'POST','middleware'=>'admin'],
    '/repair' => [
        'controller' => 'HomeController',
        'action' => 'repair',
        'method' => 'GET'
    ],
    '/repair-guide' => [
        'controller' => 'HomeController',
        'action' => 'repairGuide',
        'method' => 'GET'
    ],
    '/download-assist-setup' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistSetup',
        'method' => ['GET', 'HEAD']
    ],
    '/download-assist-portable' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistPortable',
        'method' => ['GET', 'HEAD']
    ],
    '/download-assist-beta' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistBeta',
        'method' => ['GET', 'HEAD']
    ],
        '/api/networks/{nwid}/ip-names' => [
            'controller' => 'AssistApiController',
            'action' => 'ipNames',
            'method' => 'GET'
        ],
        '/api/networks/{nwid}/enroll' => [
            'controller' => 'AssistApiController',
            'action' => 'enroll',
            'method' => 'POST'
        ],
        '/api/assist/latest' => [
            'controller' => 'AssistUpdateController',
            'action' => 'latest',
            'method' => 'GET'
        ],
        '/admin/assist-tokens' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assist-tokens/issue' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'issue',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/assist-tokens/revoke' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'revoke',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
];
