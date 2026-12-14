<?php
// XT 远程（设备登记，受开关控制）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

$routes = [];

require_once APP_DIR . '/modules/remote/helpers/RemoteAccountRollout.php';
if (App\Helpers\RemoteAccountRollout::enabled()) {
    require_once APP_DIR . '/modules/remote/controllers/RemoteAccountApiController.php';
    foreach (['devices' => 'GET', 'challenge' => 'POST', 'enroll' => 'POST', 'rename' => 'POST'] as $action => $method) {
        $routes['/api/box/remote/' . $action] = [
            'controller' => 'RemoteAccountApiController',
            'action' => $action,
            'method' => $method,
        ];
    }
}

return $routes;
