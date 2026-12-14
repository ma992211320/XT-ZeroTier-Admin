<?php
// 网络生命周期：到期停授权 + 7 天宽限期后 API 真删

define('ROOT_DIR', dirname(dirname(__DIR__)));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');

require ROOT_DIR . '/vendor/autoload.php';
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';

use App\Helpers\NetworkLifecycle;
use App\Helpers\Security;

$db = Connection::getInstance();
$summary = NetworkLifecycle::run($db);

echo '网络生命周期检查完成。过期处理: ' . $summary['expired'] . '，注销: ' . $summary['deleted'] . '，错误: ' . $summary['errors'] . PHP_EOL;
Security::log('网络生命周期检查完成: ' . json_encode($summary), 'info');
