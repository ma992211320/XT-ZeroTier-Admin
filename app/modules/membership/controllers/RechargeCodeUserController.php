<?php

declare(strict_types=1);

require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCode.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCodeException.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\RechargeCode;
use App\Helpers\RechargeCodeException;

/**
 * 用户中心：登录后兑换充值卡密。
 * 最高管理员请走后台给指定用户充值。模块：充值卡密。
 */
class RechargeCodeUserController
{
    /**
     * 兑换页。
     */
    public function index(): void
    {
        $this->requireBuyer();
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        $userId = (int) $_SESSION['user']['id'];
        $user = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        $userBalance = $user['balance'] ?? 0;
        $recentRedeems = $db->fetchAll(
            "SELECT amount, used_at FROM recharge_codes WHERE used_by = ? AND status = 'used' ORDER BY used_at DESC LIMIT 5",
            [$userId]
        ) ?: [];
        // 有库存的面额，发卡网卖的就是这些
        $denominations = array_column($db->fetchAll(
            'SELECT DISTINCT amount FROM recharge_codes WHERE status = ? ORDER BY amount',
            [RechargeCode::STATUS_UNUSED]
        ) ?: [], 'amount');
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/membership/views/user/recharge_code.php';
    }

    /**
     * 提交卡密核销。
     */
    public function redeemPost(): void
    {
        $this->requireBuyer();
        // 个人资料页也能兑换，兑换后回到原页面
        $back = (($_POST['from'] ?? '') === 'profile') ? '/user/profile' : '/user/recharge-code';
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: ' . $back);
            exit;
        }

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $userId = (int) $_SESSION['user']['id'];

        try {
            $result = RechargeCode::redeem($db, $userId, (string) ($_POST['code'] ?? ''));
        } catch (RechargeCodeException $e) {
            $_SESSION['error'] = $e->getMessage();
            header('Location: ' . $back);
            exit;
        }

        $_SESSION['user']['balance'] = $result['balance'];
        Security::log('用户兑换卡密 id=' . $result['id'] . ' user=' . $userId . ' amount=' . $result['amount']);
        $_SESSION['success'] = '充值成功，已到账 ¥' . number_format((float) $result['amount'], 2);
        header('Location: ' . $back);
        exit;
    }

    /**
     * 仅普通用户与子管理员可兑；管理员去后台充值。
     */
    private function requireBuyer(): void
    {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        $role = $_SESSION['user']['role'] ?? 'user';
        if ($role === 'admin') {
            $_SESSION['error'] = '管理员请在后台为指定用户充值，或生成卡密供他人兑换';
            header('Location: /admin/recharge-codes');
            exit;
        }
        if (!in_array($role, ['user', 'subadmin'], true)) {
            $_SESSION['error'] = '无权访问';
            header('Location: /user/dashboard');
            exit;
        }
    }
}
