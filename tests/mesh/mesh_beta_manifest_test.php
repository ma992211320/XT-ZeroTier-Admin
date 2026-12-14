<?php
// Execute the real manifest controller against temporary package fixtures.
require_once __DIR__ . '/../../app/modules/site/helpers/GatedPackages.php';
use App\Helpers\GatedPackages;
function meshBetaCheck($value, $message) { if (!$value) { throw new RuntimeException($message); } }
meshBetaCheck(GatedPackages::appFor('测试版-XT组网助手-Setup-CS1.3.0.exe') === 'meshhelper', 'beta download must retain gate');
$dir = sys_get_temp_dir() . '/mesh-beta-manifest-' . bin2hex(random_bytes(5));
mkdir($dir); mkdir($dir . '/downloads'); mkdir($dir . '/modules/assist/helpers', 0777, true); mkdir($dir . '/modules/site/helpers', 0777, true);
$root = dirname(__DIR__, 2);
file_put_contents($dir . '/modules/assist/helpers/AssistToken.php', '<?php namespace App\Helpers; class AssistToken { static function assertRateLimit($x) { return true; } }');
file_put_contents($dir . '/modules/site/helpers/GatedPackages.php', '<?php require_once ' . var_export($root . '/app/modules/site/helpers/GatedPackages.php', true) . ';');
file_put_contents($dir . '/modules/site/helpers/DownloadManifest.php', '<?php require_once ' . var_export($root . '/app/modules/site/helpers/DownloadManifest.php', true) . ';');
file_put_contents($dir . '/downloads/XT组网助手-Setup-1.2.11.exe', 'stable');
file_put_contents($dir . '/downloads/测试版-XT组网助手-Setup-CS1.3.0.exe', 'beta');
$worker = $dir . '/worker.php';
file_put_contents($worker, '<?php define("ROOT_DIR",__DIR__); define("APP_DIR",__DIR__); $_GET=["app"=>"meshhelper","auth"=>"1","channel"=>$argv[1]]; require ' . var_export($root . '/app/modules/assist/controllers/AssistUpdateController.php', true) . '; (new AssistUpdateController)->latest();');
try {
    foreach (['stable' => '1.2.11', 'beta' => 'CS1.3.0'] as $channel => $version) {
        $output = shell_exec(escapeshellarg(PHP_BINARY) . ' -n ' . escapeshellarg($worker) . ' ' . escapeshellarg($channel));
        $result = json_decode($output, true);
        meshBetaCheck(($result['setup']['version'] ?? '') === $version, 'wrong manifest channel: ' . $output);
        meshBetaCheck(strpos($result['setup']['url'], '/api/pkg/') !== false, 'gated download URL lost');
        meshBetaCheck($result['setup']['sha256'] === hash('sha256', $channel), 'wrong checksum');
    }
    echo "mesh beta/stable manifests and gates passed\n";
} finally {
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($dir, FilesystemIterator::SKIP_DOTS), RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($files as $file) { $file->isDir() ? rmdir($file->getPathname()) : unlink($file->getPathname()); }
    rmdir($dir);
}
