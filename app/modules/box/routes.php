<?php
// XT 盒子与软件中心
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/box/controllers/BoxApiController.php';
require_once APP_DIR . '/modules/box/controllers/BoxAppAdminController.php';

return [
    '/api/box/catalog' => ['controller'=>'BoxApiController','action'=>'catalog','method'=>'GET'],
    '/api/box/download' => ['controller'=>'BoxApiController','action'=>'download','method'=>'GET'],
    '/api/box/profile' => ['controller'=>'BoxApiController','action'=>'profile','method'=>'GET'],
    '/api/box/handoff' => ['controller'=>'BoxApiController','action'=>'handoff','method'=>'POST'],
    '/api/box/membership/buy' => ['controller'=>'BoxApiController','action'=>'membershipBuy','method'=>'POST'],
    '/admin/box-apps' => ['controller'=>'BoxAppAdminController','action'=>'index','method'=>'GET','middleware'=>'admin'],
    '/admin/box-apps/save' => ['controller'=>'BoxAppAdminController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/admin/box-apps/delete' => ['controller'=>'BoxAppAdminController','action'=>'delete','method'=>'POST','middleware'=>'admin'],
];
