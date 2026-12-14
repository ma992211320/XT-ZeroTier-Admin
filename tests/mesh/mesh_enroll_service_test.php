<?php
// Isolated SQLite + fake ZeroTier controller. Never touches a real device or network.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/mesh/services/MeshEnrollService.php';
use App\Services\MeshEnrollService;
use App\Helpers\DesktopApiException;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);

class MeshTestDb {
    private $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE networks(id INTEGER PRIMARY KEY, network_id TEXT, server_id INT, name TEXT);
          CREATE TABLE network_members(id INTEGER PRIMARY KEY AUTOINCREMENT, network_id TEXT, member_id TEXT, member_name TEXT, authorized_at TEXT, expiry_at TEXT, authorization_status INT, created_at TEXT, updated_at TEXT);
          CREATE TABLE mesh_enroll_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, token_hash TEXT UNIQUE, network_id INT, name TEXT, expires_at TEXT, used_at TEXT, node_id TEXT, created_by INT, created_at TEXT);
          CREATE TABLE desktop_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, token_hash TEXT, device_name TEXT, product TEXT, last_used_at TEXT, expires_at TEXT, revoked_at TEXT);
          CREATE TABLE settings(id INTEGER PRIMARY KEY, setting_key TEXT, setting_value TEXT, `key` TEXT, `value` TEXT);
          INSERT INTO networks VALUES(1, '1111111111000001', 2, '品茗网络锁');
          CREATE TABLE users(id INTEGER PRIMARY KEY, role TEXT);
          INSERT INTO users VALUES(1, 'admin'), (4, 'user'), (5, 'subadmin')");
    }
    private function q($sql, $p = []) {
        $sql = str_replace('DATE_ADD(NOW(), INTERVAL 2 HOUR)', "datetime('now', 'localtime', '+2 hours')", $sql);
        $s = $this->pdo->prepare($sql); $s->execute($p); return $s;
    }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function lastInsertId() { return $this->pdo->lastInsertId(); }
}
class MeshTestApi {
    public $authorized = [], $named = [], $down = false;
    public $controllerAuthorized = true;
    public function getMemberFresh($n, $m) { if ($this->down) { throw new RuntimeException('controller down'); } return ['authorized' => $this->controllerAuthorized]; }
    public function authorizeMember($n, $m, $on) { if ($this->down) { throw new RuntimeException('controller down'); } $this->authorized[$m] = $on; }
    public function setMemberName($n, $m, $name) { $this->named[$m] = $name; }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function denied($fn, $status) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->httpStatus === $status, 'wrong status ' . $e->httpStatus . ': ' . $e->getMessage()); return; }
    throw new RuntimeException('unsafe request accepted');
}

$_SERVER['HTTP_HOST'] = 'zero.kj1001.top'; $_SERVER['HTTPS'] = 'on';
$db = new MeshTestDb(); $api = new MeshTestApi();
$svc = new MeshEnrollService($db, fn($n) => $api);
$net = ['id' => 1, 'network_id' => '1111111111000001', 'server_id' => 2];

denied(fn() => $svc->create($net, '', 0), 403);
$cmd = $svc->create($net, '', 4);
check($cmd['name'] === 'Linux 服务器1' && preg_match('#^curl -fsSL "https://zero\.kj1001\.top/install-xtmesh\.sh\?k=([a-f0-9]{48})" \| sudo bash$#', $cmd['command'], $m), 'command wrong: ' . $cmd['command']);
$k = $m[1];
check($svc->status($cmd['id'], 1)['status'] === 'pending', 'should be pending');
denied(fn() => $svc->status($cmd['id'], 2), 409);
$tok = $svc->token($k);
check($tok && $tok['zt_network'] === '1111111111000001', 'token lookup failed');

// 安装脚本：变量带引号、bash 语法正确
$script = $svc->installScript($k, $tok);
check(str_contains($script, "NETWORK_ID='1111111111000001'") && str_contains($script, "DEVICE_NAME='Linux 服务器1'") && str_contains($script, 'xtmesh enroll "$ENROLL_KEY"'), 'script vars missing');
$f = tempnam(sys_get_temp_dir(), 'xtm'); file_put_contents($f, $script);
exec('bash -n ' . escapeshellarg($f) . ' 2>&1', $out, $rc); unlink($f);
check($rc === 0, 'install script syntax error: ' . implode("\n", $out));

denied(fn() => $svc->enroll($k, '1111111111', 'h'), 403);       // 普通账号不能登记控制器
denied(fn() => $svc->enroll($k, 'zz', 'h'), 400);
denied(fn() => $svc->enroll(str_repeat('a', 48), 'aabbcc0009', 'h'), 403);

// 控制器连不上：密钥放回，可以重试
$api->down = true;
denied(fn() => $svc->enroll($k, 'aabbcc0009', 'vm-1'), 503);
check($svc->token($k) !== null, 'key must stay usable after a controller failure');
$api->down = false;

$r = $svc->enroll($k, 'aabbcc0009', 'VM-EXAMPLE-ubuntu');
check($r['name'] === 'Linux 服务器1' && $r['network_id'] === '1111111111000001' && preg_match('/^[a-f0-9]{64}$/', $r['token']), 'enroll result wrong');
check(!empty($api->authorized['aabbcc0009']) && $api->named['aabbcc0009'] === 'Linux 服务器1', 'not authorized/named on controller');
$member = $db->fetchOne("SELECT member_name, authorization_status FROM network_members WHERE member_id = 'aabbcc0009'");
check($member === ['member_name' => 'Linux 服务器1', 'authorization_status' => 1], 'member row wrong');
$dt = $db->fetchOne('SELECT user_id, device_name, product, token_hash FROM desktop_tokens');
check($dt['user_id'] == 4 && $dt['product'] === 'client' && str_contains($dt['device_name'], 'VM-EXAMPLE-ubuntu') && $dt['token_hash'] !== $r['token'], 'desktop token wrong');
denied(fn() => $svc->enroll($k, 'aabbcc0009', 'again'), 403);   // 一次性
check($svc->status($cmd['id'], 1) === ['status' => 'done', 'node_id' => 'aabbcc0009'], 'status not done');
check($svc->create($net, '', 4)['name'] === 'Linux 服务器2', 'numbering wrong');

// 平台管理员可登记控制器本机，不修改原成员的名称、授权或租期。
$sub = $svc->create($net, '控制器', 5); preg_match('/k=([a-f0-9]{48})/', $sub['command'], $subKey);
denied(fn() => $svc->enroll($subKey[1], '1111111111', 'controller'), 403);
check($svc->token($subKey[1]) !== null, 'denied controller key was consumed');
$admin = $svc->create($net, '本机组网助手', 1); preg_match('/k=([a-f0-9]{48})/', $admin['command'], $adminKey);
$db->execute("INSERT INTO network_members(network_id,member_id,member_name,authorization_status,expiry_at) VALUES(?,?,'服务器原名',1,'2030-01-01')", [$net['network_id'], '1111111111']);
$original = $db->fetchOne("SELECT * FROM network_members WHERE member_id='1111111111'");
$api->down = true;
denied(fn() => $svc->enroll($adminKey[1], '1111111111', 'controller'), 503);
check($svc->token($adminKey[1]) !== null, 'controller failure consumed key');
$api->down = false;
$api->controllerAuthorized = false;
denied(fn() => $svc->enroll($adminKey[1], '1111111111', 'controller'), 409);
check($svc->token($adminKey[1]) !== null, 'unauthorized controller consumed key');
$api->controllerAuthorized = true;
$r = $svc->enroll($adminKey[1], '1111111111', 'controller');
check(preg_match('/^[a-f0-9]{64}$/', $r['token']) && $r['name'] === '本机组网助手', 'controller enrollment failed');
check($original === $db->fetchOne("SELECT * FROM network_members WHERE member_id='1111111111'"), 'controller membership was changed');
check(!isset($api->authorized['1111111111']) && !isset($api->named['1111111111']), 'controller was reauthorized or renamed');
check($db->fetchOne('SELECT user_id FROM desktop_tokens WHERE token_hash=?', [hash('sha256', $r['token'])])['user_id'] === 1, 'controller token account wrong');
denied(fn() => $svc->enroll($adminKey[1], '1111111111', 'again'), 403);
check($svc->status($admin['id'], 1)['status'] === 'done', 'controller status not done');

echo "PASS: Linux enrollment key, install script syntax, controller authorize/name, desktop token for creator, one-time use, retry after controller failure\n";
