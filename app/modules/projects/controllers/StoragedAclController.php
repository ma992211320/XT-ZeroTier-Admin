<?php

declare(strict_types=1);

require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';

use App\Helpers\Security;
use App\Helpers\Schema;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;

/**
 * 用户中心：远程批准、改权限、取消储存端用户端设备。
 * 模块：储存端用户授权。
 * @author 马海清
 */
class StoragedAclController
{
    /**
     * 列表页。
     *
     * @return void
     */
    public function index()
    {
        $this->requireUser();
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        [$license, $asDeputy] = StoragedAcl::licenseForUser($db, (int) $_SESSION['user']['id']);
        $status = StoragedLicense::publicStatus($db, $asDeputy ? null : $license);
        if ($asDeputy) {
            $owner = $db->fetchOne('SELECT username, email FROM users WHERE id = ?', [(int) $license['user_id']]);
            $status = ['purchased' => true, 'bound' => true, 'deputy_of' => $owner ? (string) ($owner['username'] ?: $owner['email']) : '机主', 'machine_name' => (string) ($license['machine_name'] ?? '')];
        }
        $page = StoragedAcl::pageData($db, $license);
        $cloudAvailable = !$asDeputy && !empty($page['cloud']['enabled']);
        $cloudRequested = ($_GET['tab'] ?? '') === 'cloud';
        $cloud = null;
        if ($cloudAvailable && $cloudRequested) {
            require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
            $svc = new \App\Services\ProjectCloudService($db);
            $access = $svc->access($license);
            if ($access['mode'] !== 'none') {
                $cloud = $svc->summary((int) $license['id']);
                $cloud['quota'] = $access['quota'];
                $cloud['access'] = $access;
                $cloud['unlock_fee'] = $svc->stored()['unlock_fee'];
                $cloud['unlock_days'] = (int) $svc->stored()['unlock_days'];
                $cloud['projects'] = $svc->projectsForOwner((int) $license['id']);
                require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
                $cloud['plans'] = (new \App\Services\ProjectCloudPlans($db))->view($license);
                require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
                $cloud['traffic'] = (new \App\Services\ProjectCloudTraffic($db))->view($license);
            }
        }
        $csrfToken = Security::generateCsrfToken();
        $formBase = '/user/storaged-members';
        $isAdminView = false;
        include APP_DIR . '/modules/projects/views/user/storaged_members.php';
    }

    /**
     * @return void
     */
    public function approvePost()
    {
        $this->handle('approve', '已下发批准，等待专机执行');
    }

    /**
     * @return void
     */
    public function permsPost()
    {
        $this->handle('set_perms', '已下发权限变更，等待专机执行');
    }

    /**
     * @return void
     */
    public function revokePost()
    {
        $this->handle('revoke', '已下发取消授权，等待专机执行');
    }

    /**
     * 机主给项目开关「云端保留最新版」。
     *
     * @return void
     */
    /** 远程更新：储存端在线时下次同步立即检查并安装新版本。 */
    public function remoteUpdatePost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members?tab=members');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        try {
            if (!$license || trim((string) ($license['install_id'] ?? '')) === '') {
                throw new \RuntimeException('还没有激活的储存端');
            }
            StoragedAcl::requestRemoteUpdate($db, $license);
            $_SESSION['success'] = '已发出远程更新，储存端几秒内开始检查并安装新版本';
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members?tab=members');
        exit;
    }

    /** 云端扩容：购买 / 连续订阅 / 取消自动续费。 */
    public function cloudPlanPost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members?tab=cloud');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        try {
            if (!$license) {
                throw new \RuntimeException('还没有储存端');
            }
            $plans = new \App\Services\ProjectCloudPlans($db);
            $uid = (int) $_SESSION['user']['id'];
            $r = ($_POST['act'] ?? '') === 'cancel'
                ? $plans->cancel($license, $uid)
                : $plans->buy($license, $uid, (string) ($_POST['plan'] ?? ''), !empty($_POST['auto']));
            $_SESSION['success'] = $r['message'] . (!empty($r['charged']) && $r['charged'] !== '0.00' ? '，扣费 ¥' . $r['charged'] : '');
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members?tab=cloud');
        exit;
    }

    /** 云端流量包：购买（可勾自动续费）/ 取消自动续费。 */
    public function cloudTrafficPost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members?tab=cloud');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        try {
            if (!$license) {
                throw new \RuntimeException('还没有储存端');
            }
            $t = new \App\Services\ProjectCloudTraffic($db);
            $uid = (int) $_SESSION['user']['id'];
            $r = ($_POST['act'] ?? '') === 'cancel'
                ? $t->cancel($license, $uid)
                : $t->buy($license, $uid, (string) ($_POST['plan'] ?? ''), !empty($_POST['auto']));
            $_SESSION['success'] = $r['message'] . (!empty($r['charged']) ? '，扣费 ¥' . $r['charged'] : '');
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members?tab=cloud');
        exit;
    }

    /** 会员过期 30～90 天：付费解锁取回云端文件。 */
    public function cloudUnlockPost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members?tab=cloud');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        try {
            if (!$license) {
                throw new \RuntimeException('还没有储存端');
            }
            $r = (new \App\Services\ProjectCloudService($db))->unlock($license, (int) $_SESSION['user']['id']);
            $_SESSION['success'] = '已扣 ¥' . $r['fee'] . '，' . $r['unlock_until'] . ' 前可以取回云端文件';
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members?tab=cloud');
        exit;
    }

    public function cloudRetainPost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members?tab=cloud');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        $svc = new \App\Services\ProjectCloudService($db);
        try {
            if (!$license || !$svc->licenseAllowed($license)) {
                throw new \RuntimeException('这台储存端还没开通云端服务');
            }
            $on = !empty($_POST['on']);
            $svc->setRetain((int) $license['id'], (string) ($_POST['project_id'] ?? ''), $on);
            StoragedAcl::wake($db, (int) $license['id']);
            $_SESSION['success'] = $on ? '已开启云端保留，储存端马上开始上传' : '已关闭云端保留，云端副本会陆续删除';
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members?tab=cloud');
        exit;
    }

    /**
     * @param string $action
     * @param string $okMsg
     * @return void
     */
    private function handle($action, $okMsg)
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $license = StoragedLicense::findByUser($db, (int) $_SESSION['user']['id']);
        try {
            if (!$license || trim((string) ($license['install_id'] ?? '')) === '') {
                throw new \RuntimeException('请先绑定储存端');
            }
            StoragedAcl::enqueue(
                $db,
                $license,
                (string) ($_POST['device_id'] ?? ''),
                $action,
                StoragedAcl::permsFromPost($_POST['perms'] ?? []),
                (int) $_SESSION['user']['id'],
                (string) ($_POST['note'] ?? '')
            );
            $_SESSION['success'] = $okMsg;
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: /user/storaged-members');
        exit;
    }

    /** 页面上的操作（AJAX）：入队并叫醒储存端，返回指令 id 供轮询结果。 */
    public function cmdPost()
    {
        $this->requireUser();
        $in = json_decode((string) file_get_contents('php://input'), true);
        $in = is_array($in) ? $in : $_POST;
        header('Content-Type: application/json; charset=utf-8');
        if (!Security::verifyCsrfToken((string) ($_SERVER['HTTP_X_CSRF_TOKEN'] ?? ($in['csrf_token'] ?? '')))) {
            echo json_encode(['ok' => false, 'message' => '页面已过期，请刷新'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $uid = (int) $_SESSION['user']['id'];
        [$license, $asDeputy] = StoragedAcl::licenseForUser($db, $uid);
        try {
            if (!$license) {
                throw new \RuntimeException('请先绑定储存端');
            }
            $id = StoragedAcl::webCommand($db, $license, (string) ($in['op'] ?? ''), $in, $uid, $asDeputy ? 'deputy' : 'owner');
            echo json_encode(['ok' => true, 'id' => $id], JSON_UNESCAPED_UNICODE);
        } catch (\Exception $e) {
            echo json_encode(['ok' => false, 'message' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }

    /** 轮询指令结果。 */
    public function cmdStatus()
    {
        $this->requireUser();
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        [$license] = StoragedAcl::licenseForUser($db, (int) $_SESSION['user']['id']);
        header('Content-Type: application/json; charset=utf-8');
        $items = $license ? StoragedAcl::commandStatus($db, (int) $license['id'], explode(',', (string) ($_GET['ids'] ?? ''))) : [];
        echo json_encode(['ok' => true, 'items' => $items], JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * @return void
     */
    private function requireUser()
    {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        $role = $_SESSION['user']['role'] ?? 'user';
        if ($role === 'admin') {
            header('Location: /admin/storaged-members');
            exit;
        }
        if (!in_array($role, ['user', 'subadmin'], true)) {
            $_SESSION['error'] = '无权访问';
            header('Location: /user/dashboard');
            exit;
        }
    }
}
