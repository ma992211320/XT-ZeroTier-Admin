<?php
// 仅临时文件与独立 PHP 子进程，不连接生产数据库。
define('APP_DIR', dirname(__DIR__, 2) . '/app');
define('DB_DIR', dirname(__DIR__, 2) . '/db');

if (($argv[1] ?? '') === '--entrance') {
    define('ROOT_DIR', dirname(__DIR__, 2));
    register_shutdown_function(function () { echo "\nHTTP_STATUS=" . http_response_code(); });
    if (($argv[2] ?? '') === 'pkg') {
        require APP_DIR . '/modules/site/controllers/PkgController.php';
        (new PkgController())->download('XT项目管理-储存端-9.9.9.exe');
    } else {
        require APP_DIR . '/modules/site/controllers/HomeController.php';
        $controller = new HomeController();
        if (($argv[2] ?? '') === 'storage') {
            $controller->downloadStoragedPortable();
        } elseif (($argv[2] ?? '') === 'beta') {
            $controller->downloadStoragedBetaPortable();
        } else {
            $_GET['p'] = $argv[2];
            $controller->downloadPkg();
        }
    }
    exit(1);
}

$root = sys_get_temp_dir() . '/xt-projects-installer-only-' . bin2hex(random_bytes(6));
define('ROOT_DIR', $root);
require APP_DIR . '/modules/site/helpers/HomeDownloads.php';
use App\Helpers\HomeDownloads;

function checkInstallerOnly($ok, $reason) { if (!$ok) { throw new RuntimeException($reason); } }
mkdir($root . '/downloads', 0700, true);
try {
    foreach (['储存端', '用户端'] as $product) {
        foreach (['', '测试版-'] as $prefix) {
            $version = $prefix === '' ? '1.0.74' : 'CS1.0.30';
            $futurePortable = $prefix === '' ? '99.0.0' : 'CS99.0.0';
            file_put_contents($root . '/downloads/' . $prefix . 'XT项目管理-' . $product . '-Setup-' . $version . '.exe', 'installer');
            file_put_contents($root . '/downloads/' . $prefix . 'XT项目管理-' . $product . '-' . $futurePortable . '.exe', 'retired');
            $pattern = $prefix . 'XT项目管理-' . $product . '-';
            checkInstallerOnly(HomeDownloads::latest($root . '/downloads', $pattern, false) === null, 'Portable must stay retired even if a future package is copied back');
            checkInstallerOnly(HomeDownloads::latest($root . '/downloads', $pattern, true)['version'] === $version, 'Setup must remain available');
        }
    }
    file_put_contents($root . '/downloads/XT远程打印-1.0.0.exe', 'printer portable');
    checkInstallerOnly(HomeDownloads::latest($root . '/downloads', 'XT远程打印-', false) === null, 'All software portable editions must remain retired');
    foreach (['XT远程修复助手-3.2.9.exe', '测试版-品茗远程协助诊断-CS3.2.6.exe', 'XT远程打印收费版服务端-1.1.2.zip', '测试版-XT远程打印收费版用户端-CS1.0.6.zip', '品茗远程协助诊断-PowerShell版.zip'] as $name) {
        checkInstallerOnly(HomeDownloads::isRetiredPortable($name), 'Standalone application package not retired: ' . $name);
    }
    foreach (['XT远程修复助手-Setup-3.2.9.exe', 'PinmingBox-2.0.0.1416.exe', 'PinmingRemote-1.5.0-pm2-x64.zip', 'rustdesk-1.5.0-x86_64.exe', 'XT组网助手-延迟更新-1.2.1.zip', 'UsbBridge-Source-CS0.2.9.zip', 'XT远程打印-Mac-1.0.0.pkg'] as $name) {
        checkInstallerOnly(!HomeDownloads::isRetiredPortable($name), 'Installer/component/source must not be treated as a portable app: ' . $name);
    }
    $packages = HomeDownloads::packages();
    foreach (['storagePortable', 'clientPortable', 'storageBetaPortable', 'clientBetaPortable'] as $key) {
        checkInstallerOnly(array_key_exists($key, $packages) && $packages[$key] === null, 'Retired package key must never expose a file');
    }
    foreach (['storageSetup', 'clientSetup', 'storageBetaSetup', 'clientBetaSetup'] as $key) {
        checkInstallerOnly(!empty($packages[$key]['file']), 'Setup package missing: ' . $key);
    }
    foreach (['storage', 'beta', 'storagePortable', 'storageBetaPortable', 'clientPortable', 'clientBetaPortable', 'pkg'] as $entrance) {
        $proc = proc_open([PHP_BINARY, '-n', __FILE__, '--entrance', $entrance], [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
        $out = stream_get_contents($pipes[1]); $err = stream_get_contents($pipes[2]);
        fclose($pipes[1]); fclose($pipes[2]); $exit = proc_close($proc);
        checkInstallerOnly($exit === 0 && str_contains($out, 'HTTP_STATUS=410') && str_contains($out, '绿色版已停止发布'), 'Retired entrance must return410 without DB/login: ' . $entrance . ' ' . $out . $err);
    }
    echo "projects_installer_only_test: OK\n";
} finally {
    foreach (glob($root . '/downloads/*') as $file) { unlink($file); }
    rmdir($root . '/downloads'); rmdir($root);
}
