<?php
// SQLite fixtures only; verifies batching and parity with the existing charging rules.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/exit/services/NetworkExitService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
use App\Services\NetworkExitService;
$flag = new ReflectionProperty(NetworkExitService::class, 'ensured'); $flag->setValue(null, true);
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
class TrafficTestDb {
    public $pdo;
    public $reads = 0;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->exec('CREATE TABLE users(id INT PRIMARY KEY, role TEXT);
            CREATE TABLE exit_account_usage(month TEXT, user_id INT, bytes INT);
            CREATE TABLE exit_traffic_plans(user_id INT, monthly_bytes INT, starts_at TEXT, expires_at TEXT, voided_at TEXT);
            INSERT INTO users VALUES(1,"admin"),(2,"user"),(3,"user"),(4,"user"),(5,"user"),(6,"user"),(7,"subadmin"),(8,"user")');
    }
    public function execute($sql, $p = []) { $s = $this->pdo->prepare($sql); $s->execute($p); }
    public function fetchAll($sql, $p = []) { $this->reads++; $s = $this->pdo->prepare($sql); $s->execute($p); return $s->fetchAll(PDO::FETCH_ASSOC); }
    public function fetchOne($sql, $p = []) { return $this->fetchAll($sql, $p)[0] ?? false; }
}
$db = new TrafficTestDb(); $svc = new NetworkExitService($db); $gb = 1073741824; membership_test_tables($db);
$past = date('Y-m-d H:i:s', time() - 86400); $old = date('Y-m-d H:i:s', time() - 86400 * 60);
$next = date('Y-m-d H:i:s', time() + 86400 * 10); $last = date('Y-m-d H:i:s', time() + 86400 * 20);
$plan = function ($uid, $size, $start, $end, $void = null) use ($db, $gb) { $db->execute('INSERT INTO exit_traffic_plans VALUES(?,?,?,?,?)', [$uid, $size * $gb, $start, $end, $void]); };
$plan(2, 100, $past, $next); $plan(2, 50, $past, $last); $plan(2, 999, $old, $past); $plan(2, 999, $past, $last, $past); $plan(2, 500, $next, $last);
$plan(3, 100, $old, $past); $plan(4, 100, $next, $last); $plan(6, 10, $past, $next); $plan(7, 5, $past, $next); $plan(8, 100, $past, $last, $past);
foreach ([1 => 3, 2 => 30, 6 => 12] as $uid => $used) { $db->execute('INSERT INTO exit_account_usage VALUES(?,?,?)', [date('Y-m'), $uid, $used * $gb]); }
$db->execute('INSERT INTO exit_account_usage VALUES(?,?,?)', ['2000-01', 2, 999 * $gb]);
$a = $svc->allowances([1,2,2,3,4,5,6,7,8,9,0,-1]);
check($db->reads === 5, 'traffic queried separately for each user/device'); // 用量、套餐、用户各一次 + 会员等级、会员各一次
check(count($a) === 8 && !isset($a[9]), 'missing or invalid users were fabricated');
check($a[1]['unlimited'] && $a[1]['remaining'] === null && $a[1]['used'] === 3 * $gb && $a[1]['state'] === 'unlimited', 'unlimited account incorrect');
check($a[2]['quota'] === 150 * $gb && $a[2]['used'] === 30 * $gb && $a[2]['remaining'] === 120 * $gb && $a[2]['active_plans'] === 2, 'active plan total/shared current-month usage incorrect');
check($a[2]['next_expires_at'] === $next && $a[2]['expires_at'] === $last && $a[2]['used_percent'] === 20.0, 'earliest/latest expiry or progress wrong');
check($a[3]['state'] === 'expired' && $a[3]['expired_at'] === $past && $a[3]['quota'] === 0, 'expired plan counted or date lost');
check($a[4]['state'] === 'pending' && $a[4]['starts_at'] === $next && $a[4]['quota'] === 0, 'pending plan granted early');
check($a[5]['state'] === 'none' && $a[8]['state'] === 'none', 'no plan / voided plan incorrectly active');
check($a[6]['state'] === 'exhausted' && $a[6]['remaining'] === 0 && $a[6]['used_percent'] === 100 && !$a[6]['allowed'], 'exhausted quota or progress clamp wrong');
check(!$a[7]['unlimited'] && $a[7]['allowed'], 'subadmin granted unlimited traffic');
foreach ($a as $uid => $row) {
    $legacy = $svc->allowance($uid);
    foreach (['quota', 'used', 'allowed', 'unlimited', 'expires_at'] as $field) { check($row[$field] === $legacy[$field], 'display and charging rules differ for user ' . $uid . ' / ' . $field); }
}
check($svc->allowances([]) === [], 'empty account list wrong');
echo "PASS: batched shared account traffic matches charging rules, remaining and usage progress, unlimited, expired/pending/voided plans, multiple expiry dates, missing accounts\n";
