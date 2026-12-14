<?php
namespace App\Services;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../helpers/NetworkIpPool.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';
require_once __DIR__ . '/../../../common/helpers/Security.php';

use App\Helpers\Schema;
use App\Helpers\NetworkIpPool;
use App\Helpers\ZeroTierApi;
use App\Helpers\Security;

class NetworkProvisionService {
    private $db;

    public function __construct($db) {
        $this->db = $db;
        Schema::ensure($db);
    }

    public function getServer($serverId) {
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [(int) $serverId]);
        if (!$server) {
            throw new \Exception('服务器不存在');
        }
        return $server;
    }

    public function createApi(array $server) {
        $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
        return [
            'api_url' => $apiUrl,
            'api' => new ZeroTierApi($apiUrl, $server['api_token']),
        ];
    }

    public function isNameAvailable($serverId, $name, $excludeNetworkDbId = 0) {
        if ((int) $serverId <= 0) {
            return ['available' => false, 'message' => '请先选择服务器'];
        }
        $name = trim((string) $name);
        if ($name === '') {
            return ['available' => false, 'message' => '请输入网络名称'];
        }
        if (mb_strlen($name) < 2 || mb_strlen($name) > 50) {
            return ['available' => false, 'message' => '网络名称长度为 2–50 个字符'];
        }

        $sql = "SELECT id FROM networks
                WHERE server_id = ? AND name = ?
                  AND (lifecycle_status IS NULL OR lifecycle_status <> 'deleted')";
        $params = [(int) $serverId, $name];
        if ((int) $excludeNetworkDbId > 0) {
            $sql .= ' AND id <> ?';
            $params[] = (int) $excludeNetworkDbId;
        }
        $local = $this->db->fetchOne($sql, $params);
        if ($local) {
            return ['available' => false, 'message' => '该名称已被使用，请改名'];
        }

        try {
            $server = $this->getServer($serverId);
            $created = $this->createApi($server);
            $api = $created['api'];
            $networkIds = $api->getAllNetworks();
            if (is_array($networkIds)) {
                foreach ($networkIds as $nwid) {
                    try {
                        $info = $api->getNetworkInfo($nwid);
                        if (isset($info['name']) && (string) $info['name'] === $name) {
                            return ['available' => false, 'message' => '控制器上已有同名网络，请改名'];
                        }
                    } catch (\Exception $e) {
                        // 单个网络读取失败不影响其它
                    }
                }
            }
        } catch (\Exception $e) {
            Security::log('名称查重读控制器失败: ' . $e->getMessage(), 'error');
        }

        return ['available' => true, 'message' => '名称可用'];
    }

    public function previewPool($serverId, $seats = 50) {
        $server = $this->getServer($serverId);
        $created = $this->createApi($server);
        $used = NetworkIpPool::collectUsedCidrs($created['api']);
        return NetworkIpPool::generatePoolForSeats((int) $seats, $used);
    }

    /**
     * 创建并开通网络：查重、配池、写路由、IPv4 自动分配、落库。
     *
     * @param array $options server_id, name, owner_user_id, pool?, seat_limit?, expiry_at?, duration_days?
     */
    public function provision(array $options) {
        $serverId = (int) ($options['server_id'] ?? 0);
        $name = trim((string) ($options['name'] ?? ''));
        $ownerUserId = (int) ($options['owner_user_id'] ?? 0);
        if ($serverId <= 0) {
            throw new \Exception('请选择服务器');
        }
        if ($ownerUserId <= 0) {
            throw new \Exception('请指定网络归属用户');
        }

        $check = $this->isNameAvailable($serverId, $name);
        if (empty($check['available'])) {
            throw new \Exception($check['message'] ?? '网络名称不可用');
        }

        $server = $this->getServer($serverId);
        $createdApi = $this->createApi($server);
        $api = $createdApi['api'];
        $apiUrl = $createdApi['api_url'];

        $usedCidrs = NetworkIpPool::collectUsedCidrs($api);
        $seatLimit = isset($options['seat_limit']) && $options['seat_limit'] !== '' && $options['seat_limit'] !== null
            ? (int) $options['seat_limit']
            : null;
        if ($seatLimit !== null && $seatLimit <= 0) {
            $seatLimit = null;
        }

        if (!empty($options['pool'])) {
            $pool = NetworkIpPool::normalizePool($options['pool']);
            if (NetworkIpPool::overlapsAny($pool['cidr'], $usedCidrs)) {
                throw new \Exception('该 IP 池网段已被占用，请换一个');
            }
        } else {
            $pool = NetworkIpPool::generatePoolForSeats($seatLimit !== null ? $seatLimit : 50, $usedCidrs);
        }

        $expiryAt = $options['expiry_at'] ?? null;
        if (!$expiryAt && !empty($options['duration_days'])) {
            $expiryAt = date('Y-m-d H:i:s', strtotime('+' . (int) $options['duration_days'] . ' days'));
        }

        $created = $api->createNetwork(['name' => $name, 'private' => true]);
        $nwid = $created['nwid'] ?? ($created['id'] ?? null);
        if (!$nwid) {
            throw new \Exception('创建网络失败：未返回 Network ID');
        }

        try {
            $pool = NetworkIpPool::applyPool($api, $nwid, $pool);
        } catch (\Exception $e) {
            $this->safeDeleteNetwork($api, $nwid);
            throw new \Exception('网络 IP 池配置失败: ' . $e->getMessage());
        }

        $moonId = substr((string) $nwid, 0, 10);

        try {
            $this->db->execute(
                'INSERT INTO networks (user_id, network_id, name, moon_id, server_id, api_url, api_key, status, lifecycle_status, expiry_date, seat_limit, created_at, updated_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())',
                [
                    $ownerUserId,
                    $nwid,
                    $name,
                    $moonId,
                    $serverId,
                    $apiUrl,
                    $server['api_token'],
                    'active',
                    'active',
                    $expiryAt,
                    $seatLimit,
                ]
            );
            $networkDbId = (int) $this->db->lastInsertId();
        } catch (\Exception $e) {
            $this->safeDeleteNetwork($api, $nwid);
            throw $e;
        }

        try {
            $controllerNodeId = $api->joinControllerAsServer($nwid);
            $this->upsertServerMember($nwid, $controllerNodeId);
        } catch (\Exception $e) {
            Security::log('开通后控制器加入网络失败: ' . $e->getMessage(), 'error');
        }

        return [
            'network_db_id' => $networkDbId,
            'network_id' => $nwid,
            'network_name' => $name,
            'moon_id' => $moonId,
            'ip_pool' => $pool,
            'expiry_at' => $expiryAt,
            'server_id' => $serverId,
            'api_url' => $apiUrl,
            'seat_limit' => $seatLimit,
        ];
    }

    /**
     * 为未分配网络补开通：写池/路由后迁入 networks。
     */
    public function adoptUnassigned($unassignedId, $ownerUserId, array $pool = null) {
        $row = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [(int) $unassignedId]);
        if (!$row) {
            throw new \Exception('未分配网络不存在');
        }

        $exists = $this->db->fetchOne('SELECT id FROM networks WHERE network_id = ?', [$row['network_id']]);
        if ($exists) {
            throw new \Exception('该 Network ID 已在网络列表中');
        }

        $server = $this->getServer($row['server_id']);
        $createdApi = $this->createApi($server);
        $api = $createdApi['api'];

        if ($pool) {
            $pool = NetworkIpPool::normalizePool($pool);
        } else {
            $pool = NetworkIpPool::generatePoolForSeats(50, NetworkIpPool::collectUsedCidrs($api));
        }
        $pool = NetworkIpPool::applyPool($api, $row['network_id'], $pool);

        $moonId = substr((string) $row['network_id'], 0, 10);

        $this->db->beginTransaction();
        try {
            $this->db->execute(
                'INSERT INTO networks (user_id, network_id, name, moon_id, server_id, api_url, api_key, status, lifecycle_status, created_at, updated_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())',
                [
                    (int) $ownerUserId,
                    $row['network_id'],
                    $row['name'],
                    $moonId,
                    $row['server_id'],
                    $createdApi['api_url'],
                    $server['api_token'],
                    'active',
                    'active',
                ]
            );
            $networkDbId = (int) $this->db->lastInsertId();
            $this->db->execute('DELETE FROM unassigned_networks WHERE id = ?', [(int) $unassignedId]);
            $this->db->commit();
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }

        return [
            'network_db_id' => $networkDbId,
            'network_id' => $row['network_id'],
            'network_name' => $row['name'],
            'ip_pool' => $pool,
        ];
    }

    /**
     * 将当前控制器上已有、库里没有的网络收入本系统，不改 IP 池或路由。
     */
    public function adoptControllerNetwork($serverId, $nwid, $ownerUserId) {
        $nwid = strtolower(trim((string) $nwid));
        if (!preg_match('/^[0-9a-f]{16}$/', $nwid)) {
            throw new \Exception('Network ID 无效');
        }
        if ((int) $ownerUserId <= 0) {
            throw new \Exception('请指定归属用户');
        }

        $exists = $this->db->fetchOne('SELECT id FROM networks WHERE network_id = ?', [$nwid]);
        if ($exists) {
            throw new \Exception('该 Network ID 已在网络列表中');
        }

        $server = $this->getServer($serverId);
        $createdApi = $this->createApi($server);
        $api = $createdApi['api'];

        try {
            $info = $api->getNetworkInfo($nwid);
        } catch (\Exception $e) {
            throw new \Exception('当前控制器上没有该网络');
        }
        if (!is_array($info) || empty($info)) {
            throw new \Exception('当前控制器上没有该网络');
        }

        $name = trim((string) ($info['name'] ?? ''));
        if ($name === '') {
            $name = '未命名-' . substr($nwid, -6);
        }
        $name = mb_substr($name, 0, 80);

        $moonId = '';
        try {
            $status = $api->getStatus();
            if (!empty($status['address'])) {
                $moonId = (string) $status['address'];
            }
        } catch (\Exception $e) {
            $moonId = '';
        }
        if ($moonId === '') {
            $moonId = substr($nwid, 0, 10);
        }

        $this->db->execute(
            'INSERT INTO networks (user_id, network_id, name, moon_id, server_id, api_url, api_key, status, lifecycle_status, created_at, updated_at)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NOW(), NOW())',
            [
                (int) $ownerUserId,
                $nwid,
                $name,
                $moonId,
                (int) $serverId,
                $createdApi['api_url'],
                $server['api_token'],
                'active',
                'active',
            ]
        );

        return [
            'network_db_id' => (int) $this->db->lastInsertId(),
            'network_id' => $nwid,
            'network_name' => $name,
        ];
    }

    private function upsertServerMember($nwid, $nodeId) {
        $existing = $this->db->fetchOne(
            'SELECT id FROM network_members WHERE network_id = ? AND member_id = ?',
            [$nwid, $nodeId]
        );
        if ($existing) {
            $this->db->execute(
                'UPDATE network_members SET member_name = ?, authorized_at = NOW(), expiry_at = NULL, authorization_status = 1 WHERE network_id = ? AND member_id = ?',
                ['服务器', $nwid, $nodeId]
            );
            return;
        }
        $this->db->execute(
            'INSERT INTO network_members (network_id, member_id, member_name, authorized_at, expiry_at, authorization_status) VALUES (?, ?, ?, NOW(), NULL, 1)',
            [$nwid, $nodeId, '服务器']
        );
    }

    private function safeDeleteNetwork(ZeroTierApi $api, $nwid) {
        try {
            $api->deleteNetwork($nwid);
        } catch (\Exception $cleanup) {
            Security::log('开通失败回滚删网失败: ' . $cleanup->getMessage(), 'error');
        }
    }
}
