<?php
namespace App\Helpers;

require_once __DIR__ . '/NetworkLifecycle.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';

class NetworkCredentialUpdate {
    /** Resolve blank secrets and validate replacements before any database write. */
    public static function prepare($db, array $network, $apiUrl, $apiKey, $serverId, ?callable $verify = null) {
        if (!is_string($apiUrl) || !is_string($apiKey)) {
            throw new \InvalidArgumentException('API 地址或密钥格式无效，原网络设置已保留');
        }
        $apiUrl = rtrim(trim($apiUrl), '/');
        $apiKey = trim($apiKey);
        if (preg_match('/[\x00-\x1f\x7f]/', $apiUrl . $apiKey)) {
            throw new \InvalidArgumentException('API 地址或密钥格式无效，原网络设置已保留');
        }
        $newKeyProvided = $apiKey !== '';
        $serverChanged = (int) $serverId !== (int) ($network['server_id'] ?? 0);
        $current = NetworkLifecycle::resolveApiCredentials($db, $network);
        if (!$current && !$newKeyProvided && !$serverChanged && rtrim((string) ($network['api_url'] ?? ''), '/') === $apiUrl) {
            return ['api_url' => $apiUrl, 'api_key' => (string) ($network['api_key'] ?? '')];
        }

        if (!$newKeyProvided && $serverChanged && (int) $serverId > 0) {
            $credentials = NetworkLifecycle::resolveApiCredentials($db, ['server_id' => (int) $serverId]);
        } else {
            if (!$newKeyProvided) {
                $apiKey = (string) ($current['api_key'] ?? '');
            }
            $credentials = NetworkLifecycle::resolveApiCredentials($db, [
                'server_id' => (int) $serverId,
                'api_url' => $apiUrl,
                'api_key' => $apiKey,
            ]);
        }
        if (!$credentials) {
            throw new \InvalidArgumentException('请配置有效的服务器或 API 地址和密钥，原网络设置已保留');
        }
        $credentials['api_url'] = rtrim($credentials['api_url'], '/');
        $changed = !$current || $serverChanged ||
            rtrim((string) $current['api_url'], '/') !== $credentials['api_url'] ||
            (string) $current['api_key'] !== $credentials['api_key'];

        // Ordinary name/member edits can still be saved during a controller
        // outage. Only a credential or controller change needs this fresh probe.
        if ($changed || $newKeyProvided) {
            if ($verify === null) {
                $verify = static function ($credentials, $networkId) {
                    return (new ZeroTierApi($credentials['api_url'], $credentials['api_key']))->getNetworkInfo($networkId, true);
                };
            }
            try {
                $info = $verify($credentials, $network['network_id']);
            } catch (\Exception $error) {
                if ((int) $error->getCode() === 401 || (int) $error->getCode() === 403) {
                    throw new \RuntimeException('API 密钥认证失败，请检查新密钥。原网络设置已保留', (int) $error->getCode());
                }
                throw new \RuntimeException('无法验证新的 API 配置，请检查地址和密钥后重试。原网络设置已保留');
            }
            if (!is_array($info) || ($info['nwid'] ?? $info['id'] ?? '') !== $network['network_id']) {
                throw new \RuntimeException('新的 API 配置未返回当前网络，原网络设置已保留');
            }
        }
        return $credentials;
    }
}
