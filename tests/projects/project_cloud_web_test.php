<?php
// 网页端「云端文件」：登录账号 → 储存端 → 共享下载权限（机主全量 / 成员取已批准设备并集、只收紧），以及只读的目录和下载。
// SQLite 内存库 + 内存假 COS，不碰真实数据库和存储桶。
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
define('CONFIG_DIR', sys_get_temp_dir() . '/pmcloud-web-test-' . bin2hex(random_bytes(4)));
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

class WebTestDb {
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
          CREATE TABLE pm_scan_entries(license_id INT, share_id TEXT, snapshot TEXT, path_hash TEXT, parent_hash TEXT, path TEXT, name TEXT, is_dir INT, file_id INT DEFAULT 0, mtime INT DEFAULT 0, PRIMARY KEY(license_id, share_id, snapshot, path_hash));");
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

class FakeCos extends CosClient {
    public $content = [];   // 对象键 → 内容。打包下载从这里「取」，校验规则和真的 CosClient::fetch() 一样（那个另见 cos_fetch_test.php）
    public function __construct() { parent::__construct('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret'); }
    public function fetch(array $jobs, $parallel = 8) {
        $out = [];
        foreach ($jobs as $i => $j) {   // 返回按任务的键排列，和真的一样
            if (!array_key_exists($j['key'], $this->content)) { throw new RuntimeException('读取 COS 失败（HTTP 404）'); }
            $data = $this->content[$j['key']];
            if (strlen($data) !== (int) $j['size'] || !hash_equals((string) $j['sha256'], hash('sha256', $data))) { throw new RuntimeException('内容和记录不一致：' . $j['key']); }
            if (!empty($j['file'])) { file_put_contents($j['file'], $data); $out[$i] = ['data' => null, 'bytes' => strlen($data)]; }
            else { $out[$i] = ['data' => $data, 'bytes' => strlen($data)]; }
        }
        return $out;
    }
}

function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function fault($fn, $code) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->errorCode === $code, "want $code got {$e->errorCode}: {$e->getMessage()}"); return; }
    throw new RuntimeException("want fault $code");
}
function ids(array $rows, $key = 'id') { return array_values(array_map(fn($r) => (string) $r[$key], $rows)); }
function permsOf($ctx) { $out = []; foreach ($ctx['perms'] as $sid => $p) { $out[] = $sid . ':' . implode(',', array_keys(array_filter($p))); } sort($out); return $out; }

$db = new WebTestDb();
$db->execute("INSERT INTO users(id, username, email) VALUES (7, 'boss', 'b@example.test'), (8, 'li', 'l@example.test'), (9, 'wang', 'w@example.test'), (10, 'dep', 'd@example.test')");
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, expires_at, install_id, machine_name, acl_synced_at, acl_deputy_ids) VALUES (1, 7, 'active', '2099-01-01 00:00:00', '0123456789abcdef0123456789abcdef', '专机', ?, '10')", [date('Y-m-d H:i:s', time() - 600)]);
$db->execute("INSERT INTO storaged_acl_shares(license_id, share_id, name, kind, sort) VALUES
  (1, 'sh1', '一号楼', 'project', 0), (1, 'sh2', '二号楼', 'project', 1), (1, 'sh3', '三号楼', 'project', 2), (1, 'sh4', '只能传', 'project', 3),
  (1, 'sc1', '合同扫描', 'scan', 4), (1, 'sc2', '竣工资料', 'scan', 5)");
$db->execute("INSERT INTO storaged_acl_devices(license_id, device_id, account_id, account_name, status, perms_json) VALUES
  (1, 'devLi', 8, '小李', 'approved', ?), (1, 'devLi2', 8, '小李', 'approved', ?), (1, 'devWang', 9, '老王', 'pending', ?)", [
    json_encode(['sh1' => ['download' => true, 'upload' => true], 'sh2' => ['download' => true], 'sh4' => ['download' => false, 'upload' => true], 'sc1' => ['download' => true]]),
    json_encode(['sh3' => ['download' => true], 'sh1' => ['download' => true]]),
    json_encode(['sh1' => ['download' => true]]),
]);

$svc = new ProjectCloudService($db);
$svc->saveConfig(['bucket' => 'test-1250000000', 'region' => 'ap-guangzhou', 'secret_id' => ('AKID' . str_repeat('T', 16)), 'secret_key' => str_repeat('test', 8), 'quota_gb' => 1, 'enabled' => 1, 'allow_users' => 'boss']);
(new ReflectionProperty(ProjectCloudService::class, 'cos'))->setValue($svc, new FakeCos());
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
$svc->storageSync($lic, [
    ['share_id' => 'sh1', 'project_id' => 'p1', 'name' => '一号楼', 'categories' => ['图纸']],
    ['share_id' => 'sh2', 'project_id' => 'p2', 'name' => '二号楼', 'categories' => ['图纸']],
    ['share_id' => 'sh3', 'project_id' => 'p3', 'name' => '三号楼', 'categories' => ['图纸']],
    ['share_id' => 'sh4', 'project_id' => 'p4', 'name' => '四号楼', 'categories' => ['图纸']],
]);
$file = function ($n, $share, $project, $name, $role, $userId) use ($db) {
    $db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, name, size, sha256, object_key, device_id, user_id, ready_at) VALUES (1, ?, ?, 'ready', ?, ?, '图纸', ?, 10, ?, ?, 'dev', ?, NOW())",
        [str_pad(dechex($n), 32, '0', STR_PAD_LEFT), $role, $share, $project, $name, hash('sha256', (string) $n), 'pm/1/202612/' . $n, $userId]);
    return (int) $db->pdo->lastInsertId();
};
$f1 = $file(1, 'sh1', 'p1', 'a.dwg', 'mirror', 7);
$f2 = $file(2, 'sh2', 'p2', 'b.pdf', 'staged', 9);
$f3 = $file(3, 'sh3', 'p3', 'c.png', 'mirror', 7);
$f4 = $file(4, 'sh4', 'p4', 'own.txt', 'staged', 8);     // 小李自己离线传的，在只能上传的共享里
$f5 = $file(5, 'sh4', 'p4', 'other.txt', 'staged', 9);   // 别人离线传的
// 扫描共享 sc1 已发布；sc2 首次同步中
$hash = fn($p) => hash('sha256', mb_strtolower($p, 'UTF-8'));
$db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, name, size, sha256, object_key, ready_at) VALUES (1, ?, 'scan', 'ready', 'sc1', 'rev1', 'scan', ?, 2048, ?, 'pm/1/202612/scan1', NOW())",
    [str_pad(dechex(6), 32, '0', STR_PAD_LEFT), $hash('docs/scan1.jpg'), hash('sha256', 'scan1')]);
$fs1 = (int) $db->pdo->lastInsertId();
$db->execute("INSERT INTO pm_scan_shares(license_id, share_id, active, touched_at) VALUES (1, 'sc1', 'rev1', NOW()), (1, 'sc2', '', NOW())");
$db->execute("UPDATE pm_scan_shares SET draft = 'rev9' WHERE share_id = 'sc2'");
$db->execute("INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, mtime) VALUES (1, 'sc1', 'rev1', ?, ?, '', '', 1, 0), (1, 'sc1', 'rev1', ?, ?, 'docs', 'docs', 1, 1700000000)", [$hash(''), $hash(''), $hash('docs'), $hash('')]);
$db->execute("INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, 'sc1', 'rev1', ?, ?, 'docs/scan1.jpg', 'scan1.jpg', 0, ?, 1700000000)", [$hash('docs/scan1.jpg'), $hash('docs'), $fs1]);
// sc2 首次同步中：草稿 rev9 里已经有「合同」文件夹和一个文件（按路径顺序写入的前缀）
$scanFile = function ($n, $share, $rev, $path) use ($db, $hash) {
    $db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, name, size, sha256, object_key, ready_at) VALUES (1, ?, 'scan', 'ready', ?, ?, 'scan', ?, 100, ?, ?, NOW())",
        [str_pad(dechex($n), 32, '0', STR_PAD_LEFT), $share, $rev, $hash($path), hash('sha256', 'scan' . $n), 'pm/1/202612/scan' . $n]);
    return (int) $db->pdo->lastInsertId();
};
$scanEntry = function ($share, $rev, $path, $fileId) use ($db, $hash) {
    $at = strrpos($path, '/');
    $db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, 1700000000)',
        [$share, $rev, $hash($path), $hash($at === false ? '' : substr($path, 0, $at)), $path, $at === false ? $path : substr($path, $at + 1), $fileId ? 0 : 1, $fileId]);
};
$fs2 = $scanFile(7, 'sc2', 'rev9', '合同/正本.pdf');
$scanEntry('sc2', 'rev9', '合同', 0);
$scanEntry('sc2', 'rev9', '合同/正本.pdf', $fs2);

$boss = $db->fetchOne('SELECT * FROM users WHERE id = 7');
$li = $db->fetchOne('SELECT * FROM users WHERE id = 8');
$wang = $db->fetchOne('SELECT * FROM users WHERE id = 9');
$dep = $db->fetchOne('SELECT * FROM users WHERE id = 10');

// ---- 机主：没有任何用户端设备，照样能看全部共享
$ctx = $svc->webContext($boss, 1);
check($ctx['role'] === 'owner' && $ctx['device'] === null, '机主角色');
check(permsOf($ctx) === ['sc1:download', 'sc2:download', 'sh1:download', 'sh2:download', 'sh3:download', 'sh4:download'], '机主全部共享可下载，且只有 download：' . implode(' ', permsOf($ctx)));
$st = $svc->webStatus($ctx);
check($st['role'] === 'owner' && !isset($st['traffic']) && !isset($st['can_upload']) && $st['can_download'] === true, '网页端状态不带上传和流量');
check(ids($st['shares']) === ['sh1', 'sh2', 'sh3', 'sh4'] && $st['shares'][0]['upload'] === false && $st['shares'][0]['projects'][0]['name'] === '一号楼', '机主看到全部项目共享');
check(ids($st['scan_shares']) === ['sc1', 'sc2'] && $st['scan_shares'][0]['snapshot'] === 'rev1' && $st['scan_shares'][1]['syncing'] === true && $st['scan_shares'][1]['files_done'] === 1 && $st['scan_shares'][1]['files_total'] === 0 && $st['scan_waiting'] === [], '已发布的和首次同步中的扫描共享都列出，后者带同步中和已同步文件数；老版本没报总数就是 0');
$db->execute("UPDATE pm_scan_shares SET expected_files = 7 WHERE share_id = 'sc2'");
check($svc->webStatus($svc->webContext($boss, 1))['scan_shares'][1]['files_total'] === 7, '新版报的文件总数出现在状态里');
$firstStatus = $svc->webStatus($ctx, false);
$metrics = $svc->webMetrics($ctx);
check($firstStatus['used'] === null && $firstStatus['scan_shares'][1]['files_done'] === null
    && $firstStatus['scan_shares'][1]['files_total'] === 7 && $metrics['used'] === $st['used']
    && $metrics['scan_progress'] === [['id' => 'sc2', 'snapshot' => 'rev9', 'files_done' => 1, 'files_total' => 7]], '首屏先返回共享，容量和清单计数可随后获取');
check(ids($svc->webList($ctx, ['kind' => 'project', 'share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => ''])['files']) === [(string) $f2], '机主列目录');
check($svc->webFileRow($ctx, 'project', $f5)['id'] === $f5, '机主能下载别人离线传的文件');
check($svc->webFileRow($ctx, 'scan', $fs1)['name'] === 'scan1.jpg', '扫描共享下载取真实文件名');
check(ids($svc->webList($ctx, ['kind' => 'scan', 'share_id' => 'sc1', 'path' => 'docs'])['entries'], 'name') === ['scan1.jpg'], '扫描共享按文件夹列');

// ---- 首次同步中的扫描共享：网页端可以先看草稿里已经同步到的部分，桌面端照旧要等发布
$scan2 = function (array $q) use ($svc, $boss) { return $svc->webList($svc->webContext($boss, 1), array_merge(['kind' => 'scan', 'share_id' => 'sc2'], $q)); };
$L = $scan2(['path' => '']);
check($L['snapshot'] === 'rev9' && $L['syncing'] === true && $L['files_done'] === 1 && $L['files_total'] === 7 && $L['entries'][0]['name'] === '合同' && $L['entries'][0]['is_dir'] === true, '草稿按文件夹列，带同步中和文件进度（目录不计入已同步文件数）：' . json_encode($L, JSON_UNESCAPED_UNICODE));
$firstList = $scan2(['path' => '', 'include_progress' => false]);
check($firstList['syncing'] && $firstList['files_done'] === null && $firstList['entries'] === $L['entries'], '目录无需等待计数也能显示');
check(ids($scan2(['path' => '合同'])['entries'], 'name') === ['正本.pdf'], '草稿的子目录');
check($svc->webFileRow($ctx, 'scan', $fs2)['name'] === '正本.pdf', '草稿里的文件能下载');
fault(fn() => $scan2(['path' => '不存在']), 'NOT_FOUND');
fault(fn() => $scan2(['path' => '', 'snapshot' => 'rev1']), 'SCAN_CHANGED');
check(ids($svc->scanShares($ctx)['shares']) === ['sc1'], '桌面端的共享列表仍只列已发布的');
fault(fn() => $svc->scanList($ctx, ['kind' => 'scan', 'share_id' => 'sc2', 'path' => '']), 'SCAN_CHANGED');
fault(fn() => $svc->scanDownloadRow($ctx, $fs2), 'NOT_FOUND');
// 发布：版本号不变，带着旧版本号翻页的请求照样接得上
$db->execute("UPDATE pm_scan_shares SET active = 'rev9', draft = '' WHERE share_id = 'sc2'");
$L = $scan2(['path' => '合同', 'snapshot' => 'rev9']);
check(!isset($L['syncing']) && ids($L['entries'], 'name') === ['正本.pdf'], '发布后同一个版本号继续可用');
check(ids($svc->scanShares($ctx)['shares']) === ['sc1', 'sc2'] && $svc->scanDownloadRow($ctx, $fs2)['id'] === $fs2, '发布后桌面端也能用');
$st = $svc->webStatus($ctx);
check(ids($st['scan_shares']) === ['sc1', 'sc2'] && !isset($st['scan_shares'][1]['syncing']), '发布后不再标同步中');
// 已发布之后再次同步：网页端仍读已发布的清单，草稿里新传的文件要等发布
$fs3 = $scanFile(8, 'sc2', 'rev10', '合同/新版.pdf');
$db->execute("UPDATE pm_scan_shares SET draft = 'rev10' WHERE share_id = 'sc2'");
$scanEntry('sc2', 'rev10', '合同', 0);
$scanEntry('sc2', 'rev10', '合同/新版.pdf', $fs3);
check(ids($scan2(['path' => '合同'])['entries'], 'name') === ['正本.pdf'], '再次同步时仍显示已发布的清单');
fault(fn() => $svc->webFileRow($ctx, 'scan', $fs3), 'NOT_FOUND');
// 首次同步重来（scanBegin 换了草稿版本并清掉旧记录）：旧版本号的请求过期，旧草稿的文件取不到
$db->execute("UPDATE pm_scan_shares SET active = '', draft = 'rev10' WHERE share_id = 'sc2'");
$db->execute("DELETE FROM pm_scan_entries WHERE share_id = 'sc2' AND snapshot = 'rev9'");
fault(fn() => $scan2(['path' => '', 'snapshot' => 'rev9']), 'SCAN_CHANGED');
fault(fn() => $svc->webFileRow($ctx, 'scan', $fs2), 'NOT_FOUND');
check(ids($scan2(['path' => ''])['entries'], 'name') === ['合同'] && $svc->webFileRow($ctx, 'scan', $fs3)['id'] === $fs3, '新草稿从头列');
// 开了云端但一个版本都没有：列为等待同步，不可点
$db->execute("UPDATE pm_scan_shares SET draft = '' WHERE share_id = 'sc2'");
$st = $svc->webStatus($ctx);
check(ids($st['scan_shares']) === ['sc1'] && ids($st['scan_waiting']) === ['sc2'], '等待同步');
fault(fn() => $scan2(['path' => '']), 'SCAN_CHANGED');
// 恢复成首次同步中的样子，后面的用例接着用
$db->execute("DELETE FROM pm_scan_entries WHERE share_id = 'sc2'");
$db->execute("UPDATE pm_scan_shares SET draft = 'rev9' WHERE share_id = 'sc2'");
$scanEntry('sc2', 'rev9', '合同', 0);
$scanEntry('sc2', 'rev9', '合同/正本.pdf', $fs2);

// ---- 副管理员同机主
$ctx = $svc->webContext($dep, 1);
check($ctx['role'] === 'deputy' && ids($svc->webStatus($ctx)['shares']) === ['sh1', 'sh2', 'sh3', 'sh4'], '副管理员全量');

// ---- 成员：两台已批准设备取并集；只有上传权限的共享不显示
$lics = $svc->webLicenses($li);
check(count($lics) === 1 && $lics[0]['role'] === 'member' && (int) $lics[0]['license']['id'] === 1, '成员角色');
$ctx = $svc->webContext($li, 1);
check(permsOf($ctx) === ['sc1:download', 'sh1:download', 'sh2:download', 'sh3:download'], '成员并集，不含只能传的 sh4 和没权限的 sc2：' . implode(' ', permsOf($ctx)));
$st = $svc->webStatus($ctx);
check(ids($st['shares']) === ['sh1', 'sh2', 'sh3'] && ids($st['scan_shares']) === ['sc1'] && $st['scan_waiting'] === [], '成员只看到有下载权限的共享（同步中的 sc2 没权限也不显示）');
check($svc->webMetrics($ctx)['scan_progress'] === [], '异步进度也不暴露没权限的共享');
fault(fn() => $svc->webList($ctx, ['kind' => 'project', 'share_id' => 'sh4', 'project_id' => 'p4', 'category' => '图纸', 'rel_dir' => '']), 'FORBIDDEN');
fault(fn() => $svc->webList($ctx, ['kind' => 'scan', 'share_id' => 'sc2', 'path' => '']), 'FORBIDDEN');
check($svc->webFileRow($ctx, 'project', $f4)['id'] === $f4, '自己离线传的、没下载权限也能取回');
fault(fn() => $svc->webFileRow($ctx, 'project', $f5), 'FORBIDDEN');
check($svc->webFileRow($ctx, 'project', $f1)['id'] === $f1 && $svc->webFileRow($ctx, 'project', $f3)['id'] === $f3, '成员下载有权限的文件');
check($svc->webFileRow($ctx, 'scan', $fs1)['id'] === $fs1, '成员下载扫描共享');
fault(fn() => $svc->webList($ctx, ['kind' => 'other']), 'INVALID_INPUT');
fault(fn() => $svc->webFileRow($ctx, 'other', $f1), 'INVALID_INPUT');

// ---- 网站上改了权限、储存端还没执行：降权立即生效（取各设备收紧后的并集），撤销让那台设备不算
// 指令里的 perms 是这台设备完整的新权限，pendingAcl() 按新旧取交集
$cmd = function ($dev, $action, $perms) use ($db) {
    $db->execute('INSERT INTO storaged_acl_commands(license_id, device_id, action, payload_json, status) VALUES (1, ?, ?, ?, \'pending\')', [$dev, $action, json_encode(['perms' => $perms])]);
};
$cmd('devLi', 'set_perms', ['sh1' => ['download' => false, 'upload' => true], 'sh2' => ['download' => true], 'sh4' => ['upload' => true], 'sc1' => ['download' => true]]);
$ctx = $svc->webContext($li, 1);
check(permsOf($ctx) === ['sc1:download', 'sh1:download', 'sh2:download', 'sh3:download'], '另一台设备还有 sh1 的下载权限：' . implode(' ', permsOf($ctx)));
$cmd('devLi2', 'set_perms', ['sh1' => ['download' => false], 'sh3' => ['download' => true]]);
$ctx = $svc->webContext($li, 1);
check(permsOf($ctx) === ['sc1:download', 'sh2:download', 'sh3:download'], '两台设备都被降权后 sh1 不可下载：' . implode(' ', permsOf($ctx)));
fault(fn() => $svc->webFileRow($ctx, 'project', $f1), 'FORBIDDEN');
$cmd('devLi2', 'revoke', []);
$ctx = $svc->webContext($li, 1);
check(permsOf($ctx) === ['sc1:download', 'sh2:download'], '被撤销的设备不算：' . implode(' ', permsOf($ctx)));
fault(fn() => $svc->webFileRow($ctx, 'project', $f3), 'FORBIDDEN');

// ---- 只有待批准设备的账号、无关的储存端
check($svc->webLicenses($wang) === [], '待批准不算');
fault(fn() => $svc->webContext($wang, 1), 'FORBIDDEN');
fault(fn() => $svc->webContext($boss, 99), 'FORBIDDEN');

// ---- 内联类型白名单：能带脚本的永不内联
check(ProjectCloudService::inlineType('A.PNG') === 'image/png' && ProjectCloudService::inlineType('x.pdf') === 'application/pdf' && ProjectCloudService::inlineType('v.mp4') === 'video/mp4', '白名单');
foreach (['x.html', 'x.svg', 'x.xml', 'x.htm', 'x.js', 'noext', 'x.docx', 'x.png.exe'] as $n) { check(ProjectCloudService::inlineType($n) === '', "不该内联：$n"); }

// ---- 预签名地址把类型和文件名带进去，由 COS 返回
$url = (new FakeCos())->presign('GET', 'pm/1/202612/2', ['response-content-type' => 'application/pdf', 'response-content-disposition' => "attachment; filename*=UTF-8''b.pdf"], 600);
check(strpos($url, 'response-content-type=application%2Fpdf') !== false && strpos($url, 'response-content-disposition=attachment%3B%20filename') !== false && strpos($url, 'q-signature=') !== false && strpos($url, 'q-url-param-list=response-content-disposition%3Bresponse-content-type') !== false, '预签名参数参与签名');

// ---- 交给 nginx 的地址：下载和预览都直连 COS（项目共享、扫描共享一样），不经 /_pmscan_cos/ 网关
//      类型 / 文件名 / 不缓存都写进签名参数，由 COS 返回；预览只对白名单类型走 inline 那条
$split = function ($t) { $i = strpos($t, '?'); parse_str(substr($t, $i + 1), $q); return [substr($t, 0, $i), $q]; };
$bossCtx = $svc->webContext($boss, 1);
[$p, $q] = $split($svc->browserTarget($svc->webFileRow($bossCtx, 'project', $f2), false));
check($p === '/_pmcloud_cos/test-1250000000.cos.ap-guangzhou.myqcloud.com/pm/1/202612/2', '下载走 /_pmcloud_cos/：' . $p);
check($q['response-content-type'] === 'application/octet-stream' && $q['response-content-disposition'] === "attachment; filename*=UTF-8''b.pdf" && $q['response-cache-control'] === 'no-store', '下载参数：' . json_encode($q));
check($q['q-url-param-list'] === 'response-cache-control;response-content-disposition;response-content-type' && $q['q-signature'] !== '', '三个 response-* 参数都参与签名：' . $q['q-url-param-list']);
[$p, $q] = $split($svc->browserTarget($svc->webFileRow($bossCtx, 'project', $f2), true));
check($p === '/_pmcloud_inl/test-1250000000.cos.ap-guangzhou.myqcloud.com/pm/1/202612/2' && $q['response-content-type'] === 'application/pdf', 'PDF 预览走 /_pmcloud_inl/ 且类型是 application/pdf');
[$p, $q] = $split($svc->browserTarget($svc->webFileRow($bossCtx, 'scan', $fs1), true));
check($p === '/_pmcloud_inl/test-1250000000.cos.ap-guangzhou.myqcloud.com/pm/1/202612/scan1' && $q['response-content-type'] === 'image/jpeg', '扫描共享的图片预览也走 /_pmcloud_inl/：' . $p);
foreach (['x.html', 'x.svg', 'x.docx', 'noext'] as $n) {
    [$p, $q] = $split($svc->browserTarget(['name' => $n, 'object_key' => 'k/1'], true));
    check(strpos($p, '/_pmcloud_cos/') === 0 && $q['response-content-type'] === 'application/octet-stream', "不在白名单的 $n 即使要求预览也按附件下载");
}
[$p, $q] = $split($svc->browserTarget(['name' => '说明 书.docx', 'object_key' => 'k/2'], false));
check($q['response-content-disposition'] === "attachment; filename*=UTF-8''%E8%AF%B4%E6%98%8E%20%E4%B9%A6.docx", '中文文件名按 RFC 5987 编码：' . $q['response-content-disposition']);

// ---- 一个账号在多台储存端上：机主排最前，其次副管理员，最后只作为成员的；同级 id 倒序
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, expires_at, install_id, machine_name, acl_deputy_ids) VALUES (5, 8, 'active', '2099-01-01 00:00:00', 'aaa', '小李的', ''), (4, 7, 'active', '2099-01-01 00:00:00', 'bbb', '备用', '8,7'), (3, 7, 'active', '2099-01-01 00:00:00', 'ccc', '旧机', '8')");
$rank = fn(array $u) => implode(' ', array_map(fn($i) => $i['license']['id'] . ':' . $i['role'], $svc->webLicenses($u)));
check($rank($li) === '5:owner 4:deputy 3:deputy 1:member', '小李的排序：' . $rank($li));
check($rank($boss) === '1:owner 4:deputy', '机主的排序：' . $rank($boss));

// ---- 末端文件夹打包下载：从 COS 取文件、在服务器上拼成 zip。假 COS 按 content 取；真的 HTTP 取法见 cos_fetch_test.php
if (!class_exists('ZipArchive')) { throw new RuntimeException('这个测试要 zip 扩展：php -n -d extension=zip tests/projects/project_cloud_web_test.php'); }
$zipTmp = sys_get_temp_dir() . '/pmcloud-zip-test-' . bin2hex(random_bytes(4));
mkdir($zipTmp, 0700);
$filesIn = fn($dir) => array_values(array_diff(scandir($dir), ['.', '..']));
(new ReflectionProperty(ProjectCloudService::class, 'zipDir'))->setValue(null, $zipTmp);
$cos = (new ReflectionProperty(ProjectCloudService::class, 'cos'))->getValue($svc);
$open = function ($z) use ($zipTmp) {   // 打开打好的包并核对：条目、内容、原样存放、修改时间
    $zip = new ZipArchive();
    check($zip->open($zipTmp . '/' . $z['token'] . '.zip') === true, '打好的 zip 打不开');
    return $zip;
};
$assertZip = function ($z, array $expect) use ($open) {   // $expect：条目名 → 内容
    $zip = $open($z);
    $names = [];
    for ($i = 0; $i < $zip->numFiles; $i++) { $names[] = $zip->getNameIndex($i); }
    sort($names); ksort($expect);
    check($names === array_keys($expect), 'zip 里的条目不对：' . json_encode($names, JSON_UNESCAPED_UNICODE));
    foreach ($expect as $name => $data) {
        $st = $zip->statName($name);
        check($zip->getFromName($name) === $data, "zip 里 $name 的内容不对");
        check($st['comp_method'] === ZipArchive::CM_STORE && $st['comp_size'] === strlen($data), "$name 应该原样存放");
    }
    $zip->close();
};
$bigData = random_bytes(5 * 1048576 + 7);   // 超过 4 MiB：先落盘再进包
$zscan = function ($share, $rev, $path, $data) use ($db, $hash, $cos) {
    $key = 'zip/' . bin2hex(random_bytes(6));
    $cos->content[$key] = $data;
    $db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, name, size, sha256, object_key, ready_at) VALUES (1, ?, 'scan', 'ready', ?, ?, 'scan', ?, ?, ?, ?, NOW())",
        [bin2hex(random_bytes(16)), $share, $rev, $hash($path), strlen($data), hash('sha256', $data), $key]);
    $at = strrpos($path, '/');
    $db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, file_id, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 0, ?, 1700000000)',
        [$share, $rev, $hash($path), $hash($at === false ? '' : substr($path, 0, $at)), $path, $at === false ? $path : substr($path, $at + 1), (int) $db->pdo->lastInsertId()]);
};
$zproj = function ($share, $project, $rel, $name, $data) use ($db, $cos) {
    $key = 'zip/' . bin2hex(random_bytes(6));
    $cos->content[$key] = $data;
    $db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, rel_dir, name, size, sha256, object_key, ready_at) VALUES (1, ?, 'mirror', 'ready', ?, ?, '图纸', ?, ?, ?, ?, ?, NOW())",
        [bin2hex(random_bytes(16)), $share, $project, $rel, $name, strlen($data), hash('sha256', $data), $key]);
};

// 扫描共享 sc1（已发布 rev1）：docs 里有子文件夹 2020，不是末端，不能打；2020 是末端，装进以文件夹命名的目录
$docs0 = random_bytes(2048);
$cos->content['pm/1/202612/scan1'] = $docs0;
$db->execute('UPDATE pm_cloud_files SET sha256 = ? WHERE id = ?', [hash('sha256', $docs0), $fs1]);
$db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 1, 1700000000)', ['sc1', 'rev1', $hash('docs/2020'), $hash('docs'), 'docs/2020', '2020']);
$img1 = random_bytes(3000); $img2 = random_bytes(100); $txt = '说明';
$zscan('sc1', 'rev1', 'docs/2020/X200512-0001.jpg', $img1);
$zscan('sc1', 'rev1', 'docs/2020/X200512-0002.jpg', $img2);
$zscan('sc1', 'rev1', 'docs/说明.txt', $txt);
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'docs', 'snapshot' => 'rev1']), 'ZIP_NOT_LEAF');
$z = $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'docs/2020', 'snapshot' => 'rev1']);
check($z['folder'] === '2020' && $z['count'] === 2 && $z['size'] === (int) filesize($zipTmp . '/' . $z['token'] . '.zip') && $z['size'] > 3000 + 100, '打包返回：' . json_encode($z));
$assertZip($z, ['2020/X200512-0001.jpg' => $img1, '2020/X200512-0002.jpg' => $img2]);
$zip = $open($z);
check($zip->statName('2020/X200512-0001.jpg')['mtime'] === 1700000000, 'zip 里保留源文件的修改时间');
$zip->close();
check($filesIn($zipTmp) === [$z['token'] . '.zip'], '暂存目录里只该有打好的包：' . json_encode($filesIn($zipTmp)));
// 领取：有权限的能拿到路径；别人（对 sc1 有权限的小李）也行；不是这个共享的成员不行；令牌不对不行
check($svc->zipDownloadPath($bossCtx, 'sc1', $z['token']) === $zipTmp . '/' . $z['token'] . '.zip', '领取路径');
check($svc->zipDownloadPath($svc->webContext($li, 1), 'sc1', $z['token']) !== '', '有下载权限的成员也能领');
fault(fn() => $svc->zipDownloadPath($svc->webContext($li, 1), 'sc2', $z['token']), 'FORBIDDEN');
fault(fn() => $svc->zipDownloadPath($bossCtx, 'sc1', str_repeat('0', 32)), 'NOT_FOUND');
fault(fn() => $svc->zipDownloadPath($bossCtx, 'sc1', '../' . $z['token']), 'NOT_FOUND');

// 首次同步中的草稿（sc2 / rev9）也能打，中文文件夹名：「合同」里有子文件夹，不能打；里面的「示例复审」能打。小李对 sc2 没有权限
$pdf = str_repeat('p', 100);
$cos->content['pm/1/202612/scan7'] = $pdf;
$db->execute('UPDATE pm_cloud_files SET sha256 = ? WHERE id = ?', [hash('sha256', $pdf), $fs2]);
$db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 1, 1700000000)', ['sc2', 'rev9', $hash('合同/示例复审'), $hash('合同'), '合同/示例复审', '示例复审']);
$j1 = random_bytes(700); $j2 = random_bytes(800);
$zscan('sc2', 'rev9', '合同/示例复审/1.jpg', $j1);
$zscan('sc2', 'rev9', '合同/示例复审/2.jpg', $j2);
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc2', 'path' => '合同', 'snapshot' => 'rev9']), 'ZIP_NOT_LEAF');
fault(fn() => $svc->webFolderZip($svc->webContext($li, 1), 'scan', ['share_id' => 'sc2', 'path' => '合同/示例复审', 'snapshot' => 'rev9']), 'FORBIDDEN');
$z = $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc2', 'path' => '合同/示例复审', 'snapshot' => 'rev9']);
check($z['folder'] === '示例复审' && $z['count'] === 2, '草稿打包：' . json_encode($z, JSON_UNESCAPED_UNICODE));
$assertZip($z, ['示例复审/1.jpg' => $j1, '示例复审/2.jpg' => $j2]);

// 项目共享的子目录（sh1 / p1 / 图纸）：2020 里既有文件又有子目录「子目录」，不是末端；「子目录」是末端：大文件先落盘再进包；40 个小文件分几批、开关几次 zip 接着写
$docx = random_bytes(900);
$zproj('sh1', 'p1', '2020', '说明.docx', $docx);
$zproj('sh1', 'p1', '2020/子目录', '施工图.pdf', $bigData);
$zproj('sh1', 'p1', '2020/子目录', 'a.txt', 'a');
$expect = ['子目录/施工图.pdf' => $bigData, '子目录/a.txt' => 'a'];
for ($i = 0; $i < 40; $i++) { $d = (string) $i; $zproj('sh1', 'p1', '2020/子目录', 'f' . $i . '.txt', $d); $expect['子目录/f' . $i . '.txt'] = $d; }
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '2020']), 'ZIP_NOT_LEAF');
$projZip = $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '2020/子目录']);
check($projZip['folder'] === '子目录' && $projZip['count'] === 42, '项目子目录打包：' . json_encode($projZip, JSON_UNESCAPED_UNICODE));
$assertZip($projZip, $expect);
check(array_filter($filesIn($zipTmp), fn($f) => substr($f, -5) === '.part') === [], '落盘的大文件副本要删掉：' . json_encode($filesIn($zipTmp)));
// 只有子目录、自己没有文件的目录也不是末端
$zproj('sh2', 'p2', 'only/sub', 'x.txt', 'x');
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => 'only']), 'ZIP_NOT_LEAF');
// 有下载权限的成员（小李的权限在上面被收紧过：项目共享里只剩 sh2）能打自己有权限的文件夹
$zproj('sh2', 'p2', 'li', 'a.txt', 'a');
$z2 = $svc->webFolderZip($svc->webContext($li, 1), 'project', ['share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => 'li']);
check($z2['folder'] === 'li' && $z2['count'] === 1, '成员打包：' . json_encode($z2));
$assertZip($z2, ['li/a.txt' => 'a']);

// 上限：文件太多、合计太大，都在取文件之前就拒掉
for ($i = 0; $i < ProjectCloudService::ZIP_MAX_FILES + 1; $i++) { $zproj('sh2', 'p2', 'many', 'f' . $i, 'x'); }
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => 'many']), 'ZIP_TOO_LARGE');
$db->execute("INSERT INTO pm_cloud_files(license_id, op_id, role, state, share_id, project_id, category, rel_dir, name, size, sha256, object_key) VALUES (1, ?, 'mirror', 'ready', 'sh2', 'p2', '图纸', 'huge', 'big.iso', ?, ?, 'zip/huge')", [bin2hex(random_bytes(16)), ProjectCloudService::ZIP_MAX_BYTES + 1, hash('sha256', 'huge')]);
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => 'huge']), 'ZIP_TOO_LARGE');
// 没有下载权限的共享（只能传）、没开通……
fault(fn() => $svc->webFolderZip($svc->webContext($li, 1), 'project', ['share_id' => 'sh4', 'project_id' => 'p4', 'category' => '图纸', 'rel_dir' => '2020']), 'FORBIDDEN');
fault(fn() => $svc->webFolderZip($bossCtx, 'nonsense', ['share_id' => 'sh1']), 'INVALID_INPUT');

// 参数：共享根目录不能打、快照号和页面上看到的不一致、目录不存在、目录里没有文件
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => '', 'snapshot' => 'rev1']), 'INVALID_INPUT');
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '']), 'INVALID_INPUT');
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'docs', 'snapshot' => 'rev0']), 'SCAN_CHANGED');
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'nope', 'snapshot' => 'rev1']), 'NOT_FOUND');
fault(fn() => $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '合同', 'rel_dir' => '2020']), 'NOT_FOUND');
$db->execute('INSERT INTO pm_scan_entries(license_id, share_id, snapshot, path_hash, parent_hash, path, name, is_dir, mtime) VALUES (1, ?, ?, ?, ?, ?, ?, 1, 0)', ['sc1', 'rev1', $hash('docs/空'), $hash('docs'), 'docs/空', '空']);
fault(fn() => $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'docs/空', 'snapshot' => 'rev1']), 'NOT_FOUND');

// 取不到文件、内容和记录对不上：报错，半成品和落盘的副本都清掉
$before = $filesIn($zipTmp);
$zscan('sc1', 'rev1', 'docs/2020/丢失.jpg', random_bytes(10));
unset($cos->content[array_key_last($cos->content)]);   // 清单里有、COS 上已经没有了
try { $svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc1', 'path' => 'docs/2020', 'snapshot' => 'rev1']); throw new RuntimeException('want failure'); }
catch (DesktopApiException $e) { check($e->errorCode === 'CLOUD_ERROR' && strpos($e->getMessage(), 'HTTP 404') !== false, '取不到文件：' . $e->getMessage()); }
check($filesIn($zipTmp) === $before, '失败后不留半成品：' . json_encode($filesIn($zipTmp)));
$zproj('sh2', 'p2', 'bad', 'x.bin', 'original');
$cos->content[array_key_last($cos->content)] = 'tampered';
try { $svc->webFolderZip($bossCtx, 'project', ['share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'rel_dir' => 'bad']); throw new RuntimeException('want failure'); }
catch (DesktopApiException $e) { check($e->errorCode === 'CLOUD_ERROR' && strpos($e->getMessage(), '不一致') !== false, '内容不一致：' . $e->getMessage()); }
check($filesIn($zipTmp) === $before, '失败后不留半成品：' . json_encode($filesIn($zipTmp)));

// 过期的包在下次打包时清掉
$stale = $projZip['token'] . '.zip';
touch($zipTmp . '/' . $stale, time() - ProjectCloudService::ZIP_TTL - 10);
$svc->webFolderZip($bossCtx, 'scan', ['share_id' => 'sc2', 'path' => '合同/示例复审', 'snapshot' => 'rev9']);
check(!in_array($stale, $filesIn($zipTmp), true), '过期的包要清掉：' . json_encode($filesIn($zipTmp)));
foreach ($filesIn($zipTmp) as $f) { unlink($zipTmp . '/' . $f); }
rmdir($zipTmp);
