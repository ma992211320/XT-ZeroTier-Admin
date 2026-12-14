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

$repairFixture = in_array('--repair-html', $argv, true);
$latest = ['windows' => '1.2.0', 'linux' => $repairFixture ? '1.1.4' : '1.1.0'];
$commandNames = ['apply' => '立即检查', 'test' => '解锁测试', 'log' => '查看日志', 'update' => '检查更新'];
$csrfToken = 'tok';
$trafficBase = ['user_id' => 2, 'month' => date('Y-m'), 'unlimited' => false, 'quota' => 100 * 1073741824, 'used' => 30 * 1073741824, 'remaining' => 70 * 1073741824, 'allowed' => true, 'state' => 'available', 'active_plans' => 1, 'next_expires_at' => '2027-01-01 12:30:00', 'expires_at' => '2027-01-01 12:30:00', 'expired_at' => null, 'starts_at' => null, 'used_percent' => 30];
$devices = [
    ['node_id' => '2222222222', 'user_id' => 1, 'name' => '服务器<1>', 'os' => 'linux', 'version' => $repairFixture ? '1.1.4' : '1.1.0', 'hostname' => 'VM-EXAMPLE-ubuntu', 'account' => 'admin <测试>', 'email' => '',
     'online' => true, 'last_seen' => date('Y-m-d H:i:s'), 'can_cmd' => true,
     'traffic' => array_merge($trafficBase, ['user_id' => 1, 'unlimited' => true, 'quota' => 0, 'remaining' => null, 'state' => 'unlimited', 'active_plans' => 0, 'used_percent' => 0]),
     'status' => ['active' => true, 'mode' => 'smart', 'label' => '首尔', 'since' => '2026-10-24 21:18:33', 'error' => ''],
     'networks' => [['db_id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'is_exit' => false, 'exits' => [['id' => 5, 'label' => '首尔', 'ready' => true]],
        'chosen' => 5, 'mode' => 'smart', 'items' => [], 'state' => 'active', 'message' => '']]],
    ['node_id' => 'aabbcc0006', 'user_id' => 2, 'name' => '示例办公电脑', 'os' => 'windows', 'version' => '1.1.5', 'hostname' => '', 'account' => 'sample_owner', 'email' => 'm@example.test',
     'online' => false, 'last_seen' => '2026-10-24 10:00:00', 'can_cmd' => false, 'status' => null, 'traffic' => $trafficBase,
     'networks' => [['db_id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'is_exit' => false, 'exits' => [['id' => 5, 'label' => '首尔', 'ready' => true]],
        'chosen' => 0, 'mode' => '', 'items' => [], 'state' => '', 'message' => '']]],
];
ob_start(); include APP_DIR . '/modules/mesh/views/admin/mesh_devices.php'; $html = ob_get_clean();
libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); $x = new DOMXPath($d);
check(!str_contains($html, '服务器<1>') && str_contains($html, '服务器&lt;1&gt;'), 'device name not escaped');
check($x->query('//button[@data-cmd="test" and @data-node="2222222222" and not(@disabled)]')->length === 1, 'command button missing for new client');
check($x->query('//button[@data-node="aabbcc0006" and @disabled]')->length === 5, 'old client commands and uninstall should be disabled');
foreach (['diagnose', 'repair-proxy', 'proxy-off'] as $type) {
    check($x->query('//article[@data-os="linux"]//button[@data-cmd="' . $type . '" and ' . ($repairFixture ? 'not(@disabled)' : '@disabled') . ']')->length === 1, 'wrong Linux version gate for action: ' . $type);
}
check($x->query('//article[@data-os="windows"]//button[@data-cmd="repair-proxy"]')->length === 0, 'Linux repair exposed on Windows');
check(str_contains($html, '保留 Claude 会话') && ($repairFixture || str_contains($html, '需要 XTMesh 1.1.4')), 'repair scope or version guidance missing');
check(str_contains($html, '可更新到 1.2.0') && !str_contains($html, '可更新到 1.1.0'), 'update badge wrong');
check($x->query('//select[@data-choose and @data-node="2222222222"]/option[@value="1:5" and @selected]')->length === 1, 'exit select wrong');
check($x->query('//select[@data-mode and @data-node="2222222222"]/option[@value="smart" and @selected]')->length === 1, 'mode select wrong');
check($x->query('//select[@data-mode and @data-node="aabbcc0006"]')->length === 0, 'mode select without exit');
check(str_contains($html, '/admin/mesh-devices/command') && str_contains($html, '旧版本不回报状态'), 'scripts or old status text missing');
check(str_contains($html, '组网助手') && str_contains($html, 'href="/admin/mesh-devices"'), 'nav entry missing');
check($x->query('//article[@data-device]')->length === 2, 'device cards missing');
check($x->query('//section[@data-account-group]')->length === 2, 'devices not grouped by account');
check($x->query('//section[@data-account-group="1"]//article[@data-device="2222222222"]')->length === 1 && $x->query('//section[@data-account-group="2"]//article[@data-device="aabbcc0006"]')->length === 1, 'device in wrong account group');
check($x->query('//section[@data-account-group="2"]//header[contains(@class,"md-owner-head")]')->item(0)->textContent !== '' && str_contains($html, 'm@example.test'), 'account heading missing');
check(str_contains($html, 'admin &lt;测试&gt;') && !str_contains($html, 'admin <测试>'), 'group account name not escaped');
check($x->query('//section[@data-account-group="1"]//a[@href="/admin/edit-user/1"]')->length === 1, 'account management link missing');
check($x->query('//link[contains(@href, "/design-system/mesh-devices.css")]')->length === 1, 'page styles missing');
check($x->query('//button[@data-filter and @aria-pressed]')->length === 4, 'status filters missing');
check($x->query('//input[@id="mdSearch" and @type="search"]')->length === 1 && $x->query('//select[@id="mdOsFilter"]')->length === 1, 'search or OS filter missing');
check($x->query('//select[@id="mdOsFilter"]/option[@value="macos"]')->length === 1, 'macOS filter missing');
check($x->query('//*[@id="mdNoResults" and @hidden]')->length === 1, 'empty search state not initially hidden');
check($x->query('//article[@data-device="2222222222"]//section[@aria-label="出口实测延迟"]')->length === 1, 'per-device latency section missing');
check($x->query('//article[@data-device="aabbcc0006"]//*[@data-traffic-field="quota" and text()="100 GB"]')->length === 1, 'monthly traffic quota missing');
check($x->query('//article[@data-device="aabbcc0006"]//*[@data-traffic-field="remaining" and text()="70 GB"]')->length === 1, 'remaining account traffic wrong');
check(str_contains($html, '2027-01-01 12:30') && str_contains($html, '每月 1 号重置用量'), 'expiry or monthly reset note missing');
check($x->query('//a[@data-traffic-link and @href="/admin/user-exit-traffic/2"]')->length === 1, 'manage traffic link missing');
check($x->query('//article[@data-device="2222222222"]//*[@data-traffic-progress and @hidden]')->length === 1 && str_contains($html, '长期有效'), 'unlimited account shown as exhausted');
foreach ([
    [array_merge($trafficBase, ['active_plans' => 2, 'next_expires_at' => '2026-11-01 00:00:00']), ['最近一笔到期', '2026-11-01 00:00', '最晚结束于 2027-01-01 12:30']],
    [array_merge($trafficBase, ['state' => 'expired', 'quota' => 0, 'remaining' => 0, 'active_plans' => 0, 'expired_at' => '2026-10-01 12:00:00']), ['套餐已到期', '2026-10-01 12:00']],
    [array_merge($trafficBase, ['state' => 'pending', 'quota' => 0, 'remaining' => 0, 'active_plans' => 0, 'starts_at' => '2026-11-01 00:00:00']), ['尚未生效', '将于 2026-11-01 00:00 开始生效']],
    [array_merge($trafficBase, ['state' => 'none', 'quota' => 0, 'remaining' => 0, 'active_plans' => 0]), ['未开通套餐', '暂无有效的服务器出口流量套餐']],
    [null, ['账号信息不可用', '账号未关联或已删除']],
] as [$trafficFixture, $texts]) {
    $d = ['account' => '<script>account</script>', 'traffic' => $trafficFixture];
    ob_start(); include APP_DIR . '/modules/mesh/views/admin/mesh_device_traffic.php'; $partial = ob_get_clean();
    foreach ($texts as $text) { check(str_contains($partial, $text), 'traffic state missing text: ' . $text); }
    check(!str_contains($partial, '<script>account</script>') && str_contains($partial, '&lt;script&gt;'), 'traffic account name not escaped');
}
if ($repairFixture || in_array('--html', $argv, true)) { echo $html; }
else { echo "PASS: account groups, device cards and filters, safe account quota/remaining/expiry display, unlimited and expired/pending/multiple plans, traffic management links, existing exit/command controls\n"; }
