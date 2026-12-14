<?php
namespace App\Helpers;

use App\Helpers\ZeroTierApi;

require_once __DIR__ . '/NetworkIpPool.php';

class NetworkLifecycle {
    const GRACE_DAYS = 7;

    public static function run($db) {
        Schema::ensure($db);

        $summary = [
            'expired' => 0,
            'deleted' => 0,
            'errors' => 0,
        ];

        self::expireNetworks($db, $summary);
        self::sendGraceReminders($db);
        self::deleteNetworksAfterGrace($db, $summary);

        return $summary;
    }

    private static function expireNetworks($db, &$summary) {
        $now = date('Y-m-d H:i:s');
        $networks = $db->fetchAll(
            "SELECT * FROM networks
             WHERE lifecycle_status = 'active'
               AND expiry_date IS NOT NULL
               AND expiry_date < ?
               AND (deleted_at IS NULL)",
            [$now]
        );

        foreach ($networks as $network) {
            try {
                self::deauthorizeAllMembers($db, $network);

                $graceUntil = date('Y-m-d H:i:s', strtotime('+' . self::GRACE_DAYS . ' days'));
                $db->execute(
                    "UPDATE networks SET lifecycle_status = 'expired', status = 'inactive', expired_at = ?, grace_until = ?, updated_at = NOW() WHERE id = ?",
                    [$now, $graceUntil, $network['id']]
                );

                self::notifyOwner($db, $network, '您的网络「' . $network['name'] . '」已到期，全部节点授权已取消。请在 ' . self::GRACE_DAYS . ' 天内续费，否则网络将被注销。');
                Security::log('网络已过期: ' . $network['network_id'] . ', 宽限期至 ' . $graceUntil, 'info');
                $summary['expired']++;
            } catch (\Exception $e) {
                Security::log('网络过期处理失败 ID=' . $network['id'] . ': ' . $e->getMessage(), 'error');
                $summary['errors']++;
            }
        }
    }

    private static function sendGraceReminders($db) {
        $networks = $db->fetchAll(
            "SELECT * FROM networks
             WHERE lifecycle_status = 'expired'
               AND grace_until IS NOT NULL
               AND deleted_at IS NULL"
        );

        $now = time();
        foreach ($networks as $network) {
            $graceTs = strtotime($network['grace_until']);
            if (!$graceTs || $graceTs <= $now) {
                continue;
            }
            $daysLeft = (int) ceil(($graceTs - $now) / 86400);
            if (!in_array($daysLeft, [7, 3, 1], true)) {
                continue;
            }

            self::notifyOwner(
                $db,
                $network,
                '您的网络「' . $network['name'] . '」宽限期剩余 ' . $daysLeft . ' 天，请尽快续费，否则 Network ID 将被注销。'
            );
        }
    }

    private static function deleteNetworksAfterGrace($db, &$summary) {
        $now = date('Y-m-d H:i:s');
        $networks = $db->fetchAll(
            "SELECT * FROM networks
             WHERE lifecycle_status = 'expired'
               AND grace_until IS NOT NULL
               AND grace_until < ?
               AND deleted_at IS NULL",
            [$now]
        );

        foreach ($networks as $network) {
            try {
                $credentials = self::resolveApiCredentials($db, $network);
                if ($credentials) {
                    $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                    try {
                        $api->deleteNetwork($network['network_id']);
                    } catch (\Exception $e) {
                        // 删除请求超时但控制器其实删掉了：
                        // 之后每小时重删都是 404，数据库永远停在「已过期」。按控制器实际情况记账。
                        if (self::networkExists($api, $network['network_id'])) {
                            throw $e;
                        }
                        Security::log('网络删除请求报错但控制器上已不存在，按已注销记录: ' . $network['network_id'] . '（' . $e->getMessage() . '）', 'info');
                    }
                }

                $db->execute(
                    "UPDATE networks SET lifecycle_status = 'deleted', status = 'inactive', deleted_at = ?, updated_at = NOW() WHERE id = ?",
                    [$now, $network['id']]
                );

                $db->execute(
                    'UPDATE platform_products SET is_active = 0, updated_at = NOW() WHERE network_id = ?',
                    [$network['id']]
                );

                $db->execute(
                    'UPDATE network_members SET authorization_status = 0 WHERE network_id = ?',
                    [$network['network_id']]
                );

                self::notifyOwner($db, $network, '您的网络「' . $network['name'] . '」（' . $network['network_id'] . '）因逾期未续费已被注销。');
                Security::log('网络已注销: ' . $network['network_id'], 'info');
                $summary['deleted']++;
            } catch (\Exception $e) {
                Security::log('网络注销失败 ID=' . $network['id'] . ': ' . $e->getMessage(), 'error');
                $summary['errors']++;
            }
        }
    }

    private static function deauthorizeAllMembers($db, $network) {
        $credentials = self::resolveApiCredentials($db, $network);
        if (!$credentials) {
            throw new \Exception('网络 API 配置不完整，无法取消授权');
        }

        $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
        $members = $api->getMembers($network['network_id']);

        if (!is_array($members)) {
            $members = [];
        }

        foreach ($members as $member) {
            $memberId = $member['nodeId'] ?? null;
            if (!$memberId) {
                continue;
            }

            $wasAuthorized = !empty($member['authorized']);
            if ($wasAuthorized) {
                $api->deauthorizeMember($network['network_id'], $memberId);
            }

            // 记下「因到期被停」的成员，续费后 restore() 按这个恢复，不会把从没批过的节点放进来
            $db->execute(
                'UPDATE network_members SET authorization_status = 0, expiry_suspended = ? WHERE network_id = ? AND member_id = ?',
                [$wasAuthorized ? 1 : 0, $network['network_id'], $memberId]
            );
        }
    }

    /**
     * 续费或后台延长到期后恢复网络，返回做了什么。
     *
     * 以前续费只改数据库里的到期日：到期时停掉的成员授权不会回来，
     * 宽限期后被控制器删掉的网络也不会回来——交了钱网络照样用不了。
     * 现在：控制器上没有就按原 Network ID 重建（同一控制器可以重建同一 ID，
     * 设备不用重新加入）；重新授权到期时停掉的成员和服务器自身；状态改回正常。
     *
     * @param array      $network networks 表的一行
     * @param array|null $pool    重建时用的 IP 池（cidr/ipRangeStart/ipRangeEnd）。
     *                            空则按席位新派一个网段——这时成员 IP 会变。
     * @return array{recreated:bool,authorized:int,pool:?array}
     */
    public static function restore($db, array $network, ?array $pool = null) {
        Schema::ensure($db);
        $credentials = self::resolveApiCredentials($db, $network);
        if (!$credentials) {
            throw new \Exception('网络 API 配置不完整，无法恢复网络');
        }
        $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
        $nwid = $network['network_id'];
        $result = ['recreated' => false, 'authorized' => 0, 'pool' => null];

        if (!self::networkExists($api, $nwid)) {
            $api->updateNetwork($nwid, [
                'name' => $network['name'],
                'private' => true,
                'v4AssignMode' => ['zt' => true],
            ]);
            if ($pool === null) {
                $seats = !empty($network['seat_limit']) ? (int) $network['seat_limit'] : 50;
                $pool = NetworkIpPool::generatePoolForSeats($seats, NetworkIpPool::collectUsedCidrs($api));
            }
            $result['pool'] = NetworkIpPool::applyPool($api, $nwid, $pool);
            $result['recreated'] = true;
            try {
                $api->joinControllerAsServer($nwid);
            } catch (\Exception $e) {
                Security::log('恢复网络后控制器加入失败: ' . $e->getMessage(), 'error');
            }
            Security::log('已按原 Network ID 重建网络: ' . $nwid . '，网段 ' . $result['pool']['cidr'], 'info');
        }

        $members = $db->fetchAll(
            // 按席位单独买的节点自己到期了就不恢复，等它续费
            'SELECT member_id FROM network_members WHERE network_id = ? AND (authorization_status = 1 OR expiry_suspended = 1)
               AND (expiry_at IS NULL OR expiry_at > NOW())',
            [$nwid]
        );
        foreach ($members as $m) {
            $api->authorizeMember($nwid, $m['member_id'], true);
            $db->execute(
                'UPDATE network_members SET authorization_status = 1, expiry_suspended = 0 WHERE network_id = ? AND member_id = ?',
                [$nwid, $m['member_id']]
            );
            $result['authorized']++;
        }

        $wasDeleted = ($network['lifecycle_status'] ?? '') === 'deleted';
        $db->execute(
            "UPDATE networks SET status = 'active', lifecycle_status = 'active', expired_at = NULL, grace_until = NULL, deleted_at = NULL, updated_at = NOW() WHERE id = ?",
            [$network['id']]
        );
        if ($wasDeleted) {
            // 注销时连带下架的商品，恢复时一起上架
            $db->execute('UPDATE platform_products SET is_active = 1, updated_at = NOW() WHERE network_id = ?', [$network['id']]);
        }
        Security::log('网络已恢复: ' . $nwid . '，重新授权 ' . $result['authorized'] . ' 个成员' . ($result['recreated'] ? '（控制器上已重建）' : ''), 'info');
        return $result;
    }

    /**
     * 控制器上是否还有这个网络。
     */
    public static function networkExists(ZeroTierApi $api, $networkId) {
        $all = $api->getAllNetworks(true);
        return is_array($all) && in_array($networkId, $all, true);
    }

    public static function resolveApiCredentials($db, $network) {
        $apiUrl = $network['api_url'] ?? null;
        $apiKey = $network['api_key'] ?? null;

        if ((empty($apiKey) || empty($apiUrl)) && !empty($network['server_id'])) {
            $server = $db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server && !empty($server['ip']) && !empty($server['port']) && !empty($server['api_token'])) {
                $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
                $apiKey = $server['api_token'];
            }
        }

        if (empty($apiKey) || empty($apiUrl)) {
            return null;
        }

        return [
            'api_url' => $apiUrl,
            'api_key' => $apiKey,
        ];
    }

    private static function notifyOwner($db, $network, $message) {
        if (empty($network['user_id'])) {
            return;
        }

        $db->execute(
            'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
            [$network['user_id'], 'system', $message]
        );
    }
}
