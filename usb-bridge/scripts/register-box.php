<?php
// Run only after final beta installers have been copied and SHA-256 verified.
// Require explicit destinations; never derive the website from a candidate's parents.
$options = getopt('', ['site:', 'artifacts:', 'apply']);
if (!isset($options['apply'], $options['site'], $options['artifacts'])) {
    fwrite(STDERR, "需要 --site=<站点目录> --artifacts=<已验证候选产物目录> --apply；本脚本会修改数据库。\n");
    exit(2);
}
$site = realpath($options['site']);
$artifactsDir = realpath($options['artifacts']);
if (!$site || !$artifactsDir || !is_file($site . '/index.php') || !is_file($site . '/db/Connection.php')) {
    throw new RuntimeException('Invalid explicit site or artifact directory');
}
define('ROOT_DIR', $site);
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
require DB_DIR . '/Connection.php';
require APP_DIR . '/services/BoxAppService.php';
$rows = [
    ['usbbridge-host', 'USB锁远程 服务端', 'Host', 'HOST', 'server', '{BAA86EBF-8873-4AF1-BB40-1F460C9FB906}_is1', 'Win10 1809 / Win11 x64', '实体锁插在这台电脑。登录账号后自动共享，同账号的用户端直接连接。仅支持指定 VID 5448:0003；测试版，原厂识别和签名待实测。'],
    ['usbbridge-client', 'USB锁远程 用户端', 'Client', 'CLIENT', 'client', '{295B5EC9-4C5D-46B8-85DC-66AE1D535D7A}_is1', 'Win10 1903 及以上 / Win11 x64', '要使用锁的电脑安装。登录同一个账号后列出账号下的锁，点连接即可。测试版，需安装原厂 CA 驱动并实测识别与签名。'],
];
foreach ($rows as $r) {
    $file = ROOT_DIR . '/downloads/测试版-UsbBridge-' . $r[2] . '-Setup-CS0.2.2.exe';
    $source = $artifactsDir . '/UsbBridge-' . $r[2] . '-Setup-CS0.2.2.exe';
    if (!is_file($file) || !is_file($source) || filesize($file) < 1000000 || hash_file('sha256', $file) !== hash_file('sha256', $source)) {
        throw new RuntimeException('Missing or unverified beta installer: ' . $r[0]);
    }
}
$db = Connection::getInstance();
$service = new App\Services\BoxAppService($db);
$service->ensure();
$db->beginTransaction();
try {
    foreach ($rows as $i => $r) {
        $old = $service->find($r[0]);
        $service->save($old ? (int) $old['id'] : 0, [
            'app_key' => $r[0], 'name' => $r[1], 'summary' => $r[7], 'icon' => '/public/images/box/' . $r[0] . '.svg',
            'os_note' => $r[6], 'category' => $r[4], 'file_kind' => 'setup', 'access' => 'public',
            'file_prefix' => 'UsbBridge-' . $r[2] . '-', 'beta_prefix' => '测试版-UsbBridge-' . $r[2] . '-',
            'reg_key' => $r[5], 'reg_name' => '', 'exe_name' => 'UsbBridge-' . $r[3] . '.exe',
            'beta_reg_key' => '', 'beta_exe_name' => '', 'install_args' => '', 'uninstall_args' => '',
            'sso' => 1, 'is_active' => 1, 'sort_order' => 100 + $i * 10,
        ]);
    }
    foreach ($service->catalog(null) as $app) {
        if (!in_array($app['key'], array_column($rows, 0), true)) { continue; }
        if ($app['stable'] !== null || ($app['beta']['version'] ?? '') !== 'CS0.2.2' || !$app['sso']) { throw new RuntimeException('USB bridge beta catalog mismatch'); }
        echo json_encode(['key' => $app['key'], 'name' => $app['name'], 'category' => $app['category'], 'beta' => $app['beta']['version'], 'sso' => $app['sso']], JSON_UNESCAPED_UNICODE), "\n";
    }
    $db->commit();
} catch (Throwable $e) { $db->rollBack(); throw $e; }
