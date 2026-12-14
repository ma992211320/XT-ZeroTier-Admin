<?php
// Render fixture for the user platform mall page (owned, tiers, confirm dialog); no production DB used.
$stubDir = sys_get_temp_dir() . '/exit-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'subadmin', 'username' => 'sample_owner', 'name' => 'sample_owner', 'balance' => 50, 'zerotier_id' => 'aabbcc0006']];
$_SERVER['REQUEST_URI'] = '/user/platform-mall';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

$csrfToken = 'tok'; $balance = 50; $parentSubadmin = null;
$products = [
    ['id' => 5, 'product_type' => 'exit_traffic', 'name' => '出口流量套餐', 'description' => '不限设备', 'price' => 9.9, 'duration_days' => 30, 'owner_user_id' => null,
     'tiers' => [['id' => 11, 'seats' => 200, 'price' => 9.9], ['id' => 12, 'seats' => 500, 'price' => 20.0]]],
    ['id' => 3, 'product_type' => 'network', 'name' => 'zerotier-网络ID', 'description' => '创建网络', 'price' => 298, 'duration_days' => 365, 'owner_user_id' => null, 'server_name' => '腾讯云',
     'tiers' => [['id' => 21, 'seats' => 50, 'price' => 298], ['id' => 22, 'seats' => 100, 'price' => 580]]],
    ['id' => 1, 'product_type' => 'node', 'name' => '<节点>', 'description' => '品茗', 'price' => 30, 'duration_days' => 7, 'owner_user_id' => null, 'target_network_name' => '品茗网络锁', 'zt_network_id' => '1111111111000001', 'tiers' => []],
    ['id' => 4, 'product_type' => 'storaged', 'name' => '储存端使用权', 'description' => '储存端使用权', 'price' => 98, 'duration_days' => 365, 'owner_user_id' => null, 'tiers' => []],
];
$exitAllowance = ['unlimited' => false, 'quota' => 1073741824 * 1000, 'used' => 1073741824 * 0.09, 'expires_at' => '2027-10-24 01:07:06', 'allowed' => true];
$storagedStatus = ['purchased' => true, 'expired' => false, 'disabled' => false, 'expires_at' => '2027-09-09 10:47:00'];
$ownedNodes = [['member_address' => 'aabbcc0006', 'network_name' => '品茗网络锁', 'expiry_at' => date('Y-m-d H:i:s', time() + 6 * 86400 + 3600)]];
ob_start(); include APP_DIR . '/modules/mall/views/user/platform_mall.php'; $html = ob_get_clean();
$x = dom($html);
check(str_contains($html, '我已拥有') && str_contains($html, '/ 1000 GB') && str_contains($html, '2027-09-09') && str_contains($html, '6 天后到期'), 'owned tiles missing');
check($x->query('//nav[contains(@class,"mall-tabs")]//a')->length === 5 && str_contains($html, '出口流量 <span class="mono">1</span>'), 'tabs/counts wrong');
check($x->query('//form[@action="/user/platform-mall/open/3" and @method="get"]//input[@name="tier" and @value="21" and @checked]')->length === 1, 'network tier picker should go to open page with tier');
check($x->query('//form[contains(@class,"js-buy")]//input[@name="tier_id" and @value="11" and @data-gb="200" and @checked]')->length === 1, 'exit tier radio missing');
check($x->query('//form[contains(@class,"js-buy") and @data-quota-gb="1000"]')->length === 1, 'current quota not passed to confirm');
check($x->query('//form[contains(@class,"js-buy")]//input[@name="member_address" and @value="aabbcc0006"]')->length === 1, 'node address prefill missing');
check(str_contains($html, '从 2027-09-09 顺延到 2028-09-08'), 'storaged renewal validity wrong');
check(str_contains($html, '&lt;节点&gt;') && !str_contains($html, '<节点>'), 'product name not escaped');
check($x->query('//dialog[@id="mallConfirm"]//button[@id="mallConfirmPay"]')->length === 1 && !str_contains($html, 'confirm('), 'confirm dialog missing or native confirm still used');
preg_match_all('#<script>(.*?)</script>#s', $html, $m);
$js = implode("\n", $m[1]);
$file = tempnam(sys_get_temp_dir(), 'mall'); file_put_contents($file, $js);
exec('node -e ' . escapeshellarg('new Function(require("fs").readFileSync(process.argv[1],"utf8"))') . ' ' . escapeshellarg($file) . ' 2>&1', $out, $code);
unlink($file);
check($code === 0, 'mall script syntax error: ' . implode("\n", $out));
echo "PASS: platform mall renders owned services, tab counts, tier pickers, confirm dialog, escaping, valid script\n";
