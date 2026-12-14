<?php
// Publish an explicitly verified installer and enable only XT盒子's mesh beta.
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
$options = getopt('', ['package:', 'sha256:', 'apply']);
$source = realpath($options['package'] ?? '');
$expected = strtolower($options['sha256'] ?? '');
if (!$source || !preg_match('/^测试版-XT组网助手-Setup-(CS\d+\.\d+\.\d+)\.exe$/uD', basename($source), $match) || !preg_match('/^[a-f0-9]{64}$/D', $expected)) {
    throw new RuntimeException('需要 --package=<已验证安装包> --sha256=<SHA256>；--apply 才发布');
}
if (filesize($source) < 10000000 || !hash_equals($expected, hash_file('sha256', $source))) { throw new RuntimeException('候选大小或校验值不符合要求'); }
define('ROOT_DIR', dirname(__DIR__)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require DB_DIR . '/Connection.php'; require APP_DIR . '/modules/box/services/BoxAppService.php';
$db = Connection::getInstance(); $service = new App\Services\BoxAppService($db);
$before = $service->find('meshhelper');
if (!$before || $before['file_prefix'] !== 'XT组网助手-' || !empty($before['beta_reg_key']) || !empty($before['beta_exe_name'])) { throw new RuntimeException('现有软件中心配置不是预期的共用安装项，未修改'); }
if ($before['beta_prefix'] !== '' && $before['beta_prefix'] !== '测试版-XT组网助手-') { throw new RuntimeException('现有测试渠道前缀冲突，未修改'); }
$stableBefore = $service->latest($before);
$destination = ROOT_DIR . '/downloads/' . basename($source);
$plan = ['app' => 'meshhelper', 'channel' => 'beta', 'version' => $match[1], 'size' => filesize($source), 'sha256' => $expected,
    'stable' => $stableBefore['version'] ?? null, 'access' => $before['access'], 'same_installation' => true, 'file' => basename($destination)];
if (!isset($options['apply'])) { echo json_encode(['dry_run' => true] + $plan, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT), "\n"; exit; }
$backupDir = ROOT_DIR . '/_dev/meshhelper-beta-' . $match[1] . '-release';
if (!is_dir($backupDir) && !mkdir($backupDir, 0700, true)) { throw new RuntimeException('无法创建发布回滚记录'); }
$backup = $backupDir . '/box-app-before.json';
if (!is_file($backup) && file_put_contents($backup, json_encode($before, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT), LOCK_EX) === false) { throw new RuntimeException('无法保存软件中心原配置'); }
$created = false;
if (is_file($destination)) {
    if (!hash_equals($expected, hash_file('sha256', $destination))) { throw new RuntimeException('已存在同名不同内容文件，拒绝覆盖'); }
} else {
    $tmp = $destination . '.' . bin2hex(random_bytes(6)) . '.part';
    if (!copy($source, $tmp) || !hash_equals($expected, hash_file('sha256', $tmp)) || !chmod($tmp, 0644) || !rename($tmp, $destination)) {
        if (is_file($tmp)) { unlink($tmp); }
        throw new RuntimeException('安装包原子发布失败');
    }
    $created = true;
}
$db->beginTransaction();
try {
    $db->execute('UPDATE box_apps SET beta_prefix = ?, updated_at = NOW() WHERE app_key = ?', ['测试版-XT组网助手-', 'meshhelper']);
    $after = $service->find('meshhelper');
    $beta = $service->latest($after, 'beta'); $stable = $service->latest($after);
    if (($beta['version'] ?? '') !== $match[1] || ($stable['version'] ?? null) !== ($stableBefore['version'] ?? null) || $after['access'] !== $before['access']) { throw new RuntimeException('渠道隔离验证失败'); }
    $selected = $service->packageFor('meshhelper', 'beta', ['id' => 0, 'role' => 'admin']);
    if (realpath($selected) !== realpath($destination) || !hash_equals($expected, hash_file('sha256', $selected))) { throw new RuntimeException('盒子下载选择或校验值不匹配'); }
    $db->commit();
    file_put_contents($backupDir . '/published.json', json_encode($plan, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT), LOCK_EX);
    echo json_encode(['published' => true] + $plan, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT), "\n";
} catch (Throwable $error) {
    $db->rollBack();
    if ($created) { unlink($destination); }
    throw $error;
}
