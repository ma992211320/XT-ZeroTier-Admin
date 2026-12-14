<?php
// Isolated SQLite. Never touches a real device or network.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/mesh/services/MeshDeviceService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
use App\Services\MeshDeviceService;
use App\Helpers\DesktopApiException;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);
$flag = new ReflectionProperty(App\Services\NetworkExitService::class, 'ensured'); $flag->setValue(null, true); // 出口相关表下面手工建好了

class DevTestDb {
    public $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE mesh_devices(node_id TEXT PRIMARY KEY, user_id INT, os TEXT DEFAULT '', version TEXT DEFAULT '', hostname TEXT DEFAULT '', networks TEXT DEFAULT '', status_json TEXT, can_cmd INT DEFAULT 0, first_seen_at TEXT DEFAULT CURRENT_TIMESTAMP, last_seen_at TEXT);
          CREATE TABLE mesh_commands(id INTEGER PRIMARY KEY AUTOINCREMENT, node_id TEXT, type TEXT, state TEXT DEFAULT 'pending', ok INT DEFAULT 0, output TEXT, created_by INT, created_at TEXT DEFAULT (datetime('now','localtime')), sent_at TEXT, done_at TEXT);
          CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, email TEXT, role TEXT);
          CREATE TABLE exit_account_usage(month TEXT, user_id INT, bytes INT DEFAULT 0, PRIMARY KEY(month, user_id));
          CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY, user_id INT, monthly_bytes INT, starts_at TEXT, expires_at TEXT, voided_at TEXT);
          CREATE TABLE networks(id INTEGER PRIMARY KEY, network_id TEXT, name TEXT);
          CREATE TABLE network_members(network_id TEXT, member_id TEXT, member_name TEXT);
          CREATE TABLE network_exits(id INTEGER PRIMARY KEY, network_id TEXT, member_id TEXT, kind TEXT, ref_id INT, label TEXT DEFAULT '', zt_ip TEXT, subnet TEXT, state TEXT DEFAULT 'pending', message TEXT DEFAULT '', created_at TEXT, updated_at TEXT);
          CREATE TABLE network_exit_choices(network_id TEXT, member_id TEXT, exit_id INT, zt_ip TEXT DEFAULT '', mode TEXT DEFAULT '', items TEXT, state TEXT DEFAULT 'pending', message TEXT DEFAULT '', updated_at TEXT, PRIMARY KEY(network_id, member_id));
          CREATE TABLE exit_enroll_tokens(id INTEGER PRIMARY KEY);
          INSERT INTO users VALUES (1, 'admin', 'a@example.test', 'admin');
          INSERT INTO networks VALUES (1, '1111111111000001', '品茗网络锁');
          INSERT INTO network_members VALUES ('1111111111000001', '2222222222', '服务器1');
          INSERT INTO network_exits (id, network_id, member_id, kind, ref_id, label, zt_ip, subnet, state) VALUES (5, '1111111111000001', 'aabbcc0005', 'server', 7, '首尔', '192.168.42.243', '192.168.42.0/24', 'active');
          INSERT INTO network_exit_choices (network_id, member_id, exit_id, mode, items, state) VALUES ('1111111111000001', '2222222222', 5, 'smart', NULL, 'active');");
    }
    private function q($sql, $p = []) {
        $sql = str_replace(['TIMESTAMPDIFF(SECOND, d.last_seen_at, NOW())', 'TIMESTAMPDIFF(SECOND, r.last_seen_at, NOW())', 'DATE_SUB(NOW(), INTERVAL 5 MINUTE)'],
            ["(strftime('%s', 'now', 'localtime') - strftime('%s', d.last_seen_at))", "(strftime('%s', 'now', 'localtime') - strftime('%s', r.last_seen_at))", "datetime('now', 'localtime', '-5 minutes')"], $sql);
        $s = $this->pdo->prepare($sql); $s->execute($p); return $s;
    }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function lastInsertId() { return $this->pdo->lastInsertId(); }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function denied($fn, $status) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->httpStatus === $status, 'wrong status ' . $e->httpStatus . ': ' . $e->getMessage()); return; }
    throw new RuntimeException('unsafe request accepted');
}

check(MeshDeviceService::parseAgent('XTMeshHelper/1.1.5') === ['windows', '1.1.5'], 'windows UA');
check(MeshDeviceService::parseAgent('XTMeshHelperMac/0.1.0 (darwin arm64)') === ['macos', '0.1.0'], 'macOS UA');
check(MeshDeviceService::parseAgent('xtmesh/1.0.1 (linux)') === ['linux', '1.0.1'], 'linux UA');
check(MeshDeviceService::parseAgent('curl/8.5') === ['', ''], 'foreign UA');
check(MeshDeviceService::parseAgent('XTMeshHelper/CS1.3.8') === ['windows', 'CS1.3.8'], 'windows beta UA');
check(MeshDeviceService::parseAgent('XTMeshHelperMac/CS0.2.0 (darwin arm64)') === ['macos', 'CS0.2.0'], 'macOS beta UA');
check(MeshDeviceService::parseAgent('XTMeshHelper/dev') === ['', ''] && MeshDeviceService::parseAgent('XTMeshHelper/policy-dns-v2-fix02') === ['', ''], 'unversioned dev build UA');
check(MeshDeviceService::compareVersions('CS1.3.8', '1.2.11') > 0 && MeshDeviceService::compareVersions('CS1.2.7', '1.2.8') < 0 && MeshDeviceService::compareVersions('CS1.2.8', '1.2.8') === 0, 'beta version compare');

$db = new DevTestDb(); $svc = new MeshDeviceService($db); membership_test_tables($db);
$nets = ['1111111111000001'];

// 旧客户端：登记进清单，不领指令
check($svc->checkIn('aabbcc0006', 1, 'XTMeshHelper/1.1.5', $nets, []) === [], 'old client got commands');
denied(fn() => $svc->queue('aabbcc0006', 'test', 1), 409);
check($svc->checkIn('aaaaaaaaaa', 1, 'curl/8', $nets, ['cmd' => '1']) === [] && !$db->fetchOne("SELECT 1 FROM mesh_devices WHERE node_id='aaaaaaaaaa'"), 'unknown UA should not be listed');

// 新客户端：带状态和主机名，领指令、回报结果
$status = json_encode(['active' => true, 'mode' => 'smart', 'label' => '首尔', 'since' => '2026-10-24 21:18:33']);
$svc->checkIn('2222222222', 1, 'xtmesh/1.1.0 (linux)', $nets, ['cmd' => '1', 'host' => 'VM-EXAMPLE-ubuntu', 'status' => $status]);
denied(fn() => $svc->queue('2222222222', 'rm -rf', 1), 400);
denied(fn() => $svc->queue('not-a-node', 'test', 1), 400);
denied(fn() => $svc->queue('bbbbbbbbbb', 'test', 1), 409);
$id = $svc->queue('2222222222', 'test', 1);
check($svc->queue('2222222222', 'test', 1) === $id, 'duplicate command not merged');
$logId = $svc->queue('2222222222', 'log', 1);
check($svc->command($id)['state'] === 'pending', 'should be pending');
$got = $svc->checkIn('2222222222', 1, 'xtmesh/1.1.0 (linux)', $nets, ['cmd' => '1']);
check($got === [['id' => $id, 'type' => 'test'], ['id' => $logId, 'type' => 'log']], 'commands not delivered: ' . json_encode($got));
check($svc->checkIn('2222222222', 1, 'xtmesh/1.1.0 (linux)', $nets, ['cmd' => '1']) === [], 'commands delivered twice');
check($svc->command($id)['state'] === 'sent', 'should be sent');
$svc->result('aabbcc0006', $id, true, 'spoofed');   // 别的设备不能回报
check($svc->command($id)['state'] === 'sent', 'other node could report');
$svc->result('2222222222', $id, true, "ChatGPT Web 支持 KR");
$c = $svc->command($id);
check($c['state'] === 'done' && $c['ok'] === true && str_contains($c['output'], 'KR'), 'result not stored');
check($svc->queue('2222222222', 'test', 1) !== $id, 'finished command reused');

// 超时：领走 5 分钟没回报
$db->execute("UPDATE mesh_commands SET sent_at = datetime('now', 'localtime', '-6 minutes') WHERE id = ?", [$logId]);
$c = $svc->command($logId);
check($c['state'] === 'done' && !$c['ok'] && str_contains($c['output'], '没有回报'), 'timeout not applied');

// 清单
$db->execute("UPDATE mesh_devices SET last_seen_at = datetime('now', 'localtime') WHERE node_id = '2222222222'");
$db->execute("UPDATE mesh_devices SET last_seen_at = datetime('now', 'localtime', '-10 minutes') WHERE node_id = 'aabbcc0006'");
$list = [];
foreach ($svc->listDevices() as $d) { $list[$d['node_id']] = $d; }
$s1 = $list['2222222222'];
check($s1['name'] === '服务器1' && $s1['os'] === 'linux' && $s1['hostname'] === 'VM-EXAMPLE-ubuntu' && $s1['online'] && $s1['can_cmd'] && $s1['account'] === 'admin', 'device row wrong: ' . json_encode($s1, JSON_UNESCAPED_UNICODE));
check($s1['status']['label'] === '首尔' && $s1['networks'][0]['chosen'] === 5 && $s1['networks'][0]['mode'] === 'smart' && $s1['networks'][0]['exits'][0]['label'] === '首尔', 'device network/exit wrong');
check($s1['user_id'] === 1 && $s1['traffic']['unlimited'] && $s1['traffic'] === $list['aabbcc0006']['traffic'], 'shared account traffic missing or inconsistent');
check(!$list['aabbcc0006']['online'] && !$list['aabbcc0006']['can_cmd'] && $list['aabbcc0006']['status'] === null, 'old client row wrong');
// 命令行 / 窗口拉配置（不带 cmd）：不领指令，也不清掉「支持指令」
$svc->queue('2222222222', 'apply', 1);
check($svc->checkIn('2222222222', 1, 'xtmesh/1.1.0 (linux)', $nets, []) === [], 'CLI fetch took commands');
check((int) $db->fetchOne("SELECT can_cmd FROM mesh_devices WHERE node_id = '2222222222'")['can_cmd'] === 1, 'CLI fetch cleared can_cmd');
// 旧客户端再来一次（不带 host/status）不能清掉已有的主机名和状态
$svc->checkIn('2222222222', 1, 'xtmesh/1.1.0 (linux)', $nets, ['cmd' => '1']);
$row = $db->fetchOne("SELECT hostname, status_json FROM mesh_devices WHERE node_id = '2222222222'");
check($row['hostname'] === 'VM-EXAMPLE-ubuntu' && $row['status_json'] === $status, 'empty params wiped stored info');

// 路由器（QWRT 插件，不装组网助手）也在清单里：能当出口，不领远程指令
$db->pdo->exec("CREATE TABLE router_devices(id INTEGER PRIMARY KEY, user_id INT, address TEXT, name TEXT, config_json TEXT, status_json TEXT, last_seen_at TEXT, revoked_at TEXT);
  INSERT INTO networks VALUES (2, '111111111144e6a9', '远程打印');
  INSERT INTO network_exits (id, network_id, member_id, kind, ref_id, label, zt_ip, subnet, state) VALUES (8, '111111111144e6a9', 'aabbcc0007', 'router', 3, '示例分部', '192.168.43.18', '192.168.43.0/24', 'active');
  INSERT INTO router_devices VALUES (3, 1, 'aabbcc0007', '示例分部', '{\"mode\":\"main\",\"networks\":[\"111111111144e6a9\"],\"exit_mode\":\"smart\"}',
    '{\"version\":\"1.0.9\",\"model\":\"JDCloud AX1800 Pro\",\"message\":\"作为出口，为 0 台设备转发上网\"}', datetime('now', 'localtime'), NULL);
  INSERT INTO router_devices VALUES (4, 1, 'aaaa000001', '已解绑', '{}', '{}', datetime('now', 'localtime'), '2026-10-01');");
$list = [];
foreach ($svc->listDevices() as $d) { $list[$d['node_id']] = $d; }
$r = $list['aabbcc0007'] ?? null;
check($r && $r['os'] === 'router' && $r['kind'] === 'router' && $r['name'] === '示例分部' && $r['version'] === '1.0.9' && $r['online'] && !$r['can_cmd'], 'router not listed: ' . json_encode($r, JSON_UNESCAPED_UNICODE));
check($r['networks'][0]['is_exit'] && $r['exit_networks'] === ['远程打印'] && str_contains($r['router_message'], '作为出口'), 'router exit role wrong');
check(!isset($list['aaaa000001']), 'revoked router listed');
check(count($list) === 3, 'device count wrong');
denied(fn() => $svc->queue('aabbcc0007', 'test', 1), 409); // 路由器不在组网助手设备表，不能发指令

// Linux connection repair is version gated on the server, including forged requests.
foreach (MeshDeviceService::LINUX_COMMANDS as $type => $label) {
    denied(fn() => $svc->queue('2222222222', $type, 1), 409);
}
$svc->checkIn('cccc000001', 1, 'XTMeshHelper/1.2.5', $nets, ['cmd' => '1']);
denied(fn() => $svc->queue('cccc000001', 'repair-proxy', 1), 400);
$svc->checkIn('dddd000001', 1, 'xtmesh/1.1.4 (linux)', $nets, ['cmd' => '1']);
$repairId = $svc->queue('dddd000001', 'repair-proxy', 1);
check($svc->queue('dddd000001', 'repair-proxy', 1) === $repairId, 'duplicate repairs not merged');
$diagnoseId = $svc->queue('dddd000001', 'diagnose', 1);
$offId = $svc->queue('dddd000001', 'proxy-off', 1);
$got = $svc->checkIn('dddd000001', 1, 'xtmesh/1.1.4 (linux)', $nets, ['cmd' => '1']);
check($got === [['id' => $repairId, 'type' => 'repair-proxy'], ['id' => $diagnoseId, 'type' => 'diagnose'], ['id' => $offId, 'type' => 'proxy-off']], 'repair commands not delivered');
$svc->result('dddd000001', $repairId, false, '端口被占用，未接管');
check(!$svc->command($repairId)['ok'], 'repair failure not preserved');
// Keep the shared fixture unchanged for access-control and traffic tests.
$db->execute("DELETE FROM mesh_commands WHERE node_id IN ('cccc000001', 'dddd000001')");
$db->execute("DELETE FROM mesh_devices WHERE node_id IN ('cccc000001', 'dddd000001')");

$svc->checkIn('eeee000001', 1, 'XTMeshHelperMac/0.1.0 (darwin arm64)', $nets, ['host' => 'MacBook-Pro', 'status' => $status]);
$mac = $db->fetchOne("SELECT os, version, hostname, can_cmd, status_json FROM mesh_devices WHERE node_id = 'eeee000001'");
check($mac['os'] === 'macos' && $mac['version'] === '0.1.0' && $mac['hostname'] === 'MacBook-Pro' && !$mac['can_cmd'] && $mac['status_json'] === $status, 'Mac check-in metadata or remote command capabilities wrong');
$db->execute("DELETE FROM mesh_devices WHERE node_id = 'eeee000001'");

// 正式版升级到测试版（CS 前缀）后继续登记在线、领指令；远程卸载按数字版本放行
$svc->checkIn('ffff000001', 1, 'XTMeshHelper/1.2.11', $nets, ['cmd' => '1']);
$db->execute("UPDATE mesh_devices SET last_seen_at = '2000-01-01 00:00:00' WHERE node_id = 'ffff000001'");
$svc->checkIn('ffff000001', 1, 'XTMeshHelper/CS1.3.8', $nets, ['cmd' => '1']);
$beta = $db->fetchOne("SELECT version, last_seen_at FROM mesh_devices WHERE node_id = 'ffff000001'");
check($beta['version'] === 'CS1.3.8' && $beta['last_seen_at'] !== '2000-01-01 00:00:00', 'beta check-in ignored: ' . json_encode($beta));
$uninstallId = $svc->queue('ffff000001', 'uninstall', 1);
check($svc->checkIn('ffff000001', 1, 'XTMeshHelper/CS1.3.8', $nets, ['cmd' => '1']) === [['id' => $uninstallId, 'type' => 'uninstall']], 'beta client did not get commands');
$db->execute("DELETE FROM mesh_commands WHERE node_id = 'ffff000001'");
$db->execute("DELETE FROM mesh_devices WHERE node_id = 'ffff000001'");

echo "PASS: device check-in from client UA, old clients listed without commands, command queue/dedupe/delivery once, result only from its device, timeout, admin device list with exits and modes, routers listed (exit role, no remote commands), beta CS-version clients\n";

// Simulate another polling request winning between SELECT and the conditional UPDATE.
class CommandClaimRaceDb extends DevTestDb {
    public $claimBeforeReturn=false;
    public $claimMisses=0;
    public function fetchAll($sql,$params=[]){
        $rows=parent::fetchAll($sql,$params);
        if($this->claimBeforeReturn&&str_starts_with($sql,'SELECT id, type FROM mesh_commands')&&$rows){
            parent::execute("UPDATE mesh_commands SET state='sent',sent_at=NOW() WHERE id=? AND state='pending'",[$rows[0]['id']]);
            $this->claimBeforeReturn=false;
        }
        return $rows;
    }
    public function execute($sql,$params=[]){
        $changed=parent::execute($sql,$params);
        if(str_starts_with($sql,"UPDATE mesh_commands SET state = 'sent'")&&$changed===0){$this->claimMisses++;}
        return $changed;
    }
}
$raceDb=new CommandClaimRaceDb();membership_test_tables($raceDb);$raceSvc=new MeshDeviceService($raceDb);
$raceSvc->checkIn('abcdef1234',1,'xtmesh/1.1.0 (linux)',[],['cmd'=>'1']);
$claimedByOther=$raceSvc->queue('abcdef1234','test',1);$claimedHere=$raceSvc->queue('abcdef1234','log',1);
$raceDb->claimBeforeReturn=true;
$got=$raceSvc->checkIn('abcdef1234',1,'xtmesh/1.1.0 (linux)',[],['cmd'=>'1']);
check($raceDb->claimMisses===1,'race fixture did not simulate a lost claim');
check($got===[['id'=>$claimedHere,'type'=>'log']],'losing request received a command claimed by another request');
check($raceSvc->checkIn('abcdef1234',1,'xtmesh/1.1.0 (linux)',[],['cmd'=>'1'])===[],'claimed command delivered on later poll');
$raceSvc->result('abcdef1234',$claimedByOther,true,'completed by the winning request');
check($raceSvc->command($claimedByOther)['state']==='done','winning request can no longer submit its result');
echo "PASS: interleaved command claim, losing poll exclusion, remaining command delivery and winning result acknowledgement\n";
