<?php
// 用户管理控制器
require_once APP_DIR . '/modules/admin/controllers/BaseAdminController.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';

use App\Helpers\UserHierarchy;

class UserAdminController extends BaseAdminController {
    public function __construct() {
        parent::__construct();
        $this->checkLogin();
    }
    
    public function users() {
        $users = $this->db->fetchAll('SELECT * FROM users');
        
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        include APP_DIR . '/modules/account/views/admin/users.php';
    }
    
    public function addUser() {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        // 显示添加用户页面
        include APP_DIR . '/modules/account/views/admin/add_user.php';
    }
    
    public function addUserPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/users', '无效的请求', 'error');
        }
        
        // 处理添加用户请求
        $username = $this->sanitize($_POST['username'] ?? '');
        $email = $this->sanitize($_POST['email'] ?? '');
        $password = $this->sanitize($_POST['password'] ?? '');
        $name = $this->sanitize($_POST['name'] ?? '');
        $phone = $this->sanitize($_POST['phone'] ?? '');
        $zerotier_id = $this->sanitize($_POST['zerotier_id'] ?? '');
        $role = $this->sanitize($_POST['role'] ?? 'user');
        
        // 验证输入
        if (empty($username) || empty($email) || empty($password)) {
            $this->redirect('/admin/add-user', '请填写用户名、邮箱和密码', 'error');
        }
        
        // 检查用户名是否已存在
        $this->checkAndAddUserFields($this->db);
        UserHierarchy::ensureSchema($this->db);
        $existingUser = $this->db->fetchOne('SELECT * FROM users WHERE username = ?', [$username]);
        if ($existingUser) {
            $this->redirect('/admin/add-user', '用户名已存在', 'error');
        }
        
        // 检查邮箱是否已存在
        $existingEmail = $this->db->fetchOne('SELECT * FROM users WHERE email = ?', [$email]);
        if ($existingEmail) {
            $this->redirect('/admin/add-user', '邮箱已存在', 'error');
        }
        
        // 加密密码
        $hashedPassword = password_hash($password, PASSWORD_DEFAULT);
        
        // 添加用户
        try {
            $this->db->execute('INSERT INTO users (username, email, password, name, phone, zerotier_id, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, NOW(), NOW())', 
                [$username, $email, $hashedPassword, $name, $phone, $zerotier_id, $role]);

            $newUserId = $this->db->lastInsertId();
            if ($role === 'subadmin') {
                UserHierarchy::ensureSubadminInviteCode($this->db, $newUserId);
            }
            
            $this->log('管理员添加用户: ' . $username);
            $this->redirect('/admin/users', '用户添加成功！');
        } catch (Exception $e) {
            $this->log('添加用户失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/add-user', '添加用户失败: ' . $e->getMessage(), 'error');
        }
    }
    
    /** 账号的出口流量套餐：本月额度和用量、全部套餐、手动赠送和作废。 */
    public function exitTraffic($userId) {
        $user = $this->db->fetchOne('SELECT id, username, email, role FROM users WHERE id = ?', [(int) $userId]);
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
        $service = new \App\Services\NetworkExitService($this->db);
        $allowance = $service->allowance((int) $user['id']);
        $plans = $service->listPlans((int) $user['id']);
        $nodes = $this->db->fetchAll('SELECT member_id, updated_at FROM exit_node_accounts WHERE user_id = ? ORDER BY updated_at DESC', [(int) $user['id']]) ?: [];
        // 设备名：路由器用绑定时的名字，组网助手用网络成员备注，其次主机名
        foreach ($nodes as &$node) {
            $node['name'] = '';
            $node['kind'] = '';
            try {
                $router = $this->db->fetchOne('SELECT name FROM router_devices WHERE address = ? AND revoked_at IS NULL', [$node['member_id']]);
                $mesh = $router ? null : $this->db->fetchOne('SELECT os, hostname FROM mesh_devices WHERE node_id = ?', [$node['member_id']]);
                $member = $router ? null : $this->db->fetchOne("SELECT member_name FROM network_members WHERE member_id = ? AND member_name <> '' LIMIT 1", [$node['member_id']]);
                $node['name'] = $router ? $router['name'] : (($member['member_name'] ?? '') ?: ($mesh['hostname'] ?? ''));
                $node['kind'] = $router ? '路由器' : (['windows' => 'Windows', 'linux' => 'Linux'][$mesh['os'] ?? ''] ?? '');
            } catch (\PDOException $e) {
                // 没有路由器或组网助手表的环境只显示节点 ID
            }
        }
        unset($node);
        $csrfToken = $this->generateCsrfToken();
        include APP_DIR . '/modules/exit/views/admin/user_exit_traffic.php';
    }

    public function exitTrafficPost() {
        $userId = (int) ($_POST['user_id'] ?? 0);
        $back = '/admin/user-exit-traffic/' . $userId;
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect($back, '页面已过期，请刷新后重试', 'error');
        }
        $user = $this->db->fetchOne('SELECT id, username FROM users WHERE id = ?', [$userId]);
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
        $service = new \App\Services\NetworkExitService($this->db);
        $action = $_POST['action'] ?? '';
        if ($action === 'grant') {
            $gb = (int) ($_POST['monthly_gb'] ?? 0);
            $days = (int) ($_POST['days'] ?? 0);
            if ($gb < 1 || $gb > 1000000 || $days < 1 || $days > 3650) {
                $this->redirect($back, '每月流量要在 1~1000000 GB，有效天数要在 1~3650 天', 'error');
            }
            $note = trim((string) ($_POST['note'] ?? ''));
            $plan = $service->grantPlan($userId, null, null, $gb * 1073741824, $days, $note !== '' ? $note : '后台赠送', (int) $_SESSION['user']['id']);
            $this->log('赠送出口流量套餐 user_id=' . $userId . ' plan_id=' . (int) $plan['id'] . ' 每月 ' . $gb . ' GB ' . $days . ' 天');
            $this->redirect($back, '已赠送：每月 ' . $gb . ' GB，有效期至 ' . $plan['expires_at']);
        }
        if ($action === 'void') {
            $planId = (int) ($_POST['plan_id'] ?? 0);
            if (!$service->voidPlan($userId, $planId)) {
                $this->redirect($back, '套餐不存在或已作废', 'error');
            }
            $this->log('作废出口流量套餐 user_id=' . $userId . ' plan_id=' . $planId);
            $this->redirect($back, '套餐 #' . $planId . ' 已作废，立即不再计入额度');
        }
        $this->redirect($back, '未知操作', 'error');
    }

    public function editUser($userId) {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        // 获取用户信息
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [$userId]);
        
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        
        // 显示编辑用户页面
        include APP_DIR . '/modules/account/views/admin/edit_user.php';
    }
    
    public function editUserPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/users', '无效的请求', 'error');
        }
        
        // 处理编辑用户请求
        $userId = $this->sanitize($_POST['user_id'] ?? '');
        $username = $this->sanitize($_POST['username'] ?? '');
        $email = $this->sanitize($_POST['email'] ?? '');
        $password = $this->sanitize($_POST['password'] ?? '');
        $name = $this->sanitize($_POST['name'] ?? '');
        $phone = $this->sanitize($_POST['phone'] ?? '');
        $zerotier_id = $this->sanitize($_POST['zerotier_id'] ?? '');
        $role = $this->sanitize($_POST['role'] ?? 'user');
        
        // 验证输入
        if (empty($userId) || empty($username) || empty($email)) {
            $this->redirect('/admin/edit-user/' . $userId, '请填写用户ID、用户名和邮箱', 'error');
        }
        
        // 获取用户信息
        $this->checkAndAddUserFields($this->db);
        
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [$userId]);
        
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        
        // 检查用户名是否已存在（排除当前用户）
        $existingUser = $this->db->fetchOne('SELECT * FROM users WHERE username = ? AND id != ?', [$username, $userId]);
        if ($existingUser) {
            $this->redirect('/admin/edit-user/' . $userId, '用户名已存在', 'error');
        }
        
        // 检查邮箱是否已存在（排除当前用户）
        $existingEmail = $this->db->fetchOne('SELECT * FROM users WHERE email = ? AND id != ?', [$email, $userId]);
        if ($existingEmail) {
            $this->redirect('/admin/edit-user/' . $userId, '邮箱已存在', 'error');
        }
        
        // 构建更新数据
        $updateData = [
            'username' => $username,
            'email' => $email,
            'name' => $name,
            'phone' => $phone,
            'zerotier_id' => $zerotier_id,
            'role' => $role,
            'updated_at' => date('Y-m-d H:i:s')
        ];
        
        // 如果提供了新密码，则更新密码
        if (!empty($password)) {
            $updateData['password'] = password_hash($password, PASSWORD_DEFAULT);
        }
        
        // 更新用户信息
        try {
            $this->db->execute('UPDATE users SET username = ?, email = ?, password = ?, name = ?, phone = ?, zerotier_id = ?, role = ?, updated_at = ? WHERE id = ?', 
                [$updateData['username'], $updateData['email'], $updateData['password'] ?? $user['password'], $updateData['name'], $updateData['phone'], $updateData['zerotier_id'], $updateData['role'], $updateData['updated_at'], $userId]);

            if ($role === 'subadmin') {
                UserHierarchy::ensureSubadminInviteCode($this->db, $userId);
            }
            
            $this->log('管理员编辑用户: ' . $username);
            $this->redirect('/admin/users', '用户编辑成功！');
        } catch (Exception $e) {
            $this->log('编辑用户失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/edit-user/' . $userId, '编辑用户失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function rechargeUser($userId) {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        // 获取用户信息
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [$userId]);
        
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }

        if (!UserHierarchy::canAdminRechargeTarget($user['role'])) {
            $this->redirect('/admin/users', '只能为子管理员或普通用户充值', 'error');
        }
        
        // 显示充值页面
        include APP_DIR . '/modules/membership/views/admin/recharge_user.php';
    }
    
    public function rechargeUserPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/users', '无效的请求', 'error');
        }
        
        // 处理充值请求
        $userId = $this->sanitize($_POST['user_id'] ?? '');
        $amount = $this->sanitize($_POST['amount'] ?? '');
        $description = $this->sanitize($_POST['description'] ?? '');
        
        // 验证输入
        if (empty($userId) || empty($amount) || !is_numeric($amount) || $amount <= 0) {
            $this->redirect('/admin/recharge-user/' . $userId, '请输入有效的充值金额', 'error');
        }

        $targetUser = $this->db->fetchOne('SELECT id, role, username FROM users WHERE id = ?', [$userId]);
        if (!$targetUser) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        if (!UserHierarchy::canAdminRechargeTarget($targetUser['role'])) {
            $this->redirect('/admin/users', '只能为子管理员或普通用户充值', 'error');
        }
        
        // 充值操作
        try {
            // 开始事务
            $this->db->beginTransaction();
            
            // 更新用户余额
            $operatorId = $_SESSION['user']['id'] ?? null;
            $this->db->execute('UPDATE users SET balance = balance + ? WHERE id = ?', [$amount, $userId]);
            
            // 生成充值交易记录
            $this->db->execute('INSERT INTO transactions (user_id, operator_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, ?, NOW())', 
                [$userId, $operatorId, 'recharge', $amount, $description ?: '最高管理员充值']);
            
            // 提交事务
            $this->db->commit();
            
            $this->log('管理员为用户充值: 用户ID: ' . $userId . ', 金额: ' . $amount);
            $this->redirect('/admin/users', '充值成功！');
        } catch (Exception $e) {
            // 回滚事务
            $this->db->rollBack();
            $this->log('充值失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/recharge-user/' . $userId, '充值失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function deleteUser($userId) {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/users', '无效的请求', 'error');
        }
        
        // 获取用户信息
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [$userId]);
        
        if (!$user) {
            $this->redirect('/admin/users', '用户不存在', 'error');
        }
        
        // 检查部署配置中的保护账号
        if (UserHierarchy::accountDeletionProtected($user['email'])) {
            $this->redirect('/admin/users', '该用户不能被删除', 'error');
        }
        
        // 删除用户
        try {
            // 开始事务
            $this->db->beginTransaction();
            
            // 删除用户相关的网络用户关联
            $this->db->execute('DELETE FROM network_users WHERE user_id = ?', [$userId]);
            
            // 删除用户相关的网络成员关联
            $this->db->execute('DELETE FROM network_members WHERE member_id IN (SELECT zerotier_id FROM users WHERE id = ?)', [$userId]);
            
            // 删除用户相关的交易记录
            $this->db->execute('DELETE FROM transactions WHERE user_id = ?', [$userId]);
            
            // 删除用户
            $this->db->execute('DELETE FROM users WHERE id = ?', [$userId]);
            
            // 提交事务
            $this->db->commit();
            
            $this->log('管理员删除用户: 用户ID: ' . $userId . ', 用户名: ' . $user['username']);
            $this->redirect('/admin/users', '用户删除成功！');
        } catch (Exception $e) {
            // 回滚事务
            $this->db->rollBack();
            $this->log('删除用户失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/users', '删除用户失败: ' . $e->getMessage(), 'error');
        }
    }
}
