<?php
define('ROOT_DIR', dirname(dirname(__DIR__)));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');

require ROOT_DIR . '/vendor/autoload.php';
require_once DB_DIR . '/Connection.php';
require APP_DIR . '/common/helpers/Security.php';
require APP_DIR . '/common/helpers/Schema.php';
require APP_DIR . '/modules/mall/services/PlatformMallService.php';

use App\Helpers\Schema;
use App\Services\PlatformMallService;

$db = Connection::getInstance();
Schema::ensure($db);

$service = new PlatformMallService($db);
$count = $service->processPendingNodeAuthorizations();

echo '平台商城节点自动授权完成，本次授权: ' . $count . PHP_EOL;
