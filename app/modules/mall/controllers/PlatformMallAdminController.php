<?php
require_once APP_DIR . '/modules/admin/controllers/BaseAdminController.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/mall/helpers/ProductTiers.php';

use App\Helpers\Schema;
use App\Helpers\ProductTiers;

class PlatformMallAdminController extends BaseAdminController {
    public function index() {
        Schema::ensure($this->db);
        $this->rebindOfficialNodeProducts();
        $products = $this->db->fetchAll(
            'SELECT p.*, s.name AS server_name, n.name AS target_network_name, n.network_id AS zt_network_id,
                    owner.username AS owner_username
             FROM platform_products p
             LEFT JOIN servers s ON p.server_id = s.id
             LEFT JOIN networks n ON p.network_id = n.id
             LEFT JOIN users owner ON p.owner_user_id = owner.id
             ORDER BY p.sort_order ASC, p.id DESC'
        );
        $orders = $this->db->fetchAll(
            'SELECT po.*, u.username, pp.name AS product_name, pp.product_type
             FROM platform_orders po
             LEFT JOIN users u ON po.user_id = u.id
             LEFT JOIN platform_products pp ON po.product_id = pp.id
             ORDER BY po.id DESC LIMIT 50'
        );
        $products = ProductTiers::attachToProducts($this->db, $products ?: []);
        $csrfToken = $this->generateCsrfToken();
        include APP_DIR . '/modules/mall/views/admin/platform_mall.php';
    }

    public function add() {
        Schema::ensure($this->db);
        $csrfToken = $this->generateCsrfToken();
        $product = null;
        $tiers = [];
        $servers = $this->db->fetchAll('SELECT id, name, ip, port FROM servers WHERE role <> \'exit\' ORDER BY id DESC');
        $networks = $this->listAdminOwnedNetworks();
        include APP_DIR . '/modules/mall/views/admin/platform_mall_form.php';
    }

    public function addPost() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/platform-mall', '无效的请求', 'error');
        }
        $this->saveProduct();
    }

    public function edit($id) {
        Schema::ensure($this->db);
        $product = $this->db->fetchOne('SELECT * FROM platform_products WHERE id = ?', [$id]);
        if (!$product) {
            $this->redirect('/admin/platform-mall', '商品不存在', 'error');
        }
        $csrfToken = $this->generateCsrfToken();
        $tiers = ProductTiers::listForProduct($this->db, (int) $product['id']);
        $servers = $this->db->fetchAll('SELECT id, name, ip, port FROM servers WHERE role <> \'exit\' ORDER BY id DESC');
        $networks = $this->listAdminOwnedNetworks();
        include APP_DIR . '/modules/mall/views/admin/platform_mall_form.php';
    }

    public function editPost() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/platform-mall', '无效的请求', 'error');
        }
        $this->saveProduct((int) ($_POST['id'] ?? 0));
    }

    public function delete($id) {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/platform-mall', '无效的请求', 'error');
        }
        $this->db->execute('DELETE FROM platform_product_tiers WHERE product_id = ?', [(int) $id]);
        $this->db->execute('DELETE FROM platform_products WHERE id = ?', [(int) $id]);
        $this->redirect('/admin/platform-mall', '商品已删除');
    }

    public function toggle($id) {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/platform-mall', '无效的请求', 'error');
        }
        $product = $this->db->fetchOne('SELECT id, is_active FROM platform_products WHERE id = ?', [(int) $id]);
        if (!$product) {
            $this->redirect('/admin/platform-mall', '商品不存在', 'error');
        }
        $next = ((int) $product['is_active']) ? 0 : 1;
        $this->db->execute('UPDATE platform_products SET is_active = ?, updated_at = NOW() WHERE id = ?', [$next, (int) $id]);
        $this->redirect('/admin/platform-mall', $next ? '已上架' : '已下架');
    }

    private function listAdminOwnedNetworks() {
        return $this->db->fetchAll(
            "SELECT n.id, n.name, n.network_id
             FROM networks n
             JOIN users u ON n.user_id = u.id
             WHERE u.role = 'admin'
               AND (n.lifecycle_status = 'active' OR n.lifecycle_status IS NULL)
             ORDER BY n.id DESC"
        );
    }

    private function rebindOfficialNodeProducts() {
        // 没有需要修正的商品时，列表请求只读，避免每次刷新都执行 UPDATE。
        $candidate = $this->db->fetchOne(
            "SELECT 1 FROM platform_products p
             JOIN networks n ON p.network_id = n.id
             JOIN users u ON n.user_id = u.id
             WHERE p.product_type = 'node' AND p.owner_user_id IS NULL AND u.role <> 'admin'
             LIMIT 1"
        );
        if (!$candidate) { return; }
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
    }

    private function saveProduct($id = 0) {
        Schema::ensure($this->db);

        $productType = $this->sanitize($_POST['product_type'] ?? '');
        $name = $this->sanitize($_POST['name'] ?? '');
        $description = trim($_POST['description'] ?? '');
        $price = (float) $this->sanitize($_POST['price'] ?? '0');
        $durationDays = (int) $this->sanitize($_POST['duration_days'] ?? '0');
        $serverId = (int) $this->sanitize($_POST['server_id'] ?? '0');
        $networkId = (int) $this->sanitize($_POST['network_id'] ?? '0');
        $sortOrder = (int) $this->sanitize($_POST['sort_order'] ?? '0');
        $isActive = isset($_POST['is_active']) ? 1 : 0;
        $tiers = ProductTiers::parseForm($_POST['tier_seats'] ?? [], $_POST['tier_prices'] ?? []);
        $failTo = $id ? '/admin/platform-mall/edit/' . $id : '/admin/platform-mall/add';

        if (!in_array($productType, ['network', 'node', 'storaged', 'exit_traffic', 'print_share'], true)) {
            $this->redirect('/admin/platform-mall/add', '请选择商品类型', 'error');
        }
        if (in_array($productType, ['network', 'exit_traffic'], true)) {
            if ($tiers === []) {
                $this->redirect($failTo, $productType === 'network' ? '网络商品请至少配置一档授权数和价格' : '出口流量商品请至少配置一档每月流量和价格', 'error');
            }
            $price = $tiers[0]['price'];
            foreach ($tiers as $t) {
                if ($t['price'] < $price) {
                    $price = $t['price'];
                }
            }
        }
        if ($name === '' || $price <= 0 || $durationDays <= 0) {
            $this->redirect($failTo, '请填写完整有效的商品信息', 'error');
        }
        if ($productType === 'network' && $serverId <= 0) {
            $this->redirect($id ? '/admin/platform-mall/edit/' . $id : '/admin/platform-mall/add', '网络商品必须选择服务器', 'error');
        }
        if ($productType === 'node' && $networkId <= 0) {
            $this->redirect($id ? '/admin/platform-mall/edit/' . $id : '/admin/platform-mall/add', '节点商品必须选择网络', 'error');
        }
        if ($productType === 'node') {
            $allowed = $this->db->fetchOne(
                "SELECT n.id FROM networks n JOIN users u ON n.user_id = u.id
                 WHERE n.id = ? AND u.role = 'admin'",
                [$networkId]
            );
            if (!$allowed) {
                $this->redirect($id ? '/admin/platform-mall/edit/' . $id : '/admin/platform-mall/add', '官方节点只能绑定管理员已开通的网络', 'error');
            }
        }

        $serverId = $productType === 'network' ? $serverId : null;
        $networkId = $productType === 'node' ? $networkId : null;

        if ($id > 0) {
            $this->db->execute(
                'UPDATE platform_products SET product_type = ?, name = ?, description = ?, price = ?, duration_days = ?, server_id = ?, network_id = ?, is_active = ?, sort_order = ?, updated_at = NOW() WHERE id = ?',
                [$productType, $name, $description, $price, $durationDays, $serverId, $networkId, $isActive, $sortOrder, $id]
            );
            $productId = $id;
        } else {
            $this->db->execute(
                'INSERT INTO platform_products (product_type, name, description, price, duration_days, server_id, network_id, is_active, sort_order) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)',
                [$productType, $name, $description, $price, $durationDays, $serverId, $networkId, $isActive, $sortOrder]
            );
            $productId = (int) $this->db->lastInsertId();
        }

        if (in_array($productType, ['network', 'exit_traffic'], true)) {
            ProductTiers::replaceForProduct($this->db, $productId, $tiers);
        } else {
            $this->db->execute('DELETE FROM platform_product_tiers WHERE product_id = ?', [$productId]);
        }
        $this->redirect('/admin/platform-mall', $id > 0 ? '商品更新成功' : '商品添加成功');
    }
}
