<?php
// Device-channel regression checks using only SQLite and temporary signed files.
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/router/services/RouterDeviceUpdates.php';

use App\Helpers\DesktopApiException;
use App\Helpers\Schema;
use App\Services\RouterDeviceUpdates;

(new ReflectionProperty(Schema::class, 'ensured'))->setValue(null, true);

class DeviceUpdateTestDb
{
    private PDO $pdo;

    public function __construct()
    {
        $this->pdo = new PDO('sqlite::memory:', null, null, [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
        $this->pdo->exec('CREATE TABLE settings (`key` TEXT PRIMARY KEY, `value` TEXT)');
    }

    private function query(string $sql, array $parameters): PDOStatement
    {
        $sql = str_replace('ON DUPLICATE KEY UPDATE `value` = ?', 'ON CONFLICT(`key`) DO UPDATE SET `value` = ?', $sql);
        $statement = $this->pdo->prepare($sql);
        $statement->execute($parameters);
        return $statement;
    }

    public function fetchOne(string $sql, array $parameters = []): array|false
    {
        return $this->query($sql, $parameters)->fetch(PDO::FETCH_ASSOC);
    }

    public function execute(string $sql, array $parameters = []): int
    {
        return $this->query($sql, $parameters)->rowCount();
    }
}

function updateCheck(bool $condition, string $message): void
{
    if (!$condition) {
        throw new RuntimeException($message);
    }
}

function updateDenied(callable $callback, string $message): void
{
    try {
        $callback();
    } catch (DesktopApiException $error) {
        return;
    }
    throw new RuntimeException($message);
}

$temporary = sys_get_temp_dir() . '/xt-router-device-update-' . bin2hex(random_bytes(8));
mkdir($temporary, 0700);
try {
    $key = openssl_pkey_new(['private_key_bits' => 2048, 'private_key_type' => OPENSSL_KEYTYPE_RSA]);
    updateCheck($key !== false, 'could not create temporary test key');
    $publicKey = $temporary . '/public.pem';
    file_put_contents($publicKey, openssl_pkey_get_details($key)['key']);

    $publish = function (string $version, array $changes = []) use ($temporary, $key): array {
        $directory = $temporary . '/' . $version;
        mkdir($directory, 0700);
        $package = "QWRT test package $version\n";
        $manifest = array_replace([
            'version' => $version,
            'channel' => 'device',
            'package' => 'luci-app-kjrouter',
            'architecture' => 'all',
            'package_manager' => 'opkg',
            'targets' => ['ipq60xx/generic'],
            'url' => 'https://zero.kj1001.top/api/router/deviceUpdatePackage',
            'size' => strlen($package),
            'sha256' => hash('sha256', $package),
            'notes' => '定向测试版',
        ], $changes);
        $raw = json_encode($manifest, JSON_THROW_ON_ERROR);
        openssl_sign($raw, $signature, $key, OPENSSL_ALGO_SHA256);
        file_put_contents($directory . '/manifest.json', $raw);
        file_put_contents($directory . '/manifest.json.sig', $signature);
        file_put_contents($directory . '/package.ipk', $package);
        return [$directory, $raw, $signature, $package];
    };

    [$directory, $manifest, $signature, $package] = $publish('1.1.16');
    $publish('1.1.17', ['channel' => 'stable']);
    $db = new DeviceUpdateTestDb();
    $updates = new RouterDeviceUpdates($db, $temporary, $publicKey);
    updateCheck(array_column($updates->releases(), 'version') === ['1.1.16'], 'release list included a release from another channel');
    updateCheck(array_column($updates->releases(), 'notes') === ['定向测试版'], 'release notes were not loaded');

    $status = ['device_updates' => true, 'version' => '1.1.14', 'firmware' => 'QWRT', 'architecture' => 'ipq60xx/generic'];
    $router = ['id' => 1, 'user_id' => 31, 'address' => 'abcdef4321', 'token_hash' => str_repeat('a', 64),
        'name' => '测试路由器', 'status_json' => json_encode($status), 'revoked_at' => null];
    $other = array_replace($router, ['id' => 2, 'address' => 'abcdef4322', 'token_hash' => str_repeat('b', 64)]);
    $legacyStatus = array_replace($status, ['device_updates' => false]);
    $legacy = array_replace($router, ['status_json' => json_encode($legacyStatus)]);
    updateDenied(fn() => $updates->queue($router, '1.1.17'), 'stable manifest was queued through the device channel');
    $queued = $updates->queue($legacy, '1.1.16');
    updateCheck((bool) preg_match('/^[a-f0-9]{32}$/D', $queued['id']) && $queued['version'] === '1.1.16' && !empty($queued['queued_at']),
        'queue did not issue a device-specific request');
    updateCheck($updates->assignment($legacy) === $queued, 'legacy device could not keep a waiting assignment');
    updateCheck($updates->offer($legacy, $legacyStatus) === null, 'legacy device was offered an incompatible command');
    foreach ([false, 1, 'true'] as $capability) {
        updateCheck($updates->offer($router, array_replace($status, ['device_updates' => $capability])) === null,
            'device capability was accepted without a boolean true');
    }

    $id = $queued['id'];
    updateCheck($updates->offer($router, $status) === ['id' => $id, 'version' => '1.1.16'], 'eligible device did not receive its exact assignment');
    updateCheck($updates->assignment($other) === null && $updates->offer($other, $status) === null, 'assignment was visible to a different device');
    updateDenied(fn() => $updates->release($other, $id), 'different device obtained the manifest');
    updateDenied(fn() => $updates->package($other, $id), 'different device obtained the package');
    updateDenied(fn() => $updates->release($router, str_repeat('f', 32)), 'incorrect request ID obtained the manifest');

    $rotated = array_replace($router, ['token_hash' => str_repeat('c', 64)]);
    updateCheck($updates->assignment($rotated) === null && $updates->offer($rotated, $status) === null, 'assignment survived credential rotation');
    updateDenied(fn() => $updates->package($rotated, $id), 'new credential obtained a package from an old assignment');

    updateCheck($updates->release($router, $id) === ['manifest' => base64_encode($manifest), 'signature' => base64_encode($signature)],
        'device manifest bytes or signature changed');
    $download = $updates->package($router, $id);
    updateCheck($download['version'] === '1.1.16' && $download['size'] === strlen($package) && file_get_contents($download['path']) === $package,
        'authorized device did not get the assigned version and package');

    foreach (['1.1.16', '1.1.18'] as $installedVersion) {
        $installedStatus = array_replace($status, ['version' => $installedVersion]);
        $installed = array_replace($router, ['status_json' => json_encode($installedStatus)]);
        updateCheck($updates->offer($installed, $installedStatus) === null, 'completed or older update was offered again');
        updateDenied(fn() => $updates->release($installed, $id), 'manifest was still accessible after installation or a newer update');
        updateDenied(fn() => $updates->package($installed, $id), 'package was still accessible after installation or a newer update');
    }

    file_put_contents($directory . '/manifest.json.sig', str_repeat('x', strlen($signature)));
    $badSignature = new RouterDeviceUpdates($db, $temporary, $publicKey);
    updateDenied(fn() => $badSignature->release($router, $id), 'invalid release signature was accepted');
    file_put_contents($directory . '/manifest.json.sig', $signature);
    file_put_contents($directory . '/package.ipk', str_repeat('x', strlen($package)));
    $badDigest = new RouterDeviceUpdates($db, $temporary, $publicKey);
    updateDenied(fn() => $badDigest->package($router, $id), 'same-size package with an incorrect digest was accepted');
    file_put_contents($directory . '/package.ipk', $package);

    $replacement = $updates->queue($router, '1.1.16');
    updateCheck($replacement['id'] !== $id, 'new queue request reused a previous assignment ID');
    updateDenied(fn() => $updates->package($router, $id), 'replaced update request still had access');
    $updates->cancel($router);
    updateCheck($updates->assignment($router) === null && $updates->offer($router, $status) === null, 'cancelled assignment still offered an update');
    updateDenied(fn() => $updates->package($router, $replacement['id']), 'cancelled update still served a package');
    echo "PASS: signed device release, legacy waiting, device and request isolation, credential rotation, downgrade prevention, tampering, replacement and cancellation\n";
} finally {
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($temporary, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($files as $file) {
        $file->isDir() ? rmdir($file->getPathname()) : unlink($file->getPathname());
    }
    rmdir($temporary);
}
