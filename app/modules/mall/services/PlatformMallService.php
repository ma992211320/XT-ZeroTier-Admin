<?php
namespace App\Services;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../network/helpers/NetworkLifecycle.php';
require_once __DIR__ . '/../../network/helpers/NetworkIpPool.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';
require_once __DIR__ . '/../../network/services/NetworkProvisionService.php';
require_once __DIR__ . '/../helpers/ProductTiers.php';
require_once __DIR__ . '/../../network/helpers/NetworkSeatLimit.php';
require_once __DIR__ . '/../../projects/helpers/StoragedLicense.php';

use App\Helpers\Schema;
use App\Helpers\StoragedLicense;
use App\Helpers\NetworkLifecycle;
use App\Helpers\NetworkIpPool;
use App\Helpers\ZeroTierApi;
use App\Helpers\Security;
use App\Helpers\ProductTiers;
use App\Helpers\NetworkSeatLimit;
use App\Services\NetworkProvisionService;

class PlatformMallService {
    private $db;

    public function __construct($db) {
        $this->db = $db;
        Schema::ensure($db);
        $this->rebindOfficialNodeProducts();
    }

    private function rebindOfficialNodeProducts() {
        $adminNetwork = $this->db->fetchOne(
            "SELECT n.id FROM networks n
             JOIN users u ON n.user_id = u.id
             WHERE u.role = 'admin'
               AND (n.lifecycle_status = 'active' OR n.lifecycle_status IS NULL)
             ORDER BY n.id ASC LIMIT 1"
        );
        if (!$adminNetwork) {
            return;
        }
        try {
            $this->db->execute(
                "UPDATE platform_products p
                 JOIN networks n ON p.network_id = n.id
                 JOIN users u ON n.user_id = u.id
                 SET p.network_id = ?
                 WHERE p.product_type = 'node'
                   AND p.owner_user_id IS NULL
                   AND u.role <> 'admin'",
                [(int) $adminNetwork['id']]
            );
        } catch (\Exception $e) {
            // 忽略一次性数据修正失败
        }
    }

    public function listProductsForRole($role, $userId = 0, $activeOnly = true) {
        return $this->listProductsForBuyer($role, $userId, $activeOnly);
    }

    public function listProductsForBuyer($role, $userId = 0, $activeOnly = true) {
        if (!in_array($role, ['user', 'subadmin'], true)) {
            return [];
        }

        $userId = (int) $userId;
        $parentId = 0;
        if ($userId > 0) {
            $user = $this->db->fetchOne('SELECT parent_id FROM users WHERE id = ?', [$userId]);
            $parentId = $user ? (int) ($user['parent_id'] ?? 0) : 0;
        }

        $sql = 'SELECT p.*, s.name AS server_name, n.name AS target_network_name, n.network_id AS zt_network_id, n.user_id AS network_owner_id,
                       owner.username AS owner_username
                FROM platform_products p
                LEFT JOIN servers s ON p.server_id = s.id
                LEFT JOIN networks n ON p.network_id = n.id
                LEFT JOIN users owner ON p.owner_user_id = owner.id
                WHERE (';
        $params = [];

        $sql .= '(p.product_type = ? AND p.owner_user_id IS NULL)';
        $params[] = 'network';
        $sql .= ' OR (p.product_type = ? AND p.owner_user_id IS NULL)';
        $params[] = 'node';
        $sql .= ' OR (p.product_type = ? AND p.owner_user_id IS NULL)';
        $params[] = 'storaged';
        $sql .= ' OR (p.product_type = ? AND p.owner_user_id IS NULL)';
        $params[] = 'exit_traffic';
        $sql .= ' OR (p.product_type = ? AND p.owner_user_id IS NULL)';
        $params[] = 'print_share';

        if ($parentId > 0) {
            $sql .= ' OR (p.product_type = ? AND p.owner_user_id = ?)';
            $params[] = 'node';
            $params[] = $parentId;
        }

        if ($role === 'subadmin' && $userId > 0) {
            $sql .= ' OR (p.product_type = ? AND (p.owner_user_id = ? OR n.user_id = ?))';
            $params[] = 'node';
            $params[] = $userId;
            $params[] = $userId;
        }

        $sql .= ')';
        if ($activeOnly) {
            $sql .= ' AND p.is_active = 1';
        }
        $sql .= ' ORDER BY p.sort_order ASC, p.id DESC';

        return ProductTiers::attachToProducts($this->db, $this->db->fetchAll($sql, $params) ?: []);
    }

    public function isOfficialProduct(array $product) {
        return $product['owner_user_id'] === null || $product['owner_user_id'] === '';
    }

    public function assertProductVisibleToBuyer($userId, $userRole, array $product) {
        if (!(int) ($product['is_active'] ?? 0)) {
            throw new \Exception('商品不存在或已下架');
        }
        if (!in_array($userRole, ['user', 'subadmin'], true)) {
            throw new \Exception('无权购买此商品');
        }

        if ($this->isOfficialProduct($product)) {
            return;
        }

        if (($product['product_type'] ?? '') !== 'node') {
            throw new \Exception('无权购买此商品');
        }

        $ownerId = (int) ($product['owner_user_id'] ?? 0);
        $networkOwnerId = (int) ($product['network_owner_id'] ?? 0);
        $userId = (int) $userId;

        if ($userRole === 'subadmin' && ($ownerId === $userId || $networkOwnerId === $userId)) {
            return;
        }

        $user = $this->db->fetchOne('SELECT parent_id FROM users WHERE id = ?', [$userId]);
        $parentId = $user ? (int) ($user['parent_id'] ?? 0) : 0;
        if ($parentId > 0 && $parentId === $ownerId) {
            return;
        }

        throw new \Exception('无权购买此商品');
    }

    public function listSubadminNetworksWithNodeProducts($subadminId) {
        $networks = $this->db->fetchAll(
            "SELECT n.* FROM networks n
             WHERE n.user_id = ?
               AND (n.lifecycle_status IS NULL OR n.lifecycle_status = 'active')
             ORDER BY n.id DESC",
            [(int) $subadminId]
        );

        $products = $this->db->fetchAll(
            "SELECT p.* FROM platform_products p
             WHERE p.product_type = 'node' AND p.owner_user_id = ?",
            [(int) $subadminId]
        );

        $productByNetwork = [];
        foreach ($products as $product) {
            $productByNetwork[(int) $product['network_id']] = $product;
        }

        $rows = [];
        foreach ($networks as $network) {
            $networkDbId = (int) $network['id'];
            $rows[] = [
                'network' => $network,
                'product' => $productByNetwork[$networkDbId] ?? null,
            ];
        }

        return $rows;
    }

    public function saveSubadminNodeProduct($subadminId, $networkDbId, array $data) {
        $network = $this->db->fetchOne(
            "SELECT * FROM networks WHERE id = ? AND user_id = ?",
            [(int) $networkDbId, (int) $subadminId]
        );
        if (!$network) {
            throw new \Exception('网络不存在或无权配置');
        }
        if (($network['lifecycle_status'] ?? 'active') !== 'active') {
            throw new \Exception('网络不可用，无法配置节点价格');
        }

        $price = (float) ($data['price'] ?? 0);
        $durationDays = (int) ($data['duration_days'] ?? 0);
        $isActive = !empty($data['is_active']) ? 1 : 0;
        $name = trim($data['name'] ?? '');
        if ($name === '') {
            $name = $network['name'] . ' 节点授权';
        }

        if ($isActive && ($price <= 0 || $durationDays <= 0)) {
            throw new \Exception('上架节点商品需填写有效价格和授权天数');
        }
        if ($price < 0 || $durationDays < 0) {
            throw new \Exception('价格与天数不能为负数');
        }

        $existing = $this->db->fetchOne(
            "SELECT * FROM platform_products
             WHERE product_type = 'node' AND network_id = ? AND owner_user_id = ?",
            [(int) $networkDbId, (int) $subadminId]
        );

        if ($existing) {
            $this->db->execute(
                'UPDATE platform_products SET name = ?, price = ?, duration_days = ?, is_active = ?, updated_at = NOW() WHERE id = ?',
                [$name, $price, $durationDays, $isActive, $existing['id']]
            );
            return (int) $existing['id'];
        }

        $this->db->execute(
            'INSERT INTO platform_products (product_type, name, description, price, duration_days, network_id, owner_user_id, is_active, sort_order)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0)',
            [
                'node',
                $name,
                '下属用户购买后连接网络将自动授权',
                $price,
                $durationDays > 0 ? $durationDays : 30,
                (int) $networkDbId,
                (int) $subadminId,
                $isActive,
            ]
        );

        return (int) $this->db->lastInsertId();
    }

    public function listRenewProductsForNetwork($networkDbId, $activeOnly = true) {
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkDbId]);
        if (!$network || empty($network['server_id'])) {
            return [];
        }

        $sql = 'SELECT p.*, s.name AS server_name
                FROM platform_products p
                LEFT JOIN servers s ON p.server_id = s.id
                WHERE p.product_type = ? AND p.server_id = ? AND p.owner_user_id IS NULL';
        $params = ['network', $network['server_id']];

        if ($activeOnly) {
            $sql .= ' AND p.is_active = 1';
        }
        $sql .= ' ORDER BY p.sort_order ASC, p.id DESC';

        return ProductTiers::attachToProducts($this->db, $this->db->fetchAll($sql, $params) ?: []);
    }

    public function getProduct($productId) {
        $product = $this->db->fetchOne(
            'SELECT p.*, s.name AS server_name, s.ip, s.port, s.api_token, n.name AS target_network_name, n.network_id AS zt_network_id, n.user_id AS network_owner_id
             FROM platform_products p
             LEFT JOIN servers s ON p.server_id = s.id
             LEFT JOIN networks n ON p.network_id = n.id
             WHERE p.id = ?',
            [$productId]
        );
        if (!$product) {
            return $product;
        }
        $attached = ProductTiers::attachToProducts($this->db, [$product]);
        return $attached[0];
    }

    public function purchase($userId, $userRole, $productId, array $payload) {
        $product = $this->getProduct($productId);
        if (!$product || !(int) $product['is_active']) {
            throw new \Exception('商品不存在或已下架');
        }

        $this->assertProductVisibleToBuyer($userId, $userRole, $product);

        if ($product['product_type'] === 'network') {
            return $this->purchaseNetwork($userId, $product, $payload);
        }

        if ($product['product_type'] === 'node') {
            return $this->purchaseNode($userId, $product, trim($payload['member_address'] ?? ''), $payload);
        }

        if ($product['product_type'] === 'storaged') {
            return $this->purchaseStoraged($userId, $product, $payload);
        }

        if ($product['product_type'] === 'exit_traffic') {
            return $this->purchaseExitTraffic($userId, $product, $payload);
        }

        if ($product['product_type'] === 'print_share') {
            return $this->purchasePrintShare($userId, $product, $payload);
        }

        throw new \Exception('未知商品类型');
    }

    /**
     * 按桌面幂等键查找该用户已完成的订单。
     *
     * @param int    $userId
     * @param string $requestId
     * @return array|null
     */
    public function findOrderByClientRequestId($userId, $requestId)
    {
        $requestId = trim((string) $requestId);
        if ($requestId === '') {
            return null;
        }
        return $this->db->fetchOne(
            'SELECT * FROM platform_orders WHERE user_id = ? AND client_request_id = ? AND status = ?',
            [(int) $userId, $requestId, 'completed']
        ) ?: null;
    }

    /**
     * 把已有订单还原成与 purchase() 相近的结果，供幂等重试返回。
     *
     * @param array $order
     * @return array
     */
    public function describeOrder(array $order)
    {
        $product = $this->getProduct((int) $order['product_id']);
        $network = null;
        if (!empty($order['result_network_id'])) {
            $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [(int) $order['result_network_id']]);
        }
        $type = $product['product_type'] ?? 'network';
        if (($order['order_action'] ?? '') === 'renew') {
            $type = 'network_renew';
        }
        return [
            'order_id' => (int) $order['id'],
            'type' => $type,
            'network_id' => $network['network_id'] ?? '',
            'network_db_id' => $network ? (int) $network['id'] : (int) ($order['result_network_id'] ?? 0),
            'network_name' => $order['network_name'] ?: ($network['name'] ?? ''),
            'member_address' => $order['member_address'] ?? '',
            'expiry_at' => $order['expiry_at'] ?? null,
            'authorized' => $type === 'node',
            'license_id' => (int) ($order['result_license_id'] ?? 0),
        ];
    }

    /**
     * 规范化桌面幂等键；非法或空则写 NULL。
     *
     * @param array $payload
     * @return string|null
     */
    private function clientRequestId(array $payload)
    {
        $id = trim((string) ($payload['client_request_id'] ?? ''));
        if ($id === '' || !preg_match('/^[0-9a-fA-F-]{36}$/', $id)) {
            return null;
        }
        return $id;
    }

    public function renewNetwork($userId, $userRole, $networkDbId, $productId) {
        if (!in_array($userRole, ['user', 'subadmin'], true)) {
            throw new \Exception('无权续费网络');
        }

        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkDbId]);
        if (!$network) {
            throw new \Exception('网络不存在');
        }
        if ((int) $network['user_id'] !== (int) $userId) {
            throw new \Exception('只能续费您自己购买的网络');
        }

        $lifecycle = $network['lifecycle_status'] ?? 'active';
        if ($lifecycle === 'deleted') {
            throw new \Exception('网络已注销，无法续费');
        }
        if ($lifecycle === 'expired') {
            if (empty($network['grace_until']) || strtotime($network['grace_until']) < time()) {
                throw new \Exception('宽限期已过，网络即将或已经注销');
            }
        }

        $product = $this->getProduct($productId);
        if (!$product || !(int) $product['is_active'] || $product['product_type'] !== 'network' || !$this->isOfficialProduct($product)) {
            throw new \Exception('无效的网络续费商品');
        }
        if ((int) $product['server_id'] !== (int) $network['server_id']) {
            throw new \Exception('续费商品与网络服务器不匹配');
        }

        $price = (float) $product['price'];
        $this->assertBalance($userId, $price);

        $durationDays = (int) $product['duration_days'];
        $now = time();
        $currentExpiry = !empty($network['expiry_date']) ? strtotime($network['expiry_date']) : 0;
        if ($currentExpiry > $now) {
            $newExpiryDate = date('Y-m-d H:i:s', $currentExpiry + ($durationDays * 86400));
        } else {
            $newExpiryDate = date('Y-m-d H:i:s', $now + ($durationDays * 86400));
        }

        $this->db->beginTransaction();
        try {
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);
            $this->db->execute(
                'UPDATE networks SET expiry_date = ?, status = ?, lifecycle_status = ?, expired_at = NULL, grace_until = NULL, updated_at = NOW() WHERE id = ?',
                [$newExpiryDate, 'active', 'active', $networkDbId]
            );

            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, renew_network_id, result_network_id, expiry_at, client_request_id)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)',
                [$userId, $product['id'], $price, 'completed', 'renew', $networkDbId, $networkDbId, $newExpiryDate, null]
            );
            $orderId = $this->db->lastInsertId();

            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城续费网络「' . $network['name'] . '」']
            );

            $reauthorized = $this->reauthorizeValidMembers($network, $newExpiryDate);

            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [
                    $userId,
                    'purchase',
                    '网络「' . $network['name'] . '」续费成功，有效期至 ' . $newExpiryDate
                        . ($reauthorized > 0 ? '，已恢复 ' . $reauthorized . ' 个节点授权' : ''),
                ]
            );

            $this->db->commit();

            // 到期时停掉的成员、宽限期里被控制器删掉的网络，一并恢复。
            // 恢复失败不回滚续费（钱已扣、到期日已延），记日志并通知管理员处理。
            $wasActive = ($network['lifecycle_status'] ?? 'active') === 'active';
            if (!$wasActive) {
                try {
                    $restored = NetworkLifecycle::restore($this->db, $network);
                    $reauthorized = max($reauthorized, $restored['authorized']);
                } catch (\Exception $e) {
                    Security::log('续费后恢复网络失败 ' . $network['network_id'] . ': ' . $e->getMessage(), 'error');
                    $this->db->execute(
                        'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                        [$userId, 'system', '网络「' . $network['name'] . '」已续费，但自动恢复节点授权失败，请联系管理员处理。']
                    );
                }
            }

            return [
                'order_id' => $orderId,
                'type' => 'network_renew',
                'network_id' => $network['network_id'],
                'network_name' => $network['name'],
                'expiry_at' => $newExpiryDate,
                'reauthorized' => $reauthorized,
            ];
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    /**
     * 购买或续费储存端使用权，不建 ZeroTier 网络。
     *
     * @param int   $userId
     * @param array $product
     * @param array $payload
     * @return array
     */
    private function purchaseStoraged($userId, array $product, array $payload)
    {
        if (!$this->isOfficialProduct($product)) {
            throw new \Exception('无权购买此商品');
        }
        $price = (float) $product['price'];
        $this->assertBalance($userId, $price);
        $days = (int) $product['duration_days'];
        if ($days <= 0) {
            throw new \Exception('商品时长无效');
        }

        $this->db->beginTransaction();
        try {
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);
            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, expiry_at, client_request_id)
                 VALUES (?, ?, ?, ?, ?, NULL, ?)',
                [$userId, $product['id'], $price, 'completed', 'create', $this->clientRequestId($payload)]
            );
            $orderId = (int) $this->db->lastInsertId();
            $license = StoragedLicense::grantOrExtend($this->db, (int) $userId, $orderId, $days);
            $expiryAt = $license['expires_at'] ?? null;
            $this->db->execute(
                'UPDATE platform_orders SET result_license_id = ?, expiry_at = ? WHERE id = ?',
                [(int) $license['id'], $expiryAt, $orderId]
            );
            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城购买储存端使用权']
            );
            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [
                    $userId,
                    'purchase',
                    '储存端使用权已开通，有效期至 ' . $expiryAt . '。请在储存端登录本站并激活本机，之后由服务自动对码。',
                ]
            );
            $this->db->commit();
            return [
                'order_id' => $orderId,
                'type' => 'storaged',
                'expiry_at' => $expiryAt,
                'license_id' => (int) $license['id'],
            ];
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    /** 收费打印共享端使用权：余额购买，续费从到期日顺延；有效期内 XT远程打印收费版才能开启收款共享。 */
    private function purchasePrintShare($userId, array $product, array $payload)
    {
        if (!$this->isOfficialProduct($product)) {
            throw new \Exception('无权购买此商品');
        }
        $price = (float) $product['price'];
        $days = (int) $product['duration_days'];
        if ($days <= 0) {
            throw new \Exception('商品时长无效');
        }
        $this->assertBalance($userId, $price);
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        $members = new MembershipService($this->db);
        $members->ensure();
        $this->db->beginTransaction();
        try {
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);
            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, expiry_at, client_request_id)
                 VALUES (?, ?, ?, ?, ?, NULL, ?)',
                [$userId, $product['id'], $price, 'completed', 'create', $this->clientRequestId($payload)]
            );
            $orderId = (int) $this->db->lastInsertId();
            $license = $members->grantPrintShare((int) $userId, $orderId, $days);
            $this->db->execute('UPDATE platform_orders SET expiry_at = ? WHERE id = ?', [$license['expires_at'], $orderId]);
            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城购买收费打印共享端使用权']
            );
            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [$userId, 'purchase', '收费打印共享端使用权已开通，有效期至 ' . $license['expires_at'] . '。在 XT远程打印收费版登录本账号即可开启收款共享。']
            );
            $this->db->commit();
            return ['order_id' => $orderId, 'type' => 'print_share', 'expiry_at' => $license['expires_at']];
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    /** 出口流量套餐：按档位的每月流量开通，从现在起按商品时长有效，多份额度相加。 */
    private function purchaseExitTraffic($userId, array $product, array $payload)
    {
        if (!$this->isOfficialProduct($product)) {
            throw new \Exception('无权购买此商品');
        }
        $tier = ProductTiers::resolve($this->db, $product, $payload['tier_id'] ?? 0, $payload['seats'] ?? 0);
        $price = (float) $tier['price'];
        $gb = (int) $tier['seats'];
        $days = (int) $product['duration_days'];
        if ($days <= 0 || $gb <= 0) {
            throw new \Exception('商品时长或流量档位无效');
        }
        $this->assertBalance($userId, $price);
        require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
        $exits = new NetworkExitService($this->db);
        $exits->ensure();

        $this->db->beginTransaction();
        try {
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);
            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, expiry_at, client_request_id, tier_id, seat_count)
                 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)',
                [$userId, $product['id'], $price, 'completed', 'create', $this->clientRequestId($payload), (int) $tier['id'], $gb]
            );
            $orderId = (int) $this->db->lastInsertId();
            $plan = $exits->grantPlan($userId, $orderId, (int) $product['id'], $gb * 1073741824, $days);
            $this->db->execute('UPDATE platform_orders SET expiry_at = ? WHERE id = ?', [$plan['expires_at'], $orderId]);
            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城购买出口流量 每月 ' . $gb . ' GB']
            );
            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [$userId, 'purchase', '出口流量已开通：每月 ' . $gb . ' GB，有效期至 ' . $plan['expires_at'] . '。在 XT组网助手登录本账号即可走服务器出口。']
            );
            $this->db->commit();
            return ['order_id' => $orderId, 'type' => 'exit_traffic', 'expiry_at' => $plan['expires_at'], 'monthly_gb' => $gb];
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    private function purchaseNetwork($userId, array $product, array $payload) {
        $networkName = trim((string) ($payload['network_name'] ?? ''));
        if ($networkName === '') {
            throw new \Exception('请输入网络名称');
        }
        if (empty($product['server_id']) || empty($product['ip'])) {
            throw new \Exception('商品未配置有效服务器');
        }

        $tier = ProductTiers::resolve($this->db, $product, $payload['tier_id'] ?? 0, $payload['seats'] ?? 0);
        $price = (float) $tier['price'];
        $this->assertBalance($userId, $price);

        $provisioner = new NetworkProvisionService($this->db);
        $provisioned = $provisioner->provision([
            'server_id' => (int) $product['server_id'],
            'name' => $networkName,
            'owner_user_id' => (int) $userId,
            'seat_limit' => (int) $tier['seats'],
            'duration_days' => (int) $product['duration_days'],
        ]);

        $ipPool = $provisioned['ip_pool'];
        $nwid = $provisioned['network_id'];
        $networkDbId = $provisioned['network_db_id'];
        $expiryAt = $provisioned['expiry_at'];

        try {
            $this->db->beginTransaction();

            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);
            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, network_name, result_network_id, expiry_at, client_request_id, tier_id, seat_count)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)',
                [$userId, $product['id'], $price, 'completed', 'create', $networkName, $networkDbId, $expiryAt, $this->clientRequestId($payload), $tier['id'], $tier['seats']]
            );
            $orderId = $this->db->lastInsertId();

            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城购买网络「' . $networkName . '」']
            );

            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [
                    $userId,
                    'purchase',
                    '您已成功购买网络「' . $networkName . '」，Network ID: ' . $nwid
                        . '，授权上限 ' . (int) $tier['seats']
                        . '，IP 池: ' . $ipPool['ipRangeStart'] . ' ~ ' . $ipPool['ipRangeEnd']
                        . '（已启用 IPv4 自动分配），有效期至 ' . $expiryAt,
                ]
            );

            $this->db->commit();

            return [
                'order_id' => $orderId,
                'type' => 'network',
                'network_id' => $nwid,
                'network_db_id' => $networkDbId,
                'network_name' => $networkName,
                'expiry_at' => $expiryAt,
                'ip_pool' => $ipPool,
                'seat_limit' => (int) $tier['seats'],
                'tier_id' => (int) $tier['id'],
            ];
        } catch (\Exception $e) {
            $this->db->rollBack();
            try {
                $api = new ZeroTierApi($provisioned['api_url'], $product['api_token']);
                $api->deleteNetwork($nwid);
                $this->db->execute('DELETE FROM networks WHERE id = ?', [$networkDbId]);
            } catch (\Exception $cleanup) {
                Security::log('购买失败回滚删网失败: ' . $cleanup->getMessage(), 'error');
            }
            throw $e;
        }
    }

    private function purchaseNode($userId, array $product, $memberAddress, array $payload = []) {
        if (strlen($memberAddress) !== 10) {
            throw new \Exception('ZeroTier My Address 必须是 10 位字符');
        }
        if (empty($product['network_id']) || empty($product['zt_network_id'])) {
            throw new \Exception('商品未配置有效网络');
        }

        $price = (float) $product['price'];
        $this->assertBalance($userId, $price);

        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$product['network_id']]);
        if (!$network) {
            throw new \Exception('目标网络不存在');
        }
        if (($network['lifecycle_status'] ?? 'active') !== 'active') {
            throw new \Exception('目标网络不可用');
        }
        NetworkSeatLimit::assertCanAuthorize($this->db, $network, $memberAddress);

        $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
        if (!$credentials) {
            throw new \Exception('目标网络 API 未配置');
        }

        $expiryAt = date('Y-m-d H:i:s', strtotime('+' . (int) $product['duration_days'] . ' days'));
        $ztNetworkId = $network['network_id'];
        $memberName = '节点-' . substr($memberAddress, 0, 6);

        $this->db->beginTransaction();
        try {
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, $userId]);

            $existingMember = $this->db->fetchOne(
                'SELECT * FROM network_members WHERE network_id = ? AND member_id = ?',
                [$ztNetworkId, $memberAddress]
            );

            if ($existingMember) {
                $newExpiry = $expiryAt;
                if (!empty($existingMember['expiry_at']) && strtotime($existingMember['expiry_at']) > time()) {
                    $newExpiry = date('Y-m-d H:i:s', strtotime($existingMember['expiry_at'] . ' +' . (int) $product['duration_days'] . ' days'));
                }
                $this->db->execute(
                    'UPDATE network_members SET member_name = ?, expiry_at = ?, authorization_status = 0, updated_at = NOW() WHERE id = ?',
                    [$memberName, $newExpiry, $existingMember['id']]
                );
                $expiryAt = $newExpiry;
            } else {
                $this->db->execute(
                    'INSERT INTO network_members (network_id, member_id, member_name, expiry_at, authorization_status, created_at, updated_at)
                     VALUES (?, ?, ?, ?, 0, NOW(), NOW())',
                    [$ztNetworkId, $memberAddress, $memberName, $expiryAt]
                );
            }

            $this->db->execute(
                'INSERT INTO platform_orders (user_id, product_id, amount, status, order_action, member_address, result_network_id, expiry_at, client_request_id)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)',
                [$userId, $product['id'], $price, 'completed', 'create', $memberAddress, $network['id'], $expiryAt, $this->clientRequestId($payload)]
            );
            $orderId = $this->db->lastInsertId();

            $this->db->execute(
                'INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [$userId, 'consume', $price, '平台商城购买节点授权 ' . $memberAddress]
            );

            $authorized = $this->tryAuthorizeMember($credentials, $ztNetworkId, $memberAddress, $expiryAt);

            $this->db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [
                    $userId,
                    'purchase',
                    $authorized
                        ? '节点 ' . $memberAddress . ' 已授权，有效期至 ' . $expiryAt
                        : '节点 ' . $memberAddress . ' 购买成功，请加入网络 ' . $ztNetworkId . ' 后将自动授权',
                ]
            );

            $this->db->commit();

            return [
                'order_id' => $orderId,
                'type' => 'node',
                'member_address' => $memberAddress,
                'network_id' => $ztNetworkId,
                'network_name' => $network['name'],
                'expiry_at' => $expiryAt,
                'authorized' => $authorized,
            ];
        } catch (\Exception $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    private function assertNodePurchasePermission($userId, $userRole, array $product) {
        $this->assertProductVisibleToBuyer($userId, $userRole, $product);
    }

    public function reauthorizeValidMembers(array $network, $networkExpiryAt) {
        $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
        if (!$credentials) {
            return 0;
        }

        $members = $this->db->fetchAll(
            'SELECT * FROM network_members WHERE network_id = ? AND expiry_at IS NOT NULL AND expiry_at > NOW()',
            [$network['network_id']]
        );

        $count = 0;
        foreach ($members as $member) {
            $memberExpiry = strtotime($member['expiry_at']);
            $authExpiry = min($memberExpiry, strtotime($networkExpiryAt));
            if ($this->tryAuthorizeMember($credentials, $network['network_id'], $member['member_id'], date('Y-m-d H:i:s', $authExpiry))) {
                $count++;
            }
        }

        return $count;
    }

    public function processPendingNodeAuthorizations() {
        $members = $this->db->fetchAll(
            'SELECT nm.*, n.id AS network_db_id, n.network_id AS zt_network_id, n.server_id, n.api_url, n.api_key
             FROM network_members nm
             JOIN networks n ON nm.network_id = n.network_id
             WHERE nm.authorization_status = 0
               AND nm.expiry_at IS NOT NULL
               AND nm.expiry_at > NOW()
               AND (n.lifecycle_status IS NULL OR n.lifecycle_status = \'active\')'
        );

        $processed = 0;
        foreach ($members as $member) {
            $network = [
                'id' => $member['network_db_id'],
                'network_id' => $member['zt_network_id'],
                'server_id' => $member['server_id'],
                'api_url' => $member['api_url'],
                'api_key' => $member['api_key'],
            ];
            $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
            if (!$credentials) {
                continue;
            }

            if ($this->tryAuthorizeMember($credentials, $member['zt_network_id'], $member['member_id'], $member['expiry_at'])) {
                $processed++;
            }
        }

        return $processed;
    }

    /**
     * 立即尝试授权一个节点（没入网时返回 false，由定时补授权接着做）。网络锁账号租期换绑用。
     */
    public function authorizeNodeNow($ztNetworkId, $memberId, $expiryAt) {
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$ztNetworkId]);
        if (!$network) {
            return false;
        }
        $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
        if (!$credentials) {
            return false;
        }
        return $this->tryAuthorizeMember($credentials, $ztNetworkId, $memberId, $expiryAt);
    }

    private function tryAuthorizeMember(array $credentials, $ztNetworkId, $memberId, $expiryAt) {
        try {
            $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
            $members = $api->getMembers($ztNetworkId);
            $joined = false;
            if (is_array($members)) {
                foreach ($members as $member) {
                    $nodeId = $member['nodeId'] ?? null;
                    if ($nodeId === $memberId) {
                        $joined = true;
                        break;
                    }
                }
            }

            if (!$joined) {
                return false;
            }

            $network = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$ztNetworkId]);
            if ($network) {
                try {
                    NetworkSeatLimit::assertCanAuthorize($this->db, $network, $memberId);
                } catch (\Exception $e) {
                    Security::log('平台商城自动授权跳过: ' . $e->getMessage(), 'info');
                    return false;
                }
            }

            $api->authorizeMember($ztNetworkId, $memberId, true, date('c', strtotime($expiryAt)));
            $this->db->execute(
                'UPDATE network_members SET authorization_status = 1, authorized_at = NOW(), updated_at = NOW()
                 WHERE network_id = ? AND member_id = ?',
                [$ztNetworkId, $memberId]
            );
            Security::log('平台商城自动授权: 网络=' . $ztNetworkId . ', 成员=' . $memberId, 'info');
            return true;
        } catch (\Exception $e) {
            Security::log('平台商城自动授权失败: ' . $e->getMessage(), 'error');
            return false;
        }
    }

    private function assertBalance($userId, $price) {
        $user = $this->db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        if (!$user || (float) $user['balance'] < $price) {
            throw new \Exception('余额不足，请先充值');
        }
    }
}
