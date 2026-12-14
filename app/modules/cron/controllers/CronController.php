<?php
/**
 * 计划任务 HTTP 入口。须带 token，不走管理员登录。
 * 模块：定时任务。
 */
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/cron/helpers/CronToken.php';
require_once APP_DIR . '/modules/cron/services/CronRunner.php';

use App\Helpers\Schema;
use App\Helpers\CronToken;
use App\Services\CronRunner;

class CronController
{
    /**
     * GET /cron/run?job=frequent|hourly&token=...
     *
     * @return void
     */
    public function run()
    {
        header('Cache-Control: no-store, no-cache, must-revalidate');
        header('Content-Type: application/json; charset=utf-8');

        $db = Connection::getInstance();
        Schema::ensure($db);

        $token = isset($_GET['token']) ? (string) $_GET['token'] : '';
        if (!CronToken::check($db, $token)) {
            http_response_code(403);
            echo json_encode(['ok' => false, 'message' => '令牌无效'], JSON_UNESCAPED_UNICODE);
            exit;
        }

        $job = isset($_GET['job']) ? (string) $_GET['job'] : '';
        $runner = new CronRunner($db);
        $result = $runner->run($job);
        http_response_code(!empty($result['ok']) ? 200 : 400);
        echo json_encode(['ok' => !empty($result['ok']), 'data' => $result], JSON_UNESCAPED_UNICODE);
        exit;
    }
}
