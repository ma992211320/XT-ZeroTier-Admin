<?php
// Isolated package fixtures and CLI controller calls; no production database or network.
define('APP_DIR', dirname(__DIR__, 2) . '/app');
define('DB_DIR', dirname(__DIR__, 2) . '/db');

if (($argv[1] ?? '') === '--manifest') {
    define('ROOT_DIR', $argv[2]);
    $_SERVER['REMOTE_ADDR'] = '127.0.0.1';
    $_GET['channel'] = $argv[4];
    $_GET['app'] = $argv[5] ?? '';
    if ($argv[3] === 'assist') {
        require APP_DIR . '/modules/assist/controllers/AssistUpdateController.php';
        (new AssistUpdateController())->latest();
    } else {
        require APP_DIR . '/modules/projects/controllers/ProjectsUpdateController.php';
        (new ProjectsUpdateController())->latest();
    }
    exit(1);
}
if (($argv[1] ?? '') === '--entrance') {
    define('ROOT_DIR', $argv[2]);
    register_shutdown_function(function () { echo "\nHTTP_STATUS=" . http_response_code(); });
    if ($argv[3] === 'pkg') {
        require APP_DIR . '/modules/site/controllers/PkgController.php';
        (new PkgController())->download($argv[4]);
    } else {
        require APP_DIR . '/modules/site/controllers/HomeController.php';
        $controller = new HomeController();
        if ($argv[3] === 'assist') {
            $controller->downloadAssistPortable();
        } else {
            $_GET['p'] = $argv[3];
            $controller->downloadPkg();
        }
    }
    exit(1);
}

function checkManifestOnly($ok, $message) { if (!$ok) { throw new RuntimeException($message); } }
function runInstallerController(array $arguments): string
{
    $process = proc_open(array_merge([PHP_BINARY, '-n', __FILE__], $arguments), [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
    $out = stream_get_contents($pipes[1]); $err = stream_get_contents($pipes[2]);
    fclose($pipes[1]); fclose($pipes[2]); $exit = proc_close($process);
    checkManifestOnly($exit === 0, 'Controller call failed: ' . $out . $err);
    return $out;
}
$root = sys_get_temp_dir() . '/xt-all-installers-' . bin2hex(random_bytes(6));
mkdir($root . '/downloads', 0700, true);
try {
    foreach (['XT远程修复助手-', 'XT项目管理-储存端-', 'XT项目管理-用户端-', 'XT远程打印-'] as $product) {
        foreach (['' => '1.0.74', '测试版-' => 'CS1.0.30'] as $prefix => $version) {
            file_put_contents($root . '/downloads/' . $prefix . $product . 'Setup-' . $version . '.exe', 'installer');
            file_put_contents($root . '/downloads/' . $prefix . $product . ($prefix === '' ? '99.0.0' : 'CS99.0.0') . '.exe', 'retired portable');
        }
    }
    foreach (['XT网络锁助手-', 'XT组网助手-', 'XT盒子-'] as $product) {
        file_put_contents($root . '/downloads/' . $product . 'Setup-1.0.74.exe', 'installer');
        file_put_contents($root . '/downloads/' . $product . '99.0.0.exe', 'retired portable');
    }
    foreach (['stable' => '1.0.74', 'beta' => 'CS1.0.30'] as $channel => $version) {
        $data = json_decode(runInstallerController(['--manifest', $root, 'projects', $channel]), true, 512, JSON_THROW_ON_ERROR);
        foreach (['storage', 'client', 'printer'] as $product) {
            checkManifestOnly(array_keys($data[$product]) === ['setup'], $product . ' must emit setup only in ' . $channel);
            checkManifestOnly($data[$product]['setup']['version'] === $version, 'Future portable version must not replace setup version');
        }
        $data = json_decode(runInstallerController(['--manifest', $root, 'assist', $channel]), true, 512, JSON_THROW_ON_ERROR);
        checkManifestOnly(!isset($data['portable']) && $data['setup']['version'] === $version && $data['version'] === $version, 'Assist manifest must emit installer version only');
    }
    foreach (['lockhelper', 'meshhelper', 'xtbox'] as $app) {
        $data = json_decode(runInstallerController(['--manifest', $root, 'assist', 'stable', $app]), true, 512, JSON_THROW_ON_ERROR);
        checkManifestOnly(!isset($data['portable']) && $data['setup']['version'] === '1.0.74', $app . ' must emit installer only');
    }
    foreach (['assist', 'assistPortable', 'printerPortable', 'printerBetaPortable', 'printerPaidZip', 'printerPaidClientZip', 'printerPaidBeta', 'printerPaidClientBeta'] as $entrance) {
        $out = runInstallerController(['--entrance', $root, $entrance]);
        checkManifestOnly(str_contains($out, 'HTTP_STATUS=410') && str_contains($out, '绿色版已停止发布'), 'Retired entrance must return410 before DB/login: ' . $entrance);
    }
    foreach (['XT远程修复助手-99.0.0.exe', '测试版-XT远程打印-CS99.0.0.exe', 'XT远程打印收费版服务端-99.0.0.zip', '测试版-XT远程打印收费版用户端-CS99.0.0.zip'] as $file) {
        $out = runInstallerController(['--entrance', $root, 'pkg', $file]);
        checkManifestOnly(str_contains($out, 'HTTP_STATUS=410') && str_contains($out, 'EDITION_RETIRED'), 'Retired package filename must return410 before DB/login: ' . $file);
    }
    echo "all_installer_manifests_test: OK\n";
} finally {
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($root, FilesystemIterator::SKIP_DOTS), RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($files as $file) { $file->isDir() ? rmdir($file->getPathname()) : unlink($file->getPathname()); }
    rmdir($root);
}
