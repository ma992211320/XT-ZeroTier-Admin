<?php
// 用户控制器
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
require_once APP_DIR . '/modules/network/helpers/NetworkSeatLimit.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';


use App\Helpers\Security;
use App\Helpers\UserHierarchy;
use App\Helpers\Schema;
use App\Helpers\UserZerotier;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;
use App\Services\PlatformMallService;
use App\Helpers\ZeroTierApi;
use App\Helpers\NetworkSeatLimit;

class UserController {
    public function dashboard() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 初始化变量
        $networkCount = 0;
        $totalOnlineUsers = 0;
        $totalOrders = 0;
        $remainingDays = 0;
        $userBalance = 0;
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        // 连接数据库
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        
        // 获取用户余额
        $user = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        if ($user) {
            $userBalance = $user['balance'];
        }
        
        // 获取网络数量
        if ($isAdmin) {
            // 管理员获取所有网络
            $networks = $db->fetchAll('SELECT * FROM networks');
        } else {
            // 普通用户和子管理员获取自己创建的网络和被添加到的网络
            $networks = $db->fetchAll('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.user_id = ? OR nu.user_id = ? 
                                   GROUP BY n.id', [$userId, $userId]);
        }
        
        $networkCount = count($networks);
        
        // 网络卡片：在线数、席位、到期（管理员看全站网络，不逐个查控制器）
        $networkCards = [];
        if (!$isAdmin) {
            $liveNetworks = array_values(array_filter($networks, function ($n) {
                return ($n['lifecycle_status'] ?? 'active') !== 'deleted';
            }));
            $networkCards = $this->buildNetworkCards($db, $liveNetworks, $userId, $isAdmin);
        }
        $totalSeatsUsed = 0;
        foreach ($networkCards as $card) {
            $totalOnlineUsers += (int) $card['online_count'];
            $totalSeatsUsed += (int) $card['seats_used'];
        }
        
        // 获取订单数量
        Schema::ensure($db);
        if ($isAdmin) {
            $totalOrders = $db->fetchOne('SELECT COUNT(*) as count FROM platform_orders')['count'];
        } else {
            $totalOrders = $db->fetchOne('SELECT COUNT(*) as count FROM platform_orders WHERE user_id = ?', [$userId])['count'];
        }
        
        // 普通用户获取剩余时长
        if (!$isAdmin) {
            // 计算网络管理中最近的到期时间剩余时长
            $closestExpiry = null;
            foreach ($networks as $network) {
                if ($network['expiry_date']) {
                    $expiryDate = strtotime($network['expiry_date']);
                    if (!$closestExpiry || $expiryDate < $closestExpiry) {
                        $closestExpiry = $expiryDate;
                    }
                }
            }
            
            // 计算剩余天数
            if ($closestExpiry) {
                $now = time();
                $remainingSeconds = $closestExpiry - $now;
                if ($remainingSeconds > 0) {
                    $remainingDays = ceil($remainingSeconds / (24 * 60 * 60));
                } else {
                    $remainingDays = 0;
                }
            }
        }
        
        // 准备统计数据
        $stats = [
            'online_users' => $totalOnlineUsers,
            'remaining_days' => $remainingDays,
            'total_orders' => $totalOrders,
            'balance' => $userBalance
        ];

        $role = $_SESSION['user']['role'] ?? 'user';
        $platformProducts = [];
        $platformProductCounts = ['network' => 0, 'node' => 0, 'storaged' => 0, 'total' => 0];
        $storagedLicenseStatus = null;
        $storagedAclPending = 0;
        $cloudUsage = null;
        if (in_array($role, ['subadmin', 'user'], true)) {
            Schema::ensure($db);
            $mallService = new PlatformMallService($db);
            $platformProducts = $mallService->listProductsForRole($role, (int) $userId);
            foreach ($platformProducts as $product) {
                $type = (string) ($product['product_type'] ?? '');
                if ($type === 'network') {
                    $platformProductCounts['network']++;
                } elseif ($type === 'storaged') {
                    $platformProductCounts['storaged']++;
                } else {
                    $platformProductCounts['node']++;
                }
            }
            $platformProductCounts['total'] = count($platformProducts);
            $storagedLicenseStatus = StoragedLicense::publicStatus(
                $db,
                StoragedLicense::findByUser($db, (int) $userId)
            );
            $licRow = StoragedLicense::findByUser($db, (int) $userId);
            if ($licRow) {
                $storagedAclPending = StoragedAcl::pendingDeviceCount($db, (int) $licRow['id']);
                // 项目云端用量：开通了（Ultra、测试名单，或过期后还在取回期）才显示
                try {
                    require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
                    $cloudSvc = new \App\Services\ProjectCloudService($db);
                    $acc = $cloudSvc->access($licRow);
                    if ($acc['mode'] !== 'none') {
                        require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
                        $cloudUsage = [
                            'mode' => $acc['mode'], 'quota' => (int) $acc['quota'],
                            'notice' => $acc['notice'], 'sub' => (new \App\Services\ProjectCloudPlans($db))->current((int) $licRow['id']),
                        ];
                    }
                } catch (\Exception $e) {
                    $cloudUsage = null;
                }
            }
        }

        $needsZerotierBind = empty($_SESSION['user']['zerotier_id'])
            && ($role ?? ($_SESSION['user']['role'] ?? '')) !== 'admin';
        
        // 获取系统设置（微信联系方式）
        $wechatId = '';
        $wechatName = '';
        try {
            $settings = $db->fetchAll('SELECT `key`, value FROM settings');
            foreach ($settings as $setting) {
                if ($setting['key'] === 'wechat_id') {
                    $wechatId = $setting['value'];
                } elseif ($setting['key'] === 'wechat_name') {
                    $wechatName = $setting['value'];
                }
            }
        } catch (Exception $e) {
            // 忽略设置读取错误
        }
        
        // 最近订单
        $recentOrders = $isAdmin ? [] : ($db->fetchAll(
            'SELECT po.id, po.amount, po.status, po.order_action, po.network_name, po.seat_count, po.member_address, po.created_at,
                    pp.name AS product_name, pp.product_type, pp.duration_days, n.name AS result_network_name
             FROM platform_orders po
             JOIN platform_products pp ON po.product_id = pp.id
             LEFT JOIN networks n ON po.result_network_id = n.id
             WHERE po.user_id = ? ORDER BY po.id DESC LIMIT 4',
            [$userId]
        ) ?: []);

        // 子管理员：邀请链接、下属人数、节点商品上架情况
        $registerLink = '';
        $subCount = 0;
        $subNewWeek = 0;
        $nodeProductRows = [];
        if ($role === 'subadmin') {
            UserHierarchy::ensureSchema($db);
            UserHierarchy::ensureSubadminInviteCode($db, $userId);
            $inviteRow = $db->fetchOne('SELECT invite_code FROM users WHERE id = ?', [$userId]);
            if (!empty($inviteRow['invite_code'])) {
                $registerLink = UserHierarchy::buildRegisterLink($inviteRow['invite_code']);
            }
            $subStats = $db->fetchOne(
                "SELECT COUNT(*) AS c, COALESCE(SUM(created_at >= NOW() - INTERVAL 7 DAY), 0) AS w FROM users WHERE parent_id = ? AND role = 'user'",
                [$userId]
            );
            $subCount = (int) ($subStats['c'] ?? 0);
            $subNewWeek = (int) ($subStats['w'] ?? 0);
            try {
                $nodeProductRows = (new PlatformMallService($db))->listSubadminNetworksWithNodeProducts((int) $userId);
            } catch (Exception $e) {
                $nodeProductRows = [];
            }
        }
        $nodeListed = 0;
        foreach ($nodeProductRows as $row) {
            if (!empty($row['product']) && !empty($row['product']['is_active'])) {
                $nodeListed++;
            }
        }

        // 待处理事项
        $todos = [];
        if ($storagedAclPending > 0) {
            $todos[] = ['href' => '/user/storaged-members', 'level' => 'warn', 'title' => $storagedAclPending . ' 台用户端等待批准', 'text' => '储存端收到新的连接申请'];
        }
        foreach ($networkCards as $card) {
            if ($card['state'] === 'expired') {
                $todos[] = ['href' => '/user/networks', 'level' => 'warn', 'title' => '「' . $card['name'] . '」已过期', 'text' => '成员授权已暂停' . (!empty($card['grace_until']) ? '，宽限到 ' . substr((string) $card['grace_until'], 0, 10) : '')];
            } elseif ($card['state'] === 'soon' && $card['days_left'] !== null) {
                $rp = $card['renew_products'][0] ?? null;
                $todos[] = ['href' => '/user/networks', 'level' => 'warn', 'title' => '「' . $card['name'] . '」' . max(0, (int) $card['days_left']) . ' 天后到期', 'text' => $rp ? ('续费 ¥' . number_format((float) $rp['price'], 2) . ' / ' . (int) $rp['duration_days'] . ' 天') : '到期后成员会被停授权'];
            }
            if ($card['seats_left'] !== null && $card['seats_left'] <= 1 && $card['state'] !== 'expired') {
                $todos[] = ['href' => '/user/networks', 'level' => 'warn', 'title' => '「' . $card['name'] . '」席位快满了', 'text' => '只剩 ' . (int) $card['seats_left'] . ' 个授权席位'];
            }
        }
        foreach ($nodeProductRows as $row) {
            if (empty($row['product']) || empty($row['product']['is_active'])) {
                $todos[] = ['href' => '/user/node-pricing', 'level' => 'off', 'title' => '「' . $row['network']['name'] . '」还没上架节点商品', 'text' => '上架后下属用户才能在商城自助购买'];
            }
        }
        if (!empty($needsZerotierBind)) {
            $todos[] = ['href' => '/user/profile', 'level' => 'off', 'title' => '还没填写自己的节点地址', 'text' => '填好后节点接入和购买会自动带上'];
        }

        // 显示用户仪表盘
        include APP_DIR . '/modules/account/views/user/dashboard.php';
    }

    public function dashboardCloudUsage() {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        $user = $_SESSION['user'] ?? [];
        if (empty($user['id']) || !in_array($user['role'] ?? '', ['subadmin', 'user'], true)) {
            http_response_code(403);
            echo '{}';
            return;
        }
        if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        try {
            require_once DB_DIR . '/Connection.php';
            require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
            $db = Connection::getInstance();
            $license = StoragedLicense::findByUser($db, (int) $user['id']);
            if ($license) {
                $svc = new \App\Services\ProjectCloudService($db);
                $access = $svc->access($license);
                if ($access['mode'] !== 'none') {
                    $used = $svc->usedBytes((int) $license['id']);
                    $quota = (int) $access['quota'];
                    echo json_encode([
                        'used' => $svc::human($used),
                        'quota' => $quota > 0 ? $svc::human($quota) : '',
                        'percent' => $quota > 0 ? min(100, (int) round($used * 100 / $quota)) : 0,
                    ]);
                    return;
                }
            }
            http_response_code(404);
        } catch (\Throwable $e) {
            http_response_code(502);
        }
        echo '{}';
    }
    
    public function networks() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 显示用户网络连接
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以看到所有网络
            $networks = $db->fetchAll('SELECT * FROM networks');
        } else {
            // 子管理员可以看到自己创建的网络和被添加到的网络
            $networks = $db->fetchAll('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.user_id = ? OR nu.user_id = ? 
                                   GROUP BY n.id', [$userId, $userId]);
        }
        
        Schema::ensure($db);
        $csrfToken = Security::generateCsrfToken();
        $networks = $this->buildNetworkCards($db, $networks, $userId, $isAdmin);
        
        include APP_DIR . '/modules/network/views/user/networks.php';
    }
    
    public function authorizeNode($networkId) {
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以访问所有网络
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: /user/networks');
            exit;
        }
        
        // 显示授权节点页面
        include APP_DIR . '/modules/network/views/user/authorize_node.php';
    }
    
    public function authorizeNodePost() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/networks');
            exit;
        }
        
        // 处理授权节点请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $nodeId = Security::sanitize($_POST['node_id'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($nodeId)) {
            $_SESSION['error'] = '请填写网络ID和节点ID';
            header('Location: /user/networks');
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以访问所有网络
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: /user/networks');
            exit;
        }
        
        // 验证节点ID
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            if (!$api->validateNodeId($network['network_id'], $nodeId)) {
                $_SESSION['error'] = '无效的节点ID';
                header('Location: /user/networks');
                exit;
            }
            
            NetworkSeatLimit::assertCanAuthorize($db, $network, $nodeId);
            $api->authorizeMember($network['network_id'], $nodeId);
        } catch (Exception $e) {
            $_SESSION['error'] = '授权失败: ' . $e->getMessage();
            header('Location: /user/networks');
            exit;
        }
        
        // 更新网络信息
        $startTime = date('Y-m-d H:i:s');
        $db->execute('UPDATE networks SET node_id = ?, start_time = ? WHERE id = ?', [$nodeId, $startTime, $networkId]);
        
        Security::log('用户授权节点: ' . $_SESSION['user']['email'] . ', 网络ID: ' . $network['network_id'] . ', 节点ID: ' . $nodeId);
        $_SESSION['success'] = '节点授权成功！';
        header('Location: /user/networks');
        exit;
    }
    
    public function networkDetail($networkId) {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以访问所有网络
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: /user/networks');
            exit;
        }
        
        // 获取网络状态信息和成员列表
        $members = [];
        $apiError = '';
        if ($network['api_key'] && $network['api_url']) {
            
            try {
                $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                
                // 获取网络信息
                $networkInfo = $api->getNetworkInfo($network['network_id']);
                $network['zt_status'] = $networkInfo;
                
                // 获取 ZeroTier 控制器状态
                $controllerStatus = $api->getStatus();
                $network['controller_status'] = $controllerStatus;
                
                // 获取网络成员列表
                $members = $api->getMembers($network['network_id']);
                
                // 从数据库获取成员名称
                $memberNames = [];
                $memberExpiry = [];
                $dbMembers = $db->fetchAll('SELECT member_id, member_name, expiry_at FROM network_members WHERE network_id = ?', [$network['network_id']]);
                foreach ($dbMembers as $dbMember) {
                    $memberNames[$dbMember['member_id']] = $dbMember['member_name'];
                    $memberExpiry[$dbMember['member_id']] = $dbMember['expiry_at'];
                }
                // 品茗激活的客户节点期限只记在 assist_devices（不写 network_members.expiry_at，见 AssistAccessService），这里补上
                try {
                    $assistRows = $db->fetchAll(
                        "SELECT node_id, expires_at FROM assist_devices WHERE network_id = ? AND access_type = 'customer' AND expires_at IS NOT NULL",
                        [$network['network_id']]
                    ) ?: [];
                    foreach ($assistRows as $row) {
                        if (empty($memberExpiry[$row['node_id']])) {
                            $memberExpiry[$row['node_id']] = $row['expires_at'];
                        }
                    }
                } catch (\PDOException $e) {
                    // 没装协助端授权表的环境忽略
                }

                // 合并成员名称和授权到期时间
                foreach ($members as &$member) {
                    if (isset($memberNames[$member['nodeId']])) {
                        $member['name'] = $memberNames[$member['nodeId']];
                    }
                    $member['expiry_at'] = $memberExpiry[$member['nodeId']] ?? null;
                    // 确保 ipAssignments 字段存在
                    if (!isset($member['ipAssignments'])) {
                        $member['ipAssignments'] = [];
                    }
                }
                // 取消引用，避免后续操作影响最后一个元素
                unset($member);
                
                // 过滤掉特定的成员ID（子管理员和服务器）
                $hiddenMemberIds = ['aabbcc0001', 'aabbcc0002', 'aabbcc0003', 'aabbcc0004', '1111111111']; // 1111111111 是服务器，不需要给子管理员看到
                $filteredMembers = [];
                foreach ($members as $member) {
                    if (!in_array($member['nodeId'], $hiddenMemberIds)) {
                        $filteredMembers[] = $member;
                    }
                }
                $members = $filteredMembers;
                usort($members, function ($a, $b) {
                    $aOnline = !empty($a['online']) ? 1 : 0;
                    $bOnline = !empty($b['online']) ? 1 : 0;
                    if ($aOnline !== $bOnline) {
                        return $bOnline - $aOnline;
                    }
                    $aName = $a['name'] ?? '';
                    $bName = $b['name'] ?? '';
                    if ($aName !== $bName) {
                        return strcasecmp($aName, $bName);
                    }
                    return strcmp($a['nodeId'] ?? '', $b['nodeId'] ?? '');
                });
            } catch (Exception $e) {
                // 记录错误但不影响页面显示
                $apiError = $e->getMessage();
                Security::log('获取网络信息失败: ' . $apiError, 'error');
                $network['zt_status'] = null;
            }
        } else {
            $network['zt_status'] = null;
        }

        $renewProducts = [];
        $canRenew = false;
        $csrfToken = Security::generateCsrfToken();
        if (!$isAdmin && (int) $network['user_id'] === (int) $userId) {
            $lifecycle = $network['lifecycle_status'] ?? 'active';
            if (in_array($lifecycle, ['active', 'expired'], true)) {
                if ($lifecycle !== 'expired' || (!empty($network['grace_until']) && strtotime($network['grace_until']) >= time())) {
                    $canRenew = true;
                    $mallService = new PlatformMallService($db);
                    $renewProducts = $mallService->listRenewProductsForNetwork($network['id']);
                }
            }
        }
        
        // 出口转发：本网络可选的出口和各成员的选择
        $exits = [];
        $exitChoices = [];
        try {
            $exitService = new \App\Services\NetworkExitService($db);
            $exits = $exitService->exits($network['network_id']);
            $exitChoices = $exitService->choices($network['network_id']);
            $exitTraffic = $exitService->monthTraffic($network['network_id']);
        } catch (Exception $e) {
            Security::log('读取出口转发失败: ' . $e->getMessage(), 'error');
        }

        // 显示网络详情页面
        include APP_DIR . '/modules/network/views/user/network_detail.php';
    }
    
    public function updateMemberName() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/networks');
            exit;
        }
        
        // 处理修改成员名称请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        $memberName = Security::sanitize($_POST['member_name'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            $_SESSION['error'] = '请填写完整的信息';
            header('Location: /user/networks');
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        // 检查网络是否存在，管理员可以访问所有网络
        if ($isAdmin) {
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: ' . ($isAdmin ? '/admin/networks' : '/user/networks'));
            exit;
        }
        
        // 保存成员名称到数据库
        try {
            // 检查是否已存在
            $existingMember = $db->fetchOne('SELECT * FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
            if ($existingMember) {
                // 更新
                $db->execute('UPDATE network_members SET member_name = ? WHERE network_id = ? AND member_id = ?', [$memberName, $network['network_id'], $memberId]);
            } else {
                // 插入
                $db->execute('INSERT INTO network_members (network_id, member_id, member_name) VALUES (?, ?, ?)', [$network['network_id'], $memberId, $memberName]);
            }

            $_SESSION['success'] = '成员名称修改成功！';

            // 同步写进控制器，其他面板拉成员才有名字；控制器暂时连不上时由每小时对账补写
            require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
            require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
            $credentials = \App\Helpers\NetworkLifecycle::resolveApiCredentials($db, $network);
            if ($credentials && $memberName !== '') {
                try {
                    $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                    // 先确认成员在控制器上，POST 不存在的成员会凭空建出一条
                    $api->getMemberFresh($network['network_id'], $memberId);
                    $api->setMemberName($network['network_id'], $memberId, $memberName);
                } catch (Exception $e) {
                    Security::log('成员名称写入控制器失败: ' . $e->getMessage(), 'error');
                }
            }
        } catch (Exception $e) {
            $_SESSION['error'] = '修改失败: ' . $e->getMessage();
            Security::log('修改成员名称失败: ' . $e->getMessage(), 'error');
        }
        
        // 根据用户类型重定向到正确的页面
        header('Location: ' . ($isAdmin ? '/admin/network-detail/' : '/user/network-detail/') . $networkId);
        exit;
    }
    
    public function toggleActiveBridge() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }
        
        // 处理切换活跃桥接状态请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        $activeBridge = Security::sanitize($_POST['active_bridge'] ?? '0') === '1';
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            echo json_encode(['success' => false, 'message' => '请填写完整的信息']);
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        // 检查网络是否存在，管理员可以访问所有网络
        if ($isAdmin) {
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            echo json_encode(['success' => false, 'message' => '网络不存在或无权限']);
            exit;
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 调用API切换活跃桥接状态
        try {
            
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            $api->toggleActiveBridge($network['network_id'], $memberId, $activeBridge);
            
            echo json_encode(['success' => true, 'message' => '操作成功']);
        } catch (Exception $e) {
            Security::log('切换活跃桥接状态失败: ' . $e->getMessage(), 'error');
            echo json_encode(['success' => false, 'message' => '操作失败: ' . $e->getMessage()]);
        }
        
        exit;
    }
    
    public function toggleAuthorization() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }
        
        // 处理切换授权状态请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        $authorized = Security::sanitize($_POST['authorized'] ?? '0') === '1';
        $days = Security::sanitize($_POST['days'] ?? '0');
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            echo json_encode(['success' => false, 'message' => '请填写完整的信息']);
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        // 检查网络是否存在，管理员可以访问所有网络
        if ($isAdmin) {
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            echo json_encode(['success' => false, 'message' => '网络不存在或无权限']);
            exit;
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 计算授权时间和到期时间
        $authorizedAt = null;
        $expiryAt = null;
        if ($authorized) {
            $authorizedAt = date('Y-m-d H:i:s');
            if ($days > 0) {
                $expiryAt = date('Y-m-d H:i:s', strtotime('+' . $days . ' days'));
            }
        }
        
        // 调用API切换授权状态
        try {
            if ($authorized) {
                NetworkSeatLimit::assertCanAuthorize($db, $network, $memberId);
            }
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            $api->authorizeMember($network['network_id'], $memberId, $authorized, $expiryAt);
            
            // 清除缓存，确保下次获取成员信息时从API重新获取
            $cache = new \App\Helpers\Cache();
            $cacheKey = $network['api_url'] . '/controller/network/' . $network['network_id'] . '/member';
            $cache->delete($cacheKey);
            
            // 更新数据库
            $existingMember = $db->fetchOne('SELECT * FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
            if ($existingMember) {
                // 更新
                $db->execute('UPDATE network_members SET authorized_at = ?, expiry_at = ?, authorization_status = ? WHERE network_id = ? AND member_id = ?', [$authorizedAt, $expiryAt, $authorized ? 1 : 0, $network['network_id'], $memberId]);
                $memberName = $existingMember['member_name'];
            } else {
                // 插入
                $db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, expiry_at, authorization_status) VALUES (?, ?, ?, ?, ?, ?)', [$network['network_id'], $memberId, '', $authorizedAt, $expiryAt, $authorized ? 1 : 0]);
                $memberName = '';
            }
            
            // 发送授权状态变更通知
            require_once APP_DIR . '/common/services/NotificationService.php';
            $status = $authorized ? '已授权' : '未授权';
            NotificationService::sendMemberStatusNotification($networkId, $memberId, $memberName, 'authorization', $status);
            
            echo json_encode(['success' => true, 'message' => '操作成功']);
        } catch (Exception $e) {
            Security::log('切换授权状态失败: ' . $e->getMessage(), 'error');
            echo json_encode(['success' => false, 'message' => '操作失败: ' . $e->getMessage()]);
        }
        
        exit;
    }
    
    public function getAuthorizationInfo() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }
        
        // 处理获取授权时间信息请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            echo json_encode(['success' => false, 'message' => '请填写完整的信息']);
            exit;
        }
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        // 检查网络是否存在，管理员可以访问所有网络
        if ($isAdmin) {
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            echo json_encode(['success' => false, 'message' => '网络不存在或无权限']);
            exit;
        }
        
        // 获取授权时间信息
        try {
            $member = $db->fetchOne('SELECT authorized_at, expiry_at FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);

            // 品茗激活的客户节点期限只记在 assist_devices，不写 network_members.expiry_at
            $assist = $db->fetchOne(
                "SELECT d.expires_at, (SELECT MIN(c.used_at) FROM assist_activation_codes c WHERE c.device_id = d.id) AS activated_at
                 FROM assist_devices d WHERE d.network_id = ? AND d.node_id = ? AND d.access_type = 'customer' AND d.expires_at IS NOT NULL",
                [$network['network_id'], strtolower($memberId)]
            );
            if ($assist) {
                echo json_encode([
                    'success' => true,
                    'authorized_at' => ($member['authorized_at'] ?? null) ?: $assist['activated_at'],
                    'expiry_at' => $assist['expires_at']
                ]);
            } elseif ($member) {
                echo json_encode([
                    'success' => true,
                    'authorized_at' => $member['authorized_at'],
                    'expiry_at' => $member['expiry_at']
                ]);
            } else {
                echo json_encode([
                    'success' => true,
                    'authorized_at' => null,
                    'expiry_at' => null
                ]);
            }
        } catch (Exception $e) {
            Security::log('获取授权时间信息失败: ' . $e->getMessage(), 'error');
            echo json_encode(['success' => false, 'message' => '操作失败: ' . $e->getMessage()]);
        }
        
        exit;
    }
    
    public function editNetwork($networkId) {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();
        
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以访问所有网络
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: /user/networks');
            exit;
        }
        
        // 显示编辑网络页面
        include APP_DIR . '/modules/network/views/user/edit_network.php';
    }
    
    public function editNetworkPost() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 网络所有者或管理员可编辑
        
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/networks');
            exit;
        }
        
        // 处理编辑网络请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $name = Security::sanitize($_POST['name'] ?? '');
        $moonId = Security::sanitize($_POST['moon_id'] ?? '');
        $apiKey = $_POST['api_key'] ?? '';
        $apiUrl = $_POST['api_url'] ?? '';
        
        // 验证输入
        if (empty($networkId) || empty($name)) {
            $_SESSION['error'] = '请填写网络名称';
            header('Location: /user/edit-network/' . $networkId);
            exit;
        }
        
        // 更新网络
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        
        if ($isAdmin) {
            // 管理员可以访问所有网络
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            // 子管理员可以访问自己创建的网络和被添加到的网络
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: /user/networks');
            exit;
        }
        
        // 更新网络信息
        try {
            require_once APP_DIR . '/modules/network/helpers/NetworkCredentialUpdate.php';
            $credentials = \App\Helpers\NetworkCredentialUpdate::prepare($db, $network, $apiUrl, $apiKey, $network['server_id'] ?? 0);
            $apiUrl = $credentials['api_url'];
            $apiKey = $credentials['api_key'];
            $result = $db->execute('UPDATE networks SET name = ?, moon_id = ?, api_key = ?, api_url = ? WHERE id = ?', [$name, $moonId, $apiKey, $apiUrl, $networkId]);
            
            Security::log('用户编辑网络: ' . ($_SESSION['user']['email'] ?? '未知') . ', 网络ID: ' . $networkId . ', 网络名称: ' . $name . ', 更新结果: ' . $result);

            // 名称同步写进控制器；连不上时由每小时对账补写
            require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
            require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
            $credentials = \App\Helpers\NetworkLifecycle::resolveApiCredentials($db, array_merge($network, ['api_url' => $apiUrl, 'api_key' => $apiKey]));
            if ($credentials) {
                try {
                    (new ZeroTierApi($credentials['api_url'], $credentials['api_key']))->setNetworkName($network['network_id'], $name);
                } catch (Exception $e) {
                    Security::log('网络名称写入控制器失败: ' . $e->getMessage(), 'error');
                }
            }
            $_SESSION['success'] = '网络编辑成功！';
            header('Location: ' . ($isAdmin ? '/admin/network-detail/' : '/user/network-detail/') . $networkId);
            exit;
        } catch (Exception $e) {
            Security::log('编辑网络失败: ' . $e->getMessage(), 'error');
            $_SESSION['error'] = '编辑网络失败: ' . $e->getMessage();
            header('Location: ' . ($isAdmin ? '/admin/edit-network/' : '/user/edit-network/') . $networkId);
            exit;
        }
    }

    /**
     * 网络卡片数据：已授权席位、在线数、剩余天数、状态、续费商品。仪表盘和网络列表共用。
     */
    private function buildNetworkCards($db, array $networks, $userId, $isAdmin) {
        $mallService = new PlatformMallService($db);
        $cards = [];
        foreach ($networks as $network) {
            $nwid = (string) $network['network_id'];
            $hidden = array_flip($this->hiddenMemberIdsForNetwork($nwid));
            $seatsUsed = 0;
            $online = 0;
            $suspended = 0;
            $controllerOk = false;
            if (!empty($network['api_key']) && !empty($network['api_url'])) {
                try {
                    $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                    foreach ((array) $api->getMembers($nwid) as $member) {
                        $id = strtolower((string) ($member['nodeId'] ?? ''));
                        if ($id === '' || isset($hidden[$id]) || ZeroTierApi::isControllerNode($id, $nwid)) {
                            continue;
                        }
                        if (!empty($member['authorized'])) {
                            $seatsUsed++;
                        }
                        if (!empty($member['online'])) {
                            $online++;
                        }
                    }
                    $controllerOk = true;
                } catch (Exception $e) {
                    Security::log('读取网络成员失败: ' . $e->getMessage(), 'error');
                }
            }
            $lifecycle = $network['lifecycle_status'] ?? 'active';
            if ($lifecycle === 'expired') {
                $suspended = (int) ($db->fetchOne(
                    'SELECT COUNT(*) AS c FROM network_members WHERE network_id = ? AND expiry_suspended = 1',
                    [$nwid]
                )['c'] ?? 0);
            }
            $daysLeft = null;
            if (!empty($network['expiry_date'])) {
                $daysLeft = (int) ceil((strtotime($network['expiry_date']) - time()) / 86400);
            }
            if ($lifecycle === 'deleted') {
                $state = 'deleted';
            } elseif ($lifecycle === 'expired') {
                $state = 'expired';
            } elseif ($daysLeft !== null && $daysLeft <= 30) {
                $state = 'soon';
            } else {
                $state = 'active';
            }
            $limit = NetworkSeatLimit::limitOf($network);
            $renew = [];
            if (!$isAdmin && (int) $network['user_id'] === (int) $userId && in_array($lifecycle, ['active', 'expired'], true)) {
                if ($lifecycle !== 'expired' || (!empty($network['grace_until']) && strtotime($network['grace_until']) >= time())) {
                    $renew = $mallService->listRenewProductsForNetwork($network['id']);
                }
            }
            $network['seats_used'] = $seatsUsed;
            $network['seat_limit_n'] = $limit;
            $network['seat_pct'] = $limit ? min(100, (int) round($seatsUsed * 100 / $limit)) : min(100, $seatsUsed * 4);
            $network['seats_left'] = $limit ? max(0, $limit - $seatsUsed) : null;
            $network['online_count'] = $online;
            $network['suspended_count'] = $suspended;
            $network['controller_ok'] = $controllerOk;
            $network['days_left'] = $daysLeft;
            $network['state'] = $state;
            $network['renew_products'] = $renew;
            $cards[] = $network;
        }
        return $cards;
    }

    private function hiddenMemberIdsForNetwork($networkId) {
        if ($networkId === '1111111111000001') {
            return ['aabbcc0001', 'aabbcc0002', 'aabbcc0003', 'aabbcc0004', '1111111111'];
        }
        return [];
    }
    
    public function orders() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        
        $userId = $_SESSION['user']['id'];
        
        $user = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
        $userBalance = $user ? $user['balance'] : 0;
        
        $orders = $db->fetchAll(
            'SELECT po.*, pp.name AS product_name, pp.product_type, pp.duration_days,
                    n.name AS network_name, n.network_id AS zt_network_id
             FROM platform_orders po
             JOIN platform_products pp ON po.product_id = pp.id
             LEFT JOIN networks n ON po.result_network_id = n.id
             WHERE po.user_id = ?
             ORDER BY po.created_at DESC',
            [$userId]
        );
        
        $transactions = $db->fetchAll('SELECT * FROM transactions WHERE user_id = ? ORDER BY created_at DESC', [$userId]);
        
        include APP_DIR . '/modules/mall/views/user/orders.php';
    }
    
    public function orderDetail($orderId) {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        
        $userId = $_SESSION['user']['id'];
        
        $order = $db->fetchOne(
            'SELECT po.*, pp.name AS product_name, pp.product_type, pp.duration_days,
                    n.name AS network_name, n.network_id AS zt_network_id
             FROM platform_orders po
             JOIN platform_products pp ON po.product_id = pp.id
             LEFT JOIN networks n ON po.result_network_id = n.id
             WHERE po.id = ? AND po.user_id = ?',
            [$orderId, $userId]
        );
        
        if (!$order) {
            $_SESSION['error'] = '订单不存在';
            header('Location: /user/orders');
            exit;
        }
        
        include APP_DIR . '/modules/mall/views/user/order_detail.php';
    }
    
    public function team() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        if (!isset($_SESSION['user']['role']) || $_SESSION['user']['role'] !== 'subadmin') {
            $_SESSION['error'] = '权限不足';
            header('Location: /user/dashboard');
            exit;
        }
        
        $csrfToken = Security::generateCsrfToken();
        
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        UserHierarchy::ensureSchema($db);
        UserHierarchy::ensureSubadminInviteCode($db, $userId);

        $subadmin = $db->fetchOne('SELECT invite_code, balance FROM users WHERE id = ?', [$userId]);
        if ($subadmin) {
            $_SESSION['user']['balance'] = $subadmin['balance'];
        }
        $registerLink = !empty($subadmin['invite_code'])
            ? UserHierarchy::buildRegisterLink($subadmin['invite_code'])
            : '';
        Schema::ensure($db);
        $subordinates = $db->fetchAll(
            "SELECT u.id, u.username, u.email, u.balance, u.created_at,
                    (SELECT COUNT(*) FROM platform_orders po JOIN platform_products pp ON pp.id = po.product_id
                      WHERE po.user_id = u.id AND po.status = 'completed' AND pp.product_type = 'node') AS node_count
             FROM users u WHERE u.parent_id = ? AND u.role = ? ORDER BY u.created_at DESC",
            [$userId, 'user']
        );
        
        include APP_DIR . '/modules/account/views/user/team.php';
    }

    public function nodePricing() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }

        if (($_SESSION['user']['role'] ?? '') !== 'subadmin') {
            $_SESSION['error'] = '仅子管理员可配置节点价格';
            header('Location: /user/dashboard');
            exit;
        }

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);

        $service = new PlatformMallService($db);
        $networkRows = $service->listSubadminNetworksWithNodeProducts((int) $_SESSION['user']['id']);
        foreach ($networkRows as &$row) {
            $row['sold'] = 0;
            if (!empty($row['product'])) {
                $row['sold'] = (int) ($db->fetchOne(
                    "SELECT COUNT(*) AS c FROM platform_orders WHERE product_id = ? AND status = 'completed'",
                    [(int) $row['product']['id']]
                )['c'] ?? 0);
            }
            $limit = NetworkSeatLimit::limitOf($row['network']);
            $row['seat_limit'] = $limit;
            $row['seats_left'] = $limit === null ? null : max(0, $limit - count(NetworkSeatLimit::authorizedMemberIds($db, $row['network'])));
        }
        unset($row);
        $csrfToken = Security::generateCsrfToken();

        include APP_DIR . '/modules/mall/views/user/node_pricing.php';
    }

    public function nodePricingPost() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }

        if (($_SESSION['user']['role'] ?? '') !== 'subadmin') {
            $_SESSION['error'] = '权限不足';
            header('Location: /user/dashboard');
            exit;
        }

        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/node-pricing');
            exit;
        }

        $networkDbId = (int) Security::sanitize($_POST['network_id'] ?? '0');
        $price = (float) Security::sanitize($_POST['price'] ?? '0');
        $durationDays = (int) Security::sanitize($_POST['duration_days'] ?? '0');
        $name = Security::sanitize($_POST['name'] ?? '');
        $isActive = isset($_POST['is_active']);

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();

        try {
            $service = new PlatformMallService($db);
            $service->saveSubadminNodeProduct((int) $_SESSION['user']['id'], $networkDbId, [
                'price' => $price,
                'duration_days' => $durationDays,
                'name' => $name,
                'is_active' => $isActive,
            ]);
            $_SESSION['success'] = $isActive ? '节点商品已上架，下属用户可在平台商城购买' : '节点定价已保存（未上架）';
        } catch (Exception $e) {
            $_SESSION['error'] = $e->getMessage();
        }

        header('Location: /user/node-pricing');
        exit;
    }
    
    public function profile() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();

        $parentSubadmin = null;
        $desktopSessions = [];
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
        require_once APP_DIR . '/common/helpers/DesktopToken.php';
        $db = Connection::getInstance();
        if (($_SESSION['user']['role'] ?? '') === 'user') {
            $parentSubadmin = \App\Helpers\UserHierarchy::getParentSubadmin($db, (int) $_SESSION['user']['id']);
        }
        $desktopSessions = \App\Helpers\DesktopToken::listActiveForUser($db, (int) $_SESSION['user']['id']);
        
        // 显示个人信息管理页面
        include APP_DIR . '/modules/account/views/user/profile.php';
    }
    
    public function profilePost() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/profile');
            exit;
        }
        
        // 处理个人信息更新
        $username = Security::sanitize($_POST['username'] ?? '');
        $zerotierId = Security::sanitize($_POST['zerotier_id'] ?? '');
        
        // 验证输入
        if (empty($username)) {
            $_SESSION['error'] = '用户名不能为空';
            header('Location: /user/profile');
            exit;
        }
        
        // 更新用户信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        
        try {
            $this->assertZerotierBindable($db, $userId, $zerotierId);
            $db->execute('UPDATE users SET username = ?, zerotier_id = ? WHERE id = ?', [$username, $zerotierId, $userId]);
            $this->syncZerotierBind($db, $userId, $zerotierId);
            
            // 更新会话中的用户信息
            $_SESSION['user']['username'] = $username;
            if (!empty($zerotierId)) {
                $_SESSION['user']['zerotier_id'] = $zerotierId;
            }
            
            $_SESSION['success'] = '个人信息更新成功！';
            header('Location: /user/profile');
            exit;
        } catch (Exception $e) {
            Security::log('更新个人信息失败: ' . $e->getMessage(), 'error');
            $_SESSION['error'] = '更新个人信息失败: ' . $e->getMessage();
            header('Location: /user/profile');
            exit;
        }
    }

    /**
     * 吊销一条桌面登录令牌。
     */
    public function revokeDesktopToken() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/profile');
            exit;
        }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/common/helpers/DesktopToken.php';
        $db = Connection::getInstance();
        $tokenId = (int) ($_POST['token_id'] ?? 0);
        if (\App\Helpers\DesktopToken::revokeForUser($db, (int) $_SESSION['user']['id'], $tokenId)) {
            Security::log('用户吊销桌面登录: ' . $_SESSION['user']['email'] . ' token=' . $tokenId);
            $_SESSION['success'] = '已注销该桌面登录';
        } else {
            $_SESSION['error'] = '未找到该登录记录';
        }
        header('Location: /user/profile');
        exit;
    }
    
    public function rechargeUser() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 检查用户权限，只有子管理员可以访问
        if (!isset($_SESSION['user']['role']) || $_SESSION['user']['role'] !== 'subadmin') {
            $_SESSION['error'] = '权限不足';
            header('Location: /user/dashboard');
            exit;
        }
        
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/team');
            exit;
        }
        
        $subadminId = (int) $_SESSION['user']['id'];
        $targetUserId = (int) Security::sanitize($_POST['user_id'] ?? '0');
        $amount = (float) Security::sanitize($_POST['amount'] ?? '0');
        
        if ($targetUserId <= 0 || $amount <= 0) {
            $_SESSION['error'] = '请选择下属用户并填写有效充值金额';
            header('Location: /user/team');
            exit;
        }
        
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        UserHierarchy::ensureSchema($db);
        
        if (!UserHierarchy::isSubordinateUser($db, $subadminId, $targetUserId)) {
            $_SESSION['error'] = '只能为您邀请注册的下属用户充值';
            header('Location: /user/team');
            exit;
        }
        
        $subadmin = $db->fetchOne('SELECT id, username, balance FROM users WHERE id = ?', [$subadminId]);
        $targetUser = $db->fetchOne('SELECT id, username, email FROM users WHERE id = ?', [$targetUserId]);
        
        if (!$subadmin || !$targetUser) {
            $_SESSION['error'] = '用户不存在';
            header('Location: /user/team');
            exit;
        }
        
        if ((float) $subadmin['balance'] < $amount) {
            $_SESSION['error'] = '您的余额不足，请先联系最高管理员充值';
            header('Location: /user/team');
            exit;
        }
        
        try {
            $db->beginTransaction();
            
            $db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$amount, $subadminId]);
            $db->execute('UPDATE users SET balance = balance + ? WHERE id = ?', [$amount, $targetUserId]);
            
            $db->execute(
                'INSERT INTO transactions (user_id, operator_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, ?, NOW())',
                [$subadminId, $subadminId, 'consume', $amount, '为下属用户「' . $targetUser['username'] . '」充值']
            );
            $db->execute(
                'INSERT INTO transactions (user_id, operator_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, ?, NOW())',
                [$targetUserId, $subadminId, 'recharge', $amount, '子管理员「' . $subadmin['username'] . '」充值']
            );
            
            $db->execute(
                'INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [$targetUserId, 'recharge', '子管理员已为您充值 ¥' . number_format($amount, 2)]
            );
            
            $db->commit();
            $_SESSION['success'] = '充值成功，已从您的余额扣除 ¥' . number_format($amount, 2);
        } catch (Exception $e) {
            $db->rollBack();
            $_SESSION['error'] = '充值失败: ' . $e->getMessage();
        }
        
        header('Location: /user/team');
        exit;
    }
    
    public function nodeManagement() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();
        
        // 获取用户已购买的网络（去重）
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        // 获取用户已购买的网络，同一个网络只显示一个
        Schema::ensure($db);
        $allNetworks = $db->fetchAll(
            'SELECT DISTINCT n.* FROM networks n
             JOIN platform_orders po ON po.result_network_id = n.id
             JOIN platform_products pp ON po.product_id = pp.id
             WHERE po.user_id = ? AND po.status = ? AND pp.product_type = ?',
            [$userId, 'completed', 'node']
        );
        
        // 获取用户已加入的网络成员信息，用于过滤
        $joinedNetworkIds = [];
        
        if (isset($_SESSION['user']['zerotier_id'])) {
            $memberId = $_SESSION['user']['zerotier_id'];
            $dbMembers = $db->fetchAll('SELECT network_id FROM network_members WHERE member_id = ?', [$memberId]);
            foreach ($dbMembers as $joinedMember) {
                // 从network_members表中获取的network_id是ZeroTier网络ID，需要转换为本地网络ID
                $localNetwork = $db->fetchOne('SELECT id FROM networks WHERE network_id = ?', [$joinedMember['network_id']]);
                if ($localNetwork) {
                    $joinedNetworkIds[] = $localNetwork['id'];
                }
            }
        }
        
        // 过滤掉已加入的网络，用于选择列表
        $networks = $allNetworks;
        if (!empty($joinedNetworkIds)) {
            $filteredNetworks = [];
            foreach ($allNetworks as $network) {
                if (!in_array($network['id'], $joinedNetworkIds)) {
                    $filteredNetworks[] = $network;
                }
            }
            $networks = $filteredNetworks;
        }
        
        // 获取用户已加入的网络成员信息，使用所有网络
        $joinedMembers = [];
        
        // 1. 处理普通网络购买的节点
        foreach ($allNetworks as $network) {
            if ($network['api_key'] && $network['api_url'] && isset($_SESSION['user']['zerotier_id'])) {
                try {
                    
                    $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                    
                    $member = $api->getMemberWithOnlineStatus($network['network_id'], (string) $_SESSION['user']['zerotier_id']);
                    if ($member === null) {
                        continue;
                    }

                    // 计算在线状态
                    $peerStatus = 'OFFLINE';
                    $peerAddress = '';
                    $latency = '';
                    
                    if (isset($member['online']) && $member['online']) {
                        $peerStatus = 'ONLINE';
                        // 尝试获取peer信息
                        if (isset($member['peer'])) {
                            $peer = $member['peer'];
                            // 从paths中获取IP地址和端口
                            if (isset($peer['paths']) && is_array($peer['paths'])) {
                                // 优先选择preferred为true的路径
                                $preferredPath = null;
                                foreach ($peer['paths'] as $path) {
                                    if (isset($path['preferred']) && $path['preferred']) {
                                        $preferredPath = $path;
                                        break;
                                    }
                                }
                                // 如果没有preferred路径，使用第一个路径
                                if (!$preferredPath && count($peer['paths']) > 0) {
                                    $preferredPath = $peer['paths'][0];
                                }
                                // 从路径中获取地址
                                if ($preferredPath && isset($preferredPath['address'])) {
                                    $peerAddress = $preferredPath['address'];
                                }
                            }
                            if (isset($peer['latency'])) {
                                $latency = $peer['latency'] . ' ms';
                            }
                        }
                    }
                    
                    // 计算剩余时间
                    $remainingDays = 0;
                    // 优先从数据库获取过期时间，这样与网络详情页面保持一致
                    $dbMember = $db->fetchOne('SELECT expiry_at FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $member['nodeId']]);
                    if ($dbMember && !empty($dbMember['expiry_at'])) {
                        $expiryDate = new DateTime($dbMember['expiry_at']);
                        $currentDate = new DateTime();
                        $diffTime = $expiryDate->getTimestamp() - $currentDate->getTimestamp();
                        if ($diffTime > 0) {
                            $remainingDays = ceil($diffTime / (24 * 60 * 60));
                        } else {
                            $remainingDays = 0;
                        }
                    } else if (isset($member['expires'])) {
                        // 如果数据库中没有记录，再使用API返回的过期时间
                        $expiryDate = new DateTime($member['expires']);
                        $currentDate = new DateTime();
                        $diffTime = $expiryDate->getTimestamp() - $currentDate->getTimestamp();
                        if ($diffTime > 0) {
                            $remainingDays = ceil($diffTime / (24 * 60 * 60));
                        } else {
                            $remainingDays = 0;
                        }
                    }
                    
                    $joinedMembers[] = [
                        'network_name' => $network['name'],
                        'network_id' => $network['network_id'],
                        'network_id_db' => $network['id'], // 存储数据库中的网络ID
                        'member_id' => $member['nodeId'],
                        'authorized' => isset($member['authorized']) && $member['authorized'],
                        'active_bridge' => isset($member['activeBridge']) && $member['activeBridge'],
                        'ip_assignment' => isset($member['ipAssignments']) && !empty($member['ipAssignments']) ? $member['ipAssignments'][0] : '',
                        'peer_status' => $peerStatus,
                        'peer_address' => $peerAddress,
                        'latency' => $latency,
                        'remaining_days' => $remainingDays
                    ];
                } catch (Exception $e) {
                    // 记录错误但不影响页面显示
                    Security::log('获取网络成员失败: ' . $e->getMessage(), 'error');
                }
            }
        }
        
        include APP_DIR . '/modules/mall/views/user/node_management.php';
    }
    
    public function removeNode() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        require_once APP_DIR . '/common/helpers/Security.php';
        require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
        require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();

        $userId = $_SESSION['user']['id'];
        $isAdmin = isset($_SESSION['user']['role']) && $_SESSION['user']['role'] === 'admin';
        $fromNetworkDetail = (($_POST['from'] ?? '') === 'network-detail');
        $networkId = Security::sanitize($_POST['network_id'] ?? '');

        $detailBase = $isAdmin ? '/admin/network-detail/' : '/user/network-detail/';
        $listUrl = $isAdmin ? '/admin/networks' : '/user/networks';
        $fallbackUrl = $isAdmin ? $listUrl : '/user/node-management';
        $redirectUrl = $fromNetworkDetail && $networkId !== ''
            ? $detailBase . (int) $networkId
            : $fallbackUrl;
        
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: ' . $redirectUrl);
            exit;
        }
        
        // 处理删除节点请求
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            $_SESSION['error'] = '缺少必要参数';
            header('Location: ' . $redirectUrl);
            exit;
        }
        
        // 与 networkDetail 一致的网络权限判断
        if ($isAdmin) {
            $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        } else {
            $network = $db->fetchOne('SELECT n.* FROM networks n 
                                   LEFT JOIN network_users nu ON n.id = nu.network_id 
                                   WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) 
                                   GROUP BY n.id', [$networkId, $userId, $userId]);
        }
        
        if (!$network) {
            $_SESSION['error'] = '网络不存在或无权限';
            header('Location: ' . ($fromNetworkDetail ? $listUrl : $fallbackUrl));
            exit;
        }
        
        $redirectUrl = $fromNetworkDetail
            ? $detailBase . (int) $network['id']
            : $fallbackUrl;
        
        // 禁止删除控制器等隐藏成员
        $hiddenMemberIds = ['aabbcc0001', 'aabbcc0002', 'aabbcc0003', 'aabbcc0004', '1111111111'];
        if (in_array($memberId, $hiddenMemberIds, true)) {
            $_SESSION['error'] = '该成员不可删除';
            header('Location: ' . $redirectUrl);
            exit;
        }

        $credentials = \App\Helpers\NetworkLifecycle::resolveApiCredentials($db, $network);
        if (!$credentials) {
            $_SESSION['error'] = '网络 API 未配置，无法删除成员';
            header('Location: ' . $redirectUrl);
            exit;
        }
        
        // 开始事务
        $db->beginTransaction();
        
        try {
            // 1. 调用 API 删除成员
            $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
            $api->removeMember($network['network_id'], $memberId, $fromNetworkDetail);
            
            // 2. 节点管理入口仍扣除 10 天；网络详情踢成员不扣天
            if (!$fromNetworkDetail && !empty($network['expiry_date'])) {
                $expiryDate = new DateTime($network['expiry_date']);
                $expiryDate->modify('-10 days');
                $newExpiryDate = $expiryDate->format('Y-m-d H:i:s');
                $db->execute('UPDATE networks SET expiry_date = ? WHERE id = ?', [$newExpiryDate, $networkId]);
            }
            
            // 3. 删除本地数据库中的成员记录
            $db->execute('DELETE FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
            
            $db->commit();
            
            if ($fromNetworkDetail) {
                Security::log(($isAdmin ? '管理员' : '用户') . '网络详情删除成员: 网络 ' . $network['name'] . ' 节点 ' . $memberId);
                $_SESSION['success'] = '成员删除成功！';
            } else {
                Security::log('删除网络 ' . $network['name'] . ' 节点 ' . $memberId . '，扣除10天时间');
                $_SESSION['success'] = '节点删除成功，已扣除10天时间！';
            }
        } catch (Exception $e) {
            $db->rollBack();
            
            Security::log('删除节点失败: ' . $e->getMessage(), 'error');
            $_SESSION['error'] = '删除节点失败: ' . $e->getMessage();
        }
        
        header('Location: ' . $redirectUrl);
        exit;
    }
    
    public function nodeManagementPost() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 验证CSRF令牌
        require_once APP_DIR . '/common/helpers/Security.php';
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/node-management');
            exit;
        }
        
        // 处理加入网络请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            $_SESSION['error'] = '请选择网络并输入用户ID';
            header('Location: /user/node-management');
            exit;
        }
        
        // 连接数据库
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        
        // 验证网络是否存在且用户有购买记录
        $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        if (!$network) {
            $_SESSION['error'] = '网络不存在';
            header('Location: /user/node-management');
            exit;
        }
        
        // 验证用户是否对该网络有购买记录（平台商城节点订单）
        Schema::ensure($db);
        $order = $db->fetchOne(
            'SELECT po.* FROM platform_orders po
             JOIN platform_products pp ON po.product_id = pp.id
             WHERE po.user_id = ? AND po.status = ? AND pp.product_type = ?
               AND po.result_network_id = ?',
            [$userId, 'completed', 'node', $networkId]
        );
        if (!$order) {
            $_SESSION['error'] = '无权限操作此网络，请先在平台商城购买节点授权';
            header('Location: /user/node-management');
            exit;
        }
        
        // 验证网络是否有API信息
        if (!$network['api_key'] || !$network['api_url']) {
            $_SESSION['error'] = '网络API信息未设置';
            header('Location: /user/node-management');
            exit;
        }
        
        // 授权用户加入网络
        try {
            
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            NetworkSeatLimit::assertCanAuthorize($db, $network, $memberId);
            
            // 授权成员，传递过期时间
            $expiryAt = $network['expiry_date'];
            $result = $api->authorizeMember($network['network_id'], $memberId, true, $expiryAt);
            
            // 更新网络成员信息
            $authorizedAt = date('Y-m-d H:i:s');
            $expiryAt = $network['expiry_date'];
            
            // 检查是否已存在网络成员记录
            $existingMember = $db->fetchOne('SELECT * FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
            
            if ($existingMember) {
                // 更新现有记录
                $db->execute('UPDATE network_members SET authorized_at = ?, expiry_at = ?, authorization_status = 1 WHERE network_id = ? AND member_id = ?', 
                    [$authorizedAt, $expiryAt, $network['network_id'], $memberId]);
            } else {
                // 创建新记录
                $db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, expiry_at, authorization_status) VALUES (?, ?, ?, ?, ?, ?)', 
                    [$network['network_id'], $memberId, $_SESSION['user']['username'], $authorizedAt, $expiryAt, 1]);
            }
            
            Security::log('用户加入网络: ' . $_SESSION['user']['email'] . ', 网络: ' . $network['name'] . ', 成员ID: ' . $memberId);
            $_SESSION['success'] = '加入网络成功！';
            header('Location: /user/node-management');
            exit;
        } catch (Exception $e) {
            Security::log('加入网络失败: ' . $e->getMessage(), 'error');
            $_SESSION['error'] = '加入网络失败: ' . $e->getMessage();
            header('Location: /user/node-management');
            exit;
        }
    }
    
    public function zerotier() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 检查是否需要填写ZeroTier ID
        if (!isset($_SESSION['needs_zerotier_id'])) {
            header('Location: /user/dashboard');
            exit;
        }
        
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();
        
        // 显示填写ZeroTier ID的页面
        include APP_DIR . '/modules/account/views/user/zerotier.php';
    }
    
    public function zerotierPost() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
        
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/zerotier');
            exit;
        }
        
        // 处理填写ZeroTier ID的请求
        $zerotierId = Security::sanitize($_POST['zerotier_id'] ?? '');
        
        // 验证输入
        if (empty($zerotierId)) {
            $_SESSION['error'] = '请输入ZeroTier ID';
            header('Location: /user/zerotier');
            exit;
        }
        
        // 保存ZeroTier ID
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $userId = $_SESSION['user']['id'];
        try {
            $this->assertZerotierBindable($db, $userId, $zerotierId);
            $db->execute('UPDATE users SET zerotier_id = ? WHERE id = ?', [$zerotierId, $userId]);
            $this->syncZerotierBind($db, $userId, $zerotierId);
        } catch (Exception $e) {
            $_SESSION['error'] = $e->getMessage();
            header('Location: /user/zerotier');
            exit;
        }
        
        // 更新会话中的用户信息
        $_SESSION['user']['zerotier_id'] = $zerotierId;
        unset($_SESSION['needs_zerotier_id']);
        
        Security::log('用户更新ZeroTier ID: ' . $_SESSION['user']['email'] . ', ZeroTier ID: ' . $zerotierId);
        $_SESSION['success'] = 'ZeroTier ID保存成功！';
        header('Location: /user/dashboard');
        exit;
    }
    
    public function authorizeMobile() {
        // 只有网站管理员、网络创建者或被加入该网络的用户能打开
        $networkId = $_GET['network_id'] ?? $_POST['network_id'] ?? '';
        if ($networkId !== '') {
            require_once DB_DIR . '/Connection.php';
            $db = Connection::getInstance();
            $field = preg_match('/^[0-9a-f]{16}$/i', (string) $networkId) ? 'network_id' : 'id';
            $network = $db->fetchOne('SELECT * FROM networks WHERE ' . $field . ' = ?', [$networkId]);
            if (!$network || !$this->canManageMobileNetwork($db, $network)) {
                http_response_code(403);
                $denied = true;
            }
        }
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/network/views/user/authorize_mobile.php';
    }

    private function canManageMobileNetwork($db, array $network) {
        $user = $_SESSION['user'] ?? null;
        if (!$user) {
            return false;
        }
        if (($user['role'] ?? '') === 'admin' || (int) $network['user_id'] === (int) $user['id']) {
            return true;
        }
        return (bool) $db->fetchOne('SELECT 1 AS ok FROM network_users WHERE network_id = ? AND user_id = ?', [(int) $network['id'], (int) $user['id']]);
    }
    
    public function authorizeMobilePost() {
        // 处理手机授权请求
        $networkId = Security::sanitize($_POST['network_id'] ?? '');
        $memberId = Security::sanitize($_POST['member_id'] ?? '');
        $memberName = Security::sanitize($_POST['member_name'] ?? '');
        $action = Security::sanitize($_POST['action'] ?? '');
        $authDays = Security::sanitize($_POST['auth_days'] ?? '30');
        
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            header('Location: /user/authorize-mobile?error=' . urlencode('页面已过期，请刷新后重试') . '&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
            exit;
        }
        
        // 验证输入
        if (empty($networkId) || empty($memberId)) {
            header('Location: /user/authorize-mobile?error=缺少必要参数&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
            exit;
        }
        $memberId = strtolower($memberId);
        if (!preg_match('/^[0-9a-f]{10}$/', $memberId) || !in_array((string) $authDays, ['0', '30', '90', '365'], true)) {
            header('Location: /user/authorize-mobile?error=' . urlencode('参数不正确') . '&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
            exit;
        }
        
        // 连接数据库
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        // 获取网络信息
        $network = $db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        if (!$network || !$this->canManageMobileNetwork($db, $network)) {
            Security::log('手机授权被拒绝：无权限 network=' . $networkId . ' user=' . (int) ($_SESSION['user']['id'] ?? 0), 'warning');
            header('Location: /user/authorize-mobile?error=' . urlencode('网络不存在或没有权限'));
            exit;
        }
        
        // 检查网络是否有API信息
        if (!$network['api_key'] || !$network['api_url']) {
            header('Location: /user/authorize-mobile?error=网络API信息未设置&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
            exit;
        }
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            if ($action === 'authorize') {
                // 计算授权时间和到期时间
                $authorizedAt = date('Y-m-d H:i:s');
                $expiryAt = null;
                if ($authDays > 0) {
                    $expiryAt = date('Y-m-d H:i:s', strtotime('+' . $authDays . ' days'));
                }
                
                NetworkSeatLimit::assertCanAuthorize($db, $network, $memberId);
                $result = $api->authorizeMember($network['network_id'], $memberId, true, $expiryAt);
                
                // 更新数据库
                $existingMember = $db->fetchOne('SELECT * FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
                if ($existingMember) {
                    // 更新现有记录
                    $db->execute('UPDATE network_members SET member_name = ?, authorized_at = ?, expiry_at = ?, authorization_status = 1 WHERE network_id = ? AND member_id = ?', [$memberName, $authorizedAt, $expiryAt, $network['network_id'], $memberId]);
                } else {
                    // 创建新记录
                    $db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, expiry_at, authorization_status) VALUES (?, ?, ?, ?, ?, ?)', [$network['network_id'], $memberId, $memberName, $authorizedAt, $expiryAt, 1]);
                }
                
                // 发送授权通知
                require_once APP_DIR . '/common/services/NotificationService.php';
                NotificationService::sendMemberStatusNotification($networkId, $memberId, $memberName, 'authorization', '已授权');
                
                header('Location: /user/authorize-success?message=授权成功');
                exit;
            } else if ($action === 'reject') {
                // 拒绝授权，删除用户
                $result = $api->removeMember($network['network_id'], $memberId);
                
                // 删除数据库记录
                $db->execute('DELETE FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);
                
                // 发送拒绝通知
                require_once APP_DIR . '/common/services/NotificationService.php';
                NotificationService::sendMemberStatusNotification($networkId, $memberId, $memberName, 'leave', '已拒绝');
                
                header('Location: /user/authorize-success?message=已拒绝授权并删除用户');
                exit;
            } else {
                header('Location: /user/authorize-mobile?error=无效的操作&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
            }
        } catch (Exception $e) {
            Security::log('手机授权操作失败: ' . $e->getMessage(), 'error');
            header('Location: /user/authorize-mobile?error=操作失败: ' . urlencode($e->getMessage()) . '&network_id=' . urlencode($networkId) . '&member_id=' . urlencode($memberId));
        }
        exit;
    }
    
    public function authorizeSuccess() {
        // 显示授权成功页面
        include APP_DIR . '/modules/network/views/user/authorize_success.php';
    }

    /**
     * 网页改主 ZeroTier 前检查格式和占用，避免和节点表不一致。
     *
     * @param mixed $db
     * @param int $userId
     * @param string $zerotierId
     * @return void
     */
    private function assertZerotierBindable($db, $userId, $zerotierId)
    {
        $addr = UserZerotier::normalize((string) $zerotierId);
        if ($addr === '') {
            return;
        }
        if (!UserZerotier::valid($addr)) {
            throw new Exception('ZeroTier ID 必须是 10 位十六进制');
        }
        $owner = UserZerotier::ownerId($db, $addr);
        if ($owner !== null && $owner !== (int) $userId) {
            throw new Exception('该 ZeroTier 地址已被其他账号占用');
        }
    }

    /**
     * 把网页填写的主地址同步进多节点绑定表。
     *
     * @param mixed $db
     * @param int $userId
     * @param string $zerotierId
     * @return void
     */
    private function syncZerotierBind($db, $userId, $zerotierId)
    {
        $addr = UserZerotier::normalize((string) $zerotierId);
        if (!UserZerotier::valid($addr)) {
            return;
        }
        UserZerotier::bind($db, (int) $userId, $addr, '');
    }
}
