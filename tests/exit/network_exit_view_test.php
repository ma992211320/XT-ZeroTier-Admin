<?php
// Render fixture for the exit column on admin and user network detail pages; no production DB used.
$stubDir = sys_get_temp_dir() . '/exit-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员', 'name' => '测试管理员', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/network-detail/1';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

$network = ['id' => 1, 'network_id' => '1111111111000001', 'name' => '品茗网络锁', 'username' => 'sample_owner', 'server_id' => 2, 'user_id' => 1, 'lifecycle_status' => 'active', 'zt_status' => ['name' => 'x'], 'moon_id' => '', 'api_url' => '', 'api_key' => '', 'expiry_date' => null, 'seat_limit' => null];
$networkUsers = []; $serverInfo = null; $ztStatus = ['name' => 'x'];
$members = [
    ['nodeId' => '1111111111', 'name' => '服务器', 'authorized' => true, 'isController' => true, 'online' => true, 'ipAssignments' => ['192.168.42.62']],
    ['nodeId' => 'aabbcc0006', 'name' => '示例办公区电脑', 'authorized' => true, 'online' => true, 'ipAssignments' => ['192.168.42.17']],
    ['nodeId' => 'aabbcc000a', 'name' => '示例办公区路由器', 'authorized' => true, 'online' => true, 'ipAssignments' => ['192.168.42.128']],
];
$exits = [['id' => 5, 'network_id' => '1111111111000001', 'member_id' => '1111111111', 'label' => '腾讯云 <203.0.113.10>', 'zt_ip' => '192.168.42.62', 'subnet' => '192.168.42.0/24', 'state' => 'active', 'message' => '']];
$exitChoices = ['aabbcc0006' => ['member_id' => 'aabbcc0006', 'exit_id' => 5, 'state' => 'pending', 'message' => '', 'mode' => 'list', 'items' => '["chatgpt.com","github.com"]']];
$exitCandidates = ['1111111111' => 'server', 'aabbcc000a' => 'router'];
$exitTraffic = ['aabbcc0006' => ['up' => 1536, 'down' => 5368709120]];

ob_start(); include APP_DIR . '/modules/network/views/admin/network_detail.php'; $html = ob_get_clean();
$x = dom($html);
check(!str_contains($html, '腾讯云 <43') && str_contains($html, '腾讯云 &lt;203.0.113.10&gt;'), 'exit label not escaped');
check($x->query('//button[@data-exit-mark="0" and @data-member-id="1111111111"]')->length === 1, 'exit member lacks cancel button');
check($x->query('//button[@data-exit-mark="1" and @data-member-id="aabbcc000a"]')->length === 1, 'router candidate lacks mark button');
check($x->query('//button[@data-exit-mark="1" and @data-member-id="aabbcc0006"]')->length === 0, 'Windows member must not be markable');
check($x->query('//select[@data-member-id="aabbcc0006"]/option[@value="5" and @selected]')->length === 1, 'chosen exit not selected');
check($x->query('//select[@data-member-id="1111111111"]')->length === 0, 'exit member must not choose itself');
check(str_contains($html, '/admin/network-exit/mark') && str_contains($html, '/user/network-exit/choose'), 'exit scripts missing');
check(str_contains($html, '本月 ↑1.5 KB ↓5 GB'), 'admin page monthly traffic missing');
check($x->query('//button[@id="linuxAddBtn"]')->length === 1 && $x->query('//dialog[@id="linuxDialog"]')->length === 1 && str_contains($html, '/admin/network-exit/linux-enroll'), 'add Linux device dialog missing');
check($x->query('//select[@data-exit-mode and @data-member-id="aabbcc0006" and @data-items="chatgpt.com github.com"]/option[@value="list" and @selected]')->length === 1, 'split mode select missing or not showing saved mode');
check($x->query('//select[@data-exit-mode and @data-member-id="aabbcc000a"]')->length === 0, 'mode select shown for a member without an exit');
check($x->query('//button[@id="exitAddBtn"]')->length === 1 && $x->query('//dialog[@id="exitDialog"]')->length === 1 && str_contains($html, '/admin/network-exit/enroll'), 'add exit server dialog missing');

$_SESSION['user']['role'] = 'subadmin'; $_SERVER['REQUEST_URI'] = '/user/network-detail/1';
$csrfToken = App\Helpers\Security::generateCsrfToken(); $apiError = ''; $canRenew = false; $renewProducts = [];
$members = array_slice($members, 1);
ob_start(); include APP_DIR . '/modules/network/views/user/network_detail.php'; $html = ob_get_clean();
$x = dom($html);
check($x->query('//select[contains(@class,"js-exit") and @data-member-id="aabbcc0006"]/option[@value="5" and @selected]')->length === 1, 'user page exit select missing');
check(str_contains($html, '等待客户端生效'), 'user page choice state missing');
check(str_contains($html, '本月 ↑1.5 KB ↓5 GB'), 'user page monthly traffic missing');
check($x->query('//button[@data-exit-mark]')->length === 0, 'user page must not offer marking exits');

echo "PASS: exit column renders on admin and user network detail with escaping, mark only for candidates, selection state\n";
