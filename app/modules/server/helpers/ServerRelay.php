<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/**
 * 服务器互为中转：每台装了监控代理的服务器都把其他控制器的 ZeroTier（UDP 29000+编号）
 * 和网站（TCP 29443）转发过去。某地挡住了某台服务器的 IP 时，设备换个服务器绕过去：
 * ZeroTier 靠 Moon 里的多个入口自动挑，路由器插件靠网站下发的中转列表。
 * 被 5 个以上不同来源报告连不上的服务器，不再当中转写进 Moon 和列表，每天最多重算一次。
 */
class ServerRelay {
    public const UDP_BASE = 29000;
    public const WEB_PORT = 29443;
    // ZeroTier 每个根最多 32 个入口，留余量
    public const MAX_MOON_RELAYS = 15;
    public const MAX_API_RELAYS = 8;
    public const BLOCK_SOURCES = 5;
    public const REPORT_DAYS = 7;

    /** 本站公网 IP（系统设置里的面板公网 IP）。 */
    public static function panelIp($db) {
        $ip = ServerEnroll::getSetting($db, 'panel_public_ip', '');
        return self::publicIpv4($ip) ? $ip : null;
    }

    public static function publicIpv4($ip) {
        return is_string($ip) && filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4 | FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE) !== false;
    }

    /**
     * 能当中转的服务器：启用、装了监控代理并上报过、有公网 IPv4。
     * 面板本机在后台登记成 localhost，用面板公网 IP。按编号排序，保证列表稳定。
     */
    public static function hosts($db) {
        Schema::ensure($db);
        $panelIp = self::panelIp($db);
        $rows = $db->fetchAll(
            "SELECT s.id, s.ip, s.role, s.moon_sha FROM servers s JOIN server_metrics m ON m.server_id = s.id
             WHERE s.status = 'active' AND m.reported_at IS NOT NULL ORDER BY s.id"
        ) ?: [];
        $out = [];
        foreach ($rows as $row) {
            $ip = trim((string) $row['ip']);
            $isPanel = in_array($ip, ['localhost', '127.0.0.1'], true) || ($panelIp !== null && $ip === $panelIp);
            if ($isPanel) {
                $ip = $panelIp;
            }
            if (!self::publicIpv4($ip) || (int) $row['id'] <= 0) {
                continue;
            }
            $out[(int) $row['id']] = [
                'id' => (int) $row['id'], 'ip' => $ip, 'panel' => $isPanel,
                'controller' => $row['role'] === 'controller', 'moon_sha' => $row['moon_sha'],
            ];
        }
        return $out;
    }

    /** 控制器 T 在每台中转上的 UDP 端口；编号超出端口段的不做中转。 */
    public static function udpPort($serverId) {
        $port = self::UDP_BASE + (int) $serverId;
        return $port < self::UDP_BASE + 1000 ? $port : null;
    }

    /**
     * 被多地挡住的服务器 IP。按天缓存：中转名单一变控制器就要重签 Moon、重启 ZeroTier，不能频繁变。
     */
    public static function blockedIps($db) {
        Schema::ensure($db);
        $today = date('Y-m-d');
        $cache = json_decode(ServerEnroll::getSetting($db, 'relay_blocked_ips', ''), true);
        if (is_array($cache) && ($cache['date'] ?? '') === $today && is_array($cache['ips'] ?? null)) {
            return $cache['ips'];
        }
        $rows = $db->fetchAll(
            'SELECT target_ip, COUNT(DISTINCT CASE WHEN ok = 0 THEN origin END) AS bad, COUNT(DISTINCT CASE WHEN ok = 1 THEN origin END) AS good
             FROM relay_reports WHERE updated_at > DATE_SUB(NOW(), INTERVAL ' . self::REPORT_DAYS . ' DAY) GROUP BY target_ip'
        ) ?: [];
        $ips = [];
        foreach ($rows as $row) {
            if ((int) $row['bad'] >= self::BLOCK_SOURCES && (int) $row['bad'] > (int) $row['good']) {
                $ips[] = $row['target_ip'];
            }
        }
        sort($ips);
        ServerEnroll::saveSetting($db, 'relay_blocked_ips', json_encode(['date' => $today, 'ips' => $ips]));
        return $ips;
    }

    /** 可用来绕路的中转（去掉被多地挡住的），不含 $exceptId。 */
    public static function usableRelays($db, array $hosts, $exceptId = 0) {
        $blocked = array_flip(self::blockedIps($db));
        return array_values(array_filter($hosts, function ($h) use ($blocked, $exceptId) {
            return $h['id'] !== (int) $exceptId && !isset($blocked[$h['ip']]);
        }));
    }

    /**
     * 下发给监控代理的中转任务（纯文本，便于 bash 解析）：
     *   forward udp|tcp <本机端口> <目标IP> <目标端口>
     *   moon <入口1> <入口2> …      本机是控制器时，Moon 应写的入口（自己在第一个）
     *   moon_sha <sha256>|-          网站存的本机 Moon，代理据此决定要不要上传
     */
    public static function tasksFor($db, $serverId) {
        $serverId = (int) $serverId;
        $hosts = self::hosts($db);
        $lines = ['ok'];
        if (!isset($hosts[$serverId])) {
            return $lines;
        }
        $self = $hosts[$serverId];
        foreach ($hosts as $target) {
            $port = self::udpPort($target['id']);
            if ($target['id'] !== $serverId && $target['controller'] && $port !== null && $target['ip'] !== $self['ip']) {
                $lines[] = "forward udp $port {$target['ip']} 9993";
            }
        }
        $panelIp = self::panelIp($db);
        if (!$self['panel'] && $panelIp !== null && $panelIp !== $self['ip']) {
            $lines[] = 'forward tcp ' . self::WEB_PORT . " $panelIp 443";
        }
        if ($self['controller'] && ($port = self::udpPort($serverId)) !== null) {
            $endpoints = [$self['ip'] . '/9993'];
            foreach (array_slice(self::usableRelays($db, $hosts, $serverId), 0, self::MAX_MOON_RELAYS) as $relay) {
                if ($relay['ip'] !== $self['ip']) {
                    $endpoints[] = $relay['ip'] . '/' . $port;
                }
            }
            $lines[] = 'moon ' . implode(' ', $endpoints);
            $lines[] = 'moon_sha ' . (preg_match('/^[a-f0-9]{64}$/D', (string) $self['moon_sha']) ? $self['moon_sha'] : '-');
        }
        return $lines;
    }

    /** 路由器插件用的网站中转地址（ip:端口），面板本机不算。 */
    public static function apiRelays($db) {
        $out = [];
        foreach (self::usableRelays($db, self::hosts($db)) as $relay) {
            if (!$relay['panel']) {
                $out[] = $relay['ip'] . ':' . self::WEB_PORT;
            }
        }
        return array_slice($out, 0, self::MAX_API_RELAYS);
    }

    /**
     * 控制器代理上传重签后的 Moon。只收 ZeroTier 世界文件格式，世界 ID 必须和这台控制器的网络对得上。
     */
    public static function storeMoon($db, $serverId, $base64) {
        Schema::ensure($db);
        $data = base64_decode((string) $base64, true);
        if (!is_string($data) || strlen($data) < 81 || strlen($data) > 4096 || $data[0] !== "\x7f" || substr($data, 1, 3) !== "\0\0\0") {
            return false;
        }
        $moonId = bin2hex(substr($data, 4, 5));
        $known = $db->fetchAll('SELECT DISTINCT moon_id FROM networks WHERE server_id = ? AND moon_id IS NOT NULL AND moon_id <> ?', [(int) $serverId, '']) ?: [];
        foreach ($known as $row) {
            if (strtolower((string) $row['moon_id']) !== $moonId) {
                return false;
            }
        }
        $db->execute('UPDATE servers SET moon_id = ?, moon_world = ?, moon_sha = ? WHERE id = ?',
            [$moonId, base64_encode($data), hash('sha256', $data), (int) $serverId]);
        return true;
    }

    /** 网站存的 Moon 文件（原始字节），没有返回 null。 */
    public static function moonWorld($db, $moonId) {
        Schema::ensure($db);
        $row = $db->fetchOne('SELECT moon_world FROM servers WHERE moon_id = ? AND moon_world IS NOT NULL ORDER BY id LIMIT 1', [(string) $moonId]);
        $data = $row ? base64_decode((string) $row['moon_world'], true) : false;
        return is_string($data) ? $data : null;
    }

    /**
     * 记录设备报告的连通情况。$routes 形如 {"direct":true,"1.2.3.4:29443":false}；
     * direct 指网站本身。来源按设备公网 IP 前两段区分；经中转来的看不到真实 IP，就按设备区分。
     */
    public static function recordReports($db, $reporter, $routes, $remoteIp) {
        if (!is_array($routes) || !$routes) {
            return;
        }
        Schema::ensure($db);
        $hosts = self::hosts($db);
        $relayIps = [];
        foreach ($hosts as $h) {
            $relayIps[$h['ip']] = true;
        }
        $panelIp = self::panelIp($db);
        $origin = self::publicIpv4($remoteIp) && !isset($relayIps[$remoteIp])
            ? implode('.', array_slice(explode('.', $remoteIp), 0, 2)) . '.*'
            : $reporter;
        foreach (array_slice($routes, 0, 20, true) as $key => $ok) {
            $ip = $key === 'direct' ? $panelIp : (preg_match('/^([0-9.]{7,15}):\d{1,5}$/', (string) $key, $m) ? $m[1] : null);
            if ($ip === null || !isset($relayIps[$ip]) || !is_bool($ok)) {
                continue;
            }
            $db->execute(
                'INSERT INTO relay_reports (reporter, target_ip, origin, ok, updated_at) VALUES (?, ?, ?, ?, NOW())
                 ON DUPLICATE KEY UPDATE origin = VALUES(origin), ok = VALUES(ok), updated_at = NOW()',
                [substr((string) $reporter, 0, 40), $ip, $origin, $ok ? 1 : 0]
            );
        }
    }
}
