<?php
// 运行数据库结构补丁（用户层级 + 网络生命周期）

define('ROOT_DIR', dirname(dirname(__DIR__)));
define('DB_DIR', ROOT_DIR . '/db');

require_once DB_DIR . '/Connection.php';
require_once ROOT_DIR . '/app/common/helpers/Schema.php';
require_once ROOT_DIR . '/app/modules/account/helpers/UserHierarchy.php';

use App\Helpers\Schema;
use App\Helpers\UserHierarchy;

$db = Connection::getInstance();
Schema::ensure($db, true);

$subadmins = $db->fetchAll("SELECT id FROM users WHERE role = 'subadmin'");
foreach ($subadmins as $subadmin) {
    UserHierarchy::ensureSubadminInviteCode($db, $subadmin['id']);
}

echo "Schema migration completed. Subadmin invite codes ensured: " . count($subadmins) . PHP_EOL;
