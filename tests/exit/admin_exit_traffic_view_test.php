<?php
// Render fixture for the admin per-account exit traffic plan page; no production DB used.
$stubDir = sys_get_temp_dir() . '/exit-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员', 'name' => '测试管理员', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/user-exit-traffic/5';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

// 后台：账号出口流量套餐页
$user = ['id' => 5, 'username' => 'u<5>', 'email' => 'u5@example.test', 'role' => 'user'];
$allowance = ['unlimited' => false, 'quota' => 1073741824 * 100, 'used' => 1073741824 * 30, 'expires_at' => '2027-01-01 00:00:00', 'allowed' => true];
$nodes = [['member_id' => 'aabbcc0006', 'updated_at' => '2026-10-24 01:00:00']];
$csrfToken = 'traffic-view-test-token';
$plans = [
    ['id' => 9, 'order_id' => null, 'product_name' => null, 'granted_by_name' => 'root', 'note' => '补偿<x>', 'monthly_bytes' => 1073741824 * 100, 'starts_at' => '2026-10-24 01:00:00', 'expires_at' => '2027-01-01 00:00:00', 'voided_at' => null, 'status' => 'active'],
    ['id' => 8, 'order_id' => 77, 'product_name' => '流量包', 'granted_by_name' => null, 'note' => '', 'monthly_bytes' => 1073741824 * 50, 'starts_at' => '2026-09-01 00:00:00', 'expires_at' => '2026-10-01 00:00:00', 'voided_at' => '2026-09-15 00:00:00', 'status' => 'voided'],
];
$testCase = getenv('EXIT_TRAFFIC_VIEW_CASE') ?: 'standard';
if ($testCase === 'unlimited') { $user['role'] = 'admin'; $allowance['unlimited'] = true; }
if ($testCase === 'empty') { $nodes = []; $plans = []; $allowance = ['unlimited' => false, 'quota' => 0, 'used' => 0, 'expires_at' => null, 'allowed' => false]; }
if ($testCase === 'multiple') {
    $plans[] = array_merge($plans[0], ['id' => 10, 'monthly_bytes' => 50 * 1073741824, 'expires_at' => '2026-12-01 00:00:00']);
    $allowance['quota'] = 150 * 1073741824;
}
ob_start(); include APP_DIR . '/modules/exit/views/admin/user_exit_traffic.php'; $html = ob_get_clean();
$x = dom($html);
check(str_contains($html, 'u&lt;5&gt;') && !str_contains($html, '补偿<x>'), 'exit traffic page not escaped');
check($x->query('//form[.//input[@name="action" and @value="grant"]]//input[@name="monthly_gb"]')->length === 1, 'grant form missing');
check($x->query('//input[@name="csrf_token" and @value="traffic-view-test-token"]')->length === ($testCase === 'empty' ? 1 : ($testCase === 'multiple' ? 3 : 2)), 'form CSRF tokens lost');
check($x->query('//input[@name="user_id" and @value="5"]')->length === $x->query('//form[@action="/admin/user-exit-traffic/post"]')->length, 'form account ID lost');
check($x->query('//input[@name="monthly_gb" and @min="1" and @max="1000000" and @required]')->length === 1 && $x->query('//input[@name="days" and @min="1" and @max="3650" and @required]')->length === 1, 'grant limits lost');
check($x->query('//link[contains(@href,"/design-system/user-exit-traffic.css")]')->length === 1, 'scoped page stylesheet missing');
check($x->query('//a[@href="/admin/mesh-devices"]')->length > 0 && $x->query('//a[@href="/admin/users"]')->length > 0, 'back navigation missing');
if ($testCase !== 'empty') {
    check(str_contains($html, '补偿&lt;x&gt;'), 'grant note missing');
    check($x->query('//input[@name="plan_id" and @value="9"]')->length === 1 && $x->query('//input[@name="plan_id" and @value="8"]')->length === 0, 'void button on wrong plans');
    check(str_contains($html, '商城订单 #77') && str_contains($html, '已作废'), 'plan source/status missing');
    check($x->query('//table[@aria-label="账号全部流量套餐"]//td[not(@data-label)]')->length === 0, 'mobile table field labels missing');
    check($x->query('//form[.//input[@name="action" and @value="void"] and @onsubmit]')->length === ($testCase === 'multiple' ? 2 : 1), 'void confirmation lost');
}
if ($testCase === 'standard') {
    check($x->query('//*[@data-summary="quota" and text()="100 GB"]')->length === 1 && $x->query('//*[@data-summary="remaining" and text()="70 GB"]')->length === 1, 'allowance numbers wrong');
    check($x->query('//*[@role="progressbar" and @aria-valuenow="30"]')->length === 1, 'usage progress wrong');
} elseif ($testCase === 'unlimited') {
    check($x->query('//*[@data-summary="remaining" and text()="不限量"]')->length === 1 && str_contains($html, '长期有效') && $x->query('//*[@role="progressbar"]')->length === 0, 'unlimited layout wrong');
} elseif ($testCase === 'empty') {
    check(str_contains($html, '还没有套餐') && str_contains($html, '还没有关联设备') && str_contains($html, '暂无有效套餐'), 'empty states missing');
    check($x->query('//input[@name="plan_id"]')->length === 0, 'void form created without plans');
} elseif ($testCase === 'multiple') {
    check($x->query('//*[@data-summary="remaining" and text()="120 GB"]')->length === 1 && $x->query('//*[@data-summary="expiry" and text()="2026-12-01 00:00"]')->length === 1 && str_contains($html, '最近一笔套餐到期'), 'multiple plans expiry/remaining wrong');
}

echo "PASS: exit traffic layout ($testCase), summary, device/plan records, responsive labels, safe rendering, grant/void forms and original constraints\n";
