<?php
// Fixtures only: no production DB, cache files, or network requests.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/mesh/services/MeshLatencyService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
$flag = new ReflectionProperty(App\Services\NetworkExitService::class, 'ensured'); $flag->setValue(null, true);
use App\Services\MeshLatencyService;
use App\Helpers\DesktopApiException;
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
class LatencyCache {
    public $values = [];
    public function get($key) { return $this->values[$key] ?? false; }
    public function set($key, $value, $ttl) { $this->values[$key] = $value; return true; }
}
class LatencyDb {
    public $devices = [];
    public $exits = [];
    public function fetchOne($sql, $params = []) {
        if (str_contains($sql, 'SELECT user_id')) {
            foreach ($this->devices as $d) { if ($d['node_id'] === $params[0]) { return $d; } }
        }
        return false;
    }
    public function fetchAll($sql, $p = []) {
        if (str_contains($sql, 'FROM mesh_devices')) { return $this->devices; }
        if (str_contains($sql, 'FROM router_devices')) { return []; } // 路由器也会并进清单，这里没有路由器
        if (str_contains($sql, 'FROM network_exits')) { return $this->exits; }
        if (str_contains($sql, 'FROM membership_tiers') || str_contains($sql, 'FROM memberships')) { return []; } // 没有会员
        if (str_contains($sql, 'FROM users')) { return [['id' => 7, 'role' => 'user']]; }
        if (str_contains($sql, 'FROM exit_account_usage')) { return [['user_id' => 7, 'bytes' => 30 * 1073741824]]; }
        if (str_contains($sql, 'FROM exit_traffic_plans')) { return [['user_id' => 7, 'quota' => 100 * 1073741824, 'active_plans' => 1, 'expires_at' => '2027-01-01 00:00:00', 'next_expires_at' => '2027-01-01 00:00:00']]; }
        throw new RuntimeException('Unexpected SQL');
    }
}
$db = new LatencyDb(); $mflag = new ReflectionProperty(App\Services\MembershipService::class, 'ensured'); $mflag->setValue(null, true); $cache = new LatencyCache(); $svc = new MeshLatencyService($db, $cache);
$dev = ['node_id' => '1111111111', 'user_id' => 7, 'os' => 'windows', 'version' => '1.2.1', 'networks' => 'aaaaaaaaaa000001', 'last_seen_at' => date('Y-m-d H:i:s'), 'idle' => 0];
$db->devices = [$dev];
$exit = ['id' => 5, 'network_id' => 'aaaaaaaaaa000001', 'member_id' => '2222222222', 'label' => '首尔', 'zt_ip' => '192.168.1.2', 'state' => 'active', 'network_name' => '办公'];
$db->exits = [$exit, array_merge($exit, ['id' => 6, 'label' => '香港', 'member_id' => '3333333333', 'zt_ip' => '192.168.1.3']), array_merge($exit, ['id' => 7, 'network_id' => 'bbbbbbbbbb000001']), array_merge($exit, ['id' => 8, 'member_id' => '1111111111'])];
check($svc->watchSeconds() === 0, 'watch enabled before opening admin');
$links = $svc->liveStatus()['devices'][0]['links'];
check($svc->liveStatus()['devices'][0]['traffic']['remaining'] === 70 * 1073741824, 'live account traffic missing or computed incorrectly');
check(count($links) === 2 && $links[0]['state'] === 'pending' && $svc->watchSeconds() > 30, 'lease, network isolation or self exit exclusion failed');
$sample = ['network_id' => $exit['network_id'], 'exit_id' => 5, 'gateway' => $exit['zt_ip'], 'latency_ms' => 123, 'age_ms' => 100];
try { $svc->report('1111111111', 9, [$sample]); throw new RuntimeException('other account accepted'); }
catch (DesktopApiException $e) { check($e->httpStatus === 403, 'wrong ownership failure'); }
$report = $svc->report('1111111111', 7, [$sample, array_merge($sample, ['exit_id' => 6, 'gateway' => '192.168.1.3', 'latency_ms' => -1])]);
$links = $svc->liveStatus()['devices'][0]['links'];
check($links[0]['state'] === 'measured' && $links[0]['latency_ms'] === 123 && str_contains($links[0]['name'], '首尔'), 'Seoul device measurement not displayed');
check($links[1]['state'] === 'timeout' && $links[1]['latency_ms'] === null, 'timeout fabricated latency');
check($report['watch_seconds'] > 0, 'watch renewal response missing');
foreach ([['gateway' => '1.1.1.1'], ['network_id' => 'bbbbbbbbbb000001'], ['exit_id' => 7], ['latency_ms' => 123.5], ['latency_ms' => -2], ['latency_ms' => 60001], ['age_ms' => 16000]] as $bad) {
    $svc->report('1111111111', 7, [array_merge($sample, $bad)]);
    check($svc->liveStatus()['devices'][0]['links'][0]['state'] === 'pending', 'invalid sample accepted');
}
$svc->report('1111111111', 7, [array_merge($sample, ['latency_ms' => 0])]);
check($svc->liveStatus()['devices'][0]['links'][0]['latency_ms'] === 0, 'zero ms discarded');
$cache->values['mesh-exit-latency:1111111111'][5]['sampled_at'] -= 25;
$link = $svc->liveStatus()['devices'][0]['links'][0];
check($link['state'] === 'stale' && $link['latency_ms'] === null, 'expired measurement still shown');
$svc->report('1111111111', 7, [$sample]);
$db->exits[0]['zt_ip'] = '192.168.1.9';
check($svc->liveStatus()['devices'][0]['links'][0]['state'] === 'pending', 'measurement for previous gateway reused');
$db->devices[0]['idle'] = 91;
check($svc->liveStatus()['devices'][0]['links'][0]['state'] === 'offline', 'offline device retained measurement');
$db->devices[0]['idle'] = 0; $db->devices[0]['version'] = '1.2.0';
check($svc->liveStatus()['devices'][0]['links'][0]['state'] === 'upgrade', 'old client not prompted to update');
$db->devices[0]['version'] = 'CS1.3.8';
$beta = $svc->liveStatus()['devices'][0];
check($beta['links'][0]['state'] === 'pending' && $beta['upgrade_url'] === '', 'beta client prompted to update');
$db->devices[0]['os'] = 'linux'; $db->devices[0]['version'] = '1.1.1'; $db->exits[0]['state'] = 'pending';
check($svc->liveStatus()['devices'][0]['links'][0]['state'] === 'not_ready', 'unready exit given measurement');
// 路由器随心跳回报：只测同网络别人做的、已就绪的出口；没人看页面时不下发
$db->exits[0]['state'] = 'active'; $db->exits[0]['zt_ip'] = '192.168.1.2';
$cache->values = [];
check((new MeshLatencyService($db, $cache))->routerHeartbeat('3333333333', ['aaaaaaaaaa000001'], null) === [], 'router asked to ping without watcher');
$svc->liveStatus();
$targets = $svc->routerHeartbeat('3333333333', ['aaaaaaaaaa000001'], null);
check(count($targets) === 2 && $targets[0] === ['exit_id' => 5, 'network_id' => 'aaaaaaaaaa000001', 'gateway' => '192.168.1.2'], 'router latency targets wrong');
$svc->routerHeartbeat('3333333333', ['aaaaaaaaaa000001'], [$sample, array_merge($sample, ['exit_id' => 6, 'gateway' => '192.168.1.3'])]);
check(array_keys($cache->values['mesh-exit-latency:3333333333']) === [5], 'router sample for own exit accepted');
echo "PASS: router heartbeat latency targets and samples\n";
echo "PASS: device-to-exit RTT, all exits, demand lease, account and network isolation, gateway validation, zero/timeout/stale/offline/old client states\n";
