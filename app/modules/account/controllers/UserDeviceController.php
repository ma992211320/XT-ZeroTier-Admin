<?php
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once DB_DIR . '/Connection.php';

use App\Helpers\Security;
use App\Helpers\Schema;
use App\Helpers\UserZerotier;

/**
 * 「我的设备」：账号绑定的 ZeroTier 节点，在哪些网络、是否在线、最后在线时间。
 * 在网数据来自每分钟定时任务写的 zerotier_device_seen，打开页面不查控制器。
 */
class UserDeviceController
{
    // 定时任务每分钟写一次，超过这么久没更新就不当它在线
    const SEEN_FRESH_SECONDS = 180;

    private $db;

    public function __construct()
    {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    public function index()
    {
        $userId = (int) $_SESSION['user']['id'];
        $isAdmin = ($_SESSION['user']['role'] ?? '') === 'admin';
        $nodes = $this->db->fetchAll(
            'SELECT address, device_name, source, created_at FROM user_zerotier_nodes WHERE user_id = ? ORDER BY id ASC',
            [$userId]
        ) ?: [];
        // users.zerotier_id 还没进表的老账号
        $listed = array_column($nodes, 'address');
        foreach (UserZerotier::listAddresses($this->db, $userId) as $addr) {
            if (!in_array($addr, $listed, true)) {
                $nodes[] = ['address' => $addr, 'device_name' => '', 'source' => 'manual', 'created_at' => null];
            }
        }

        $devices = [];
        foreach ($nodes as $node) {
            $addr = $node['address'];
            $seen = $this->db->fetchAll(
                'SELECT s.*, TIMESTAMPDIFF(SECOND, s.updated_at, NOW()) AS age, n.id AS net_db_id, n.name AS net_name, n.user_id AS net_owner,
                        EXISTS (SELECT 1 FROM network_users nu WHERE nu.network_id = n.id AND nu.user_id = ?) AS net_member
                 FROM zerotier_device_seen s LEFT JOIN networks n ON n.network_id = s.network_id
                 WHERE s.address = ? ORDER BY s.online DESC, s.network_id',
                [$userId, $addr]
            ) ?: [];
            $mesh = $this->db->fetchOne('SELECT hostname, os, version, last_seen_at FROM mesh_devices WHERE node_id = ?', [$addr]);
            $router = $this->db->fetchOne('SELECT name, last_seen_at FROM router_devices WHERE address = ? AND revoked_at IS NULL', [$addr]);

            // 手动填的地址没验证过是不是本人设备，别人的网络只显示网络 ID
            $verified = $node['source'] !== 'manual' || $mesh || $router;
            $networks = [];
            $online = false;
            $lastOnline = null;
            foreach ($seen as $s) {
                $netOnline = (int) $s['online'] === 1 && (int) $s['age'] <= self::SEEN_FRESH_SECONDS;
                $online = $online || $netOnline;
                $lastOnline = max($lastOnline, $netOnline ? date('Y-m-d H:i:s') : $s['last_online_at']);
                $canSee = $isAdmin || $verified || (int) $s['net_owner'] === $userId || !empty($s['net_member']);
                $networks[] = [
                    'nwid' => $s['network_id'],
                    'name' => $canSee ? (string) $s['net_name'] : '',
                    'ip' => $canSee ? (string) $s['ip'] : '',
                    'authorized' => (int) $s['authorized'] === 1,
                    'online' => $netOnline,
                ];
            }
            foreach ([$mesh, $router] as $other) {
                if ($other && !empty($other['last_seen_at'])) {
                    $lastOnline = max($lastOnline, $other['last_seen_at']);
                }
            }
            if ($router) {
                $kind = '路由器';
            } elseif ($mesh) {
                $kind = 'XT组网助手' . ($mesh['os'] === 'linux' ? '（Linux）' : '');
            } else {
                $kind = '';
            }
            $name = trim((string) $node['device_name']);
            if ($name === '') {
                $name = $router ? (string) $router['name'] : ($mesh ? (string) $mesh['hostname'] : '');
            }
            $devices[] = [
                'address' => $addr,
                'name' => $name,
                'kind' => $kind,
                'auto' => $node['source'] === 'auto',
                'networks' => $networks,
                'online' => $online,
                'last_online' => $lastOnline,
            ];
        }
        // 在线的排前面
        usort($devices, function ($a, $b) {
            return [(int) $b['online'], (string) $b['last_online']] <=> [(int) $a['online'], (string) $a['last_online']];
        });

        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/account/views/user/devices.php';
    }

    public function post()
    {
        $userId = (int) $_SESSION['user']['id'];
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->back('页面已过期，请刷新后重试', false);
        }
        $action = (string) ($_POST['action'] ?? '');
        $address = UserZerotier::normalize((string) ($_POST['address'] ?? ''));
        // 存原文，页面输出时再转义
        $name = mb_substr(trim(preg_replace('/[\x00-\x1F\x7F]/u', '', (string) ($_POST['device_name'] ?? ''))), 0, 60);
        if (!UserZerotier::valid($address)) {
            $this->back('ZeroTier ID 必须是 10 位，由 0-9 和 a-f 组成', false);
        }

        if ($action === 'add') {
            $owner = UserZerotier::ownerId($this->db, $address);
            if ($owner !== null && $owner !== $userId) {
                $this->back('这个 ZeroTier ID 已经被其他账号绑定了', false);
            }
            if ($owner === $userId) {
                $this->back('这个设备已经在你的列表里了', false);
            }
            try {
                UserZerotier::bind($this->db, $userId, $address, $name);
            } catch (\RuntimeException $e) {
                $this->back('这个 ZeroTier ID 已经被其他账号绑定了', false);
            }
            Security::log('网页绑定节点: user_id=' . $userId . ' address=' . $address);
            $this->back('已添加设备 ' . $address, true);
        }

        $row = $this->db->fetchOne('SELECT id FROM user_zerotier_nodes WHERE user_id = ? AND address = ?', [$userId, $address]);
        if ($action === 'rename') {
            if (!$row) {
                // 只在 users.zerotier_id 里的老数据，先补进表
                UserZerotier::bind($this->db, $userId, $address, $name);
            } else {
                $this->db->execute('UPDATE user_zerotier_nodes SET device_name = ? WHERE id = ?', [$name, (int) $row['id']]);
            }
            $this->back('名称已保存', true);
        }
        if ($action === 'unbind') {
            if (!UserZerotier::unbind($this->db, $userId, $address)) {
                $this->back('这个设备不在你的账号下', false);
            }
            $_SESSION['user']['zerotier_id'] = $this->db->fetchOne('SELECT zerotier_id FROM users WHERE id = ?', [$userId])['zerotier_id'] ?? null;
            Security::log('网页解绑节点: user_id=' . $userId . ' address=' . $address);
            $this->back('已解绑 ' . $address . '。设备还在网络里，只是不再算在你的账号下', true);
        }
        $this->back('未知操作', false);
    }

    private function back($message, $ok)
    {
        $_SESSION[$ok ? 'success' : 'error'] = htmlspecialchars($message, ENT_QUOTES, 'UTF-8');
        header('Location: /user/devices');
        exit;
    }
}
