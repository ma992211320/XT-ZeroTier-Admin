<?php
namespace App\Services;
require_once APP_DIR . '/modules/mesh/services/MeshDeviceService.php';
require_once APP_DIR . '/common/helpers/Cache.php';
use App\Helpers\Cache;
use App\Helpers\DesktopApiException as Fault;

/** 设备本机对各出口 ZeroTier IP 的 ICMP 往返延迟；只在管理员查看时请求测速。 */
class MeshLatencyService {
    const WATCH_KEY = 'mesh-exit-latency-watch';
    const FRESH_SECONDS = 20;
    const ROUTER_FRESH_SECONDS = 45;
    private $db;
    private $cache;
    public function __construct($db, $cache = null) { $this->db = $db; $this->cache = $cache ?: new Cache(); }

    public function watchUntil() { return (int) $this->cache->get(self::WATCH_KEY); }
    public function watchSeconds() { return max(0, $this->watchUntil() - time()); }

    private function exits($viewer = null) {
        [$where, $params] = MeshDeviceService::networkScope($viewer, 'n');
        return $this->db->fetchAll('SELECT e.id, e.network_id, e.member_id, e.label, e.zt_ip, e.state, n.name AS network_name
            FROM network_exits e JOIN networks n ON n.network_id = e.network_id WHERE ' . $where, $params) ?: [];
    }

    /** 设备只能回报自己登记账号下的设备、所在网络里的出口；接收时间由服务器记录。 */
    public function report($node, $userId, array $samples) {
        if (!preg_match('/^[a-f0-9]{10}$/D', (string) $node) || count($samples) > 200) {
            throw new Fault('INVALID_INPUT', '测速数据不正确', 400);
        }
        $device = $this->db->fetchOne('SELECT user_id, networks FROM mesh_devices WHERE node_id = ?', [$node]);
        if (!$device || (int) $device['user_id'] !== (int) $userId) { throw new Fault('FORBIDDEN', '不能回报这台设备的测速结果', 403); }
        $this->store($node, explode(',', (string) $device['networks']), $samples);
        return ['watch_seconds' => $this->watchSeconds()];
    }

    /** 路由器插件随心跳带上测速结果；回复里给出要测的出口（管理员没在看时为空，路由器就不测）。 */
    public function routerHeartbeat($node, array $networks, $samples) {
        if (is_array($samples) && $samples && count($samples) <= 200) { $this->store($node, $networks, $samples); }
        if ($this->watchSeconds() <= 0) { return []; }
        return array_values(array_map(function ($e) { return ['exit_id' => (int) $e['id'], 'network_id' => $e['network_id'], 'gateway' => $e['zt_ip']]; },
            $this->targets($node, $networks)));
    }

    /** 这台设备所在网络里、别的成员做的出口（按编号）。 */
    private function targets($node, array $networks) {
        $nets = array_flip($networks);
        $exits = [];
        foreach ($this->exits() as $e) {
            if (isset($nets[$e['network_id']]) && $e['member_id'] !== $node && $e['state'] === 'active' && filter_var($e['zt_ip'], FILTER_VALIDATE_IP)) { $exits[(int) $e['id']] = $e; }
        }
        return $exits;
    }

    private function store($node, array $networks, array $samples) {
        $nets = array_flip($networks);
        $exits = [];
        foreach ($this->exits() as $e) {
            if (isset($nets[$e['network_id']]) && $e['member_id'] !== $node) { $exits[(int) $e['id']] = $e; }
        }
        $clean = [];
        foreach ($samples as $s) {
            if (!is_array($s)) { continue; }
            $e = $exits[(int) ($s['exit_id'] ?? 0)] ?? null;
            $ms = $s['latency_ms'] ?? null;
            $age = $s['age_ms'] ?? null;
            if (!$e || ($s['network_id'] ?? '') !== $e['network_id'] || ($s['gateway'] ?? '') !== $e['zt_ip']
                || !is_int($ms) || $ms < -1 || $ms > 60000 || !is_int($age) || $age < 0 || $age > 15000) { continue; }
            $clean[(int) $e['id']] = ['gateway' => $e['zt_ip'], 'latency_ms' => $ms, 'sampled_at' => microtime(true) - $age / 1000];
        }
        // 全量替换本轮结果，移除本轮没有测到的出口旧值。
        $this->cache->set('mesh-exit-latency:' . $node, $clean, 90);
    }

    public function liveStatus($viewer = null) {
        (new MeshDeviceService($this->db))->ensure();
        // 设备每 30 秒拉配置发现需求；页面每 5 秒续期，离开后自动停止测速。
        $this->cache->set(self::WATCH_KEY, time() + 45, 45);
        [$where, $params] = MeshDeviceService::accountScope($viewer, 'user_id');
        $rows = $this->db->fetchAll('SELECT node_id, user_id, os, version, networks, last_seen_at, TIMESTAMPDIFF(SECOND, last_seen_at, NOW()) AS idle FROM mesh_devices WHERE ' . $where, $params) ?: [];
        $traffic = (new NetworkExitService($this->db))->allowances(array_column($rows, 'user_id'));
        $exits = $this->exits($viewer);
        $devices = [];
        foreach ($rows as $d) {
            $online = (int) $d['idle'] <= MeshDeviceService::ONLINE_SECONDS;
            $supported = MeshDeviceService::compareVersions($d['version'], ['windows' => '1.2.1', 'macos' => '0.1.0'][$d['os']] ?? '1.1.1') >= 0;
            $nets = array_flip(explode(',', (string) $d['networks']));
            $samples = $this->cache->get('mesh-exit-latency:' . $d['node_id']) ?: [];
            $links = [];
            foreach ($exits as $e) {
                if (!isset($nets[$e['network_id']]) || $e['member_id'] === $d['node_id']) { continue; }
                $links[] = $this->link($e, $samples[(int) $e['id']] ?? null, $online, $supported, self::FRESH_SECONDS);
            }
            $patch = 'XT组网助手-延迟更新-1.2.1.zip';
            $upgradeUrl = $d['os'] === 'windows' && !$supported && is_file(dirname(APP_DIR) . '/downloads/' . $patch) ? '/downloads/' . rawurlencode($patch) : '';
            $devices[] = ['node_id' => $d['node_id'], 'online' => $online, 'last_seen' => $d['last_seen_at'], 'idle_seconds' => max(0, (int) $d['idle']), 'links' => $links, 'upgrade_url' => $upgradeUrl,
                'traffic' => $traffic[(int) $d['user_id']] ?? null];
        }
        // 路由器：插件随心跳（约 20 秒一次）上报测速，新鲜度放宽到 45 秒
        foreach ((new MeshDeviceService($this->db))->routerDevices(null, $viewer) as $r) {
            $idle = $r['last_seen'] ? max(0, time() - strtotime($r['last_seen'])) : 999999;
            $supported = version_compare($r['version'] ?: '0', '1.1.0', '>=');
            $samples = $this->cache->get('mesh-exit-latency:' . $r['node_id']) ?: [];
            $links = [];
            foreach ($r['networks'] as $n) {
                foreach ($exits as $e) {
                    if ($e['network_id'] !== $n['network_id'] || $e['member_id'] === $r['node_id']) { continue; }
                    $links[] = $this->link($e, $samples[(int) $e['id']] ?? null, $r['online'], $supported, self::ROUTER_FRESH_SECONDS);
                }
            }
            $devices[] = ['node_id' => $r['node_id'], 'online' => $r['online'], 'last_seen' => $r['last_seen'], 'idle_seconds' => $idle, 'links' => $links,
                'note' => $supported ? '' : '请升级路由器插件到 1.1.0 后测速', 'upgrade_url' => '', 'traffic' => $r['traffic']];
        }
        return ['devices' => $devices, 'fetched_at' => date(DATE_ATOM)];
    }

    private function link($e, $s, $online, $supported, $fresh) {
        $link = ['network_id' => $e['network_id'], 'exit_id' => (int) $e['id'], 'name' => ($e['label'] ?: $e['member_id']) . ' · ' . $e['network_name'],
            'gateway' => $e['zt_ip'], 'state' => 'pending', 'latency_ms' => null, 'sampled_at' => null];
        if (!$online) { $link['state'] = 'offline'; }
        elseif (!$supported) { $link['state'] = 'upgrade'; }
        elseif ($e['state'] !== 'active' || !filter_var($e['zt_ip'], FILTER_VALIDATE_IP)) { $link['state'] = 'not_ready'; }
        elseif ($s && $s['gateway'] === $e['zt_ip']) {
            if (microtime(true) - $s['sampled_at'] > $fresh) { $link['state'] = 'stale'; }
            else {
                $link['state'] = $s['latency_ms'] < 0 ? 'timeout' : 'measured';
                $link['latency_ms'] = $s['latency_ms'] < 0 ? null : $s['latency_ms'];
                $link['sampled_at'] = date(DATE_ATOM, (int) $s['sampled_at']);
            }
        }
        return $link;
    }
}
