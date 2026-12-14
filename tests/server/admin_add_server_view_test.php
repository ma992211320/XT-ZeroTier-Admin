<?php
// Render fixture for the admin add-server page (controller or controller + exit); no production DB used.
$stubDir = sys_get_temp_dir() . '/exit-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员', 'name' => '测试管理员', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/add-server';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

$csrfToken = 'tok'; $panelIps = ['203.0.113.10']; $defaultServerName = '新服务器-202610240900';
$exitNetworkOptions = [
    ['id' => 1, 'name' => '品茗<网络锁>', 'network_id' => '1111111111000001', 'server_name' => '网络锁服务器', 'username' => 'sample_owner'],
    ['id' => 2, 'name' => '远程打印', 'network_id' => '111111111144e6a9', 'server_name' => '网络锁服务器', 'username' => 'sample_owner'],
];
$_GET['exit_network'] = '2';
ob_start(); include APP_DIR . '/modules/server/views/admin/add_server.php'; $html = ob_get_clean();
$x = dom($html);
check($x->query('//input[@name="purpose" and @value="exit" and @checked]')->length === 1, 'preset exit network should pick exit purpose');
check($x->query('//input[@name="exit_network_ids[]" and @value="2" and @checked]')->length === 1 && $x->query('//input[@name="exit_network_ids[]" and @value="1" and @checked]')->length === 0, 'preset network not checked');
check(str_contains($html, '品茗&lt;网络锁&gt;') && !str_contains($html, '品茗<网络锁>'), 'network name not escaped');
preg_match_all('#<script>(.*?)</script>#s', $html, $m);
$js = implode("\n", $m[1]);
check(str_contains($js, "body.set('purpose', purpose())") && str_contains($js, 'exit_network_ids[]'), 'purpose not posted');
$file = tempnam(sys_get_temp_dir(), 'addsrv'); file_put_contents($file, $js);
exec('node -e ' . escapeshellarg('new Function(require("fs").readFileSync(process.argv[1],"utf8"))') . ' ' . escapeshellarg($file) . ' 2>&1', $out, $code);
unlink($file);
check($code === 0, 'add-server script has a syntax error: ' . implode("\n", $out));
echo "PASS: add-server page offers controller or controller + exit, preset network, escaping, valid script\n";
