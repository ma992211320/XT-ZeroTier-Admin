<?php
declare(strict_types=1);

namespace App\Helpers;

/** A host-network snapshot belongs to the already authenticated storage installation. */
class StoragedNetworkStatus
{
    public const MAX_ADDRESSES = 16;
    public const TOUCH_SECONDS = 60;
    public const FRESH_SECONDS = 120;

    /** Called only after the ACL endpoint authenticates the installation's refresh token. */
    public static function receive($db, array $license, array $body): void
    {
        $network = $body['host_network'] ?? null;
        if (!is_array($network) || !array_key_exists('zerotier_ips', $network)) {
            return; // Older clients do not refresh the address snapshot.
        }
        $ips = self::normalize($network['zerotier_ips']);
        $install = $license['install_id'] ?? '';
        $id = (int) ($license['id'] ?? 0);
        if ($ips === null || !is_string($install) || $install === '' || $id <= 0) {
            return;
        }
        $now = time();
        $previous = self::snapshot($license);
        $seen = strtotime((string) ($previous['reported_at'] ?? '')) ?: 0;
        if (($previous['install_id'] ?? null) === $install
            && ($previous['ips'] ?? null) === $ips
            && $seen <= $now && $now - $seen < self::TOUCH_SECONDS) {
            return;
        }
        $snapshot = ['install_id' => $install, 'ips' => $ips, 'reported_at' => date('Y-m-d H:i:s', $now)];
        $db->execute('UPDATE storaged_licenses SET host_network_json = ? WHERE id = ? AND install_id = ?',
            [json_encode($snapshot, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR), $id, $install]);
    }

    public static function addresses(array $license, ?int $now = null): array
    {
        $snapshot = self::snapshot($license);
        $install = $license['install_id'] ?? '';
        if (!is_string($install) || $install === '' || ($snapshot['install_id'] ?? null) !== $install) {
            return [];
        }
        $now = $now ?? time();
        $reportedAt = $snapshot['reported_at'] ?? null;
        $seen = is_string($reportedAt) ? strtotime($reportedAt) : false;
        if ($seen === false || $seen <= 0 || $seen > $now + 30 || $now - $seen >= self::FRESH_SECONDS) {
            return [];
        }
        return self::normalize($snapshot['ips'] ?? null) ?? [];
    }

    private static function snapshot(array $license): array
    {
        $raw = $license['host_network_json'] ?? null;
        if (!is_string($raw) || strlen($raw) > 4096) {
            return [];
        }
        $value = json_decode($raw, true);
        return is_array($value) ? $value : [];
    }

    /** The current Windows adapter enumerator reports IPv4 addresses only. */
    private static function normalize($values): ?array
    {
        if (!is_array($values) || !array_is_list($values) || count($values) > self::MAX_ADDRESSES) {
            return null;
        }
        $ips = [];
        foreach ($values as $value) {
            if (!is_string($value) || strlen($value) > 64) {
                continue;
            }
            $ip = trim($value);
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) === false) {
                continue;
            }
            $parts = array_map('intval', explode('.', $ip));
            if ($parts[0] === 0 || $parts[0] === 127 || $parts[0] >= 224
                || ($parts[0] === 169 && $parts[1] === 254)) {
                continue;
            }
            $ips[$ip] = $ip;
        }
        $ips = array_values($ips);
        sort($ips, SORT_STRING);
        return $ips;
    }
}
