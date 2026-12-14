<?php
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
require_once APP_DIR . '/modules/network/services/NetworkProvisionService.php';

use App\Helpers\Security;
use App\Helpers\Schema;
use App\Helpers\UserHierarchy;
use App\Services\PlatformMallService;
use App\Services\NetworkProvisionService;

class PlatformMallController {
    private function requireBuyer() {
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
        if (!in_array($role, ['subadmin', 'user'], true)) {
            $_SESSION['error'] = '无权访问';
            header('Location: /user/dashboard');
            exit;
        }

        return $role;
    }

    public function index() {
        $role = $this->requireBuyer();

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);

        $service = new PlatformMallService($db);
        $userId = (int) $_SESSION['user']['id'];
        $products = $service->listProductsForBuyer($role, $userId);
        $user = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        $balance = $user['balance'] ?? 0;
        $parentSubadmin = $role === 'user' ? UserHierarchy::getParentSubadmin($db, $userId) : null;
        $printShareStatus = null;
        try {
            require_once APP_DIR . '/modules/membership/services/MembershipService.php';
            $printShareStatus = (new \App\Services\MembershipService($db))->shareAccess($userId);
            $printShareStatus['license'] = (new \App\Services\MembershipService($db))->printShareLicense($userId);
        } catch (\Throwable $e) {
            $printShareStatus = null;
        }
        $storagedStatus = null;
        try {
            require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
            $storagedStatus = \App\Helpers\StoragedLicense::publicStatus($db, \App\Helpers\StoragedLicense::findByUser($db, $userId));
        } catch (\Throwable $e) {
            $storagedStatus = null;
        }

        // 「我已拥有」：本账号买过、还没过期太久的节点授权（同一网络同一节点取最晚到期）
        $ownedNodes = [];
        try {
            $ownedNodes = $db->fetchAll(
                "SELECT po.member_address, n.name AS network_name, n.network_id AS nwid, MAX(po.expiry_at) AS expiry_at
                 FROM platform_orders po JOIN platform_products p ON p.id = po.product_id LEFT JOIN networks n ON n.id = p.network_id
                 WHERE po.user_id = ? AND p.product_type = 'node' AND po.status = 'completed' AND po.expiry_at IS NOT NULL
                 GROUP BY po.member_address, n.name, n.network_id HAVING MAX(po.expiry_at) > ? ORDER BY MAX(po.expiry_at) ASC",
                [$userId, date('Y-m-d H:i:s', time() - 7 * 86400)]
            ) ?: [];
            // 订单只记买了多久；管理员后来改过授权（比如改成长期）时，以成员实际的授权为准
            foreach ($ownedNodes as &$node) {
                $node['permanent'] = false;
                $member = $node['nwid'] ? $db->fetchOne(
                    'SELECT authorization_status, expiry_at FROM network_members WHERE network_id = ? AND member_id = ?',
                    [$node['nwid'], $node['member_address']]
                ) : null;
                if ($member && (int) $member['authorization_status'] === 1) {
                    if (empty($member['expiry_at'])) {
                        $node['permanent'] = true;
                    } else {
                        $node['expiry_at'] = $member['expiry_at'];
                    }
                }
            }
            unset($node);
            usort($ownedNodes, function ($a, $b) {
                return [(int) $a['permanent'], (string) $a['expiry_at']] <=> [(int) $b['permanent'], (string) $b['expiry_at']];
            });
        } catch (\Throwable $e) {
            $ownedNodes = [];
        }

        $exitAllowance = null;
        try {
            require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
            $exitAllowance = (new \App\Services\NetworkExitService($db))->allowance($userId);
        } catch (\Throwable $e) {
            $exitAllowance = null;
        }

        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/mall/views/user/platform_mall.php';
    }

    public function open($productId) {
        $role = $this->requireBuyer();

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $service = new PlatformMallService($db);
        $userId = (int) $_SESSION['user']['id'];
        $product = $service->getProduct((int) $productId);

        try {
            if (!$product) {
                throw new Exception('商品不存在');
            }
            $service->assertProductVisibleToBuyer($userId, $role, $product);
            if ($product['product_type'] !== 'network') {
                throw new Exception('请在商城页直接购买节点授权');
            }
        } catch (Exception $e) {
            $_SESSION['error'] = $e->getMessage();
            header('Location: /user/platform-mall');
            exit;
        }

        $user = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        $balance = $user['balance'] ?? 0;

        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/mall/views/user/platform_mall_open.php';
    }

    public function checkName() {
        $this->requireBuyer();
        header('Content-Type: application/json; charset=utf-8');

        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['available' => false, 'message' => '无效的请求']);
            exit;
        }

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $provisioner = new NetworkProvisionService($db);
        $result = $provisioner->isNameAvailable(
            (int) ($_POST['server_id'] ?? 0),
            Security::sanitize($_POST['name'] ?? '')
        );
        echo json_encode($result);
        exit;
    }

    public function previewPool() {
        $this->requireBuyer();
        header('Content-Type: application/json; charset=utf-8');

        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        try {
            $provisioner = new NetworkProvisionService($db);
            $pool = $provisioner->previewPool((int) ($_POST['server_id'] ?? 0));
            echo json_encode(['success' => true, 'pool' => $pool]);
        } catch (Exception $e) {
            echo json_encode(['success' => false, 'message' => $e->getMessage()]);
        }
        exit;
    }

    public function purchasePost() {
        $role = $this->requireBuyer();

        $productId = (int) Security::sanitize($_POST['product_id'] ?? '0');
        $redirectFail = '/user/platform-mall';
        if ($productId > 0 && (($_POST['from'] ?? '') === 'open')) {
            $redirectFail = '/user/platform-mall/open/' . $productId;
        }

        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: ' . $redirectFail);
            exit;
        }

        $networkName = Security::sanitize($_POST['network_name'] ?? '');
        $memberAddress = Security::sanitize($_POST['member_address'] ?? '');

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();

        try {
            $service = new PlatformMallService($db);
            $result = $service->purchase($_SESSION['user']['id'], $role, $productId, [
                'network_name' => $networkName,
                'member_address' => $memberAddress,
                'tier_id' => (int) ($_POST['tier_id'] ?? 0),
            ]);

            $updatedUser = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$_SESSION['user']['id']]);
            if ($updatedUser) {
                $_SESSION['user']['balance'] = $updatedUser['balance'];
            }

            $_SESSION['platform_purchase_result'] = $result;
            if ($result['type'] === 'network') {
                $_SESSION['success'] = $role === 'subadmin'
                    ? '网络购买成功！Network ID: ' . $result['network_id'] . '，可前往「节点定价」为下属设置价格'
                    : '网络开通成功！请前往网络管理进行授权';
            } elseif ($result['type'] === 'exit_traffic') {
                $_SESSION['success'] = '出口流量已开通：每月 ' . (int) $result['monthly_gb'] . ' GB，有效期至 ' . ($result['expiry_at'] ?? '') . '。在 XT组网助手登录本账号即可走服务器出口。';
            } elseif ($result['type'] === 'storaged') {
                $_SESSION['success'] = '储存端使用权已开通，有效期至 ' . ($result['expiry_at'] ?? '') . '。请打开储存端登录并激活本机，之后由服务自动对码。';
            } elseif ($result['type'] === 'print_share') {
                $_SESSION['success'] = '收费打印共享端使用权已开通，有效期至 ' . ($result['expiry_at'] ?? '') . '。在 XT远程打印收费版登录本账号即可开启收款共享。';
            } else {
                $_SESSION['success'] = !empty($result['authorized']) ? '节点已授权' : '购买成功，加入网络后将自动授权';
            }
            header('Location: /user/platform-mall/success');
        } catch (Exception $e) {
            $_SESSION['error'] = $e->getMessage();
            header('Location: ' . $redirectFail);
        }
        exit;
    }

    public function renewPost() {
        $role = $this->requireBuyer();

        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/networks');
            exit;
        }

        $networkDbId = (int) Security::sanitize($_POST['network_id'] ?? '0');
        $productId = (int) Security::sanitize($_POST['product_id'] ?? '0');
        $redirect = $networkDbId > 0 ? '/user/network-detail/' . $networkDbId : '/user/networks';

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();

        try {
            $service = new PlatformMallService($db);
            $result = $service->renewNetwork($_SESSION['user']['id'], $role, $networkDbId, $productId);

            $updatedUser = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$_SESSION['user']['id']]);
            if ($updatedUser) {
                $_SESSION['user']['balance'] = $updatedUser['balance'];
            }

            $_SESSION['success'] = '网络续费成功，有效期至 ' . $result['expiry_at'];
        } catch (Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }

        header('Location: ' . $redirect);
        exit;
    }

    public function success() {
        if (!isset($_SESSION['user'])) {
            header('Location: /login');
            exit;
        }
        $result = $_SESSION['platform_purchase_result'] ?? null;
        if (!$result) {
            header('Location: /user/platform-mall');
            exit;
        }
        unset($_SESSION['platform_purchase_result']);
        include APP_DIR . '/modules/mall/views/user/platform_mall_success.php';
    }
}
