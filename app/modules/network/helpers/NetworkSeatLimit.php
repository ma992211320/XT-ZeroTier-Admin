<?php
declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/NetworkLifecycle.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';
require_once __DIR__ . '/../../../common/helpers/Security.php';

/**
 * 购买档位授权上限。seat_limit 为空表示不限。
 * 模块：网络授权。已授权同一成员可续期，新成员满员拒绝。
 */
class NetworkSeatLimit
{
    /**
     * @return int|null
     */
    public static function limitOf(array $network)
    {
        if (!array_key_exists('seat_limit', $network) || $network['seat_limit'] === null || $network['seat_limit'] === '') {
            return null;
        }
        $n = (int) $network['seat_limit'];
        return $n > 0 ? $n : null;
    }

    /**
     * 新授权前校验。满员抛异常。
     */
    public static function assertCanAuthorize($db, array $network, $memberId): void
    {
        $limit = self::limitOf($network);
        if ($limit === null) {
            return;
        }
        $memberId = strtolower(trim((string) $memberId));
        $ids = self::authorizedMemberIds($db, $network);
        if ($memberId !== '' && in_array($memberId, $ids, true)) {
            return;
        }
        if (count($ids) >= $limit) {
            throw new \Exception('该网络授权已满（最多 ' . $limit . ' 个）');
        }
    }

    /**
     * @return list<string>
     */
    public static function authorizedMemberIds($db, array $network): array
    {
        $nwid = strtolower(trim((string) ($network['network_id'] ?? '')));
        if ($nwid === '') {
            return [];
        }

        $ids = self::fromController($db, $network, $nwid);
        if ($ids !== null) {
            return $ids;
        }

        $rows = $db->fetchAll(
            'SELECT member_id FROM network_members WHERE network_id = ? AND authorization_status = 1',
            [$nwid]
        ) ?: [];
        $out = [];
        foreach ($rows as $row) {
            $id = strtolower(trim((string) ($row['member_id'] ?? '')));
            if ($id === '' || ZeroTierApi::isControllerNode($id, $nwid)) {
                continue;
            }
            $out[] = $id;
        }
        return array_values(array_unique($out));
    }

    /**
     * @return list<string>|null
     */
    private static function fromController($db, array $network, string $nwid)
    {
        try {
            $credentials = NetworkLifecycle::resolveApiCredentials($db, $network);
            if (!$credentials) {
                return null;
            }
            $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
            $members = $api->getMembers($nwid);
            if (!is_array($members)) {
                return null;
            }
            $out = [];
            foreach ($members as $member) {
                if (empty($member['authorized'])) {
                    continue;
                }
                $id = strtolower(trim((string) ($member['nodeId'] ?? '')));
                if ($id === '' || ZeroTierApi::isControllerNode($id, $nwid)) {
                    continue;
                }
                $out[] = $id;
            }
            return array_values(array_unique($out));
        } catch (\Exception $e) {
            Security::log('读取授权人数失败: ' . $e->getMessage(), 'error');
            return null;
        }
    }
}
