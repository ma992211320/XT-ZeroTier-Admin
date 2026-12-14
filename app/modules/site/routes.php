<?php
// 官网公开页与下载中心
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/site/controllers/PkgController.php';
require_once APP_DIR . '/modules/site/controllers/HomeController.php';

return [
    '/api/pkg/{name}' => ['controller'=>'PkgController','action'=>'download','method'=>'GET'],
    '/' => [
        'controller' => 'HomeController',
        'action' => 'index',
        'method' => 'GET'
    ],
    '/download-pkg' => [
        'controller' => 'HomeController',
        'action' => 'downloadPkg',
        'method' => 'GET'
    ],
    '/download' => [
        'controller' => 'HomeController',
        'action' => 'download',
        'method' => 'GET'
    ],
];
