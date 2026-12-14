<?php
namespace App\Services;

require_once APP_DIR . '/modules/monitor/services/MonitorAccess.php';
require_once APP_DIR . '/modules/router/services/RouterSiteRoutes.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\NetworkIpPool;

final class MonitorChannels
{
    public function __construct(private $db, private int $user) {}

    private function key(): string
    {
        $file = getenv('XT_MONITOR_RELAY_KEY_FILE') ?: '/etc/xt-monitor-relay/secret';
        $key = is_readable($file) ? trim((string) file_get_contents($file)) : '';
        if (!preg_match('/^[a-f0-9]{64}$/D', $key)) {
            throw new Fault('MEDIA_RELAY_UNAVAILABLE', '摄像机备用通道服务暂不可用', 503);
        }
        return $key;
    }

    public static function ticket(string $key, string $id, string $role, int $expires): string
    {
        $data = "$id.$role.$expires";
        return $data . '.' . hash_hmac('sha256', $data, $key);
    }

    private function access(int $id, string $network, bool $connecting): array
    {
        $access = new MonitorAccess($this->db, $this->user);
        $access->requireRemoteService();
        $router = $this->db->fetchOne(
            'SELECT * FROM router_devices WHERE id=? AND user_id=? AND revoked_at IS NULL' . ($connecting ? ' FOR UPDATE' : ''),
            [$id, $this->user]
        );
        if (!$router || !$access->routerNetworks($router, [$network], !$connecting)) {
            throw new Fault('MEDIA_FORBIDDEN', '该摄像机的现场路由器或网络授权已失效', 403);
        }
        $status = json_decode($router['status_json'] ?? '{}', true) ?: [];
        if (version_compare((string) ($status['version'] ?? '0'), '1.1.15', '<')) {
            throw new Fault('PLUGIN_OLD', '备用通道需要路由器插件 1.1.15 或更新版本', 409);
        }
        return $router;
    }

    private function ensure(): void
    {
        try {
            $this->db->fetchOne('SELECT id FROM monitor_channels LIMIT 1');
        } catch (\PDOException $error) {
            if ($error->getCode() !== '42S02') {
                throw $error;
            }
            $this->db->execute(file_get_contents(DB_DIR . '/migrations/20261109_monitor_channels.sql'));
        }
    }

    public static function route($db, int $router, string $network): ?array
    {
        try {
            $row = $db->fetchOne('SELECT lan,target,gateway FROM router_site_routes WHERE router_id=? AND network_id=? AND published=1',
                [$router, $network]);
            return $row ?: null;
        } catch (\PDOException $error) {
            if ($error->getCode() !== '42S02') {
                throw $error;
            }
            return null;
        }
    }

    public function bind(array $body): array
    {
        $job = $body['job'] ?? '';
        $nwid = $body['network_id'] ?? '';
        $router = $body['router_id'] ?? null;
        $address = $body['address'] ?? '';
        $port = $body['port'] ?? null;
        if (!is_int($router) || $router < 1 || !is_string($nwid) || !preg_match('/^[a-f0-9]{16}$/D', $nwid)
            || !is_string($job) || !preg_match('/^[a-f0-9]{32}$/D', $job)
            || !is_string($address) || !filter_var($address, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)
            || !is_int($port) || $port < 1 || $port > 65535) {
            throw new Fault('INVALID_INPUT', '摄像机通道参数无效', 400);
        }
        $this->access($router, $nwid, false);
        $this->key();
        $request = json_encode(['kind' => 'onvif_discovery', 'network_id' => $nwid]);
        $row = $this->db->fetchOne(
            'SELECT response_json FROM router_console_requests WHERE id=? AND router_id=? AND request_json=? AND created_at>?',
            [$job, $router, $request, date('Y-m-d H:i:s', time()-900)]
        );
        $scan = json_decode($row['response_json'] ?? '', true);
        $encoded = $scan['body'] ?? null;
        $devices = is_string($encoded) && strlen($encoded) < 131072 ? json_decode(base64_decode($encoded), true) : null;
        $route = self::route($this->db, $router, $nwid);
        if (($scan['status'] ?? 0) !== 200 || !is_array($devices)
            || !in_array($address, array_column($devices, 'reply_ip'), true)
            || !$route || !NetworkIpPool::overlapsAny($address . '/32', [$route['lan']])) {
            throw new Fault('MEDIA_NOT_DISCOVERED', '未找到已确认的现场摄像机，请重新代搜后添加', 409);
        }
        $this->ensure();
        $this->db->execute(
            'INSERT INTO monitor_channels(id,user_id,router_id,network_id,address,port) VALUES (?,?,?,?,?,?)
             ON DUPLICATE KEY UPDATE id=id',
            [bin2hex(random_bytes(16)), $this->user, $router, $nwid, $address, $port]
        );
        $row = $this->db->fetchOne(
            'SELECT id FROM monitor_channels WHERE user_id=? AND router_id=? AND network_id=? AND address=? AND port=?',
            [$this->user, $router, $nwid, $address, $port]
        );
        return ['channel' => $row['id']];
    }

    public function open(array $body): array
    {
        $id = $body['channel'] ?? '';
        if (!is_string($id) || !preg_match('/^[a-f0-9]{32}$/D', $id)) {
            throw new Fault('INVALID_INPUT', '摄像机通道编号无效', 400);
        }
        $this->ensure();
        $key = $this->key();
        $channel = $this->db->fetchOne('SELECT * FROM monitor_channels WHERE id=? AND user_id=?', [$id, $this->user]);
        if (!$channel) {
            throw new Fault('MEDIA_FORBIDDEN', '没有该摄像机通道的权限', 403);
        }
        $this->db->beginTransaction();
        try {
            $router = $this->access((int) $channel['router_id'], $channel['network_id'], true);
            $recent = $this->db->fetchOne(
                "SELECT COUNT(*) AS count FROM router_console_requests WHERE router_id=? AND created_at>? AND request_json LIKE ?",
                [$router['id'], date('Y-m-d H:i:s', time()-20), '{"kind":"monitor_media",%']
            );
            if ((int) ($recent['count'] ?? 0) >= 12) {
                throw new Fault('MEDIA_BUSY', '现场路由器备用通道正在连接，请稍后重试', 429);
            }
            $session = bin2hex(random_bytes(16));
            $expires = time() + 35;
            $task = ['kind' => 'monitor_media', 'network_id' => $channel['network_id'], 'address' => $channel['address'],
                'port' => (int) $channel['port'], 'ticket' => self::ticket($key, $session, 'router', $expires)];
            $this->db->execute('INSERT INTO router_console_requests(id,router_id,request_json) VALUES (?,?,?)',
                [$session, $router['id'], json_encode($task)]);
            $this->db->commit();
        } catch (\Throwable $error) {
            $this->db->rollBack();
            throw $error;
        }
        return ['ticket' => self::ticket($key, $session, 'viewer', $expires)];
    }
}
