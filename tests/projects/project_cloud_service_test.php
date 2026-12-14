<?php
// 项目云端业务流程：SQLite 内存库 + 内存假 COS，不碰真实数据库和存储桶。
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
define('CONFIG_DIR', sys_get_temp_dir() . '/pmcloud-test-' . bin2hex(random_bytes(4)));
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

class CloudTestDb {
    public $pdo;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:'); $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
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
          CREATE TABLE storaged_licenses(id INTEGER PRIMARY KEY, user_id INT, status TEXT, expires_at TEXT, install_id TEXT, machine_name TEXT, acl_synced_at TEXT, refresh_token_hash TEXT, refresh_revoked_at TEXT, storage_version TEXT DEFAULT '');
          CREATE TABLE storaged_acl_shares(id INTEGER PRIMARY KEY, license_id INT, share_id TEXT, name TEXT, kind TEXT, sort INT, detail_json TEXT);
          CREATE TABLE storaged_acl_devices(id INTEGER PRIMARY KEY, license_id INT, device_id TEXT, account_id INT, account_name TEXT, status TEXT, perms_json TEXT);
          CREATE TABLE storaged_acl_commands(id INTEGER PRIMARY KEY AUTOINCREMENT, license_id INT, device_id TEXT, action TEXT, payload_json TEXT, status TEXT DEFAULT 'pending');
          CREATE TABLE pm_cloud_mirror_quota(license_id INT PRIMARY KEY,last_file_id INT NOT NULL,byte_ceiling INT NOT NULL);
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
    public function getPdo() { return $this->pdo; }
    public function execute($sql, $p = []) { return $this->q($sql, $p)->rowCount(); }
    public function fetchOne($sql, $p = []) { return $this->q($sql, $p)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $p = []) { return $this->q($sql, $p)->fetchAll(PDO::FETCH_ASSOC); }
    public function beginTransaction() { $this->pdo->beginTransaction(); }
    public function commit() { $this->pdo->commit(); }
    public function rollBack() { $this->pdo->rollBack(); }
}

/** 内存假 COS：分块会话、对象、删除都记在数组里。 */
class FakeCos extends CosClient {
    public $objects = [];
    public $uploads = [];
    public $onInit;
    public $onComplete;
    public function __construct() { parent::__construct('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret'); }
    public function initMultipart($key) { if ($f = $this->onInit) { $this->onInit = null; $f(); } $id = 'u' . count($this->uploads); $this->uploads[$id] = ['key' => $key, 'parts' => []]; return $id; }
    public function putPart($id, $n, $size) { $this->uploads[$id]['parts'][$n] = ['etag' . $n, $size]; }
    public function listParts($key, $id) { return isset($this->uploads[$id]) ? $this->uploads[$id]['parts'] : null; }
    public function completeMultipart($key, $id, array $parts) {
        if ($f = $this->onComplete) { $this->onComplete = null; $f(); }
        $this->objects[$key] = array_sum(array_map(fn($p) => $p[1], $parts)); unset($this->uploads[$id]);
    }
    public function abortMultipart($key, $id) { unset($this->uploads[$id]); }
    public function head($key) { return $this->objects[$key] ?? null; }
    public function delete($key) { unset($this->objects[$key]); }
}

function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function fault($fn, $code) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->errorCode === $code, "want $code got {$e->errorCode}: {$e->getMessage()}"); return; }
    throw new RuntimeException("want fault $code");
}
function op() { return bin2hex(random_bytes(16)); }
function sha() { return hash('sha256', random_bytes(8)); }

$db = new CloudTestDb();
$db->execute("INSERT INTO users(id, username, email) VALUES (7, 'boss', 'b@example.test'), (8, 'li', 'l@example.test'), (9, 'wang', 'w@example.test')");
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, expires_at, install_id, machine_name, acl_synced_at) VALUES (1, 7, 'active', '2099-01-01 00:00:00', '0123456789abcdef0123456789abcdef', '专机', ?)", [date('Y-m-d H:i:s', time() - 600)]);
$db->execute("INSERT INTO storaged_acl_shares(license_id, share_id, name, kind, sort) VALUES (1, 'sh1', '项目共享', 'project', 0), (1, 'sh2', '只读共享', 'project', 1)");
$db->execute("INSERT INTO storaged_acl_devices(license_id, device_id, account_id, account_name, status, perms_json) VALUES
  (1, 'devLi', 8, '小李', 'approved', ?), (1, 'devWang', 9, '老王', 'pending', '{}')",
  [json_encode(['sh1' => ['download' => true, 'upload' => true], 'sh2' => ['download' => true]])]);

$svc = new ProjectCloudService($db);
$cos = new FakeCos();
$svc->saveConfig(['bucket' => 'test-1250000000', 'region' => 'ap-guangzhou', 'secret_id' => ('AKID' . str_repeat('T', 16)), 'secret_key' => str_repeat('test', 8), 'quota_gb' => 1, 'enabled' => 1, 'allow_users' => 'boss']);
check(!isset($svc->publicConfig()['secret_key_ciphertext']), '公开配置不能带密文');
(new ReflectionProperty(ProjectCloudService::class, 'cos'))->setValue($svc, $cos);
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');

// 测试名单外的储存端用不了
$db->execute("UPDATE settings SET value = ? WHERE `key` = 'project_cloud'", [json_encode(array_merge($svc->stored(), ['allow_users' => 'someone']))]);
check(!$svc->licenseAllowed($lic), '名单外应关闭');
check($svc->storageSync($lic, [])['enabled'] === false, '名单外同步应返回未开通');
$db->execute("UPDATE settings SET value = ? WHERE `key` = 'project_cloud'", [json_encode(array_merge($svc->stored(), ['allow_users' => 'b@example.test']))]);
check($svc->licenseAllowed($lic), '按邮箱进名单');

// 储存端上报项目
$sync = $svc->storageSync($lic, [
    ['share_id' => 'sh1', 'project_id' => 'p1', 'name' => '一号楼', 'categories' => ['图纸', '合同']],
    ['share_id' => 'sh2', 'project_id' => 'p2', 'name' => '二号楼', 'categories' => ['图纸']],
]);
check($sync['enabled'] && $sync['land'] === [] && $sync['retain_projects'] === [], '首次同步');

// 用户端身份：未批准、别人的设备都不行
$li = $db->fetchOne('SELECT * FROM users WHERE id = 8');
$wang = $db->fetchOne('SELECT * FROM users WHERE id = 9');
fault(fn() => $svc->clientContext($wang, '0123456789abcdef0123456789abcdef', 'devWang'), 'FORBIDDEN');
fault(fn() => $svc->clientContext($wang, '0123456789abcdef0123456789abcdef', 'devLi'), 'FORBIDDEN');
$ctx = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
$st = $svc->clientStatus($ctx);
check($st['storage_online'] === false, '10 分钟没同步算离线');
check(count($st['shares']) === 2 && $st['shares'][0]['projects'][0]['categories'] === ['图纸', '合同'], '项目树');

// 没上传权限、分类不存在、超容量
fault(fn() => $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'name' => 'a.dwg', 'size' => 1, 'sha256' => sha()]), 'FORBIDDEN');
fault(fn() => $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '照片', 'name' => 'a.dwg', 'size' => 1, 'sha256' => sha()]), 'NOT_FOUND');
fault(fn() => $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '../a', 'size' => 1, 'sha256' => sha()]), 'INVALID_INPUT');
fault(fn() => $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => 'big.zip', 'size' => 2 << 30, 'sha256' => sha()]), 'QUOTA_EXCEEDED');

// 并发预留：第一个还在建分块会话时第二个抢先占了空间，第一个要被挡住，会话取消
$half = ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'size' => 600 << 20];
$cos->onInit = function () use ($svc, $ctx, $half) { $svc->clientUploadInit($ctx, $half + ['op_id' => op(), 'name' => 'b.zip', 'sha256' => sha()]); };
fault(fn() => $svc->clientUploadInit($ctx, $half + ['op_id' => op(), 'name' => 'a.zip', 'sha256' => sha()]), 'QUOTA_EXCEEDED');
check($svc->usedBytes(1) === 600 << 20 && count($cos->uploads) === 1, '并发不越过配额');
$db->execute("UPDATE pm_cloud_files SET state = 'deleted'"); $cos->uploads = [];

// 测云端上传速度：签临时地址，测完删；10 分钟内不能再测；没回报的一小时后 gc 删
$ctxT = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
$stt = $svc->clientSpeedTest($ctxT);
check($stt['bytes'] === 2097152 && strpos($stt['url'], 'speedtest') !== false, '测速地址');
fault(fn() => $svc->clientSpeedTest($ctxT), 'TOO_SOON');
$key = $db->fetchOne('SELECT object_key FROM pm_cloud_speedtests WHERE id = ?', [$stt['id']])['object_key'];
$cos->objects[$key] = ['size' => 2097152];
$svc->clientSpeedTestDone($ctxT, $stt['id']);
check(!isset($cos->objects[$key]) && (int) $db->fetchOne('SELECT deleted FROM pm_cloud_speedtests WHERE id = ?', [$stt['id']])['deleted'] === 1, '测完删掉');
$db->execute("INSERT INTO pm_cloud_speedtests (license_id, device_id, object_key, created_at) VALUES (1, 'devX', 'pm/1/speedtest/old', ?)", [date('Y-m-d H:i:s', time() - 7200)]);
$cos->objects['pm/1/speedtest/old'] = ['size' => 1];
$svc->gc(1, 5);
check(!isset($cos->objects['pm/1/speedtest/old']), '没回报的一小时后补删');
$db->execute('DELETE FROM pm_cloud_speedtests');

// 离线新建项目：老储存端不放开；共享模板、权限、重名；建好前文件不下发；建好/合并到同名/拒收
$create = fn($in) => $svc->clientCreateProject($svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'), $in);
$db->execute("UPDATE storaged_acl_shares SET detail_json = ? WHERE share_id = 'sh1'", [json_encode(['categories' => ['图纸', '合同'], 'types' => ['住宅', '商业'], 'no_create' => false], JSON_UNESCAPED_UNICODE)]);
$db->execute("UPDATE storaged_acl_shares SET detail_json = ? WHERE share_id = 'sh2'", [json_encode(['categories' => ['图纸'], 'types' => []], JSON_UNESCAPED_UNICODE)]);
$db->execute("UPDATE storaged_licenses SET storage_version = 'CS1.0.20' WHERE id = 1");
fault(fn() => $create(['share_id' => 'sh1', 'name' => '三号楼', 'type' => '住宅']), 'UPGRADE_REQUIRED');
check($svc->clientStatus($svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'))['shares'][0]['can_create'] === false, '老储存端不显示新建');
$db->execute("UPDATE storaged_licenses SET storage_version = 'CS1.0.21' WHERE id = 1");
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
$st = $svc->clientStatus($svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'));
check($st['shares'][0]['can_create'] === true && $st['shares'][0]['types'] === ['住宅', '商业'] && $st['shares'][1]['can_create'] === false, '新建按钮按权限');
fault(fn() => $create(['share_id' => 'sh2', 'name' => '三号楼']), 'FORBIDDEN');
fault(fn() => $create(['share_id' => 'sh1', 'name' => '三号楼']), 'INVALID_INPUT');
fault(fn() => $create(['share_id' => 'sh1', 'name' => '三号楼', 'type' => '住宅', 'categories' => ['照片']]), 'INVALID_INPUT');
fault(fn() => $create(['share_id' => 'sh1', 'name' => '一号楼', 'type' => '住宅']), 'EXISTS');
$np = $create(['share_id' => 'sh1', 'name' => '三号楼', 'type' => '住宅', 'categories' => ['图纸']]);
check($np['pending'] && $np['categories'] === ['图纸'] && strlen($np['id']) === 16, '离线新建');
check($create(['share_id' => 'sh1', 'name' => '三号楼', 'type' => '住宅'])['id'] === $np['id'], '同一台重试拿回同一个');
$staged = function ($pid) use ($db) {
    $db->execute("INSERT INTO pm_cloud_files (license_id, op_id, role, state, share_id, project_id, category, name, size, sha256, object_key, part_size, ready_at) VALUES (1, ?, 'staged', 'ready', 'sh1', ?, '图纸', 'a.dwg', 1, ?, ?, 8, ?)",
        [op(), $pid, sha(), 'k' . op(), date('Y-m-d H:i:s')]);
    return (int) $db->pdo->lastInsertId();
};
$f1 = $staged($np['id']);
$sync = $svc->storageSync($lic, null);
check(count($sync['create_projects']) === 1 && $sync['create_projects'][0]['type'] === '住宅' && $sync['land'] === [], '先建项目、文件先不下发');
$svc->storageSync($lic, [['share_id' => 'sh1', 'project_id' => 'p1', 'name' => '一号楼', 'categories' => ['图纸', '合同']], ['share_id' => 'sh2', 'project_id' => 'p2', 'name' => '二号楼', 'categories' => ['图纸']]]);
check($db->fetchOne('SELECT COUNT(*) c FROM pm_cloud_projects WHERE project_id = ?', [$np['id']])['c'] == 1, '上报里没有也不删待建项目');
check($svc->storageProjectCreated($lic, ['project_id' => $np['id'], 'ok' => true])['state'] === 'created', '建好回执');
$sync = $svc->storageSync($lic, null);
check($sync['create_projects'] === [] && count($sync['land']) === 1 && $sync['land'][0]['file_id'] === $f1, '建好后下发接收');
$m = $create(['share_id' => 'sh1', 'name' => '四号楼', 'type' => '商业']);
$f2 = $staged($m['id']);
check($svc->storageProjectCreated($lic, ['project_id' => $m['id'], 'ok' => true, 'existing_id' => 'p1'])['state'] === 'merged', '本地已有同名');
check($db->fetchOne('SELECT project_id FROM pm_cloud_files WHERE id = ?', [$f2])['project_id'] === 'p1', '文件改投已有项目');
$r = $create(['share_id' => 'sh1', 'name' => '五号楼', 'type' => '商业']);
$f3 = $staged($r['id']);
check($svc->storageProjectCreated($lic, ['project_id' => $r['id'], 'ok' => false, 'reason' => '共享已删除'])['state'] === 'rejected', '建不了');
check($db->fetchOne('SELECT state FROM pm_cloud_files WHERE id = ?', [$f3])['state'] !== 'ready', '建不了时文件拒收');
$db->execute("UPDATE pm_cloud_files SET state = 'deleted'");
$db->execute("DELETE FROM pm_cloud_projects WHERE project_id NOT IN ('p1', 'p2')");

// 离线上传：20 MiB 分 3 块，传一半续传，op_id 重试不重复建
$op = op(); $sum = sha(); $size = 20 << 20;
$in = ['op_id' => $op, 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '结构/一层', 'name' => '平面.dwg', 'size' => $size, 'sha256' => $sum];
$r = $svc->clientUploadInit($ctx, $in);
check($r['part_size'] === 8 << 20 && $r['part_count'] === 3 && count($r['parts']) === 3, '分块规划');
check(strpos($r['parts'][0]['url'], 'partNumber=1') !== false && strpos($r['parts'][0]['url'], 'q-signature=') !== false, '预签名地址');
$fid = $r['file_id'];
$uid = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$fid])['cos_upload_id'];
$cos->putPart($uid, 1, 8 << 20);
fault(fn() => $svc->clientUploadComplete($ctx, $fid), 'UPLOAD_INCOMPLETE');
$r2 = $svc->clientUploadInit($ctx, $in);
check($r2['file_id'] === $fid && array_column($r2['parts'], 'n') === [2, 3], '续传只要没传的块');
check(count($cos->uploads) === 1, '重试不另建会话');
$cos->putPart($uid, 2, 8 << 20); $cos->putPart($uid, 3, 4 << 20);
check($svc->clientUploadComplete($ctx, $fid)['state'] === 'ready', '合并完成');
check($svc->clientUploadComplete($ctx, $fid)['state'] === 'ready', '重复 complete 幂等');
check($svc->clientUploadInit($ctx, $in)['done'] === true, '完成后再 init 直接返回完成');
check($svc->usedBytes(1) === $size, '用量计入');

// 离线浏览
$ls = $svc->clientList($ctx, ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '']);
check($ls['dirs'] === ['结构'] && $ls['files'] === [], '根目录只显示子目录');
$ls = $svc->clientList($ctx, ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '结构/一层']);
check(count($ls['files']) === 1 && $ls['files'][0]['pending'] && $ls['files'][0]['by'] === '小李', '待接收文件');
check($svc->clientUploadStates($ctx, [$op])[$op]['state'] === 'ready', '状态查询');

// 储存端领取、接收：非保留项目 → 删 COS 释放空间
$sync = $svc->storageSync($lic, null);
check(count($sync['land']) === 1 && $sync['land'][0]['rel_dir'] === '结构/一层' && $sync['land'][0]['sha256'] === $sum, '领取待接收');
fault(fn() => $svc->storageLanded($lic, ['file_id' => $fid, 'ok' => true, 'final_name' => '平面.dwg', 'sha256' => sha()]), 'INVALID_INPUT');
check($svc->storageLanded($lic, ['file_id' => $fid, 'ok' => true, 'final_name' => '平面 (2).dwg', 'sha256' => $sum])['state'] === 'landed', '接收');
check($svc->storageLanded($lic, ['file_id' => $fid, 'ok' => true, 'final_name' => '平面 (2).dwg', 'sha256' => $sum])['state'] === 'deleted', '回执重发幂等');
check($cos->objects === [] && $svc->usedBytes(1) === 0, 'COS 已删、空间释放');
$s = $svc->clientUploadStates($ctx, [$op])[$op];
check($s['state'] === 'landed' && $s['landed_name'] === '平面 (2).dwg', '用户端能看到另存名');
check($svc->storageSync($lic, null)['land'] === [], '接收后不再下发');

// 储存端拒收
$op2 = op();
$r = $svc->clientUploadInit($ctx, ['op_id' => $op2, 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '合同', 'name' => 'x.exe', 'size' => 5, 'sha256' => sha()]);
$u2 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u2, 1, 5); $svc->clientUploadComplete($ctx, $r['file_id']);
check($svc->storageLanded($lic, ['file_id' => $r['file_id'], 'ok' => false, 'reason' => '可执行文件不允许上传'])['state'] === 'rejected', '拒收');
$s = $svc->clientUploadStates($ctx, [$op2])[$op2];
check($s['state'] === 'rejected' && $s['note'] === '可执行文件不允许上传' && $cos->objects === [], '拒收原因可见、COS 已删');

// 云端保留：开启后离线上传接收时转为镜像，不删
$svc->setRetain(1, 'p1', true);
check($svc->storageSync($lic, null)['retain_projects'] === ['p1'], '下发保留项目');
$op3 = op(); $sum3 = sha();
$r = $svc->clientUploadInit($ctx, ['op_id' => $op3, 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '立面.dwg', 'size' => 100, 'sha256' => $sum3]);
$u3 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u3, 1, 100); $svc->clientUploadComplete($ctx, $r['file_id']);
check($svc->storageLanded($lic, ['file_id' => $r['file_id'], 'ok' => true, 'final_name' => '立面.dwg', 'sha256' => $sum3])['state'] === 'mirror', '转镜像');
$ml = $svc->storageMirrorList($lic, 'p1');
check(count($ml) === 1 && $ml[0]['name'] === '立面.dwg' && count($cos->objects) === 1, '镜像清单');
$ls = $svc->clientList($ctx, ['share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'rel_dir' => '']);
check($ls['retain'] && count($ls['files']) === 1 && !$ls['files'][0]['pending'], '镜像文件离线可下载');

// 储存端推镜像：同路径新版替换旧版
$op4 = op(); $sum4 = sha();
fault(fn() => $svc->storageMirrorInit($lic, ['op_id' => op(), 'share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'name' => 'a', 'size' => 1, 'sha256' => sha()]), 'INVALID_INPUT');
$r = $svc->storageMirrorInit($lic, ['op_id' => $op4, 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '立面.dwg', 'size' => 200, 'sha256' => $sum4]);
$u4 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u4, 1, 200);
$svc->storageMirrorComplete($lic, $r['file_id']);
$ml = $svc->storageMirrorList($lic, 'p1');
check(count($ml) === 1 && $ml[0]['sha256'] === $sum4, '新版替换旧版');
$svc->gc(1);
check(count($cos->objects) === 1 && $svc->usedBytes(1) === 200, '旧版已从 COS 删除');

// 本地删除 → 撤镜像；关闭保留 → 全删
$svc->storageMirrorDrop($lic, [$ml[0]['file_id']]);
check($svc->storageMirrorList($lic, 'p1') === [] && $cos->objects === [], '撤镜像');
$r = $svc->storageMirrorInit($lic, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '半截.dwg', 'size' => 10, 'sha256' => sha()]);
$u7 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u7, 1, 10);
$svc->setRetain(1, 'p1', false);
check($svc->storageSync($lic, null)['retain_projects'] === [], '关闭保留');
check($cos->uploads === [] && $svc->usedBytes(1) === 0, '关闭保留时没传完的分块会话也取消');

// 合并的同时被关闭保留：刚合出的对象也要删掉
$svc->setRetain(1, 'p1', true);
$r = $svc->storageMirrorInit($lic, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '赛跑.dwg', 'size' => 10, 'sha256' => sha()]);
$row8 = $db->fetchOne('SELECT * FROM pm_cloud_files WHERE id = ?', [$r['file_id']]);
$cos->putPart($row8['cos_upload_id'], 1, 10);
$cos->onComplete = function () use ($svc) { $svc->setRetain(1, 'p1', false); };
fault(fn() => $svc->storageMirrorComplete($lic, $r['file_id']), 'UPLOAD_EXPIRED');
$svc->gc(1);
check($cos->objects === [] && $svc->usedBytes(1) === 0, '取消后合出的对象已删');

// 项目在储存端删除：镜像随之清
$svc->setRetain(1, 'p2', true);
$r = $svc->storageMirrorInit($lic, ['op_id' => op(), 'share_id' => 'sh2', 'project_id' => 'p2', 'category' => '图纸', 'name' => 'b', 'size' => 3, 'sha256' => sha()]);
$u5 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u5, 1, 3); $svc->storageMirrorComplete($lic, $r['file_id']);
$svc->storageSync($lic, [['share_id' => 'sh1', 'project_id' => 'p1', 'name' => '一号楼', 'categories' => ['图纸', '合同']]]);
check($cos->objects === [] && $db->fetchOne("SELECT COUNT(*) c FROM pm_cloud_projects WHERE project_id = 'p2'")['c'] == 0, '项目删除后镜像清掉');

// 超时没传完的分块上传被取消
$r = $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => 'stale', 'size' => 9, 'sha256' => sha()]);
$db->execute('UPDATE pm_cloud_files SET created_at = ? WHERE id = ?', [date('Y-m-d H:i:s', time() - 80 * 3600), $r['file_id']]);
$svc->gc(1);
check($cos->uploads === [] && $svc->usedBytes(1) === 0, '超时会话已取消');

// 下载权限：只读共享能下；别人的待接收文件要有下载权限
$db->execute("UPDATE storaged_acl_devices SET perms_json = ? WHERE device_id = 'devLi'", [json_encode(['sh1' => ['upload' => true]])]);
$ctx = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
$op6 = op();
$r = $svc->clientUploadInit($ctx, ['op_id' => $op6, 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => 'mine.txt', 'size' => 4, 'sha256' => sha()]);
$u6 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u6, 1, 4); $svc->clientUploadComplete($ctx, $r['file_id']);
check($svc->clientDownloadRow($ctx, $r['file_id'])['name'] === 'mine.txt', '自己传的没下载权限也能取回');
$db->execute("UPDATE pm_cloud_files SET device_id = 'other' WHERE id = ?", [$r['file_id']]);
fault(fn() => $svc->clientDownloadRow($ctx, $r['file_id']), 'FORBIDDEN');

// 网站上撤销/改权限，储存端还没执行：云端立即按新权限
$db->execute("UPDATE storaged_acl_devices SET perms_json = ? WHERE device_id = 'devLi'", [json_encode(['sh1' => ['download' => true, 'upload' => true], 'sh2' => ['download' => true]])]);
$db->execute("INSERT INTO storaged_acl_commands(license_id, device_id, action, payload_json) VALUES (1, 'devLi', 'set_perms', ?)", [json_encode(['perms' => ['sh1' => ['download' => true, 'upload' => true, 'delete' => true]]])]);
$ctx = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
check(!empty($ctx['perms']['sh1']['upload']) && empty($ctx['perms']['sh1']['delete']) && empty($ctx['perms']['sh2']['download']), '待执行改权限只收紧');
check(count($svc->clientStatus($ctx)['shares']) === 1, '收掉的共享看不到');
$db->execute("INSERT INTO storaged_acl_commands(license_id, device_id, action, payload_json) VALUES (1, 'devLi', 'revoke', '{}')");
fault(fn() => $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'), 'FORBIDDEN');
$db->execute("UPDATE storaged_acl_commands SET status = 'applied'");
check(count($svc->clientStatus($svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'))['shares']) === 2, '指令执行完按快照');

// ---- 会员：名单外的机主按会员算。Ultra 20G；过期 30 天内只读可取回；30～90 天付费解锁；满 90 天删光
$db->execute("INSERT INTO membership_tiers(tier, name, cloud_gb) VALUES ('pro', 'Pro', 0), ('ultra', 'Ultra', 20)");
$db->execute("UPDATE settings SET value = ? WHERE `key` = 'project_cloud'", [json_encode(array_merge($svc->stored(), ['allow_users' => '']))]);
$db->execute("UPDATE storaged_acl_commands SET status = 'applied'");
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
check($svc->access($lic)['mode'] === 'none', '名单外又不是会员：没开通');
$db->execute("INSERT INTO memberships(user_id, tier, started_at, expires_at) VALUES (7, 'ultra', ?, ?)", [date('Y-m-d H:i:s'), date('Y-m-d H:i:s', time() + 86400)]);
$a = $svc->access($lic);
check($a['mode'] === 'member' && $a['quota'] === 20 << 30 && $a['upload'], 'Ultra 自动开通 20G');
$ctx = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
$r = $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => '会员.dwg', 'size' => 7, 'sha256' => sha()]);
$u9 = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($u9, 1, 7); $svc->clientUploadComplete($ctx, $r['file_id']); $memberFile = $r['file_id'];
$svc->setRetain(1, 'p1', true);

// ---- 云端流量：储存端在线时主动上传才计；Ultra 每月送；不够要买流量包；收回计下载流量
$traffic = new App\Services\ProjectCloudTraffic($db);
$up = fn($size, $via) => $svc->clientUploadInit($svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi'), ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => 't' . op() . '.dwg', 'size' => $size, 'sha256' => sha(), 'via' => $via]);
$db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE id = 1', [date('Y-m-d H:i:s')]);
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
$ctx = $svc->clientContext($li, '0123456789abcdef0123456789abcdef', 'devLi');
fault(fn() => $up(5, "manual"), "ONLINE_CLOUD_OFF");
$r = $up(5, 'fallback');
check((int) $db->fetchOne('SELECT metered FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['metered'] === 0, '连不上储存端自动转云端不计流量');
$db->execute("UPDATE membership_tiers SET cloud_up_gb = 0, cloud_down_gb = 0 WHERE tier = 'ultra'");
$traffic->saveSetting(['online_enabled' => 1, 'plans' => [['key' => 't50', 'up_gb' => 50, 'down_gb' => 50, 'price' => '10', 'active' => 0], ['key' => '', 'up_gb' => 1, 'down_gb' => 1, 'price' => '3', 'active' => 1]]]);
fault(fn() => $up(5, 'manual'), 'TRAFFIC_EXCEEDED');
$db->execute("UPDATE membership_tiers SET cloud_up_gb = 10, cloud_down_gb = 0 WHERE tier = 'ultra'");
$traffic->saveSetting(['online_enabled' => 1, 'plans' => [['key' => 't50', 'up_gb' => 50, 'down_gb' => 50, 'price' => '10', 'active' => 0], ['key' => 't1_1', 'up_gb' => 1, 'down_gb' => 1, 'price' => '3', 'active' => 1]]]);
$tv = $traffic->view($lic);
check($tv['tier'] === 'ultra' && $tv['free_up_gb'] === 10 && $tv['up_total'] === 10 << 30 && $tv['down_total'] === 0 && $tv['online_enabled'], '按会员等级赠送（后台会员里设）');
$r = $up(300, 'manual');
$um = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$r['file_id']])['cos_upload_id'];
$cos->putPart($um, 1, 300); $svc->clientUploadComplete($ctx, $r['file_id']); $meteredFile = $r['file_id'];
check($traffic->used(1)['up'] === 300, '在线主动上传计上传流量');
check(!in_array($meteredFile, array_column($svc->storageSync($lic, null)['land'], 'file_id'), true), '下载流量不够先不收回');
check(isset($svc->clientStatus($ctx)['traffic']['up_left']), '用户端能看到剩余流量');
fault(fn() => $traffic->buy($lic, 8, 't1_1', false), 'FORBIDDEN');
$db->execute('UPDATE users SET balance = 5 WHERE id = 7');
$traffic->buy($lic, 7, 't1_1', true);
check((float) $db->fetchOne('SELECT balance FROM users WHERE id = 7')['balance'] === 2.0 && $traffic->allowance($lic)['down'] === 1 << 30, '买流量包扣钱、加额度');
fault(fn() => $traffic->buy($lic, 7, 't1_1', false), 'BALANCE_INSUFFICIENT');
check(in_array($meteredFile, array_column($svc->storageSync($lic, null)['land'], 'file_id'), true), '买了下载流量就收回');
$svc->storageLanded($lic, ['file_id' => $meteredFile, 'ok' => true, 'final_name' => 'x.dwg', 'sha256' => $db->fetchOne('SELECT sha256 FROM pm_cloud_files WHERE id = ?', [$meteredFile])['sha256']]);
check($traffic->used(1)['down'] === 300, '收回计下载流量');
// 下月 1 号自动续费：余额不够就停并通知
$db->execute("UPDATE pm_cloud_traffic_subs SET month = ?", [date('Y-m', strtotime('-1 month', strtotime(date('Y-m-01'))))]);
check($traffic->renewAll() === ['renewed' => 0, 'stopped' => 1], '余额不够不续');
$db->execute("UPDATE pm_cloud_traffic_subs SET renewed = 0"); $db->execute('UPDATE users SET balance = 10 WHERE id = 7');
check($traffic->renewAll()['renewed'] === 1 && $traffic->allowance($lic)['down'] === 1 << 30 && $traffic->renewAll()['renewed'] === 0, '自动续费一次');
$db->execute("DELETE FROM pm_cloud_traffic_subs");
$db->execute("UPDATE pm_cloud_files SET state = 'deleting' WHERE id <> ? AND state IN ('ready','deleting','uploading')", [$memberFile]);
$svc->gc(1, 100);
$db->execute("UPDATE membership_tiers SET cloud_up_gb = 10, cloud_down_gb = 10 WHERE tier = 'ultra'");
$traffic->saveSetting(['online_enabled' => 0, 'plans' => [['key' => 't50', 'up_gb' => 50, 'down_gb' => 50, 'price' => '10', 'active' => 0], ['key' => 't1_1', 'up_gb' => 1, 'down_gb' => 1, 'price' => '3', 'active' => 1]]]);
$db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE id = 1', [date('Y-m-d H:i:s', time() - 600)]);
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');

// ---- 云端扩容套餐：只有 Ultra 能买、和 20G 叠加；连续订阅开通需余额 ≥ 3 个月
$plans = new App\Services\ProjectCloudPlans($db);
$bal = fn() => (float) $db->fetchOne('SELECT balance FROM users WHERE id = 7')['balance'];
$db->execute('UPDATE users SET balance = 60 WHERE id = 7');
fault(fn() => $plans->buy($lic, 8, 'p100', true), 'FORBIDDEN');
fault(fn() => $plans->buy($lic, 7, 'p100', true), 'BALANCE_INSUFFICIENT'); // 60 < 63
check($bal() === 60.0, '没开成不扣钱');
$r = $plans->buy($lic, 7, 'p100', false);
check($r['charged'] === '30.00' && $bal() === 30.0, '单月按原价 30');
check($svc->access($lic)['quota'] === 120 << 30, 'Ultra 20G + 100G 叠加');
$db->execute('UPDATE users SET balance = 400 WHERE id = 7');
$r = $plans->buy($lic, 7, 'p100', true);
check($r['charged'] === '0.00' && strpos($r['message'], '连续订阅') !== false, '单月改连续订阅本期不收钱');
fault(fn() => $plans->buy($lic, 7, 'p100', true), 'INVALID_INPUT');
// 升级：本期还剩一半，补 (100-30)×0.5 = 35
$db->execute('UPDATE pm_cloud_subs SET period_start = ?, period_end = ?', [date('Y-m-d H:i:s', time() - 15 * 86400), date('Y-m-d H:i:s', time() + 15 * 86400)]);
$r = $plans->buy($lic, 7, 'p700', true);
check(abs((float) $r['charged'] - 35) < 0.01 && $svc->access($lic)['quota'] === 720 << 30, '升级补差价、立即 720G');
// 预约降级：下次续费时换 100G
$plans->buy($lic, 7, 'p100', true);
check($plans->current(1)['next_plan'] === 'p100' && $svc->access($lic)['quota'] === 720 << 30, '降级预约到下次续费');
// 到期续扣：按 100G 订阅价 21
$before = $bal();
$db->execute('UPDATE pm_cloud_subs SET period_end = ?', [date('Y-m-d H:i:s', time() - 60)]);
$out = $plans->renewAll();
check($out['renewed'] === 1 && abs($before - 21 - $bal()) < 0.01 && $plans->current(1)['gb'] == 100, '续费扣 21、换成 100G');
// 余额不足：宽限 3 天保留容量，宽限过后结束
$db->execute('UPDATE users SET balance = 5 WHERE id = 7');
$db->execute('UPDATE pm_cloud_subs SET period_end = ?', [date('Y-m-d H:i:s', time() - 60)]);
check($plans->renewAll()['failed'] === 1 && $plans->current(1)['status'] === 'grace', '扣费失败进宽限');
check($svc->access($lic)['quota'] === 120 << 30, '宽限期容量保留');
check($plans->renewAll()['failed'] === 1, '宽限期重试不重复通知');
check($db->fetchOne("SELECT COUNT(*) c FROM notifications WHERE user_id = 7 AND message LIKE '%扣款失败%'")['c'] == 1, '扣款失败只通知一次');
$db->execute('UPDATE pm_cloud_subs SET grace_until = ?', [date('Y-m-d H:i:s', time() - 1)]);
check($plans->renewAll()['ended'] === 1 && $plans->current(1) === null && $svc->access($lic)['quota'] === 20 << 30, '宽限过后结束，回到 20G');
// 到期前 3 天余额不够提醒；取消自动续费
$db->execute('UPDATE users SET balance = 400 WHERE id = 7');
$plans->buy($lic, 7, 'p100', true);
$db->execute('UPDATE users SET balance = 1 WHERE id = 7');
$db->execute('UPDATE pm_cloud_subs SET period_end = ? WHERE status = ?', [date('Y-m-d H:i:s', time() + 86400), 'active']);
check($plans->renewAll()['reminded'] === 1 && $plans->renewAll()['reminded'] === 0, '余额不足提前提醒一次');
check(strpos($plans->cancel($lic, 7)['message'], '已取消自动续费') === 0 && !$plans->current(1)['auto_renew'], '取消自动续费');
$v = $plans->view($lic);
check($v['can_buy'] && count($v['plans']) === 2 && $v['plans'][1]['min_balance'] === '300.00', '套餐展示');
$db->execute("UPDATE pm_cloud_subs SET status = 'ended'");

// 后台改套餐：改价、停售、新增；不能删已有、不能全停、容量不能重复
fault(fn() => $plans->savePlans([['key' => 'p100', 'gb' => 100, 'month_price' => '30', 'sub_price' => '21', 'active' => 1]]), 'INVALID_INPUT');
fault(fn() => $plans->savePlans([['key' => 'p100', 'gb' => 100, 'month_price' => '30', 'sub_price' => '0', 'active' => 1], ['key' => 'p700', 'gb' => 700, 'month_price' => '168', 'sub_price' => '100', 'active' => 1]]), 'INVALID_INPUT');
fault(fn() => $plans->savePlans([['key' => 'p100', 'gb' => 100, 'month_price' => '30', 'sub_price' => '21'], ['key' => 'p700', 'gb' => 700, 'month_price' => '168', 'sub_price' => '100']]), 'INVALID_INPUT');
fault(fn() => $plans->savePlans([['key' => 'p100', 'gb' => 100, 'month_price' => '30', 'sub_price' => '21', 'active' => 1], ['key' => 'p700', 'gb' => 100, 'month_price' => '168', 'sub_price' => '100', 'active' => 1]]), 'INVALID_INPUT');
$plans->savePlans([
    ['key' => 'p100', 'gb' => 100, 'month_price' => '32', 'sub_price' => '19.9', 'active' => 1],
    ['key' => 'p700', 'gb' => 700, 'month_price' => '168', 'sub_price' => '100'],
    ['key' => '', 'gb' => 300, 'month_price' => '80', 'sub_price' => '50', 'active' => 1],
    ['key' => '', 'gb' => '', 'month_price' => '', 'sub_price' => ''],
]);
$open = array_column($plans->view($lic)['plans'], 'sub_price', 'key');
check($open === ['p100' => '19.90', 'p300' => '50.00'], '改价、停售 700、新增 300：' . json_encode($open));
check(isset($plans->plans(true)['p700']) && !$plans->plans(true)['p700']['active'], '停售的保留用于续费');
fault(fn() => $plans->buy($lic, 7, 'p700', false), 'INVALID_INPUT');
$plans->savePlans([
    ['key' => 'p100', 'gb' => 100, 'month_price' => '30', 'sub_price' => '21', 'active' => 1],
    ['key' => 'p300', 'gb' => 300, 'month_price' => '80', 'sub_price' => '50'],
    ['key' => 'p700', 'gb' => 700, 'month_price' => '168', 'sub_price' => '100', 'active' => 1],
]);

// 过期 10 天：只读，可免费取回，不再下发镜像
$exp = time() - 10 * 86400;
$db->execute("UPDATE memberships SET expires_at = ? WHERE user_id = 7", [date('Y-m-d H:i:s', $exp)]);
$db->execute("UPDATE pm_cloud_accounts SET member_seen_at = ? WHERE license_id = 1", [date('Y-m-d H:i:s', $exp - 3600)]);
$a = $svc->access($lic);
check($a['mode'] === 'grace' && !$a['upload'] && $a['download'] && strpos($a['notice'], '不能再上传') !== false, '过期 30 天内只读');
fault(fn() => $svc->clientUploadInit($ctx, ['op_id' => op(), 'share_id' => 'sh1', 'project_id' => 'p1', 'category' => '图纸', 'name' => 'x', 'size' => 1, 'sha256' => sha()]), 'CLOUD_READONLY');
check($svc->clientDownloadRow($ctx, $memberFile)['name'] === '会员.dwg', '过期 30 天内能下载');
$sync = $svc->storageSync($lic, null);
check($sync['retain_projects'] === [] && in_array($memberFile, array_column($sync['land'], 'file_id')), '只读期不推镜像、照常收回');
$svc->setRetain(1, 'p1', false);
fault(fn() => $svc->setRetain(1, 'p1', true), 'CLOUD_READONLY');
$svc->setRetain(1, 'p1', false);

// 过期 40 天：没解锁不能下载、不领取；解锁扣费后能下载
$exp = time() - 40 * 86400;
$db->execute("UPDATE memberships SET expires_at = ? WHERE user_id = 7", [date('Y-m-d H:i:s', $exp)]);
$db->execute("UPDATE pm_cloud_accounts SET member_seen_at = ? WHERE license_id = 1", [date('Y-m-d H:i:s', $exp - 3600)]);
$a = $svc->access($lic);
check($a['mode'] === 'paid' && !$a['download'], '30～90 天需解锁');
fault(fn() => $svc->clientDownloadRow($ctx, $memberFile), 'CLOUD_LOCKED');
check($svc->storageSync($lic, null)['land'] === [], '没解锁不领取');
fault(fn() => $svc->unlock($lic, 7), 'BALANCE_INSUFFICIENT');
fault(fn() => $svc->unlock($lic, 8), 'FORBIDDEN');
$db->execute('UPDATE users SET balance = 50 WHERE id = 7');
$u = $svc->unlock($lic, 7);
check($u['fee'] === '10.00' && (float) $db->fetchOne('SELECT balance FROM users WHERE id = 7')['balance'] === 40.0, '解锁扣 10 元');
check($db->fetchOne("SELECT COUNT(*) c FROM transactions WHERE user_id = 7 AND description LIKE '%取回解锁%'")['c'] == 1, '记一笔消费');
check($svc->clientDownloadRow($ctx, $memberFile)['id'] == $memberFile, '解锁后能下载');
fault(fn() => $svc->unlock($lic, 7), 'INVALID_INPUT');

// 续费会员：恢复，解锁清掉
$db->execute("UPDATE memberships SET expires_at = ? WHERE user_id = 7", [date('Y-m-d H:i:s', time() + 86400)]);
check($svc->access($lic)['mode'] === 'member', '续费后恢复');
check($db->fetchOne('SELECT unlock_until FROM pm_cloud_accounts WHERE license_id = 1')['unlock_until'] === null, '续费后解锁记录清掉');

// 过期满 90 天：删光，云端保留关掉，之后就是没开通
$exp = time() - 91 * 86400;
$db->execute("UPDATE memberships SET expires_at = ? WHERE user_id = 7", [date('Y-m-d H:i:s', $exp)]);
$db->execute("UPDATE pm_cloud_accounts SET member_seen_at = ? WHERE license_id = 1", [date('Y-m-d H:i:s', $exp)]);
check($svc->sweep()['licenses'] >= 1, '定时清理');
check($svc->access($lic)['mode'] === 'none', '满 90 天关闭');
check($cos->objects === [] && $svc->usedBytes(1) === 0, '满 90 天云端删光');
check($db->fetchOne('SELECT COUNT(*) c FROM pm_cloud_projects WHERE license_id = 1 AND retain = 1')['c'] == 0, '云端保留全关');

// 签名格式（仅使用合成测试凭据）
$c = new CosClient('examplebucket-1250000000', 'ap-beijing', 'AKID' . str_repeat('T', 16), str_repeat('test', 8));
$a = $c->sign('PUT', '/exampleobject', [], ['host' => 'examplebucket-1250000000.cos.ap-beijing.myqcloud.com']);
check(preg_match('/^q-sign-algorithm=sha1&q-ak=AKID\w+&q-sign-time=\d+;\d+&q-key-time=\d+;\d+&q-header-list=host&q-url-param-list=&q-signature=[0-9a-f]{40}$/', $a) === 1, '签名串格式');

echo "project_cloud_service_test OK\n";
