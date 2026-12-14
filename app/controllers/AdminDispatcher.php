<?php
// 管理员路由分发器
require APP_DIR . '/controllers/UserAdminController.php';
require APP_DIR . '/controllers/NetworkAdminController.php';
require APP_DIR . '/controllers/ServerAdminController.php';
require APP_DIR . '/controllers/SettingsAdminController.php';
require APP_DIR . '/controllers/PlatformMallAdminController.php';

class AdminDispatcher {
    private $userController;
    private $networkController;
    private $serverController;
    private $settingsController;
    private $platformMallController;
    
    public function __construct() {
        $this->userController = new UserAdminController();
        $this->networkController = new NetworkAdminController();
        $this->serverController = new ServerAdminController();
        $this->settingsController = new SettingsAdminController();
        $this->platformMallController = new PlatformMallAdminController();
    }
    
    /**
     * 处理请求
     * @param string $action 操作
     * @param array $params 参数
     */
    public function dispatch($action, $params = []) {
        // 处理不同的操作
        switch ($action) {
            // 仪表盘
            case 'dashboard':
                $this->dashboard();
                break;
                
            // 用户管理
            case 'users':
                $this->userController->users();
                break;
            case 'add-user':
                $this->userController->addUser();
                break;
            case 'add-user-post':
                $this->userController->addUserPost();
                break;
            case 'edit-user':
                $this->userController->editUser($params[0] ?? '');
                break;
            case 'edit-user-post':
                $this->userController->editUserPost();
                break;
            case 'recharge-user':
                $this->userController->rechargeUser($params[0] ?? '');
                break;
            case 'recharge-user-post':
                $this->userController->rechargeUserPost();
                break;
            case 'user-exit-traffic':
                $this->userController->exitTraffic($params[0] ?? '');
                break;
            case 'user-exit-traffic-post':
                $this->userController->exitTrafficPost();
                break;
                
            // 网络管理
            case 'networks':
                $this->networkController->networks();
                break;
            case 'add-network':
                $this->networkController->addNetwork();
                break;
            case 'add-network-post':
                $this->networkController->addNetworkPost();
                break;
            case 'network-status':
                $this->networkController->networkStatus();
                break;
            case 'network-detail':
                $this->networkController->networkDetail($params[0] ?? '');
                break;
            case 'edit-network':
                $this->networkController->editNetwork($params[0] ?? '');
                break;
            case 'edit-network-post':
                $this->networkController->editNetworkPost();
                break;
            case 'create-network':
                $this->networkController->createNetwork();
                break;
            case 'create-network-post':
                $this->networkController->createNetworkPost();
                break;
            case 'create-network-preview-pool':
                $this->networkController->previewPool();
                break;
            case 'create-network-check-name':
                $this->networkController->checkName();
                break;
            case 'adopt-unassigned':
                $this->networkController->adoptUnassigned($params[0] ?? '');
                break;
            case 'unassigned-networks':
                $this->networkController->unassignedNetworks();
                break;
            case 'assign-network':
                $this->networkController->assignNetwork($params[0] ?? '');
                break;
            case 'assign-network-post':
                $this->networkController->assignNetworkPost();
                break;
            case 'ip-pool-config':
                $this->networkController->ipPoolConfig($params[0] ?? '');
                break;
            case 'ip-pool-config-post':
                $this->networkController->ipPoolConfigPost();
                break;
            case 'test-network':
                $this->networkController->testNetwork($params[0] ?? '');
                break;
            case 'network-routes':
                $this->networkController->networkRoutes($params[0] ?? '');
                break;
            case 'ip-pools':
                $this->networkController->ipPools($params[0] ?? '');
                break;
            case 'add-ip-pool':
                $this->networkController->addIpPool($params[0] ?? '');
                break;
            case 'delete-ip-pool':
                $this->networkController->deleteIpPool($params[0] ?? '', $params[1] ?? '', $params[2] ?? '');
                break;
            case 'get-network-routes':
                $this->networkController->getNetworkRoutes($params[0] ?? '');
                break;
            case 'add-network-route':
                $this->networkController->addNetworkRoute($params[0] ?? '');
                break;
            case 'delete-network-route':
                $this->networkController->deleteNetworkRoute($params[0] ?? '');
                break;
            case 'delete-user':
                $this->userController->deleteUser($params[0] ?? '');
                break;
            case 'network-notification':
                $this->networkController->networkNotification($params[0] ?? '');
                break;
            case 'network-notification-post':
                $this->networkController->networkNotificationPost();
                break;
                
            // 服务器管理
            case 'servers':
                $this->serverController->servers();
                break;
            case 'add-server':
                $this->serverController->addServer();
                break;
            case 'add-server-post':
                $this->serverController->addServerPost();
                break;
            case 'add-server-enroll':
                $this->serverController->addServerEnroll();
                break;
            case 'add-server-enroll-status':
                $this->serverController->addServerEnrollStatus();
                break;
            case 'edit-server':
                $this->serverController->editServer($params[0] ?? '');
                break;
            case 'edit-server-post':
                $this->serverController->editServerPost();
                break;
            case 'delete-server':
                $this->serverController->deleteServer($params[0] ?? '');
                break;
            case 'check-server-status':
                $this->serverController->checkServerStatus($params[0] ?? '');
                break;
            case 'server-networks':
                $this->serverController->serverNetworks($params[0] ?? '');
                break;
            case 'server-metrics':
                $this->serverController->serverMetrics();
                break;
            case 'server-agent-command':
                $this->serverController->serverAgentCommand($params[0] ?? '');
                break;
            case 'get-server-networks':
                $this->serverController->getServerNetworks($params[0] ?? '');
                break;
            case 'toggle-assign-ipv4':
                $this->serverController->toggleAssignIPv4($params[0] ?? '', $params[1] ?? '');
                break;
            case 'delete-network':
                $this->serverController->deleteNetwork($params[0] ?? '', $params[1] ?? '');
                break;
            case 'delete-temp-network':
                $this->serverController->deleteTempNetwork($params[0] ?? '');
                break;
            case 'adopt-temp-network':
                $this->serverController->adoptTempNetwork($params[0] ?? '');
                break;
                
            // 设置
            case 'settings':
                $this->settingsController->settings();
                break;
            case 'settings-post':
                $this->settingsController->settingsPost();
                break;

            case 'platform-mall':
                $this->platformMallController->index();
                break;
            case 'platform-mall-add':
                $this->platformMallController->add();
                break;
            case 'platform-mall-add-post':
                $this->platformMallController->addPost();
                break;
            case 'platform-mall-edit':
                $this->platformMallController->edit($params[0] ?? '');
                break;
            case 'platform-mall-edit-post':
                $this->platformMallController->editPost();
                break;
            case 'platform-mall-delete':
                $this->platformMallController->delete($params[0] ?? '');
                break;
            case 'platform-mall-toggle':
                $this->platformMallController->toggle($params[0] ?? '');
                break;
                
            default:
                $this->dashboard();
                break;
        }
    }
    
    /**
     * 显示管理员仪表盘
     */
    private function dashboard() {
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();

        $userCount = (int) ($db->fetchOne('SELECT COUNT(*) as count FROM users')['count'] ?? 0);
        $networkCount = (int) ($db->fetchOne('SELECT COUNT(*) as count FROM networks')['count'] ?? 0);
        $serverCount = (int) ($db->fetchOne('SELECT COUNT(*) as count FROM servers')['count'] ?? 0);
        $activeServerCount = (int) ($db->fetchOne("SELECT COUNT(*) as count FROM servers WHERE status = 'active'")['count'] ?? 0);
        $unassignedCount = (int) ($db->fetchOne('SELECT COUNT(*) as count FROM unassigned_networks')['count'] ?? 0);

        // 新版仪表盘：以下查询只读，某张表不存在时按 0 / 空处理
        $q = function ($sql, $params = [], $one = false) use ($db) {
            try {
                return $one ? ($db->fetchOne($sql, $params) ?: []) : ($db->fetchAll($sql, $params) ?: []);
            } catch (\Throwable $e) {
                return [];
            }
        };
        $roleCounts = ['admin' => 0, 'subadmin' => 0, 'user' => 0];
        foreach ($q('SELECT role, COUNT(*) AS c FROM users GROUP BY role') as $r) {
            $roleCounts[$r['role']] = (int) $r['c'];
        }
        $memberStats = $q(
            'SELECT COUNT(*) AS total, COALESCE(SUM(m.authorization_status = 1), 0) AS authed
             FROM network_members m JOIN networks n ON n.network_id = m.network_id', [], true
        );
        $platformOrders = $q("SELECT COUNT(*) AS c, COALESCE(SUM(amount), 0) AS amount FROM platform_orders WHERE status = 'completed'", [], true);
        $networkOverview = $q(
            "SELECT n.id, n.name, n.network_id, n.expiry_date, n.lifecycle_status, n.seat_limit, u.username,
                    (SELECT COUNT(*) FROM network_members m WHERE m.network_id = n.network_id) AS members,
                    (SELECT COALESCE(SUM(m.authorization_status = 1), 0) FROM network_members m WHERE m.network_id = n.network_id) AS authed
             FROM networks n LEFT JOIN users u ON u.id = n.user_id
             WHERE n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted'
             ORDER BY n.expiry_date IS NULL, n.expiry_date ASC LIMIT 6"
        );
        $unusedCodes = $q("SELECT COUNT(*) AS c, COALESCE(SUM(amount), 0) AS amount FROM recharge_codes WHERE status = 'unused'", [], true);
        $pendingStoraged = (int) ($q("SELECT COUNT(*) AS c FROM storaged_acl_devices WHERE status = 'pending'", [], true)['c'] ?? 0);
        $storagedOnline = $q('SELECT COUNT(*) AS c, COALESCE(SUM(last_sync_at >= NOW() - INTERVAL 10 MINUTE), 0) AS online FROM storaged_licenses WHERE status = \'active\'', [], true);
        $graceNetworks = (int) ($q("SELECT COUNT(*) AS c FROM networks WHERE lifecycle_status = 'expired'", [], true)['c'] ?? 0);
        $expiringSoon = (int) ($q("SELECT COUNT(*) AS c FROM networks WHERE lifecycle_status = 'active' AND expiry_date IS NOT NULL AND expiry_date < NOW() + INTERVAL 30 DAY", [], true)['c'] ?? 0);
        $recentOrders = $q(
            'SELECT o.id, o.amount, o.status, o.order_action, o.network_name, o.seat_count, o.created_at, u.username, p.name AS product_name
             FROM platform_orders o LEFT JOIN users u ON u.id = o.user_id LEFT JOIN platform_products p ON p.id = o.product_id
             ORDER BY o.id DESC LIMIT 5'
        );
        $serverOverview = $q(
            'SELECT s.id, s.name, s.ip, s.port, s.status, s.role, (SELECT COUNT(*) FROM networks n WHERE n.server_id = s.id
                AND (n.lifecycle_status IS NULL OR n.lifecycle_status <> \'deleted\')) AS networks
             FROM servers s ORDER BY s.id ASC'
        );
        $serverAlerts = [];
        $serverMetrics = [];
        try {
            require_once APP_DIR . '/helpers/ServerMetrics.php';
            foreach (\App\Helpers\ServerMetrics::summaries($db) as $sid => $m) {
                $serverMetrics[$sid] = $m;
                if (!empty($m['alerts'])) {
                    $serverAlerts[$sid] = $m['alerts'];
                }
            }
        } catch (\Throwable $e) {
            $serverAlerts = [];
        }

        // 成员数和在线数直接读 ZeroTier 控制器（和网络管理、网络详情页同一口径），
        // network_members 只是本地记录，会漏掉自己加入的成员、也不跟随控制器上的授权变化；读不到控制器的网络才退回本地记录
        $liveMembers = [];
        try {
            require_once APP_DIR . '/helpers/ZeroTierApi.php';
            require_once APP_DIR . '/helpers/NetworkLifecycle.php';
            $liveNetworks = $q("SELECT * FROM networks WHERE lifecycle_status IS NULL OR lifecycle_status <> 'deleted'");
            foreach ($liveNetworks as $n) {
                try {
                    $credentials = \App\Helpers\NetworkLifecycle::resolveApiCredentials($db, $n);
                    if (!$credentials) {
                        continue;
                    }
                    $api = new \App\Helpers\ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                    $stat = ['members' => 0, 'authed' => 0, 'online' => 0];
                    foreach ($api->getMembers($n['network_id']) as $m) {
                        $stat['members']++;
                        $stat['authed'] += !empty($m['authorized']) ? 1 : 0;
                        $stat['online'] += !empty($m['online']) ? 1 : 0;
                    }
                    $liveMembers[$n['network_id']] = $stat;
                } catch (\Throwable $e) {
                }
            }
            $memberStats = ['total' => 0, 'authed' => 0, 'online' => 0];
            foreach ($liveNetworks as $n) {
                if (isset($liveMembers[$n['network_id']])) {
                    $stat = $liveMembers[$n['network_id']];
                } else {
                    $stat = $q('SELECT COUNT(*) AS members, COALESCE(SUM(authorization_status = 1), 0) AS authed FROM network_members WHERE network_id = ?', [$n['network_id']], true);
                }
                $memberStats['total'] += (int) ($stat['members'] ?? 0);
                $memberStats['authed'] += (int) ($stat['authed'] ?? 0);
                $memberStats['online'] += (int) ($stat['online'] ?? 0);
            }
            foreach ($networkOverview as $i => $n) {
                if (isset($liveMembers[$n['network_id']])) {
                    $networkOverview[$i] = array_merge($n, $liveMembers[$n['network_id']]);
                }
            }
        } catch (\Throwable $e) {
        }

        // 服务器在线按监控上报算（servers.status 只在后台点「检查」时才更新）；没装监控的退回 status
        $serverOffline = [];
        foreach ($serverOverview as $s) {
            $m = $serverMetrics[(int) $s['id']] ?? null;
            $up = $m ? empty($m['stale']) : $s['status'] === 'active';
            if (!$up) {
                $serverOffline[] = $s['name'];
            }
        }
        $activeServerCount = count($serverOverview) - count($serverOffline);

        $routerStats = $q("SELECT COUNT(*) AS c, COALESCE(SUM(last_seen_at >= NOW() - INTERVAL 150 SECOND), 0) AS online FROM router_devices WHERE revoked_at IS NULL", [], true);
        $meshStats = $q('SELECT COUNT(*) AS c, COALESCE(SUM(last_seen_at >= NOW() - INTERVAL 90 SECOND), 0) AS online FROM mesh_devices', [], true);
        $monthAmount = (float) ($q("SELECT COALESCE(SUM(amount), 0) AS m FROM platform_orders WHERE status = 'completed' AND created_at >= DATE_FORMAT(NOW(), '%Y-%m-01')", [], true)['m'] ?? 0);
        $monthOrders = (int) ($q("SELECT COUNT(*) AS c FROM platform_orders WHERE status = 'completed' AND created_at >= DATE_FORMAT(NOW(), '%Y-%m-01')", [], true)['c'] ?? 0);

        // 待处理：只放数量不为 0 的，[标题, 说明, 链接, 级别]
        $todos = [];
        if ($serverOffline) {
            $todos[] = ['服务器离线 ' . count($serverOffline) . ' 台', implode('、', $serverOffline) . ' 超过 3 分钟没上报', '/admin/servers', 'bad'];
        }
        foreach ($serverOverview as $s) {
            if (isset($serverAlerts[(int) $s['id']])) {
                $todos[] = [$s['name'] . ' 资源告警', implode('、', $serverAlerts[(int) $s['id']]), '/admin/servers', 'bad'];
            }
        }
        $routerOff = (int) ($routerStats['c'] ?? 0) - (int) ($routerStats['online'] ?? 0);
        if ($routerOff > 0) {
            $todos[] = ['路由器离线 ' . $routerOff . ' 台', '超过 150 秒没有心跳', '/admin/routers', 'warn'];
        }
        $meshOff = (int) ($meshStats['c'] ?? 0) - (int) ($meshStats['online'] ?? 0);
        if ($meshOff > 0) {
            $todos[] = ['组网助手离线 ' . $meshOff . ' 台', '超过 90 秒没有拉配置', '/admin/mesh-devices', 'warn'];
        }
        $storagedOff = (int) ($storagedOnline['c'] ?? 0) - (int) ($storagedOnline['online'] ?? 0);
        if ($storagedOff > 0) {
            $todos[] = ['储存端 ' . $storagedOff . ' 台没同步', '超过 10 分钟没有同步', '/admin/storaged-members', 'warn'];
        }
        if ($pendingStoraged > 0) {
            $todos[] = ['储存端待批准 ' . $pendingStoraged . ' 台', '新设备申请使用', '/admin/storaged-members', 'warn'];
        }
        if ($unassignedCount > 0) {
            $todos[] = ['未分配网络 ' . $unassignedCount . ' 个', '等待补开通', '/admin/unassigned-networks', 'warn'];
        }
        if ($graceNetworks > 0) {
            $todos[] = ['网络在宽限期 ' . $graceNetworks . ' 个', '到期未续费，宽限期后会停用', '/admin/networks', 'bad'];
        }
        if ($expiringSoon > 0) {
            $todos[] = ['网络 30 天内到期 ' . $expiringSoon . ' 个', '提醒用户续费', '/admin/networks', 'warn'];
        }
        $unauthed = (int) ($memberStats['total'] ?? 0) - (int) ($memberStats['authed'] ?? 0);
        if ($unauthed > 0) {
            $todos[] = ['未授权设备 ' . $unauthed . ' 台', '申请加入网络，等待授权', '/admin/networks', 'warn'];
        }

        include APP_DIR . '/views/admin/dashboard.php';
    }
    

}