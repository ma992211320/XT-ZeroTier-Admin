<?php
// 扫描共享首次同步：按储存端的调用顺序走一遍（begin → init / complete → entries → commit）。
// 重点：同步中途回收（储存端重启、目录在同步期间变化都会重来）时，上传完的文件要能复用而不是重传，
// 没传完的分块上传照旧回收；源目录里已经没有的文件等发布、关闭共享时再回收。
// SQLite 内存库 + 内存假 COS，不碰真实数据库和存储桶。
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
define('CONFIG_DIR', sys_get_temp_dir() . '/pmscan-test-' . bin2hex(random_bytes(4)));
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

class ScanTestDb {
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
    public $objects = [], $uploads = [];
    public function __construct() { parent::__construct('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret'); }
    public function initMultipart($key) { $id = 'u' . count($this->uploads); $this->uploads[$id] = ['key' => $key, 'parts' => []]; return $id; }
    public function putPart($id, $n, $size) { $this->uploads[$id]['parts'][$n] = ['etag' . $n, $size]; }
    public function listParts($key, $id) { return isset($this->uploads[$id]) ? $this->uploads[$id]['parts'] : null; }
    public function completeMultipart($key, $id, array $parts) { $this->objects[$key] = array_sum(array_map(fn($p) => $p[1], $parts)); unset($this->uploads[$id]); }
    public function abortMultipart($key, $id) { unset($this->uploads[$id]); }
    public function head($key) { return $this->objects[$key] ?? null; }
    public function delete($key) { unset($this->objects[$key]); }
}

function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }

$db = new ScanTestDb();
$db->execute("INSERT INTO users(id, username, email) VALUES (7, 'boss', 'b@example.test')");
$db->execute("INSERT INTO storaged_licenses(id, user_id, status, expires_at, install_id, machine_name) VALUES (1, 7, 'active', '2099-01-01 00:00:00', '0123456789abcdef0123456789abcdef', '专机')");
$db->execute("INSERT INTO storaged_acl_shares(license_id, share_id, name, kind, sort) VALUES (1, 'sc1', '档案扫描', 'scan', 0)");
$svc = new ProjectCloudService($db);
$svc->saveConfig(['bucket' => 'test-1250000000', 'region' => 'ap-guangzhou', 'secret_id' => ('AKID' . str_repeat('T', 16)), 'secret_key' => str_repeat('test', 8), 'quota_gb' => 1, 'enabled' => 1, 'allow_users' => 'boss']);
// 必须在 saveConfig 之后注入：它会清掉缓存的 COS 客户端，顺序反了就会用假凭据去连真的 COS
$cos = new FakeCos();
(new ReflectionProperty(ProjectCloudService::class, 'cos'))->setValue($svc, $cos);
check((new ReflectionProperty(ProjectCloudService::class, 'cos'))->getValue($svc) === $cos, '注入的是假 COS');
$lic = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
$svc->scanRetain($lic, ['share_id' => 'sc1', 'on' => true]);

$begin = fn(array $extra = []) => $svc->scanBegin($lic, array_merge(['share_id' => 'sc1', 'source_identity' => 'D:/scans'], $extra))['snapshot'];
$expected = fn() => (int) $db->fetchOne("SELECT expected_files FROM pm_scan_shares WHERE share_id = 'sc1'")['expected_files'];
$init = fn($rev, $path, $size, $sha) => $svc->scanInit($lic, ['share_id' => 'sc1', 'snapshot' => $rev, 'op_id' => bin2hex(random_bytes(16)), 'rel_dir' => '', 'name' => $path, 'size' => $size, 'sha256' => $sha]);
/** 像储存端那样把一个文件传完；网站说已经有了（done）就直接用返回的 file_id */
$upload = function ($rev, $path, $size, $sha) use ($svc, $db, $cos, $init, $lic) {
    $p = $init($rev, $path, $size, $sha);
    if ($p['done']) { return $p; }
    $uid = $db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id = ?', [$p['file_id']])['cos_upload_id'];
    foreach ($p['parts'] as $part) { $cos->putPart($uid, $part['n'], min($p['part_size'], $size - $p['part_size'] * ($part['n'] - 1))); }
    $svc->scanComplete($lic, ['share_id' => 'sc1', 'snapshot' => $rev, 'file_id' => $p['file_id']]);
    return $p;
};
$state = fn($id) => $db->fetchOne('SELECT state, note FROM pm_cloud_files WHERE id = ?', [$id]);
$entries = fn($rev, array $files) => $svc->scanEntries($lic, ['share_id' => 'sc1', 'snapshot' => $rev, 'entries' => array_map(fn($path, $id) => ['path' => $path, 'is_dir' => false, 'mtime' => 1700000000, 'file_id' => $id], array_keys($files), $files)]);

// ---- 第一轮：a.pdf 传完，b.pdf 传了一半就中断（没 complete），没有发布
$rev1 = $begin(['file_count' => 3]);
check($expected() === 3, '新版储存端报的文件总数存下来给网页端显示进度');
foreach ([['file_count' => -1], ['file_count' => 'many'], ['file_count' => 2.5], []] as $bad) {
    $svc->scanBegin($lic, array_merge(['share_id' => 'sc1', 'source_identity' => 'D:/scans'], $bad));
    check($expected() === 0, '没报或不合法的总数按 0：' . json_encode($bad));
}
$rev1 = $begin(['file_count' => 3]);
$a = $upload($rev1, 'a.pdf', 1000, hash('sha256', 'a'));
$planB = $init($rev1, 'b.pdf', 2000, hash('sha256', 'b'));
check(!$planB['done'] && $state($planB['file_id'])['state'] === 'uploading', 'b.pdf 传了一半');
$entries($rev1, ['a.pdf' => $a['file_id']]);
check((int) $db->fetchOne("SELECT COUNT(*) n FROM pm_cloud_files WHERE role = 'scan' AND state = 'ready'")['n'] === 1, '第一轮只有 a.pdf 传完');

// ---- 第二轮：重来。a.pdf 要原样复用（不开新的分块会话），没传完的 b.pdf 回收
$rev2 = $begin();
check($rev2 !== $rev1 && $state($a['file_id'])['state'] === 'ready', '重来后上传完的 a.pdf 仍可复用，不该被回收');
check($state($planB['file_id'])['state'] === 'deleting', '没传完的 b.pdf 回收');
$svc->gc(1);
check($state($planB['file_id'])['state'] === 'deleted' && $cos->uploads === [], '回收后分块会话取消');
$sessions = count($cos->uploads);
$a2 = $upload($rev2, 'a.pdf', 1000, hash('sha256', 'a'));
check($a2['done'] && $a2['file_id'] === $a['file_id'] && count($cos->uploads) === $sessions && count($cos->objects) === 1, 'a.pdf 直接复用，没有重传');
check($init($rev2, 'a.pdf', 1000, hash('sha256', 'changed'))['done'] === false, '内容变了就得重传');
$c = $upload($rev2, 'c.pdf', 3000, hash('sha256', 'c'));
$entries($rev2, ['a.pdf' => $a['file_id'], 'c.pdf' => $c['file_id']]);
check($svc->scanCommit($lic, ['share_id' => 'sc1', 'snapshot' => $rev2, 'entry_count' => 2])['published'] === true, '第二轮发布');
check($state($a['file_id'])['state'] === 'ready' && $state($c['file_id'])['state'] === 'ready', '发布后 a.pdf、c.pdf 都在');

// ---- 已发布之后源目录里删掉了 a.pdf：再次同步，发布时才回收 a.pdf
$rev3 = $begin();
check($state($a['file_id'])['state'] === 'ready', '开始同步时不回收，哪怕它已不在源目录里');
$entries($rev3, ['c.pdf' => $c['file_id']]);
$svc->scanCommit($lic, ['share_id' => 'sc1', 'snapshot' => $rev3, 'entry_count' => 1]);
check($state($a['file_id'])['state'] === 'deleting' && $state($c['file_id'])['state'] === 'ready', '发布后回收源目录里已经没有的 a.pdf');

// ---- 关闭扫描共享：全部回收
$svc->scanRetain($lic, ['share_id' => 'sc1', 'on' => false]);
check($state($c['file_id'])['state'] === 'deleting' && (int) $db->fetchOne("SELECT COUNT(*) n FROM pm_scan_shares WHERE share_id = 'sc1'")['n'] === 0, '关闭后回收并清掉记录');
$svc->gc(1);
check($cos->objects === [] && $cos->uploads === [], '对象全删干净');

// ---- 批量核对：重来的一轮不读文件。上一轮没跑完的草稿记录留一代，按路径、大小、修改时间核对，对得上的直接沿用 file_id
$svc->scanRetain($lic, ['share_id' => 'sc1', 'on' => true]);
$beginFull = fn() => $svc->scanBegin($lic, ['share_id' => 'sc1', 'source_identity' => 'D:/scans']);
$reuse = fn($rev, $prev, array $files) => $svc->scanReuse($lic, ['share_id' => 'sc1', 'snapshot' => $rev, 'previous' => $prev, 'entries' => $files]);
$reject = function (callable $fn, $code, $message) {
    try { $fn(); } catch (DesktopApiException $e) { check($e->errorCode === $code, $message . '（实际 ' . $e->errorCode . '）'); return; }
    throw new RuntimeException($message . '：没有拒绝');
};
$inSnap = fn($rev) => (int) $db->fetchOne('SELECT COUNT(*) n FROM pm_scan_entries WHERE snapshot = ?', [$rev])['n'];
$T = 1700000000;
$q = fn(array $f) => ['path' => $f[0], 'size' => $f[1], 'mtime' => $f[2]];

$s1 = $beginFull()['snapshot'];
$ra = $upload($s1, 'a.pdf', 1000, hash('sha256', 'a'));
$rb = $upload($s1, 'b.pdf', 2000, hash('sha256', 'b'));
$rc = $upload($s1, 'c.pdf', 3000, hash('sha256', 'c'));   // 传完了，但这一轮在登记它之前就断了
$entries($s1, ['a.pdf' => $ra['file_id'], 'b.pdf' => $rb['file_id']]);

$s2 = $beginFull();
check($s2['previous'] === $s1 && $inSnap($s1) === 2, '重来时留下上一轮的记录，响应里说明是哪一代');
$ids = $reuse($s2['snapshot'], $s1, [$q(['a.pdf', 1000, $T]), $q(['b.pdf', 2000, $T + 1]), $q(['b.pdf', 2500, $T]), $q(['c.pdf', 3000, $T]), $q(['zz.pdf', 1, $T])])['file_ids'];
check($ids === [$ra['file_id'], 0, 0, 0, 0], '只沿用路径、大小、修改时间都对得上的：' . json_encode($ids));
$db->execute("UPDATE pm_cloud_files SET state='deleting' WHERE id = ?", [$ra['file_id']]);
check($reuse($s2['snapshot'], $s1, [$q(['a.pdf', 1000, $T])])['file_ids'] === [0], '文件已经不是可用状态就不能沿用');
$db->execute("UPDATE pm_cloud_files SET state='ready' WHERE id = ?", [$ra['file_id']]);
$many = [$q(['a.pdf', 1000, $T])];
for ($i = 0; $i < 299; $i++) { $many[] = $q(["x/$i.pdf", 1, $T]); }
$many[] = $q(['b.pdf', 2000, $T]);   // 第 301 个，落在下一块里
$ids = $reuse($s2['snapshot'], $s1, $many)['file_ids'];
check(count($ids) === 301 && $ids[0] === $ra['file_id'] && $ids[300] === $rb['file_id'] && array_sum($ids) === $ra['file_id'] + $rb['file_id'], '一批里超过 200 个路径时分块查');
$reject(fn() => $reuse($s2['snapshot'], $s2['snapshot'], [$q(['a.pdf', 1000, $T])]), 'INVALID_INPUT', 'previous 不能是当前这一轮');
$reject(fn() => $reuse($s2['snapshot'], 'nothex', [$q(['a.pdf', 1000, $T])]), 'INVALID_INPUT', 'previous 格式不对');
$reject(fn() => $reuse($s1, str_repeat('a', 32), [$q(['a.pdf', 1000, $T])]), 'SCAN_CHANGED', 'snapshot 不是当前草稿');
$reject(fn() => $reuse($s2['snapshot'], $s1, []), 'INVALID_INPUT', '空批次');
$reject(fn() => $reuse($s2['snapshot'], $s1, array_fill(0, 501, $q(['a.pdf', 1, $T]))), 'INVALID_INPUT', '超过 500');
$reject(fn() => $reuse($s2['snapshot'], $s1, [['path' => 'a.pdf', 'size' => 'x', 'mtime' => $T]]), 'INVALID_INPUT', '大小不是整数');
$reject(fn() => $reuse($s2['snapshot'], $s1, [['path' => '../x', 'size' => 1, 'mtime' => $T]]), 'INVALID_INPUT', '路径不合法');
check($inSnap($s2['snapshot']) === 0, '核对不写任何记录');

$entries($s2['snapshot'], ['a.pdf' => $ra['file_id'], 'b.pdf' => $rb['file_id'], 'c.pdf' => $rc['file_id']]);
check($inSnap($s2['snapshot']) === 3, '沿用来的 file_id 可以直接登记');
$svc->scanCommit($lic, ['share_id' => 'sc1', 'snapshot' => $s2['snapshot'], 'entry_count' => 3]);
check($inSnap($s1) === 0, '发布时把留下的那一代删掉');
$s3 = $beginFull();
check($s3['previous'] === '', '上一轮已经发布，没有留给核对的上一代');
$entries($s3['snapshot'], ['a.pdf' => $ra['file_id']]);
// CS1.0.54 已登记草稿后重启。网站完成 begin 但响应丢失，客户端没能在这份新草稿写入任何一条。
$active = $s2['snapshot'];
$download = ['license' => $lic, 'perms' => ['sc1' => ['download' => true]]];
$denied = ['license' => $lic, 'perms' => ['sc1' => ['download' => false]]];
$lost = $beginFull();
check($lost['previous'] === $s3['snapshot'], '第一次换草稿时返回有内容的前一代');
for ($attempt = 0; $attempt < 3; $attempt++) {
    $s4 = $beginFull();
    check($s4['previous'] === $s3['snapshot'], 'begin 回执丢失后重试仍可复用同一份有内容的草稿');
    check($s4['snapshot'] !== $lost['snapshot'], '每次可信重试使旧 begin 的写入凭据失效');
    $reject(fn() => $entries($lost['snapshot'], ['a.pdf' => $ra['file_id']]), 'SCAN_CHANGED', '迟到的旧代不得继续写入');
    $lost = $s4;
    check($s4['previous'] !== $active && $s4['previous'] !== $s4['snapshot'], '复用来源与当前可写及已发布版本分离');
    check($reuse($s4['snapshot'], $s4['previous'], [$q(['a.pdf', 1000, $T])])['file_ids'] === [$ra['file_id']], '真实复用接口能取回已登记文件');
    $reject(fn() => $reuse($s4['snapshot'], $active, [$q(['a.pdf', 1000, $T])]), 'INVALID_INPUT', '已发布版禁止用弱元数据复用');
    check($svc->scanList($download, ['share_id' => 'sc1'])['snapshot'] === $active, '重试期间用户仍读同一个已发布目录');
    check((int) $svc->scanDownloadRow($download, $rc['file_id'])['id'] === $rc['file_id'], '前一草稿没有登记的已发布文件仍能下载');
}
$reject(fn() => $svc->scanList($denied, ['share_id' => 'sc1']), 'FORBIDDEN', '重试期间仍校验共享目录权限');
$reject(fn() => $svc->scanDownloadRow($denied, $rc['file_id']), 'FORBIDDEN', '重试期间仍校验已发布下载权限');
$reject(fn() => $svc->scanBegin($lic, ['share_id' => 'sc1', 'source_identity' => 'D:/other']), 'SOURCE_CHANGED', '重试不能改变根绑定');
// CS1.0.54 先登记全部目录，再处理文件。目录阶段中断不能顶掉仍有可复用文件的前代。
$directoryPass = $s4['snapshot'];
$svc->scanEntries($lic, ['share_id'=>'sc1', 'snapshot'=>$directoryPass, 'entries'=>[
    ['path'=>'docs', 'is_dir'=>true, 'mtime'=>$T],
    ['path'=>'docs/archive', 'is_dir'=>true, 'mtime'=>$T],
]]);
check($inSnap($directoryPass) === 2, '中断发生前，这份新草稿确实已登记目录');
$s4 = $beginFull();
check($s4['previous'] === $s3['snapshot'], '只有目录的草稿不会取代含文件的前代');
check($reuse($s4['snapshot'], $s4['previous'], [$q(['a.pdf', 1000, $T])])['file_ids'] === [$ra['file_id']], '目录阶段中断后内容命中，不重读本地文件');
$entries($s4['snapshot'], ['a.pdf' => $ra['file_id']]);
$s5 = $beginFull();
check($s5['previous'] === $s4['snapshot'] && $inSnap($s3['snapshot']) === 0 && $inSnap($s4['snapshot']) === 1, '只留一代：上上轮的记录删掉，上一轮的留着');
check($reuse($s5['snapshot'], $s3['snapshot'], [$q(['a.pdf', 1000, $T])])['file_ids'] === [0], '已经删掉的那一代核对不到');
// 升级前的共享没有前代指针；同一共享只有一份非空历史草稿时可恢复它。
$clone = function ($from, $to, $share, $lid) use ($db) {
    $db->execute('INSERT INTO pm_scan_entries (license_id,share_id,snapshot,path_hash,parent_hash,path,name,is_dir,file_id,mtime)
        SELECT ?,?,?,path_hash,parent_hash,path,name,is_dir,file_id,mtime FROM pm_scan_entries
        WHERE license_id=1 AND share_id=? AND snapshot=?', [$lid, $share, $to, 'sc1', $from]);
};
$foreign = str_repeat('7', 32);
$clone($s4['snapshot'], $foreign, 'other-share', 1);
$clone($s4['snapshot'], $foreign, 'sc1', 9);
$db->execute("UPDATE pm_scan_shares SET previous_snapshot=NULL,draft_has_files=NULL WHERE license_id=1 AND share_id='sc1'");
$migrated = $beginFull();
check($migrated['previous'] === $s4['snapshot'], '无指针的旧共享能恢复同站点、同共享唯一有记录的前代');
check($inSnap($foreign) === 2, '轮换没有删除其他储存端或共享的相同批次');
check($reuse($migrated['snapshot'], $foreign, [$q(['a.pdf', 1000, $T])])['file_ids'] === [0], '不可读取其它储存端或共享的记录');
$shadow = str_repeat('8', 32);
$clone($s4['snapshot'], $shadow, 'sc1', 1);
check($inSnap($shadow) === 1, '模拟异步回收尚未清除的真实历史记录');
check($reuse($migrated['snapshot'], $shadow, [$q(['a.pdf', 1000, $T])])['file_ids'] === [0], '同一共享中仍在库的历史代也不能冒充已指定前代');
$reject(fn() => $svc->scanCommit($lic, ['share_id'=>'sc1', 'snapshot'=>$shadow, 'entry_count'=>1]), 'SCAN_CHANGED', '不能提交任意历史版本');
$db->execute("UPDATE pm_scan_shares SET previous_snapshot=NULL WHERE license_id=1 AND share_id='sc1'");
$ambiguous = $beginFull();
check($ambiguous['previous'] === '', '无指针且多个候选时，不能猜测用哪个历史快照');
check($svc->scanList($download, ['share_id'=>'sc1'])['snapshot'] === $active, '迁移时已发布目录仍可用');
$db->execute("DELETE FROM pm_scan_entries WHERE snapshot=?", [$foreign]);

// 让大草稿成为前代，再写一轮使其失效。生产数据使用相同的复合主键和路径哈希。
$large = $ambiguous['snapshot'];
$dirs = 12000;
$insertDir = $db->pdo->prepare('INSERT INTO pm_scan_entries (license_id,share_id,snapshot,path_hash,parent_hash,path,name,is_dir,file_id,mtime)
    VALUES (1,?,?,?,?,?,?,1,0,?)');
$db->beginTransaction();
for ($n = 0; $n < $dirs; $n++) {
    $path = "dir-$n";
    $insertDir->execute(['sc1', $large, hash('sha256', $path), hash('sha256', ''), $path, $path, $T]);
}
$db->commit();
$draftOnly = $upload($large, 'draft-only.pdf', 7, hash('sha256', 'unpublished'));
$entries($large, ['draft-only.pdf' => $draftOnly['file_id']]);
$largeCount = $dirs + 1;
$middle = $beginFull();
check($middle['previous'] === $large && $inSnap($large) === $largeCount, '仍可用于复用的大草稿完整保留');
$reject(fn() => $svc->scanDownloadRow($download, $draftOnly['file_id'], true), 'NOT_FOUND', '未发布的文件不能经草稿读取选项提前下载');
$entries($middle['snapshot'], ['a.pdf' => $ra['file_id']]);
$current = $beginFull();
$rest = $inSnap($large);
check($current['previous'] === $middle['snapshot'] && $rest >= $largeCount - 128 && $rest > 0, '轮换大草稿时前台最多清理 128 条旧记录');
check($reuse($current['snapshot'], $large, [$q(['draft-only.pdf', 7, $T])])['file_ids'] === [0], '尚未物理回收的旧版本只能由服务端清理，不再用于复用');
$entries($current['snapshot'], ['b.pdf' => $rb['file_id']]);
for ($pass = 0; $pass < 6 && $inSnap($large) > 0; $pass++) {
    $before = $inSnap($large);
    $svc->sweep();
    $after = $inSnap($large);
    check($after < $before && $before - $after <= 8192, '后台保留活动草稿的同时分批消化过期大草稿');
    check($svc->scanList($download, ['share_id' => 'sc1'])['snapshot'] === $active, '后台清理时已发布目录仍可读');
    check($inSnap($current['snapshot']) === 1 && $inSnap($middle['snapshot']) === 1, '后台清理保留可写草稿和已绑定前代');
    check($state($draftOnly['file_id'])['state'] === 'ready', '同步期间未被当前清单登记的文件仍可按内容复用');
}
check($inSnap($large) === 0, '持续同步下后台也能最终清完超出一批的旧目录');
$db->execute("UPDATE pm_scan_shares SET touched_at = ? WHERE share_id = 'sc1'", [date('Y-m-d H:i:s', time() - 73 * 3600)]);
$svc->sweep();
check($inSnap($middle['snapshot']) === 0 && $inSnap($current['snapshot']) === 0 && $db->fetchOne("SELECT draft FROM pm_scan_shares WHERE share_id = 'sc1'")['draft'] === '', '72 小时无动作：草稿和留给核对的那一代一起清掉');
check($svc->scanList($download, ['share_id' => 'sc1'])['snapshot'] === $active && (int) $svc->scanDownloadRow($download, $ra['file_id'])['id'] === $ra['file_id'], '草稿过期后已发布版本以及文件仍可下载');
// 发布后的对象回收要越过同储存端的其他共享和角色，并遍历 ready、uploading 两个范围。
$fresh = $beginFull()['snapshot'];
$entries($fresh, ['a.pdf' => $ra['file_id']]);
$insertObject = $db->pdo->prepare('INSERT INTO pm_cloud_files (license_id,op_id,role,state,share_id,project_id,name,object_key,size,cos_upload_id)
    VALUES (1,?,?,?,?,?,?,?,0,?)');
$db->beginTransaction();
for ($n = 0; $n < 400; $n++) {
    $id = "cursor-$n";
    $other = $n % 4 === 0;
    $keptRole = $n % 4 === 1;
    $uploading = $n % 4 === 3;
    $insertObject->execute([$id, $keptRole ? 'mirror' : 'scan', $uploading ? 'uploading' : 'ready',
        $other ? 'other-share' : 'sc1', $fresh, $id, "dummy/$id", '']);
}
$db->commit();
$svc->scanCommit($lic, ['share_id'=>'sc1', 'snapshot'=>$fresh, 'entry_count'=>1]);
$left = fn() => (int) $db->fetchOne("SELECT COUNT(*) n FROM pm_cloud_files WHERE op_id LIKE 'cursor-%' AND share_id='sc1' AND role='scan' AND state IN ('ready','uploading')")['n'];
check($left() >= 200 - 128 && $left() < 200, '发布响应的对象清理有上限');
$cursor = fn() => (int) $db->fetchOne("SELECT gc_file_cursor FROM pm_scan_shares WHERE license_id=1 AND share_id='sc1'")['gc_file_cursor'];
$atFirstCommit = $cursor();
check($atFirstCommit > $ra['file_id'], '首轮已越过当前发布文件的 ID');
$second = $beginFull()['snapshot'];
check($cursor() === $atFirstCommit, '开始下一轮不丢失一半的对象回收进度');
$replacement = $upload($second, 'replacement.pdf', 5, hash('sha256', 'newer'));
$entries($second, ['replacement.pdf' => $replacement['file_id']]);
$svc->scanCommit($lic, ['share_id'=>'sc1', 'snapshot'=>$second, 'entry_count'=>1]);
check($cursor() > $atFirstCommit, '下一次发布从上次的游标继续');
for ($pass = 0; $pass < 4 && ($left() || $state($ra['file_id'])['state']==='ready'); $pass++) { $svc->sweep(); }
check($left() === 0, '维护游标最终清理了两个状态的全部孤立对象');
check(in_array($state($ra['file_id'])['state'], ['deleting','deleted'], true), '走到末尾后回头，清理前半段才被解除引用的对象');
check((int) $db->fetchOne("SELECT COUNT(*) n FROM pm_cloud_files WHERE op_id LIKE 'cursor-%' AND (share_id='other-share' OR role='mirror') AND state='ready'")['n'] === 200, '遍历不影响无关对象');
check((int) $svc->scanDownloadRow($download, $replacement['file_id'])['id'] === $replacement['file_id'], '批量回收后新发布版本可正常下载');
$svc->scanRetain($lic, ['share_id' => 'sc1', 'on' => false]);
check((int) $db->fetchOne("SELECT COUNT(*) n FROM pm_scan_entries")['n'] === 0, '关闭共享后记录全清');

echo "project_scan_sync_test OK\n";
