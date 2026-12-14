<?php
// Isolated SQLite: official exit-traffic product with GB tiers, purchase, plan grant and visibility. No production DB.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/mall/services/PlatformMallService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
require APP_DIR . '/modules/exit/services/NetworkExitService.php';
use App\Services\PlatformMallService;
use App\Services\NetworkExitService;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);
class MallTestDb {
    private $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY, role TEXT, balance REAL, parent_id INT, username TEXT);
          INSERT INTO users VALUES(5, 'user', 100, NULL, 'u5'), (6, 'subadmin', 1, NULL, 's6'), (1, 'admin', 0, NULL, 'admin');
          CREATE TABLE servers(id INTEGER PRIMARY KEY, name TEXT, ip TEXT, port INT, api_token TEXT);
          CREATE TABLE networks(id INTEGER PRIMARY KEY, name TEXT, network_id TEXT, user_id INT, lifecycle_status TEXT);
          CREATE TABLE platform_products(id INTEGER PRIMARY KEY AUTOINCREMENT, product_type TEXT, name TEXT, description TEXT, price REAL, duration_days INT, server_id INT, network_id INT, is_active INT, sort_order INT DEFAULT 0, owner_user_id INT);
          CREATE TABLE platform_product_tiers(id INTEGER PRIMARY KEY AUTOINCREMENT, product_id INT, seats INT, price REAL, sort_order INT);
          CREATE TABLE platform_orders(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, product_id INT, amount REAL, status TEXT, order_action TEXT, expiry_at TEXT, client_request_id TEXT, tier_id INT, seat_count INT);
          CREATE TABLE transactions(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, amount REAL, description TEXT, created_at TEXT);
          CREATE TABLE notifications(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, message TEXT, is_read INT);
          CREATE TABLE network_exits(id INTEGER PRIMARY KEY); CREATE TABLE network_exit_choices(exit_id INT, zt_ip TEXT, mode TEXT, items TEXT, fallback INT DEFAULT 0); CREATE TABLE exit_enroll_tokens(id INT);
          CREATE TABLE network_exit_traffic(month TEXT);
          CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, order_id INT, product_id INT, monthly_bytes INT, starts_at TEXT, expires_at TEXT, note TEXT DEFAULT '', granted_by INT, voided_at TEXT, created_at TEXT);
          CREATE TABLE exit_account_usage(month TEXT, user_id INT, bytes INT DEFAULT 0, updated_at TEXT, PRIMARY KEY(month, user_id));
          CREATE TABLE exit_node_accounts(member_id TEXT PRIMARY KEY, user_id INT, updated_at TEXT);
          INSERT INTO platform_products(id, product_type, name, price, duration_days, is_active) VALUES(3, 'exit_traffic', '出口流量包', 9.9, 30, 1);
          INSERT INTO platform_product_tiers(product_id, seats, price, sort_order) VALUES(3, 50, 9.9, 0), (3, 200, 29, 1);");
    }
    private function q($sql, $p) { $s = $this->pdo->prepare($sql); $s->execute($p); return $s; }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function lastInsertId() { return $this->pdo->lastInsertId(); }
    public function beginTransaction() { $this->pdo->beginTransaction(); } public function commit() { $this->pdo->commit(); } public function rollBack() { $this->pdo->rollBack(); }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
$db = new MallTestDb(); membership_test_tables($db);
$mall = new PlatformMallService($db);
$exits = new NetworkExitService($db);

$listed = $mall->listProductsForBuyer('user', 5);
check(count($listed) === 1 && $listed[0]['product_type'] === 'exit_traffic' && count($listed[0]['tiers']) === 2 && (float) $listed[0]['price'] === 9.9, 'exit traffic product not listed with tiers');
$tier200 = (int) $db->fetchOne('SELECT id FROM platform_product_tiers WHERE seats = 200')['id'];
$r = $mall->purchase(5, 'user', 3, ['tier_id' => $tier200]);
check($r['type'] === 'exit_traffic' && $r['monthly_gb'] === 200, 'purchase result wrong');
check(abs((float) $db->fetchOne('SELECT balance FROM users WHERE id = 5')['balance'] - 71) < 0.001, 'tier price not charged');
$order = $db->fetchOne('SELECT * FROM platform_orders WHERE id = ?', [$r['order_id']]);
check((int) $order['seat_count'] === 200 && (int) $order['tier_id'] === $tier200 && $order['expiry_at'] === $r['expiry_at'], 'order not recorded');
$a = $exits->allowance(5);
check($a['allowed'] && $a['quota'] === 200 * 1073741824, 'plan not granted');
check(abs(strtotime($r['expiry_at']) - time() - 30 * 86400) < 5, 'plan duration wrong');
$mall->purchase(5, 'user', 3, ['tier_id' => 0, 'seats' => 50]);
check($exits->allowance(5)['quota'] === 250 * 1073741824, 'second plan not added');
try { $mall->purchase(6, 'subadmin', 3, ['tier_id' => $tier200]); throw new LogicException('x'); } catch (Exception $e) { check(str_contains($e->getMessage(), '余额不足'), 'insufficient balance accepted'); }
try { $mall->purchase(5, 'user', 3, ['tier_id' => 99999]); throw new LogicException('x'); } catch (Exception $e) { check(!($e instanceof LogicException), 'bad tier accepted'); }
check($exits->allowance(6)['quota'] === 0, 'failed purchase granted plan');
echo "PASS: exit traffic product tiers (GB), purchase charges tier price, grants summed monthly plans, rejects bad tier and low balance\n";
