<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
use App\Services\ProjectCloudService;
use App\Helpers\DesktopApiException as CloudFault;
use App\Helpers\Security;

/** 后台「项目云端」：COS 配置、连接检测、各储存端用量。 */
class ProjectCloudAdminController {
    private $db;
    private $svc;

    public function __construct() {
        $this->db = Connection::getInstance();
        $this->svc = new ProjectCloudService($this->db);
    }

    public function index() {
        $cfg = $this->svc->publicConfig();
        $lastDiag = $this->svc->lastDiag();
        $licenses = $this->db->fetchAll(
            "SELECT l.id, l.machine_name, l.acl_synced_at, l.expires_at, u.username,
                    (SELECT COUNT(*) FROM pm_cloud_projects p WHERE p.license_id = l.id AND p.retain = 1) AS retain_projects
             FROM storaged_licenses l
             JOIN users u ON u.id = l.user_id
             WHERE l.install_id IS NOT NULL AND l.install_id <> ''
             ORDER BY l.id"
        ) ?: [];
        foreach ($licenses as &$l) {
            $l['online'] = ProjectCloudService::storageOnline($l);
        }
        unset($l);
        require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
        $plansSvc = new \App\Services\ProjectCloudPlans($this->db);
        $plans = $plansSvc->plans(true);
        $subCount = [];
        foreach ($this->db->fetchAll("SELECT plan, COUNT(*) c, SUM(auto_renew) a FROM pm_cloud_subs WHERE status IN ('active','grace') GROUP BY plan") ?: [] as $r) {
            $subCount[$r['plan']] = ['all' => (int) $r['c'], 'auto' => (int) $r['a']];
        }
        require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
        $trafficSvc = new \App\Services\ProjectCloudTraffic($this->db);
        $traffic = $trafficSvc->setting();
        $trafficPlans = $trafficSvc->plans(true);
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        $trafficFree = [];
        foreach ((new \App\Services\MembershipService($this->db))->tiers() as $tk => $tr) {
            if ($tk === 'free') { continue; }
            $trafficFree[] = ['name' => $tr['name'] ?? $tk, 'up' => (int) ($tr['cloud_up_gb'] ?? 0), 'down' => (int) ($tr['cloud_down_gb'] ?? 0)];
        }
        $trafficSubs = [];
        foreach ($this->db->fetchAll("SELECT plan, COUNT(*) c, SUM(auto_renew) a FROM pm_cloud_traffic_subs WHERE month = ? GROUP BY plan", [\App\Services\ProjectCloudTraffic::month()]) ?: [] as $r) {
            $trafficSubs[$r['plan']] = ['all' => (int) $r['c'], 'auto' => (int) $r['a']];
        }
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/projects/views/admin/project_cloud.php';
    }

    /** 页面绘制后一次读取实时用量，免去首屏等待和逐储存端的重复文件表扫描。 */
    public function statistics() {
        if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        try {
            require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
            $month = \App\Services\ProjectCloudTraffic::month();
            [$usage, $params] = \App\Services\ProjectCloudTraffic::usageAggregate($month);
            $licenses = $this->db->fetchAll(
                "SELECT l.id, l.machine_name, l.acl_synced_at, l.expires_at, u.username,
                        COALESCE(SUM(CASE WHEN f.state IN ('uploading','ready','deleting') OR (f.state = 'rejected' AND f.deleted_at IS NULL) THEN f.size ELSE 0 END),0) AS used,
                        COALESCE(SUM(CASE WHEN f.role='staged' AND f.state='ready' THEN 1 ELSE 0 END),0) AS waiting,
                        COALESCE(SUM(CASE WHEN f.role='mirror' AND f.state='ready' THEN 1 ELSE 0 END),0) AS mirrored,
                        $usage,
                        (SELECT COUNT(*) FROM pm_cloud_projects p WHERE p.license_id = l.id AND p.retain = 1) AS retain_projects
                 FROM storaged_licenses l
                 JOIN users u ON u.id = l.user_id
                 LEFT JOIN pm_cloud_files f ON f.license_id = l.id
                 WHERE l.install_id IS NOT NULL AND l.install_id <> ''
                 GROUP BY l.id ORDER BY used DESC, l.id DESC", $params
            ) ?: [];
            $sizes = array_map('intval', array_column($licenses, 'used', 'id'));
            $licenses = array_slice($licenses, 0, 200);
            $traffic = new \App\Services\ProjectCloudTraffic($this->db);
            foreach ($licenses as &$l) {
                $row = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [(int) $l['id']]) ?: [];
                $l['online'] = ProjectCloudService::storageOnline($l);
                $l['allowed'] = $row && $this->svc->licenseAllowed($row);
                $l['traffic_used'] = ['up' => $l['up_used'], 'down' => $l['down_used']];
                $l['traffic_total'] = $row ? $traffic->allowance($row, $month) : ['up' => 0, 'down' => 0];
            }
            unset($l);
            $h = fn($v) => htmlspecialchars((string) $v);
            ob_start();
            include APP_DIR . '/modules/projects/views/admin/partials/project_cloud_storage_rows.php';
            $html = ob_get_clean();
            echo json_encode(['ok' => true, 'rows' => $html, 'total' => ProjectCloudService::human(array_sum($sizes)), 'sizes' => $sizes], JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE);
        } catch (\Throwable $e) {
            Security::log('项目云端储存端统计读取失败: ' . $e->getMessage(), 'error');
            http_response_code(502);
            echo json_encode(['ok' => false]);
        }
    }

    public function save() {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new CloudFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            $this->svc->saveConfig($_POST);
            Security::log('项目云端配置已保存', 'info');
            $_SESSION['success'] = '已保存';
        } catch (CloudFault $e) {
            $_SESSION['error'] = htmlspecialchars($e->getMessage());
        }
        // 两个标签页共用一个表单，回到点保存的那一页
        $tab = ($_POST['tab'] ?? '') === 'rules' ? 'rules' : 'cos';
        header('Location: /admin/project-cloud#' . $tab);
        exit;
    }

    public function savePlans() {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new CloudFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
            $rows = $_POST['plans'] ?? [];
            (new \App\Services\ProjectCloudPlans($this->db))->savePlans(is_array($rows) ? $rows : []);
            Security::log('项目云端扩容套餐已保存', 'info');
            $_SESSION['success'] = '套餐已保存；改价从下次续费起生效';
        } catch (CloudFault $e) {
            $_SESSION['error'] = htmlspecialchars($e->getMessage());
        }
        header('Location: /admin/project-cloud#plans');
        exit;
    }

    public function saveTraffic() {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new CloudFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
            (new \App\Services\ProjectCloudTraffic($this->db))->saveSetting($_POST);
            Security::log('项目云端流量设置已保存', 'info');
            $_SESSION['success'] = '流量设置已保存；改价从下次购买/续费起生效';
        } catch (CloudFault $e) {
            $_SESSION['error'] = htmlspecialchars($e->getMessage());
        }
        header('Location: /admin/project-cloud#traffic');
        exit;
    }

    public function diagnose() {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '页面已过期，请刷新后重试';
        } else {
            try {
                $this->svc->saveLastDiag($this->svc->diagnose());
            } catch (\Exception $e) {
                $_SESSION['error'] = htmlspecialchars($e->getMessage());
            }
        }
        header('Location: /admin/project-cloud#cos');
        exit;
    }
}
