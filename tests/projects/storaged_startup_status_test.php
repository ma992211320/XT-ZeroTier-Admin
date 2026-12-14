<?php
// 启动结果上报：仅 SQLite 内存库，不连接网站数据库。
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
require APP_DIR . '/modules/projects/helpers/StoragedStartupStatus.php';
require APP_DIR . '/modules/projects/helpers/StoragedAcl.php';

use App\Helpers\DesktopApiException;
use App\Helpers\DesktopToken;
use App\Helpers\Schema;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedStartupStatus;

(new ReflectionProperty(Schema::class, 'ensured'))->setValue(null, true);
class StartupTestDb
{
    public $pdo;
    public function __construct()
    {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->exec("CREATE TABLE storaged_licenses (
            id INTEGER PRIMARY KEY, user_id INT, status TEXT, expires_at TEXT,
            install_id TEXT, refresh_token_hash TEXT, refresh_revoked_at TEXT,
            storage_version TEXT DEFAULT '', startup_state TEXT DEFAULT '', startup_stage TEXT DEFAULT '',
            startup_reason TEXT, startup_reported_at TEXT, acl_synced_at TEXT, acl_projects_json TEXT);
            CREATE TABLE storaged_acl_shares (id INTEGER PRIMARY KEY, name TEXT);
            INSERT INTO storaged_acl_shares VALUES (1, '原共享');");
    }
    public function execute($sql, $params = []) { $s = $this->pdo->prepare($sql); $s->execute($params); return $s->rowCount(); }
    public function fetchOne($sql, $params = []) { $s = $this->pdo->prepare($sql); $s->execute($params); return $s->fetch(PDO::FETCH_ASSOC); }
}
function check($value, $message) { if (!$value) { throw new RuntimeException($message); } }
function fault($fn, $code)
{
    try { $fn(); } catch (DesktopApiException $e) { check($e->errorCode === $code, "expected $code, got {$e->errorCode}"); return; }
    throw new RuntimeException('expected error ' . $code);
}
$db = new StartupTestDb();
$install = str_repeat('a', 64);
$refresh = str_repeat('b', 64);
$db->execute('INSERT INTO storaged_licenses(id,user_id,status,expires_at,install_id,refresh_token_hash,acl_synced_at,acl_projects_json) VALUES (1,7,?,?,?,?,?,?)', [
    'active', '2099-01-01 00:00:00', $install, DesktopToken::hash($refresh), '2026-01-01 00:00:00', '["原项目"]',
]);
$body = ['install_id' => $install, 'refresh_token' => $refresh, 'storage_version' => '1.0.74', 'state' => 'failed', 'stage' => 'database', 'reason' => '打开 meta.db: Access is denied.'];
$got = StoragedStartupStatus::receive($db, $body + ['occurred_at' => '1900-01-01 00:00:00']);
$row = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
check($got['state'] === 'failed' && $row['startup_reason'] === $body['reason'], 'failure reason not persisted');
check($row['startup_stage'] === 'database' && $row['storage_version'] === '1.0.74', 'stage/version not persisted');
check(abs(time() - strtotime($row['startup_reported_at'])) < 5, 'report time must be server time');
check($row['acl_synced_at'] === '2026-01-01 00:00:00' && $row['acl_projects_json'] === '["原项目"]', 'startup report changed heartbeat/project snapshot');
check($db->fetchOne('SELECT name FROM storaged_acl_shares WHERE id = 1')['name'] === '原共享', 'startup report deleted shares');

fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['refresh_token' => str_repeat('c', 64)])), 'TOKEN_INVALID');
fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['install_id' => str_repeat('d', 64)])), 'TOKEN_INVALID');
fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['state' => 'unknown'])), 'INVALID_INPUT');
fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['stage' => 'unknown'])), 'INVALID_INPUT');
fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['reason' => []])), 'INVALID_INPUT');
fault(fn() => StoragedStartupStatus::receive($db, array_replace($body, ['reason' => ''])), 'INVALID_INPUT');
$db->execute("UPDATE storaged_licenses SET refresh_revoked_at = '2026-01-01 00:00:00' WHERE id = 1");
fault(fn() => StoragedStartupStatus::receive($db, $body), 'TOKEN_INVALID');
$db->execute("UPDATE storaged_licenses SET refresh_revoked_at = NULL, status = 'disabled' WHERE id = 1");
fault(fn() => StoragedStartupStatus::receive($db, $body), 'TOKEN_INVALID');
$db->execute("UPDATE storaged_licenses SET status = 'active', expires_at = '2000-01-01 00:00:00' WHERE id = 1");
fault(fn() => StoragedLicense::findBoundByRefresh($db, $install, $refresh), 'LICENSE_EXPIRED');
StoragedStartupStatus::receive($db, array_replace($body, ['stage' => 'license', 'reason' => '许可过期']));
check($db->fetchOne('SELECT startup_stage FROM storaged_licenses WHERE id = 1')['startup_stage'] === 'license', 'expired bound installation must still report failure');

StoragedStartupStatus::receive($db, array_replace($body, ['reason' => $refresh . ' Bearer top-secret adminToken=admin-secret refresh_token=other-secret ' . str_repeat('错', 2100)]));
$row = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
check(mb_strlen($row['startup_reason'], 'UTF-8') === 2000, 'reason size not bounded');
check(!str_contains($row['startup_reason'], $refresh) && !str_contains($row['startup_reason'], 'top-secret') && !str_contains($row['startup_reason'], 'admin-secret') && !str_contains($row['startup_reason'], 'other-secret'), 'secret leaked in reason');
StoragedStartupStatus::receive($db, array_replace($body, ['state' => 'running', 'stage' => 'listen', 'reason' => 'old failure']));
$row = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
check($row['startup_state'] === 'running' && $row['startup_reason'] === '', 'successful startup must clear stale failure');
StoragedStartupStatus::receive($db, array_replace($body, ['state' => 'recovered', 'reason' => '自动恢复三个空权限文件']));
$row = $db->fetchOne('SELECT * FROM storaged_licenses WHERE id = 1');
check($row['startup_state'] === 'recovered' && $row['startup_reason'] !== '', 'recovery note not retained');

function renderStartup(array $license, string $role = 'owner', array $extra = []): string
{
    $sd = array_replace(['license' => $license, 'synced' => false, 'offline' => false], $extra);
    $sdRole = $role; $sdBase = '/user/storaged-members'; $sdTitle = '储存端'; $csrfToken = 'test';
    ob_start(); include APP_DIR . '/modules/projects/views/user/partials/storaged_detail.php'; return ob_get_clean();
}
$row['startup_state'] = 'failed'; $row['startup_stage'] = 'database'; $row['startup_reason'] = '<script>失败</script>';
$html = renderStartup($row);
check(str_contains($html, '服务启动失败') && str_contains($html, '&lt;script&gt;失败&lt;/script&gt;'), 'failure reason must be visible before first ACL sync and HTML escaped');
check(!str_contains($html, '请升级储存端'), 'known startup failure must not be presented as upgrade-only');
check(!str_contains($html, '<script>失败</script>') && !str_contains($html, 'sd-badge ok'), 'failure output unsafe or falsely claims online');
check(!str_contains(renderStartup($row, 'deputy'), '&lt;script&gt;失败&lt;/script&gt;'), 'diagnostic reasons are only visible to owner/admin');
$row['startup_state'] = 'running'; $row['startup_reason'] = '';
$html = renderStartup($row);
check(str_contains($html, '最近启动成功') && !str_contains($html, '服务启动失败'), 'successful status still displays stale failure');

// 失败发生在新鲜心跳之后：即便未到两分钟离线阈值，也应立即停止显示在线。
$now = time();
$row['startup_state'] = 'failed'; $row['startup_reason'] = '数据库打不开';
$row['startup_reported_at'] = date('Y-m-d H:i:s', $now);
$fresh = ['synced' => true, 'offline' => false, 'acl_synced_at' => date('Y-m-d H:i:s', $now - 1), 'web_shares' => true];
$html = renderStartup($row, 'owner', $fresh);
check(str_contains($html, '<span class="sd-badge bad">启动失败</span>') && !str_contains($html, 'sd-badge ok'), 'newer failure must override fresh online heartbeat');
check(str_contains($html, 'disabled title="储存端在线时才能远程更新"'), 'failed startup must disable remote update');
check(str_contains($html, '服务启动失败。这里的操作会排队') && !str_contains($html, '专机超过约 2 分钟没同步'), 'startup failure must not be mislabeled as heartbeat timeout');
check(str_contains($html, 'v1.0.74'), 'reported version must remain visible');

// 降级或旧客户端随后成功同步：旧失败仅保留历史说明，不永久覆盖当前心跳。
$row['startup_reported_at'] = date('Y-m-d H:i:s', $now - 2);
$fresh['acl_synced_at'] = date('Y-m-d H:i:s', $now - 1);
$html = renderStartup($row, 'owner', $fresh);
check(str_contains($html, 'sd-badge ok') && str_contains($html, '最近启动失败（此后已有同步）'), 'newer heartbeat must override stale startup failure');
check(!str_contains($html, '<span class="sd-badge bad">启动失败</span>') && !str_contains($html, 'disabled title="储存端在线时才能远程更新"'), 'stale failure must not disable current online service');
echo "storaged_startup_status_test: OK\n";
