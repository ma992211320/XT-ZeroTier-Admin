<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
use App\Helpers\DesktopApiException as Fault;

/**
 * 后台「组网助手」：装了 XT组网助手（Windows 窗口版 / Linux xtmesh）的设备清单和远程指令。
 *
 * 设备每 30 秒拉一次 /api/desktop/mesh/config：这里顺带登记设备（系统、版本、主机名、本机出口状态），
 * 并把后台排好的指令随配置下发；设备执行完 POST 结果回来。旧版本客户端不支持指令（can_cmd=0），
 * 只出现在清单里。
 */
class MeshDeviceService {
    /** 指令：立即重新检查 / 解锁测试 / 取日志 / 检查并安装更新 */
    const COMMANDS = ['apply' => '立即检查', 'test' => '解锁测试', 'log' => '查看日志', 'update' => '检查更新'];
    const LINUX_COMMANDS = ['diagnose' => '连接诊断', 'repair-proxy' => '自动修复', 'proxy-off' => '关闭兼容代理'];
    const PROXY_REPAIR_VERSION = '1.1.4';
    /** 远程卸载从这两版起支持；更旧的版本收到会回报「不支持的操作」 */
    const UNINSTALL_VERSION = ['windows' => '1.2.8', 'linux' => '1.1.5'];
    /** 多久没来拉配置算离线（后台每 30 秒一次） */
    const ONLINE_SECONDS = 90;
    /** 路由器插件心跳间隔不同，放宽一些 */
    const ROUTER_ONLINE_SECONDS = 150;

    private $db;
    private static $ensured = false;

    public function __construct($db) { $this->db = $db; }

    /** 子管理员管理本人及其直接下属用户；管理员保持全站范围。 */
    public static function accountScope($viewer, $column) {
        if ($viewer === null || ($viewer['role'] ?? '') === 'admin') { return ['1=1', []]; }
        $id = (int) ($viewer['id'] ?? 0);
        if (($viewer['role'] ?? '') !== 'subadmin' || $id <= 0) { return ['1=0', []]; }
        return ["($column = ? OR $column IN (SELECT id FROM users WHERE parent_id = ? AND role = 'user'))", [$id, $id]];
    }

    /** 出口和网络设置沿用本人拥有或获分配的网络权限。 */
    public static function networkScope($viewer, $table) {
        if ($viewer === null || ($viewer['role'] ?? '') === 'admin') { return ['1=1', []]; }
        $id = (int) ($viewer['id'] ?? 0);
        if (($viewer['role'] ?? '') !== 'subadmin' || $id <= 0) { return ['1=0', []]; }
        return ["($table.user_id = ? OR EXISTS (SELECT 1 FROM network_users nu WHERE nu.network_id = $table.id AND nu.user_id = ?))", [$id, $id]];
    }

    private function assertDeviceAccess($nodeId, $viewer) {
        if ($viewer === null || ($viewer['role'] ?? '') === 'admin') { return; }
        [$where, $params] = self::accountScope($viewer, 'd.user_id');
        $device = $this->db->fetchOne('SELECT d.node_id FROM mesh_devices d WHERE d.node_id = ? AND ' . $where, array_merge([$nodeId], $params));
        if (!$device) { throw new Fault('FORBIDDEN', '设备不存在或无权管理', 403); }
    }

    private function network($networkId, $viewer) {
        [$where, $params] = self::networkScope($viewer, 'networks');
        return $this->db->fetchOne('SELECT id, network_id, name FROM networks WHERE network_id = ? AND ' . $where, array_merge([$networkId], $params));
    }

    public function ensure() {
        if (self::$ensured) { return; }
        try {
            $this->db->fetchOne('SELECT node_id FROM mesh_devices LIMIT 1');
            $this->db->fetchOne('SELECT id FROM mesh_commands LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';', file_get_contents(DB_DIR . '/migrations/20261025_mesh_devices.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        self::$ensured = true;
    }

    /** 从 User-Agent 认出系统和版本：XTMeshHelper/1.1.5 → windows，xtmesh/1.0.1 (linux) → linux；测试版带 CS 前缀（XTMeshHelper/CS1.3.8）。 */
    public static function parseAgent($ua) {
        if (preg_match('#^XTMeshHelperMac/((?:CS)?[0-9][0-9A-Za-z.\-]*)(?: |$)#', (string) $ua, $m)) { return ['macos', $m[1]]; }
        if (preg_match('#^XTMeshHelper/((?:CS)?[0-9][0-9A-Za-z.\-]*)#', (string) $ua, $m)) { return ['windows', $m[1]]; }
        if (preg_match('#^xtmesh/((?:CS)?[0-9][0-9A-Za-z.\-]*)#', (string) $ua, $m)) { return ['linux', $m[1]]; }
        return ['', ''];
    }

    /** 比较版本号，测试版去掉 CS 前缀后按数字比（CS1.3.8 > 1.2.11）。 */
    public static function compareVersions($a, $b) {
        return version_compare(preg_replace('/^cs/i', '', (string) $a), preg_replace('/^cs/i', '', (string) $b));
    }

    /**
     * 设备拉配置时登记，返回要它执行的指令（领走后标记为已下发）。
     * $params 来自查询参数：host 主机名、status 本机出口状态（JSON）、cmd=1 表示支持远程指令。
     */
    public function checkIn($nodeId, $userId, $ua, array $networks, array $params) {
        $this->ensure();
        [$os, $ver] = self::parseAgent($ua);
        if ($os === '') { return []; }
        $host = mb_substr(trim((string) ($params['host'] ?? '')), 0, 100);
        $status = (string) ($params['status'] ?? '');
        $status = $status !== '' && is_array(json_decode($status, true)) ? mb_substr($status, 0, 4000) : null;
        $canCmd = ($params['cmd'] ?? '') === '1' ? 1 : 0;
        $nets = mb_substr(implode(',', $networks), 0, 400);
        $exists = $this->db->fetchOne('SELECT node_id FROM mesh_devices WHERE node_id = ?', [$nodeId]);
        if ($exists) {
            $this->db->execute('UPDATE mesh_devices SET user_id = ?, os = ?, version = ?, hostname = CASE WHEN ? = \'\' THEN hostname ELSE ? END,
                networks = ?, status_json = CASE WHEN ? IS NULL THEN status_json ELSE ? END, can_cmd = CASE WHEN ? = 1 THEN 1 ELSE can_cmd END, last_seen_at = NOW() WHERE node_id = ?',
                [(int) $userId, $os, $ver, $host, $host, $nets, $status, $status, $canCmd, $nodeId]);
        } else {
            $this->db->execute('INSERT INTO mesh_devices (node_id, user_id, os, version, hostname, networks, status_json, can_cmd) VALUES (?, ?, ?, ?, ?, ?, ?, ?)',
                [$nodeId, (int) $userId, $os, $ver, $host, $nets, $status, $canCmd]);
        }
        // 只有后台服务（带 cmd=1）领指令；窗口刷新、命令行 xtmesh status 拉配置时不领，也不清掉「支持指令」
        if (!$canCmd) { return []; }
        $rows = $this->db->fetchAll("SELECT id, type FROM mesh_commands WHERE node_id = ? AND state = 'pending' ORDER BY id LIMIT 5", [$nodeId]) ?: [];
        $claimed = [];
        foreach ($rows as $r) {
            $changed = $this->db->execute("UPDATE mesh_commands SET state = 'sent', sent_at = NOW() WHERE id = ? AND node_id = ? AND state = 'pending'", [(int) $r['id'], $nodeId]);
            if ((int) $changed === 1) {
                $claimed[] = ['id' => (int) $r['id'], 'type' => $r['type']];
            }
        }
        return $claimed;
    }

    /** 设备回报指令结果。只认发给这台设备的指令。 */
    public function result($nodeId, $id, $ok, $output) {
        $this->ensure();
        $this->db->execute("UPDATE mesh_commands SET state = 'done', ok = ?, output = ?, done_at = NOW() WHERE id = ? AND node_id = ? AND state IN ('pending', 'sent')",
            [$ok ? 1 : 0, mb_substr((string) $output, 0, 60000), (int) $id, $nodeId]);
        // 设备确认马上卸载：从清单里去掉（卸载后它会退出登录，不会再来登记）
        $cmd = $this->db->fetchOne('SELECT type FROM mesh_commands WHERE id = ? AND node_id = ?', [(int) $id, $nodeId]);
        if ($ok && $cmd && $cmd['type'] === 'uninstall') { $this->forget($nodeId); }
    }

    /** 清单里去掉这台设备，连同它选的出口。 */
    private function forget($nodeId) {
        (new NetworkExitService($this->db))->choose([], $nodeId, null);
        $this->db->execute('DELETE FROM mesh_devices WHERE node_id = ?', [$nodeId]);
    }

    /**
     * 删除离线设备（在线的要用远程卸载，否则它下一轮又登记回来）。
     * $deauth 同时在它加入的各网络里取消授权；它在某个网络里是出口时跳过那个网络。返回每个网络的处理结果。
     */
    public function deleteDevice($nodeId, $viewer, $deauth) {
        $this->ensure();
        $nodeId = strtolower(trim((string) $nodeId));
        if (!preg_match('/^[a-f0-9]{10}$/D', $nodeId)) { throw new Fault('INVALID_INPUT', '设备地址不正确', 400); }
        $this->assertDeviceAccess($nodeId, $viewer);
        $dev = $this->db->fetchOne('SELECT networks, TIMESTAMPDIFF(SECOND, last_seen_at, NOW()) AS idle FROM mesh_devices WHERE node_id = ?', [$nodeId]);
        if (!$dev) { throw new Fault('NOT_FOUND', '没有这台设备', 409); }
        if ((int) $dev['idle'] <= self::ONLINE_SECONDS) { throw new Fault('DEVICE_ONLINE', '设备在线，删了它下一轮又会登记回来，请用「卸载」', 409); }
        $results = [];
        if ($deauth) {
            require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
            require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
            foreach (array_filter(explode(',', (string) $dev['networks'])) as $nwid) {
                $n = $this->network($nwid, $viewer);
                if (!$n) { continue; }
                if ($this->db->fetchOne('SELECT id FROM network_exits WHERE network_id = ? AND member_id = ?', [$nwid, $nodeId])) {
                    $results[] = $n['name'] . '：它是这个网络的出口，没有取消授权';
                    continue;
                }
                try {
                    $full = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$nwid]);
                    $c = \App\Helpers\NetworkLifecycle::resolveApiCredentials($this->db, $full);
                    if (!$c) { throw new \RuntimeException('找不到网络所在服务器'); }
                    (new \App\Helpers\ZeroTierApi($c['api_url'], $c['api_key']))->deauthorizeMember($nwid, $nodeId);
                    $this->db->execute('UPDATE network_members SET authorization_status = 0, updated_at = NOW() WHERE network_id = ? AND member_id = ?', [$nwid, $nodeId]);
                    $results[] = $n['name'] . '：已取消授权';
                } catch (\Exception $e) {
                    $results[] = $n['name'] . '：取消授权失败（' . $e->getMessage() . '），可到网络详情里手动取消';
                }
            }
        }
        $this->forget($nodeId);
        return $results;
    }

    /** 后台发指令；同一台同一种指令还没执行完时不重复发，返回已有的那条。 */
    public function queue($nodeId, $type, $createdBy, $viewer = null) {
        $this->ensure();
        $nodeId = strtolower(trim((string) $nodeId));
        if (!preg_match('/^[a-f0-9]{10}$/D', $nodeId)) { throw new Fault('INVALID_INPUT', '设备地址不正确', 400); }
        if (!isset(self::COMMANDS[$type]) && !isset(self::LINUX_COMMANDS[$type]) && $type !== 'uninstall') { throw new Fault('INVALID_INPUT', '不支持的操作', 400); }
        $this->assertDeviceAccess($nodeId, $viewer);
        $dev = $this->db->fetchOne('SELECT can_cmd, os, version FROM mesh_devices WHERE node_id = ?', [$nodeId]);
        if (!$dev) { throw new Fault('NOT_FOUND', '没有这台设备', 409); }
        if (!(int) $dev['can_cmd']) { throw new Fault('OLD_CLIENT', '这台设备的组网助手版本太旧，不支持远程操作，请先在设备上更新', 409); }
        if (isset(self::LINUX_COMMANDS[$type])) {
            if ($dev['os'] !== 'linux') { throw new Fault('INVALID_INPUT', '连接诊断和代理修复仅支持 Linux 设备', 400); }
            if (self::compareVersions($dev['version'], self::PROXY_REPAIR_VERSION) < 0) {
                throw new Fault('OLD_CLIENT', '请先点击「检查更新」，升级到 XTMesh ' . self::PROXY_REPAIR_VERSION . ' 或以上，再刷新页面使用连接修复', 409);
            }
        }
        if ($type === 'uninstall') {
            $need = self::UNINSTALL_VERSION[$dev['os']] ?? '';
            if ($need === '' || self::compareVersions($dev['version'], $need) < 0) {
                throw new Fault('OLD_CLIENT', '这台设备的组网助手是 ' . $dev['version'] . '，' . ($need !== '' ? $need . ' 起' : '') . '才支持远程卸载。请先点「检查更新」，或到设备上手动卸载', 409);
            }
        }
        $this->expire();
        $same = $this->db->fetchOne("SELECT id FROM mesh_commands WHERE node_id = ? AND type = ? AND state IN ('pending', 'sent')", [$nodeId, $type]);
        if ($same) { return (int) $same['id']; }
        $this->db->execute('INSERT INTO mesh_commands (node_id, type, created_by) VALUES (?, ?, ?)', [$nodeId, $type, (int) $createdBy ?: null]);
        return (int) $this->db->lastInsertId();
    }

    /** 超时的指令记为失败：5 分钟没领走（离线），或领走 5 分钟没回报。 */
    private function expire() {
        $this->db->execute("UPDATE mesh_commands SET state = 'done', ok = 0, output = '设备 5 分钟内没有领取指令，可能已离线', done_at = NOW()
            WHERE state = 'pending' AND created_at < DATE_SUB(NOW(), INTERVAL 5 MINUTE)");
        $this->db->execute("UPDATE mesh_commands SET state = 'done', ok = 0, output = '设备领取指令后 5 分钟没有回报结果', done_at = NOW()
            WHERE state = 'sent' AND sent_at < DATE_SUB(NOW(), INTERVAL 5 MINUTE)");
    }

    public function command($id, $viewer = null) {
        $this->ensure();
        $r = $this->db->fetchOne('SELECT id, node_id, type, state, ok, output, created_at, sent_at, done_at FROM mesh_commands WHERE id = ?', [(int) $id]);
        if (!$r) { throw new Fault('NOT_FOUND', '指令不存在', 409); }
        $this->assertDeviceAccess($r['node_id'], $viewer);
        $this->expire();
        $r = $this->db->fetchOne('SELECT id, node_id, type, state, ok, output, created_at, sent_at, done_at FROM mesh_commands WHERE id = ?', [(int) $id]);
        $r['ok'] = (bool) $r['ok'];
        return $r;
    }

    /**
     * 后台清单：每台设备的系统、版本、账号、所在网络里的名字、在线、本机出口状态，
     * 以及它在各网络的可选出口和当前选择（直接在清单里改）。
     */
    public function listDevices($viewer = null) {
        $this->ensure();
        [$where, $params] = self::accountScope($viewer, 'd.user_id');
        $rows = $this->db->fetchAll(
            'SELECT d.*, u.username, u.email, TIMESTAMPDIFF(SECOND, d.last_seen_at, NOW()) AS idle
             FROM mesh_devices d LEFT JOIN users u ON u.id = d.user_id WHERE ' . $where . ' ORDER BY d.last_seen_at DESC', $params) ?: [];
        $exitService = new NetworkExitService($this->db);
        $traffic = $exitService->allowances(array_column($rows, 'user_id'));
        $out = [];
        foreach ($rows as $r) {
            $nets = [];
            $name = '';
            foreach (array_filter(explode(',', (string) $r['networks'])) as $nwid) {
                $n = $this->network($nwid, $viewer);
                if (!$n) { continue; }
                $m = $this->db->fetchOne('SELECT member_name FROM network_members WHERE network_id = ? AND member_id = ?', [$nwid, $r['node_id']]);
                if ($name === '' && $m && $m['member_name'] !== '') { $name = $m['member_name']; }
                $choice = $exitService->choices($nwid)[$r['node_id']] ?? null;
                $exits = [];
                $isExit = false;
                foreach ($exitService->exits($nwid) as $e) {
                    if ($e['member_id'] === $r['node_id']) { $isExit = true; continue; }
                    $exits[] = ['id' => (int) $e['id'], 'member' => $e['member_id'], 'label' => $e['label'] !== '' ? $e['label'] : $e['member_id'], 'ready' => $e['state'] === 'active'];
                }
                $nets[] = [
                    'db_id' => (int) $n['id'], 'network_id' => $nwid, 'name' => $n['name'], 'is_exit' => $isExit, 'exits' => $exits,
                    'chosen' => $choice ? (int) $choice['exit_id'] : 0, 'fallback' => !empty($choice['fallback']), 'mode' => (string) ($choice['mode'] ?? ''),
                    'items' => json_decode((string) ($choice['items'] ?? ''), true) ?: [],
                    'state' => (string) ($choice['state'] ?? ''), 'message' => (string) ($choice['message'] ?? ''),
                ];
            }
            $out[] = [
                'node_id' => $r['node_id'], 'name' => $name !== '' ? $name : ($r['hostname'] !== '' ? $r['hostname'] : $r['node_id']),
                'os' => $r['os'], 'version' => $r['version'], 'hostname' => $r['hostname'],
                'account' => $r['username'] ?? '', 'email' => $r['email'] ?? '', 'user_id' => (int) $r['user_id'],
                'traffic' => $traffic[(int) $r['user_id']] ?? null,
                'online' => (int) $r['idle'] <= self::ONLINE_SECONDS, 'last_seen' => $r['last_seen_at'],
                'can_cmd' => (bool) (int) $r['can_cmd'], 'status' => json_decode((string) $r['status_json'], true) ?: null,
                'networks' => $nets,
                'kind' => 'helper',
            ];
        }
        return array_merge($out, $this->routerDevices($exitService, $viewer));
    }

    /**
     * 已绑定的路由器（QWRT 插件，不装组网助手）也列进来：能当出口、也能走别的出口。
     * 路由器不领组网助手的远程指令，操作在「路由器管理」里做；分流只支持全局 / 智能分流。
     */
    public function routerDevices($exitService = null, $viewer = null) {
        $exitService = $exitService ?: new NetworkExitService($this->db);
        [$where, $params] = self::accountScope($viewer, 'r.user_id');
        try {
            $rows = $this->db->fetchAll(
                'SELECT r.id, r.user_id, r.address, r.name, r.config_json, r.status_json, r.last_seen_at, u.username, u.email,
                        TIMESTAMPDIFF(SECOND, r.last_seen_at, NOW()) AS idle
                 FROM router_devices r LEFT JOIN users u ON u.id = r.user_id WHERE r.revoked_at IS NULL AND ' . $where . ' ORDER BY r.last_seen_at DESC', $params) ?: [];
        } catch (\PDOException $e) {
            return []; // 没装路由器功能的环境
        }
        $traffic = $exitService->allowances(array_column($rows, 'user_id'));
        $out = [];
        foreach ($rows as $r) {
            $node = $r['address'];
            $config = json_decode((string) $r['config_json'], true) ?: [];
            $status = json_decode((string) $r['status_json'], true) ?: [];
            $nets = [];
            $active = null;
            $exitNets = [];
            foreach ((array) ($config['networks'] ?? []) as $nwid) {
                $n = $this->network($nwid, $viewer);
                if (!$n) { continue; }
                $choice = $exitService->choices($nwid)[$node] ?? null;
                $exits = [];
                $isExit = false;
                foreach ($exitService->exits($nwid) as $e) {
                    if ($e['member_id'] === $node) { $isExit = true; continue; }
                    $exits[] = ['id' => (int) $e['id'], 'member' => $e['member_id'], 'label' => $e['label'] !== '' ? $e['label'] : $e['member_id'], 'ready' => $e['state'] === 'active'];
                    if ($choice && (int) $choice['exit_id'] === (int) $e['id'] && $choice['state'] === 'active' && !$active) {
                        $active = ['label' => $e['label'] !== '' ? $e['label'] : $e['member_id'], 'mode' => $choice['mode'] ?? ''];
                    }
                }
                if ($isExit) { $exitNets[] = $n['name']; }
                $nets[] = [
                    'db_id' => (int) $n['id'], 'network_id' => $nwid, 'name' => $n['name'], 'is_exit' => $isExit, 'exits' => $exits,
                    'chosen' => $choice ? (int) $choice['exit_id'] : 0, 'fallback' => !empty($choice['fallback']), 'mode' => (string) ($choice['mode'] ?? ''), 'items' => [],
                    'state' => (string) ($choice['state'] ?? ''), 'message' => (string) ($choice['message'] ?? ''),
                ];
            }
            // 当前连接：作为使用者走了出口，或本机就是出口
            $routerMode = ($config['exit_mode'] ?? 'smart') === 'all' ? 'global' : 'smart';
            if ($active) {
                $st = ['active' => true, 'label' => $active['label'], 'mode' => $active['mode'] !== '' ? $active['mode'] : $routerMode, 'since' => '', 'error' => ''];
            } else {
                $st = ['active' => false, 'error' => ''];
            }
            $out[] = [
                'node_id' => $node, 'name' => $r['name'] !== '' ? $r['name'] : $node, 'os' => 'router',
                'version' => (string) ($status['version'] ?? ''), 'hostname' => (string) ($status['model'] ?? ''),
                'account' => $r['username'] ?? '', 'email' => $r['email'] ?? '', 'user_id' => (int) $r['user_id'],
                'traffic' => $traffic[(int) $r['user_id']] ?? null,
                'online' => $r['last_seen_at'] !== null && (int) $r['idle'] <= self::ROUTER_ONLINE_SECONDS, 'last_seen' => $r['last_seen_at'],
                'can_cmd' => false, 'status' => $st, 'networks' => $nets,
                'kind' => 'router', 'router_id' => (int) $r['id'],
                'exit_networks' => $exitNets, 'router_message' => (string) ($status['message'] ?? ''),
            ];
        }
        return $out;
    }
}
