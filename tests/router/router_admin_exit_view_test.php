<?php
// Render the live admin template with fixtures; no production DB or devices used.
define('APP_DIR', dirname(__DIR__, 2) . '/app');
define('DB_DIR', dirname(__DIR__, 2) . '/db');
require APP_DIR . '/modules/router/services/RouterService.php';
class Connection {
    public static function getInstance() { return new self; }
    public function fetchOne($sql, $params = []) { return ['c' => 0]; }
}
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员']];
$_SERVER['REQUEST_URI'] = '/admin/routers';
$csrfToken = 'router-exit-fixture-token';
$network = ['id' => 12, 'network_id' => '1234567890123456', 'name' => '办公 <网络>', 'expiry_date' => null, 'lifecycle_status' => 'active'];
$device = ['id' => 7, 'user_id' => 1, 'name' => '办公室 <路由器>', 'address' => 'abcdef1234',
    'config_json' => json_encode(['mode' => 'main', 'networks' => [$network['network_id']]]),
    'status_json' => '{"version":"1.0.9","networks":[]}', 'revoked_at' => null,
    'last_seen_at' => date('Y-m-d H:i:s'), 'applied_rev' => 2, 'config_rev' => 2];
$devices = [$device];
$networks = [7 => [$network]];
$routerExits = [];
$case = getenv('ROUTER_EXIT_VIEW_CASE') ?: 'off';
if ($case === 'on' || $case === 'stale' || $case === 'old_on') {
    $routerExits[7][$network['network_id']] = ['network_db_id' => 12, 'network_name' => $network['name'], 'state' => 'error', 'message' => '<转发失败>'];
}
if ($case === 'stale') { $networks[7] = []; }
if ($case === 'unconnected') { $devices[0]['config_json'] = '{"mode":"main","networks":[]}'; }
if ($case === 'expired') { $networks[7][0]['expiry_date'] = '2000-01-01'; }
if ($case === 'old' || $case === 'old_on') { $devices[0]['status_json'] = '{"version":"1.0.6","networks":[]}'; }
if ($case === 'revoked') { $devices[0]['revoked_at'] = '2026-10-25 00:00:00'; }
if ($case === 'empty') { $networks[7] = []; }
ob_start(); include APP_DIR . '/modules/router/views/admin/routers.php'; $html = ob_get_clean();
libxml_use_internal_errors(true);
$dom = new DOMDocument(); $dom->loadHTML('<?xml encoding="UTF-8">' . $html); $x = new DOMXPath($dom);
function verifyExitView($condition, $message) { if (!$condition) { throw new RuntimeException($message); } }
verifyExitView(!str_contains($html, '办公室 <路由器>') && str_contains($html, '办公室 &lt;路由器&gt;'), 'router name escaping lost');
verifyExitView($x->query('//form[@action="/admin/routers/save"]//input[@name="csrf_token" and @value="router-exit-fixture-token"]')->length === 1, 'CSRF token unavailable to exit control');
verifyExitView($x->query('//article[@id="router-7"]//*[@id="kr-exit-summary-7"]')->length === 1 && $x->query('//dialog[@id="kr-detail-7"]//form[@action="/admin/routers/save"]')->length === 1, 'router card or settings dialog missing');
if ($case === 'empty') {
    verifyExitView($x->query('//button[@role="switch"]')->length === 0 && str_contains($html, '请先为该账号分配网络'), 'empty state missing');
} else {
    $switch = $x->query('//button[@role="switch" and @data-network-id="12" and @data-member-id="abcdef1234"]');
    verifyExitView($switch->length === 1, 'exit switch not scoped to correct network and router');
    $on = in_array($case, ['on', 'stale', 'old_on'], true);
    verifyExitView($switch->item(0)->getAttribute('aria-checked') === ($on ? 'true' : 'false'), 'saved exit state not reflected');
    verifyExitView($switch->item(0)->hasAttribute('disabled') === in_array($case, ['unconnected', 'expired', 'old', 'revoked'], true), 'switch enabled for unusable network/device or cannot disable existing exit');
    verifyExitView(str_contains($html, '办公 &lt;网络&gt;') && !str_contains($html, '<转发失败>'), 'network/exit message escaping lost');
    if ($on) { verifyExitView(str_contains($html, '异常：&lt;转发失败&gt;') && str_contains($html, '已开启 1 个网络'), 'exit state or summary missing'); }
}
if (in_array('--html', $argv, true)) { echo $html; }
else { echo "PASS: admin router exit view ($case), scoped switches, state, eligibility and escaping\n"; }
