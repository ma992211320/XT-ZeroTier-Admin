<?php
// Fake database answering ServerRelay's queries. Never touches a real server or firewall.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app');
require APP_DIR . '/modules/server/helpers/ServerRelay.php';
use App\Helpers\ServerRelay;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);

class RelayTestDb {
    public $servers = [];
    public $reports = [];   // rows: target_ip, bad, good
    public $settings = ['panel_public_ip' => '203.0.113.14'];
    public $networks = [];  // server_id => [moon_id]
    public $saved = [];
    public $inserted = [];
    public function fetchAll($q, $p = []) {
        if (str_contains($q, 'JOIN server_metrics')) { return $this->servers; }
        if (str_contains($q, 'FROM relay_reports')) { return $this->reports; }
        if (str_contains($q, 'FROM networks')) { return array_map(fn($m) => ['moon_id' => $m], $this->networks[$p[0]] ?? []); }
        throw new RuntimeException("unexpected fetchAll: $q");
    }
    public function fetchOne($q, $p = []) {
        if (str_contains($q, 'FROM `settings`')) { return isset($this->settings[$p[0]]) ? ['value' => $this->settings[$p[0]]] : false; }
        if (str_contains($q, 'SELECT moon_world FROM servers')) {
            foreach ($this->saved as $row) { if ($row[0] === $p[0]) { return ['moon_world' => $row[1]]; } }
            return false;
        }
        throw new RuntimeException("unexpected fetchOne: $q");
    }
    public function execute($q, $p = []) {
        if (str_contains($q, 'INSERT INTO `settings`')) { $this->settings[$p[0]] = $p[1]; return 1; }
        if (str_contains($q, 'UPDATE servers SET moon_id')) { $this->saved[] = $p; return 1; }
        if (str_contains($q, 'INSERT INTO relay_reports')) { $this->inserted[] = $p; return 1; }
        throw new RuntimeException("unexpected execute: $q");
    }
}
function check($cond, $what) { if (!$cond) { fwrite(STDERR, "FAIL: $what\n"); exit(1); } }
function server($id, $ip, $role = 'controller') { return ['id' => $id, 'ip' => $ip, 'role' => $role, 'moon_sha' => null]; }

$db = new RelayTestDb();
$db->servers = [server(2, 'localhost'), server(3, '203.0.113.13'), server(6, '203.0.113.15', 'exit'), server(9, '10.0.0.5')];

// Panel host listed as localhost uses the panel IP; private addresses never become relays
$hosts = ServerRelay::hosts($db);
check(array_keys($hosts) === [2, 3, 6] && $hosts[2]['ip'] === '203.0.113.14' && $hosts[2]['panel'], 'hosts');

// Controller: forwards for other controllers only, website relay unless it is the panel, moon with itself first
$t2 = ServerRelay::tasksFor($db, 2);
check($t2 === ['ok', 'forward udp 29003 203.0.113.13 9993', 'moon 203.0.113.14/9993 203.0.113.13/29002 203.0.113.15/29002', 'moon_sha -'], 'panel controller tasks');
$t3 = ServerRelay::tasksFor($db, 3);
check(in_array('forward tcp 29443 203.0.113.14 443', $t3, true) && in_array('forward udp 29002 203.0.113.14 9993', $t3, true), 'controller relays panel');
// Exit server: relays everything, owns no moon
$t6 = ServerRelay::tasksFor($db, 6);
check(!preg_grep('/^moon/', $t6) && count(preg_grep('/^forward udp/', $t6)) === 2, 'exit server tasks');
check(ServerRelay::tasksFor($db, 99) === ['ok'], 'unknown server gets nothing');
check(ServerRelay::apiRelays($db) === ['203.0.113.13:29443', '203.0.113.15:29443'], 'api relays skip panel');

// Blocked by 5+ sources (and more bad than good): dropped from moon and api relays; cached for the day
unset($db->settings['relay_blocked_ips']);
$db->reports = [['target_ip' => '203.0.113.13', 'bad' => 5, 'good' => 1], ['target_ip' => '203.0.113.15', 'bad' => 4, 'good' => 0]];
check(ServerRelay::blockedIps($db) === ['203.0.113.13'], 'blocked threshold');
$db->reports = [];
check(ServerRelay::blockedIps($db) === ['203.0.113.13'], 'blocked list cached for the day');
check(ServerRelay::apiRelays($db) === ['203.0.113.15:29443'], 'blocked relay removed');
check(in_array('moon 203.0.113.14/9993 203.0.113.15/29002', ServerRelay::tasksFor($db, 2), true), 'blocked relay left out of moon');
check(in_array('forward udp 29002 203.0.113.14 9993', ServerRelay::tasksFor($db, 3), true), 'blocked server still forwards');

// Moon upload: world file format, id must match the controller's networks
$world = "\x7f\0\0\0" . hex2bin('1111111111') . str_repeat("\1", 8) . str_repeat('k', 64) . str_repeat('r', 50);
$db->networks = [2 => ['1111111111']];
check(ServerRelay::storeMoon($db, 2, base64_encode($world)) && $db->saved[0][0] === '1111111111', 'store moon');
check(ServerRelay::moonWorld($db, '1111111111') === $world, 'read stored moon');
check(ServerRelay::storeMoon($db, 4, base64_encode($world)), 'controller without networks yet: accepted');
$db->networks = [3 => ['2222222222']];
$before = count($db->saved);
check(!ServerRelay::storeMoon($db, 3, base64_encode($world)) && count($db->saved) === $before, 'moon of another controller rejected');
foreach (['', 'not base64!', base64_encode('short'), base64_encode("\x01" . substr($world, 1))] as $bad) {
    check(!ServerRelay::storeMoon($db, 2, $bad), 'bad moon rejected');
}

// Reports: only known relay IPs; origin by /16 when direct, by device when it came through a relay
ServerRelay::recordReports($db, 'router:1', ['direct' => false, '203.0.113.13:29443' => true, '8.8.8.8:29443' => false, 'x' => true], '198.51.100.16');
check(count($db->inserted) === 2 && $db->inserted[0][1] === '203.0.113.14' && $db->inserted[0][2] === '198.51.*' && $db->inserted[0][3] === 0, 'reports direct origin');
ServerRelay::recordReports($db, 'router:1', ['direct' => false], '203.0.113.13');
check(end($db->inserted)[2] === 'router:1', 'origin through relay is the device');
ServerRelay::recordReports($db, 'router:1', 'junk', '1.1.1.1');
check(count($db->inserted) === 3, 'junk ignored');

echo "PASS: relay hosts and tasks, panel and exit roles, blocked relays (threshold, daily cache), moon upload checks, reachability reports\n";
