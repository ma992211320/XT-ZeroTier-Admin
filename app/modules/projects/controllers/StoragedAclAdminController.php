<?php

declare(strict_types=1);

require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;

/**
 * 最高管理员：查看各机主储存端用户端授权并代下指令。
 * 模块：储存端用户授权。
 * @author 马海清
 */
class StoragedAclAdminController
{
    /** @var Connection */
    private $db;

    public function __construct()
    {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    /**
     * @return void
     */
    public function index()
    {
        $licenses = StoragedAcl::listBoundLicenses($this->db);
        $groups = [];
        foreach ($licenses as $lic) {
            $page = StoragedAcl::pageData($this->db, $lic);
            $page['license'] = $lic;
            $groups[] = $page;
        }
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/projects/views/admin/storaged_members.php';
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
     * @param string $action
     * @param string $okMsg
     * @return void
     */
    /** 远程更新：储存端在线时下次同步立即检查并安装新版本。 */
    public function remoteUpdatePost()
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /admin/storaged-members');
            exit;
        }
        $license = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [(int) ($_POST['license_id'] ?? 0)]);
        $back = '/admin/storaged-members?lic=' . (int) ($_POST['license_id'] ?? 0);
        try {
            if (!$license || trim((string) ($license['install_id'] ?? '')) === '') {
                throw new \RuntimeException('许可未绑定储存端');
            }
            StoragedAcl::requestRemoteUpdate($this->db, $license);
            Security::log('管理员远程更新储存端 license_id=' . (int) $license['id'], 'info');
            $_SESSION['success'] = '已发出远程更新，储存端几秒内开始检查并安装新版本';
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: ' . $back);
        exit;
    }

    /** 页面上的操作（AJAX）：入队并叫醒储存端，返回指令 id 供轮询结果。 */
    public function cmdPost()
    {
        $in = json_decode((string) file_get_contents('php://input'), true);
        $in = is_array($in) ? $in : $_POST;
        header('Content-Type: application/json; charset=utf-8');
        if (!Security::verifyCsrfToken((string) ($_SERVER['HTTP_X_CSRF_TOKEN'] ?? ($in['csrf_token'] ?? '')))) {
            echo json_encode(['ok' => false, 'message' => '页面已过期，请刷新'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        $license = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [(int) ($in['license_id'] ?? 0)]);
        try {
            if (!$license) {
                throw new \RuntimeException('许可不存在');
            }
            $op = (string) ($in['op'] ?? '');
            $id = StoragedAcl::webCommand($this->db, $license, $op, $in, (int) ($_SESSION['user']['id'] ?? 0), 'admin');
            Security::log('管理员储存端指令 license_id=' . (int) $license['id'] . ' op=' . $op . ' cmd=' . $id, 'info');
            echo json_encode(['ok' => true, 'id' => $id], JSON_UNESCAPED_UNICODE);
        } catch (\Exception $e) {
            echo json_encode(['ok' => false, 'message' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }

    /** 轮询指令结果。 */
    public function cmdStatus()
    {
        header('Content-Type: application/json; charset=utf-8');
        $ids = explode(',', (string) ($_GET['ids'] ?? ''));
        echo json_encode(['ok' => true, 'items' => StoragedAcl::commandStatus($this->db, (int) ($_GET['license_id'] ?? 0), $ids)], JSON_UNESCAPED_UNICODE);
        exit;
    }

    private function handle($action, $okMsg)
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /admin/storaged-members');
            exit;
        }
        $licenseId = (int) ($_POST['license_id'] ?? 0);
        $license = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [$licenseId]);
        $back = '/admin/storaged-members?lic=' . $licenseId;
        try {
            if (!$license || trim((string) ($license['install_id'] ?? '')) === '') {
                throw new \RuntimeException('许可未绑定储存端');
            }
            StoragedAcl::enqueue(
                $this->db,
                $license,
                (string) ($_POST['device_id'] ?? ''),
                $action,
                StoragedAcl::permsFromPost($_POST['perms'] ?? []),
                (int) ($_SESSION['user']['id'] ?? 0),
                (string) ($_POST['note'] ?? '')
            );
            $_SESSION['success'] = $okMsg;
        } catch (\Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }
        header('Location: ' . $back);
        exit;
    }
}
