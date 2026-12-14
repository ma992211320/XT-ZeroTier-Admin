<?php
// 远程打印计费
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/print/controllers/PrintBillingController.php';
require_once APP_DIR . '/modules/site/controllers/HomeController.php';

return [
    '/api/print-billing/register' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/access' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/authorize' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/reserve' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/start' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/finish' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/account' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/share_access' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/owner_users' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/owner_jobs' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/admin/print-billing' => ['controller'=>'PrintBillingController','action'=>'admin','method'=>'GET','middleware'=>'admin'],
    '/admin/print-billing/settings' => ['controller'=>'PrintBillingController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/admin/print-billing/resolve' => ['controller'=>'PrintBillingController','action'=>'resolve','method'=>'POST','middleware'=>'admin'],
    '/user/print-billing' => ['controller'=>'PrintBillingController','action'=>'user','method'=>'GET','middleware'=>'auth'],
    '/printer' => [
        'controller' => 'HomeController',
        'action' => 'printer',
        'method' => 'GET'
    ],
    '/printer-guide' => [
        'controller' => 'HomeController',
        'action' => 'printerGuide',
        'method' => 'GET'
    ],
];
