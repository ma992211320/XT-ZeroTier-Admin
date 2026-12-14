<?php
// 定时任务入口
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/cron/controllers/CronController.php';

return [
    '/cron/run' => [
        'controller' => 'CronController',
        'action' => 'run',
        'method' => 'GET'
    ],
];
