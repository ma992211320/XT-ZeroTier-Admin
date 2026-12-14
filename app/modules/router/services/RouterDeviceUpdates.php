<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\ServerEnroll;

/** Signed router releases offered only to the authenticated device assigned to them. */
final class RouterDeviceUpdates
{
    public const PACKAGE_URL = 'https://zero.kj1001.top/api/router/deviceUpdatePackage';
    private const MAX_SIZE = 8 * 1024 * 1024;
    private const VERSION_PATTERN = '/^[0-9]+\.[0-9]+\.[0-9]+$/D';

    private string $directory;
    private string $publicKey;

    public function __construct(private $db, ?string $directory = null, ?string $publicKey = null)
    {
        $this->directory = $directory ?? dirname(ROOT_DIR) . '/.router-device-releases/' . basename(ROOT_DIR);
        $this->publicKey = $publicKey ?? ROOT_DIR . '/router-plugin/root/etc/kjrouter/release-public.pem';
    }

    private function key(array $router): ?string
    {
        $id = (int) ($router['id'] ?? 0);
        $tokenHash = (string) ($router['token_hash'] ?? '');
        if ($id <= 0 || !empty($router['revoked_at']) || !preg_match('/^[a-f0-9]{64}$/D', $tokenHash)) {
            return null;
        }
        // A rebind rotates the token and invalidates the assignment made to the former binding.
        return 'router-device-update:' . $id . ':' . substr($tokenHash, 0, 24);
    }

    private function files(string $version): ?array
    {
        if (strlen($version) > 24 || !preg_match(self::VERSION_PATTERN, $version)) {
            return null;
        }
        $folder = $this->directory . '/' . $version;
        $path = $folder . '/package.ipk';
        $raw = @file_get_contents($folder . '/manifest.json', false, null, 0, 65537);
        $signature = @file_get_contents($folder . '/manifest.json.sig', false, null, 0, 8193);
        $key = @file_get_contents($this->publicKey);
        if (!$raw || strlen($raw) > 65536 || !$signature || strlen($signature) > 8192 || !$key
                || openssl_verify($raw, $signature, $key, OPENSSL_ALGO_SHA256) !== 1) {
            return null;
        }
        $manifest = json_decode($raw, true);
        $size = $manifest['size'] ?? null;
        $digest = $manifest['sha256'] ?? null;
        if (($manifest['version'] ?? null) !== $version || ($manifest['channel'] ?? null) !== 'device'
                || ($manifest['package'] ?? null) !== 'luci-app-kjrouter' || ($manifest['architecture'] ?? null) !== 'all'
                || ($manifest['package_manager'] ?? null) !== 'opkg' || ($manifest['url'] ?? null) !== self::PACKAGE_URL
                || !is_array($manifest['targets'] ?? null) || !$manifest['targets']
                || !is_int($size) || $size < 1 || $size > self::MAX_SIZE
                || !is_string($digest) || !preg_match('/^[a-f0-9]{64}$/D', $digest)
                || !is_file($path) || filesize($path) !== $size || hash_file('sha256', $path) !== $digest) {
            return null;
        }
        return ['manifest' => $manifest, 'raw' => $raw, 'signature' => $signature, 'path' => $path];
    }

    public function releases(): array
    {
        $out = [];
        foreach (glob($this->directory . '/*', GLOB_ONLYDIR) ?: [] as $folder) {
            $version = basename($folder);
            $release = $this->files($version);
            if ($release) {
                $out[] = ['version' => $version, 'notes' => (string) ($release['manifest']['notes'] ?? '')];
            }
        }
        usort($out, static fn($a, $b) => version_compare($b['version'], $a['version']));
        return $out;
    }

    public function assignment(array $router): ?array
    {
        $key = $this->key($router);
        if ($key === null) {
            return null;
        }
        $row = $this->db->fetchOne('SELECT `value` FROM `settings` WHERE `key` = ?', [$key]);
        $task = json_decode($row['value'] ?? '', true);
        return is_array($task) && preg_match('/^[a-f0-9]{32}$/D', (string) ($task['id'] ?? ''))
            && preg_match(self::VERSION_PATTERN, (string) ($task['version'] ?? '')) ? $task : null;
    }

    public function queue(array $router, string $version): array
    {
        $key = $this->key($router);
        if ($key === null) {
            throw new Fault('ROUTER_UNBOUND', '路由器已解除绑定', 409);
        }
        $release = $this->files($version);
        if (!$release) {
            throw new Fault('DEVICE_RELEASE_MISSING', '找不到有效签名的定向更新包', 404);
        }
        $status = json_decode($router['status_json'] ?? '{}', true) ?: [];
        $current = (string) ($status['version'] ?? '');
        if (!preg_match(self::VERSION_PATTERN, $current) || !version_compare($version, $current, '>')
                || !$this->compatible($release['manifest'], $status)) {
            throw new Fault('DEVICE_RELEASE_INCOMPATIBLE', '目标版本不高于当前版本，或路由器固件与安装包不兼容', 409);
        }
        $task = ['id' => bin2hex(random_bytes(16)), 'version' => $version, 'queued_at' => date('Y-m-d H:i:s')];
        ServerEnroll::saveSetting($this->db, $key, json_encode($task, JSON_THROW_ON_ERROR));
        return $task;
    }

    public function cancel(array $router): void
    {
        $key = $this->key($router);
        if ($key !== null) {
            $this->db->execute('DELETE FROM `settings` WHERE `key` = ?', [$key]);
        }
    }

    public function offer(array $router, array $status): ?array
    {
        if (($status['device_updates'] ?? false) !== true) {
            return null;
        }
        $task = $this->assignment($router);
        $current = (string) ($status['version'] ?? '');
        if (!$task || !preg_match(self::VERSION_PATTERN, $current) || !version_compare($task['version'], $current, '>')) {
            return null;
        }
        return ['id' => $task['id'], 'version' => $task['version']];
    }

    private function compatible(array $manifest, array $status): bool
    {
        return in_array($status['architecture'] ?? '', $manifest['targets'], true)
            && preg_match('/^(?:qwrt|kwrt)/i', (string) ($status['firmware'] ?? '')) === 1;
    }

    private function assignedFiles(array $router, string $id): array
    {
        $status = json_decode($router['status_json'] ?? '{}', true) ?: [];
        $task = $this->offer($router, $status);
        if (!$task || !hash_equals($task['id'], $id)) {
            throw new Fault('DEVICE_UPDATE_NOT_ASSIGNED', '这台路由器没有对应的定向更新', 404);
        }
        $release = $this->files($task['version']);
        if (!$release || !$this->compatible($release['manifest'], $status)) {
            throw new Fault('DEVICE_RELEASE_MISSING', '定向更新包不可用或与路由器不兼容', 409);
        }
        return $release;
    }

    public function release(array $router, string $id): array
    {
        $release = $this->assignedFiles($router, $id);
        return ['manifest' => base64_encode($release['raw']), 'signature' => base64_encode($release['signature'])];
    }

    public function package(array $router, string $id): array
    {
        $release = $this->assignedFiles($router, $id);
        return ['path' => $release['path'], 'size' => $release['manifest']['size'], 'version' => $release['manifest']['version']];
    }
}
