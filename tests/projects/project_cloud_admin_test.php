<?php
// 后台「云端文件」：管理员按客户的目录结构浏览——目录统计表 pm_cloud_dir_stats、目录树、列表、搜索、打包下载，以及对账和孤儿清理。
// SQLite 内存库 + 内存假 COS，不碰真实数据库和存储桶。
// 跑法：php -n -d extension=zip tests/projects/project_cloud_admin_test.php
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
define('CONFIG_DIR', sys_get_temp_dir() . '/pmcloud-admin-test-' . bin2hex(random_bytes(4)));
mkdir(CONFIG_DIR);
register_shutdown_function(function () { @unlink(CONFIG_DIR . '/project-cloud-key.php'); @rmdir(CONFIG_DIR); });
require APP_DIR . '/modules/projects/services/ProjectCloudService.php';
use App\Services\ProjectCloudService;
use App\Services\CosClient;
use App\Helpers\DesktopApiException;
(new ReflectionProperty(App\Helpers\Schema::class, 'ensured'))->setValue(null, true);
(new ReflectionProperty(ProjectCloudService::class, 'ensured'))->setValue(null, true);
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
(new ReflectionProperty(App\Services\MembershipService::class, 'ensured'))->setValue(null, true);
require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
(new ReflectionProperty(App\Services\ProjectCloudPlans::class, 'ensured'))->setValue(null, true);
require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
(new ReflectionProperty(App\Services\ProjectCloudTraffic::class, 'ensured'))->setValue(null, true);

class AdminTestDb {
    public $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->sqliteCreateFunction('FIND_IN_SET', fn($needle, $list) => in_array((string) $needle, explode(',', (string) $list), true) ? 1 : 0);
        $this->pdo->exec("CREATE TABLE settings(`key` TEXT PRIMARY KEY, `value` TEXT);
          CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, email TEXT, role TEXT DEFAULT 'user', balance REAL DEFAULT 0);
          CREATE TABLE transactions(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, amount REAL, description TEXT, created_at TEXT);
          CREATE TABLE membership_tiers(tier TEXT PRIMARY KEY, name TEXT, cloud_gb INT DEFAULT 0, cloud_up_gb INT DEFAULT 0, cloud_down_gb INT DEFAULT 0);
          CREATE TABLE memberships(user_id INTEGER PRIMARY KEY, tier TEXT, started_at TEXT, expires_at TEXT);
          CREATE TABLE notifications(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, type TEXT, message TEXT, is_read INT DEFAULT 0);
          CREATE TABLE pm_cloud_subs(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, user_id INT, plan TEXT, gb INT, price REAL, auto_renew INT DEFAULT 0, next_plan TEXT, status TEXT DEFAULT 'active', period_start TEXT, period_end TEXT, grace_until TEXT, reminded_for TEXT, note TEXT DEFAULT '', created_at TEXT, updated_at TEXT);
          CREATE TABLE pm_cloud_traffic_subs(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, user_id INT, plan TEXT, up_gb INT, down_gb INT, price REAL, month TEXT, auto_renew INT DEFAULT 0, renewed INT DEFAULT 0, note TEXT DEFAULT '', created_at TEXT);
          CREATE TABLE pm_cloud_speedtests(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, device_id TEXT, object_key TEXT, deleted INT DEFAULT 0, created_at TEXT);
          CREATE TABLE pm_cloud_accounts(license_id INTEGER PRIMARY KEY, member_seen_at TEXT, unlock_until TEXT, purged_at TEXT);
          CREATE TABLE storaged_licenses(id INTEGER PRIMARY KEY, user_id INT, status TEXT, expires_at TEXT, install_id TEXT, machine_name TEXT, acl_synced_at TEXT, refresh_token_hash TEXT, refresh_revoked_at TEXT, storage_version TEXT DEFAULT '', acl_deputy_ids TEXT DEFAULT '');
          CREATE TABLE storaged_acl_shares(id INTEGER PRIMARY KEY, license_id INT, share_id TEXT, name TEXT, kind TEXT, sort INT, detail_json TEXT);
          CREATE TABLE storaged_acl_devices(id INTEGER PRIMARY KEY, license_id INT, device_id TEXT, account_id INT, account_name TEXT, status TEXT, perms_json TEXT);
          CREATE TABLE storaged_acl_commands(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, device_id TEXT, action TEXT, payload_json TEXT, status TEXT DEFAULT 'pending');
          CREATE TABLE pm_cloud_mirror_policy(license_id INT NOT NULL, kind TEXT NOT NULL, scope_id TEXT NOT NULL, PRIMARY KEY(license_id,kind,scope_id));
          CREATE TABLE pm_cloud_projects(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, share_id TEXT, project_id TEXT, name TEXT, categories_json TEXT, retain INT DEFAULT 0, pending INT DEFAULT 0, type TEXT DEFAULT '', created_by TEXT DEFAULT '', created_device TEXT DEFAULT '', updated_at TEXT, UNIQUE(license_id, project_id));
          CREATE TABLE pm_cloud_files(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, op_id TEXT, role TEXT, state TEXT DEFAULT 'uploading', share_id TEXT, project_id TEXT, category TEXT, rel_dir TEXT DEFAULT '', name TEXT, size INT, sha256 TEXT, object_key TEXT, part_size INT, cos_upload_id TEXT DEFAULT '', device_id TEXT DEFAULT '', user_id INT DEFAULT 0, account_name TEXT DEFAULT '', landed_name TEXT DEFAULT '', note TEXT DEFAULT '', metered INT DEFAULT 0, created_at TEXT DEFAULT CURRENT_TIMESTAMP, ready_at TEXT, landed_at TEXT, deleted_at TEXT, UNIQUE(license_id, op_id));
          CREATE TABLE pm_scan_shares(license_id INT, share_id TEXT, source_identity TEXT DEFAULT '', active TEXT DEFAULT '', draft TEXT DEFAULT '', previous_snapshot TEXT DEFAULT NULL, draft_has_files INTEGER DEFAULT NULL, gc_pending INTEGER NOT NULL DEFAULT 0, gc_file_cursor INTEGER NOT NULL DEFAULT 0, expected_files INT DEFAULT 0, touched_at TEXT, PRIMARY KEY(license_id, share_id));
          CREATE TABLE pm_scan_entries(license_id INT, share_id TEXT, snapshot TEXT, path_hash TEXT, parent_hash TEXT, path TEXT, name TEXT, is_dir INT, file_id INT DEFAULT 0, mtime INT DEFAULT 0, PRIMARY KEY(license_id, share_id, snapshot, path_hash));
          CREATE TABLE pm_cloud_dir_stats(license_id INT NOT NULL, share_id TEXT NOT NULL, rev TEXT NOT NULL DEFAULT '', node_hash TEXT NOT NULL, parent_hash TEXT NOT NULL, label TEXT NOT NULL, path TEXT NOT NULL DEFAULT '', kind INT NOT NULL DEFAULT 0, depth INT NOT NULL DEFAULT 0, project_id TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT '', files INT NOT NULL DEFAULT 0, dirs INT NOT NULL DEFAULT 0, bytes INT NOT NULL DEFAULT 0, newest INT NOT NULL DEFAULT 0, computed_at TEXT NOT NULL, PRIMARY KEY(license_id, share_id, rev, node_hash));");
    }
    private function q($sql, $p = []) {
        $sql = str_replace('INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = ?', 'INSERT OR REPLACE INTO settings(`key`,`value`) VALUES (?, ?) --', $sql);
        if (strpos($sql, '--') !== false) { $p = array_slice($p, 0, 2); }
        $sql = str_replace(' FOR UPDATE', '', $sql);
        $s = $this->pdo->prepare($sql); $s->execute($p); return $s;
    }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function beginTransaction() { $this->pdo->beginTransaction(); }
    public function commit() { $this->pdo->commit(); }
    public function rollBack() { $this->pdo->rollBack(); }
}

/** 内存假 COS：$content 给打包下载取内容，$objects 是桶里列得出来的对象（按键排序、按 marker 翻页）。 */
class AdminFakeCos extends CosClient {
    public $content = [];
    public $objects = [];
    public $pageSize = 7;        // 每页只给几个，逼出翻页
    public $alwaysMore = false;  // 模拟怎么列都列不完
    public $failKeys = [];       // 删除会失败的对象
    public function __construct() { parent::__construct('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret'); }
    public function put($key, $data, $time = 1600000000) { $this->objects[$key] = ['size' => strlen($data), 'time' => $time]; $this->content[$key] = $data; }
    public function listObjects($prefix, $marker = '', $max = 1000) {
        $keys = array_keys($this->objects); sort($keys, SORT_STRING);
        $out = []; $last = (string) $marker;
        foreach ($keys as $k) {
            if (strpos($k, $prefix) !== 0 || $k <= $marker) { continue; }
            $out[] = ['key' => $k, 'size' => $this->objects[$k]['size'], 'time' => $this->objects[$k]['time']];
            $last = $k;
            if (count($out) >= min($max, $this->pageSize)) { break; }
        }
        $more = $this->alwaysMore;
        if (!$more) { foreach ($keys as $k) { if (strpos($k, $prefix) === 0 && $k > $last) { $more = true; break; } } }
        return ['objects' => $out, 'more' => $more, 'marker' => $last];
    }
    public function delete($key) {
        if (in_array($key, $this->failKeys, true)) { throw new RuntimeException('COS 删除失败（HTTP 403）'); }
        if (!isset($this->objects[$key])) { parent::delete($key); }
        unset($this->objects[$key], $this->content[$key]);
    }
    public function fetch(array $jobs, $parallel = 8) {
        $out = [];
        foreach ($jobs as $i => $j) {
            if (!array_key_exists($j['key'], $this->content)) { throw new RuntimeException('读取 COS 失败（HTTP 404）'); }
            $data = $this->content[$j['key']];
            if (strlen($data) !== (int) $j['size'] || !hash_equals((string) $j['sha256'], hash('sha256', $data))) { throw new RuntimeException('内容和记录不一致：' . $j['key']); }
            $out[$i] = ['data' => $data, 'bytes' => strlen($data)];
        }
        return $out;
    }
}

function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function fault($fn, $code) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->errorCode === $code, "want $code got {$e->errorCode}: {$e->getMessage()}"); return $e; }
    throw new RuntimeException("want fault $code");
}
function ids(array $rows, $key = 'id') { return array_values(array_map(fn($r) => (string) $r[$key], $rows)); }
function kids(array $children) { return array_values(array_map(fn($c) => $c['label'] . ':' . $c['files'] . ':' . $c['bytes'] . ':' . $c['dirs'] . ':' . $c['newest'], $children)); }

if (!class_exists('ZipArchive')) { throw new RuntimeException('这个测试要 zip 扩展：php -n -d extension=zip tests/projects/project_cloud_admin_test.php'); }
$zipTmp = sys_get_temp_dir() . '/pmcloud-zip-test-' . bin2hex(random_bytes(4));
$recTmp = sys_get_temp_dir() . '/pmcloud-rec-test-' . bin2hex(random_bytes(4));
mkdir($zipTmp, 0700); mkdir($recTmp, 0700);
register_shutdown_function(function () use ($zipTmp, $recTmp) {
    foreach ([$zipTmp, $recTmp] as $d) { foreach (is_dir($d) ? array_diff(scandir($d), ['.', '..']) : [] as $f) { @unlink($d . '/' . $f); } @rmdir($d); }
});

$db = new AdminTestDb();
$db->execute("INSERT INTO users(id, username, email) VALUES (7, 'boss', 'b@example.test')");
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, expires_at, install_id, machine_name, acl_synced_at, storage_version) VALUES (1, 7, 'active', '2099-01-01 00:00:00', '0123456789abcdef0123456789abcdef', '专机', ?, 'CS2.9.0')", [date('Y-m-d H:i:s', time() - 10)]);
$db->execute("INSERT INTO storaged_acl_shares(license_id, share_id, name, kind, sort) VALUES
  (1, 'sh1', '一号楼', 'project', 0), (1, 'sh2', '二号楼', 'project', 1),
  (1, 'sc1', '合同扫描', 'scan', 2), (1, 'sc2', '没开云端', 'scan', 3), (1, 'sc3', '等待同步', 'scan', 4), (1, 'sc4', '首次同步中', 'scan', 5), (1, 'sc5', '分页', 'scan', 6)");
$db->execute("INSERT INTO pm_cloud_projects(license_id, share_id, project_id, name, categories_json) VALUES (1, 'sh1', 'p1', '一号楼', ?), (1, 'sh1', 'p2', '', ?)", [json_encode(['图纸', '合同', '照片']), json_encode([])]);

$hash = fn($p) => hash('sha256', mb_strtolower($p, 'UTF-8'));
$seq = 0;
$keyOf = function () use (&$seq) { $seq++; return 'pm/1/202612/' . str_pad(dechex($seq), 32, '0', STR_PAD_LEFT) . '-abcdef01'; };   // 真实的文件键的形状
$addFile = function (array $f) use ($db, $keyOf) {
    $key = $f['key'] ?? $keyOf();
    $db->execute('INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, rel_dir, name, size, sha256, object_key, account_name, ready_at, deleted_at) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)',
        [bin2hex(random_bytes(16)), $f['role'], $f['state'] ?? 'ready', $f['share'], $f['project'] ?? '', $f['category'] ?? '', $f['rel'] ?? '', $f['name'], $f['size'], hash('sha256', $f['name']), $key,
         $f['by'] ?? '', $f['ready_at'] ?? '2020-01-01 00:00:00', $f['deleted_at'] ?? null]);
    return ['id' => (int) $db->pdo->lastInsertId(), 'key' => $key];
};
$dir = function ($share, $rev, $path) use ($db, $hash) {
    $at = strrpos($path, '/');
    $db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 1, 0, 0)',
        [$share, $rev, $hash($path), $hash($at === false ? '' : substr($path, 0, $at)), $path, $at === false ? $path : substr($path, $at + 1)]);
};
$scan = function ($share, $rev, $path, $size, $mtime, $state = 'ready') use ($db, $hash, $addFile) {
    $f = $addFile(['role' => 'scan', 'share' => $share, 'project' => $rev, 'category' => 'scan', 'name' => basename($path), 'size' => $size, 'state' => $state, 'ready_at' => $state === 'uploading' ? null : '2020-01-01 00:00:00']);
    $at = strrpos($path, '/');
    $db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 0, ?, ?)',
        [$share, $rev, $hash($path), $hash($at === false ? '' : substr($path, 0, $at)), $path, $at === false ? $path : substr($path, $at + 1), $f['id'], $mtime]);
    return $f;
};

// 扫描共享 sc1（已发布 rev1）：
//   readme.txt（直接放在根目录）  docs/{a.pdf, b.docx（还没传完）, sub/c.jpg, empty/（空文件夹）}  档案/合同/d.txt
$db->execute("INSERT INTO pm_scan_shares(license_id, share_id, active, touched_at) VALUES (1, 'sc1', 'rev1', NOW()), (1, 'sc3', '', NOW()), (1, 'sc4', '', NOW()), (1, 'sc5', 'rev5', NOW())");
$db->execute("UPDATE pm_scan_shares SET draft = 'rev9', expected_files = 4 WHERE share_id = 'sc4'");
$db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 1, 0, 0)', ['sc1', 'rev1', $hash(''), $hash(''), '', '']);   // 根目录自己也有一条记录，不能当成文件夹
foreach (['docs', 'docs/sub', 'docs/empty', '档案', '档案/合同'] as $p) { $dir('sc1', 'rev1', $p); }
$readme = $scan('sc1', 'rev1', 'readme.txt', 10, 1000);
$a = $scan('sc1', 'rev1', 'docs/a.pdf', 20, 2000);
$b = $scan('sc1', 'rev1', 'docs/b.docx', 99, 2500, 'uploading');
$c = $scan('sc1', 'rev1', 'docs/sub/c.jpg', 30, 1500);
$d = $scan('sc1', 'rev1', '档案/合同/d.txt', 40, 3000);
// sc4 首次同步中（草稿 rev9，报了 4 个文件，到了 1 个）
$dir('sc4', 'rev9', '合同');
$scan('sc4', 'rev9', '合同/e.txt', 5, 100);
// sc5：一个文件夹里 205 个文件，试分页
$dir('sc5', 'rev5', 'many');
for ($i = 0; $i < 205; $i++) { $scan('sc5', 'rev5', 'many/f' . str_pad((string) $i, 3, '0', STR_PAD_LEFT) . '.txt', 1, 0); }
// 项目共享 sh1：p1（三个分类，「照片」里没有文件）、p2（没有名字、没有分类，文件都在「未分类」）；sh2 没有项目
$dwg = $addFile(['role' => 'mirror', 'share' => 'sh1', 'project' => 'p1', 'category' => '图纸', 'name' => 'a.dwg', 'size' => 10, 'ready_at' => '2026-01-01 00:00:00']);
$pdf = $addFile(['role' => 'staged', 'share' => 'sh1', 'project' => 'p1', 'category' => '图纸', 'rel' => '子目录', 'name' => 'b.pdf', 'size' => 20, 'by' => '小李', 'ready_at' => '2026-06-01 00:00:00']);
$addFile(['role' => 'mirror', 'share' => 'sh1', 'project' => 'p1', 'category' => '合同', 'name' => 'c.txt', 'size' => 5, 'ready_at' => '2026-03-01 00:00:00']);
$addFile(['role' => 'mirror', 'share' => 'sh1', 'project' => 'p2', 'category' => '', 'name' => 'd.txt', 'size' => 7, 'ready_at' => '2026-02-01 00:00:00']);
$addFile(['role' => 'mirror', 'share' => 'sh1', 'project' => 'p2', 'category' => '', 'name' => 'stale.txt', 'size' => 999, 'state' => 'deleting', 'ready_at' => null]);   // 等待删除的不计

$svc = new ProjectCloudService($db);
$config = ['bucket' => 'test-1250000000', 'region' => 'ap-guangzhou', 'secret_id' => ('AKID' . str_repeat('T', 16)), 'secret_key' => str_repeat('test', 8), 'quota_gb' => 1, 'enabled' => 1, 'allow_users' => 'boss'];
$svc->saveConfig($config);
$cos = new AdminFakeCos();
$wire = function () use ($svc, $cos) { (new ReflectionProperty(ProjectCloudService::class, 'cos'))->setValue($svc, $cos); };   // saveConfig 会把 COS 客户端清掉，每次保存后重新换成假的
$wire();
(new ReflectionProperty(ProjectCloudService::class, 'zipDir'))->setValue(null, $zipTmp);
(new ReflectionProperty(ProjectCloudService::class, 'reconcileDir'))->setValue(null, $recTmp);
$boss = $db->fetchOne('SELECT * FROM users WHERE id = 7');
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
$actx = $svc->adminContext(1);
$T = fn(array $q) => $svc->adminTree($actx, $q);
$L = fn(array $q) => $svc->adminList($actx, $q);
$S = fn() => array_column($svc->adminSummary($actx)['shares'], null, 'id');

// ---- 管理员身份：这台储存端的共享全部可下载，只读
check($actx['role'] === 'admin' && $actx['admin'] === true && $actx['web'] === true && $actx['device'] === null && (int) $actx['license']['id'] === 1 && $actx['user']['username'] === 'boss', '管理员身份');
$perms = array_keys($actx['perms']); sort($perms);
check($perms === ['sc1', 'sc2', 'sc3', 'sc4', 'sc5', 'sh1', 'sh2'] && $actx['perms']['sc1'] === ['download' => true], '全部共享都有下载权限，且只有 download：' . json_encode($actx['perms']));
fault(fn() => $svc->adminContext(99), 'NOT_FOUND');
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, install_id) VALUES (2, 7, 'active', '')");
fault(fn() => $svc->adminContext(2), 'NOT_FOUND');
check((int) $svc->adminContext('1')['license']['id'] === 1, '编号按整数取');

// ---- 云端关掉（会员过期的锁定同理）：普通身份被拦，管理员照常能看
$svc->saveConfig(['enabled' => 0] + $config);
$bossCtx = ['license' => $lic, 'user' => $boss, 'device' => null, 'role' => 'owner', 'web' => true, 'perms' => ['sc1' => ['download' => true], 'sh1' => ['download' => true]]];
fault(fn() => $svc->webList($bossCtx, ['kind' => 'scan', 'share_id' => 'sc1', 'path' => '']), 'CLOUD_LOCKED');
fault(fn() => $svc->webFileRow($bossCtx, 'scan', $d['id']), 'CLOUD_LOCKED');
fault(fn() => $svc->webFileRow($bossCtx, 'project', $dwg['id']), 'CLOUD_LOCKED');
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => '档案/合同', 'snapshot' => 'rev1']), 'CLOUD_LOCKED');
fault(fn() => $svc->zipDownloadPath($bossCtx, 'sc1', str_repeat('a', 32)), 'CLOUD_LOCKED');
check(kids($L(['kind' => 'scan', 'share_id' => 'sc1'])['children']) === ['docs:2:50:2:2000', '档案:1:40:1:3000'], '管理员照常列目录');
check($svc->webFileRow($actx, 'scan', $d['id'])['name'] === 'd.txt' && $svc->webFileRow($actx, 'project', $dwg['id'])['name'] === 'a.dwg', '管理员照常取文件行');
$locked = $svc->adminSummary($actx);
check($locked['license']['mode'] === 'none' && $locked['license']['download'] === false && $locked['license']['quota'] === 0, '概要照常出，标注没开通：' . json_encode($locked['license'], JSON_UNESCAPED_UNICODE));
$svc->saveConfig($config);
$wire();

// ---- 概要
$s = $svc->adminSummary($actx);
check($s['license'] === ['id' => 1, 'machine_name' => '专机', 'username' => 'boss', 'online' => true, 'storage_seen_at' => $lic['acl_synced_at'], 'storage_version' => 'CS2.9.0',
    'used' => 1450, 'quota' => 1073741824, 'mode' => 'test', 'download' => true, 'notice' => ''] + $s['license'], '储存端概要：' . json_encode($s['license'], JSON_UNESCAPED_UNICODE));
$by = array_column($s['shares'], null, 'id');
check(ids($s['shares']) === ['sh1', 'sh2', 'sc1', 'sc2', 'sc3', 'sc4', 'sc5'], '共享按排序号排：' . implode(' ', ids($s['shares'])));
check($by['sh1']['kind'] === 'project' && $by['sh1']['name'] === '一号楼' && $by['sh1']['projects'] === 2 && $by['sh1']['retain'] === 0 && $by['sh1']['files'] === 4 && $by['sh1']['bytes'] === 42 && $by['sh1']['dirs'] === 2
    && $by['sh1']['stats_at'] !== '' && $by['sh1']['newest'] === strtotime('2026-06-01 00:00:00'), '项目共享：文件数、合计大小、项目数、统计时间：' . json_encode($by['sh1'], JSON_UNESCAPED_UNICODE));
check($by['sh2']['projects'] === 0 && $by['sh2']['files'] === 0 && $by['sh2']['bytes'] === 0 && $by['sh2']['stats_at'] !== '', '没有项目的共享也统计');
check($by['sc1']['kind'] === 'scan' && $by['sc1']['state'] === 'active' && $by['sc1']['files'] === 4 && $by['sc1']['dirs'] === 2 && $by['sc1']['bytes'] === 100 && $by['sc1']['newest'] === 3000 && $by['sc1']['stats_at'] !== '', '扫描共享的合计：' . json_encode($by['sc1'], JSON_UNESCAPED_UNICODE));
check($by['sc2']['state'] === 'off' && $by['sc2']['stats_at'] === '' && $by['sc2']['files'] === 0, '没开云端的共享：状态 off，不统计');
check($by['sc3']['state'] === 'waiting' && $by['sc3']['stats_at'] === '', '等待同步：不统计');
check($by['sc4']['state'] === 'syncing' && $by['sc4']['files_done'] === 1 && $by['sc4']['expected_files'] === 4 && $by['sc4']['files'] === 1 && $by['sc4']['bytes'] === 5 && $by['sc4']['stats_at'] !== '', '首次同步中：进度和已同步部分的合计：' . json_encode($by['sc4'], JSON_UNESCAPED_UNICODE));

// ---- 目录树：每一层的合计（含子文件夹）、直下的子目录数、最新修改时间
$t = $T(['kind' => 'scan', 'share_id' => 'sc1']);
check($t['node']['label'] === '合同扫描' && $t['node']['level'] === 3 && $t['node']['path'] === '' && $t['node']['files'] === 4 && $t['node']['bytes'] === 100 && $t['node']['dirs'] === 2 && $t['node']['newest'] === 3000
    && $t['node']['computed_at'] === $by['sc1']['stats_at'], '根节点：' . json_encode($t['node'], JSON_UNESCAPED_UNICODE));
check(kids($t['children']) === ['docs:2:50:2:2000', '档案:1:40:1:3000'] && $t['children'][0]['type'] === 'dir' && $t['children'][0]['path'] === 'docs' && $t['children'][0]['path'] === 'docs', '根下的一层：' . json_encode($t['children'], JSON_UNESCAPED_UNICODE));
$t = $T(['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'docs']);
check($t['node']['path'] === 'docs' && $t['node']['files'] === 2 && $t['node']['bytes'] === 50 && $t['node']['newest'] === 2000, 'docs 的合计含子文件夹：' . json_encode($t['node'], JSON_UNESCAPED_UNICODE));
check(kids($t['children']) === ['empty:0:0:0:0', 'sub:1:30:0:1500'], '空文件夹也列出来：' . json_encode($t['children'], JSON_UNESCAPED_UNICODE));
$t = $T(['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'docs/empty']);
check($t['children'] === [] && $t['node']['files'] === 0 && $t['node']['dirs'] === 0, '空文件夹没有下一层');
$t = $T(['kind' => 'scan', 'share_id' => 'sc1', 'path' => '档案/合同']);
check($t['children'] === [] && $t['node']['label'] === '合同' && $t['node']['files'] === 1 && $t['node']['bytes'] === 40 && $t['node']['newest'] === 3000, '末端文件夹');
check(count($db->fetchAll("SELECT node_hash FROM pm_cloud_dir_stats WHERE share_id = 'sc1'")) === 6, 'sc1 一共 6 个节点：根、docs、sub、empty、档案、合同');
fault(fn() => $T(['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'nope']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'scan', 'share_id' => 'sc1', 'path' => '../x']), 'INVALID_INPUT');
fault(fn() => $T(['kind' => 'scan', 'share_id' => 'sc2']), 'SCAN_OFF');
fault(fn() => $T(['kind' => 'scan', 'share_id' => 'sc3']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'scan', 'share_id' => 'sh1']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'project', 'share_id' => 'sc1']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'box', 'share_id' => 'sh1']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'scan', 'share_id' => '']), 'NOT_FOUND');

// ---- 列表：直下的文件（还没传完的标出来）、分页、搜索
$l = $L(['kind' => 'scan', 'share_id' => 'sc1']);
check(ids($l['files']) === [(string) $readme['id']] && $l['files'][0] === ['id' => $readme['id'], 'name' => 'readme.txt', 'size' => 10, 'time' => 1000, 'path' => '', 'ready' => true] && $l['has_more'] === false && $l['offset'] === 0 && $l['query'] === '', '根下的文件：' . json_encode($l['files'], JSON_UNESCAPED_UNICODE));
check(kids($l['children']) === ['docs:2:50:2:2000', '档案:1:40:1:3000'] && !isset($l['syncing']), '列表同时带下一层文件夹');
$l = $L(['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'docs']);
check(ids($l['files']) === [(string) $a['id'], (string) $b['id']] && $l['files'][1]['ready'] === false && $l['files'][1]['size'] === 99, '按名字排，还没传完的标出来：' . json_encode($l['files'], JSON_UNESCAPED_UNICODE));
$l = $L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many']);
check(count($l['files']) === 200 && $l['has_more'] === true && $l['files'][0]['name'] === 'f000.txt' && $l['files'][199]['name'] === 'f199.txt', '每页 200 个，还有下一页');
$l = $L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'offset' => 200]);
check(count($l['files']) === 5 && $l['has_more'] === false && $l['files'][4]['name'] === 'f204.txt' && $l['offset'] === 200, '第二页');
check(kids($L(['kind' => 'scan', 'share_id' => 'sc5'])['children']) === ['many:205:205:0:0'], '大文件夹的合计');
$l = $L(['kind' => 'scan', 'share_id' => 'sc4', 'path' => '合同']);
check($l['syncing'] === true && $l['files_done'] === 1 && $l['files_total'] === 4 && ids($l['files'], 'name') === ['e.txt'], '首次同步中的共享带进度');
// 搜索：这个文件夹（含下级）里文件名匹配的文件，带所在目录
$l = $L(['kind' => 'scan', 'share_id' => 'sc1', 'query' => 'c.jpg']);
check(count($l['files']) === 1 && $l['files'][0]['id'] === $c['id'] && $l['files'][0]['path'] === 'docs/sub' && $l['query'] === 'c.jpg', '搜索下级的文件，带目录：' . json_encode($l['files'], JSON_UNESCAPED_UNICODE));
check(ids($L(['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'docs', 'query' => 'jpg'])['files']) === [(string) $c['id']], '在 docs 里搜得到 sub 里的');
check($L(['kind' => 'scan', 'share_id' => 'sc1', 'path' => '档案', 'query' => 'jpg'])['files'] === [], '别的文件夹里搜不到');
check(ids($L(['kind' => 'scan', 'share_id' => 'sc1', 'query' => 'TXT'])['files'], 'name') === ['d.txt', 'readme.txt'], '不分大小写');
check($L(['kind' => 'scan', 'share_id' => 'sc1', 'query' => '%'])['files'] === [] && $L(['kind' => 'scan', 'share_id' => 'sc1', 'query' => '_'])['files'] === [], '通配符当普通字符');
check(count($L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'query' => 'f20'])['files']) === 5 && $L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'query' => 'f20', 'offset' => 200])['files'] === []
    && count($L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'query' => 'f'])['files']) === 200 && $L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'query' => 'f'])['has_more'] === true
    && count($L(['kind' => 'scan', 'share_id' => 'sc5', 'path' => 'many', 'query' => 'f', 'offset' => 200])['files']) === 5, '搜索结果也分页');
fault(fn() => $L(['kind' => 'scan', 'share_id' => 'sc1', 'query' => str_repeat('x', 256)]), 'INVALID_INPUT');

// ---- 统计：10 分钟内不重算，过期或手动刷新才重算；换了版本，旧版本的行删掉
$mark = date('Y-m-d H:i:s');
$db->execute("UPDATE pm_cloud_dir_stats SET computed_at = ? WHERE share_id = 'sc1'", [$mark]);
check($T(['kind' => 'scan', 'share_id' => 'sc1'])['node']['computed_at'] === $mark, '刚算过的不重算');
$db->execute("UPDATE pm_cloud_dir_stats SET computed_at = '2020-01-01 00:00:00' WHERE share_id = 'sc1'");
$again = $T(['kind' => 'scan', 'share_id' => 'sc1'])['node']['computed_at'];
check($again !== '2020-01-01 00:00:00' && strtotime($again) >= strtotime($mark), '过期了自动重算');
$db->execute("UPDATE pm_cloud_dir_stats SET files = 999 WHERE share_id = 'sc1' AND depth = 0");
$r = $svc->adminRefresh($actx);
check($r['stats']['sc1'] !== '' && $T(['kind' => 'scan', 'share_id' => 'sc1'])['node']['files'] === 4, '手动刷新按现在的清单重算：' . json_encode($r));
$db->execute("UPDATE pm_cloud_dir_stats SET files = 999 WHERE share_id = 'sc1' AND depth = 0");
$scan('sc1', 'rev1', '档案/合同/e2.txt', 7, 3200);
$db->execute("UPDATE pm_cloud_dir_stats SET computed_at = '2020-01-01 00:00:00' WHERE share_id = 'sc1'");
$t = $T(['kind' => 'scan', 'share_id' => 'sc1']);
check($t['node']['files'] === 5 && $t['node']['bytes'] === 107 && $t['node']['newest'] === 3200 && kids($t['children']) === ['docs:2:50:2:2000', '档案:2:47:1:3200'], '清单变了重算后跟着变');
$db->execute("DELETE FROM pm_scan_entries WHERE file_id = " . (int) $db->fetchOne("SELECT id FROM pm_cloud_files WHERE name = 'e2.txt'")['id']);
$db->execute("DELETE FROM pm_cloud_files WHERE name = 'e2.txt'");
$svc->adminRefresh($actx);
// 发布：版本号不变，统计照用；下一轮同步换了版本：按新版本重算，旧版本的行删掉
$sc4At = $T(['kind' => 'scan', 'share_id' => 'sc4'])['node']['computed_at'];
$db->execute("UPDATE pm_scan_shares SET active = 'rev9' WHERE share_id = 'sc4'");
check($S()['sc4']['state'] === 'active' && $T(['kind' => 'scan', 'share_id' => 'sc4'])['node']['computed_at'] === $sc4At, '发布后版本号不变，统计照用');
$dir('sc4', 'rev10', '新'); $scan('sc4', 'rev10', '新/x.txt', 7, 100);
$db->execute("UPDATE pm_scan_shares SET active = '', draft = 'rev10' WHERE share_id = 'sc4'");
$overview = $svc->adminSummary($actx, false, ['cache_only' => true, 'include_usage' => false]);
$scanOverview = array_column($overview['shares'], null, 'id')['sc4'];
check($overview['license']['used'] === null && $scanOverview['state'] === 'syncing' && $scanOverview['stats_at'] === ''
    && $scanOverview['files_done'] === null && $scanOverview['snapshot'] === 'rev10'
    && (int) $db->fetchOne("SELECT COUNT(*) AS n FROM pm_cloud_dir_stats WHERE share_id = 'sc4' AND rev = 'rev10'")['n'] === 0,
    '首屏复用页面容量，列出同步中共享，不重算目录或混用旧版本统计');
$progress = array_column($svc->adminProgress($actx)['scan_progress'], null, 'id');
check($progress['sc4']['snapshot'] === 'rev10' && $progress['sc4']['state'] === 'syncing' && $progress['sc4']['files_done'] === 1
    && $progress['sc1']['state'] === 'active' && $progress['sc1']['files_done'] === null, '独立查询当前草稿进度，已发布共享不计数');
$l = $L(['kind' => 'scan', 'share_id' => 'sc4', 'path' => '新']);
$lightList = $L(['kind' => 'scan', 'share_id' => 'sc4', 'path' => '新', 'include_progress' => false]);
check($lightList['syncing'] && $lightList['files_done'] === null && $lightList['files'] === $l['files'], '后台目录可以在读取进度前显示');
fault(fn() => $L(['kind' => 'scan', 'share_id' => 'sc4', 'path' => '合同']), 'NOT_FOUND');   // 新版本里已经没有这个目录
check(kids($L(['kind' => 'scan', 'share_id' => 'sc4'])['children']) === ['新:1:7:0:100'] && ids($l['files'], 'name') === ['x.txt'] && $db->fetchOne("SELECT COUNT(*) AS n FROM pm_cloud_dir_stats WHERE share_id = 'sc4' AND rev = 'rev9'")['n'] == 0
    && (int) $db->fetchOne("SELECT COUNT(*) AS n FROM pm_cloud_dir_stats WHERE share_id = 'sc4' AND rev = 'rev10'")['n'] === 2, '换了版本：旧版本的行删掉，按新版本重算：' . json_encode($l, JSON_UNESCAPED_UNICODE));
// 关掉云端：这个共享的统计行清掉
$db->execute("DELETE FROM pm_scan_shares WHERE share_id = 'sc5'");
check($S()['sc5']['state'] === 'off' && $S()['sc5']['stats_at'] === '' && (int) $db->fetchOne("SELECT COUNT(*) AS n FROM pm_cloud_dir_stats WHERE share_id = 'sc5'")['n'] === 0, '关掉云端后统计行清掉');

// ---- 项目共享：共享 → 项目 → 分类 → 文件夹
$t = $T(['kind' => 'project', 'share_id' => 'sh1']);
check($t['node']['label'] === '一号楼' && $t['node']['level'] === 0 && $t['node']['files'] === 4 && $t['node']['bytes'] === 42 && $t['node']['dirs'] === 2 && $t['node']['project_id'] === '' && $t['node']['category'] === '', '共享节点：' . json_encode($t['node'], JSON_UNESCAPED_UNICODE));
check($t['children'] === [
    ['type' => 'project', 'label' => 'p2', 'path' => '', 'project_id' => 'p2', 'category' => '', 'files' => 1, 'dirs' => 1, 'bytes' => 7, 'newest' => strtotime('2026-02-01 00:00:00')],
    ['type' => 'project', 'label' => '一号楼', 'path' => '', 'project_id' => 'p1', 'category' => '', 'files' => 3, 'dirs' => 3, 'bytes' => 35, 'newest' => strtotime('2026-06-01 00:00:00')],
], '共享下是项目（按名字排，没有名字的显示编号；子目录数含没文件的分类）：' . json_encode($t['children'], JSON_UNESCAPED_UNICODE));
$t = $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 1, 'project_id' => 'p1']);
check(kids($t['children']) === ['合同:1:5:0:' . strtotime('2026-03-01 00:00:00'), '图纸:2:30:1:' . strtotime('2026-06-01 00:00:00'), '照片:0:0:0:0'] && $t['children'][2]['type'] === 'category', '项目下是分类，没文件的分类也列出来：' . json_encode($t['children'], JSON_UNESCAPED_UNICODE));
$t = $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 2, 'project_id' => 'p1', 'category' => '图纸']);
check($t['node']['label'] === '图纸' && $t['node']['level'] === 2 && $t['node']['files'] === 2 && $t['node']['dirs'] === 1 && $t['children'] === [['type' => 'dir', 'label' => '子目录', 'path' => '子目录', 'project_id' => 'p1', 'category' => '图纸', 'files' => 1, 'dirs' => 0, 'bytes' => 20, 'newest' => strtotime('2026-06-01 00:00:00')]], '分类下是文件夹：' . json_encode($t['children'], JSON_UNESCAPED_UNICODE));
$t = $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 3, 'project_id' => 'p1', 'category' => '图纸', 'rel' => '/子目录/']);
check($t['node']['label'] === '子目录' && $t['node']['path'] === '子目录' && $t['children'] === [], '文件夹路径前后的斜杠不影响寻址');
$t = $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 2, 'project_id' => 'p2', 'category' => '']);
check($t['node']['label'] === '（未分类）' && $t['node']['level'] === 2 && $t['node']['files'] === 1 && $t['node']['bytes'] === 7 && $t['children'] === [], '未分类要带 level 才分得清');
check($T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 1, 'project_id' => 'p2'])['node']['label'] === 'p2', 'level 1 是项目本身');
$t = $T(['kind' => 'project', 'share_id' => 'sh2']);
check($t['node']['label'] === '二号楼' && $t['node']['files'] === 0 && $t['children'] === [], '没有项目的共享只有自己');
fault(fn() => $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 1, 'project_id' => 'nope']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'project', 'share_id' => 'sh2', 'level' => 1, 'project_id' => 'p1']), 'NOT_FOUND');
fault(fn() => $T(['kind' => 'project', 'share_id' => 'sh1', 'level' => 3, 'project_id' => 'p1', 'category' => '图纸']), 'INVALID_INPUT');
// 列表：项目共享的文件只在分类和文件夹下面
$l = $L(['kind' => 'project', 'share_id' => 'sh1', 'level' => 3, 'project_id' => 'p1', 'category' => '图纸', 'rel' => '子目录']);
check($l['files'] === [['id' => $pdf['id'], 'name' => 'b.pdf', 'size' => 20, 'time' => strtotime('2026-06-01 00:00:00'), 'pending' => true, 'by' => '小李', 'ready' => true]] && $l['children'] === [] && $l['has_more'] === false, '文件夹里的文件（离线传的标出来）：' . json_encode($l['files'], JSON_UNESCAPED_UNICODE));
$l = $L(['kind' => 'project', 'share_id' => 'sh1', 'level' => 2, 'project_id' => 'p1', 'category' => '图纸']);
check(ids($l['files']) === [(string) $dwg['id']] && $l['files'][0]['pending'] === false && kids($l['children']) === ['子目录:1:20:0:' . strtotime('2026-06-01 00:00:00')], '分类直下的文件和子文件夹');
check($L(['kind' => 'project', 'share_id' => 'sh1', 'level' => 1, 'project_id' => 'p1'])['files'] === [] && $L(['kind' => 'project', 'share_id' => 'sh1'])['files'] === [], '共享和项目这两层没有文件');
check(ids($L(['kind' => 'project', 'share_id' => 'sh1', 'level' => 2, 'project_id' => 'p2', 'category' => ''])['files']) === [(string) $db->fetchOne("SELECT id FROM pm_cloud_files WHERE name = 'd.txt' AND role <> 'scan'")['id']], '未分类里的文件');

// ---- 下载、查看、打包（管理员身份；和网页端走同一套）
check(strpos($svc->browserTarget($svc->webFileRow($actx, 'scan', $c['id']), true), '/_pmcloud_inl/') === 0, '图片可以在线查看');
check(strpos($svc->browserTarget($svc->webFileRow($actx, 'scan', $d['id']), true), '/_pmcloud_cos/') === 0, '别的类型按附件下载');
fault(fn() => $svc->webFileRow($actx, 'scan', $b['id']), 'NOT_FOUND');   // 还没传完的取不了
$data = str_repeat('合同', 6) . 'abcd';   // 40 字节，和记录的大小一致
$cos->put($d['key'], $data);
$db->execute('UPDATE pm_cloud_files SET sha256 = ? WHERE id = ?', [hash('sha256', $data), $d['id']]);
$z = $svc->webFolderZip($actx, 'scan', ['share_id' => 'sc1', 'path' => '档案/合同', 'snapshot' => 'rev1']);
check($z['folder'] === '合同' && $z['count'] === 1, '管理员打包扫描共享的末端文件夹：' . json_encode($z, JSON_UNESCAPED_UNICODE));
$zip = new ZipArchive();
check($zip->open($zipTmp . '/' . $z['token'] . '.zip') === true && $zip->getFromName('合同/d.txt') === $data && $zip->numFiles === 1, '包里的内容');
$zip->close();
check($svc->zipDownloadPath($actx, 'sc1', $z['token']) === $zipTmp . '/' . $z['token'] . '.zip', '管理员领取');
fault(fn() => $svc->webFolderZip($actx, 'scan', ['share_id' => 'sc1', 'path' => 'docs', 'snapshot' => 'rev1']), 'ZIP_NOT_LEAF');
fault(fn() => $svc->webFolderZip($actx, 'scan', ['share_id' => 'sc1', 'path' => '档案/合同', 'snapshot' => 'rev0']), 'SCAN_CHANGED');
$pdfData = str_repeat('p', 20);   // 20 字节
$db->execute('UPDATE pm_cloud_files SET sha256 = ? WHERE id = ?', [hash('sha256', $pdfData), $pdf['id']]);
$cos->put($pdf['key'], $pdfData);
$z = $svc->webFolderZip($actx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '子目录']);
check($z['folder'] === '子目录' && $z['count'] === 1, '管理员打包项目共享的子目录：' . json_encode($z, JSON_UNESCAPED_UNICODE));
fault(fn() => $svc->webFolderZip($actx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '']), 'INVALID_INPUT');

// ---- 对账：桶里 pm/1/ 下的对象和数据库逐个比
$db->execute('DELETE FROM pm_cloud_files'); $db->execute('DELETE FROM pm_cloud_speedtests'); $db->execute('DELETE FROM pm_cloud_dir_stats');
$cos->objects = []; $cos->content = []; $seq = 0;
$base = ['role' => 'mirror', 'share' => 'sh1', 'project' => 'p1', 'category' => '图纸'];
$k1 = $addFile($base + ['name' => 'k1', 'size' => 11]); $cos->put($k1['key'], str_repeat('a', 11));            // 对得上
$k2 = $addFile($base + ['name' => 'k2', 'size' => 12, 'state' => 'deleting', 'ready_at' => null]); $cos->put($k2['key'], str_repeat('b', 12));   // 等待删除
$k3 = $addFile($base + ['name' => 'k3', 'size' => 13, 'state' => 'deleted', 'ready_at' => null, 'deleted_at' => '2020-01-01 00:00:00']); $cos->put($k3['key'], str_repeat('c', 13));   // 库里标记删除了，桶里还在
$k4 = $addFile($base + ['name' => 'k4', 'size' => 14, 'state' => 'uploading', 'ready_at' => null]);           // 还在传，桶里没有
$k5 = $addFile($base + ['name' => 'k5', 'size' => 15]);                                                       // 库里说有，桶里没有
$k6 = $addFile($base + ['name' => 'k6', 'size' => 16, 'ready_at' => date('Y-m-d H:i:s')]);                    // 刚传完的，对账期间还没出现，不算
$o1 = $keyOf(); $cos->put($o1, 'x');                                                                         // 孤儿：库里没有记录
$o2 = 'pm/1/202612/strange'; $cos->put($o2, 'x');                                                            // 形状不对的，只报告
$o3 = $keyOf(); $cos->put($o3, 'x', time() - 60);                                                            // 刚出现在桶里、库里还没记录：可能是记录没到
$o4 = 'pm/1/speedtest/' . bin2hex(random_bytes(8)); $cos->put($o4, 'x'); $db->execute("INSERT INTO pm_cloud_speedtests(license_id, device_id, object_key, deleted) VALUES (1, 'dev', ?, 0)", [$o4]);
$o5 = 'pm/1/speedtest/' . bin2hex(random_bytes(8)); $cos->put($o5, 'x'); $db->execute("INSERT INTO pm_cloud_speedtests(license_id, device_id, object_key, deleted) VALUES (1, 'dev', ?, 1)", [$o5]);
$o6 = 'pm/1/speedtest/' . bin2hex(random_bytes(8)); $cos->put($o6, 'x');
$o7 = 'pm/2/202612/' . str_repeat('0', 32) . '-abcdef01'; $cos->put($o7, 'x');                              // 别的储存端的，不列
check($svc->adminReconcile($actx) === null, '没对账过：打开页面不现算');
$r = $svc->adminReconcile($actx, true);
check($r['objects'] === 9 && $r['bytes'] === 42 && $r['live'] === 2 && $r['pending'] === 1 && $r['recent'] === 1 && $r['extra'] === 4 && $r['extra_bytes'] === 16 && $r['other'] === 1 && $r['missing'] === 1, '对账的计数：' . json_encode($r, JSON_UNESCAPED_UNICODE));
check($r['pages'] > 1 && $r['truncated'] === false && $r['seconds'] >= 0 && preg_match('/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/', $r['at']), '翻页列完了');
$ex = array_column($r['extra_list'], null, 'key');
check(count($ex) === 4 && $ex[$o1] === ['key' => $o1, 'size' => 1, 'time' => 1600000000, 'shape' => 'file', 'note' => '数据库里没有记录'] && $ex[$k3['key']]['note'] === '数据库里已标记删除'
    && $ex[$o5]['shape'] === 'speedtest' && $ex[$o6]['shape'] === 'speedtest' && !isset($ex[$o2], $ex[$o3], $ex[$o7]), '孤儿清单：' . json_encode($r['extra_list'], JSON_UNESCAPED_UNICODE));
check($r['other_list'] === [['key' => $o2, 'size' => 1]], '形状不对的对象只报告：' . json_encode($r['other_list'], JSON_UNESCAPED_UNICODE));
check($r['missing_list'] === [['id' => $k5['id'], 'key' => $k5['key'], 'name' => 'k5', 'size' => 15, 'role' => 'mirror', 'ready_at' => '2020-01-01 00:00:00']], '缺失清单：' . json_encode($r['missing_list'], JSON_UNESCAPED_UNICODE));
check(is_file($recTmp . '/1.json'), '结果保存下来');
$cos->put($keyOf(), 'x');
$r2 = $svc->adminReconcile($actx);
check($r2['at'] === $r['at'] && $r2['objects'] === 9, '不带 run 直接用上次的结果');
$r3 = $svc->adminReconcile($actx, true);
check($r3['at'] === $r['at'] && $r3['objects'] === 10 && $r3['extra'] === 5, '重新对账把新出现的算进去');
$new = array_values(array_diff(array_column($r3['extra_list'], 'key'), array_column($r['extra_list'], 'key')))[0];

// ---- 删孤儿：只删上次对账列出来的、库里没有引用的；删之前逐个再核一次
$before = array_keys($cos->objects);
$out = $svc->adminDeleteOrphans($actx, [$k1['key'], $k2['key'], $o2, $o7, $keyOf(), $o3]);
check($out['deleted'] === [] && count($out['refused']) === 6 && array_keys($cos->objects) === $before && !isset($out['reconcile']), '有记录的、形状不对的、别台的、没对账列出的都不删：' . json_encode($out, JSON_UNESCAPED_UNICODE));
$out = $svc->adminDeleteOrphans($actx, [$o1, $o5, $o1, $o6]);
check($out['deleted'] === [$o1, $o5, $o6] && $out['bytes'] === 3 && $out['refused'] === [] && $out['failed'] === [], '删除：' . json_encode($out, JSON_UNESCAPED_UNICODE));
check(!isset($cos->objects[$o1], $cos->objects[$o5], $cos->objects[$o6]) && isset($cos->objects[$k3['key']], $cos->objects[$new]), '桶里删掉了');
$saved = json_decode((string) file_get_contents($recTmp . '/1.json'), true);
check($saved['extra'] === 2 && count($saved['extra_list']) === 2 && $saved['extra_bytes'] === 14 && $saved['objects'] === 7 && $saved['bytes'] === 40 && $out['reconcile']['extra'] === 2, '上次的结果里去掉删掉的：' . json_encode($saved, JSON_UNESCAPED_UNICODE));
$cos->failKeys = [$k3['key']];
$out = $svc->adminDeleteOrphans($actx, [$k3['key']]);
check($out['deleted'] === [] && count($out['failed']) === 1 && $out['failed'][0]['key'] === $k3['key'] && isset($cos->objects[$k3['key']]) && !isset($out['reconcile']), '删失败的原样报出来');
$cos->failKeys = [];
$tooMany = array_merge([$new], array_map(fn() => 'pm/1/202612/' . bin2hex(random_bytes(16)) . '-abcdef01', range(1, 300)));
$out = $svc->adminDeleteOrphans($actx, $tooMany);
check(count($out['deleted']) + count($out['refused']) === 200 && $out['deleted'] === [$new] && !isset($cos->objects[$new]), '一次最多处理 ' . ProjectCloudService::ORPHAN_KEYS . ' 个');
unlink($recTmp . '/1.json');
$out = $svc->adminDeleteOrphans($actx, [$k3['key']]);
check($out['deleted'] === [] && $out['refused'] === [$k3['key']] && isset($cos->objects[$k3['key']]), '没有对账结果就都不删');
$svc->adminReconcile($actx, true);
$out = $svc->adminDeleteOrphans($actx, [$k3['key']]);
check($out['deleted'] === [$k3['key']] && !isset($cos->objects[$k3['key']]), '对账之后能删（库里已标记删除的对象也在其列）');
// 列不完：标明结果不完整
$cos->alwaysMore = true;
$r = $svc->adminReconcile($actx, true);
check($r['truncated'] === true && $r['pages'] === ProjectCloudService::RECONCILE_PAGES, '封顶 ' . ProjectCloudService::RECONCILE_PAGES . ' 页');

echo "project_cloud_admin_test: ok\n";
