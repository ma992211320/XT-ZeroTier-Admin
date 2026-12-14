<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
require_once APP_DIR . '/modules/exit/helpers/RegionalExitDNS.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\ServerEnroll;
use App\Helpers\ServerMetrics;
use App\Helpers\ZeroTierApi;

/**
 * 出口转发：管理员把网络里的服务器或路由器成员标成出口，
 * 同网络的其他成员各自选择走哪个出口。只记录期望状态，
 * NAT 由出口设备的代理执行，路由由使用者的 XT组网助手执行。
 */
class NetworkExitService {
    private $db;
    private $apiFactory;
    private static $ensured = false;

    public function __construct($db, $apiFactory = null) {
        $this->db = $db;
        $this->apiFactory = $apiFactory;
    }

    public function ensure() {
        if (self::$ensured) { return; }
        try {
            $this->db->fetchOne('SELECT id FROM network_exits LIMIT 1');
            $this->db->fetchOne('SELECT exit_id FROM network_exit_choices LIMIT 1');
            $this->db->fetchOne('SELECT id FROM exit_enroll_tokens LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';', file_get_contents(DB_DIR . '/migrations/20261024_network_exit.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        // 1.0.0 上线时还没有 zt_ip：出口只放行选了它的成员，需要记下成员的 ZeroTier IP
        try {
            $this->db->fetchOne('SELECT zt_ip FROM network_exit_choices LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            $this->db->execute("ALTER TABLE network_exit_choices ADD COLUMN zt_ip VARCHAR(45) NOT NULL DEFAULT '' AFTER exit_id");
        }
        // 网站上给单台设备设的分流方式（空 = 跟随设备本机设置），无桌面的 Linux 只能在网站上改
        try {
            $this->db->fetchOne('SELECT mode FROM network_exit_choices LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            $this->db->execute("ALTER TABLE network_exit_choices ADD COLUMN mode VARCHAR(8) NOT NULL DEFAULT '' AFTER zt_ip");
            $this->db->execute("ALTER TABLE network_exit_choices ADD COLUMN items TEXT NULL AFTER mode");
        }
        // 一台设备只走一个出口：同一台出口机器在设备的其他网络里也有时，自动建备用线路（fallback = 1）
        try {
            $this->db->fetchOne('SELECT fallback FROM network_exit_choices LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            $this->db->execute("ALTER TABLE network_exit_choices ADD COLUMN fallback TINYINT NOT NULL DEFAULT 0 AFTER items");
        }
        // 1.0.1 起出口设备按成员回报流量
        try {
            $this->db->fetchOne('SELECT month FROM network_exit_traffic LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';', file_get_contents(DB_DIR . '/migrations/20261024_network_exit.sql')) as $sql) {
                if (stripos($sql, 'network_exit_traffic') !== false) { $this->db->execute($sql); }
            }
        }
        // 出口流量套餐：按账号的每月额度（只管服务器出口）
        try {
            $this->db->fetchOne('SELECT id FROM exit_traffic_plans LIMIT 1');
            $this->db->fetchOne('SELECT month FROM exit_account_usage LIMIT 1');
            $this->db->fetchOne('SELECT member_id FROM exit_node_accounts LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';', file_get_contents(DB_DIR . '/migrations/20261024_exit_traffic_plans.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        // 后台赠送 / 作废套餐要记备注、操作人和作废时间（首版表没有这三列）
        try {
            $this->db->fetchOne('SELECT voided_at FROM exit_traffic_plans LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            $this->db->execute("ALTER TABLE exit_traffic_plans ADD COLUMN note VARCHAR(120) NOT NULL DEFAULT '' AFTER expires_at, ADD COLUMN granted_by INT DEFAULT NULL AFTER note, ADD COLUMN voided_at DATETIME DEFAULT NULL AFTER granted_by");
        }
        self::$ensured = true;
    }

    private function api(array $network) {
        if ($this->apiFactory) { return ($this->apiFactory)($network); }
        // 网络没单独填控制器时用所属服务器的
        if ((empty($network['api_url']) || empty($network['api_key'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [(int) $network['server_id']]);
            if ($server) {
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        if (empty($network['api_url']) || empty($network['api_key'])) {
            throw new Fault('NO_CONTROLLER', '这个网络没有可用的控制器', 409);
        }
        return new ZeroTierApi($network['api_url'], $network['api_key']);
    }

    private static function memberId($id) {
        $id = strtolower(trim((string) $id));
        if (!preg_match('/^[a-f0-9]{10}$/D', $id)) { throw new Fault('INVALID_INPUT', '成员 ID 不正确', 400); }
        return $id;
    }

    /** 成员能否做出口：本网络的控制器服务器、一键添加的出口服务器，或已绑定的路由器。返回 [kind, ref_id, label] 或 null。 */
    public function candidate(array $network, $memberId) {
        $memberId = self::memberId($memberId);
        if (!empty($network['server_id']) && ZeroTierApi::isControllerNode($memberId, $network['network_id'])) {
            $server = $this->db->fetchOne('SELECT id, name, ip FROM servers WHERE id = ?', [(int) $network['server_id']]);
            if ($server) {
                // 面板本机的 ip 可能填的是 localhost，这种不放进名称
                $ip = filter_var($server['ip'], FILTER_VALIDATE_IP, FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE) ? ' ' . $server['ip'] : '';
                return ['server', (int) $server['id'], trim($server['name'] . $ip)];
            }
        }
        // 一键添加的出口服务器（自己也是控制器，或旧版只做出口）：按它在网络里的节点地址认
        $exitServer = $this->db->fetchOne("SELECT id, name, ip FROM servers WHERE zt_node = ?", [$memberId]);
        if ($exitServer) { return ['server', (int) $exitServer['id'], $exitServer['name']]; }
        $router = $this->db->fetchOne('SELECT id, name FROM router_devices WHERE address = ? AND revoked_at IS NULL', [$memberId]);
        if ($router) { return ['router', (int) $router['id'], $router['name']]; }
        return null;
    }

    /** 本网络里所有成员 ID → 可做出口的类型，供成员列表决定是否显示「设为出口」。 */
    public function candidates(array $network, array $memberIds) {
        $out = [];
        foreach ($memberIds as $id) {
            try { $c = $this->candidate($network, $id); } catch (Fault $e) { $c = null; }
            if ($c) { $out[strtolower($id)] = $c[0]; }
        }
        return $out;
    }

    public function exits($ztNetworkId) {
        $this->ensure();
        return $this->db->fetchAll('SELECT * FROM network_exits WHERE network_id = ? ORDER BY id', [$ztNetworkId]) ?: [];
    }

    /** 成员 ID → 选择记录 */
    public function choices($ztNetworkId) {
        $this->ensure();
        $out = [];
        foreach ($this->db->fetchAll('SELECT * FROM network_exit_choices WHERE network_id = ?', [$ztNetworkId]) ?: [] as $row) {
            $out[$row['member_id']] = $row;
        }
        return $out;
    }

    public function markExit(array $network, $memberId) {
        $this->ensure();
        $memberId = self::memberId($memberId);
        $c = $this->candidate($network, $memberId);
        if (!$c) { throw new Fault('NOT_EXIT_CAPABLE', '只有本网络的服务器或已绑定的路由器可以设为出口', 409); }
        $api = $this->api($network);
        $member = $api->getMemberFresh($network['network_id'], $memberId);
        if (empty($member['authorized'])) { throw new Fault('NOT_AUTHORIZED', '这个成员还没授权，先授权再设为出口', 409); }
        $ip = self::ipv4($member['ipAssignments'] ?? []);
        if ($ip === null) { throw new Fault('NO_IP', '这个成员还没有分配 IPv4 地址', 409); }
        $subnet = self::subnetFor($ip, $api->getNetworkInfo($network['network_id'], true)['routes'] ?? []);
        $existing = $this->db->fetchOne('SELECT id FROM network_exits WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
        if ($existing) {
            $this->db->execute("UPDATE network_exits SET kind = ?, ref_id = ?, label = ?, zt_ip = ?, subnet = ?, state = 'pending', message = '', updated_at = NOW() WHERE id = ?",
                [$c[0], $c[1], $c[2], $ip, $subnet, $existing['id']]);
            $this->resyncUsers($memberId);
            return (int) $existing['id'];
        }
        $this->db->execute('INSERT INTO network_exits (network_id, member_id, kind, ref_id, label, zt_ip, subnet) VALUES (?, ?, ?, ?, ?, ?, ?)',
            [$network['network_id'], $memberId, $c[0], $c[1], $c[2], $ip, $subnet]);
        $id = (int) $this->db->lastInsertId();
        $this->resyncUsers($memberId);
        return $id;
    }

    /** 出口机器在某个网络里新开 / 取消后，给正在用它的设备补齐或清掉备用线路。 */
    private function resyncUsers($exitMember) {
        $users = $this->db->fetchAll('SELECT DISTINCT c.member_id FROM network_exit_choices c JOIN network_exits e ON e.id = c.exit_id WHERE e.member_id = ?', [$exitMember]) ?: [];
        foreach ($users as $u) {
            try { $this->syncFallbacks($u['member_id']); } catch (\Throwable $e) { /* 备用线路下次选出口时再补 */ }
        }
    }

    /** 取消出口，同时让选了它的成员回到直连。 */
    public function unmarkExit(array $network, $memberId) {
        $this->ensure();
        $memberId = self::memberId($memberId);
        $exit = $this->db->fetchOne('SELECT id FROM network_exits WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
        if (!$exit) { return 0; }
        $users = $this->db->fetchAll('SELECT member_id FROM network_exit_choices WHERE exit_id = ?', [$exit['id']]) ?: [];
        $this->db->execute('DELETE FROM network_exit_choices WHERE exit_id = ?', [$exit['id']]);
        $this->db->execute('DELETE FROM network_exits WHERE id = ?', [$exit['id']]);
        // 被取消的是主线路时，备用线路升为主线路
        foreach ($users as $u) {
            try { $this->syncFallbacks($u['member_id']); } catch (\Throwable $e) { }
        }
        return (int) $exit['id'];
    }

    /**
     * 给设备选出口（按设备，不按网络）：一台设备同一时间只走一个出口。
     * 选在本网络的出口上（主线路）；同一台出口机器在设备的其他网络里也有时，那些网络自动作为备用线路，
     * 主线路连不上时客户端改走备用。$exitId 为 null 表示这台设备不走出口（所有网络一起清掉）。
     */
    public function choose(array $network, $memberId, $exitId) {
        $this->ensure();
        $memberId = self::memberId($memberId);
        if ($exitId === null) {
            $this->db->execute('DELETE FROM network_exit_choices WHERE member_id = ?', [$memberId]);
            return null;
        }
        $exit = $this->db->fetchOne('SELECT id, member_id FROM network_exits WHERE id = ? AND network_id = ?', [(int) $exitId, $network['network_id']]);
        if (!$exit) { throw new Fault('EXIT_NOT_FOUND', '出口不存在或不属于这个网络', 409); }
        if ($exit['member_id'] === $memberId) { throw new Fault('INVALID_INPUT', '出口设备不能走自己', 400); }
        if ($this->db->fetchOne('SELECT id FROM network_exits WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId])) {
            throw new Fault('INVALID_INPUT', '出口设备不能再走其他出口', 400);
        }
        // 控制器查询期间继续保留原选择，主线路和旧选择一起提交。
        try {
            $ip = self::ipv4($this->api($network)->getMemberFresh($network['network_id'], $memberId)['ipAssignments'] ?? []) ?? '';
        } catch (\Throwable $e) {
            $ip = '';
        }
        // A router can save its network and exit settings in the same transaction.
        $ownsTransaction = !$this->db->getPdo()->inTransaction();
        if ($ownsTransaction) {
            $this->db->beginTransaction();
        }
        try {
            $prev = $this->db->fetchOne('SELECT mode, items FROM network_exit_choices WHERE member_id = ? ORDER BY fallback, network_id LIMIT 1', [$memberId]);
            $this->db->execute('DELETE FROM network_exit_choices WHERE member_id = ? AND network_id <> ?', [$memberId, $network['network_id']]);
            $this->upsertChoice($network, $memberId, (int) $exit['id'], 0, $prev, $ip);
            if ($ownsTransaction) {
                $this->db->commit();
            }
        } catch (\Throwable $e) {
            if ($ownsTransaction && $this->db->getPdo()->inTransaction()) {
                $this->db->rollBack();
            }
            throw $e;
        }
        $this->syncFallbacks($memberId);
        // 被移出会员出口的设备，本机重新选出口即恢复排队
        $this->members()->unkickExit($memberId);
        return (int) $exit['id'];
    }

    /** 写一条选择记录；出口只放行选了它的成员，所以先从控制器取成员 IP，取不到就等客户端回报。 */
    private function upsertChoice(array $network, $memberId, $exitId, $fallback, $prev, $ip) {
        $row = $this->db->fetchOne('SELECT exit_id, fallback FROM network_exit_choices WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
        if ($row) {
            // 同一出口、同一角色不重置状态（同步备用线路时不打断正在生效的那条）
            $same = (int) $row['exit_id'] === $exitId && (int) $row['fallback'] === $fallback;
            $this->db->execute("UPDATE network_exit_choices SET exit_id = ?, fallback = ?, zt_ip = CASE WHEN ? = '' THEN zt_ip ELSE ? END,
                state = CASE WHEN ? THEN state ELSE ? END, message = CASE WHEN ? THEN message ELSE '' END, updated_at = NOW() WHERE network_id = ? AND member_id = ?",
                [$exitId, $fallback, $ip, $ip, $same ? 1 : 0, $fallback ? 'standby' : 'pending', $same ? 1 : 0, $network['network_id'], $memberId]);
        } else {
            $this->db->execute('INSERT INTO network_exit_choices (network_id, member_id, exit_id, zt_ip, fallback, state) VALUES (?, ?, ?, ?, ?, ?)',
                [$network['network_id'], $memberId, $exitId, $ip, $fallback, $fallback ? 'standby' : 'pending']);
        }
        if ($prev !== null) {
            $this->db->execute('UPDATE network_exit_choices SET mode = ?, items = ? WHERE network_id = ? AND member_id = ?',
                [(string) ($prev['mode'] ?? ''), $prev['items'] ?? null, $network['network_id'], $memberId]);
        }
    }

    /**
     * 按主线路补齐 / 清掉备用线路：同一台出口机器在其他网络里也是出口、且这台设备在那个网络里已授权时建备用。
     * 主线路没了（出口被取消）就把第一条备用升为主线路。
     */
    public function syncFallbacks($memberId) {
        $this->ensure();
        $memberId = self::memberId($memberId);
        $primary = $this->db->fetchOne(
            'SELECT c.network_id, c.mode, c.items, e.member_id AS exit_member FROM network_exit_choices c JOIN network_exits e ON e.id = c.exit_id
             WHERE c.member_id = ? ORDER BY c.fallback, c.network_id LIMIT 1', [$memberId]);
        if (!$primary) { return; }
        $this->db->execute('UPDATE network_exit_choices SET fallback = 0 WHERE member_id = ? AND network_id = ?', [$memberId, $primary['network_id']]);
        $keep = [$primary['network_id'] => true];
        foreach ($this->db->fetchAll('SELECT id, network_id FROM network_exits WHERE member_id = ? AND network_id <> ? ORDER BY id', [$primary['exit_member'], $primary['network_id']]) ?: [] as $e) {
            if ($this->db->fetchOne('SELECT id FROM network_exits WHERE network_id = ? AND member_id = ?', [$e['network_id'], $memberId])) { continue; }
            $network = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$e['network_id']]);
            if (!$network) { continue; }
            try {
                $m = $this->api($network)->getMemberFresh($e['network_id'], $memberId);
            } catch (\Throwable $ex) {
                $m = null;
            }
            $ip = self::ipv4($m['ipAssignments'] ?? []);
            if (empty($m['authorized']) || $ip === null) { continue; }
            $this->upsertChoice($network, $memberId, (int) $e['id'], 1, $primary, $ip);
            $keep[$e['network_id']] = true;
        }
        foreach ($this->db->fetchAll('SELECT network_id FROM network_exit_choices WHERE member_id = ?', [$memberId]) ?: [] as $c) {
            if (!isset($keep[$c['network_id']])) {
                $this->db->execute('DELETE FROM network_exit_choices WHERE member_id = ? AND network_id = ?', [$memberId, $c['network_id']]);
            }
        }
    }

    /** 给 XT组网助手：本节点在各网络里要走的出口。 */
    public function configFor($nodeId) {
        $this->ensure();
        $nodeId = self::memberId($nodeId);
        $rows = $this->db->fetchAll(
            "SELECT c.network_id, c.mode, c.items, c.fallback, e.id AS exit_id, e.member_id AS exit_member, e.label, e.zt_ip, e.state, e.kind, e.ref_id
             FROM network_exit_choices c JOIN network_exits e ON e.id = c.exit_id
             WHERE c.member_id = ? ORDER BY c.fallback, c.network_id", [$nodeId]) ?: [];
        try {
            $this->touchMemberSlot($nodeId, $rows);
        } catch (\Throwable $e) {
            \App\Helpers\Security::log('会员出口名额登记失败 node=' . $nodeId . ': ' . $e->getMessage(), 'error');
        }
        // 额度不够的服务器出口不下发路由，助手会自动恢复直连
        $blocked = $this->blockReason($nodeId) !== '';
        $rows = array_values(array_filter($rows, function ($r) use ($blocked) { return !($blocked && $r['kind'] === 'server'); }));
        $regionalDns = \App\Helpers\RegionalExitDNS::settings();
        $profiles = [];
        return array_map(function ($r) use ($regionalDns, &$profiles) {
            $items = json_decode((string) ($r['items'] ?? ''), true);
            $route = ['network_id' => $r['network_id'], 'exit_id' => (int) $r['exit_id'], 'exit_member' => $r['exit_member'],
                'label' => $r['label'], 'gateway' => $r['zt_ip'], 'ready' => $r['state'] === 'active',
                'mode' => (string) ($r['mode'] ?? ''), 'items' => is_array($items) ? array_values($items) : [],
                // 备用线路：主线路连不上时才用（旧客户端不认这个字段，只用排在最前的主线路）
                'fallback' => !empty($r['fallback'])];
            $endpoint = null;
            if ($r['kind'] === 'server' && !empty($regionalDns['profiles'])) {
                $id = (int) $r['ref_id'];
                $profiles[$id] ??= \App\Helpers\RegionalExitDNS::selected($this->db, $id, $regionalDns);
                $endpoint = \App\Helpers\RegionalExitDNS::endpointFor($r, $regionalDns, $profiles[$id]);
            }
            if ($endpoint !== null) {
                $route['regional_dns'] = $endpoint;
                // CS1.3.15 only knows how to query the current gateway.
                if ($endpoint['address'] === $r['zt_ip']) { $route['regional_dns_port'] = $endpoint['port']; }
            } elseif (empty($regionalDns['profiles'])) {
                $port = \App\Helpers\RegionalExitDNS::legacyPortFor($r, $regionalDns);
                if ($port !== 0) { $route['regional_dns_port'] = $port; }
            }
            return $route;
        }, $rows);
    }

    /**
     * 给 XT组网助手界面：本机所在各网络的可选出口和当前选择。
     * $networks 是 networks 表的行，额外带 can_choose（当前账号能否替本机选）。
     */
    public function clientOverview($nodeId, array $networks) {
        $this->ensure();
        $nodeId = self::memberId($nodeId);
        $out = [];
        $traffic = $this->monthTraffic(null, $nodeId);
        foreach ($networks as $n) {
            $exits = [];
            $isExit = false;
            foreach ($this->exits($n['network_id']) as $e) {
                if ($e['member_id'] === $nodeId) { $isExit = true; continue; }
                // gateway 给客户端测延迟（出口的 ZeroTier IP，只在本网络内可达）
                $exits[] = ['id' => (int) $e['id'], 'exit_member' => $e['member_id'], 'label' => $e['label'] !== '' ? $e['label'] : $e['member_id'], 'ready' => $e['state'] === 'active', 'gateway' => $e['zt_ip']];
            }
            $choice = $this->choices($n['network_id'])[$nodeId] ?? null;
            $blocked = '';
            foreach ($this->exits($n['network_id']) as $e) {
                if ($choice && (int) $e['id'] === (int) $choice['exit_id'] && $e['kind'] === 'server') { $blocked = $this->blockReason($nodeId); }
            }
            $out[] = [
                'network_id' => $n['network_id'],
                'name' => $n['name'],
                'is_exit' => $isExit,
                'can_choose' => !empty($n['can_choose']) && !$isExit,
                'exits' => $exits,
                'chosen_exit_id' => $choice ? (int) $choice['exit_id'] : 0,
                'chosen_fallback' => !empty($choice['fallback']),
                'state' => $choice['state'] ?? '',
                'message' => $choice['message'] ?? '',
                'traffic' => $traffic[$n['network_id']] ?? ['up' => 0, 'down' => 0],
                'blocked' => $blocked,
            ];
        }
        return $out;
    }

    /**
     * 网站上给某台设备设分流方式：'' 跟随设备本机设置 / global / smart / list（list 需给网站列表）。
     * 只能对已选了出口的设备设（存在选择记录上，取消出口时一起清掉）。
     */
    public function setMode(array $network, $memberId, $mode, array $items = []) {
        $this->ensure();
        $memberId = self::memberId($memberId);
        if (!in_array($mode, ['', 'global', 'smart', 'list'], true)) { throw new Fault('INVALID_INPUT', '分流方式不正确', 400); }
        $clean = [];
        foreach ($items as $it) {
            $it = strtolower(trim((string) $it));
            if ($it === '') { continue; }
            if (!preg_match('#^(\*\.|\+\.)?([a-z0-9-]+\.)+[a-z][a-z0-9-]*$#', $it) && !preg_match('#^\d{1,3}(\.\d{1,3}){3}(/\d{1,2})?$#', $it)) {
                throw new Fault('INVALID_INPUT', '「' . $it . '」不是域名或 IP 段', 400);
            }
            $clean[$it] = true;
        }
        $clean = array_keys($clean);
        if ($mode === 'list' && !$clean) { throw new Fault('INVALID_INPUT', '「指定网站」请至少填一个网站', 400); }
        if (count($clean) > 500) { throw new Fault('INVALID_INPUT', '最多 500 条', 400); }
        // 分流方式也按设备：主线路和备用线路一起改
        if (!$this->db->fetchOne('SELECT exit_id FROM network_exit_choices WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId])) {
            throw new Fault('NO_EXIT', '先给这台设备选出口，再设分流方式', 409);
        }
        $this->db->execute('UPDATE network_exit_choices SET mode = ?, items = ?, updated_at = NOW() WHERE member_id = ?',
            [$mode, $clean ? json_encode($clean) : null, $memberId]);
    }

    /** 客户端回报某网络里的出口是否已生效。 */
    public function reportChoice($nodeId, $ztNetworkId, $ok, $message = '', $ip = '') {
        $this->ensure();
        $ip = filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) ? $ip : '';
        $nodeId = self::memberId($nodeId);
        $row = $this->db->fetchOne('SELECT fallback FROM network_exit_choices WHERE network_id = ? AND member_id = ?', [(string) $ztNetworkId, $nodeId]);
        if (!$row) { return; }
        // 旧客户端不认备用线路，会把它报成「同一时间只能走一个出口」，忽略
        if (!$ok && !empty($row['fallback']) && str_contains((string) $message, '同一时间只能走一个出口')) { return; }
        if ($ok) {
            // 正在用的这条生效，其余线路转为备用
            $this->db->execute("UPDATE network_exit_choices SET state = 'standby', message = '' WHERE member_id = ? AND network_id <> ?", [$nodeId, (string) $ztNetworkId]);
        }
        $this->db->execute("UPDATE network_exit_choices SET state = ?, message = ?, zt_ip = CASE WHEN ? = '' THEN zt_ip ELSE ? END, updated_at = NOW() WHERE network_id = ? AND member_id = ?",
            [$ok ? 'active' : 'error', mb_substr((string) $message, 0, 250), $ip, $ip, (string) $ztNetworkId, self::memberId($nodeId)]);
    }

    /** 快速检查出口成员是否变化。额度和任务内容仍由常规同步校验。 */
    public function choiceRevisionForServer($serverId) {
        $rows = $this->db->fetchAll(
            "SELECT e.id, e.network_id, e.subnet, c.member_id, c.zt_ip, a.user_id, s.since, s.kicked_at
             FROM network_exits e LEFT JOIN network_exit_choices c ON c.exit_id = e.id AND c.zt_ip <> ''
             LEFT JOIN exit_node_accounts a ON a.member_id = c.member_id
             LEFT JOIN membership_exit_slots s ON s.member_id = c.member_id
             WHERE e.kind = 'server' AND e.ref_id = ? ORDER BY e.id, c.member_id",
            [(int) $serverId]
        );
        return hash('sha256', json_encode($rows));
    }

    /** 给出口设备代理：需要做 NAT 的网络，以及允许经出口上网的成员 IP（只有选了它的成员）。 */
    public function tasksFor($kind, $refId) {
        $this->ensure();
        $rows = $this->db->fetchAll('SELECT id, network_id, zt_ip, subnet FROM network_exits WHERE kind = ? AND ref_id = ? ORDER BY id', [$kind, (int) $refId]) ?: [];
        return array_map(function ($r) use ($kind) {
            $sources = [];
            foreach ($this->db->fetchAll("SELECT member_id, zt_ip FROM network_exit_choices WHERE exit_id = ? AND zt_ip <> '' ORDER BY zt_ip", [(int) $r['id']]) ?: [] as $c) {
                // 服务器出口按账号额度放行：没买套餐或本月用完的成员不放行
                if ($kind === 'server' && $this->blockReason($c['member_id']) !== '') { continue; }
                if (filter_var($c['zt_ip'], FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) { $sources[] = $c['zt_ip']; }
            }
            return ['exit_id' => (int) $r['id'], 'network_id' => $r['network_id'], 'zt_ip' => $r['zt_ip'], 'subnet' => $r['subnet'], 'sources' => $sources];
        }, $rows);
    }

    /**
     * 出口设备回报流量增量：每行 [exit_id, ip, up, down]，up 是成员经出口发出的字节，down 是收到的字节。
     * 按回报时所在自然月累计（每月 1 号从零开始）；只认本设备的出口和当前选了它的成员。
     */
    public function recordTraffic($kind, $refId, array $rows) {
        $this->ensure();
        $month = date('Y-m');
        $exits = [];
        foreach ($rows as $row) {
            if (!is_array($row) || count($row) < 4) { continue; }
            [$exitId, $ip, $up, $down] = array_values($row);
            $exitId = (int) $exitId;
            $up = max(0, min((int) $up, 1000000000000));
            $down = max(0, min((int) $down, 1000000000000));
            if ($exitId <= 0 || ($up === 0 && $down === 0) || !filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) { continue; }
            if (!array_key_exists($exitId, $exits)) {
                $exits[$exitId] = $this->db->fetchOne('SELECT id, network_id, kind FROM network_exits WHERE id = ? AND kind = ? AND ref_id = ?', [$exitId, $kind, (int) $refId]) ?: null;
            }
            $exit = $exits[$exitId];
            if (!$exit) { continue; }
            $choice = $this->db->fetchOne('SELECT member_id FROM network_exit_choices WHERE exit_id = ? AND zt_ip = ?', [$exitId, $ip]);
            if (!$choice) { continue; }
            $updated = $this->db->execute('UPDATE network_exit_traffic SET up_bytes = up_bytes + ?, down_bytes = down_bytes + ?, updated_at = NOW() WHERE month = ? AND network_id = ? AND member_id = ? AND exit_id = ?',
                [$up, $down, $month, $exit['network_id'], $choice['member_id'], $exitId]);
            if (!$updated) {
                $this->db->execute('INSERT INTO network_exit_traffic (month, network_id, member_id, exit_id, up_bytes, down_bytes) VALUES (?, ?, ?, ?, ?, ?)',
                    [$month, $exit['network_id'], $choice['member_id'], $exitId, $up, $down]);
            }
            $account = $exit['kind'] === 'server' ? $this->accountOf($choice['member_id']) : null;
            if ($account) {
                $charged = $this->db->execute('UPDATE exit_account_usage SET bytes = bytes + ?, updated_at = NOW() WHERE month = ? AND user_id = ?', [$up + $down, $month, (int) $account['id']]);
                if (!$charged) {
                    $this->db->execute('INSERT INTO exit_account_usage (month, user_id, bytes) VALUES (?, ?, ?)', [$month, (int) $account['id'], $up + $down]);
                }
            }
        }
    }

    /** 本月各成员经出口的流量：member_id → [up, down]，可只取某个网络。 */
    public function monthTraffic($ztNetworkId = null, $memberId = null) {
        $this->ensure();
        $sql = 'SELECT member_id, network_id, SUM(up_bytes) AS up, SUM(down_bytes) AS down FROM network_exit_traffic WHERE month = ?';
        $args = [date('Y-m')];
        if ($ztNetworkId !== null) { $sql .= ' AND network_id = ?'; $args[] = $ztNetworkId; }
        if ($memberId !== null) { $sql .= ' AND member_id = ?'; $args[] = self::memberId($memberId); }
        $out = [];
        foreach ($this->db->fetchAll($sql . ' GROUP BY member_id, network_id', $args) ?: [] as $r) {
            $key = $ztNetworkId !== null ? $r['member_id'] : $r['network_id'];
            $out[$key] = ['up' => (int) $r['up'], 'down' => (int) $r['down']];
        }
        return $out;
    }

    // ---------------------------------------------------------------------
    // 出口流量套餐：在 XT组网助手登录的账号买每月额度，额度只管服务器出口
    // （用户自己的路由器出口不计费）。管理员账号不限。每月 1 号重新计算用量。
    // ---------------------------------------------------------------------

    /** XT组网助手每次拉配置时记下本机登录的账号，流量记在这个账号上。 */
    public function bindAccount($nodeId, $userId) {
        $this->ensure();
        $nodeId = self::memberId($nodeId);
        $updated = $this->db->execute('UPDATE exit_node_accounts SET user_id = ?, updated_at = NOW() WHERE member_id = ?', [(int) $userId, $nodeId]);
        if (!$updated && !$this->db->fetchOne('SELECT member_id FROM exit_node_accounts WHERE member_id = ?', [$nodeId])) {
            $this->db->execute('INSERT INTO exit_node_accounts (member_id, user_id) VALUES (?, ?)', [$nodeId, (int) $userId]);
        }
    }

    private function accountOf($memberId) {
        return $this->db->fetchOne('SELECT u.id, u.role FROM exit_node_accounts a JOIN users u ON u.id = a.user_id WHERE a.member_id = ?', [$memberId]) ?: null;
    }

    /** 账号本月额度：quota 是有效套餐的每月额度之和，used 是本月服务器出口用量。 */
    public function allowance($userId) {
        $this->ensure();
        $user = $this->db->fetchOne('SELECT id, role FROM users WHERE id = ?', [(int) $userId]);
        $used = (int) ($this->db->fetchOne('SELECT bytes FROM exit_account_usage WHERE month = ? AND user_id = ?', [date('Y-m'), (int) $userId])['bytes'] ?? 0);
        $now = date('Y-m-d H:i:s');
        $plan = $this->db->fetchOne('SELECT SUM(monthly_bytes) AS quota, MAX(expires_at) AS expires_at FROM exit_traffic_plans WHERE user_id = ? AND starts_at <= ? AND expires_at > ? AND voided_at IS NULL', [(int) $userId, $now, $now]) ?: [];
        $planQuota = (int) ($plan['quota'] ?? 0);
        $unlimited = $user && $user['role'] === 'admin';
        // 会员额度和购买的套餐分开算再相加；只有会员额度时，同时使用的设备数受会员等级限制
        $member = $this->members()->exitPlan($userId);
        $quota = $planQuota + ($member['bytes'] ?? 0);
        $expires = $plan['expires_at'] ?? null;
        if ($member && (!$expires || $member['expires_at'] > $expires)) { $expires = $member['expires_at']; }
        return [
            'unlimited' => $unlimited,
            'quota' => $quota,
            'used' => $used,
            'expires_at' => $expires,
            'allowed' => $unlimited || ($quota > 0 && $used < $quota),
            'plan_quota' => $planQuota,
            'member_quota' => (int) ($member['bytes'] ?? 0),
            'device_limit' => (!$unlimited && $member && $planQuota === 0) ? (int) $member['devices'] : 0,
        ];
    }

    /** 后台按账号批量读取流量，避免同账号的多台设备重复查询；只统计有效、未作废套餐。 */
    public function allowances(array $userIds) {
        $ids = array_values(array_unique(array_filter(array_map('intval', $userIds), static function ($id) { return $id > 0; })));
        if (!$ids) { return []; }
        $this->ensure();
        $marks = implode(',', array_fill(0, count($ids), '?'));
        $users = $this->db->fetchAll('SELECT id, role FROM users WHERE id IN (' . $marks . ')', $ids) ?: [];
        $usage = [];
        $month = date('Y-m');
        foreach ($this->db->fetchAll('SELECT user_id, bytes FROM exit_account_usage WHERE month = ? AND user_id IN (' . $marks . ')', array_merge([$month], $ids)) ?: [] as $r) {
            $usage[(int) $r['user_id']] = (int) $r['bytes'];
        }
        $now = date('Y-m-d H:i:s');
        $plans = [];
        foreach ($this->db->fetchAll('SELECT user_id,
            SUM(CASE WHEN starts_at <= ? AND expires_at > ? THEN monthly_bytes ELSE 0 END) AS quota,
            SUM(CASE WHEN starts_at <= ? AND expires_at > ? THEN 1 ELSE 0 END) AS active_plans,
            MIN(CASE WHEN starts_at <= ? AND expires_at > ? THEN expires_at END) AS next_expires_at,
            MAX(CASE WHEN starts_at <= ? AND expires_at > ? THEN expires_at END) AS expires_at,
            MAX(CASE WHEN expires_at <= ? THEN expires_at END) AS expired_at,
            MIN(CASE WHEN starts_at > ? THEN starts_at END) AS starts_at
            FROM exit_traffic_plans WHERE voided_at IS NULL AND user_id IN (' . $marks . ') GROUP BY user_id', array_merge(array_fill(0, 10, $now), $ids)) ?: [] as $r) {
            $plans[(int) $r['user_id']] = $r;
        }
        $members = $this->members()->exitPlans($ids);
        $out = [];
        foreach ($users as $u) {
            $id = (int) $u['id'];
            $p = $plans[$id] ?? [];
            $member = $members[$id] ?? null;
            $quota = (int) ($p['quota'] ?? 0) + ($member['bytes'] ?? 0);
            if ($member && (empty($p['expires_at']) || $member['expires_at'] > $p['expires_at'])) { $p['expires_at'] = $member['expires_at']; }
            $used = $usage[$id] ?? 0;
            $unlimited = $u['role'] === 'admin';
            $state = $unlimited ? 'unlimited' : ($quota > 0 ? ($used >= $quota ? 'exhausted' : 'available') : (!empty($p['starts_at']) ? 'pending' : (!empty($p['expired_at']) ? 'expired' : 'none')));
            $out[$id] = [
                'user_id' => $id, 'month' => $month, 'unlimited' => $unlimited, 'quota' => $quota, 'used' => $used,
                'remaining' => $unlimited ? null : max(0, $quota - $used), 'allowed' => $unlimited || ($quota > 0 && $used < $quota),
                'state' => $state, 'active_plans' => (int) ($p['active_plans'] ?? 0), 'next_expires_at' => $p['next_expires_at'] ?? null,
                'expires_at' => $p['expires_at'] ?? null, 'expired_at' => $p['expired_at'] ?? null, 'starts_at' => $p['starts_at'] ?? null,
                'used_percent' => !$unlimited && $quota > 0 ? min(100, round($used / $quota * 100, 2)) : 0,
                'member_quota' => (int) ($member['bytes'] ?? 0),
            ];
        }
        return $out;
    }

    /** 成员不能走服务器出口的原因；空串表示可以走。 */
    public function blockReason($memberId) {
        $account = $this->accountOf($memberId);
        if (!$account) { return '本机还没在 XT组网助手登录账号'; }
        $a = $this->allowance($account['id']);
        if ($a['allowed']) {
            return $a['device_limit'] > 0 ? $this->members()->exitSlotBlock($memberId, (int) $account['id'], $a['device_limit']) : '';
        }
        return $a['quota'] > 0 ? '本月出口流量已用完，下月 1 号恢复，或在平台商城加购流量' : '还没有出口流量套餐，请开通 Pro/Ultra 会员或在平台商城购买';
    }

    private function members() {
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        return new MembershipService($this->db);
    }

    /** 设备拉配置时：选了服务器出口、且账号只有会员额度的，登记一次在线，用来排「同时使用」的名额。 */
    private function touchMemberSlot($nodeId, array $rows) {
        $server = false;
        foreach ($rows as $r) { if ($r['kind'] === 'server') { $server = true; } }
        $account = $server ? $this->accountOf($nodeId) : null;
        if (!$account) { return; }
        $a = $this->allowance($account['id']);
        if ($a['device_limit'] > 0) { $this->members()->touchExit($nodeId, (int) $account['id']); }
    }

    /**
     * 开通套餐：从现在起生效，按天数到期；多个有效套餐的额度相加。
     * 商城购买带订单号；后台赠送没有订单，记备注和操作的管理员。
     */
    public function grantPlan($userId, $orderId, $productId, $monthlyBytes, $days, $note = '', $grantedBy = null) {
        $this->ensure();
        $now = time();
        $this->db->execute('INSERT INTO exit_traffic_plans (user_id, order_id, product_id, monthly_bytes, starts_at, expires_at, note, granted_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)',
            [(int) $userId, $orderId, $productId, (int) $monthlyBytes, date('Y-m-d H:i:s', $now), date('Y-m-d H:i:s', $now + (int) $days * 86400),
             mb_substr(trim((string) $note), 0, 120), $grantedBy]);
        return $this->db->fetchOne('SELECT * FROM exit_traffic_plans WHERE id = ?', [(int) $this->db->lastInsertId()]);
    }

    /** 账号的全部套餐（含已过期和已作废），新的在前；status 为 active / pending / expired / voided。 */
    public function listPlans($userId) {
        $this->ensure();
        $now = date('Y-m-d H:i:s');
        $rows = $this->db->fetchAll('SELECT p.*, pr.name AS product_name, g.username AS granted_by_name FROM exit_traffic_plans p
            LEFT JOIN platform_products pr ON pr.id = p.product_id LEFT JOIN users g ON g.id = p.granted_by
            WHERE p.user_id = ? ORDER BY p.id DESC', [(int) $userId]) ?: [];
        foreach ($rows as &$r) {
            $r['status'] = $r['voided_at'] ? 'voided' : ($r['expires_at'] <= $now ? 'expired' : ($r['starts_at'] > $now ? 'pending' : 'active'));
        }
        return $rows;
    }

    /** 作废一份套餐，立即不再计入额度；已作废的不重复处理。返回是否作废成功。 */
    public function voidPlan($userId, $planId) {
        $this->ensure();
        return $this->db->execute('UPDATE exit_traffic_plans SET voided_at = ? WHERE id = ? AND user_id = ? AND voided_at IS NULL',
            [date('Y-m-d H:i:s'), (int) $planId, (int) $userId]) > 0;
    }

    /** 出口设备代理回报每个出口的执行结果：[exit_id => [ok, message]] */
    public function reportExits($kind, $refId, array $results) {
        $this->ensure();
        foreach ($results as $exitId => $r) {
            $this->db->execute('UPDATE network_exits SET state = ?, message = ?, updated_at = NOW() WHERE id = ? AND kind = ? AND ref_id = ?',
                [!empty($r['ok']) ? 'active' : 'error', mb_substr((string) ($r['message'] ?? ''), 0, 250), (int) $exitId, $kind, (int) $refId]);
        }
    }

    // ---------------------------------------------------------------------
    // 一键添加出口服务器：网络详情生成命令 → 新服务器装 ZeroTier 并加入网络 →
    // 回填节点地址（这里授权、改名、发监控密钥）→ 拿到 IP 后自动设为出口
    // ---------------------------------------------------------------------

    /**
     * 网络详情里「添加出口服务器」：和服务器管理里的出口服务器一键添加是同一套，
     * 新服务器装成控制器（有 API 令牌）并给这个网络做出口。
     */
    public function createEnroll(array $network, $name, $createdBy) {
        return $this->createServerEnroll([(int) $network['id']], $name, $createdBy);
    }

    /**
     * 生成控制器一键接入命令（2 小时内有效）；$networkDbIds 非空时同时做这些网络的出口。
     * 返回 [id, name, command]，命令和服务器管理的一键接入相同（install-zt.sh）。
     */
    public function createServerEnroll(array $networkDbIds, $name, $createdBy) {
        $this->ensure();
        $ids = [];
        foreach ($networkDbIds as $id) {
            $id = (int) $id;
            if ($id > 0 && $this->db->fetchOne('SELECT id FROM networks WHERE id = ?', [$id])) { $ids[$id] = true; }
        }
        $ids = array_keys($ids);
        if ($networkDbIds && !$ids) { throw new Fault('NOT_FOUND', '选的网络不存在', 409); }
        if (count($ids) > 20) { throw new Fault('INVALID_INPUT', '一次最多给 20 个网络做出口', 400); }
        $name = mb_substr(trim((string) $name), 0, 80);
        if ($name === '') {
            $name = $ids ? '出口服务器-' . date('YmdHi') : '新服务器-' . date('YmdHi');
        }
        $k = bin2hex(random_bytes(24));
        $this->db->execute('INSERT INTO server_enroll_tokens (token_hash, name, expires_at, created_by, exit_networks) VALUES (?, ?, ?, ?, ?)',
            [ServerEnroll::hashToken($k), $name, date('Y-m-d H:i:s', time() + 7200), (int) $createdBy ?: null, $ids ? implode(',', $ids) : null]);
        return ['id' => (int) $this->db->lastInsertId(), 'name' => $name, 'command' => ServerEnroll::buildInstallCommand($k)];
    }

    /** 接入令牌要做出口的网络（networks 行，含 moon_id）。 */
    public function exitTargets(array $tokenRow) {
        $out = [];
        foreach (array_filter(array_map('intval', explode(',', (string) ($tokenRow['exit_networks'] ?? '')))) as $id) {
            $n = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
            if ($n) { $out[] = $n; }
        }
        return $out;
    }

    /**
     * 新服务器回填后：在每个出口网络的控制器上预先授权并命名它的节点，记下节点地址。
     * 返回 [[network_id, moon_id, error]]，单个网络失败不影响其他网络。
     */
    public function attachExitNode($serverId, $nodeId, array $tokenRow, $name) {
        $this->ensure();
        $nodeId = self::memberId($nodeId);
        $this->db->execute('UPDATE servers SET zt_node = ? WHERE id = ?', [$nodeId, (int) $serverId]);
        $out = [];
        foreach ($this->exitTargets($tokenRow) as $network) {
            $row = ['network_id' => $network['network_id'], 'moon_id' => (string) ($network['moon_id'] ?? ''), 'error' => ''];
            try {
                if (ZeroTierApi::isControllerNode($nodeId, $network['network_id'])) { throw new Fault('INVALID_INPUT', '这台就是该网络的控制器，不需要再加入', 409); }
                $api = $this->api($network);
                $api->authorizeMember($network['network_id'], $nodeId, true);
                $api->setMemberName($network['network_id'], $nodeId, $name);
                if ($this->db->fetchOne('SELECT id FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $nodeId])) {
                    $this->db->execute('UPDATE network_members SET member_name = ?, authorization_status = 1, authorized_at = NOW(), expiry_at = NULL, updated_at = NOW() WHERE network_id = ? AND member_id = ?',
                        [$name, $network['network_id'], $nodeId]);
                } else {
                    $this->db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, authorization_status, created_at, updated_at) VALUES (?, ?, ?, NOW(), 1, NOW(), NOW())',
                        [$network['network_id'], $nodeId, $name]);
                }
            } catch (\Throwable $e) {
                $row['error'] = $e->getMessage();
            }
            $out[] = $row;
        }
        return $out;
    }

    /** 网络详情弹窗轮询：pending 等执行 / joined 已接入等出口生效 / ready 出口已就绪 / expired。 */
    public function enrollStatus($enrollId, $networkDbId) {
        $this->ensure();
        $t = $this->db->fetchOne('SELECT * FROM server_enroll_tokens WHERE id = ?', [(int) $enrollId]);
        if (!$t || !in_array((int) $networkDbId, array_map('intval', explode(',', (string) $t['exit_networks'])), true)) {
            throw new Fault('NOT_FOUND', '命令不存在', 409);
        }
        if (!$t['used_at']) { return ['status' => strtotime((string) $t['expires_at']) <= time() ? 'expired' : 'pending']; }
        $network = $this->db->fetchOne('SELECT network_id FROM networks WHERE id = ?', [(int) $networkDbId]);
        $exit = $this->db->fetchOne("SELECT state, message FROM network_exits WHERE kind = 'server' AND ref_id = ? AND network_id = ?", [(int) $t['server_id'], $network['network_id'] ?? '']);
        if ($exit && $exit['state'] === 'active') { return ['status' => 'ready']; }
        return ['status' => 'joined', 'message' => $exit['message'] ?? ''];
    }

    /** 服务器管理添加页轮询：各出口网络的进度。 */
    public function enrollExitProgress(array $tokenRow) {
        $out = [];
        foreach ($this->exitTargets($tokenRow) as $n) {
            $exit = $tokenRow['server_id'] ? $this->db->fetchOne("SELECT state, message FROM network_exits WHERE kind = 'server' AND ref_id = ? AND network_id = ?", [(int) $tokenRow['server_id'], $n['network_id']]) : null;
            $out[] = ['name' => $n['name'], 'network_id' => $n['network_id'], 'state' => $exit['state'] ?? 'waiting', 'message' => $exit['message'] ?? ''];
        }
        return $out;
    }

    /** 安装脚本用：凭一次性密钥取到要加入的网络 ID 和服务器名称。 */
    public function enrollToken($k) {
        $this->ensure();
        $k = trim((string) $k);
        if (!preg_match('/^[a-f0-9]{48}$/D', $k)) { return null; }
        $t = $this->db->fetchOne('SELECT t.*, n.network_id AS zt_network, n.moon_id AS zt_moon FROM exit_enroll_tokens t JOIN networks n ON n.id = t.network_id
            WHERE t.token_hash = ? AND t.expires_at > NOW() AND t.used_at IS NULL', [ServerEnroll::hashToken($k)]);
        return $t ?: null;
    }

    /**
     * 新服务器回填：登记为出口服务器、在控制器上授权并命名、发监控密钥。
     * 同一台服务器重复执行（节点地址相同）只更新，不新增。
     */
    public function enrollServer($k, $nodeId, $ip, $hostname) {
        $t = $this->enrollToken($k);
        if (!$t) { throw new Fault('INVALID_KEY', '命令无效、已使用或已过期，请回网站重新生成', 403); }
        $nodeId = self::memberId($nodeId);
        $ip = ServerEnroll::normalizeIp($ip);
        if ($ip === null) { throw new Fault('INVALID_INPUT', '无法识别本机公网 IP', 400); }
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [(int) $t['network_id']]);
        if (!$network) { throw new Fault('NOT_FOUND', '网络已不存在', 409); }
        if (ZeroTierApi::isControllerNode($nodeId, $network['network_id'])) { throw new Fault('INVALID_INPUT', '这台就是网络的控制器，不需要再添加', 409); }

        $remark = $hostname !== '' ? 'hostname: ' . mb_substr((string) $hostname, 0, 80) : '';
        $server = $this->db->fetchOne("SELECT id FROM servers WHERE role = 'exit' AND zt_node = ?", [$nodeId]);
        if ($server) {
            $serverId = (int) $server['id'];
            $this->db->execute("UPDATE servers SET name = ?, ip = ?, status = 'active', updated_at = NOW() WHERE id = ?", [$t['name'], $ip, $serverId]);
        } else {
            $this->db->execute("INSERT INTO servers (name, ip, port, api_token, remark, status, role, zt_node) VALUES (?, ?, 9993, '', ?, 'active', 'exit', ?)",
                [$t['name'], $ip, $remark, $nodeId]);
            $serverId = (int) $this->db->lastInsertId();
        }

        // 控制器允许预先授权：节点还没连上控制器也能先建好成员
        $api = $this->api($network);
        $api->authorizeMember($network['network_id'], $nodeId, true);
        $api->setMemberName($network['network_id'], $nodeId, $t['name']);
        if ($this->db->fetchOne('SELECT id FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $nodeId])) {
            $this->db->execute('UPDATE network_members SET member_name = ?, authorization_status = 1, authorized_at = NOW(), expiry_at = NULL, updated_at = NOW() WHERE network_id = ? AND member_id = ?',
                [$t['name'], $network['network_id'], $nodeId]);
        } else {
            $this->db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, authorization_status, created_at, updated_at) VALUES (?, ?, ?, NOW(), 1, NOW(), NOW())',
                [$network['network_id'], $nodeId, $t['name']]);
        }
        $this->db->execute('UPDATE exit_enroll_tokens SET used_at = NOW(), server_id = ? WHERE id = ?', [$serverId, (int) $t['id']]);
        return ['server_id' => $serverId, 'agent_key' => ServerMetrics::issueKey($this->db, $serverId), 'name' => $t['name']];
    }

    /**
     * 出口服务器拿到 ZeroTier IP 后由安装脚本调用：设为接入时选的各网络的出口。
     * 返回 [network_id => 出口编号 或 错误说明]；一个网络都没设成功时报错。
     */
    public function exitServerReady($serverId) {
        $this->ensure();
        $server = $this->db->fetchOne('SELECT id, zt_node FROM servers WHERE id = ?', [(int) $serverId]);
        if (!$server || empty($server['zt_node'])) { throw new Fault('NOT_FOUND', '这台服务器不是一键添加的出口服务器', 409); }
        $t = $this->db->fetchOne("SELECT * FROM server_enroll_tokens WHERE server_id = ? AND used_at IS NOT NULL AND exit_networks IS NOT NULL AND exit_networks <> '' ORDER BY id DESC LIMIT 1", [(int) $serverId]);
        $networks = $t ? $this->exitTargets($t) : [];
        if (!$networks) {
            // 旧版 install-exit.sh 添加的（只做出口、没有令牌）
            $old = $this->db->fetchOne('SELECT network_id FROM exit_enroll_tokens WHERE server_id = ? AND used_at IS NOT NULL ORDER BY id DESC LIMIT 1', [(int) $serverId]);
            $n = $old ? $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [(int) $old['network_id']]) : null;
            if (!$n) { throw new Fault('NOT_FOUND', '这台服务器没有要做出口的网络', 409); }
            $networks = [$n];
        }
        $out = [];
        $ok = 0;
        foreach ($networks as $n) {
            try {
                $out[$n['network_id']] = $this->markExit($n, $server['zt_node']);
                $ok++;
            } catch (\Throwable $e) {
                $out[$n['network_id']] = $e->getMessage();
            }
        }
        if (!$ok) { throw new Fault('EXIT_FAILED', implode('；', $out), 409); }
        return $out;
    }

    private static function ipv4(array $ips) {
        foreach ($ips as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) { return $ip; }
        }
        return null;
    }

    /** 取控制器下发的、包含该 IP 的本地网段；找不到就用 /24。 */
    public static function subnetFor($ip, array $routes) {
        $n = ip2long($ip);
        foreach ($routes as $r) {
            if (!empty($r['via']) || empty($r['target']) || strpos($r['target'], '/') === false) { continue; }
            [$net, $bits] = explode('/', $r['target'], 2);
            $bits = (int) $bits;
            if (!filter_var($net, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) || $bits < 8 || $bits > 30) { continue; }
            $mask = (-1 << (32 - $bits)) & 0xFFFFFFFF;
            if (($n & $mask) === (ip2long($net) & $mask)) { return long2ip(ip2long($net) & $mask) . '/' . $bits; }
        }
        return long2ip($n & 0xFFFFFF00) . '/24';
    }
}
