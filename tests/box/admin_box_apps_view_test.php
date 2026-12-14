<?php
// Render fixture for the admin XT盒子 page; no production DB used.
$stubDir = sys_get_temp_dir() . '/box-view-' . bin2hex(random_bytes(5));
mkdir($stubDir); file_put_contents($stubDir . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stubDir) { @unlink($stubDir . '/Connection.php'); @rmdir($stubDir); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stubDir);
require APP_DIR . '/common/helpers/Security.php';
require APP_DIR . '/modules/box/services/BoxAppService.php';
class Connection { public static function getInstance() { return new self; } public function fetchOne($q, $p = []) { return ['c' => 0, 'balance' => 0, 'invite_code' => '']; } public function fetchAll($q, $p = []) { return []; } }
$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => '测试管理员', 'name' => '测试管理员', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/box-apps';
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function dom($html) { libxml_use_internal_errors(true); $d = new DOMDocument(); $d->loadHTML('<?xml encoding="UTF-8">' . $html); return new DOMXPath($d); }

$row = ['id' => 3, 'app_key' => 'meshhelper', 'name' => 'XT组网<助手>', 'summary' => 's', 'icon' => '/public/images/box/meshhelper.svg', 'os_note' => '', 'file_kind' => 'setup', 'file_prefix' => 'XT组网助手-', 'beta_prefix' => '',
    'access' => 'storaged', 'reg_key' => '{X}_is1', 'reg_name' => '', 'exe_name' => 'a.exe', 'beta_reg_key' => '', 'beta_exe_name' => '', 'install_args' => '', 'uninstall_args' => '', 'sso' => 1, 'sort_order' => 1, 'is_active' => 1];
$apps = [$row];
$latest = ['meshhelper' => ['stable' => ['file' => '/x', 'version' => '1.2.4'], 'beta' => null]];
$box = ['file' => '/x', 'version' => '1.0.0'];
$csrfToken = 'box-view-token';
$editing = getenv('BOX_VIEW_EDIT') ? $row : null;
$isNew = false;
ob_start(); include APP_DIR . '/modules/box/views/admin/box_apps.php'; $html = ob_get_clean();
$x = dom($html);
check($x->query('//table//td[contains(., "v1.2.4")]')->length === 1, 'stable version');
check($x->query('//td[contains(., "需购买储存端使用权")]')->length === 1, 'access label');
check(strpos($html, 'XT组网<助手>') === false, 'name escaped');
check($x->query('//a[contains(@href, "/admin/box-apps")]')->length >= 2, 'nav + edit link');
if ($editing) {
    check($x->query('//form[@action="/admin/box-apps/save"]//input[@name="csrf_token"][@value="box-view-token"]')->length === 1, 'csrf');
    check($x->query('//select[@name="access"]/option[@selected][@value="storaged"]')->length === 1, 'access selected');
    check($x->query('//input[@name="sso"][@checked]')->length === 1, 'sso checked');
    check($x->query('//form[@action="/admin/box-apps/delete"]')->length === 1, 'delete form');
}
echo "admin_box_apps_view_test OK\n";
