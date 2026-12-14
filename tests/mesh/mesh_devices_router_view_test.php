<?php
// Render fixture for the admin 组网助手 page; no production DB used.
$stubDir = sys_get_temp_dir() . '/mesh-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
require APP_DIR . '/modules/mesh/services/MeshDeviceService.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0]; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => 'admin', 'name' => 'admin']];
$_SERVER['REQUEST_URI'] = '/admin/mesh-devices';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }

$latest = ['windows' => '1.2.0', 'linux' => '1.1.0'];
$commandNames = ['apply' => '立即检查', 'test' => '解锁测试', 'log' => '查看日志', 'update' => '检查更新'];
$csrfToken = 'tok';
$trafficBase = ['user_id' => 2, 'month' => date('Y-m'), 'unlimited' => false, 'quota' => 100 * 1073741824, 'used' => 30 * 1073741824, 'remaining' => 70 * 1073741824, 'allowed' => true, 'state' => 'available', 'active_plans' => 1, 'next_expires_at' => '2027-01-01 12:30:00', 'expires_at' => '2027-01-01 12:30:00', 'expired_at' => null, 'starts_at' => null, 'used_percent' => 30];
$devices = [
    ['node_id' => '2222222222', 'name' => '服务器<1>', 'os' => 'linux', 'version' => '1.1.0', 'hostname' => 'VM-EXAMPLE-ubuntu', 'account' => 'admin', 'email' => '',
     'online' => true, 'last_seen' => date('Y-m-d H:i:s'), 'can_cmd' => true,
     'traffic' => array_merge($trafficBase, ['user_id' => 1, 'unlimited' => true, 'quota' => 0, 'remaining' => null, 'state' => 'unlimited', 'active_plans' => 0, 'used_percent' => 0]),
     'status' => ['active' => true, 'mode' => 'smart', 'label' => '首尔', 'since' => '2026-10-24 21:18:33', 'error' => ''],
     'networks' => [['db_id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'is_exit' => false, 'exits' => [['id' => 5, 'label' => '首尔', 'ready' => true]],
        'chosen' => 5, 'mode' => 'smart', 'items' => [], 'state' => 'active', 'message' => '']]],
    ['node_id' => 'aabbcc0006', 'name' => '示例办公电脑', 'os' => 'windows', 'version' => '1.1.5', 'hostname' => '', 'account' => 'sample_owner', 'email' => 'm@example.test',
     'online' => false, 'last_seen' => '2026-10-24 10:00:00', 'can_cmd' => false, 'status' => null, 'traffic' => $trafficBase,
     'networks' => [['db_id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'is_exit' => false, 'exits' => [['id' => 5, 'label' => '首尔', 'ready' => true]],
        'chosen' => 0, 'mode' => '', 'items' => [], 'state' => '', 'message' => '']]],
];
foreach ($devices as &$device) { $device['user_id'] = $device['traffic']['user_id']; }
unset($device);
// 路由器卡片：一台本身是出口，一台走别的出口（分流不能选「指定网站」）
$devices[] = ['node_id' => 'aabbcc0007', 'user_id' => 2, 'name' => '示例分部', 'os' => 'router', 'version' => '1.0.9', 'hostname' => 'JDCloud AX1800 Pro', 'account' => 'sample_owner', 'email' => 'm@example.test',
    'online' => true, 'last_seen' => date('Y-m-d H:i:s'), 'can_cmd' => false, 'traffic' => $trafficBase, 'kind' => 'router', 'router_id' => 3,
    'status' => ['active' => false, 'error' => ''], 'exit_networks' => ['远程打印'], 'router_message' => '作为出口，为 0 台设备转发上网',
    'networks' => [['db_id' => 2, 'network_id' => '111111111144e6a9', 'name' => '远程打印', 'is_exit' => true, 'exits' => [], 'chosen' => 0, 'mode' => '', 'items' => [], 'state' => '', 'message' => '']]];
$devices[] = ['node_id' => 'aabbcc0008', 'user_id' => 2, 'name' => '示例公司路由器', 'os' => 'router', 'version' => '1.0.9', 'hostname' => 'JDCloud AX1800 Pro', 'account' => 'sample_owner', 'email' => 'm@example.test',
    'online' => true, 'last_seen' => date('Y-m-d H:i:s'), 'can_cmd' => false, 'traffic' => $trafficBase, 'kind' => 'router', 'router_id' => 1,
    'status' => ['active' => true, 'label' => '首尔', 'mode' => 'smart', 'since' => '', 'error' => ''], 'exit_networks' => [], 'router_message' => '',
    'networks' => [['db_id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'is_exit' => false, 'exits' => [['id' => 5, 'label' => '首尔', 'ready' => true]],
        'chosen' => 5, 'mode' => '', 'items' => [], 'state' => 'active', 'message' => '']]];
ob_start(); include APP_DIR . '/modules/mesh/views/admin/mesh_devices.php'; $html = ob_get_clean();
libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); $x = new DOMXPath($d);
$card = fn($node) => $x->query('//article[@data-device="' . $node . '"]')->item(0);
check($x->query('//section[@data-account-group]')->length === 2 && $x->query('//section[@data-account-group="2"]//article[@data-device]')->length === 3, 'same-account computer and routers should share one group');
check($x->query('//section[@data-account-group="2"]//*[@data-account-count]')->item(0)->textContent === '3 台设备' && $x->query('//section[@data-account-group="2"]//*[@data-account-online]')->item(0)->textContent === '2', 'account device/online totals incorrect');
$exitCard = $card('aabbcc0007');
check($exitCard && $exitCard->getAttribute('data-os') === 'router', 'router card missing');
check(str_contains($exitCard->textContent, '本机是出口') && str_contains($exitCard->textContent, '为 0 台设备转发上网') && str_contains($exitCard->textContent, '路由器 插件 · v1.0.9'), 'router exit info missing');
check($x->query('.//button[@data-cmd]', $exitCard)->length === 0 && $x->query('.//a[@href="/admin/routers"]', $exitCard)->length === 1, 'router should link to router management instead of commands');
$useCard = $card('aabbcc0008');
check($x->query('.//select[@data-choose]/option[@value="1:5" and @selected]', $useCard)->length === 1, 'router exit select missing');
check($x->query('.//select[@data-mode]/option[@value="list"]', $useCard)->length === 0 && $x->query('.//select[@data-mode]/option[@value="smart"]', $useCard)->length === 1, 'router mode options wrong');
check(!str_contains($useCard->textContent, '启用于'), 'router without since should not show 启用于');
check($x->query('//select[@id="mdOsFilter"]/option[@value="router"]')->length === 1, 'router filter option missing');
check(str_contains($html, 'd.note ||'), 'live note for routers missing');
if (in_array('--html', $argv, true)) { echo $html; }
else { echo "PASS: computers and routers grouped by account with totals, exit role card, router management link, exit/mode selects without 指定网站, OS filter\n"; }
