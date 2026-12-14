<?php
// 后台框架（仪表盘、全局设置、搜索）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/admin/controllers/SettingsAdminController.php';
require_once APP_DIR . '/modules/admin/controllers/AdminController.php';
require_once APP_DIR . '/modules/admin/controllers/AdminSearchController.php';

return [
    '/admin/settings/router-ai/save' => ['controller'=>'SettingsAdminController','action'=>'routerAiSave','method'=>'POST','middleware'=>'admin'],
    '/admin/settings/mail/save' => ['controller'=>'SettingsAdminController','action'=>'mailSave','method'=>'POST','middleware'=>'admin'],
    '/admin/settings/mail/test' => ['controller'=>'SettingsAdminController','action'=>'mailTest','method'=>'POST','middleware'=>'admin'],
    '/admin/dashboard' => [
        'controller' => 'AdminController',
        'action' => 'dashboard',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/dashboard/network-stats' => [
        'controller' => 'AdminController',
        'action' => 'dashboardNetworkStats',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/settings' => [
        'controller' => 'SettingsAdminController',
        'action' => 'settings',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
        '/admin/settings/post' => [
            'controller' => 'SettingsAdminController',
            'action' => 'settingsPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/search' => [
            'controller' => 'AdminSearchController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/cron-notification' => [
            'controller' => 'AdminController',
            'action' => 'cronNotification',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
];
