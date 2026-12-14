<?php
// 会员：SQLite 内存库 + 假 ZeroTier 授权，不连真实数据库、不动真实网络锁。
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/membership/services/LockLeaseService.php';
require APP_DIR . '/modules/exit/services/NetworkExitService.php';
require APP_DIR . '/modules/box/services/BoxAppService.php';
require_once __DIR__ . '/../common/membership_test_tables.php';
use App\Services\MembershipService;
use App\Services\LockLeaseService;
use App\Services\NetworkExitService;
use App\Services\BoxAppService;
use App\Helpers\DesktopApiException as Fault;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);
$flag = new ReflectionProperty(NetworkExitService::class, 'ensured'); $flag->setValue(null, true);
$flag = new ReflectionProperty(BoxAppService::class, 'ensured'); $flag->setValue(null, true);

class MemberTestDb {
    public $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->sqliteCreateFunction('GET_LOCK', fn($k, $t) => 1);
        $this->pdo->sqliteCreateFunction('RELEASE_LOCK', fn($k) => 1);
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, email TEXT, role TEXT DEFAULT 'user', balance NUMERIC DEFAULT 0);
          INSERT INTO users(id, username, role, balance) VALUES(1, 'admin', 'admin', 0), (2, '会员', 'user', 1000), (3, '普通', 'user', 0);
          CREATE TABLE transactions(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, amount NUMERIC, description TEXT, created_at TEXT);
          CREATE TABLE notifications(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, message TEXT, is_read INT);
          CREATE TABLE networks(id INTEGER PRIMARY KEY, user_id INT, network_id TEXT, name TEXT, server_id INT, lifecycle_status TEXT, expiry_date TEXT, seat_limit INT);
          CREATE TABLE network_users(network_id INT, user_id INT);
          CREATE TABLE network_members(id INTEGER PRIMARY KEY AUTOINCREMENT, network_id TEXT, member_id TEXT, member_name TEXT, expiry_at TEXT, authorization_status INT, created_at TEXT, updated_at TEXT);
          CREATE TABLE assist_node_types(node_id TEXT PRIMARY KEY, node_type TEXT);
          CREATE TABLE assist_devices(id INTEGER PRIMARY KEY, network_id TEXT, node_id TEXT, access_type TEXT, state TEXT, expires_at TEXT);
          CREATE TABLE platform_orders(id INTEGER PRIMARY KEY, user_id INT, result_network_id INT, member_address TEXT);
          CREATE TABLE storaged_licenses(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, order_id INT, status TEXT, expires_at TEXT, install_id TEXT, machine_name TEXT, last_sync_at TEXT);
          CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, order_id INT, product_id INT, monthly_bytes INT, starts_at TEXT, expires_at TEXT, note TEXT DEFAULT '', granted_by INT, voided_at TEXT, created_at TEXT);
          CREATE TABLE exit_account_usage(month TEXT, user_id INT, bytes INT DEFAULT 0, updated_at TEXT, PRIMARY KEY(month, user_id));
          CREATE TABLE exit_node_accounts(member_id TEXT PRIMARY KEY, user_id INT, updated_at TEXT);
          CREATE TABLE mesh_devices(node_id TEXT PRIMARY KEY, hostname TEXT, os TEXT);
          INSERT INTO networks(id, user_id, network_id, name) VALUES(1, 1, '" . LockLeaseService::NETWORK . "', '品茗网络锁');");
    }
    private function q($sql, $p = []) {
        // LockLeaseService 的 MySQL 建表语句换成 SQLite 能认的写法
        $sql = preg_replace(['/ENGINE=InnoDB DEFAULT CHARSET=utf8mb4/', '/ ON UPDATE CURRENT_TIMESTAMP/', '/,\s*KEY \w+ \(\w+\)/', '/INT NOT NULL AUTO_INCREMENT PRIMARY KEY/', '/ FOR UPDATE/'],
            ['', '', '', 'INTEGER PRIMARY KEY AUTOINCREMENT', ''], $sql);
        $sql = str_replace('INSERT IGNORE', 'INSERT OR IGNORE', $sql);
        $s = $this->pdo->prepare($sql); $s->execute($p); return $s;
    }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function lastInsertId() { return $this->pdo->lastInsertId(); }
    public function beginTransaction() { $this->pdo->beginTransaction(); }
    public function commit() { $this->pdo->commit(); }
    public function rollBack() { $this->pdo->rollBack(); }
}
class FakeLock extends LockLeaseService {
    public static $auth = [];
    protected function authorizeNow($node, $expires) { self::$auth[$node] = $expires; }
    protected function deauthorizeNow($node) { unset(self::$auth[$node]); }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function deny($fn, $code) {
    try { $fn(); } catch (Fault $e) { check($e->errorCode === $code, 'expected ' . $code . ', got ' . $e->errorCode . ' ' . $e->getMessage()); return; }
    throw new RuntimeException('应拒绝: ' . $code);
}
$db = new MemberTestDb(); membership_test_tables($db);
$m = new MembershipService($db);
$db->execute("UPDATE membership_tiers SET month_price = 30, year_price = 300, is_active = 1 WHERE tier = 'pro'");
$db->execute("UPDATE membership_tiers SET month_price = 90, year_price = 900, is_active = 1 WHERE tier = 'ultra'");

// ---- 购买、续费、升级、降级
check($m->tierOf(3) === 'free' && $m->tierOf(1) === 'ultra', '免费 / 管理员按 Ultra');
deny(fn() => $m->purchase(3, 'pro', 'month'), 'BALANCE_INSUFFICIENT');
deny(fn() => $m->purchase(2, 'pro', 'week'), 'INVALID_INPUT');
$o = $m->purchase(2, 'pro', 'month');
check($o['action'] === 'new' && $m->tierOf(2) === 'pro', '开通 Pro');
check(abs((float) $db->fetchOne('SELECT balance FROM users WHERE id = 2')['balance'] - 970) < 0.001, '扣 30');
$e1 = strtotime($m->status(2)['expires_at']);
check(abs($e1 - (time() + 30 * 86400)) < 5, '30 天');
$o = $m->purchase(2, 'pro', 'month', 2);
check($o['action'] === 'renew' && abs(strtotime($o['expires_at']) - ($e1 + 60 * 86400)) < 5, '续费顺延');
// 剩 90 天 Pro 按月费 30:90 折成 30 天 Ultra，再加买的 30 天
$o = $m->purchase(2, 'ultra', 'month');
check($o['action'] === 'upgrade' && $m->tierOf(2) === 'ultra', '升级 Ultra');
check(abs(strtotime($o['expires_at']) - (time() + 60 * 86400)) < 120, '升级折算: ' . $o['expires_at']);
deny(fn() => $m->purchase(2, 'pro', 'month'), 'INVALID_INPUT');
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE user_id = 2');
check($lic && strtotime($lic['expires_at']) > time() + 59 * 86400, 'Ultra 同步储存端使用权');
check(count($m->orders(2)) === 3 && count($db->fetchAll('SELECT * FROM transactions WHERE user_id = 2')) === 3, '订单和流水');
$db->execute("UPDATE membership_tiers SET is_active = 0 WHERE tier = 'pro'");
deny(fn() => $m->purchase(3, 'pro', 'month'), 'INVALID_INPUT');
$m->adminGrant(1, 3, 'pro', 10, '测试赠送');
check($m->tierOf(3) === 'pro', '后台开通');
deny(fn() => $m->adminGrant(1, 99, 'pro', 10, ''), 'NOT_FOUND');

// ---- 会员网络锁：自动放行、最多 3 台、同一时间 1 台、换机不扣时间
$lock = new FakeLock($db);
$dev = function ($n) { return ['hash' => hash('sha256', 'pc' . $n), 'node' => sprintf('aaaaaaaa%02d', $n), 'name' => '电脑' . $n]; };
$v = $lock->view(3, $dev(1));
check($v['source'] === 'membership' && $v['active'] && $v['member']['state'] === 'ok', '会员自动放行');
check(abs($v['seconds_left'] - 3 * 86400) < 5 && isset(FakeLock::$auth['aaaaaaaa01']), 'Pro 每月 3 天并授权');
$v = $lock->view(3, $dev(2));
check(!$v['active'] && $v['bound'] === 'other' && $v['bound_device_name'] === '电脑1' && $v['can_switch'], '第 2 台：提示已在电脑1使用');
$v = $lock->switchHere(3, $dev(2));
check($v['active'] && !isset(FakeLock::$auth['aaaaaaaa01']) && isset(FakeLock::$auth['aaaaaaaa02']), '换到电脑2，电脑1撤权');
check(abs($v['seconds_left'] - 3 * 86400) < 5, '换机不扣时间');
$lock->view(3, $dev(3));
$v = $lock->view(3, $dev(4));
check($v['member']['state'] === 'device_limit' && !$v['active'] && count($v['member']['devices']) === 3, '第 4 台要先解绑');
$lock->memberUnbind(3, $v['member']['devices'][0]['id']);
$v = $lock->view(3, $dev(4));
check($v['member']['state'] === 'ok' && count($v['member']['devices']) === 3, '解绑一台后可以登记');
$v = $lock->view(3, $dev(2));
check($v['active'], '电脑2仍在用');
// 本月 3 天用完：撤权，提示下月
$db->execute('UPDATE membership_lock_months SET ends_at = ? WHERE user_id = 3', [date('Y-m-d H:i:s', time() - 1)]);
$v = $lock->view(3, $dev(2));
check(!$v['active'] && $v['member']['state'] === 'month_used' && !isset(FakeLock::$auth['aaaaaaaa02']), '本月时长用完');
// 自己买的租期有效时按租期走，不受会员规则影响
$db->execute('INSERT INTO lock_leases (user_id, expires_at) VALUES (2, ?)', [date('Y-m-d H:i:s', time() + 86400)]);
$v = $lock->view(2, $dev(9));
check($v['source'] === 'lease' && $v['active'], '购买的租期优先，互不影响');
// 不是会员也没租期
$v = $lock->view(1 + 99, $dev(8));
check($v['source'] === 'lease' && !$v['active'], '非会员不放行');

// ---- 会员出口：额度、最多 5 台同时在线、移出
$exits = new NetworkExitService($db);
$a = $exits->allowance(2);
check($a['member_quota'] === 300 * 1073741824 && $a['quota'] === $a['member_quota'] && $a['device_limit'] === 5, 'Ultra 300G、5 台');
for ($i = 1; $i <= 6; $i++) {
    $node = sprintf('bbbbbbbb%02d', $i);
    $db->execute('INSERT INTO exit_node_accounts (member_id, user_id) VALUES (?, 2)', [$node]);
    $db->execute('INSERT INTO mesh_devices (node_id, hostname) VALUES (?, ?)', [$node, '设备' . $i]);
    $m->touchExit($node, 2);
    $db->execute('UPDATE membership_exit_slots SET since = ? WHERE member_id = ?', [date('Y-m-d H:i:s', time() - 100 + $i), $node]);
}
check($exits->blockReason('bbbbbbbb05') === '', '第 5 台可用');
check(strpos($exits->blockReason('bbbbbbbb06'), '最多 5 台') !== false, '第 6 台被挡');
$m->kickExit(2, 'bbbbbbbb01');
check($exits->blockReason('bbbbbbbb06') === '' && strpos($exits->blockReason('bbbbbbbb01'), '移出') !== false, '移出一台后第 6 台接上');
$m->unkickExit('bbbbbbbb01');
check(strpos($exits->blockReason('bbbbbbbb01'), '最多 5 台') !== false, '重新选出口后排到队尾');
$db->execute('UPDATE membership_exit_slots SET last_seen = ? WHERE member_id = ?', [date('Y-m-d H:i:s', time() - 600), 'bbbbbbbb02']);
check($exits->blockReason('bbbbbbbb01') === '', '离线的设备让出名额');
// 买了套餐的账号不限设备数（两套互不影响）
$exits->grantPlan(2, null, null, 10 * 1073741824, 30);
$a = $exits->allowance(2);
check($a['device_limit'] === 0 && $a['quota'] === 310 * 1073741824, '购买套餐：额度相加、不限设备');
check($exits->allowances([2, 3])[2]['member_quota'] === 300 * 1073741824, '批量额度含会员');

// ---- 下载门槛：Pro 软件、Ultra 软件，单独购买的照样能下
$box = new BoxAppService($db, sys_get_temp_dir());
$user = function ($id) use ($db) { return $db->fetchOne('SELECT * FROM users WHERE id = ?', [$id]); };
$db->execute("INSERT INTO users(id, username, role) VALUES (4, '路人', 'user')");
check($box->blockReason(['access' => 'pro', 'app_key' => 'meshhelper'], $user(4)) === 'purchase', '非会员要开会员或单独购买');
check($box->blockReason(['access' => 'pro', 'app_key' => 'meshhelper'], $user(3)) === '', 'Pro 可下组网助手');
check($box->blockReason(['access' => 'ultra', 'app_key' => 'storaged'], $user(3)) === 'purchase', 'Pro 不能下储存端');
check($box->blockReason(['access' => 'ultra', 'app_key' => 'storaged'], $user(2)) === '', 'Ultra 可下储存端');
check($box->blockReason(['access' => 'pro', 'app_key' => 'meshhelper'], null) === 'login', '未登录');
$db->execute('INSERT INTO exit_traffic_plans (user_id, monthly_bytes, starts_at, expires_at) VALUES (4, 1, ?, ?)', [date('Y-m-d H:i:s'), date('Y-m-d H:i:s', time() + 86400)]);
check($box->blockReason(['access' => 'pro', 'app_key' => 'meshhelper'], $user(4)) === '', '单独买过出口流量可下组网助手');
check(BoxAppService::buyPathFor(['access' => 'pro', 'app_key' => 'lockhelper']) === '/membership?need=pro&app=lockhelper', '购买页');

// ---- 取消会员
$m->adminRevoke(1, 3, '测试');
check($m->tierOf(3) === 'free' && $exits->allowance(3)['member_quota'] === 0, '取消后回到免费');
deny(fn() => $m->adminRevoke(1, 3, ''), 'INVALID_INPUT');
// ---- 收费打印共享端：Ultra 或买了共享端使用权
check($m->shareAccess(2)['allowed'] && $m->shareAccess(2)['source'] === 'ultra', 'Ultra 可开共享');
$sa = $m->shareAccess(3);
check(!$sa['allowed'] && strpos($sa['message'], '购买') !== false, '非会员未购买不能开共享');
check($box->blockReason(['access' => 'ultra', 'app_key' => 'printer-paid'], $user(3)) === 'purchase', '未购买不能下服务端');
$m->grantPrintShare(3, 1, 30);
check($m->shareAccess(3)['allowed'] && $m->shareAccess(3)['source'] === 'license', '购买共享端使用权后可开');
check($box->blockReason(['access' => 'ultra', 'app_key' => 'printer-paid'], $user(3)) === '', '购买过可下服务端');
$e = strtotime($m->printShareLicense(3)['expires_at']);
$m->grantPrintShare(3, 2, 30);
check(abs(strtotime($m->printShareLicense(3)['expires_at']) - ($e + 30 * 86400)) < 5, '续费顺延');
$db->execute('UPDATE print_share_licenses SET expires_at = ? WHERE user_id = 3', [date('Y-m-d H:i:s', time() - 1)]);
check(!$m->shareAccess(3)['allowed'] && strpos($m->shareAccess(3)['message'], '到期') !== false, '过期后不能开');
check($m->shareAccess(1)['allowed'], '管理员不限');
echo "PASS: membership purchase/renew/upgrade/downgrade guard, admin grant/revoke, storaged with Ultra, member lock (auto, 3 PCs, one active, free switch, monthly window), member exit (quota, 5 online devices, kick, offline release, purchased plans unaffected), download gating with separate purchase, print share (Ultra or license, renew, expiry)\n";
