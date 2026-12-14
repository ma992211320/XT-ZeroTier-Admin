<?php
// Reuse the isolated SQLite fixtures, including the existing command lifecycle checks.
date_default_timezone_set('Asia/Shanghai');
require __DIR__ . '/mesh_device_service_test.php';
require APP_DIR . '/modules/mesh/services/MeshLatencyService.php';

$db->pdo->exec("ALTER TABLE users ADD COLUMN parent_id INT;
    ALTER TABLE networks ADD COLUMN user_id INT;
    CREATE TABLE network_users(network_id INT, user_id INT);
    INSERT INTO users VALUES (10, 'owner', 'owner@example.test', 'subadmin', NULL),
      (11, 'child', 'child@example.test', 'user', 10),
      (12, 'other-subadmin', 'other@example.test', 'subadmin', 10),
      (13, 'grandchild', 'grandchild@example.test', 'user', 11),
      (20, 'foreign', 'foreign@example.test', 'user', NULL);
    UPDATE networks SET user_id = CASE WHEN id = 1 THEN 10 ELSE 20 END;
    UPDATE mesh_devices SET user_id = CASE WHEN node_id = '2222222222' THEN 10 ELSE 11 END;
    UPDATE router_devices SET user_id = 10, config_json = '{\"networks\":[\"1111111111000001\"]}' WHERE id = 3;
    INSERT INTO router_devices VALUES (5, 20, 'ffff000001', 'foreign-router', '{}', '{}', datetime('now', 'localtime'), NULL);");
$viewer = ['id' => 10, 'role' => 'subadmin'];
$nets = ['1111111111000001', '111111111144e6a9'];
foreach (['bbbb000001' => 20, 'bbbb000002' => 12, 'bbbb000003' => 13] as $node => $owner) {
    $svc->checkIn($node, $owner, 'XTMeshHelper/1.2.4', $nets, ['cmd' => '1', 'host' => 'foreign']);
}
$svc->checkIn('aabbcc0006', 11, 'XTMeshHelper/1.2.4', $nets, ['cmd' => '1']);
$db->execute("UPDATE mesh_devices SET can_cmd = 1 WHERE node_id = 'aabbcc0006'");
$devices = $svc->listDevices($viewer);
$nodes = array_column($devices, 'node_id'); sort($nodes);
check($nodes === ['2222222222', 'aabbcc0006', 'aabbcc0007'], 'subadmin saw unrelated devices: ' . json_encode($nodes));
foreach ($devices as $device) {
    check(array_column($device['networks'], 'network_id') === ['1111111111000001'], 'unauthorized network exposed');
}
check($svc->listDevices(['id' => 10, 'role' => 'user']) === [], 'ordinary user accepted as manager');
check($svc->listDevices(['id' => 0, 'role' => 'subadmin']) === [], 'missing viewer accepted');
check(count($svc->listDevices(['id' => 1, 'role' => 'admin'])) === 7, 'admin lost global visibility');

$own = $svc->queue('2222222222', 'log', 10, $viewer);
$child = $svc->queue('aabbcc0006', 'log', 10, $viewer);
check($svc->command($own, $viewer)['node_id'] === '2222222222', 'own device command rejected');
check($svc->command($child, $viewer)['node_id'] === 'aabbcc0006', 'child device command rejected');
$foreign = $svc->queue('bbbb000001', 'test', 1, ['id' => 1, 'role' => 'admin']);
$before = $db->fetchOne('SELECT COUNT(*) AS count FROM mesh_commands')['count'];
foreach (['bbbb000001', 'bbbb000002', 'bbbb000003', '0000000000'] as $node) {
    denied(fn() => $svc->queue($node, 'test', 10, $viewer), 403);
}
check($db->fetchOne('SELECT COUNT(*) AS count FROM mesh_commands')['count'] === $before, 'unauthorized command written');
denied(fn() => $svc->command($foreign, $viewer), 403);
$db->execute('UPDATE users SET parent_id = 20 WHERE id = 11');
denied(fn() => $svc->command($child, $viewer), 403);
$db->execute('UPDATE users SET parent_id = 10 WHERE id = 11');

class ScopedLatencyDb {
    private $inner;
    public function __construct($inner) { $this->inner = $inner; }
    public function fetchAll($sql, $params = []) {
        $sql = str_replace('TIMESTAMPDIFF(SECOND, last_seen_at, NOW())', "(strftime('%s', 'now', 'localtime') - strftime('%s', last_seen_at))", $sql);
        return $this->inner->fetchAll($sql, $params);
    }
    public function __call($method, $args) { return $this->inner->$method(...$args); }
}
class ScopedLatencyCache {
    private $items = [];
    public function get($key) { return $this->items[$key] ?? false; }
    public function set($key, $value, $ttl) { $this->items[$key] = $value; return true; }
}
$latency = new App\Services\MeshLatencyService(new ScopedLatencyDb($db), new ScopedLatencyCache());
$snapshot = $latency->liveStatus($viewer);
$liveNodes = array_column($snapshot['devices'], 'node_id'); sort($liveNodes);
check($liveNodes === $nodes, 'live status exposed unrelated devices');
foreach ($snapshot['devices'] as $device) {
    foreach ($device['links'] as $link) {
        check($link['network_id'] === '1111111111000001', 'live status exposed foreign network');
    }
}
$db->execute('INSERT INTO network_users VALUES (2, 10)');
$childDevice = array_values(array_filter($svc->listDevices($viewer), fn($d) => $d['node_id'] === 'aabbcc0006'))[0];
check(count($childDevice['networks']) === 2, 'assigned network not visible');
$db->execute('DELETE FROM network_users WHERE network_id = 2');
check($latency->liveStatus(['id' => 10, 'role' => 'user'])['devices'] === [], 'live status accepted ordinary user');
echo "PASS: subadmin own/team visibility, network assignment, live status isolation, command ownership, hierarchy changes and admin access\n";
