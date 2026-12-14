<?php
// Isolated SQLite + temp downloads dir. Never touches the real database or downloads/.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/box/services/BoxAppService.php';
use App\Services\BoxAppService;
use App\Helpers\DesktopApiException;
$flag = new ReflectionProperty(App\Helpers\Schema::class, 'ensured'); $flag->setValue(null, true);
$flag = new ReflectionProperty(BoxAppService::class, 'ensured'); $flag->setValue(null, true);

class BoxTestDb {
    public $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $sql = file_get_contents(DB_DIR . '/migrations/20261026_box_apps.sql');
        $sql = preg_replace(['/ENGINE=\w+ DEFAULT CHARSET=\w+/', '/AUTO_INCREMENT PRIMARY KEY/', '/,\s*UNIQUE KEY \w+\((\w+)\)/', '/INSERT IGNORE/'], ['', 'PRIMARY KEY AUTOINCREMENT', ', UNIQUE($1)', 'INSERT OR IGNORE'], $sql);
        $sql = str_replace(['id INT NOT NULL PRIMARY KEY AUTOINCREMENT', '\\\\'], ['id INTEGER PRIMARY KEY AUTOINCREMENT', '\\'], $sql);
        $this->pdo->exec($sql);
        $this->pdo->exec("CREATE TABLE storaged_licenses(id INTEGER PRIMARY KEY, user_id INT, status TEXT, expires_at TEXT, install_id TEXT, machine_name TEXT, last_sync_at TEXT);
          CREATE TABLE desktop_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, token_hash TEXT, device_name TEXT, product TEXT, last_used_at TEXT, expires_at TEXT, revoked_at TEXT, created_at TEXT DEFAULT CURRENT_TIMESTAMP);");
    }
    private function q($sql, $p = []) { $s = $this->pdo->prepare($sql); $s->execute($p); return $s; }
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

$dir = sys_get_temp_dir() . '/box-test-' . getmypid(); @mkdir($dir);
foreach (['XT组网助手-Setup-1.2.1.exe', 'XT组网助手-Setup-1.10.0.exe', 'XT组网助手-1.9.0.exe', 'XT项目管理-储存端-Setup-1.0.69.exe', '测试版-XT项目管理-储存端-Setup-CS1.0.5.exe',
    'ZeroTierOne-1.16.2.msi', 'ZeroTierOne-Win7-1.6.6.msi', 'XT远程修复助手-Setup-3.2.9.exe', '测试版-XT远程修复助手-Setup-CS3.2.8.exe'] as $f) { file_put_contents("$dir/$f", $f); }
$db = new BoxTestDb(); $svc = new BoxAppService($db, $dir);
$admin = ['id' => 1, 'role' => 'admin', 'username' => 'a', 'email' => 'a@x'];
$user = ['id' => 2, 'role' => 'user', 'username' => 'u', 'email' => 'u@x'];

check(count($svc->all()) === 7, 'seed rows');
// 版本取最高、只认安装向导、MSI 不混 Win7 版
check($svc->latest($svc->find('meshhelper'))['version'] === '1.10.0', 'mesh latest');
check($svc->latest($svc->find('meshhelper'), 'beta') === null, 'no beta prefix');
// Enabling the mesh beta must not replace the stable catalog/package selection.
$db->execute("UPDATE box_apps SET beta_prefix = ? WHERE app_key = ?", ['测试版-XT组网助手-', 'meshhelper']);
file_put_contents($dir . '/测试版-XT组网助手-Setup-CS1.3.0.exe', 'mesh-beta-fixture');
check($svc->latest($svc->find('meshhelper'), 'beta')['version'] === 'CS1.3.0', 'mesh beta version');
check($svc->latest($svc->find('meshhelper'))['version'] === '1.10.0', 'mesh stable isolated');
check(basename($svc->packageFor('meshhelper', 'beta', null)) === '测试版-XT组网助手-Setup-CS1.3.0.exe', 'mesh beta download');
check($svc->latest($svc->find('zerotier'))['version'] === '1.16.2', 'zerotier msi');
check($svc->latest($svc->find('storaged'), 'beta')['version'] === 'CS1.0.5', 'storaged beta');
check($svc->find('zerotier')['exe_name'] === '%ProgramFiles(x86)%\\ZeroTier\\One\\zerotier_desktop_ui.exe', 'backslash seed');

// 游客：免登录的有地址，要登录/购买的没地址
$byKey = function ($list) { $o = []; foreach ($list as $a) { $o[$a['key']] = $a; } return $o; };
$guest = $byKey($svc->catalog(null));
check(isset($guest['meshhelper']['stable']['url']) && $guest['meshhelper']['blocked'] === '', 'guest public');
check(!isset($guest['storaged']), 'guest storaged hidden');
check($guest['assist']['blocked'] === 'login' && $guest['assist']['beta']['version'] === 'CS3.2.8', 'guest assist shows version only');
check(!isset($guest['client']['stable']), 'no file = no channel');
check($guest['zerotier']['install_args'] === '/qn /norestart' && $guest['meshhelper']['install_args'] === BoxAppService::SETUP_ARGS, 'default args');

// 登录用户：assist 可下，储存端没买要购买；买了没过期才行；管理员不限
$u = $byKey($svc->catalog($user));
check($u['assist']['blocked'] === '' && isset($u['assist']['stable']['url']), 'user assist');
check(!isset($u['storaged']), 'user storaged hidden without purchase');
$managed = $byKey($svc->catalog($user, true));
check(isset($managed['storaged']) && $managed['storaged']['management_only'], 'restricted app available only as local management metadata');
check(!isset($managed['storaged']['stable']['url']) && !isset($managed['storaged']['stable']['sha256']), 'management metadata never grants download');
denied(fn() => $svc->packageFor('storaged', 'stable', $user), 403);
denied(fn() => $svc->packageFor('storaged', 'stable', null), 401);
$db->execute("INSERT INTO storaged_licenses (user_id, status, expires_at) VALUES (2, 'active', ?)", [date('Y-m-d H:i:s', time() - 60)]);
denied(fn() => $svc->packageFor('storaged', 'stable', $user), 403);
$db->execute("UPDATE storaged_licenses SET expires_at = ?", [date('Y-m-d H:i:s', time() + 86400)]);
check(basename($svc->packageFor('storaged', 'beta', $user)) === '测试版-XT项目管理-储存端-Setup-CS1.0.5.exe', 'bought storaged beta');
check(basename($svc->packageFor('storaged', 'x', $admin)) === 'XT项目管理-储存端-Setup-1.0.69.exe', 'admin storaged stable');
denied(fn() => $svc->packageFor('nope', 'stable', $admin), 400);
denied(fn() => $svc->packageFor('client', 'stable', $admin), 400); // 没有安装包

// 后台：仅管理员的软件对普通用户不出现；隐藏的不出现；前缀不能带路径
$id = $svc->save(0, ['app_key' => 'tool', 'name' => '内部工具', 'access' => 'admin', 'file_kind' => 'setup', 'file_prefix' => 'XT组网助手-', 'is_active' => 1]);
check(!isset($byKey($svc->catalog($user))['tool']) && isset($byKey($svc->catalog($admin))['tool']), 'admin-only hidden');
$svc->save($id, ['app_key' => 'tool', 'name' => '内部工具', 'access' => 'public', 'file_kind' => 'setup', 'file_prefix' => 'XT组网助手-']);
check(!isset($byKey($svc->catalog(null))['tool']), 'inactive hidden');
denied(fn() => $svc->save(0, ['app_key' => 'evil', 'name' => 'x', 'access' => 'public', 'file_kind' => 'setup', 'file_prefix' => '../XT']), 400);
denied(fn() => $svc->save(0, ['app_key' => 'tool', 'name' => 'x', 'access' => 'public', 'file_kind' => 'setup', 'file_prefix' => 'a-']), 400);
denied(fn() => $svc->save(0, ['app_key' => 'Bad Key', 'name' => 'x', 'access' => 'public', 'file_kind' => 'setup', 'file_prefix' => 'a-']), 400);
denied(fn() => $svc->save(0, ['app_key' => 'ok', 'name' => 'x', 'access' => 'root', 'file_kind' => 'setup', 'file_prefix' => 'a-']), 400);

// 代登录：只给支持的软件发令牌，令牌归同一账号
$t = $svc->handoff('meshhelper', $user, 'PC-1');
check(strlen($t['plain']) === 64 && $db->fetchOne('SELECT user_id, device_name, product FROM desktop_tokens WHERE id = ?', [$t['id']]) == ['user_id' => 2, 'device_name' => 'XT盒子·XT组网助手 PC-1', 'product' => 'client'], 'handoff token');
check($db->fetchOne('SELECT product FROM desktop_tokens WHERE id = ?', [$svc->handoff('storaged', $user, '')['id']])['product'] === 'storaged', 'storaged product');
denied(fn() => $svc->handoff('printer', $user, ''), 400);
denied(fn() => $svc->handoff('zerotier', $user, ''), 400);

// 收费打印两端使用独立 client 令牌，开关关闭或应用隐藏时仍拒绝代登录。
foreach (['printer-paid' => 'XT远程打印收费版服务端', 'printer-paid-client' => 'XT远程打印收费版用户端'] as $key => $name) {
    $id = $svc->save(0, ['app_key' => $key, 'name' => $name, 'access' => 'login', 'file_kind' => 'setup', 'file_prefix' => $name . '-', 'sso' => 1, 'is_active' => 1]);
    $issued = $svc->handoff($key, $user, 'Print-PC');
    if ($key === 'printer-paid-client') { check($svc->blockReason($svc->find($key), null) === '', 'paid print client public without membership'); }
    $row = $db->fetchOne('SELECT user_id, product, device_name FROM desktop_tokens WHERE id = ?', [$issued['id']]);
    check($row['user_id'] === 2 && $row['product'] === 'client' && str_contains($row['device_name'], $name), 'paid print handoff scope');
    check($issued['plain'] !== $t['plain'], 'paid print must have an independent token');
    $db->execute('UPDATE box_apps SET sso = 0 WHERE id = ?', [$id]);
    denied(fn() => $svc->handoff($key, $user, ''), 400);
    $db->execute('UPDATE box_apps SET sso = 1, is_active = 0 WHERE id = ?', [$id]);
    denied(fn() => $svc->handoff($key, $user, ''), 400);
}

// USB 锁远程只上架测试版：盒子能取到包，正式版不混入，且不宣称盒子账号可代替证书配对。
foreach (['host' => 'server', 'client' => 'client'] as $role => $category) {
    $title = $role === 'host' ? 'Host' : 'Client';
    $prefix = 'UsbBridge-' . $title . '-';
    $key = 'usbbridge-' . $role;
    file_put_contents($dir . '/测试版-' . $prefix . 'Setup-CS0.1.0.exe', 'fixture');
    $svc->save(0, ['app_key' => $key, 'name' => 'USB锁远程 ' . $title, 'access' => 'public', 'category' => $category,
        'file_kind' => 'setup', 'file_prefix' => $prefix, 'beta_prefix' => '测试版-' . $prefix, 'is_active' => 1]);
    $entry = $byKey($svc->catalog(null))[$key];
    check($entry['stable'] === null && $entry['beta']['version'] === 'CS0.1.0', 'USB beta catalog channel');
    check($entry['category'] === $category && $entry['sso'] === false && $entry['blocked'] === '', 'USB app category/auth');
    check(basename($svc->packageFor($key, 'beta', null)) === '测试版-' . $prefix . 'Setup-CS0.1.0.exe', 'USB beta download');
}

// 个人中心：储存端、网络锁租期按账号显示；出口流量表不存在时略过，不影响别的
$db->pdo->exec("CREATE TABLE lock_leases(user_id INT PRIMARY KEY, expires_at TEXT, device_name TEXT)");
$db->execute("INSERT INTO lock_leases VALUES (2, ?, 'PC-9')", [date('Y-m-d H:i:s', time() + 3600)]);
$p = $svc->profile($user + ['balance' => '12.5']);
$sv = []; foreach ($p['services'] as $x) { $sv[$x['key']] = $x; }
check($p['user']['balance'] === '12.50' && $sv['storaged']['ok'] && $sv['storaged']['status'] === '使用中', 'profile storaged');
check($sv['lock']['ok'] && $sv['lock']['status'] === '使用中（PC-9）' && !isset($sv['exit']), 'profile lock');
$p = $svc->profile(['id' => 9, 'role' => 'user', 'username' => 'n', 'email' => 'n@x']);
check($p['services'][0]['status'] === '未购买' && count($p['services']) === 1, 'profile empty');
check($svc->profile($admin)['services'][0]['status'] === '管理员不限', 'profile admin');

// 设备清单仅当前账号，撤销路由器不可见，登记信息不冒充在线心跳。
$db->pdo->exec('CREATE TABLE router_devices(id INT, user_id INT, name TEXT, address TEXT, status_json TEXT, last_seen_at TEXT, revoked_at TEXT); CREATE TABLE print_printers(id TEXT, owner_id INT, printer_name TEXT, active INT)');
$db->execute('INSERT INTO router_devices VALUES (1,2,?,?,?, ?,NULL)', ['办公室路由器','1234567890',json_encode(['model'=>'QWRT','networks'=>[['ip'=>'192.168.43.13/24']]]),date('Y-m-d H:i:s')]);
$db->execute('INSERT INTO router_devices VALUES (2,9,?,?,?, ?,NULL)', ['其他账号路由器','9999999999','{}',date('Y-m-d H:i:s')]);
$db->execute('INSERT INTO router_devices VALUES (3,2,?,?,?, ?,?)', ['已撤销路由器','aaaaaaaaaa','{}',date('Y-m-d H:i:s'),date('Y-m-d H:i:s')]);
$db->execute("INSERT INTO print_printers VALUES ('p1',2,'办公室打印机',1),('p2',9,'其他账号打印机',1)");
$db->execute("UPDATE storaged_licenses SET install_id='bound-device',machine_name='文件专机' WHERE user_id=2");
$devices=$svc->devices($user);$keys=array_column($devices['items'],'key');
check(in_array('storage',$keys,true)&&in_array('router-1',$keys,true)&&in_array('printer-p1',$keys,true),'owned devices included');
check(!in_array('router-2',$keys,true)&&!in_array('router-3',$keys,true)&&!in_array('printer-p2',$keys,true),'cross-account or revoked devices hidden');
$map=array_column($devices['items'],null,'key');check($map['router-1']['online']===true&&$map['router-1']['ips']===['192.168.43.13/24'],'router heartbeat and IP');
check($map['printer-p1']['disabled']===false&&$map['printer-p1']['online']===null&&$map['printer-p1']['status']==='已登记'&&$map['storage']['online']===null,'registration is not online status');

// Only authenticated ACL sync is a storage-service heartbeat; binding and license renewal are not.
$db->pdo->exec('ALTER TABLE storaged_licenses ADD COLUMN acl_synced_at TEXT');
$db->execute('UPDATE storaged_licenses SET last_sync_at = ? WHERE user_id=2', [date('Y-m-d H:i:s')]);
$storage = array_column($svc->devices($user)['items'], null, 'key')['storage'];
check($storage['online'] === null && $storage['status'] === '已绑定' && $storage['last_seen_at'] === null, 'license renewal is not a service heartbeat');
$fresh = date('Y-m-d H:i:s');
$db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE user_id=2', [$fresh]);
$storage = array_column($svc->devices($user)['items'], null, 'key')['storage'];
check($storage['online'] === true && $storage['status'] === '在线' && $storage['last_seen_at'] === $fresh, 'fresh authenticated storage heartbeat is online');
check($storage['ips'] === [], 'storage virtual IP is not invented from another account device or request source');
$db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE user_id=2', [date('Y-m-d H:i:s', time()-181)]);
$storage = array_column($svc->devices($user)['items'], null, 'key')['storage'];
check($storage['online'] === false && $storage['status'] === '离线', 'stale storage heartbeat becomes offline');
foreach (['invalid date', date('Y-m-d H:i:s', time()+86400)] as $invalid) {
    $db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE user_id=2', [$invalid]);
    $storage = array_column($svc->devices($user)['items'], null, 'key')['storage'];
    check($storage['online'] === null && $storage['status'] === '已绑定' && $storage['last_seen_at'] === null, 'invalid or future heartbeat is unknown');
}

// A compatible box displays only current IPs from the authenticated storage installation.
$db->pdo->exec('ALTER TABLE storaged_licenses ADD COLUMN host_network_json TEXT');
$snapshot=json_encode(['install_id'=>'bound-device','ips'=>['192.168.42.41'],'reported_at'=>date('Y-m-d H:i:s')]);
$db->execute('UPDATE storaged_licenses SET acl_synced_at=?,host_network_json=? WHERE user_id=2',[date('Y-m-d H:i:s'),$snapshot]);
$storage=array_column($svc->devices($user)['items'],null,'key')['storage'];
check($storage['online']===true&&$storage['ips']===['192.168.42.41'],'box receives online state and current storage virtual IP');
$db->execute("INSERT INTO storaged_licenses(user_id,install_id,machine_name,acl_synced_at,host_network_json) VALUES (9,'other-host','其他专机',?,?)",[date('Y-m-d H:i:s'),json_encode(['install_id'=>'other-host','ips'=>['10.1.0.99'],'reported_at'=>date('Y-m-d H:i:s')])]);
$storage=array_column($svc->devices($user)['items'],null,'key')['storage'];
check($storage['ips']===['192.168.42.41'],'other account IP is not exposed');
$db->execute('UPDATE storaged_licenses SET acl_synced_at=? WHERE user_id=2',[date('Y-m-d H:i:s',time()-181)]);
$storage=array_column($svc->devices($user)['items'],null,'key')['storage'];
check($storage['online']===false&&$storage['ips']===[],'offline host does not claim a current virtual IP');

array_map('unlink', glob("$dir/*")); rmdir($dir);
echo "box_app_service_test OK\n";
