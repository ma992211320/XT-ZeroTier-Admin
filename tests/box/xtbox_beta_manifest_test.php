<?php
// Exercise the real update controller with isolated stable and native-beta packages.
$root = dirname(__DIR__, 2);
$fixture = sys_get_temp_dir() . '/xtbox-beta-' . bin2hex(random_bytes(6));
mkdir($fixture . '/downloads', 0700, true);
mkdir($fixture . '/modules/assist/helpers', 0700, true); mkdir($fixture . '/modules/site/helpers', 0700, true);
file_put_contents($fixture . '/modules/assist/helpers/AssistToken.php', '<?php namespace App\Helpers; class AssistToken { static function assertRateLimit($key) { return true; } }');
foreach (['GatedPackages', 'DownloadManifest'] as $helper) {
    file_put_contents($fixture . '/modules/site/helpers/' . $helper . '.php', '<?php require_once ' . var_export($root . '/app/modules/site/helpers/' . $helper . '.php', true) . ';');
}
file_put_contents($fixture . '/downloads/XT盒子-Setup-2.0.11.exe', 'stable installer');
file_put_contents($fixture . '/downloads/测试版-XT盒子-Setup-2.1.4.exe', 'native beta installer');
file_put_contents($fixture . '/worker.php', '<?php define("ROOT_DIR",__DIR__); define("APP_DIR",__DIR__); $_GET=["app"=>"xtbox","auth"=>"1"]; if($argv[1]!=="legacy")$_GET["channel"]=$argv[1]; require ' . var_export($root . '/app/modules/assist/controllers/AssistUpdateController.php', true) . '; (new AssistUpdateController)->latest();');
try {
    foreach (['stable' => ['2.0.11', 'stable installer'], 'beta' => ['2.1.4', 'native beta installer'], 'legacy' => ['2.0.11', 'stable installer']] as $channel => [$version, $body]) {
        $process = proc_open([PHP_BINARY, '-n', $fixture . '/worker.php', $channel], [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
        $output = stream_get_contents($pipes[1]);
        $error = stream_get_contents($pipes[2]);
        fclose($pipes[1]); fclose($pipes[2]);
        if (proc_close($process) !== 0) throw new RuntimeException($error . $output);
        $manifest = json_decode($output, true, 512, JSON_THROW_ON_ERROR);
        if (($manifest['setup']['version'] ?? '') !== $version || $manifest['setup']['sha256'] !== hash('sha256', $body)) {
            throw new RuntimeException('Wrong XTBox channel or checksum: ' . $channel . ' ' . $output);
        }
        $expectedChannel = $channel === 'beta' ? 'beta' : 'stable';
        if (($manifest['channel'] ?? '') !== $expectedChannel) throw new RuntimeException('Wrong XTBox update channel label');
        $expectedName = ($expectedChannel === 'beta' ? '测试版-' : '') . 'XT盒子-Setup-' . $version . '.exe';
        if ($manifest['setup']['url'] !== 'https://zero.kj1001.top/downloads/' . rawurlencode($expectedName)) {
            throw new RuntimeException('Wrong XTBox installer download URL');
        }
    }
    echo "XTBox stable, beta, and legacy update manifests passed\n";
} finally {
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($fixture, FilesystemIterator::SKIP_DOTS), RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($files as $file) $file->isDir() ? rmdir($file->getPathname()) : unlink($file->getPathname());
    rmdir($fixture);
}
