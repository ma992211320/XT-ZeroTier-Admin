<?php
// Isolated SQLite + fake ZeroTier controller. Never touches a real device or network.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/exit/services/NetworkExitService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
use App\Services\NetworkExitService;
use App\Helpers\DesktopApiException;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);

class ExitTestDb {
    private $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE settings(`key` TEXT PRIMARY KEY, value TEXT);
          CREATE TABLE servers(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, ip TEXT, port INT, api_token TEXT, remark TEXT, status TEXT, role TEXT DEFAULT 'controller', zt_node TEXT, moon_id TEXT, updated_at TEXT);
          CREATE TABLE networks(id INTEGER PRIMARY KEY, network_id TEXT, server_id INT, name TEXT, moon_id TEXT);
          CREATE TABLE network_members(id INTEGER PRIMARY KEY AUTOINCREMENT, network_id TEXT, member_id TEXT, member_name TEXT, authorized_at TEXT, expiry_at TEXT, authorization_status INT, created_at TEXT, updated_at TEXT);
          CREATE TABLE server_metrics(server_id INT PRIMARY KEY, agent_key_hash TEXT, key_created_at TEXT);
          CREATE TABLE server_enroll_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, token_hash TEXT UNIQUE, name TEXT, expires_at TEXT, used_at TEXT, server_id INT, created_by INT, created_at TEXT, exit_networks TEXT);
          CREATE TABLE exit_enroll_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, token_hash TEXT UNIQUE, network_id INT, name TEXT, expires_at TEXT, used_at TEXT, server_id INT, created_by INT, created_at TEXT);
          INSERT INTO networks VALUES(1, '1111111111000001', 2, '品茗网络锁', '1111111111'), (2, '111111111144e6a9', 2, '远程打印', '1111111111');
          CREATE TABLE router_devices(id INTEGER PRIMARY KEY, address TEXT, name TEXT, revoked_at TEXT);
          CREATE TABLE network_exits(id INTEGER PRIMARY KEY AUTOINCREMENT, network_id TEXT, member_id TEXT, kind TEXT, ref_id INT, label TEXT DEFAULT '', zt_ip TEXT, subnet TEXT, state TEXT DEFAULT 'pending', message TEXT DEFAULT '', created_at TEXT, updated_at TEXT, UNIQUE(network_id, member_id));
          CREATE TABLE network_exit_traffic(month TEXT, network_id TEXT, member_id TEXT, exit_id INT, up_bytes INT DEFAULT 0, down_bytes INT DEFAULT 0, updated_at TEXT, PRIMARY KEY(month, network_id, member_id, exit_id));
          CREATE TABLE users(id INTEGER PRIMARY KEY, role TEXT, username TEXT);
          CREATE TABLE platform_products(id INTEGER PRIMARY KEY, name TEXT);
          INSERT INTO users VALUES(1, 'admin', 'root'), (5, 'user', 'u5'), (6, 'user', 'u6');
          CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, order_id INT, product_id INT, monthly_bytes INT, starts_at TEXT, expires_at TEXT, note TEXT DEFAULT '', granted_by INT, voided_at TEXT, created_at TEXT);
          CREATE TABLE exit_account_usage(month TEXT, user_id INT, bytes INT DEFAULT 0, updated_at TEXT, PRIMARY KEY(month, user_id));
          CREATE TABLE exit_node_accounts(member_id TEXT PRIMARY KEY, user_id INT, updated_at TEXT);
          CREATE TABLE network_exit_choices(network_id TEXT, member_id TEXT, exit_id INT, zt_ip TEXT DEFAULT '', mode TEXT DEFAULT '', items TEXT, fallback INT DEFAULT 0, state TEXT DEFAULT 'pending', message TEXT DEFAULT '', updated_at TEXT, PRIMARY KEY(network_id, member_id));
          INSERT INTO servers(id, name, ip) VALUES(2, '腾讯云', '203.0.113.10');
          INSERT INTO router_devices VALUES(1, 'aabbcc000a', '示例办公区路由器', NULL), (2, 'aabbcc000b', '已解绑', '2026-10-01')");
    }
    private function q($sql, $p = []) {
        // 把用到的几处 MySQL 写法换成 SQLite
        $sql = str_replace(['DATE_ADD(NOW(), INTERVAL 2 HOUR)', 'ON DUPLICATE KEY UPDATE'], ["datetime('now', 'localtime', '+2 hours')", 'ON CONFLICT(server_id) DO UPDATE SET'], $sql);
        $s = $this->pdo->prepare($sql); $s->execute($p); return $s;
    }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function lastInsertId() { return $this->pdo->lastInsertId(); }
    public function getPdo() { return $this->pdo; }
    public function beginTransaction() { return $this->pdo->beginTransaction(); }
    public function commit() { return $this->pdo->commit(); }
    public function rollBack() { return $this->pdo->rollBack(); }
}
class ExitTestApi {
    public $members = [
        '1111111111' => ['authorized' => true, 'ipAssignments' => ['192.168.42.62']],
        'aabbcc000a' => ['authorized' => true, 'ipAssignments' => ['fd00::1', '192.168.42.128']],
        '3333333333' => ['authorized' => false, 'ipAssignments' => []],
        'aabbcc0006' => ['authorized' => true, 'ipAssignments' => ['192.168.42.103']],
        'aabbcc000d' => ['authorized' => true, 'ipAssignments' => []],
    ];
    public $named = [];
    public function getMemberFresh($n, $m) { return $this->members[$m] ?? []; }
    public function authorizeMember($n, $m, $on) { $this->members[$m] = ['authorized' => $on, 'ipAssignments' => []]; }
    public function setMemberName($n, $m, $name) { $this->named[$m] = $name; }
    public function getNetworkInfo($n, $fresh = false) { return ['routes' => [['target' => '10.0.0.0/8', 'via' => '192.168.42.1'], ['target' => '192.168.42.0/24', 'via' => null]]]; }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function denied($fn, $status) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->httpStatus === $status, 'wrong status ' . $e->httpStatus . ': ' . $e->getMessage()); return; }
    throw new RuntimeException('unsafe exit request accepted');
}

$db = new ExitTestDb(); $api = new ExitTestApi(); membership_test_tables($db);
$svc = new NetworkExitService($db, fn($n) => $api);
$net = ['id' => 1, 'network_id' => '1111111111000001', 'server_id' => 2];
// 下面先用管理员账号（不限流量）验证出口本身，额度规则在后面单独测
$svc->bindAccount('aabbcc0006', 1); $svc->bindAccount('aabbcc000d', 1);
$other = ['id' => 2, 'network_id' => '111111111144e6a9', 'server_id' => 2];

check($svc->candidate($net, '1111111111')[0] === 'server', 'controller node is not recognised as server exit');
check($svc->candidate($net, 'AABBCC000A')[0] === 'router', 'router node is not recognised');
check($svc->candidate($net, 'aabbcc000b') === null, 'revoked router must not be an exit');
check($svc->candidate($net, 'aabbcc0006') === null, 'plain Windows member must not be an exit');
check($svc->candidates($net, ['1111111111', 'aabbcc0006', 'bad']) === ['1111111111' => 'server'], 'candidate map wrong');

denied(fn() => $svc->markExit($net, 'aabbcc0006'), 409);
denied(fn() => $svc->markExit($net, 'not-an-id'), 400);
$api->members['3333333333'] = ['authorized' => false, 'ipAssignments' => []];
$db->execute("INSERT INTO router_devices VALUES(3, '3333333333', '未授权路由', NULL)");
denied(fn() => $svc->markExit($net, '3333333333'), 409);

$serverExit = $svc->markExit($net, '1111111111');
$row = $db->fetchOne('SELECT * FROM network_exits WHERE id = ?', [$serverExit]);
check($row['zt_ip'] === '192.168.42.62' && $row['subnet'] === '192.168.42.0/24' && $row['label'] === '腾讯云 203.0.113.10' && $row['state'] === 'pending', 'server exit stored wrongly');
$routerExit = $svc->markExit($net, 'aabbcc000a');
check($db->fetchOne('SELECT zt_ip FROM network_exits WHERE id = ?', [$routerExit])['zt_ip'] === '192.168.42.128', 'IPv6 picked instead of IPv4');
check($svc->markExit($net, '1111111111') === $serverExit && count($svc->exits($net['network_id'])) === 2, 're-marking duplicated the exit');

check($svc->choose($net, 'aabbcc0006', $serverExit) === $serverExit, 'choose failed');
check($svc->choose($net, 'aabbcc0006', $routerExit) === $routerExit && count($svc->choices($net['network_id'])) === 1, 'switching exit duplicated the choice');
denied(fn() => $svc->choose($net, '1111111111', $serverExit), 400);
denied(fn() => $svc->choose($net, 'aabbcc000a', $serverExit), 400);
denied(fn() => $svc->choose($other, 'aabbcc0006', $serverExit), 409);
denied(fn() => $svc->choose($net, 'aabbcc0006', 999), 409);

$cfg = $svc->configFor('aabbcc0006');
check(count($cfg) === 1 && $cfg[0]['gateway'] === '192.168.42.128' && $cfg[0]['network_id'] === '1111111111000001' && $cfg[0]['ready'] === false, 'client config wrong');
$svc->reportChoice('aabbcc0006', '1111111111000001', true);
check($svc->choices($net['network_id'])['aabbcc0006']['state'] === 'active', 'client report not stored');

check($svc->tasksFor('server', 2) === [['exit_id' => $serverExit, 'network_id' => '1111111111000001', 'zt_ip' => '192.168.42.62', 'subnet' => '192.168.42.0/24', 'sources' => []]], 'server tasks wrong');
// 只放行选了出口的成员：选择时取控制器 IP，取不到就等客户端回报
$svc->choose($net, 'aabbcc0006', $serverExit);
$svc->choose($net, 'aabbcc000d', $serverExit);
check($svc->tasksFor('server', 2)[0]['sources'] === ['192.168.42.103'], 'exit should only allow members that chose it');
$svc->reportChoice('aabbcc000d', '1111111111000001', true, '', '192.168.42.226');
$svc->reportChoice('aabbcc0006', '1111111111000001', true, '', 'not-an-ip');
check($svc->tasksFor('server', 2)[0]['sources'] === ['192.168.42.103', '192.168.42.226'], 'client-reported IP not used or bad IP overwrote');
$svc->choose($net, 'aabbcc000d', null);
$svc->choose($net, 'aabbcc0006', $routerExit);
$svc->reportChoice('aabbcc0006', '1111111111000001', true);
check($svc->tasksFor('server', 9) === [], 'other server received tasks');
$svc->reportExits('server', 2, [$serverExit => ['ok' => true], $routerExit => ['ok' => true]]);
check($db->fetchOne('SELECT state FROM network_exits WHERE id = ?', [$serverExit])['state'] === 'active', 'exit report not stored');
check($db->fetchOne('SELECT state FROM network_exits WHERE id = ?', [$routerExit])['state'] === 'pending', 'server could report on a router exit');

// 流量：只认本设备的出口和当前选了它的成员，按月累计
$routerRef = (int) $db->fetchOne('SELECT ref_id FROM network_exits WHERE id = ?', [$routerExit])['ref_id'];
$svc->recordTraffic('router', $routerRef, [[$routerExit, '192.168.42.103', 1000, 50000], [$routerExit, '192.168.42.103', 24, 0], [$routerExit, '192.168.42.226', 5, 5], [$routerExit, 'bad', 5, 5]]);
$svc->recordTraffic('server', 2, [[$routerExit, '192.168.42.103', 7, 7]]);
$svc->recordTraffic('router', $routerRef, [[$routerExit, '192.168.42.103', -50, 0]]);
check($svc->monthTraffic('1111111111000001') === ['aabbcc0006' => ['up' => 1024, 'down' => 50000]], 'traffic not summed per member or foreign report accepted');
$db->execute("INSERT INTO network_exit_traffic(month, network_id, member_id, exit_id, up_bytes, down_bytes) VALUES ('2000-01', '1111111111000001', 'aabbcc0006', ?, 9, 9)", [$routerExit]);
check($svc->monthTraffic(null, 'aabbcc0006') === ['1111111111000001' => ['up' => 1024, 'down' => 50000]], 'last month leaked into this month');

$view = $svc->clientOverview('aabbcc0006', [$net + ['name' => '品茗网络锁', 'can_choose' => true], $other + ['name' => '远程打印', 'can_choose' => false]]);
check(count($view) === 2 && count($view[0]['exits']) === 2 && $view[0]['chosen_exit_id'] === $routerExit && $view[0]['state'] === 'active' && $view[0]['can_choose'], 'client overview wrong');
check($view[1]['exits'] === [] && !$view[1]['can_choose'], 'other network leaked exits or permission');
check($view[0]['traffic'] === ['up' => 1024, 'down' => 50000] && $view[1]['traffic'] === ['up' => 0, 'down' => 0], 'client overview traffic wrong');
check(count(array_filter($view[0]['exits'], fn($e) => $e['id'] === $routerExit && $e['label'] === '示例办公区路由器')) === 1, 'enabled router is missing from the assistant exit picker');
$exitView = $svc->clientOverview('1111111111', [$net + ['name' => '品茗网络锁', 'can_choose' => true]]);
check($exitView[0]['is_exit'] && !$exitView[0]['can_choose'] && count($exitView[0]['exits']) === 1, 'exit device must not choose or list itself');

// 出口流量额度：按账号，只管服务器出口；没套餐或用完不放行、不下发路由
$svc->choose($net, 'aabbcc0006', $serverExit);
$svc->bindAccount('aabbcc0006', 5);
check($svc->tasksFor('server', 2)[0]['sources'] === [] && $svc->configFor('aabbcc0006') === [], 'member without plan still allowed through server exit');
check(str_contains($svc->blockReason('aabbcc0006'), '购买') && $svc->clientOverview('aabbcc0006', [$net + ['name' => 'x', 'can_choose' => true]])[0]['blocked'] !== '', 'no-plan reason missing');
$a = $svc->allowance(5); check(!$a['allowed'] && $a['quota'] === 0 && !$a['unlimited'], 'allowance without plan wrong');
$svc->grantPlan(5, 77, 9, 1000, 30);
$svc->grantPlan(5, 78, 9, 500, 30);
$db->execute("INSERT INTO exit_traffic_plans(user_id, monthly_bytes, starts_at, expires_at) VALUES (5, 99999, '2000-01-01 00:00:00', '2000-02-01 00:00:00')");
$a = $svc->allowance(5); check($a['allowed'] && $a['quota'] === 1500, 'plans not summed or expired plan counted');
check($svc->tasksFor('server', 2)[0]['sources'] === ['192.168.42.103'] && count($svc->configFor('aabbcc0006')) === 1, 'member with plan blocked');
$svc->recordTraffic('server', 2, [[$serverExit, '192.168.42.103', 1000, 400]]);
check($svc->allowance(5)['used'] === 1400 && $svc->allowance(5)['allowed'], 'server exit traffic not charged to account');
$svc->recordTraffic('server', 2, [[$serverExit, '192.168.42.103', 50, 50]]);
check(!$svc->allowance(5)['allowed'] && $svc->tasksFor('server', 2)[0]['sources'] === [] && str_contains($svc->blockReason('aabbcc0006'), '用完'), 'exhausted quota still allowed');
$svc->choose($net, 'aabbcc0006', $routerExit);
check(count($svc->configFor('aabbcc0006')) === 1 && $svc->clientOverview('aabbcc0006', [$net + ['name' => 'x', 'can_choose' => true]])[0]['blocked'] === '', 'router exit must not be limited by quota');
$before = $svc->allowance(5)['used'];
$svc->recordTraffic('router', $routerRef, [[$routerExit, '192.168.42.103', 10, 10]]);
check($svc->allowance(5)['used'] === $before, 'router exit traffic charged');
check($svc->allowance(1)['unlimited'] && $svc->allowance(1)['allowed'], 'admin should be unlimited');
// 后台：列出、赠送带备注、作废（立即不计额度，不能重复作废）
$gift = $svc->grantPlan(6, null, null, 2048, 10, '  补偿  ', 1);
check($gift['note'] === '补偿' && (int) $gift['granted_by'] === 1 && $svc->allowance(6)['quota'] === 2048, 'gift plan not granted');
$plans = $svc->listPlans(5);
$active = array_values(array_filter($plans, fn($p) => $p['status'] === 'active'));
check(count($plans) === 3 && count($active) === 2 && $plans[0]['status'] === 'expired' && (int) $plans[0]['id'] > (int) $active[0]['id'], 'plan list or status wrong');
$quotaBefore = $svc->allowance(5)['quota'];
check($svc->voidPlan(5, $active[0]['id']) && !$svc->voidPlan(5, $active[0]['id']), 'void not idempotent');
check(!$svc->voidPlan(6, $active[1]['id']), 'voided another account plan');
$after = array_column($svc->listPlans(5), 'status', 'id');
check($svc->allowance(5)['quota'] === $quotaBefore - (int) $active[0]['monthly_bytes'] && $after[$active[0]['id']] === 'voided' && $after[$active[1]['id']] === 'active', 'voided plan still counted');
$svc->bindAccount('aabbcc0006', 1);

$svc->unmarkExit($net, 'aabbcc000a');
check($svc->configFor('aabbcc0006') === [] && count($svc->exits($net['network_id'])) === 1, 'unmark did not drop dependent choices');
$afterUnmark = $svc->clientOverview('aabbcc0006', [$net + ['name' => '品茗网络锁', 'can_choose' => true]]);
check(!in_array($routerExit, array_column($afterUnmark[0]['exits'], 'id'), true) && $afterUnmark[0]['chosen_exit_id'] === 0, 'disabled router remains selectable in the assistant');
check($svc->choose($net, 'aabbcc0006', null) === null, 'clearing choice failed');

check(NetworkExitService::subnetFor('10.147.20.11', []) === '10.147.20.0/24', 'fallback subnet wrong');
check(NetworkExitService::subnetFor('172.22.5.9', [['target' => '172.22.0.0/16']]) === '172.22.0.0/16', 'route subnet wrong');

// 出口服务器一键添加：和控制器一键接入同一套（install-zt.sh），回填令牌成为控制器，再给勾选的网络做出口
$_SERVER['HTTP_HOST'] = 'zero.kj1001.top'; $_SERVER['HTTPS'] = 'on';
$cmd = $svc->createServerEnroll([1, 2, 999], '', 1);
check(str_starts_with($cmd['name'], '出口服务器-') && preg_match('#install-zt\.sh\?k=([a-f0-9]{48})" \| sudo bash$#', $cmd['command'], $m), 'enroll command wrong: ' . $cmd['command']);
$k = $m[1];
$tok = $db->fetchOne('SELECT * FROM server_enroll_tokens WHERE id = ?', [$cmd['id']]);
check($tok['exit_networks'] === '1,2' && count($svc->exitTargets($tok)) === 2, 'exit networks not stored (unknown id must be dropped)');
check($svc->createServerEnroll([], '', 1)['name'] !== '' && $db->fetchOne('SELECT exit_networks FROM server_enroll_tokens ORDER BY id DESC LIMIT 1')['exit_networks'] === null, 'controller-only enroll should have no exit networks');
denied(fn() => $svc->createServerEnroll([999], '', 1), 409);
$one = $svc->createEnroll($net, '东京', 1);
check($one['name'] === '东京' && $db->fetchOne('SELECT exit_networks FROM server_enroll_tokens WHERE id = ?', [$one['id']])['exit_networks'] === '1', 'network detail enroll should target only this network');
check($svc->enrollStatus($cmd['id'], 1)['status'] === 'pending', 'fresh enroll should be pending');
denied(fn() => $svc->enrollStatus($one['id'], 2), 409);

$bad = \App\Helpers\ServerEnroll::enroll($db, ['k' => $k, 'ip' => '127.0.0.1', 'port' => 1, 'api_token' => 'secret', 'node_id' => '']);
check(!$bad['ok'] && $bad['http'] === 400 && !$db->fetchOne('SELECT used_at FROM server_enroll_tokens WHERE id = ?', [$cmd['id']])['used_at'], 'exit enroll without node id must be rejected before using the token');
$r = \App\Helpers\ServerEnroll::enroll($db, ['k' => $k, 'ip' => '127.0.0.1', 'port' => 1, 'api_token' => 'secret', 'node_id' => 'aabbcc0009', 'hostname' => 'jp']);
check($r['ok'] && preg_match('/^[a-f0-9]{48}$/', $r['agent_key']) && count($r['exit_networks']) === 2, 'enroll result wrong');
$srv = $db->fetchOne('SELECT * FROM servers WHERE id = ?', [$r['server_id']]);
check($srv['role'] === 'controller' && $srv['api_token'] === 'secret' && $srv['zt_node'] === 'aabbcc0009', 'exit server must be stored as a controller with token and node');
// 用带假控制器的服务实例重做一次授权，验证每个网络都授权并命名
$tok = $db->fetchOne('SELECT * FROM server_enroll_tokens WHERE id = ?', [$cmd['id']]);
$att = $svc->attachExitNode($r['server_id'], 'aabbcc0009', $tok, $srv['name']);
check(count($att) === 2 && $att[0]['error'] === '' && $att[0]['moon_id'] === '1111111111', 'attach result wrong');
check(!empty($api->members['aabbcc0009']['authorized']) && $api->named['aabbcc0009'] === $srv['name'], 'member not authorized/named on controller');
check((int) $db->fetchOne("SELECT COUNT(*) AS c FROM network_members WHERE member_id = 'aabbcc0009' AND authorization_status = 1")['c'] === 2, 'member rows not stored for both networks');
check($svc->enrollStatus($cmd['id'], 1)['status'] === 'joined', 'used enroll should be joined');
check($svc->candidate($net, 'aabbcc0009') === ['server', $r['server_id'], $srv['name']], 'exit server not an exit candidate');
denied(fn() => $svc->exitServerReady($r['server_id']), 409); // 还没分到 IP
$api->members['aabbcc0009']['ipAssignments'] = ['192.168.42.88'];
$ready = $svc->exitServerReady($r['server_id']);
check(count($ready) === 2 && is_int($ready['1111111111000001']) && is_int($ready['111111111144e6a9']), 'exit not marked on both networks');
check(count($svc->tasksFor('server', $r['server_id'])) === 2, 'exit server should get a task per network');
$svc->reportExits('server', $r['server_id'], [$ready['1111111111000001'] => ['ok' => true]]);
check($svc->enrollStatus($cmd['id'], 1)['status'] === 'ready' && $svc->enrollStatus($cmd['id'], 2)['status'] === 'joined', 'enroll status per network wrong');
$prog = $svc->enrollExitProgress($db->fetchOne('SELECT * FROM server_enroll_tokens WHERE id = ?', [$cmd['id']]));
check(array_column($prog, 'state') === ['active', 'pending'], 'enroll progress wrong');
denied(fn() => $svc->exitServerReady(2), 409);

// 旧版 install-exit.sh 的命令（2 小时内生成的）仍能用：只做出口、没有令牌
$oldK = str_repeat('c', 48);
$db->execute("INSERT INTO exit_enroll_tokens (token_hash, network_id, name, expires_at) VALUES (?, 1, '旧出口', ?)", [\App\Helpers\ServerEnroll::hashToken($oldK), date('Y-m-d H:i:s', time() + 600)]);
$old = $svc->enrollServer($oldK, 'aabbcc000e', '203.0.113.12', 'old');
check($db->fetchOne('SELECT role, api_token FROM servers WHERE id = ?', [$old['server_id']]) === ['role' => 'exit', 'api_token' => ''], 'legacy exit server stored wrongly');
$api->members['aabbcc000e']['ipAssignments'] = ['192.168.42.89'];
check(count($svc->exitServerReady($old['server_id'])) === 1, 'legacy exit server not marked');

// 网站上给单台设备设分流方式（无桌面的 Linux 只能在网站上改），下发给客户端
$modeNet = ['id' => 1, 'network_id' => '1111111111000001', 'server_id' => 2];
denied(fn() => $svc->setMode($modeNet, 'abcdef0123', 'smart'), 409); // 没选出口不能设
// 用路由器出口（不受出口流量额度限制）
$db->execute("INSERT INTO network_exits (network_id, member_id, kind, ref_id, label, zt_ip, subnet, state) VALUES ('1111111111000001', 'aabbcc000f', 'router', 99, '测试路由', '192.168.42.99', '192.168.42.0/24', 'active')");
$anyExit = ['id' => (int) $db->lastInsertId()];
{
    $db->execute("INSERT OR REPLACE INTO network_exit_choices (network_id, member_id, exit_id) VALUES ('1111111111000001', 'abcdef0123', ?)", [$anyExit['id']]);
    $svc->setMode($modeNet, 'abcdef0123', 'list', ['ChatGPT.com', 'github.com', '8.8.8.0/24', 'github.com']);
    $cfgRow = array_values(array_filter($svc->configFor('abcdef0123'), fn($r) => $r['network_id'] === '1111111111000001'));
    check($cfgRow && $cfgRow[0]['mode'] === 'list' && $cfgRow[0]['items'] === ['chatgpt.com', 'github.com', '8.8.8.0/24'], 'mode/items not delivered: ' . json_encode($cfgRow));
    denied(fn() => $svc->setMode($modeNet, 'abcdef0123', 'list', []), 400);
    denied(fn() => $svc->setMode($modeNet, 'abcdef0123', 'list', ['not a site']), 400);
    denied(fn() => $svc->setMode($modeNet, 'abcdef0123', 'turbo'), 400);
    $svc->setMode($modeNet, 'abcdef0123', '');
    $cfgRow = array_values(array_filter($svc->configFor('abcdef0123'), fn($r) => $r['network_id'] === '1111111111000001'));
    check($cfgRow[0]['mode'] === '' && $cfgRow[0]['items'] === [], 'clearing mode failed');
}

// 一台设备只走一个出口：同一台出口机器在两个网络里都有时，另一个网络自动作为备用线路
{
    $db = new ExitTestDb(); $api = new ExitTestApi(); membership_test_tables($db);
    $svc = new NetworkExitService($db, fn($n) => $api);
    $svc->bindAccount('aabbcc0006', 1);
    $e1 = $svc->markExit($net, '1111111111');
    $revision = $svc->choiceRevisionForServer(2);
    $svc->choose($net, 'aabbcc0006', $e1);
    check($svc->choiceRevisionForServer(2) !== $revision, 'new choice must wake the server worker');
    check(count($db->fetchAll('SELECT * FROM network_exit_choices')) === 1, 'fallback created before exit exists in second network');
    $e2 = $svc->markExit($other, '1111111111');
    $rows = $db->fetchAll('SELECT network_id, exit_id, fallback FROM network_exit_choices ORDER BY fallback');
    check(count($rows) === 2 && $rows[0]['network_id'] === $net['network_id'] && (int) $rows[1]['exit_id'] === $e2 && (int) $rows[1]['fallback'] === 1, 'marking exit in second network did not add fallback');
    $cfg = $svc->configFor('aabbcc0006');
    check(count($cfg) === 2 && $cfg[0]['fallback'] === false && $cfg[1]['fallback'] === true && $cfg[0]['network_id'] === $net['network_id'], 'config must list primary first, fallback flagged');
    $view = $svc->clientOverview('aabbcc0006', [$other + ['name' => '远程打印'], $net + ['name' => '品茗网络锁']]);
    check($view[0]['chosen_fallback'] && !$view[1]['chosen_fallback']
        && $view[0]['exits'][0]['exit_member'] === $view[1]['exits'][0]['exit_member'], 'client overview cannot group the same exit');
    $sources = array_column($svc->tasksFor('server', 2), 'sources', 'exit_id');
    check(in_array('192.168.42.103', $sources[$e2], true), 'exit must allow device on its fallback network');
    $svc->setMode($net, 'aabbcc0006', 'smart');
    check(count($db->fetchAll("SELECT * FROM network_exit_choices WHERE mode = 'smart'")) === 2, 'mode must apply to all lines of the device');
    $svc->reportChoice('aabbcc0006', $other['network_id'], false, '本机已走「x」出口，同一时间只能走一个出口');
    check($db->fetchOne('SELECT state FROM network_exit_choices WHERE network_id = ?', [$other['network_id']])['state'] === 'standby', 'old client report on fallback must be ignored');
    $revision = $svc->choiceRevisionForServer(2);
    $svc->reportChoice('aabbcc0006', $other['network_id'], true);
    check($svc->choiceRevisionForServer(2) === $revision, 'routine status report must not wake the server worker');
    check($db->fetchOne('SELECT state FROM network_exit_choices WHERE network_id = ?', [$net['network_id']])['state'] === 'standby', 'other line must become standby when fallback is used');
    // 选第二个网络的出口：主线路换过去，原网络变备用；分流方式保留
    $svc->choose($other, 'aabbcc0006', $e2);
    $p = $db->fetchOne('SELECT network_id, mode FROM network_exit_choices WHERE fallback = 0');
    check($p['network_id'] === $other['network_id'] && $p['mode'] === 'smart' && count($db->fetchAll('SELECT * FROM network_exit_choices')) === 2, 'switching primary network failed');
    // 取消主线路所在网络的出口：备用升为主线路
    $svc->unmarkExit($other, '1111111111');
    $rows = $db->fetchAll('SELECT network_id, fallback FROM network_exit_choices');
    check(count($rows) === 1 && $rows[0]['network_id'] === $net['network_id'] && (int) $rows[0]['fallback'] === 0, 'fallback not promoted after primary exit removed');
    // 设备在第二个网络没授权时不建备用线路
    $svc->markExit($other, '1111111111');
    $api->members['aabbcc0006'] = ['authorized' => false, 'ipAssignments' => []];
    $svc->syncFallbacks('aabbcc0006');
    check(count($db->fetchAll('SELECT * FROM network_exit_choices')) === 1, 'fallback created where device is not authorized');
    $svc->choose($net, 'aabbcc0006', null);
    check(count($db->fetchAll('SELECT * FROM network_exit_choices')) === 0, 'choosing direct must clear every line');
}

echo "PASS: one exit per device with automatic fallback lines, exit candidates (server/router only), mark/unmark, per-member choice with network isolation, client config/overview, agent tasks limited to choosing members, reports, monthly per-member traffic, per-account exit traffic quota with admin grant/list/void, one-command controller + exit server enrollment for several networks, legacy exit-only enrollment, per-device split mode set on the website\n";
