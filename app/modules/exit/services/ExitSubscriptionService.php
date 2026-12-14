<?php
namespace App\Services;

require_once __DIR__ . '/NetworkExitService.php';
require_once __DIR__ . '/../../membership/services/MembershipService.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

use App\Helpers\DesktopApiException as Fault;

final class ExitSubscriptionService {
    public const PORT = 18443;
    public const AGENT_SUFFIX = '.sub9';
    private static $ensured = false;
    private $db;
    private $exits;
    private $probe;

    public function __construct($db, $probe = null) {
        $this->db = $db;
        $this->exits = new NetworkExitService($db);
        $this->probe = $probe;
    }

    public function ensure() {
        if (self::$ensured) { return; }
        $this->exits->ensure();
        try {
            $this->db->fetchOne('SELECT user_id FROM exit_subscriptions LIMIT 1');
            $this->db->fetchOne('SELECT server_id FROM exit_subscription_servers LIMIT 1');
            $this->db->fetchOne('SELECT server_id FROM exit_subscription_usage LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';', file_get_contents(DB_DIR . '/migrations/20261111_exit_subscriptions.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        try { $this->db->fetchOne('SELECT transport FROM exit_subscription_servers LIMIT 1'); }
        catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            try { $this->db->execute("ALTER TABLE exit_subscription_servers ADD COLUMN transport VARCHAR(16) NOT NULL DEFAULT 'http'"); }
            catch (\PDOException $race) { if ($race->getCode() !== '42S21') { throw $race; } }
        }
        try { $this->db->fetchOne('SELECT verified_at FROM exit_subscription_servers LIMIT 1'); }
        catch (\PDOException $e) {
            if ($e->getCode() !== '42S22') { throw $e; }
            try { $this->db->execute('ALTER TABLE exit_subscription_servers ADD COLUMN verified_at DATETIME DEFAULT NULL'); }
            catch (\PDOException $race) { if ($race->getCode() !== '42S21') { throw $race; } }
        }
        self::$ensured = true;
    }

    public static function credential(array $row, $purpose) {
        return hash_hmac('sha256', $purpose . '|' . (int) $row['user_id'] . '|' . $row['secret'], $row['password']);
    }

    private function subscription($userId) {
        $this->ensure();
        return $this->db->fetchOne('SELECT s.*, u.password FROM exit_subscriptions s JOIN users u ON u.id = s.user_id WHERE s.user_id = ?', [(int) $userId]) ?: null;
    }

    public function eligibleServer($serverId) {
        return (bool) $this->db->fetchOne("SELECT id FROM network_exits WHERE kind = 'server' AND ref_id = ? LIMIT 1", [(int) $serverId]);
    }

    public function nodes($readyOnly = true) {
        $this->ensure();
        $rows = $this->db->fetchAll("SELECT s.id, s.name, s.ip, p.port, p.fingerprint, p.transport, p.reported_at, p.verified_at
            FROM servers s LEFT JOIN exit_subscription_servers p ON p.server_id = s.id
            WHERE EXISTS (SELECT 1 FROM network_exits e WHERE e.kind = 'server' AND e.ref_id = s.id)
            ORDER BY s.id") ?: [];
        $out = [];
        foreach ($rows as $row) {
            $host = trim((string) $row['ip']);
            if (!filter_var($host, FILTER_VALIDATE_IP) && !filter_var($host, FILTER_VALIDATE_DOMAIN, FILTER_FLAG_HOSTNAME)) { continue; }
            if (in_array(strtolower($host), ['localhost', '127.0.0.1', '::1'], true)) { continue; }
            $ready = preg_match('/^[a-f0-9]{64}$/D', (string) $row['fingerprint'])
                && !empty($row['reported_at']) && strtotime($row['reported_at']) >= time() - 90
                && !empty($row['verified_at']) && strtotime($row['verified_at']) >= time() - 330;
            if ($readyOnly && !$ready) { continue; }
            $out[] = ['id' => (int) $row['id'], 'name' => $row['name'], 'host' => $host,
                'port' => (int) ($row['port'] ?: self::PORT), 'fingerprint' => $row['fingerprint'], 'transport' => $row['transport'] ?: 'http', 'ready' => (bool) $ready];
        }
        return $out;
    }

    public function status($userId, $base) {
        $row = $this->subscription($userId);
        return ['subscription' => $row ? ['enabled' => (bool) $row['enabled'], 'updated_at' => $row['updated_at']] : null,
            'url' => $row && $row['enabled'] ? rtrim($base, '/') . '/subscribe/clash/' . (int) $userId . '/' . self::credential($row, 'download') : '',
            'allowance' => $this->exits->allowance($userId), 'nodes' => $this->nodes(false)];
    }

    public function change($userId, $action) {
        $this->ensure();
        if (!in_array($action, ['generate', 'reset', 'disable'], true)) { throw new Fault('INVALID_INPUT', '操作无效', 422); }
        // Initialize membership schema before entering a transaction (MySQL DDL commits).
        $allowance = $this->exits->allowance($userId);
        if ($action !== 'disable' && !$allowance['allowed']) { throw new Fault('NO_QUOTA', '请先开通出口流量或续费会员', 403); }
        $this->db->beginTransaction();
        try {
            $this->db->fetchOne('SELECT id FROM users WHERE id = ?' . $this->lockSuffix(), [(int) $userId]);
            $row = $this->subscription($userId);
            $now = date('Y-m-d H:i:s');
            if ($action === 'disable') {
                $this->db->execute('UPDATE exit_subscriptions SET enabled = 0, updated_at = ? WHERE user_id = ?', [$now, (int) $userId]);
                $this->db->execute("DELETE FROM membership_exit_slots WHERE user_id = ? AND member_id LIKE 'v%'", [(int) $userId]);
            } elseif ($action !== 'generate' || !$row || !$row['enabled']) {
                $secret = bin2hex(random_bytes(32));
                $this->db->execute('INSERT INTO exit_subscriptions (user_id, secret, enabled, created_at, updated_at) VALUES (?, ?, 1, ?, ?)
                    ON DUPLICATE KEY UPDATE secret = ?, enabled = 1, updated_at = ?', [(int) $userId, $secret, $now, $now, $secret, $now]);
                $this->db->execute("UPDATE membership_exit_slots SET kicked_at = NULL, since = ? WHERE user_id = ? AND member_id LIKE 'v%'", [$now, (int) $userId]);
            }
            $this->db->commit();
        } catch (\Throwable $e) { $this->db->rollBack(); throw $e; }
    }

    public function download($userId, $token, $yaml = false) {
        $row = $this->subscription($userId);
        if (!$row || !$row['enabled'] || !preg_match('/^[a-f0-9]{64}$/D', (string) $token)
            || !hash_equals(self::credential($row, 'download'), $token)) {
            throw new Fault('NOT_FOUND', '订阅链接已失效', 404);
        }
        $allowance = $this->exits->allowance($userId);
        if (!$allowance['allowed']) { throw new Fault('NO_QUOTA', '出口流量已用完或套餐已到期', 403); }
        $nodes = $this->nodes();
        if (!$nodes) { throw new Fault('NOT_READY', '出口正在准备，请稍后更新订阅', 503); }
        $proxies = [];
        foreach ($nodes as $node) {
            $proxy = ['name' => $node['name'] . ' #' . $node['id'], 'type' => 'http', 'server' => $node['host'],
                'port' => $node['port'], 'username' => (string) $userId, 'password' => self::credential($row, 'proxy'),
                'tls' => true, 'fingerprint' => $node['fingerprint'], 'udp' => false];
            if ($node['transport'] === 'vless-ws') {
                $uuid = substr(self::credential($row, 'proxy'), 0, 32);
                $proxy['type'] = 'vless';
                $proxy['uuid'] = substr($uuid, 0, 8) . '-' . substr($uuid, 8, 4) . '-' . substr($uuid, 12, 4) . '-' . substr($uuid, 16, 4) . '-' . substr($uuid, 20);
                $proxy['network'] = 'ws';
                $proxy['servername'] = 'xt-exit-subscription.invalid';
                $proxy['ws-opts'] = ['path' => '/xt-clash', 'headers' => ['Host' => 'xt-exit-subscription.invalid']];
                unset($proxy['username'], $proxy['password']);
            }
            $proxies[] = $proxy;
        }
        $config = ['mixed-port' => 7890, 'allow-lan' => false, 'mode' => 'rule', 'log-level' => 'warning', 'ipv6' => false,
            'proxies' => $proxies, 'proxy-groups' => [['name' => '出口选择', 'type' => 'select', 'proxies' => array_column($proxies, 'name')]],
            'dns' => ['enable' => true, 'listen' => '127.0.0.1:1053', 'enhanced-mode' => 'fake-ip',
                'nameserver' => ['https://1.1.1.1/dns-query#出口选择', 'https://8.8.8.8/dns-query#出口选择']],
            'rules' => ['DOMAIN-SUFFIX,local,DIRECT', 'IP-CIDR,127.0.0.0/8,DIRECT,no-resolve',
                'IP-CIDR,10.0.0.0/8,DIRECT,no-resolve', 'IP-CIDR,172.16.0.0/12,DIRECT,no-resolve',
                'IP-CIDR,192.168.0.0/16,DIRECT,no-resolve', 'MATCH,出口选择']];
        $body = $yaml ? self::encodeYaml($config) : json_encode($config, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES) . "\n";
        return ['body' => $body, 'allowance' => $allowance];
    }

    private static function encodeYaml(array $data, $indent = 0) {
        $body = '';
        $list = array_is_list($data);
        foreach ($data as $key => $value) {
            $prefix = str_repeat(' ', $indent) . ($list ? '-' : $key . ':');
            if (is_array($value) && $value !== []) {
                $body .= $prefix . "\n" . self::encodeYaml($value, $indent + 2);
            } else {
                $body .= $prefix . ' ' . json_encode($value, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR) . "\n";
            }
        }
        return $body;
    }

    private function lockSuffix() {
        return $this->db->getPdo()->getAttribute(\PDO::ATTR_DRIVER_NAME) === 'mysql' ? ' FOR UPDATE' : '';
    }

    private function recordUsage($serverId, array $rows) {
        if (count($rows) > 1000) { throw new Fault('INVALID_INPUT', '流量记录过多', 422); }
        $months = [date('Y-m'), date('Y-m', strtotime('first day of last month'))];
        foreach ($rows as $row) {
            $uid = (int) ($row['user_id'] ?? 0);
            $month = (string) ($row['month'] ?? '');
            $up = filter_var($row['up'] ?? null, FILTER_VALIDATE_INT, ['options' => ['min_range' => 0, 'max_range' => 1000000000000000]]);
            $down = filter_var($row['down'] ?? null, FILTER_VALIDATE_INT, ['options' => ['min_range' => 0, 'max_range' => 1000000000000000]]);
            if ($uid <= 0 || !in_array($month, $months, true) || $up === false || $down === false) { throw new Fault('INVALID_INPUT', '流量记录无效', 422); }
            if (!$this->db->fetchOne('SELECT user_id FROM exit_subscriptions WHERE user_id = ?', [$uid])) { continue; }
            $this->db->beginTransaction();
            try {
                // A row is created first, then locked, so concurrent retries have a single counter.
                $now = date('Y-m-d H:i:s');
                $this->db->execute('INSERT INTO exit_subscription_usage (server_id, user_id, month, up_bytes, down_bytes, updated_at) VALUES (?, ?, ?, 0, 0, ?)
                    ON DUPLICATE KEY UPDATE server_id = server_id', [$serverId, $uid, $month, $now]);
                $old = $this->db->fetchOne('SELECT up_bytes, down_bytes FROM exit_subscription_usage WHERE server_id = ? AND user_id = ? AND month = ?' . $this->lockSuffix(), [$serverId, $uid, $month]);
                $nextUp = max($up, (int) $old['up_bytes']);
                $nextDown = max($down, (int) $old['down_bytes']);
                $delta = $nextUp + $nextDown - (int) $old['up_bytes'] - (int) $old['down_bytes'];
                $this->db->execute('UPDATE exit_subscription_usage SET up_bytes = ?, down_bytes = ?, updated_at = ? WHERE server_id = ? AND user_id = ? AND month = ?', [$nextUp, $nextDown, $now, $serverId, $uid, $month]);
                if ($delta > 0) {
                    $this->db->execute('INSERT INTO exit_account_usage (month, user_id, bytes, updated_at) VALUES (?, ?, ?, ?)
                        ON DUPLICATE KEY UPDATE bytes = bytes + ?, updated_at = ?', [$month, $uid, $delta, $now, $delta, $now]);
                }
                $this->db->commit();
            } catch (\Throwable $e) { $this->db->rollBack(); throw $e; }
        }
    }

    public function agentConfig($serverId) {
        $this->ensure();
        $congestion = \App\Helpers\ServerEnroll::getSetting($this->db, 'exit_subscription_cc_' . (int) $serverId);
        return ['enabled' => $this->eligibleServer($serverId), 'port' => self::PORT,
            'tcp_congestion_control' => $congestion === 'bbr' ? 'bbr' : ''];
    }

    private function reachable($host, $port, $fingerprint, $transport) {
        if ($this->probe) { return ($this->probe)($host, $port, $fingerprint, $transport); }
        $context = stream_context_create(['ssl' => ['verify_peer' => false, 'verify_peer_name' => false,
            'capture_peer_cert' => true, 'peer_name' => $transport === 'vless-ws' ? 'xt-exit-subscription.invalid' : $host]]);
        $address = strpos($host, ':') !== false ? '[' . $host . ']' : $host;
        $socket = @stream_socket_client('tls://' . $address . ':' . $port, $errno, $error, 0.8, STREAM_CLIENT_CONNECT, $context);
        if (!$socket) { return false; }
        $options = stream_context_get_params($socket);
        fclose($socket);
        $certificate = $options['options']['ssl']['peer_certificate'] ?? null;
        return $certificate && hash_equals($fingerprint, (string) openssl_x509_fingerprint($certificate, 'sha256'));
    }

    public function sync($serverId, array $data) {
        $this->ensure();
        if (!$this->eligibleServer($serverId)) { return ['enabled' => false, 'users' => [], 'lease_seconds' => 0]; }
        $fingerprint = (string) ($data['fingerprint'] ?? '');
        $port = (int) ($data['port'] ?? 0);
        $transport = (string) ($data['transport'] ?? 'http');
        if (!preg_match('/^[a-f0-9]{64}$/D', $fingerprint) || !in_array($port, [443, 80, self::PORT], true)) {
            throw new Fault('INVALID_INPUT', '节点状态无效', 422);
        }
        if (!in_array($transport, ['http', 'vless-ws'], true)) { throw new Fault('INVALID_INPUT', '接入类型无效', 422); }
        if (isset($data['health']) && is_array($data['health'])) {
            $health = array_intersect_key($data['health'], array_flip(['default_cc', 'client_cc', 'connections', 'max_rtt_ms', 'min_cwnd_bytes', 'retransmits', 'max_flush_ms', 'sync_calls', 'max_peer_connections', 'connection_limit_rejections']));
            $health = array_filter($health, static fn($value) => is_scalar($value) && strlen((string) $value) <= 128);
            \App\Helpers\ServerEnroll::saveSetting($this->db, 'exit_subscription_health_' . (int) $serverId, json_encode($health, JSON_THROW_ON_ERROR));
        }
        $this->recordUsage($serverId, (array) ($data['usage'] ?? []));
        $now = date('Y-m-d H:i:s');
        $candidates = [[$port, $transport]];
        foreach (array_slice((array) ($data['ports'] ?? []), 0, 3) as $candidate) {
            if (in_array((int) $candidate, [443, 80, self::PORT], true) && !in_array([(int) $candidate, 'http'], $candidates, true)) {
                $candidates[] = [(int) $candidate, 'http'];
            }
        }
        $old = $this->db->fetchOne('SELECT * FROM exit_subscription_servers WHERE server_id = ?', [$serverId]);
        $verified = null;
        if ($old && $old['fingerprint'] === $fingerprint && !empty($old['verified_at']) && strtotime($old['verified_at']) >= time() - 300
            && in_array([(int) $old['port'], $old['transport']], $candidates, true)) {
            $port = (int) $old['port'];
            $transport = $old['transport'];
            $verified = $old['verified_at'];
        } else {
            $host = (string) ($this->db->fetchOne('SELECT ip FROM servers WHERE id = ?', [$serverId])['ip'] ?? '');
            foreach ($candidates as [$candidatePort, $candidateTransport]) {
                if ($host !== '' && $this->reachable($host, $candidatePort, $fingerprint, $candidateTransport)) {
                    $port = $candidatePort;
                    $transport = $candidateTransport;
                    $verified = $now;
                    break;
                }
            }
        }
        $this->db->execute('INSERT INTO exit_subscription_servers (server_id, port, fingerprint, transport, reported_at, verified_at) VALUES (?, ?, ?, ?, ?, ?)
            ON DUPLICATE KEY UPDATE port = ?, fingerprint = ?, transport = ?, reported_at = ?, verified_at = ?', [$serverId, $port, $fingerprint, $transport, $now, $verified, $port, $fingerprint, $transport, $now, $verified]);
        $subscriptions = $this->db->fetchAll('SELECT s.*, u.password FROM exit_subscriptions s JOIN users u ON u.id = s.user_id WHERE s.enabled = 1 ORDER BY s.user_id') ?: [];
        $members = new MembershipService($this->db);
        $peers = (array) ($data['peers'] ?? []);
        if (count($peers) > 1000) { throw new Fault('INVALID_INPUT', '连接记录过多', 422); }
        $known = array_fill_keys(array_column($subscriptions, 'user_id'), true);
        $peerSlots = [];
        foreach ($peers as $peer) {
            $uid = (int) ($peer['user_id'] ?? 0);
            $ip = (string) ($peer['ip'] ?? '');
            if (!isset($known[$uid]) || !filter_var($ip, FILTER_VALIDATE_IP)) { continue; }
            // The non-hex prefix distinguishes subscription slots from real ZeroTier IDs.
            $slot = 'v' . substr(hash('sha256', 'clash|' . $uid . '|' . $ip), 0, 9);
            $members->touchExit($slot, $uid);
            $peerSlots[$uid][$ip] = $slot;
        }
        $users = [];
        foreach ($subscriptions as $row) {
            $uid = (int) $row['user_id'];
            $allowance = $this->exits->allowance($uid);
            if (!$allowance['allowed']) { continue; }
            $allowedPeers = [];
            foreach ($peerSlots[$uid] ?? [] as $ip => $slot) {
                if (!$allowance['device_limit'] || $members->exitSlotBlock($slot, $uid, $allowance['device_limit']) === '') { $allowedPeers[] = $ip; }
            }
            $users[] = ['id' => $uid, 'password' => self::credential($row, 'proxy'), 'allowed_peers' => $allowedPeers,
                'remaining' => $allowance['unlimited'] ? null : max(0, $allowance['quota'] - $allowance['used']),
                'expires_at' => $allowance['unlimited'] ? null : strtotime($allowance['expires_at']), 'device_limit' => $allowance['device_limit']];
        }
        return ['enabled' => true, 'users' => $users, 'month' => date('Y-m'), 'lease_seconds' => 30];
    }
}
