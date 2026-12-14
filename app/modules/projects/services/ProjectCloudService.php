<?php
namespace App\Services;

require_once __DIR__ . '/MirrorManifestActions.php';
require_once __DIR__ . '/ProjectShareRetention.php';
require_once __DIR__ . '/MirrorUploadQuota.php';
require_once __DIR__ . '/ProjectRootFiles.php';

require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/services/CosClient.php';

use App\Helpers\DesktopApiException as CloudFault;
require_once __DIR__ . '/ScanCloudActions.php';
require_once __DIR__ . '/CloudZipActions.php';
require_once __DIR__ . '/CloudAdminActions.php';
use App\Helpers\ServerEnroll;
use App\Helpers\StoragedLicense;

/**
 * XT项目管理云端（测试版）：储存端连不上时用户端先传 COS，储存端恢复后拉回落盘；
 * 开了「云端保留」的项目由储存端把本地最新版推一份到 COS，离线时也能下载。
 * 文件以本地为准，云端只为离线兜底。
 *
 * pm_cloud_files 每行是 COS 上的一个对象：
 *   role  staged 用户端离线上传、等储存端接收 / mirror 云端保留项目的本地最新版
 *   state uploading 分块上传中 / ready 可用 / deleting 待删 COS / deleted 已删 / rejected 储存端拒收（随后删 COS，deleted_at 记删除时间）
 * 空间按 uploading+ready+deleting 和还没删的 rejected 合计，COS 真删掉才释放。
 */
class ProjectCloudService {
    use ScanCloudActions, CloudZipActions, CloudAdminActions, MirrorManifestActions, ProjectShareRetention, MirrorUploadQuota, ProjectRootFiles;
    private const MIRROR_PAGE_SIZE = 500;
    const SETTING = 'project_cloud';
    const DIAG_SETTING = 'project_cloud_last_diag';
    const ONLINE_SECONDS = 150;
    const URL_TTL = 43200;          // 上传分块地址 12 小时有效，过期了再 init 一次换新的
    const DOWNLOAD_TTL = 600;
    const STALE_UPLOAD_HOURS = 72;  // 72 小时没传完的分块上传会被清掉
    const MIN_PART = 8388608;       // 8 MiB
    const MAX_PARTS = 2000;
    const MAX_SIZE = 53687091200;   // 单文件 50 GiB
    const NGINX_PREFIX = '/_pmcloud_cos/';
    const NGINX_INLINE_PREFIX = '/_pmcloud_inl/';   // 网页端在线预览：同上，但 Content-Disposition 改写成 inline
    const GB = 1073741824;
    const FREE_GRACE_DAYS = 30;     // 会员过期后免费取回的天数
    const TOTAL_GRACE_DAYS = 90;    // 过期满这么多天彻底删除（30～90 天付费解锁才能取回）
    // 离线新建项目：储存端从这一版起会按云端给的项目 ID 在本地建项目，老版本不放开（建了也落不了地）
    const CREATE_BETA = '1.0.21';
    const CREATE_VERSION = '1.0.72';
    // 云端上传测速：用户端往 COS 传一小块测网速，决定要不要建议「改传云端」
    const SPEEDTEST_BYTES = 2097152;   // 2 MiB
    const SPEEDTEST_EVERY = 600;       // 同一台电脑 10 分钟最多测一次

    private $db;
    private $keyFile;
    private $cos;

    public function __construct($db, $keyFile = null) {
        $this->db = $db;
        $this->keyFile = $keyFile ?: CONFIG_DIR . '/project-cloud-key.php';
        self::ensureTables($db);
    }

    // ------------------------------------------------------------------ 配置

    public function stored() {
        $s = json_decode(ServerEnroll::getSetting($this->db, self::SETTING, '{}'), true);
        return array_merge([
            'enabled' => false, 'bucket' => '', 'region' => 'ap-guangzhou', 'secret_id' => '',
            'secret_key_ciphertext' => '', 'quota_gb' => 100, 'allow_users' => '',
            'unlock_fee' => '10.00', 'unlock_days' => 7,
        ], is_array($s) ? $s : []);
    }

    public function publicConfig() {
        $s = $this->stored();
        $s['secret_key_configured'] = $s['secret_key_ciphertext'] !== '';
        $s['secret_id_masked'] = $s['secret_id'] === '' ? '' : substr($s['secret_id'], 0, 6) . str_repeat('*', 8) . substr($s['secret_id'], -4);
        unset($s['secret_key_ciphertext'], $s['secret_id']);
        return $s;
    }

    /** 云端流量设置（校验在 ProjectCloudTraffic::saveSetting）。 */
    public function saveTrafficSetting(array $traffic) {
        $s = $this->stored();
        $s['traffic'] = $traffic;
        ServerEnroll::saveSetting($this->db, self::SETTING, json_encode($s, JSON_UNESCAPED_UNICODE));
    }

    private function traffic() {
        require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
        return new ProjectCloudTraffic($this->db);
    }

    /** 云端扩容套餐（校验在 ProjectCloudPlans::savePlans）。 */
    public function savePlansSetting(array $plans) {
        $s = $this->stored();
        $s['plans'] = $plans;
        ServerEnroll::saveSetting($this->db, self::SETTING, json_encode($s, JSON_UNESCAPED_UNICODE));
    }

    public function saveConfig(array $in) {
        $s = $this->stored();
        $bucket = strtolower(trim((string) ($in['bucket'] ?? '')));
        $region = strtolower(trim((string) ($in['region'] ?? '')));
        if ($bucket !== '' && !CosClient::validBucket($bucket)) {
            throw new CloudFault('INVALID_INPUT', '存储桶名称格式应为 名称-APPID，例如 xtcloud-1250000000', 400);
        }
        if (!CosClient::validRegion($region)) {
            throw new CloudFault('INVALID_INPUT', '地域格式应为 ap-guangzhou 这样', 400);
        }
        $s['bucket'] = $bucket;
        $s['region'] = $region;
        $sid = trim((string) ($in['secret_id'] ?? ''));
        if ($sid !== '') {
            if (!preg_match('/^[A-Za-z0-9]{16,64}$/', $sid)) { throw new CloudFault('INVALID_INPUT', 'SecretId 格式不对', 400); }
            $s['secret_id'] = $sid;
        }
        $skey = trim((string) ($in['secret_key'] ?? ''));
        if ($skey !== '') {
            if (!preg_match('/^[A-Za-z0-9]{16,64}$/', $skey)) { throw new CloudFault('INVALID_INPUT', 'SecretKey 格式不对', 400); }
            $s['secret_key_ciphertext'] = $this->encrypt($skey);
        }
        $s['quota_gb'] = max(1, min(100000, (int) ($in['quota_gb'] ?? 100)));
        $s['allow_users'] = mb_substr(trim((string) ($in['allow_users'] ?? '')), 0, 2000);
        $fee = trim((string) ($in['unlock_fee'] ?? $s['unlock_fee']));
        if (!preg_match('/^\d{1,6}(\.\d{1,2})?$/', $fee)) { throw new CloudFault('INVALID_INPUT', '取回解锁费须为最多两位小数的金额', 400); }
        $s['unlock_fee'] = number_format((float) $fee, 2, '.', '');
        $s['unlock_days'] = max(1, min(60, (int) ($in['unlock_days'] ?? $s['unlock_days'])));
        $s['enabled'] = !empty($in['enabled']);
        if ($s['enabled'] && ($s['bucket'] === '' || $s['secret_id'] === '' || $s['secret_key_ciphertext'] === '')) {
            throw new CloudFault('INVALID_INPUT', '先填好存储桶和密钥再开启', 400);
        }
        $old = $this->stored();
        ServerEnroll::saveSetting($this->db, self::SETTING, json_encode($s, JSON_UNESCAPED_UNICODE));
        $this->cos = null;
        // 换了桶或密钥，之前的检测结果就不作数了
        foreach (['bucket', 'region', 'secret_id', 'secret_key_ciphertext'] as $k) {
            if ($old[$k] !== $s[$k]) { ServerEnroll::saveSetting($this->db, self::DIAG_SETTING, ''); break; }
        }
    }

    /** 最近一次「检测连接」：['at' => 时间, 'ok' => 全部通过, 'items' => diagnose() 的逐项结果]，没测过返回 null。 */
    public function lastDiag() {
        $d = json_decode(ServerEnroll::getSetting($this->db, self::DIAG_SETTING, ''), true);
        return is_array($d) && isset($d['items']) && is_array($d['items']) ? $d : null;
    }

    public function saveLastDiag(array $items) {
        $ok = (bool) $items;
        foreach ($items as $it) { $ok = $ok && !empty($it[1]); }
        ServerEnroll::saveSetting($this->db, self::DIAG_SETTING, json_encode(['at' => date('Y-m-d H:i:s'), 'ok' => $ok, 'items' => $items], JSON_UNESCAPED_UNICODE));
    }

    public function cos() {
        if ($this->cos) { return $this->cos; }
        $s = $this->stored();
        if ($s['bucket'] === '' || $s['secret_id'] === '' || $s['secret_key_ciphertext'] === '') {
            throw new CloudFault('CLOUD_OFF', '云端存储还没配置', 503);
        }
        $this->cos = new CosClient($s['bucket'], $s['region'], $s['secret_id'], $this->decrypt($s['secret_key_ciphertext']));
        return $this->cos;
    }

    /** 后台「检测连接」：在 diag/ 前缀写、读、分块、删各走一遍。返回逐项结果。 */
    public function diagnose() {
        $out = [];
        $cos = $this->cos();
        $host = $cos->host();
        $ip = gethostbyname($host);
        $out[] = ['解析 ' . $host, $ip !== $host, $ip . (strpos($ip, '169.254.') === 0 || strpos($ip, '10.') === 0 ? '（内网）' : '（不是内网地址，nginx 转发会走公网）')];
        $key = 'diag/' . date('Ymd-His') . '-' . bin2hex(random_bytes(4));
        $data = random_bytes(1024);
        try {
            $cos->put($key, $data);
            $out[] = ['上传小文件', true, $key];
            $out[] = ['读回校验', $cos->get($key) === $data, ''];
            $size = $cos->head($key);
            $out[] = ['查询大小', $size === 1024, (string) $size];
            $uid = $cos->initMultipart($key . '-mp');
            $cos->abortMultipart($key . '-mp', $uid);
            $out[] = ['分块上传', true, '创建并取消成功'];
            $url = $cos->presign('GET', $key, [], 120);
            $ch = curl_init($url);
            curl_setopt_array($ch, [CURLOPT_RETURNTRANSFER => true, CURLOPT_TIMEOUT => 15, CURLOPT_PROXY => '', CURLOPT_NOPROXY => '*']);
            $got = curl_exec($ch);
            $code = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
            curl_close($ch);
            $out[] = ['预签名下载', $code === 200 && $got === $data, 'HTTP ' . $code];
        } catch (\Exception $e) {
            $out[] = ['出错', false, $e->getMessage()];
        }
        try {
            $cos->delete($key);
            $out[] = ['删除测试文件', true, ''];
        } catch (\Exception $e) {
            $out[] = ['删除测试文件', false, $e->getMessage()];
        }
        return $out;
    }

    private function key() {
        if (!is_file($this->keyFile)) {
            $f = @fopen($this->keyFile, 'x');
            if ($f) {
                @chmod($this->keyFile, 0600);
                try {
                    if (fwrite($f, "<?php\nreturn '" . bin2hex(random_bytes(32)) . "';\n") === false) { throw new \RuntimeException('保存云端密钥失败'); }
                } finally { fclose($f); }
            }
        }
        $content = @file_get_contents($this->keyFile);
        if (!is_string($content) || !preg_match("/\\A<\\?php\\nreturn '([a-f0-9]{64})';\\n\\z/", $content, $m)) {
            throw new \RuntimeException('云端密钥文件无法读取，请检查 config 目录权限');
        }
        return hex2bin($m[1]);
    }

    private function encrypt($plain) {
        $nonce = random_bytes(SODIUM_CRYPTO_SECRETBOX_NONCEBYTES);
        return base64_encode($nonce . sodium_crypto_secretbox($plain, $nonce, $this->key()));
    }

    private function decrypt($cipher) {
        $raw = base64_decode($cipher, true);
        if ($raw === false || strlen($raw) <= SODIUM_CRYPTO_SECRETBOX_NONCEBYTES) { throw new CloudFault('CLOUD_OFF', 'COS 密钥不可用，请到后台重新保存', 503); }
        $plain = sodium_crypto_secretbox_open(substr($raw, SODIUM_CRYPTO_SECRETBOX_NONCEBYTES), substr($raw, 0, SODIUM_CRYPTO_SECRETBOX_NONCEBYTES), $this->key());
        if ($plain === false) { throw new CloudFault('CLOUD_OFF', 'COS 密钥无法解密，请到后台重新保存', 503); }
        return $plain;
    }

    // ------------------------------------------------------------------ 开通判断

    /** 这台储存端能不能用云端：总开关、使用权有效、在测试名单里。 */
    /**
     * 这台储存端现在能怎么用云端（按机主账号算）：
     *   test   后台测试名单，容量按后台统一设置
     *   member 机主是含云端额度的会员（Ultra，管理员按 Ultra），容量按会员等级
     *   grace  会员过期 30 天内：不能再上传，可免费取回
     *   paid   过期 30～90 天：不能上传，付费解锁后才能取回
     *   none   没开通，或过期满 90 天（云端文件已删）
     */
    public function access(array $license) {
        $out = ['mode' => 'none', 'quota' => 0, 'upload' => false, 'download' => false,
                'expired_at' => null, 'free_until' => null, 'delete_at' => null, 'unlock_until' => null, 'notice' => ''];
        $s = $this->stored();
        if (empty($s['enabled']) || ($license['status'] ?? '') !== 'active') { return $out; }
        $lid = (int) $license['id'];
        $user = $this->db->fetchOne('SELECT id, username, email, role FROM users WHERE id = ?', [(int) $license['user_id']]);
        if (!$user) { return $out; }
        $usable = !StoragedLicense::isExpired($license);
        if ($usable && $this->inTestList($user)) {
            return array_merge($out, ['mode' => 'test', 'quota' => (int) $s['quota_gb'] * self::GB, 'upload' => true, 'download' => true]);
        }
        $members = $this->members();
        $gb = $this->memberCloudGb($members, $user);
        $acct = $this->db->fetchOne('SELECT * FROM pm_cloud_accounts WHERE license_id = ?', [$lid]);
        if ($gb > 0) {
            $seen = $acct ? (strtotime((string) $acct['member_seen_at']) ?: 0) : 0;
            if (!$acct || time() - $seen > 600 || $acct['purged_at'] !== null) {
                if ($acct) {
                    $this->db->execute('UPDATE pm_cloud_accounts SET member_seen_at = NOW(), unlock_until = NULL, purged_at = NULL WHERE license_id = ?', [$lid]);
                } else {
                    try {
                        $this->db->execute('INSERT INTO pm_cloud_accounts (license_id, member_seen_at) VALUES (?, NOW())', [$lid]);
                    } catch (\Exception $e) { /* 并发时别的请求刚插过 */ }
                }
            }
            require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
            $extra = (new ProjectCloudPlans($this->db))->extraGb($lid); // 扩容套餐只给 Ultra，和会员额度叠加
            return array_merge($out, ['mode' => 'member', 'quota' => ($gb + $extra) * self::GB, 'upload' => $usable, 'download' => true]);
        }
        if (!$acct || $acct['member_seen_at'] === null || $acct['purged_at'] !== null) { return $out; }
        // 过期时间：会员记录的到期时间（如果那一档含云端），否则最后一次看到是会员的时间
        $end = strtotime((string) $acct['member_seen_at']);
        $st = $members->status((int) $user['id']);
        if (!$st['active'] && $st['row'] && $this->tierCloudGb($members, $st['row']['tier']) > 0) {
            $end = max($end, (int) strtotime((string) $st['row']['expires_at']));
        }
        $free = $end + self::FREE_GRACE_DAYS * 86400;
        $del = $end + self::TOTAL_GRACE_DAYS * 86400;
        if (time() >= $del) {
            $this->purge($lid);
            return $out;
        }
        $unlock = strtotime((string) ($acct['unlock_until'] ?? '')) ?: 0;
        $fmt = function ($t) { return date('Y-m-d H:i', $t); };
        $out = array_merge($out, ['expired_at' => $fmt($end), 'free_until' => $fmt($free), 'delete_at' => $fmt($del),
                                  'unlock_until' => $unlock > time() ? $fmt($unlock) : null]);
        if (time() < $free) {
            $out['mode'] = 'grace';
            $out['download'] = true;
            $out['notice'] = '会员已过期，云端不能再上传。请在 ' . $fmt($free) . ' 前取回云端文件；之后需付费解锁才能取回，' . $fmt($del) . ' 彻底删除。';
        } else {
            $out['mode'] = 'paid';
            $out['download'] = $unlock > time();
            $out['notice'] = $out['download']
                ? '已付费解锁，' . $fmt($unlock) . ' 前可以取回云端文件；' . $fmt($del) . ' 彻底删除。'
                : '会员过期已超过 ' . self::FREE_GRACE_DAYS . ' 天，云端文件需在网站付费解锁后才能取回，' . $fmt($del) . ' 彻底删除。续费会员可恢复。';
        }
        return $out;
    }

    public function licenseAllowed(array $license) {
        return $this->access($license)['mode'] !== 'none';
    }

    private function inTestList(array $user) {
        foreach (preg_split('/[\s,，;；]+/u', trim((string) $this->stored()['allow_users'])) as $tok) {
            $tok = trim($tok);
            if ($tok === '') { continue; }
            if ($tok === (string) $user['id'] || strcasecmp($tok, (string) $user['username']) === 0 || strcasecmp($tok, (string) $user['email']) === 0) { return true; }
        }
        return false;
    }

    private function members() {
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        return new MembershipService($this->db);
    }

    private function tierCloudGb($members, $tier) {
        $t = $members->tier($tier);
        return $t ? (int) ($t['cloud_gb'] ?? 0) : 0;
    }

    /** 机主现在的会员等级含多少云端额度（GB）；管理员按 Ultra。 */
    private function memberCloudGb($members, array $user) {
        if (($user['role'] ?? '') === 'admin') { return $this->tierCloudGb($members, 'ultra'); }
        $st = $members->status((int) $user['id']);
        return $st['active'] ? $this->tierCloudGb($members, $st['tier']) : 0;
    }

    /** 过期满 90 天：所有云端文件排进删除，项目的云端保留全部关掉。 */
    private function purge($lid) {
        $this->db->execute('DELETE FROM pm_cloud_mirror_policy WHERE license_id = ?', [$lid]);
        $this->db->execute('DELETE FROM pm_scan_entries WHERE license_id = ?', [$lid]);
        $this->db->execute('DELETE FROM pm_scan_shares WHERE license_id = ?', [$lid]);
        $this->db->execute("UPDATE pm_cloud_files SET state = 'deleting', note = '会员过期满 90 天' WHERE license_id = ? AND state IN ('uploading','ready')", [(int) $lid]);
        $this->db->execute('UPDATE pm_cloud_projects SET retain = 0 WHERE license_id = ?', [(int) $lid]);
        $this->db->execute('UPDATE pm_cloud_accounts SET purged_at = NOW() WHERE license_id = ?', [(int) $lid]);
        $this->gc($lid, 200);
    }

    /** 过期 30～90 天时机主付费解锁取回：从余额扣一笔，解锁若干天（不超过删除时间）。 */
    public function unlock(array $license, $userId) {
        if ((int) $license['user_id'] !== (int) $userId) { throw new CloudFault('FORBIDDEN', '只有储存端机主能解锁', 403); }
        $a = $this->access($license);
        if ($a['mode'] !== 'paid') { throw new CloudFault('INVALID_INPUT', '现在不需要解锁', 409); }
        if ($a['download']) { throw new CloudFault('INVALID_INPUT', '已经解锁到 ' . $a['unlock_until'], 409); }
        $s = $this->stored();
        $fee = (float) $s['unlock_fee'];
        $until = min(time() + (int) $s['unlock_days'] * 86400, (int) strtotime($a['delete_at']));
        $this->db->beginTransaction();
        try {
            $u = $this->db->fetchOne('SELECT id, balance FROM users WHERE id = ? FOR UPDATE', [(int) $userId]);
            if (!$u) { throw new CloudFault('NOT_FOUND', '用户不存在', 404); }
            if ($fee > 0 && (float) $u['balance'] + 0.00001 < $fee) {
                throw new CloudFault('BALANCE_INSUFFICIENT', '余额不足，需要 ¥' . number_format($fee, 2) . '，请先充值', 409);
            }
            if ($fee > 0) {
                $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$fee, (int) $userId]);
                $this->db->execute('INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                    [(int) $userId, 'consume', $fee, 'XT项目管理云端取回解锁（' . (int) $s['unlock_days'] . ' 天）']);
            }
            $this->db->execute('UPDATE pm_cloud_accounts SET unlock_until = ? WHERE license_id = ?', [date('Y-m-d H:i:s', $until), (int) $license['id']]);
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        return ['unlock_until' => date('Y-m-d H:i', $until), 'fee' => number_format($fee, 2, '.', '')];
    }

    /** 定时任务：到期的删掉，待删的继续删。 */
    public function sweep() {
        $done = 0;
        $rows = $this->db->fetchAll(
            "SELECT DISTINCT l.* FROM storaged_licenses l
             WHERE l.id IN (SELECT license_id FROM pm_scan_shares) OR l.id IN (SELECT license_id FROM pm_cloud_accounts WHERE purged_at IS NULL)
                OR l.id IN (SELECT license_id FROM pm_cloud_files WHERE state = 'deleting' OR (state = 'rejected' AND deleted_at IS NULL))"
        ) ?: [];
        foreach ($rows as $lic) {
            $this->access($lic);
            $this->scanSweep((int)$lic['id']);
            $this->gc((int) $lic['id'], 200);
            $done++;
        }
        return ['licenses' => $done];
    }

    private function requireAllowed(array $license) {
        if (!$this->licenseAllowed($license)) {
            throw new CloudFault('CLOUD_OFF', '这台储存端还没开通云端服务（需 Ultra 会员）', 403);
        }
    }

    /** 网页端和后台共用的入口：后台管理员（$ctx 带 admin 标志）不受会员过期锁定的影响，只读、操作由控制器记日志。 */
    private function requireDownloadCtx(array $ctx) {
        if (!empty($ctx['admin'])) { return; }
        $this->requireDownload($ctx['license']);
    }

    private function requireDownload(array $license) {
        $a = $this->access($license);
        if (!$a['download']) {
            throw new CloudFault('CLOUD_LOCKED', $a['notice'] !== '' ? $a['notice'] : '这台储存端还没开通云端服务', 403);
        }
    }

    public function quotaBytes(array $license) {
        return (int) $this->access($license)['quota'];
    }

    public function usedBytes($licenseId) {
        $r = $this->db->fetchOne("SELECT COALESCE(SUM(size),0) AS s FROM pm_cloud_files WHERE license_id = ? AND (state IN ('uploading','ready','deleting') OR (state = 'rejected' AND deleted_at IS NULL))", [(int) $licenseId]);
        return (int) ($r['s'] ?? 0);
    }

    public static function storageOnline(array $license) {
        $ts = strtotime((string) ($license['acl_synced_at'] ?? '')) ?: 0;
        return $ts > 0 && time() - $ts <= self::ONLINE_SECONDS;
    }

    // ------------------------------------------------------------------ 用户端身份

    /**
     * 用户端：账号令牌 + 储存端安装 ID + 本机在该储存端的设备 ID。
     * 权限取储存端同步上来的设备快照，设备须已批准且属于这个账号。
     */
    public function clientContext(array $user, $installId, $deviceId) {
        $installId = StoragedLicense::normalizeInstallId((string) $installId);
        $deviceId = trim((string) $deviceId);
        if ($installId === '' || !preg_match('/^[A-Za-z0-9_-]{4,64}$/', $deviceId)) {
            throw new CloudFault('INVALID_INPUT', '缺少储存端或设备标识', 400);
        }
        $license = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE install_id = ?', [$installId]);
        if (!$license) { throw new CloudFault('CLOUD_OFF', '网站上找不到这台储存端', 409); }
        $this->requireAllowed($license);
        $dev = $this->db->fetchOne('SELECT * FROM storaged_acl_devices WHERE license_id = ? AND device_id = ?', [(int) $license['id'], $deviceId]);
        if (!$dev || (int) $dev['account_id'] !== (int) $user['id']) {
            throw new CloudFault('FORBIDDEN', '本机还没在储存端登记到这个账号，请先在线连一次储存端', 403);
        }
        if ($dev['status'] !== 'approved') {
            throw new CloudFault('FORBIDDEN', '本机在储存端的授权未批准或已停用', 403);
        }
        $perms = json_decode((string) $dev['perms_json'], true);
        $perms = $this->pendingAcl((int) $license['id'], $deviceId, is_array($perms) ? $perms : []);
        return ['license' => $license, 'user' => $user, 'device' => $dev, 'perms' => $perms];
    }

    /**
     * 网站上改了权限、储存端还没执行的指令也要算上，不等储存端上线：
     * 撤销直接拒绝；改权限按新旧取交集，只收紧不放宽（放宽等储存端执行后再生效）。
     */
    private function pendingAcl($licenseId, $deviceId, array $perms) {
        $cmds = $this->db->fetchAll(
            "SELECT action, payload_json FROM storaged_acl_commands WHERE license_id = ? AND device_id = ? AND status = 'pending' ORDER BY id",
            [(int) $licenseId, (string) $deviceId]
        ) ?: [];
        foreach ($cmds as $c) {
            if ($c['action'] === 'revoke') {
                throw new CloudFault('FORBIDDEN', '本机在储存端的授权已被撤销', 403);
            }
            if ($c['action'] !== 'approve' && $c['action'] !== 'set_perms') { continue; }
            $payload = json_decode((string) $c['payload_json'], true);
            $want = is_array($payload) && is_array($payload['perms'] ?? null) ? $payload['perms'] : [];
            foreach ($perms as $sid => $p) {
                if (!is_array($p)) { unset($perms[$sid]); continue; }
                foreach ($p as $k => $v) {
                    if (empty($want[$sid][$k])) { $perms[$sid][$k] = false; }
                }
            }
        }
        return $perms;
    }

    private static function can(array $ctx, $shareId, $what) {
        return !empty($ctx['perms'][$shareId][$what]);
    }

    /** 用户端离线时看到的：在线状态、容量、可见项目树。 */
    public function clientStatus(array $ctx) {
        $lid = (int) $ctx['license']['id'];
        $acc = $this->access($ctx['license']);
        $this->gc($lid, 5);
        return $this->browseStatus($ctx, $acc, true) + [
            'can_upload' => $acc['upload'],
            'traffic' => $this->traffic()->view($ctx['license']),
        ];
    }

    private function browseStatus(array $ctx, array $acc, bool $includeUsage) {
        $lid = (int) $ctx['license']['id'];
        $shares = $this->db->fetchAll("SELECT share_id, name, sort, detail_json FROM storaged_acl_shares WHERE license_id = ? AND kind = 'project' ORDER BY sort, name", [$lid]) ?: [];
        $projects = $this->db->fetchAll("SELECT p.share_id,p.project_id,p.name,p.categories_json,p.retain,p.pending,p.type,r.scope_id AS root_files FROM pm_cloud_projects p
            LEFT JOIN pm_cloud_mirror_policy r ON r.license_id=p.license_id AND r.kind='rootfiles' AND r.scope_id=p.project_id
            WHERE p.license_id=? ORDER BY p.name",[$lid]) ?: [];
        $creatable = $acc['upload'] && self::supportsCreate((string) ($ctx['license']['storage_version'] ?? ''));
        $byShare = [];
        foreach ($projects as $p) { $byShare[$p['share_id']][] = $p; }
        $out = [];
        foreach ($shares as $sh) {
            $sid = (string) $sh['share_id'];
            $dl = self::can($ctx, $sid, 'download');
            $ul = self::can($ctx, $sid, 'upload');
            if (!$dl && !$ul) { continue; }
            $ps = [];
            foreach ($byShare[$sid] ?? [] as $p) {
                $cats = json_decode((string) $p['categories_json'], true);
                $cats=is_array($cats) ? $cats : [];
                if ($dl && ($acc['download'] || !empty($ctx['admin'])) && $p['retain'] && $p['root_files']!==null) { $cats[]=self::rootFilesLabel(); }
                $ps[] = ['id' => $p['project_id'], 'name' => $p['name'], 'categories' => is_array($cats) ? $cats : [], 'retain' => (bool) $p['retain'],
                    'pending' => !empty($p['pending']), 'type' => (string) ($p['type'] ?? '')];
            }
            $d = json_decode((string) ($sh['detail_json'] ?? ''), true);
            $d = is_array($d) ? $d : [];
            $out[] = ['id' => $sid, 'name' => $sh['name'], 'download' => $dl, 'upload' => $ul, 'projects' => $ps,
                'can_create' => $creatable && $ul && empty($d['no_create']) && isset($d['categories']),
                'categories' => array_values((array) ($d['categories'] ?? [])), 'types' => array_values((array) ($d['types'] ?? []))];
        }
        return [
            'enabled' => true,
            'storage_online' => self::storageOnline($ctx['license']),
            'storage_seen_at' => (string) ($ctx['license']['acl_synced_at'] ?? ''),
            'quota' => $acc['quota'],
            'used' => $includeUsage ? $this->usedBytes($lid) : null,
            'mode' => $acc['mode'],
            'can_download' => $acc['download'],
            'notice' => $acc['notice'],
            'shares' => $out,
        ];
    }

    // ------------------------------------------------------------------ 网页端身份（只读）

    /**
     * 网页端「云端文件」页：这个登录账号能打开哪些储存端。
     *   owner  机主 / deputy 副管理员（acl_deputy_ids）
     *   member 名下有已批准用户端的成员（权限见 webContext）
     */
    public function webLicenses(array $user) {
        $uid = (int) $user['id'];
        $rank = ['member' => 0, 'deputy' => 1, 'owner' => 2];
        $out = [];
        $add = function (array $license, $role) use (&$out, $rank) {
            $id = (int) $license['id'];
            if (!isset($out[$id]) || $rank[$role] > $rank[$out[$id]['role']]) { $out[$id] = ['license' => $license, 'role' => $role]; }
        };
        $own = StoragedLicense::findByUser($this->db, $uid);
        if ($own) { $add($own, 'owner'); }
        foreach ($this->db->fetchAll("SELECT * FROM storaged_licenses WHERE install_id IS NOT NULL AND install_id <> '' AND FIND_IN_SET(?, acl_deputy_ids) ORDER BY id DESC", [(string) $uid]) ?: [] as $l) { $add($l, 'deputy'); }
        foreach ($this->db->fetchAll("SELECT DISTINCT l.* FROM storaged_acl_devices d JOIN storaged_licenses l ON l.id = d.license_id WHERE d.account_id = ? AND d.status = 'approved' ORDER BY l.id DESC", [$uid]) ?: [] as $l) { $add($l, 'member'); }
        // 机主的排最前，其次副管理员，最后只作为成员的；同级按 id 倒序
        uasort($out, function ($a, $b) use ($rank) {
            $c = $rank[$b['role']] <=> $rank[$a['role']];
            return $c !== 0 ? $c : (int) $b['license']['id'] <=> (int) $a['license']['id'];
        });
        return array_values($out);
    }

    /**
     * 网页端没有设备 ID。机主和副管理员能下载这台储存端的全部共享；
     * 普通成员取名下所有已批准用户端的下载权限并集——网站上改了但储存端还没执行的降权立即生效，
     * 待执行的撤销让那台设备不算。返回的上下文和 clientContext() 同形，但 perms 只有 download：网页端只读。
     */
    public function webContext(array $user, $licenseId) {
        $lid = (int) $licenseId;
        $found = null;
        foreach ($this->webLicenses($user) as $item) {
            if ((int) $item['license']['id'] === $lid) { $found = $item; break; }
        }
        if (!$found) { throw new CloudFault('FORBIDDEN', '这台储存端没有登记你的账号', 403); }
        $license = $found['license'];
        $this->requireAllowed($license);
        $perms = [];
        if ($found['role'] !== 'member') {
            foreach ($this->db->fetchAll('SELECT share_id FROM storaged_acl_shares WHERE license_id = ?', [$lid]) ?: [] as $sh) {
                $perms[(string) $sh['share_id']] = ['download' => true];
            }
        } else {
            $devs = $this->db->fetchAll("SELECT * FROM storaged_acl_devices WHERE license_id = ? AND account_id = ? AND status = 'approved' ORDER BY id", [$lid, (int) $user['id']]) ?: [];
            foreach ($devs as $dev) {
                $p = json_decode((string) $dev['perms_json'], true);
                try {
                    $p = $this->pendingAcl($lid, (string) $dev['device_id'], is_array($p) ? $p : []);
                } catch (CloudFault $e) {
                    if ($e->errorCode !== 'FORBIDDEN') { throw $e; }
                    continue;
                }
                foreach ($p as $sid => $v) {
                    if (is_array($v) && !empty($v['download'])) { $perms[(string) $sid]['download'] = true; }
                }
            }
        }
        return ['license' => $license, 'user' => $user, 'device' => null, 'perms' => $perms, 'role' => $found['role'], 'web' => true];
    }

    /** 网页端左栏和顶部要的：在线状态、容量、有下载权限的共享（项目共享带项目树，扫描共享带发布状态）。 */
    public function webStatus(array $ctx, bool $includeMetrics = true) {
        $access = $this->access($ctx['license']);
        $st = $this->browseStatus($ctx, $access, $includeMetrics);
        $st['role'] = $ctx['role'];
        $st['scan_shares'] = [];
        $st['scan_waiting'] = [];
        if (empty($ctx['admin']) && !$access['download']) { return $st; }
        $st['scan_shares'] = $this->scanSharesAllowed($ctx);
        foreach ($this->webDraftShares($ctx) as $r) {
            if ($r['draft'] === '') {
                $st['scan_waiting'][] = ['id' => $r['id'], 'name' => $r['name']];
                continue;
            }
            $st['scan_shares'][] = $this->webDraftProgress($ctx, $r, $includeMetrics) + [
                'name' => $r['name'], 'download' => true, 'syncing' => true,
            ];
        }
        return $st;
    }

    /** 浏览内容先显示，容量和同步计数随后加载。 */
    public function webMetrics(array $ctx) {
        $used = $this->usedBytes((int) $ctx['license']['id']);
        $progress = [];
        if (!empty($ctx['admin']) || $this->access($ctx['license'])['download']) {
            foreach ($this->webDraftShares($ctx) as $r) {
                if ($r['draft'] !== '') { $progress[] = $this->webDraftProgress($ctx, $r, true); }
            }
        }
        return ['used' => $used, 'scan_progress' => $progress];
    }

    private function webDraftShares(array $ctx) {
        $rows = $this->db->fetchAll("SELECT s.share_id AS id, s.name, c.draft, c.expected_files FROM pm_scan_shares c JOIN storaged_acl_shares s ON s.license_id = c.license_id AND s.share_id = c.share_id WHERE c.license_id = ? AND c.active = '' AND s.kind = 'scan' ORDER BY s.sort, s.name",
            [(int) $ctx['license']['id']]) ?: [];
        return array_filter($rows, fn($r) => self::can($ctx, $r['id'], 'download'));
    }

    private function webDraftProgress(array $ctx, array $share, bool $includeCount) {
        return [
            'id' => $share['id'],
            'snapshot' => $share['draft'],
            'files_done' => $includeCount ? $this->scanFilesDone((int) $ctx['license']['id'], $share['id'], $share['draft']) : null,
            'files_total' => (int) $share['expected_files'],
        ];
    }

    /** 网页端目录：kind=project 是项目共享（clientList），kind=scan 是扫描共享（scanList，首次同步中先看草稿）。 */
    public function webList(array $ctx, array $q) {
        $kind = (string) ($q['kind'] ?? 'project');
        if ($kind === 'scan') { return $this->scanList($ctx, $q, true, ($q['include_progress'] ?? true) !== false); }
        if ($kind !== 'project') { throw new CloudFault('INVALID_INPUT', '未知的共享类型', 400); }
        return $this->clientList($ctx, $q);
    }

    /** 网页端取文件行（已核权限），交给 sendToBrowser()。 */
    public function webFileRow(array $ctx, $kind, $fileId) {
        if ((string) $kind === 'scan') { return $this->scanDownloadRow($ctx, $fileId, true); }
        if ((string) $kind !== 'project') { throw new CloudFault('INVALID_INPUT', '未知的共享类型', 400); }
        $row = $this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ? AND role <> 'scan' AND state = 'ready'", [(int) $fileId, (int) $ctx['license']['id']]);
        if (!$row) { throw new CloudFault('NOT_FOUND', '云端没有这个文件了', 409); }
        $this->requireDownloadCtx($ctx);
        $row=$this->currentProjectFileShare($row);
        if (!self::can($ctx, $row['share_id'], 'download')) {
            // 自己离线传上去还没被接收的，没下载权限也能取回（网页端按账号认，不按设备）
            if (!($row['role'] === 'staged' && (int) $row['user_id'] === (int) $ctx['user']['id'])) {
                throw new CloudFault('FORBIDDEN', '没有这个共享的下载权限', 403);
            }
        }
        return $row;
    }

    /** 网页端内联显示的类型；不在这里的一律作为附件下载。HTML / SVG / XML 能带脚本，永不内联。 */
    private static $inlineTypes = [
        'jpg' => 'image/jpeg', 'jpeg' => 'image/jpeg', 'png' => 'image/png', 'gif' => 'image/gif', 'webp' => 'image/webp', 'avif' => 'image/avif', 'bmp' => 'image/bmp',
        'mp4' => 'video/mp4', 'webm' => 'video/webm', 'mp3' => 'audio/mpeg', 'm4a' => 'audio/mp4', 'wav' => 'audio/wav', 'ogg' => 'audio/ogg',
        'pdf' => 'application/pdf',
    ];

    public static function inlineType($name) {
        $ext = strtolower(pathinfo((string) $name, PATHINFO_EXTENSION));
        return self::$inlineTypes[$ext] ?? '';
    }

    /**
     * 网页端下载 / 预览交给 nginx 的 X-Accel-Redirect 目标（带签名的 COS 内网地址），见 sendToBrowser()。
     * 类型、文件名、不缓存都写进预签名参数由 COS 返回；预览且类型在白名单里走 inline 那条，否则按附件下载。
     */
    public function browserTarget(array $row, $inline) {
        $name = (string) $row['name'];
        $type = $inline ? self::inlineType($name) : '';
        $url = $this->cos()->presign('GET', $row['object_key'], [
            'response-content-type' => $type !== '' ? $type : 'application/octet-stream',
            'response-content-disposition' => 'attachment; filename*=UTF-8\'\'' . rawurlencode($name),
            'response-cache-control' => 'no-store',
        ], self::DOWNLOAD_TTL);
        $u = parse_url($url);
        return ($type !== '' ? self::NGINX_INLINE_PREFIX : self::NGINX_PREFIX) . $u['host'] . $u['path'] . '?' . $u['query'];
    }

    /**
     * 给浏览器下载或内联预览。和 sendDownload() 一样交给 nginx 从 COS 内网读取，PHP 立刻退出。
     * 响应头不在这里设（穿过 nginx 内部转发不一定保留）：
     *   下载 → /_pmcloud_cos/，Content-Disposition: attachment; filename*=UTF-8''…（COS 只认 attachment 形式）
     *   预览 → /_pmcloud_inl/，nginx 把 Content-Disposition 改写成 inline，类型由 response-content-type 指定
     * 网页端两种文件（项目共享 / 扫描共享）都直连 COS，不经 /_pmscan_cos/ 的扫描网关（它把类型写死成 octet-stream、不带文件名）。
     */
    public function sendToBrowser(array $row, $inline) {
        header('X-Accel-Redirect: ' . $this->browserTarget($row, $inline));
        header('X-Accel-Buffering: no');
        exit;
    }

    /** 储存端版本是否会接收离线新建的项目。 */
    public static function supportsCreate($ver) {
        $ver = trim((string) $ver);
        if (preg_match('/^CS(\d+\.\d+\.\d+)/i', $ver, $m)) { return version_compare($m[1], self::CREATE_BETA, '>='); }
        return $ver !== '' && version_compare(ltrim($ver, 'vV'), self::CREATE_VERSION, '>=');
    }

    /**
     * 储存端离线时在云端新建项目：先记一行 pending=1 的项目（ID 由网站生成，格式同储存端），
     * 离线上传可以直接传进去；储存端上线后按这个 ID 在本地建出来（下发 create_projects），建好前它的文件不下发接收。
     * 和储存端在线新建一样的规则：要有上传权限、共享允许新建、业务类型和分类取共享模板。
     */
    public function clientCreateProject(array $ctx, array $in) {
        $lid = (int) $ctx['license']['id'];
        $acc = $this->access($ctx['license']);
        if (!$acc['upload']) { throw new CloudFault('CLOUD_READONLY', $acc['notice'] !== '' ? $acc['notice'] : '云端现在不能写入', 403); }
        if (!self::supportsCreate((string) ($ctx['license']['storage_version'] ?? ''))) {
            throw new CloudFault('UPGRADE_REQUIRED', '储存端版本太旧，不支持离线新建项目，请先把储存端升级到最新版', 409);
        }
        $shareId = trim((string) ($in['share_id'] ?? ''));
        if (!self::can($ctx, $shareId, 'upload')) { throw new CloudFault('FORBIDDEN', '没有这个共享的上传权限，无法建项目', 403); }
        $sh = $this->db->fetchOne("SELECT detail_json FROM storaged_acl_shares WHERE license_id = ? AND share_id = ? AND kind = 'project'", [$lid, $shareId]);
        $d = $sh ? json_decode((string) ($sh['detail_json'] ?? ''), true) : null;
        if (!is_array($d) || !isset($d['categories'])) { throw new CloudFault('NOT_FOUND', '找不到这个共享的设置，等储存端上线同步一次后再试', 409); }
        if (!empty($d['no_create'])) { throw new CloudFault('FORBIDDEN', '该共享不允许新建项目', 403); }
        $name = self::cleanName($in['name'] ?? '');
        $name = rtrim($name, ' .');
        if ($name === '') { throw new CloudFault('INVALID_INPUT', '项目名称不合法', 400); }
        $types = array_values((array) ($d['types'] ?? []));
        $type = trim((string) ($in['type'] ?? ''));
        if ($types !== [] && !in_array($type, $types, true)) { throw new CloudFault('INVALID_INPUT', '请选择业务类型', 400); }
        if ($types === []) { $type = ''; }
        $tpl = array_values((array) ($d['categories'] ?? []));
        $cats = [];
        foreach ((array) ($in['categories'] ?? []) as $c) {
            $c = trim((string) $c);
            if ($c === '' || in_array($c, $cats, true)) { continue; }
            if (!in_array($c, $tpl, true)) { throw new CloudFault('INVALID_INPUT', '分类「' . $c . '」不在共享的模板里', 400); }
            $cats[] = $c;
        }
        if ($cats === []) { $cats = $tpl; }
        if ($cats === []) { throw new CloudFault('INVALID_INPUT', '至少要有一个分类', 400); }
        $devId = (string) $ctx['device']['device_id'];
        foreach ($this->db->fetchAll('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND share_id = ?', [$lid, $shareId]) ?: [] as $p) {
            if (mb_strtolower($p['name']) !== mb_strtolower($name)) { continue; }
            // 储存端上报的项目不带业务类型，同名就算重名；离线新建的按业务类型区分（本地目录是「类型/项目名」）
            if (!empty($p['pending']) && (string) $p['type'] !== $type) { continue; }
            // 同一台电脑重复点（或网络重试）：直接用已经建好的那个
            if (!empty($p['pending']) && $p['created_device'] === $devId) {
                return $this->createdView($p);
            }
            throw new CloudFault('EXISTS', '这个共享里已经有同名项目「' . $p['name'] . '」', 409);
        }
        $pid = bin2hex(random_bytes(8));
        $by = mb_substr((string) ($ctx['device']['account_name'] ?? '') !== '' ? (string) $ctx['device']['account_name'] : (string) ($ctx['user']['username'] ?? ''), 0, 32);
        $this->scanTransaction($lid,function() use ($lid,$shareId,$pid,$name,$cats,$type,$by,$devId) {
            $inherited=in_array($shareId,$this->retainShareIDs($lid),true);
            $this->db->execute(
                'INSERT INTO pm_cloud_projects (license_id, share_id, project_id, name, categories_json, retain, pending, type, created_by, created_device) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)',
                [$lid,$shareId,$pid,$name,json_encode($cats,JSON_UNESCAPED_UNICODE),$inherited?1:0,$type,$by,$devId]
            );
            if ($inherited) { $this->db->execute("INSERT INTO pm_cloud_mirror_policy(license_id,kind,scope_id) VALUES (?,'inherited',?)",[$lid,$pid]); }
        });
        return $this->createdView($this->db->fetchOne('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [$lid, $pid]));
    }

    private function createdView(array $p) {
        $cats = json_decode((string) $p['categories_json'], true);
        return ['id' => $p['project_id'], 'name' => $p['name'], 'categories' => is_array($cats) ? $cats : [], 'retain' => (bool)$p['retain'], 'pending' => true, 'type' => (string) ($p['type'] ?? '')];
    }

    /**
     * 储存端建离线新建项目的回执。
     * ok + 没有 existing_id：按云端 ID 建好了；ok + existing_id：本地已有同名项目，离线上传改投那个项目；
     * ok=false：建不了（共享没了、不许新建等），这个项目里的离线上传一起拒收。
     */
    public function storageProjectCreated(array $license, array $in) {
        $lid = (int) $license['id'];
        $pid = trim((string) ($in['project_id'] ?? ''));
        $p = $this->db->fetchOne('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [$lid, $pid]);
        if (!$p || empty($p['pending'])) { return ['state' => 'done']; }
        if (!empty($in['ok'])) {
            $to = trim((string) ($in['existing_id'] ?? ''));
            if ($to === '' || $to === $pid) {
                $this->db->execute('UPDATE pm_cloud_projects SET pending = 0 WHERE id = ?', [(int) $p['id']]);
                return ['state' => 'created'];
            }
            if (!preg_match('/^[A-Za-z0-9_-]{1,64}$/', $to)) { throw new CloudFault('INVALID_INPUT', '项目 ID 无效', 400); }
            $this->db->execute("UPDATE pm_cloud_files SET project_id = ? WHERE license_id = ? AND project_id = ? AND role = 'staged'", [$to, $lid, $pid]);
            $this->db->execute('DELETE FROM pm_cloud_projects WHERE id = ?', [(int) $p['id']]);
            return ['state' => 'merged'];
        }
        $reason = mb_substr('离线新建项目没建成：' . trim((string) ($in['reason'] ?? '储存端拒绝')), 0, 200);
        $this->db->execute(
            "UPDATE pm_cloud_files SET state = 'rejected', note = ?, landed_at = NOW() WHERE license_id = ? AND project_id = ? AND role = 'staged' AND state IN ('ready','uploading')",
            [$reason, $lid, $pid]
        );
        $this->db->execute('DELETE FROM pm_cloud_projects WHERE id = ?', [(int) $p['id']]);
        $this->gc($lid, 5);
        return ['state' => 'rejected'];
    }

    // ------------------------------------------------------------------ 测速

    /**
     * 用户端测云端上传速度：签一个 5 分钟有效的 PUT 地址，用户端传 SPEEDTEST_BYTES 计时，测完调 clientSpeedTestDone 删掉。
     * 测试数据不计容量和流量；没回报的由 gc 一小时后补删。
     */
    public function clientSpeedTest(array $ctx) {
        $lid = (int) $ctx['license']['id'];
        $acc = $this->access($ctx['license']);
        if (!$acc['upload']) { throw new CloudFault('CLOUD_READONLY', $acc['notice'] !== '' ? $acc['notice'] : '云端现在不能上传', 403); }
        $dev = (string) $ctx['device']['device_id'];
        $last = $this->db->fetchOne('SELECT created_at FROM pm_cloud_speedtests WHERE license_id = ? AND device_id = ? ORDER BY id DESC LIMIT 1', [$lid, $dev]);
        if ($last && time() - strtotime($last['created_at']) < self::SPEEDTEST_EVERY) {
            throw new CloudFault('TOO_SOON', '刚测过，过几分钟再测', 409);
        }
        $key = 'pm/' . $lid . '/speedtest/' . bin2hex(random_bytes(8));
        $this->db->execute('INSERT INTO pm_cloud_speedtests (license_id, device_id, object_key, created_at) VALUES (?, ?, ?, ?)', [$lid, $dev, $key, date('Y-m-d H:i:s')]);
        $row = $this->db->fetchOne('SELECT id FROM pm_cloud_speedtests WHERE license_id = ? AND object_key = ?', [$lid, $key]);
        return ['id' => (int) $row['id'], 'url' => $this->cos()->presign('PUT', $key, [], 300), 'bytes' => self::SPEEDTEST_BYTES];
    }

    public function clientSpeedTestDone(array $ctx, $id) {
        $row = $this->db->fetchOne('SELECT * FROM pm_cloud_speedtests WHERE id = ? AND license_id = ? AND device_id = ?', [(int) $id, (int) $ctx['license']['id'], (string) $ctx['device']['device_id']]);
        if (!$row || (int) $row['deleted'] === 1) { return; }
        try { $this->cos()->delete($row['object_key']); } catch (\Exception $e) { return; /* gc 再删 */ }
        $this->db->execute('UPDATE pm_cloud_speedtests SET deleted = 1 WHERE id = ?', [(int) $row['id']]);
    }

    // ------------------------------------------------------------------ 上传

    private static function cleanName($name) {
        $name = trim((string) $name);
        if ($name === '' || $name === '.' || $name === '..' || mb_strlen($name) > 120 || preg_match('#[\\\\/:*?"<>|\x00-\x1f]#u', $name)) {
            throw new CloudFault('INVALID_INPUT', '文件名不合法', 400);
        }
        return $name;
    }

    private static function cleanRel($rel) {
        $rel = trim(str_replace('\\', '/', (string) $rel), '/');
        if ($rel === '' || $rel === '.') { return ''; }
        $parts = [];
        foreach (explode('/', $rel) as $seg) {
            if ($seg === '' || $seg === '.') { continue; }
            $parts[] = self::cleanName($seg);
        }
        $rel = implode('/', $parts);
        if (mb_strlen($rel) > 500) { throw new CloudFault('INVALID_INPUT', '目录层级太深', 400); }
        return $rel;
    }

    private function projectRow($lid, $shareId, $projectId) {
        $p = $this->db->fetchOne('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [(int) $lid, (string) $projectId]);
        if (!$p || $p['share_id'] !== $shareId) { throw new CloudFault('NOT_FOUND', '项目不存在或已被移走，等储存端上线后再试', 409); }
        return $p;
    }

    private static function partSize($size) {
        $p = self::MIN_PART;
        while ($size > $p * self::MAX_PARTS) { $p *= 2; }
        return $p;
    }

    private static function partCount($size, $part) {
        return max(1, (int) ceil($size / $part));
    }

    /**
     * 开始或续传一次上传。op_id 由调用方生成并在重试时复用：同一个 op_id 只会有一行、一个 COS 会话。
     * $who: ['role'=>staged|mirror, 'device_id', 'user_id', 'account_name']
     */
    private function beginUpload(array $license, array $who, array $in) {
        $lid = (int) $license['id'];
        $op = strtolower(trim((string) ($in['op_id'] ?? '')));
        if (!preg_match('/^[a-f0-9]{32}$/', $op)) { throw new CloudFault('INVALID_INPUT', '操作 ID 无效', 400); }
        $row = $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE license_id = ? AND op_id = ?', [$lid, $op]);
        if (!$row) {
            $shareId = trim((string) ($in['share_id'] ?? ''));
            $projectId = trim((string) ($in['project_id'] ?? ''));
            $rootAware=$who['role']==='mirror' && self::rootAware($in);
            $category=self::mirrorCategory($in,$rootAware);
            $rel = self::cleanRel($in['rel_dir'] ?? '');
            $name = self::cleanName($in['name'] ?? '');
            if ($rootAware && ($category!==($in['category'] ?? null) || $rel!==($in['rel_dir'] ?? null) || $name!==($in['name'] ?? null))) {
                throw new CloudFault('INVALID_INPUT','镜像路径必须为规范的项目相对路径',400);
            }
            $size = (int) ($in['size'] ?? -1);
            $sha = strtolower(trim((string) ($in['sha256'] ?? '')));
            if ($size < 0 || $size > self::MAX_SIZE) { throw new CloudFault('INVALID_INPUT', '文件大小不合法（单个最大 50GB）', 400); }
            if (!preg_match('/^[a-f0-9]{64}$/', $sha)) { throw new CloudFault('INVALID_INPUT', '文件校验值无效', 400); }
            $p = $who['role'] === 'scan' ? ['categories_json' => '[]'] : $this->projectRow($lid, $shareId, $projectId);
            self::checkMirrorLocation($p,$category,$rel,$name,$rootAware);
            $fastMirror = $who['role'] === 'mirror' && ($in['manifest_protocol'] ?? 0) === 1;
            if ($fastMirror) {
                $access = $this->access($license);
                if (!$access['upload']) {
                    throw new CloudFault('CLOUD_READONLY', $access['notice'] ?: '这台储存端还没开通云端服务', 403);
                }
            } else {
                $this->checkQuota($license, $size);
            }
            $metered = !empty($who['metered']);
            if ($metered) { $this->traffic()->checkUpload($license, $size); }
            $part = self::partSize($size);
            $key = 'pm/' . $lid . '/' . date('Ym') . '/' . $op . '-' . bin2hex(random_bytes(4));
            $uploadId = $this->cos()->initMultipart($key);
            try {
                // 同一储存端的预留排队：锁住授权行后再算一次用量，并发上传不会一起越过配额
                $this->db->beginTransaction();
                try {
                    $this->db->fetchOne('SELECT id FROM storaged_licenses WHERE id = ? FOR UPDATE', [$lid]);
                    if ($who['role'] === 'scan') { $this->scanDraft($lid, $shareId, $projectId); }
                    if ($who['role'] === 'mirror') {
                        $p=$this->retainedMirrorProject($lid,$projectId);
                        if ($p['share_id']!==$shareId) { throw new CloudFault('MIRROR_CHANGED','项目所属共享已改变',409); }
                        if ($rootAware) { self::checkMirrorLocation($p,$category,$rel,$name,true); }
                    }
                    if ($fastMirror) {
                        $this->checkMirrorReservation($license, $size);
                    } else {
                        $this->checkQuota($license, $size);
                    }
                    if ($metered) { $this->traffic()->checkUpload($license, $size); }
                    $this->db->execute(
                        "INSERT INTO pm_cloud_files (license_id, op_id, role, state, share_id, project_id, category, rel_dir, name, size, sha256, object_key, part_size, cos_upload_id, device_id, user_id, account_name, metered)
                         VALUES (?, ?, ?, 'uploading', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                        [$lid, $op, $who['role'], $shareId, $projectId, $category, $rel, $name, $size, $sha, $key, $part, $uploadId,
                         (string) ($who['device_id'] ?? ''), (int) ($who['user_id'] ?? 0), mb_substr((string) ($who['account_name'] ?? ''), 0, 32), $metered ? 1 : 0]
                    );
                    $this->db->commit();
                } catch (\Throwable $e) {
                    $this->db->rollBack();
                    throw $e;
                }
            } catch (\Exception $e) {
                try { $this->cos()->abortMultipart($key, $uploadId); } catch (\Exception $ignored) {}
                $row = $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE license_id = ? AND op_id = ?', [$lid, $op]);
                if (!$row) { throw $e; }
            }
            $row = $row ?: $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE license_id = ? AND op_id = ?', [$lid, $op]);
        }
        if ($who['role']==='mirror' && self::rootAware($in)) {
            if ($row['project_id']!==($in['project_id'] ?? null) || $row['share_id']!==($in['share_id'] ?? null) ||
                $row['category']!==($in['category'] ?? null) || $row['rel_dir']!==($in['rel_dir'] ?? null) ||
                $row['name']!==($in['name'] ?? null) || (int)$row['size']!==($in['size'] ?? null) || $row['sha256']!==($in['sha256'] ?? null)) {
                throw new CloudFault('MIRROR_CHANGED','镜像操作与当前路径或内容不一致',409);
            }
        }
        if ($who['role'] === 'scan' && ($row['share_id'] !== $in['share_id'] || $row['name'] !== $in['name'] || $row['sha256'] !== $in['sha256'] || (int) $row['size'] !== (int) $in['size'])) { throw new CloudFault('INVALID_INPUT', '文件修订不匹配', 409); }
        if ($row['role'] !== $who['role']) { throw new CloudFault('INVALID_INPUT', '操作 ID 冲突', 409); }
        if ($row['state'] !== 'uploading') {
            return ['file_id' => (int) $row['id'], 'state' => $row['state'], 'done' => $row['state'] === 'ready', 'part_size' => (int) $row['part_size'], 'parts' => []];
        }
        $have = $this->cos()->listParts($row['object_key'], $row['cos_upload_id']);
        if ($have === null) {
            // COS 上的会话没了（被清理或手动删了），这一行作废，调用方换个 op_id 重来
            $this->db->execute("UPDATE pm_cloud_files SET state = 'deleted', note = '分块会话已失效', deleted_at = NOW() WHERE id = ?", [(int) $row['id']]);
            throw new CloudFault('UPLOAD_EXPIRED', '上传会话已失效，请重新上传', 409);
        }
        $part = (int) $row['part_size'];
        $n = self::partCount((int) $row['size'], $part);
        $parts = [];
        for ($i = 1; $i <= $n; $i++) {
            $want = $i < $n ? $part : (int) $row['size'] - $part * ($n - 1);
            if (isset($have[$i]) && $have[$i][1] === $want) { continue; }
            $parts[] = ['n' => $i, 'url' => $this->cos()->presign('PUT', $row['object_key'], ['partNumber' => (string) $i, 'uploadId' => $row['cos_upload_id']], self::URL_TTL)];
        }
        return ['file_id' => (int) $row['id'], 'state' => 'uploading', 'done' => false, 'part_size' => $part, 'part_count' => $n, 'parts' => $parts];
    }

    private function checkQuota(array $license, $size) {
        $a = $this->access($license);
        if (!$a['upload']) {
            throw new CloudFault('CLOUD_READONLY', $a['notice'] !== '' ? $a['notice'] : '这台储存端还没开通云端服务', 403);
        }
        $used = $this->usedBytes((int) $license['id']);
        $quota = (int) $a['quota'];
        if ($used + $size > $quota) {
            throw new CloudFault('QUOTA_EXCEEDED', '云端空间不够：已用 ' . self::human($used) . '，共 ' . self::human($quota) . '，这个文件 ' . self::human($size), 409);
        }
    }

    /** 所有块到齐就在 COS 上合并，再按实际大小核对。 */
    private function finishUpload(array $license, $role, $fileId) {
        $row = $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ?', [(int) $fileId, (int) $license['id']]);
        if (!$row || $row['role'] !== $role) { throw new CloudFault('NOT_FOUND', '上传记录不存在', 409); }
        if ($row['state'] === 'ready') { return $row; }
        if ($row['state'] !== 'uploading') { throw new CloudFault('UPLOAD_EXPIRED', '上传已失效，请重新上传', 409); }
        $cos = $this->cos();
        $have = $cos->listParts($row['object_key'], $row['cos_upload_id']);
        if ($have === null) {
            // 可能是上一次合并其实成功了、只是没写库
            if ($cos->head($row['object_key']) === (int) $row['size']) {
                $this->markReady($row);
                return $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE id = ?', [(int) $row['id']]);
            }
            $this->db->execute("UPDATE pm_cloud_files SET state = 'deleted', note = '分块会话已失效', deleted_at = NOW() WHERE id = ?", [(int) $row['id']]);
            throw new CloudFault('UPLOAD_EXPIRED', '上传会话已失效，请重新上传', 409);
        }
        $part = (int) $row['part_size'];
        $n = self::partCount((int) $row['size'], $part);
        for ($i = 1; $i <= $n; $i++) {
            $want = $i < $n ? $part : (int) $row['size'] - $part * ($n - 1);
            if (!isset($have[$i]) || $have[$i][1] !== $want) {
                throw new CloudFault('UPLOAD_INCOMPLETE', '第 ' . $i . ' 块还没传完', 409);
            }
        }
        if (count($have) !== $n) {
            throw new CloudFault('UPLOAD_INCOMPLETE', '分块数量不对，请重新上传', 409);
        }
        $cos->completeMultipart($row['object_key'], $row['cos_upload_id'], $have);
        $got = $cos->head($row['object_key']);
        if ($got !== (int) $row['size']) {
            $this->db->execute("UPDATE pm_cloud_files SET state = 'deleting', note = '大小不符' WHERE id = ?", [(int) $row['id']]);
            throw new CloudFault('UPLOAD_INCOMPLETE', '云端文件大小不符，已作废，请重新上传', 409);
        }
        $this->markReady($row);
        return $this->db->fetchOne('SELECT * FROM pm_cloud_files WHERE id = ?', [(int) $row['id']]);
    }

    private function markReady(array $row) {
        $save=function () use ($row) {
            $id=(int)$row['id'];
            if (!$this->db->execute("UPDATE pm_cloud_files SET state='ready', ready_at=NOW() WHERE id=? AND state='uploading'",[$id])) {
                // A cancelled upload may have finished in COS after GC. Queue that object again.
                $this->db->execute("UPDATE pm_cloud_files SET state='deleting',deleted_at=NULL WHERE id=? AND state='deleted'",[$id]);
                $now=$this->db->fetchOne('SELECT state FROM pm_cloud_files WHERE id=?',[$id]);
                return ($now['state'] ?? '')==='ready';
            }
            if ($row['role']==='mirror') {
                if ($row['category']==='') { $this->rememberProjectRoot((int)$row['license_id'],$row['project_id']); }
                // applyProjects may have moved the project while COS was completing the upload.
                $current=$this->db->fetchOne('SELECT share_id FROM pm_cloud_files WHERE id=?',[$id]);
                $aliases=self::mirrorPhysicalAliases($row['category'],$row['rel_dir']);
                $table=$this->adminPdo()->getAttribute(\PDO::ATTR_DRIVER_NAME)==='mysql'
                    ? 'pm_cloud_files FORCE INDEX (idx_scan_reuse)' : 'pm_cloud_files';
                $this->db->execute("UPDATE $table SET state='deleting',note='被新版替换'
                    WHERE license_id=? AND share_id=? AND name=? AND project_id=? AND role='mirror' AND state='ready' AND id<>?
                    AND ((category=? AND rel_dir=?) OR (category=? AND rel_dir=?))",
                    array_merge([(int)$row['license_id'],$current['share_id'],$row['name'],$row['project_id'],$id],$aliases));
            }
            return true;
        };
        // Mirror publication, policy changes and metadata-only moves share the same license lock.
        $ready=$row['role']==='mirror' ? $this->scanTransaction((int)$row['license_id'],$save) : $save();
        if (!$ready) { throw new CloudFault('UPLOAD_EXPIRED','上传已取消',409); }
    }

    public function clientUploadInit(array $ctx, array $in) {
        $shareId = trim((string) ($in['share_id'] ?? ''));
        if (!self::can($ctx, $shareId, 'upload')) { throw new CloudFault('FORBIDDEN', '没有这个共享的上传权限', 403); }
        if (($in['category'] ?? null)===self::rootFilesLabel() || ($in['category'] ?? null)==='') {
            throw new CloudFault('FORBIDDEN','项目根目录云端副本只支持浏览和下载',403);
        }
        $op = strtolower(trim((string) ($in['op_id'] ?? '')));
        $old = $this->db->fetchOne('SELECT device_id FROM pm_cloud_files WHERE license_id = ? AND op_id = ?', [(int) $ctx['license']['id'], $op]);
        if ($old && $old['device_id'] !== $ctx['device']['device_id']) { throw new CloudFault('FORBIDDEN', '操作 ID 冲突', 409); }
        // 储存端在线、用户在云端页主动上传才计流量；连不上储存端时自动转云端（via=fallback）和老版本用户端不算
        $metered = !$old && self::storageOnline($ctx['license']) && (string) ($in['via'] ?? '') === 'manual';
        return $this->beginUpload($ctx['license'], [
            'role' => 'staged', 'device_id' => $ctx['device']['device_id'], 'user_id' => (int) $ctx['user']['id'],
            'account_name' => (string) ($ctx['device']['account_name'] !== '' ? $ctx['device']['account_name'] : $ctx['user']['username']),
            'metered' => $metered,
        ], $in);
    }

    public function clientUploadComplete(array $ctx, $fileId) {
        $row = $this->db->fetchOne('SELECT device_id FROM pm_cloud_files WHERE id = ? AND license_id = ?', [(int) $fileId, (int) $ctx['license']['id']]);
        if (!$row || $row['device_id'] !== $ctx['device']['device_id']) { throw new CloudFault('NOT_FOUND', '上传记录不存在', 409); }
        $r = $this->finishUpload($ctx['license'], 'staged', $fileId);
        return ['file_id' => (int) $r['id'], 'state' => $r['state']];
    }

    public function clientUploadAbort(array $ctx, $fileId) {
        $row = $this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ? AND role = 'staged'", [(int) $fileId, (int) $ctx['license']['id']]);
        if (!$row || $row['device_id'] !== $ctx['device']['device_id']) { return; }
        if ($row['state'] === 'uploading') {
            try { $this->cos()->abortMultipart($row['object_key'], $row['cos_upload_id']); } catch (\Exception $e) {}
            $this->db->execute("UPDATE pm_cloud_files SET state = 'deleted', note = '用户取消', deleted_at = NOW() WHERE id = ?", [(int) $row['id']]);
        }
    }

    /** 本机提交过的离线上传现在走到哪一步了（按 op_id 查）。 */
    public function clientUploadStates(array $ctx, array $ops) {
        $clean = [];
        foreach (array_slice($ops, 0, 500) as $o) {
            $o = strtolower(trim((string) $o));
            if (preg_match('/^[a-f0-9]{32}$/', $o)) { $clean[] = $o; }
        }
        if ($clean === []) { return []; }
        $ph = implode(',', array_fill(0, count($clean), '?'));
        $rows = $this->db->fetchAll(
            "SELECT op_id, id, role, state, landed_name, landed_at, note FROM pm_cloud_files WHERE license_id = ? AND device_id = ? AND op_id IN ($ph)",
            array_merge([(int) $ctx['license']['id'], $ctx['device']['device_id']], $clean)
        ) ?: [];
        $out = [];
        foreach ($rows as $r) {
            $landed = $r['landed_at'] !== null;
            $out[$r['op_id']] = [
                'file_id' => (int) $r['id'],
                'state' => $r['state'] === 'rejected' ? 'rejected' : ($landed ? 'landed' : $r['state']),
                'landed_name' => (string) $r['landed_name'],
                'note' => (string) $r['note'],
            ];
        }
        return $out;
    }

    // ------------------------------------------------------------------ 浏览与下载

    /** 某个目录下云端能拿到的文件和子目录。 */
    public function clientList(array $ctx, array $q) {
        $shareId = trim((string) ($q['share_id'] ?? ''));
        if (!self::can($ctx, $shareId, 'download') && !self::can($ctx, $shareId, 'upload')) { throw new CloudFault('FORBIDDEN', '没有这个共享的权限', 403); }
        $lid = (int) $ctx['license']['id'];
        $p = $this->projectRow($lid, $shareId, trim((string) ($q['project_id'] ?? '')));
        $category = $this->projectBrowserCategory($ctx,$shareId,$q);
        $rel = self::cleanRel($q['rel_dir'] ?? '');
        if ($category==='' || isset($q['limit']) || !empty($q['query'])) {
            return $this->projectFilePage($lid,$shareId,$p,$category,$rel,$q);
        }
        $rows = $this->db->fetchAll(
            "SELECT id, role, rel_dir, name, size, sha256, account_name, ready_at, landed_at FROM pm_cloud_files
             WHERE license_id = ? AND project_id = ? AND category = ? AND state = 'ready' AND (rel_dir = ? OR rel_dir LIKE ? ESCAPE '!')
             ORDER BY name LIMIT 5000",
            [$lid, $p['project_id'], $category, $rel, ($rel === '' ? '' : str_replace(['!', '%', '_'], ['!!', '!%', '!_'], $rel) . '/') . '%']
        ) ?: [];
        $files = [];
        $dirs = [];
        foreach ($rows as $r) {
            if ($r['rel_dir'] === $rel) {
                $files[] = [
                    'id' => (int) $r['id'], 'name' => $r['name'], 'size' => (int) $r['size'], 'sha256' => $r['sha256'],
                    'pending' => $r['role'] === 'staged', 'by' => (string) $r['account_name'], 'time' => (string) ($r['ready_at'] ?? ''),
                ];
                continue;
            }
            $rest = $rel === '' ? $r['rel_dir'] : substr($r['rel_dir'], strlen($rel) + 1);
            $first = explode('/', $rest)[0];
            if ($first !== '') { $dirs[$first] = true; }
        }
        ksort($dirs, SORT_STRING);
        return ['retain' => (bool) $p['retain'], 'dirs' => array_keys($dirs), 'files' => $files];
    }

    /** 交给 nginx 从 COS 内网读取并转发，PHP 进程立刻释放。 */
    public function sendDownload(array $row) {
        $url = $this->cos()->presign('GET', $row['object_key'], [], self::DOWNLOAD_TTL);
        $u = parse_url($url);
        header('X-Accel-Redirect: ' . (($row['role'] ?? '') === 'scan' ? '/_pmscan_cos/' : self::NGINX_PREFIX) . $u['host'] . $u['path'] . '?' . $u['query']);
        header('X-Accel-Buffering: no');
        header('Content-Type: application/octet-stream');
        header("Content-Disposition: attachment; filename*=UTF-8''" . rawurlencode($row['name']));
        header('X-Cloud-Size: ' . (int) $row['size']);
        header('X-Cloud-Sha256: ' . $row['sha256']);
        header('Cache-Control: no-store');
        exit;
    }

    public function clientDownloadRow(array $ctx, $fileId) {
        $row = $this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ? AND role <> 'scan' AND state = 'ready'", [(int) $fileId, (int) $ctx['license']['id']]);
        if (!$row) { throw new CloudFault('NOT_FOUND', '云端没有这个文件了', 409); }
        $this->requireDownload($ctx['license']);
        $row=$this->currentProjectFileShare($row);
        if (!self::can($ctx, $row['share_id'], 'download')) {
            // 自己离线传上去还没被接收的，没下载权限也能取回
            if (!($row['role'] === 'staged' && $row['device_id'] === $ctx['device']['device_id'])) {
                throw new CloudFault('FORBIDDEN', '没有这个共享的下载权限', 403);
            }
        }
        return $row;
    }

    // ------------------------------------------------------------------ 储存端

    public function storageLicense($installId, $refresh) {
        return StoragedLicense::findBoundByRefresh($this->db, (string) $installId, (string) $refresh);
    }

    /**
     * 储存端每轮同步：上报项目目录结构，领取待接收的离线上传和要镜像的项目。
     * $projects: [{share_id, project_id, name, categories:[...]}]
     */
    public function storageSync(array $license, $projects) {
        $lid = (int) $license['id'];
        $acc = $this->access($license);
        if ($acc['mode'] === 'none') {
            return ['enabled' => false];
        }
        if ($projects !== null) {
            $this->scanTransaction($lid, function () use ($lid, $projects) {
                $this->applyProjects($lid, $projects);
                $this->reconcileMirrorRetention($lid);
            });
        }
        $this->gc($lid, 30);

        $pending = $this->db->fetchAll(
            "SELECT id, op_id, share_id, project_id, category, rel_dir, name, size, sha256, account_name, device_id, user_id, ready_at, metered
             FROM pm_cloud_files WHERE license_id = ? AND role = 'staged' AND state = 'ready' ORDER BY id LIMIT 200",
            [$lid]
        ) ?: [];
        $creating = [];
        $create = [];
        foreach ($this->db->fetchAll('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND pending = 1 ORDER BY id', [$lid]) ?: [] as $p) {
            $creating[$p['project_id']] = true;
            $cats = json_decode((string) $p['categories_json'], true);
            $create[] = ['project_id' => $p['project_id'], 'share_id' => $p['share_id'], 'name' => $p['name'], 'type' => (string) $p['type'],
                'categories' => is_array($cats) ? $cats : [], 'by' => (string) $p['created_by'], 'device_id' => (string) $p['created_device']];
        }
        $land = [];
        $downLeft = null;
        $held = 0;
        foreach ($pending as $r) {
            // 项目还没在储存端建出来：先不下发，免得被当成「项目不存在」拒收
            if (isset($creating[$r['project_id']])) { continue; }
            if (!empty($r['metered'])) {
                // 计费上传收回本地要用下载流量；不够的先留在云端，买了流量包或下个月再收
                if ($downLeft === null) { $downLeft = $this->traffic()->left($license)['down']; }
                if ((int) $r['size'] > $downLeft) { $held++; continue; }
                $downLeft -= (int) $r['size'];
            }
            $land[] = [
                'file_id' => (int) $r['id'], 'op_id' => $r['op_id'], 'share_id' => $r['share_id'], 'project_id' => $r['project_id'],
                'category' => $r['category'], 'rel_dir' => $r['rel_dir'], 'name' => $r['name'], 'size' => (int) $r['size'],
                'sha256' => $r['sha256'], 'by' => (string) $r['account_name'], 'device_id' => $r['device_id'],
                'account_id' => (int) $r['user_id'], 'uploaded_at' => (string) $r['ready_at'],
                'metered' => !empty($r['metered']), // 储存端在线时主动传的（计流量），否则是离线时传的
            ];
        }
        $retain = [];
        foreach ($this->db->fetchAll('SELECT project_id FROM pm_cloud_projects WHERE license_id = ? AND retain = 1', [$lid]) ?: [] as $r) {
            $retain[] = $r['project_id'];
        }
        // 过期后不再推镜像；没解锁时也不领取（领了也下载不了）
        return [
            'enabled' => true,
            'quota' => $acc['quota'],
            'used' => $this->usedBytes($lid),
            'land' => $acc['download'] ? $land : [],
            'create_projects' => $create,
            'traffic_held' => $held,
            'retain_projects' => $acc['upload'] ? $retain : [],
            'notice' => $acc['notice'],
        ];
    }

    /** 储存端上报的项目目录结构；没出现的项目视为本地已删除。 */
    private function applyProjects($lid, array $projects) {
        if (count($projects) > 5000) { throw new CloudFault('INVALID_INPUT', '项目数量超出上限', 400); }
        $old = [];
        foreach ($this->db->fetchAll('SELECT project_id, share_id, name, categories_json, pending FROM pm_cloud_projects WHERE license_id = ?', [$lid]) ?: [] as $r) {
            $old[$r['project_id']] = $r;
        }
        $seen = [];
        foreach ($projects as $p) {
            if (!is_array($p)) { continue; }
            $pid = trim((string) ($p['project_id'] ?? ''));
            $sid = trim((string) ($p['share_id'] ?? ''));
            if (!preg_match('/^[A-Za-z0-9_-]{1,64}$/', $pid) || !preg_match('/^[A-Za-z0-9_-]{1,64}$/', $sid)) { continue; }
            $name = mb_substr(trim((string) ($p['name'] ?? '')), 0, 200);
            $cats = [];
            foreach ((array) ($p['categories'] ?? []) as $c) {
                $c = trim((string) $c);
                if ($c !== '' && mb_strlen($c) <= 100) { $cats[] = $c; }
            }
            $cj = json_encode(array_values(array_unique($cats)), JSON_UNESCAPED_UNICODE);
            $seen[$pid] = true;
            $o = $old[$pid] ?? null;
            if ($o && $o['share_id'] === $sid && $o['name'] === $name && $o['categories_json'] === $cj && empty($o['pending'])) { continue; }
            if ($o) {
                if ($o['share_id'] !== $sid) {
                    // Mirror bytes remain valid. Authorize downloads against the project's new share.
                    $this->db->execute("UPDATE pm_cloud_files SET share_id=? WHERE license_id=? AND project_id=? AND share_id<>? AND role='mirror' AND state IN ('ready','uploading')", [$sid,$lid,$pid,$sid]);
                }
                // 离线新建的项目出现在储存端上报里，说明已经建好了
                $this->db->execute('UPDATE pm_cloud_projects SET share_id = ?, name = ?, categories_json = ?, pending = 0 WHERE license_id = ? AND project_id = ?', [$sid, $name, $cj, $lid, $pid]);
            } else {
                $this->db->execute('INSERT INTO pm_cloud_projects (license_id, share_id, project_id, name, categories_json) VALUES (?, ?, ?, ?, ?)', [$lid, $sid, $pid, $name, $cj]);
            }
        }
        foreach ($old as $pid => $o) {
            if (!isset($seen[$pid]) && empty($o['pending'])) {
                // 本地删了的项目：镜像随之清掉；没接收的离线上传留着，储存端那边会报「项目不存在」后拒收
                $this->db->execute('DELETE FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [$lid, $pid]);
                $this->db->execute("UPDATE pm_cloud_files SET state = 'deleting', note = '项目已删除' WHERE license_id = ? AND project_id = ? AND role = 'mirror' AND state IN ('ready','uploading')", [$lid, $pid]);
            }
        }
    }

    public function storageDownloadRow(array $license, $fileId) {
        $row = $this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ? AND role <> 'scan' AND state = 'ready'", [(int) $fileId, (int) $license['id']]);
        if (!$row) { throw new CloudFault('NOT_FOUND', '云端没有这个文件了', 409); }
        $this->requireDownload($license);
        return $row;
    }

    /**
     * 储存端接收回执。ok=true：已落盘为 final_name（同名另存时与原名不同）。
     * 云端保留项目的文件转成镜像继续留着；其他的删 COS 释放空间。
     */
    public function storageLanded(array $license, array $in) {
        $lid = (int) $license['id'];
        $result=$this->scanTransaction($lid,function() use ($lid,$in) {
            $row = $this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id = ? AND license_id = ? AND role IN ('staged','mirror') FOR UPDATE", [(int) ($in['file_id'] ?? 0), $lid]);
            if (!$row || ($row['role']==='mirror' && $row['landed_at']===null)) { throw new CloudFault('NOT_FOUND', '记录不存在', 409); }
            if ($row['landed_at'] !== null || $row['state'] === 'rejected') { return ['state' => $row['state']]; }
            if ($row['state'] !== 'ready') { throw new CloudFault('INVALID_INPUT', '文件状态不对：' . $row['state'], 409); }
            if (empty($in['ok'])) {
                $reason = mb_substr(trim((string) ($in['reason'] ?? '储存端拒收')), 0, 200);
                $this->db->execute("UPDATE pm_cloud_files SET state = 'rejected', note = ?, landed_at = NOW() WHERE id = ?", [$reason, (int) $row['id']]);
                return ['state' => 'rejected'];
            }
            $final = self::cleanName($in['final_name'] ?? $row['name']);
            $sha = strtolower(trim((string) ($in['sha256'] ?? '')));
            if ($sha !== $row['sha256']) { throw new CloudFault('INVALID_INPUT', '回执校验值与上传时不一致', 409); }
            $p = $this->db->fetchOne('SELECT share_id,retain FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [$lid, $row['project_id']]);
            if ($p && (int) $p['retain'] === 1) {
                $this->db->execute("UPDATE pm_cloud_files SET role = 'mirror', share_id=?, name = ?, landed_name = ?, landed_at = NOW() WHERE id = ?", [$p['share_id'], $final, $final, (int) $row['id']]);
                // 同名旧镜像让位（落盘时覆盖的场景；离线上传一律另存，一般不会撞）
                $this->db->execute(
                    "UPDATE pm_cloud_files SET state = 'deleting', note = '被新版替换'
                     WHERE license_id = ? AND role = 'mirror' AND state = 'ready' AND project_id = ? AND category = ? AND rel_dir = ? AND name = ? AND id <> ?",
                    [$lid, $row['project_id'], $row['category'], $row['rel_dir'], $final, (int) $row['id']]
                );
                return ['state' => 'mirror'];
            }
            $this->db->execute("UPDATE pm_cloud_files SET state = 'deleting', landed_name = ?, landed_at = NOW(), note = '已被储存端接收' WHERE id = ?", [$final, (int) $row['id']]);
            return ['state' => 'landed'];
        });
        if (in_array($result['state'],['landed','rejected'],true)) { $this->gc($lid,5); }
        return $result;
    }

    /** 云端保留项目当前的镜像清单，储存端拿去和本地比对。 */
    public function storageMirrorList(array $license, $projectId) {
        $rows = $this->db->fetchAll(
            "SELECT id, category, rel_dir, name, size, sha256 FROM pm_cloud_files
             WHERE license_id = ? AND project_id = ? AND role = 'mirror' AND state = 'ready' AND category<>'' ORDER BY id",
            [(int) $license['id'], (string) $projectId]
        ) ?: [];
        $out = [];
        foreach ($rows as $r) {
            $out[] = ['file_id' => (int) $r['id'], 'category' => $r['category'], 'rel_dir' => $r['rel_dir'], 'name' => $r['name'], 'size' => (int) $r['size'], 'sha256' => $r['sha256']];
        }
        return $out;
    }

    public function storageMirrorInit(array $license, array $in) {
        $p = $this->db->fetchOne('SELECT retain FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [(int) $license['id'], trim((string) ($in['project_id'] ?? ''))]);
        if (!$p || (int) $p['retain'] !== 1) { throw new CloudFault('INVALID_INPUT', '这个项目没开云端保留', 409); }
        return $this->beginUpload($license, ['role' => 'mirror', 'account_name' => '储存端'], $in);
    }

    public function storageMirrorComplete(array $license, $fileId) {
        $r = $this->finishUpload($license, 'mirror', $fileId);
        return ['file_id' => (int) $r['id'], 'state' => $r['state']];
    }

    /** 本地已删除或已变化的镜像：标记删除。 */
    public function storageMirrorDrop(array $license, array $ids) {
        $clean = [];
        foreach (array_slice($ids, 0, 1000) as $id) {
            if ((int) $id > 0) { $clean[] = (int) $id; }
        }
        if ($clean === []) { return 0; }
        $ph = implode(',', array_fill(0, count($clean), '?'));
        $this->db->execute(
            "UPDATE pm_cloud_files SET state = 'deleting', note = '本地已删除' WHERE license_id = ? AND role = 'mirror' AND state = 'ready' AND category<>'' AND id IN ($ph)",
            array_merge([(int) $license['id']], $clean)
        );
        $this->gc((int) $license['id'], 30);
        return count($clean);
    }

    // ------------------------------------------------------------------ 项目开关（机主）

    public function projectsForOwner($licenseId) {
        $rows = $this->db->fetchAll(
            "SELECT p.project_id, p.share_id, p.name, p.retain, s.name AS share_name,
                    (SELECT COUNT(*) FROM pm_cloud_files f WHERE f.license_id = p.license_id AND f.project_id = p.project_id AND f.role = 'mirror' AND f.state = 'ready') AS mirror_count,
                    (SELECT COALESCE(SUM(size),0) FROM pm_cloud_files f WHERE f.license_id = p.license_id AND f.project_id = p.project_id AND f.state IN ('uploading','ready','deleting')) AS cloud_bytes
             FROM pm_cloud_projects p
             LEFT JOIN storaged_acl_shares s ON s.license_id = p.license_id AND s.share_id = p.share_id
             WHERE p.license_id = ? ORDER BY s.sort, s.name, p.name",
            [(int) $licenseId]
        ) ?: [];
        return $rows;
    }

    public function setRetain($licenseId, $projectId, $on) {
        $lid = (int) $licenseId;
        $p = $this->db->fetchOne('SELECT * FROM pm_cloud_projects WHERE license_id = ? AND project_id = ?', [$lid, (string) $projectId]);
        if (!$p) { throw new CloudFault('NOT_FOUND', '网站还没收到这个项目，请半分钟后再试', 409); }
        if ($on) {
            $lic = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [$lid]);
            $a = $lic ? $this->access($lic) : ['upload' => false, 'notice' => ''];
            if (!$a['upload']) { throw new CloudFault('CLOUD_READONLY', $a['notice'] !== '' ? $a['notice'] : '这台储存端还没开通云端服务（需 Ultra 会员）', 403); }
        }
        $this->scanTransaction($lid, function() use ($lid,$projectId,$on) {
            $p=$this->db->fetchOne('SELECT id,share_id FROM pm_cloud_projects WHERE license_id=? AND project_id=?',[$lid,$projectId]);
            if (!$p) { throw new CloudFault('NOT_FOUND','项目已移除',409); }
            if (!$on && $this->db->fetchOne("SELECT scope_id FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='share' AND scope_id=?",[$lid,$p['share_id']])) {
                throw new CloudFault('SHARE_RETAINED','此项目所属共享已开启云端保留，请先关闭共享开关',409);
            }
            $this->db->execute("DELETE FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='inherited' AND scope_id=?",[$lid,$projectId]);
            $this->db->execute('UPDATE pm_cloud_projects SET retain=? WHERE id=?',[$on?1:0,$p['id']]);
            if (!$on) { $this->queueProjectMirrors($lid,(string)$projectId); }
        });
        if (!$on) { $this->gc($lid,30); }
    }

    /** 储存端界面上开关云端保留（$on 为 null 只查），返回开着的项目。 */
    public function storageSetRetain(array $license, $projectId, $on) {
        $enabled=$this->licenseAllowed($license);
        if ($on !== null && $enabled) {
            $this->setRetain((int)$license['id'],trim((string)$projectId),$on);
        }
        return $this->mirrorPolicyState((int)$license['id'],$enabled);
    }

    public function summary($licenseId) {
        $lid = (int) $licenseId;
        $r = $this->db->fetchOne(
            "SELECT
                COALESCE(SUM(CASE WHEN role='staged' AND state='ready' THEN 1 ELSE 0 END),0) AS waiting,
                COALESCE(SUM(CASE WHEN role='mirror' AND state='ready' THEN 1 ELSE 0 END),0) AS mirrored
             FROM pm_cloud_files WHERE license_id = ?",
            [$lid]
        );
        return ['waiting' => (int) ($r['waiting'] ?? 0), 'mirrored' => (int) ($r['mirrored'] ?? 0), 'used' => $this->usedBytes($lid)];
    }

    // ------------------------------------------------------------------ 清理

    /** 删掉标记为待删的 COS 对象，取消超时没传完的分块上传。每次处理一小批。 */
    public function gc($licenseId, $limit = 30) {
        // 用户端没回报删除的测速数据，一小时后补删
        foreach ($this->db->fetchAll('SELECT id, object_key FROM pm_cloud_speedtests WHERE license_id = ? AND deleted = 0 AND created_at < ? LIMIT 20', [(int) $licenseId, date('Y-m-d H:i:s', time() - 3600)]) ?: [] as $st) {
            try { $this->cos()->delete($st['object_key']); } catch (\Exception $e) { continue; }
            $this->db->execute('UPDATE pm_cloud_speedtests SET deleted = 1 WHERE id = ?', [(int) $st['id']]);
        }
        try { $cos = $this->cos(); } catch (\Exception $e) { return; }
        $rows = $this->db->fetchAll(
            "SELECT id, object_key, state, cos_upload_id, ready_at FROM pm_cloud_files
             WHERE license_id = ? AND (state = 'deleting' OR (state = 'rejected' AND deleted_at IS NULL) OR (state = 'uploading' AND created_at < ?))
             ORDER BY id LIMIT " . (int) $limit,
            [(int) $licenseId, date('Y-m-d H:i:s', time() - self::STALE_UPLOAD_HOURS * 3600)]
        ) ?: [];
        foreach ($rows as $r) {
            try {
                if ($r['state'] === 'uploading') {
                    $cos->abortMultipart($r['object_key'], $r['cos_upload_id']);
                    $this->db->execute("UPDATE pm_cloud_files SET state = 'deleted', note = '超时未传完', deleted_at = NOW() WHERE id = ? AND state = 'uploading'", [(int) $r['id']]);
                    continue;
                }
                if ($r['ready_at'] === null && $r['cos_upload_id'] !== '') {
                    // 没传完就被删（如关闭云端保留）：分块会话不取消会一直占空间计费
                    $cos->abortMultipart($r['object_key'], $r['cos_upload_id']);
                }
                $cos->delete($r['object_key']);
                // 拒收的保留 rejected 状态，用户端还要看原因
                $this->db->execute("UPDATE pm_cloud_files SET state = ?, deleted_at = NOW() WHERE id = ? AND state = ?", [$r['state'] === 'rejected' ? 'rejected' : 'deleted', (int) $r['id'], $r['state']]);
            } catch (\Exception $e) {
                // 下一轮再试；空间在删成功之前照算
            }
        }
    }

    public static function human($b) {
        $b = (float) $b;
        foreach (['B', 'KB', 'MB', 'GB', 'TB'] as $u) {
            if ($b < 1024 || $u === 'TB') { return ($u === 'B' ? (string) (int) $b : number_format($b, 1)) . ' ' . $u; }
            $b /= 1024;
        }
        return '';
    }

    // ------------------------------------------------------------------ 表

    private static $ensured = false;

    public static function ensureTables($db) {
        if (self::$ensured) { return; }
        \App\Helpers\Schema::once($db, 'pm_cloud', [__FILE__, __DIR__ . '/ScanCloudActions.php', __DIR__ . '/ProjectShareRetention.php', __DIR__ . '/MirrorUploadQuota.php'], function () use ($db) { self::createTables($db); });
        self::$ensured = true;
    }

    private static function createTables($db) {
        self::createScanTables($db);
        self::createMirrorPolicyTable($db);
        self::createMirrorQuotaTable($db);
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_projects` (
            `id` INT(11) NOT NULL AUTO_INCREMENT,
            `license_id` INT(11) NOT NULL,
            `share_id` VARCHAR(64) NOT NULL,
            `project_id` VARCHAR(64) NOT NULL,
            `name` VARCHAR(200) NOT NULL DEFAULT '',
            `categories_json` TEXT,
            `retain` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '云端保留最新版',
            `pending` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '储存端离线时在云端新建、等储存端建出来',
            `type` VARCHAR(100) NOT NULL DEFAULT '' COMMENT '业务类型（离线新建时选的）',
            `created_by` VARCHAR(32) NOT NULL DEFAULT '',
            `created_device` VARCHAR(64) NOT NULL DEFAULT '',
            `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
            PRIMARY KEY (`id`),
            UNIQUE KEY `uk_license_project` (`license_id`, `project_id`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_files` (
            `id` BIGINT NOT NULL AUTO_INCREMENT,
            `license_id` INT(11) NOT NULL,
            `op_id` CHAR(32) NOT NULL COMMENT '调用方生成，重试复用',
            `role` VARCHAR(8) NOT NULL COMMENT 'staged/mirror',
            `state` VARCHAR(12) NOT NULL DEFAULT 'uploading',
            `share_id` VARCHAR(64) NOT NULL,
            `project_id` VARCHAR(64) NOT NULL,
            `category` VARCHAR(100) NOT NULL,
            `rel_dir` VARCHAR(500) NOT NULL DEFAULT '',
            `name` VARCHAR(200) NOT NULL,
            `size` BIGINT NOT NULL,
            `sha256` CHAR(64) NOT NULL,
            `object_key` VARCHAR(220) NOT NULL,
            `part_size` BIGINT NOT NULL,
            `cos_upload_id` VARCHAR(128) NOT NULL DEFAULT '',
            `device_id` VARCHAR(64) NOT NULL DEFAULT '',
            `user_id` INT(11) NOT NULL DEFAULT 0,
            `account_name` VARCHAR(32) NOT NULL DEFAULT '',
            `landed_name` VARCHAR(200) NOT NULL DEFAULT '',
            `note` VARCHAR(200) NOT NULL DEFAULT '',
            `metered` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '储存端在线时主动传到云端，计上传/下载流量',
            `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            `ready_at` DATETIME DEFAULT NULL,
            `landed_at` DATETIME DEFAULT NULL,
            `deleted_at` DATETIME DEFAULT NULL,
            PRIMARY KEY (`id`),
            UNIQUE KEY `uk_license_op` (`license_id`, `op_id`),
            KEY `idx_license_state` (`license_id`, `state`),
            KEY `idx_license_project` (`license_id`, `project_id`, `role`, `state`),
            KEY `idx_scan_reuse` (`license_id`, `share_id`, `name`(64), `size`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        // scanInit 靠「共享 + 路径哈希 + 大小 + 校验值」找现成的扫描文件（同步重来时复用，不重传）。
        // 以前没有这个索引，优化器按主键整表扫：两三万行时每次没命中约 20 ms，文件越多越慢。老库在这里补上。
        try { $db->execute('ALTER TABLE `pm_cloud_files` ADD KEY `idx_scan_reuse` (`license_id`, `share_id`, `name`(64), `size`)'); } catch (\Exception $e) { /* 索引已存在 */ }
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_accounts` (
            `license_id` INT(11) NOT NULL,
            `member_seen_at` DATETIME DEFAULT NULL COMMENT '最近一次确认机主是含云端的会员',
            `unlock_until` DATETIME DEFAULT NULL COMMENT '过期 30～90 天付费解锁取回到这个时间',
            `purged_at` DATETIME DEFAULT NULL COMMENT '过期满 90 天已删光',
            PRIMARY KEY (`license_id`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        foreach ([
            'pending' => "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '储存端离线时在云端新建、等储存端建出来'",
            'type' => "VARCHAR(100) NOT NULL DEFAULT '' COMMENT '业务类型（离线新建时选的）'",
            'created_by' => "VARCHAR(32) NOT NULL DEFAULT ''",
            'created_device' => "VARCHAR(64) NOT NULL DEFAULT ''",
        ] as $col => $def) {
            try { $db->execute("ALTER TABLE `pm_cloud_projects` ADD COLUMN `$col` $def"); } catch (\Exception $e) { /* 已有这一列 */ }
        }
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_speedtests` (
            `id` INT(11) NOT NULL AUTO_INCREMENT,
            `license_id` INT(11) NOT NULL,
            `device_id` VARCHAR(64) NOT NULL,
            `object_key` VARCHAR(220) NOT NULL,
            `deleted` TINYINT(1) NOT NULL DEFAULT 0,
            `created_at` DATETIME NOT NULL,
            PRIMARY KEY (`id`),
            KEY `idx_device` (`license_id`, `device_id`, `id`),
            KEY `idx_gc` (`license_id`, `deleted`, `created_at`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        // 后台「云端文件」的目录统计：每个目录节点一行（合计含子文件夹）。rev 是扫描共享的清单版本号，项目共享为空串；可以随时删掉重算。
        // 注意：线上开了 opcache（3 秒才检查文件变化），改完带建表语句的文件要过几秒再确认表真的建出来了（见 docs/deployment.md）
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_dir_stats` (
            `license_id` INT(11) NOT NULL,
            `share_id` VARCHAR(64) NOT NULL,
            `rev` CHAR(32) CHARACTER SET ascii NOT NULL DEFAULT '',
            `node_hash` CHAR(64) CHARACTER SET ascii NOT NULL,
            `parent_hash` CHAR(64) CHARACTER SET ascii NOT NULL,
            `label` VARCHAR(255) NOT NULL,
            `path` VARCHAR(500) NOT NULL DEFAULT '',
            `kind` TINYINT NOT NULL DEFAULT 0 COMMENT '0 共享 1 项目 2 分类 3 文件夹',
            `depth` SMALLINT NOT NULL DEFAULT 0,
            `project_id` VARCHAR(64) NOT NULL DEFAULT '',
            `category` VARCHAR(100) NOT NULL DEFAULT '',
            `files` INT NOT NULL DEFAULT 0,
            `dirs` INT NOT NULL DEFAULT 0 COMMENT '直下的子目录数',
            `bytes` BIGINT NOT NULL DEFAULT 0,
            `newest` BIGINT NOT NULL DEFAULT 0 COMMENT '最新修改时间（扫描共享是源文件时间，项目共享是就绪时间）',
            `computed_at` DATETIME NOT NULL,
            PRIMARY KEY (`license_id`,`share_id`,`rev`,`node_hash`),
            KEY `idx_pm_cloud_dir_stats_parent` (`license_id`,`share_id`,`rev`,`parent_hash`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        try { $db->execute("ALTER TABLE `pm_cloud_files` ADD COLUMN `metered` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '储存端在线时主动传到云端，计上传/下载流量'"); } catch (\Exception $e) { /* 已有 */ }
    }
}
