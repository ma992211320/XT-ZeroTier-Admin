<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
// Render fixture for the admin edit-server page: controller + exit, and legacy exit-only; no production DB used.
$stubDir = sys_get_temp_dir() . '/exit-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员', 'name' => '测试管理员', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/edit-server/7';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

$csrfToken = 'tok'; $panelIps = ['203.0.113.10']; $panelIpExample = '203.0.113.10'; $serverNetworks = []; $serverMetric = null;
$exitRoles = [['state' => 'active', 'message' => '', 'zt_ip' => '192.168.42.243', 'network_db_id' => 1, 'name' => '品茗网络锁', 'network_id' => '1111111111000001', 'moon_id' => '1111111111']];
$render = function ($server) use ($csrfToken, $panelIps, $panelIpExample, $serverNetworks, $serverMetric, $exitRoles) {
    ob_start(); include APP_DIR . '/modules/server/views/admin/edit_server.php'; return ob_get_clean();
};
// 新版：控制器 + 出口
$html = $render(['id' => 7, 'name' => '首尔', 'ip' => '203.0.113.11', 'port' => 9993, 'api_token' => 'secret-token', 'status' => 'active', 'role' => 'controller', 'zt_node' => 'aabbcc0005', 'remark' => '', 'created_at' => '2026-10-24', 'updated_at' => '2026-10-24']);
$x = dom($html);
check($x->query('//input[@id="api_token" and @value="" and @autocomplete="new-password" and not(@required)]')->length === 1, 'controller token field must preserve the saved token when blank');
check(!str_contains($html, 'secret-token'), 'saved token must not be rendered into the page');
check(str_contains($html, '>出口</h2>') && str_contains($html, '品茗网络锁') && str_contains($html, '1111111111') && str_contains($html, '转发中'), 'exit networks not shown for controller + exit server');
check(str_contains($html, '怎么拿到 API 令牌'), 'token guide missing for controller');
echo "PASS: edit-server page shows token and exit networks for controller + exit server\n";
