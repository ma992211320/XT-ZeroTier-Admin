<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';

use App\Helpers\DesktopApiException as CloudFault;
use App\Helpers\DesktopToken;
use App\Helpers\Security;
use App\Services\ProjectCloudService;

/**
 * XT项目管理云端接口（测试版）。
 * 用户端：账号令牌（Bearer）+ install_id + device_id；储存端：install_id + refresh_token。
 */
class ProjectCloudApiController {
    private $db;
    private $svc;

    public function __construct() {
        $this->db = Connection::getInstance();
    }

    private function svc() {
        if (!$this->svc) { $this->svc = new ProjectCloudService($this->db); }
        return $this->svc;
    }

    // ---------------------------------------------------------------- 用户端

    public function status() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->clientStatus($this->clientCtx($b)));
        });
    }

    public function uploadInit() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->clientUploadInit($this->clientCtx($b), $b));
        });
    }

    public function uploadComplete() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->clientUploadComplete($this->clientCtx($b), (int) ($b['file_id'] ?? 0)));
        });
    }

    public function uploadAbort() {
        $this->run(function () {
            $b = $this->body();
            $this->svc()->clientUploadAbort($this->clientCtx($b), (int) ($b['file_id'] ?? 0));
            $this->ok([]);
        });
    }

    public function uploadStates() {
        $this->run(function () {
            $b = $this->body();
            $ops = $b['ops'] ?? [];
            $this->ok(['states' => (object) $this->svc()->clientUploadStates($this->clientCtx($b), is_array($ops) ? $ops : [])]);
        });
    }

    public function listDir() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->clientList($this->clientCtx($b), $b));
        });
    }

    public function download() {
        $this->run(function () {
            $ctx = $this->clientCtx($_GET);
            $this->svc()->sendDownload($this->svc()->clientDownloadRow($ctx, (int) ($_GET['file_id'] ?? 0)));
        });
    }

    // ---------------------------------------------------------------- 储存端

    public function storageSync() {
        $this->run(function () {
            $b = $this->body();
            $lic = $this->storageLicense($b);
            $projects = $b['projects'] ?? null;
            if ($projects !== null && !is_array($projects)) { throw new CloudFault('INVALID_INPUT', '项目数据格式无效', 400); }
            $this->ok($this->svc()->storageSync($lic, $projects === null ? null : $projects));
        });
    }

    public function speedTest() {
        $this->run(function () {
            $this->ok($this->svc()->clientSpeedTest($this->clientCtx($this->body())));
        });
    }

    public function speedTestDone() {
        $this->run(function () {
            $b = $this->body();
            $this->svc()->clientSpeedTestDone($this->clientCtx($b), (int) ($b['id'] ?? 0));
            $this->ok(['done' => true]);
        });
    }

    public function createProject() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->clientCreateProject($this->clientCtx($b), $b));
        });
    }

    public function storageProjectCreated() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageProjectCreated($this->storageLicense($b), $b));
        });
    }

    public function storageLanded() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageLanded($this->storageLicense($b), $b));
        });
    }

    public function storageFetch() {
        $this->run(function () {
            $lic = $this->storageLicense([
                'install_id' => $_SERVER['HTTP_X_INSTALL_ID'] ?? '',
                'refresh_token' => $_SERVER['HTTP_X_REFRESH_TOKEN'] ?? '',
            ]);
            $this->svc()->sendDownload($this->svc()->storageDownloadRow($lic, (int) ($_GET['file_id'] ?? 0)));
        });
    }

    public function setRetain() {
        $this->run(function () {
            $b = $this->body();
            $license=$this->storageLicense($b);
            if (array_key_exists('share_id',$b)) {
                if (array_key_exists('project_id',$b)) { throw new CloudFault('INVALID_INPUT','请指定一个共享或项目',400); }
                $this->ok($this->svc()->storageSetShareRetain($license,$b['share_id'],$b['on'] ?? null));
            }
            $this->ok($this->svc()->storageSetRetain($license, (string) ($b['project_id'] ?? ''), isset($b['on']) ? !empty($b['on']) : null));
        });
    }

    // ---------------------------------------------------------------- 云端扩容套餐（储存端概览）

    /** 储存端查看：容量、已用、套餐、当前订阅。用本机授权。 */
    public function plans() {
        $this->run(function () {
            $lic = $this->storageLicense($this->body());
            $this->ok($this->planView($lic));
        });
    }

    /** 购买 / 订阅：用账号令牌，须是这台储存端的机主。 */
    public function planBuy() {
        $this->run(function () {
            $b = $this->body();
            [$lic, $user] = $this->ownerLicense($b);
            $r = $this->plansSvc()->buy($lic, (int) $user['id'], (string) ($b['plan'] ?? ''), !empty($b['auto_renew']));
            $this->ok(['message' => $r['message'], 'charged' => $r['charged'], 'view' => $this->planView($lic)]);
        });
    }

    public function planCancel() {
        $this->run(function () {
            [$lic, $user] = $this->ownerLicense($this->body());
            $r = $this->plansSvc()->cancel($lic, (int) $user['id']);
            $this->ok(['message' => $r['message'], 'view' => $this->planView($lic)]);
        });
    }

    /** 储存端概览买流量包：用账号令牌，须是这台储存端的机主。 */
    public function trafficBuy() {
        $this->run(function () {
            $b = $this->body();
            [$lic, $user] = $this->ownerLicense($b);
            require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
            $r = (new \App\Services\ProjectCloudTraffic($this->db))->buy($lic, (int) $user['id'], (string) ($b['plan'] ?? ''), !empty($b['auto_renew']));
            $this->ok(['message' => $r['message'], 'charged' => $r['charged'], 'view' => $this->planView($lic)]);
        });
    }

    public function trafficCancel() {
        $this->run(function () {
            [$lic, $user] = $this->ownerLicense($this->body());
            require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
            $r = (new \App\Services\ProjectCloudTraffic($this->db))->cancel($lic, (int) $user['id']);
            $this->ok(['message' => $r['message'], 'view' => $this->planView($lic)]);
        });
    }

    private function plansSvc() {
        require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
        return new \App\Services\ProjectCloudPlans($this->db);
    }

    private function planView(array $lic) {
        $acc = $this->svc()->access($lic);
        return array_merge($this->plansSvc()->view($lic), [
            'enabled' => !empty($this->svc()->stored()['enabled']),
            'mode' => $acc['mode'], 'quota' => $acc['quota'], 'used' => $this->svc()->usedBytes((int) $lic['id']),
            'cloud_notice' => $acc['notice'],
            'traffic' => $this->trafficView($lic),
        ]);
    }

    private function trafficView(array $lic) {
        require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
        return (new \App\Services\ProjectCloudTraffic($this->db))->view($lic);
    }

    private function ownerLicense(array $b) {
        $tok = DesktopToken::requireValid($this->db);
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $tok['user_id']]);
        if (!$user) { throw new CloudFault('TOKEN_INVALID', '未登录或令牌无效', 401); }
        require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
        $install = \App\Helpers\StoragedLicense::normalizeInstallId((string) ($b['install_id'] ?? ''));
        $lic = $install !== '' ? $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE install_id = ?', [$install]) : null;
        if (!$lic) { throw new CloudFault('NOT_FOUND', '网站上找不到这台储存端', 409); }
        if ((int) $lic['user_id'] !== (int) $user['id']) {
            throw new CloudFault('FORBIDDEN', '请用储存端机主的账号登录后再购买', 403);
        }
        return [$lic, $user];
    }

    public function mirrorHead() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorHead($this->storageLicense($b), (string) ($b['project_id'] ?? ''), ($b['project_root_files'] ?? false) === true));
        });
    }

    public function mirrorPage() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorPage($this->storageLicense($b), (string) ($b['project_id'] ?? ''), $b['after_id'] ?? null, $b['upper_id'] ?? null, ($b['project_root_files'] ?? false) === true));
        });
    }

    public function mirrorMove() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorMove($this->storageLicense($b), $b));
        });
    }

    public function mirrorDropPage() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorDropPage($this->storageLicense($b), (string) ($b['project_id'] ?? ''), $b['file_ids'] ?? null, ($b['project_root_files'] ?? false) === true));
        });
    }

    public function mirrorList() {
        $this->run(function () {
            $b = $this->body();
            $this->ok(['files' => $this->svc()->storageMirrorList($this->storageLicense($b), (string) ($b['project_id'] ?? ''))]);
        });
    }

    public function mirrorInit() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorInit($this->storageLicense($b), $b));
        });
    }

    public function mirrorComplete() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->storageMirrorComplete($this->storageLicense($b), (int) ($b['file_id'] ?? 0)));
        });
    }

    public function mirrorDrop() {
        $this->run(function () {
            $b = $this->body();
            $ids = $b['file_ids'] ?? [];
            $this->ok(['dropped' => $this->svc()->storageMirrorDrop($this->storageLicense($b), is_array($ids) ? $ids : [])]);
        });
    }


    public function scanRetain() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanRetain($this->storageLicense($b), $b));
        });
    }

    public function scanBegin() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanBegin($this->storageLicense($b), $b));
        });
    }

    public function scanInit() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanInit($this->storageLicense($b), $b));
        });
    }

    public function scanReuse() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanReuse($this->storageLicense($b), $b));
        });
    }

    public function scanComplete() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanComplete($this->storageLicense($b), $b));
        });
    }

    public function scanEntries() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanEntries($this->storageLicense($b), $b));
        });
    }

    public function scanCommit() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanCommit($this->storageLicense($b), $b));
        });
    }

    public function scanShares() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanShares($this->clientCtx($b), $b));
        });
    }

    public function scanList() {
        $this->run(function () {
            $b = $this->body();
            $this->ok($this->svc()->scanList($this->clientCtx($b), $b));
        });
    }

    public function scanDownload() {
        $this->run(function () {
            $this->svc()->sendDownload($this->svc()->scanDownloadRow($this->clientCtx($_GET), (int) ($_GET['file_id'] ?? 0)));
        });
    }

    // ---------------------------------------------------------------- 公共

    private function clientCtx(array $b) {
        $tok = DesktopToken::requireValid($this->db);
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $tok['user_id']]);
        if (!$user) { throw new CloudFault('TOKEN_INVALID', '未登录或令牌无效', 401); }
        return $this->svc()->clientContext($user, (string) ($b['install_id'] ?? ''), (string) ($b['device_id'] ?? ''));
    }

    private function storageLicense(array $b) {
        $lic = $this->svc()->storageLicense((string) ($b['install_id'] ?? ''), (string) ($b['refresh_token'] ?? ''));
        return $lic;
    }

    private function run($fn) {
        try {
            $fn();
        } catch (CloudFault $e) {
            $this->json($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (\Exception $e) {
            Security::log('项目云端接口失败: ' . $e->getMessage(), 'error');
            $this->json(502, ['ok' => false, 'code' => 'CLOUD_ERROR', 'message' => '云端存储暂时不可用：' . $e->getMessage()]);
        }
    }

    private function body() {
        $raw = file_get_contents('php://input');
        if ($raw === false || trim($raw) === '') { return []; }
        $data = json_decode($raw, true);
        if (!is_array($data)) { throw new CloudFault('INVALID_INPUT', '请求体必须是 JSON', 400); }
        return $data;
    }

    private function ok(array $data) {
        $this->json(200, ['ok' => true, 'data' => $data]);
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
