<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';

class ServerCredentialUpdate {
    public static function endpoint(array $server) {
        return 'http://' . $server['ip'] . ':' . (int) $server['port'];
    }

    public static function dependentNetworks($db, array $server) {
        return $db->fetchAll(
            "SELECT id, network_id FROM networks WHERE server_id = ? AND (
                api_key IS NULL OR api_key = '' OR api_url IS NULL OR api_url = '' OR
                (BINARY api_key = BINARY ? AND TRIM(TRAILING '/' FROM api_url) = ?))",
            [(int) $server['id'], $server['api_token'], self::endpoint($server)]
        ) ?: [];
    }

    public static function prepare($db, array $server, $ip, $port, $submittedToken, ?callable $verify = null) {
        if (!is_string($submittedToken)) {
            throw new \InvalidArgumentException('API 令牌格式无效，原设置已保留');
        }
        $token = trim($submittedToken);
        $provided = $token !== '';
        if (!$provided) { $token = (string) ($server['api_token'] ?? ''); }
        if ($token === '' || preg_match('/[\x00-\x1f\x7f]/', $token) || (int) $port < 1 || (int) $port > 65535) {
            throw new \InvalidArgumentException('API 令牌或端口无效，原设置已保留');
        }
        $next = array_merge($server, ['ip' => $ip, 'port' => (int) $port, 'api_token' => $token]);
        if (!$provided && self::endpoint($next) === self::endpoint($server)) { return $next; }
        $networks = self::dependentNetworks($db, $server);
        if ($verify === null) {
            $verify = static function ($url, $token) { return (new ZeroTierApi($url, $token))->getStatus(true); };
        }
        try {
            $status = $verify(self::endpoint($next), $token);
        } catch (\Exception $error) {
            throw new \RuntimeException('新的控制器地址或 API 令牌验证失败，原服务器及网络设置已保留');
        }
        $node = strtolower((string) ($status['address'] ?? ''));
        if (!preg_match('/^[a-f0-9]{10}$/D', $node)) {
            throw new \RuntimeException('新的 API 配置未返回有效控制器，原设置已保留');
        }
        foreach ($networks as $network) {
            if (substr(strtolower($network['network_id']), 0, 10) !== $node) {
                throw new \RuntimeException('新控制器与已绑定网络不一致，原服务器及网络设置已保留');
            }
        }
        return $next;
    }

    // Called in the same transaction as the server update. Match the previous
    // endpoint and token so independent network credentials remain independent.
    public static function synchronizeCopiedNetworks($db, array $previous, array $next) {
        if (empty($previous['api_token']) || empty($next['api_token']) ||
            (self::endpoint($previous) === self::endpoint($next) && $previous['api_token'] === $next['api_token'])) {
            return 0;
        }
        return $db->execute(
            "UPDATE networks SET api_url = ?, api_key = ?, updated_at = NOW()
             WHERE server_id = ? AND BINARY api_key = BINARY ? AND TRIM(TRAILING '/' FROM api_url) = ?",
            [self::endpoint($next), $next['api_token'], (int) $previous['id'], $previous['api_token'], self::endpoint($previous)]
        );
    }
}
