<?php
// USB 锁远程
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';

return [
        '/api/desktop/usb/report' => [
            'controller' => 'DesktopApiController',
            'action' => 'usbReport',
            'method' => 'POST'
        ],
        '/api/desktop/usb/forget' => [
            'controller' => 'DesktopApiController',
            'action' => 'usbForget',
            'method' => 'POST'
        ],
];
