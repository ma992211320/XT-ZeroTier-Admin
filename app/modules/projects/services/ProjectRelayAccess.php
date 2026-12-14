<?php

declare(strict_types=1);

namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once APP_DIR . '/modules/network/services/BoxRelayDirectory.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedNetworkStatus.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\DesktopToken;
use App\Helpers\NetworkLifecycle;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedNetworkStatus;
use App\Helpers\UserZerotier;
use App\Helpers\ZeroTierApi;

final class ProjectRelayAccess
{
    private const TICKET_SECONDS = 40;
    private const PROJECT_SERVICE_PORT = 7820;
    private const MAX_NETWORKS = 8;

    public function __construct(private $db) {}

    public function hostTicket(array $body): string
    {
        $install = self::installId($body);
        $refresh = $body['refresh_token'] ?? null;
        $network = $body['network_id'] ?? null;
        if (!is_string($refresh) || !is_string($network) || !preg_match('/^[a-f0-9]{16}$/D', $network)) {
            throw self::invalid();
        }
        $license = StoragedLicense::findBoundByRefresh($this->db, $install, $refresh);
        $key = self::key();
        if (array_key_exists('host_network', $body)) {
            StoragedNetworkStatus::receive($this->db, $license, $body);
            $license = $this->db->fetchOne(
                'SELECT * FROM storaged_licenses WHERE id = ? AND install_id = ? AND refresh_token_hash = ? AND refresh_revoked_at IS NULL',
                [(int) $license['id'], $install, DesktopToken::hash(trim($refresh))]
            );
            if (!$license) {
                throw self::denied();
            }
            StoragedLicense::assertUsable($license);
        }
        $hostAddresses = StoragedNetworkStatus::addresses($license);
        if ($hostAddresses === []) {
            throw new Fault('RELAY_NO_HOST_NETWORK', '储存端还未上报可用的 ZeroTier 地址', 409);
        }
        $this->requireHostNetwork($network, $hostAddresses);
        return self::signTicket($key, $license, $network, 'host', self::licenseExpiry($license));
    }

    public function clientTicket(array $token, array $body): string
    {
        $user = (int) ($token['user_id'] ?? 0);
        if (($token['product'] ?? null) !== 'client' || $user <= 0 ||
            !$this->db->fetchOne('SELECT id FROM users WHERE id = ?', [$user])) {
            throw new Fault('TOKEN_INVALID', '需要 XT项目管理用户端登录', 401);
        }
        $install = self::installId($body);
        $deviceId = $body['device_id'] ?? null;
        $target = $body['host'] ?? null;
        $reportedNode = strtolower((string) ($token['zerotier_address'] ?? ''));
        $requestedNode = $body['node_id'] ?? '';
        $requestedNetworks = $body['network_ids'] ?? [];
        if (!is_string($deviceId) || !preg_match('/^[A-Za-z0-9._-]{1,64}$/D', $deviceId) ||
            !self::validIpv4($target) || !is_string($requestedNode) ||
            ($requestedNode !== '' && !preg_match('/^[a-f0-9]{10}$/D', $requestedNode)) ||
            !is_array($requestedNetworks) || !array_is_list($requestedNetworks) || count($requestedNetworks) > self::MAX_NETWORKS) {
            throw self::invalid();
        }
        foreach ($requestedNetworks as $item) {
            if (!is_string($item) || !preg_match('/^[a-f0-9]{16}$/D', $item)) {
                throw self::invalid();
            }
        }
        if ($reportedNode !== '' && $requestedNode !== '' && $reportedNode !== $requestedNode) {
            throw self::denied();
        }
        $node = $reportedNode ?: $requestedNode;
        if (!preg_match('/^[a-f0-9]{10}$/D', $node) || UserZerotier::ownerId($this->db, $node) !== $user) {
            throw self::denied();
        }
        $licenses = $this->db->fetchAll('SELECT * FROM storaged_licenses WHERE install_id = ? LIMIT 2', [$install]);
        if (count($licenses) !== 1) {
            throw self::denied();
        }
        $license = $licenses[0];
        $licenseId = (int) $license['id'];
        StoragedLicense::assertUsable($license);
        if (($license['install_id'] ?? null) !== $install || empty($license['refresh_token_hash']) ||
            !empty($license['refresh_revoked_at']) ||
            !in_array($target, StoragedNetworkStatus::addresses($license), true)) {
            throw self::denied();
        }
        $device = $this->approvedDevice($licenseId, $deviceId, $user);
        $source = $device['ip'] ?? null;
        if (!self::validIpv4($source) || $source === $target) {
            throw self::denied();
        }
        $key = self::key();
        $expiry = min(time() + self::TICKET_SECONDS, self::licenseExpiry($license),
            strtotime((string) ($token['expires_at'] ?? '')) ?: 0);
        $seen = DesktopToken::normalizeNwids($token['zerotier_nwids'] ?? []);
        $networks = $this->candidateNetworks($node, $requestedNetworks, $seen);
        [$network, $pathExpiry] = $this->authorizedPath($networks, $node, $source, $target, $expiry);
        // Recheck after the controller round trips so already-pending revocations take effect.
        $current = $this->approvedDevice($licenseId, $deviceId, $user);
        if (($current['ip'] ?? null) !== $source) {
            throw self::denied();
        }
        return self::signTicket($key, $license, $network, 'client', $pathExpiry);
    }

    private function requireHostNetwork(string $network, array $addresses): void
    {
        $api = $this->controller($network);
        if (!$api) {
            throw self::denied();
        }
        $info = $api->getRelayNetworkFresh($network);
        if (!is_array($info) || !BoxRelayDirectory::eligiblePolicy($info, $network)) {
            throw self::denied();
        }
        $bulk = $api->getRelayMembersFresh($network);
        $members = $bulk['data'] ?? null;
        if (!is_array($members) || !array_is_list($members) || count($members) > 256 ||
            ($bulk['meta']['totalCount'] ?? null) !== count($members)) {
            throw self::denied();
        }
        foreach ($members as $member) {
            if (($member['nwid'] ?? null) === $network && ($member['authorized'] ?? null) === true &&
                is_array($member['ipAssignments'] ?? null) && array_intersect($addresses, $member['ipAssignments'])) {
                return;
            }
        }
        throw self::denied();
    }

    private function approvedDevice(int $license, string $deviceId, int $user): array
    {
        $device = $this->db->fetchOne(
            'SELECT device_id, account_id, status, ip FROM storaged_acl_devices WHERE license_id = ? AND device_id = ?',
            [$license, $deviceId]
        );
        $account = (int) ($device['account_id'] ?? 0);
        // Older registered devices can lack a signed account in the snapshot. They still need the
        // exact controller-verified source IP below and their existing device secret on the storage.
        if (($device['device_id'] ?? null) !== $deviceId || ($device['status'] ?? null) !== 'approved' ||
            ($account !== 0 && $account !== $user) || $this->db->fetchOne(
                "SELECT id FROM storaged_acl_commands WHERE license_id = ? AND device_id = ? AND action = 'revoke' AND status = 'pending' LIMIT 1",
                [$license, $deviceId]
            )) {
            throw self::denied();
        }
        return $device;
    }

    private function candidateNetworks(string $node, array $requested, string $reported): array
    {
        $known = $this->db->fetchAll(
            'SELECT network_id FROM network_members WHERE member_id = ? AND authorization_status = 1
                AND (expiry_at IS NULL OR expiry_at > NOW()) ORDER BY authorized_at DESC LIMIT 8',
            [$node]
        );
        $candidates = array_merge($requested, explode(',', $reported), array_column($known, 'network_id'));
        return array_slice(array_values(array_unique(array_filter($candidates,
            static fn($id) => is_string($id) && preg_match('/^[a-f0-9]{16}$/D', $id)))), 0, self::MAX_NETWORKS);
    }

    /** Return the verified common network together with the lease expiry. */
    private function authorizedPath(array $networks, string $node, string $source, string $target, int $expiry): array
    {
        foreach ($networks as $network) {
            $api = $this->controller($network);
            if (!$api) {
                continue;
            }
            try {
                $member = $api->getMemberFresh($network, $node);
                if (($member['authorized'] ?? null) !== true || ($member['nwid'] ?? null) !== $network ||
                    !is_array($member['ipAssignments'] ?? null) || !in_array($source, $member['ipAssignments'], true)) {
                    continue;
                }
                // Reuse the live network flow rules, target uniqueness, SSO and expiry checks.
                // The address/port here is only an authorization lookup; the relay does not dial it.
                $path = BoxRelayDirectory::authorizeStreamTarget($this->db,
                    ['network_id' => $network, 'node_id' => $node, 'expires_at' => $expiry],
                    $target . ':' . self::PROJECT_SERVICE_PORT);
                return [$network, (int) $path['expires_at']];
            } catch (\Exception) {
                // An unavailable controller or an ineligible network cannot authorize a transfer.
                continue;
            }
        }
        throw self::denied();
    }

    private function controller(string $network): ?ZeroTierApi
    {
        $row = $this->db->fetchOne(
            "SELECT server_id, api_url, api_key FROM networks WHERE network_id = ? AND deleted_at IS NULL
                AND COALESCE(lifecycle_status, 'active') = 'active' AND (expiry_date IS NULL OR expiry_date > NOW())",
            [$network]
        );
        $creds = $row ? NetworkLifecycle::resolveApiCredentials($this->db, $row) : null;
        return $creds ? new ZeroTierApi($creds['api_url'], $creds['api_key']) : null;
    }

    /** Tickets authenticate a side of one upgrade. Application device credentials remain separate. */
    public static function signTicket(string $key, array $license, string $network, string $role, int $expires): string
    {
        $now = time();
        $expires = min($now + self::TICKET_SECONDS, $expires);
        $install = StoragedLicense::normalizeInstallId((string) ($license['install_id'] ?? ''));
        $id = (int) ($license['id'] ?? 0);
        if ($expires <= $now || $id <= 0 || $install === '' || !preg_match('/^[a-f0-9]{16}$/D', $network) ||
            !in_array($role, ['host', 'client'], true)) {
            throw self::denied();
        }
        // Install IDs aren't a global unique DB key. Another license must never claim this slot.
        $storage = hash('sha256', $id . ':' . $install . ':' . $network);
        $payload = $storage . '.' . $role . '.' . $expires . '.' . bin2hex(random_bytes(16));
        return $payload . '.' . hash_hmac('sha256', $payload, $key);
    }

    private static function key(): string
    {
        $file = getenv('XT_PROJECT_RELAY_KEY_FILE') ?: '/etc/xt-project-relay/secret';
        $key = is_readable($file) ? trim((string) file_get_contents($file, false, null, 0, 129)) : '';
        if (!preg_match('/^[a-f0-9]{64}$/D', $key)) {
            throw new Fault('RELAY_UNAVAILABLE', '公网中转服务暂不可用', 503);
        }
        return $key;
    }

    private static function licenseExpiry(array $license): int
    {
        return strtotime((string) ($license['expires_at'] ?? '')) ?: 0;
    }

    private static function installId(array $body): string
    {
        $value = $body['install_id'] ?? null;
        $install = is_string($value) ? StoragedLicense::normalizeInstallId($value) : '';
        if ($install === '') {
            throw self::invalid();
        }
        return $install;
    }

    private static function validIpv4($value): bool
    {
        return is_string($value) && filter_var($value, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) !== false;
    }

    private static function invalid(): Fault
    {
        return new Fault('INVALID_INPUT', '公网中转参数无效', 400);
    }

    private static function denied(): Fault
    {
        return new Fault('RELAY_FORBIDDEN', '无法确认储存端、本机设备和 ZeroTier 网络授权', 403);
    }
}
