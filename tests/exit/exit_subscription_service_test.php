<?php
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
date_default_timezone_set('Asia/Shanghai');
require APP_DIR . '/modules/exit/services/ExitSubscriptionService.php';
require __DIR__ . '/../common/membership_test_tables.php';

use App\Services\ExitSubscriptionService;
use App\Helpers\DesktopApiException;

class SubscriptionTestDb {
    private $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INT PRIMARY KEY, role TEXT, password TEXT);
            INSERT INTO users VALUES(1,'admin','admin-password-hash'),(2,'user','user-password-hash'),(3,'user','no-plan-hash');
            CREATE TABLE servers(id INT PRIMARY KEY, name TEXT, ip TEXT);
            INSERT INTO servers VALUES(7,'首尔','203.0.113.7'),(9,'新加坡','203.0.113.9'),(10,'未接入','203.0.113.10');
            CREATE TABLE network_exits(id INT PRIMARY KEY, kind TEXT, ref_id INT);
            INSERT INTO network_exits VALUES(1,'server',7),(2,'server',7),(3,'server',9);
            CREATE TABLE exit_subscriptions(user_id INT PRIMARY KEY,secret TEXT,enabled INT,created_at TEXT,updated_at TEXT);
            CREATE TABLE exit_subscription_servers(server_id INT PRIMARY KEY,port INT,fingerprint TEXT,transport TEXT DEFAULT 'http',reported_at TEXT,verified_at TEXT);
            CREATE TABLE exit_subscription_usage(server_id INT,user_id INT,month TEXT,up_bytes INT,down_bytes INT,updated_at TEXT,PRIMARY KEY(server_id,user_id,month));
            CREATE TABLE exit_account_usage(month TEXT,user_id INT,bytes INT,updated_at TEXT,PRIMARY KEY(month,user_id));
            CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY,user_id INT,monthly_bytes INT,starts_at TEXT,expires_at TEXT,voided_at TEXT);
            INSERT INTO exit_traffic_plans VALUES(1,2,1000,'2020-01-01','2099-01-01',NULL);
            CREATE TABLE mesh_devices(node_id TEXT,hostname TEXT,os TEXT);");
    }
    private function query($sql, $params) {
        if (str_contains($sql, 'ON DUPLICATE KEY UPDATE secret')) {
            $sql = str_replace('ON DUPLICATE KEY UPDATE', 'ON CONFLICT(user_id) DO UPDATE SET', $sql);
        } elseif (str_contains($sql, 'ON DUPLICATE KEY UPDATE server_id')) {
            $sql = str_replace('ON DUPLICATE KEY UPDATE server_id = server_id', 'ON CONFLICT(server_id,user_id,month) DO NOTHING', $sql);
        } elseif (str_contains($sql, 'ON DUPLICATE KEY UPDATE bytes')) {
            $sql = str_replace('ON DUPLICATE KEY UPDATE', 'ON CONFLICT(month,user_id) DO UPDATE SET', $sql);
        } elseif (str_contains($sql, 'ON DUPLICATE KEY UPDATE port')) {
            $sql = str_replace('ON DUPLICATE KEY UPDATE', 'ON CONFLICT(server_id) DO UPDATE SET', $sql);
        }
        $stmt = $this->pdo->prepare($sql);
        $stmt->execute($params);
        return $stmt;
    }
    public function execute($sql, $params = []) { return $this->query($sql, $params)->rowCount(); }
    public function fetchOne($sql, $params = []) { return $this->query($sql, $params)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $params = []) { return $this->query($sql, $params)->fetchAll(PDO::FETCH_ASSOC); }
    public function getPdo() { return $this->pdo; }
    public function beginTransaction() { return $this->pdo->beginTransaction(); }
    public function commit() { return $this->pdo->commit(); }
    public function rollBack() { return $this->pdo->rollBack(); }
}

function check($condition, $message) {
    if (!$condition) { throw new RuntimeException($message); }
}
function denied($callback, $status) {
    try { $callback(); }
    catch (DesktopApiException $e) { check($e->httpStatus === $status, 'Wrong status: ' . $e->getMessage()); return; }
    throw new RuntimeException('Expected rejection');
}
foreach ([App\Helpers\Schema::class, App\Services\NetworkExitService::class, ExitSubscriptionService::class] as $class) {
    (new ReflectionProperty($class, 'ensured'))->setValue(null, true);
}
$db = new SubscriptionTestDb();
membership_test_tables($db);
$service = new ExitSubscriptionService($db, fn() => true);
$base = 'https://example.test';
check(!$service->status(2, $base)['subscription'], 'GET created a subscription');
denied(fn() => $service->change(3, 'generate'), 403);
denied(fn() => $service->change(2, 'invalid'), 422);
$service->change(2, 'generate');
$status = $service->status(2, $base);
$token = basename($status['url']);
denied(fn() => $service->download(2, $token), 503);
denied(fn() => $service->download(3, $token), 404);
denied(fn() => $service->download(2, str_repeat('0', 64)), 404);
$heartbeat = ['fingerprint' => str_repeat('a', 64), 'port' => 18443, 'usage' => [], 'peers' => []];
check(!$service->sync(10, $heartbeat)['enabled'], 'Non-exit server enabled');
$service->sync(7, $heartbeat);
$service->sync(9, $heartbeat);
$result = $service->download(2, $token);
$config = json_decode($result['body'], true, 512, JSON_THROW_ON_ERROR);
check(count($config['proxies']) === 2, 'Physical exit was duplicated');
check($config['proxies'][0]['tls'] && $config['proxies'][0]['fingerprint'] === str_repeat('a', 64), 'Missing certificate pin');
check(!isset($config['proxies'][0]['skip-cert-verify']), 'TLS verification bypassed');
check($config['proxies'][0]['username'] === '2', 'Wrong account credentials');
check($config['dns']['nameserver'][0] === 'https://1.1.1.1/dns-query#出口选择', 'DNS does not follow selected exit');
$yamlConfig = $service->download(2, $token, yaml: true)['body'];
check(str_starts_with($yamlConfig, 'mixed-port: 7890' . "\n"), 'HTTP export is not block YAML');
check(str_contains($yamlConfig, "proxies:\n  -\n    name: "), 'YAML node list is missing');
check(str_contains($yamlConfig, 'username: "2"') && str_contains($yamlConfig, 'tls: true'), 'YAML scalar types changed');
check(str_contains($yamlConfig, 'fingerprint: "' . str_repeat('a', 64) . '"'), 'YAML lost the certificate pin');
$websocketHeartbeat = $heartbeat + ['transport' => 'vless-ws'];
$websocketHeartbeat['port'] = 443;
$service->sync(9, $websocketHeartbeat);
$websocketConfig = json_decode($service->download(2, $token)['body'], true)['proxies'][1];
check($websocketConfig['type'] === 'vless' && $websocketConfig['network'] === 'ws' && strlen($websocketConfig['uuid']) === 36, 'WebSocket node not exported correctly');
check($websocketConfig['servername'] === 'xt-exit-subscription.invalid' && $websocketConfig['ws-opts']['path'] === '/xt-clash', 'Shared HTTPS routing missing');
$db->execute('UPDATE exit_subscription_servers SET verified_at = NULL WHERE server_id = 9');
(new ExitSubscriptionService($db, fn() => false))->sync(9, $heartbeat);
check(count($service->nodes()) === 1, 'Unreachable exit was advertised as usable');
$service->sync(9, $heartbeat);
$db->execute('UPDATE exit_subscription_servers SET verified_at = NULL WHERE server_id = 7');
$fallbackReport = $heartbeat + ['ports' => [443, 80, 18443]];
(new ExitSubscriptionService($db, fn($host, $port) => $port === 80))->sync(7, $fallbackReport);
check((int) $db->fetchOne('SELECT port FROM exit_subscription_servers WHERE server_id = 7')['port'] === 80, 'Reachable fallback port was not selected');
$service->sync(7, $heartbeat);
$oldPassword = $config['proxies'][0]['password'];
$service->change(2, 'generate');
check($service->status(2, $base)['url'] === $status['url'], 'Repeated generate rotated an existing link');
$service->change(2, 'reset');
denied(fn() => $service->download(2, $token), 404);
$token = basename($service->status(2, $base)['url']);
$config = json_decode($service->download(2, $token)['body'], true);
check($config['proxies'][0]['password'] !== $oldPassword, 'Reset left proxy credentials valid');
$service->change(2, 'disable');
denied(fn() => $service->download(2, $token), 404);
check(!$service->sync(7, $heartbeat)['users'], 'Disabled user still in exit auth list');
$service->change(2, 'generate');
$token = basename($service->status(2, $base)['url']);
$report = $heartbeat;
$report['usage'] = [['user_id' => 2, 'month' => date('Y-m'), 'up' => 100, 'down' => 200]];
$service->sync(7, $report);
$service->sync(7, $report);
check((int) $db->fetchOne('SELECT bytes FROM exit_account_usage WHERE user_id = 2')['bytes'] === 300, 'Retry double-charged traffic');
$report['usage'][0]['up'] = 50;
$service->sync(7, $report);
check((int) $db->fetchOne('SELECT bytes FROM exit_account_usage WHERE user_id = 2')['bytes'] === 300, 'Old counter changed usage');
$report['usage'][0]['up'] = 10;
$report['usage'][0]['down'] = 20;
$service->sync(9, $report);
check((int) $db->fetchOne('SELECT bytes FROM exit_account_usage WHERE user_id = 2')['bytes'] === 330, 'Other exit usage not added');
$db->execute('UPDATE exit_account_usage SET bytes = 1000 WHERE user_id = 2');
check(!$service->sync(7, $heartbeat)['users'], 'Exhausted account still allowed');
denied(fn() => $service->download(2, $token), 403);
$db->execute('UPDATE exit_account_usage SET bytes = 0 WHERE user_id = 2');
$db->execute("UPDATE users SET password = 'changed-password' WHERE id = 2");
denied(fn() => $service->download(2, $token), 404);
$token = basename($service->status(2, $base)['url']);
check(count(json_decode($service->download(2, $token)['body'], true)['proxies']) === 2, 'Password change did not produce a usable new link');
$db->execute("UPDATE exit_subscription_servers SET reported_at = '2000-01-01'");
denied(fn() => $service->download(2, $token), 503);
$service->sync(7, $heartbeat);
$db->execute('DELETE FROM exit_traffic_plans WHERE user_id = 2');
$db->execute("UPDATE membership_tiers SET exit_devices = 1 WHERE tier = 'pro'");
$db->execute("INSERT INTO memberships(user_id,tier,started_at,expires_at) VALUES(2,'pro','2020-01-01','2099-01-01')");
$db->execute('INSERT INTO membership_exit_slots(member_id,user_id,since,last_seen) VALUES(?,?,?,?)', ['1234567890', 2, date('Y-m-d H:i:s', time() - 60), date('Y-m-d H:i:s')]);
$heartbeat['peers'] = [['user_id' => 2, 'ip' => '203.0.113.50']];
$users = $service->sync(7, $heartbeat)['users'];
check(count($users) === 1 && !$users[0]['allowed_peers'], 'Subscription bypassed existing member device limit');
$db->execute('DELETE FROM membership_exit_slots WHERE member_id = ?', ['1234567890']);
$users = $service->sync(7, $heartbeat)['users'];
check($users[0]['allowed_peers'] === ['203.0.113.50'], 'Available member slot was not admitted');
echo "PASS subscription isolation, rotation, expiry/quota, pinned TLS, shared idempotent accounting, readiness and device slots\n";
