<?php

declare(strict_types=1);

require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';

use App\Helpers\Security;
use App\Helpers\Schema;
use App\Helpers\StoragedLicense;

/**
 * 用户中心：储存端授权状态、今日对码、解绑换机。
 * 模块：储存端授权。
 */
class StoragedLicenseController
{
    /**
     * 授权页。
     *
     * @return void
     */
    public function index()
    {
        $this->requireUser();
        // 授权和用户端授权已合并到一页
        header('Location: /user/storaged-members');
        exit;
    }

    /**
     * 解绑本机，购买有效期保留。
     *
     * @return void
     */
    public function unbindPost()
    {
        $this->requireUser();
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/storaged-members');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        StoragedLicense::unbind($db, (int) $_SESSION['user']['id']);
        $_SESSION['success'] = '已解绑。请在新电脑的储存端登录并重新激活。';
        header('Location: /user/storaged-members');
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
            header('Location: /admin/platform-mall');
            exit;
        }
        if (!in_array($role, ['user', 'subadmin'], true)) {
            $_SESSION['error'] = '无权访问';
            header('Location: /user/dashboard');
            exit;
        }
    }
}
