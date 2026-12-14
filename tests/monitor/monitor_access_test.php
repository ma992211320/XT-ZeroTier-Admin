<?php
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/monitor/services/MonitorAccess.php';

use App\Helpers\DesktopApiException;
use App\Services\MonitorAccess;

const VALID = 'aaaaaaaaaaaaaaaa';
const EXPIRED = 'bbbbbbbbbbbbbbbb';
const OTHER = 'cccccccccccccccc';
const PENDING = 'dddddddddddddddd';

function check($value, string $message): void
{
    if (!$value) {
        throw new RuntimeException($message);
    }
}

$db = new class {
    public $enabled = true;

    public function fetchOne($sql, $params = [])
    {
        if (strpos($sql, 'box_apps') !== false) {
            return ['app_key' => 'monitor', 'is_active' => $this->enabled, 'access' => 'public'];
        }
        check($params === [7], 'unexpected account in service gate');
        return ['id' => 7, 'role' => 'user'];
    }

    public function fetchAll($sql, $params = [])
    {
        if (strpos($sql, 'FROM networks') !== false) {
            check($params === [7, 7], 'unscoped account network query');
            return [
                ['network_id' => VALID, 'name' => '用户 1 的现场'],
                ['network_id' => EXPIRED, 'name' => '已到期', 'expiry_date' => '2000-01-01'],
                ['network_id' => PENDING, 'name' => '未授权现场'],
            ];
        }
        if (strpos($sql, 'router_network_access') !== false) {
            check($params === [11], 'unscoped router authorization query');
            return [['network_id' => VALID], ['network_id' => EXPIRED], ['network_id' => OTHER]];
        }
        check($params === [7] && strpos($sql, 'revoked_at IS NULL') !== false, 'unscoped router list');
        $statuses = array_map(static function ($id) {
            return ['id' => $id, 'status' => 'OK', 'ip' => '192.168.1.10/24'];
        }, [VALID, EXPIRED, OTHER, PENDING]);
        return [[
            'id' => 11, 'name' => '现场路由器', 'last_seen_at' => date('Y-m-d H:i:s'),
            'config_json' => json_encode(['networks' => [VALID, EXPIRED, OTHER, PENDING]]),
            'status_json' => json_encode(['version' => '1.1.14', 'networks' => $statuses]),
        ]];
    }
};

$access = new MonitorAccess($db, 7);
$access->requireRemoteService();
$routers = $access->routers(MonitorAccess::connectedNetworks(VALID . ',' . EXPIRED . ',' . OTHER . ',' . PENDING));
check(count($routers) === 1 && $routers[0]['online'] && $routers[0]['onvif'], 'authorized online router missing');
check($routers[0]['networks'] === [['id' => VALID, 'name' => '用户 1 的现场']], 'unauthorized or expired network leaked');
check($access->routers([OTHER]) === [], 'cross-account network leaked');
check($access->routers([]) === [], 'empty connected set must not search');
check(count($access->routers(null)) === 1, 'legacy client compatibility lost');
check(MonitorAccess::connectedNetworks('') === [], 'empty network filter lost');
try {
    MonitorAccess::connectedNetworks('bad');
    throw new RuntimeException('invalid network accepted');
} catch (DesktopApiException $error) {
    check($error->httpStatus === 400, 'invalid network got wrong status');
}
$db->enabled = false;
try {
    $access->requireRemoteService();
    throw new RuntimeException('disabled monitoring service accepted');
} catch (DesktopApiException $error) {
    check($error->httpStatus === 403, 'disabled service got wrong status');
}
echo "monitor access tests passed\n";
