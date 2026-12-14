<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

final class RegionalExitDNS {
    private const PILOT_VERSION = '11.dns2';

    public static function settings() {
        $path = ROOT_DIR . '/config/exit-dns.php';
        if (!is_file($path)) { return []; }
        return (array) require $path;
    }

    public static function deployment(array $settings) {
        $deployment = $settings['deployment'] ?? [];
        return (int) ($deployment['server_id'] ?? 0) > 0 ? $deployment : [];
    }

    public static function desiredAgentVersion($serverId, $currentVersion, array $settings) {
        return (int) $serverId === (int) (self::deployment($settings)['server_id'] ?? 0)
            ? self::PILOT_VERSION : $currentVersion;
    }

    public static function isDeploymentTarget($serverId) {
        $id = (int) (self::deployment(self::settings())['server_id'] ?? 0);
        return $id > 0 && $id === (int) $serverId;
    }

    public static function buildProvisionScript(array $deployment) {
        if (!$deployment) { return ''; }
        $member = (string) ($deployment['member'] ?? '');
        $port = $deployment['port'] ?? 0;
        $listeners = $deployment['listeners'] ?? [];
        if (!preg_match('/^[a-f0-9]{10}$/D', $member) || !is_int($port) || $port < 1024 || $port > 65535 || !$listeners) {
            throw new \RuntimeException('地区 DNS 部署参数无效');
        }
        foreach ($listeners as $address => $cidr) {
            if (!self::privateIPv4($address) || !preg_match('/^([0-9.]+)\/(\d{1,2})$/D', $cidr, $parts)
                || !self::privateIPv4($parts[1]) || (int) $parts[2] < 8 || (int) $parts[2] > 30
                || ((ip2long($parts[1]) ^ ip2long($address)) >> (32 - (int) $parts[2])) !== 0) {
                throw new \RuntimeException('地区 DNS 监听网段无效');
            }
        }
        return strtr(file_get_contents(__DIR__ . '/../agents/regional_exit_dns.sh'), [
            '__ZT_NODE__' => ServerEnroll::bashQuote($member),
            '__DNS_PORT__' => (string) $port,
            '__DNS_ADDRESSES__' => implode(' ', array_map([ServerEnroll::class, 'bashQuote'], array_keys($listeners))),
            '__DNS_SUBNETS__' => implode(' ', array_map([ServerEnroll::class, 'bashQuote'], array_values($listeners))),
        ]);
    }

    private static function privateIPv4($address) {
        return filter_var($address, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) &&
            preg_match('/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/', $address);
    }

    private static function selectionKey($serverId) {
        return 'exit_dns_profile_' . (int) $serverId;
    }

    public static function selected($db, $serverId, array $settings) {
        $default = (string) ($settings['assignments'][(int) $serverId] ?? '');
        if (empty($settings['profiles'])) { return $default; }
        return ServerEnroll::getSetting($db, self::selectionKey($serverId), $default);
    }

    public static function save($db, $serverId, $profile) {
        ServerEnroll::saveSetting($db, self::selectionKey($serverId), $profile);
    }

    public static function optionsFor(array $settings, array $networkIds) {
        $options = [];
        if (!$networkIds) { return $options; }
        foreach ($settings['profiles'] ?? [] as $key => $profile) {
            if (!array_diff($networkIds, array_keys($profile['addresses'] ?? []))) {
                $options[$key] = $profile['label'];
            }
        }
        return $options;
    }

    public static function endpointFor(array $route, array $settings, $selected) {
        if ($route['kind'] !== 'server' || $selected === '') { return null; }
        $profile = $settings['profiles'][$selected] ?? [];
        $address = $profile['addresses'][$route['network_id']] ?? '';
        $port = $profile['port'] ?? 0;
        // A configured route must not fall back to public DNS if its matching
        // network endpoint is removed or has not been provisioned yet.
        if (!self::privateIPv4($address) || !is_int($port) || $port < 1024 || $port > 65535) {
            return ['address' => '', 'port' => 0];
        }
        return ['address' => $address, 'port' => $port];
    }

    public static function legacyPortFor(array $route, array $settings) {
        if ($route['kind'] !== 'server') { return 0; }
        $entry = $settings['servers'][(int) $route['ref_id']] ?? [];
        $port = $entry['port'] ?? 0;
        if (!is_int($port) || $port < 1024 || $port > 65535
            || ($entry['member'] ?? '') !== $route['exit_member']
            || !in_array($route['zt_ip'], (array) ($entry['gateways'] ?? []), true)) {
            return 0;
        }
        return $port;
    }
}
