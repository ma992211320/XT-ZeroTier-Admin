<?php
// XT 监控助手
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/router/controllers/RouterController.php';

return [
    '/api/monitor/channel/{action}' => ['controller'=>'RouterController','action'=>'monitorChannel','method'=>'POST'],
    '/api/monitor/routers' => ['controller'=>'RouterController','action'=>'monitorRouters','method'=>'GET'],
    '/api/monitor/discover' => ['controller'=>'RouterController','action'=>'monitorDiscover','method'=>'POST'],
];
