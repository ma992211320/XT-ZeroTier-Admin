<?php
// 后台首页（仪表盘）与成员状态通知任务。其余后台页面由各自的 XxxAdminController 承担，
// 路由直接指向控制器，不再经过转发。
class AdminController {
    public function dashboard() {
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
                 FROM network_members m JOIN networks n ON n.network_id = m.network_id
                 WHERE n.lifecycle_status IS NULL OR n.lifecycle_status <> "deleted"', [], true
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
                require_once APP_DIR . '/modules/server/helpers/ServerMetrics.php';
                foreach (\App\Helpers\ServerMetrics::summaries($db) as $sid => $m) {
                    $serverMetrics[$sid] = $m;
                    if (!empty($m['alerts'])) {
                        $serverAlerts[$sid] = $m['alerts'];
                    }
                }
            } catch (\Throwable $e) {
                $serverAlerts = [];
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
            include APP_DIR . '/modules/admin/views/admin/dashboard.php';
        }

    /** 页面渲染以后再检查控制器，保留本地计数作为查询失败时的参考。 */
    public function dashboardNetworkStats(): void {
        if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
        require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
        $db = Connection::getInstance();
        $networks = $db->fetchAll("SELECT id, network_id, server_id, api_url, api_key FROM networks WHERE lifecycle_status IS NULL OR lifecycle_status <> 'deleted'");
        $local = array_column($db->fetchAll('SELECT network_id, COUNT(*) AS total, COALESCE(SUM(authorization_status = 1), 0) AS authorized
            FROM network_members GROUP BY network_id'), null, 'network_id');
        $byId = [];
        $total = $authorized = $online = 0;
        $complete = true;
        $unreachable = [];
        foreach ($networks as $network) {
            $nid = $network['network_id'];
            $snapshot = $local[$nid] ?? ['total' => 0, 'authorized' => 0];
            $summary = $snapshot + ['online' => null];
            $creds = \App\Helpers\NetworkLifecycle::resolveApiCredentials($db, $network);
            if ($creds) {
                $group = hash('sha256', $creds['api_url'] . "\0" . $creds['api_key']);
                if (!isset($unreachable[$group])) {
                    try {
                        $api = new \App\Helpers\ZeroTierApi($creds['api_url'], $creds['api_key']);
                        $summary = $api->getAdminMemberCounts($nid, true);
                    } catch (\RuntimeException $e) {
                        // 没收到 HTTP 响应时，同一控制器后续网络沿用本地统计。
                        if ($e->getCode() === 0) { $unreachable[$group] = true; }
                    } catch (\Throwable $e) {
                    }
                }
            }
            $byId[(int) $network['id']] = $summary;
            $total += (int) $summary['total'];
            $authorized += (int) $summary['authorized'];
            $online += (int) $summary['online'];
            if ($summary['online'] === null) { $complete = false; }
        }
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode([
            'total' => $total, 'authorized' => $authorized, 'online' => $complete ? $online : null,
            'networks' => (object) $byId, 'complete' => $complete,
        ], JSON_UNESCAPED_UNICODE);
    }

    public function cronNotification() {
            // 检查网络成员状态并发送通知
            require_once APP_DIR . '/common/services/NotificationService.php';
            require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
            
            // 使用/tmp目录存储状态文件，避免权限问题
            $logsDir = '/tmp';
            if (!is_dir($logsDir)) {
                mkdir($logsDir, 0755, true);
            }
            
            // 初始化数据库连接
            require_once DB_DIR . '/Connection.php';
            $db = Connection::getInstance();
            
            // 获取所有网络
            $networks = $db->fetchAll('SELECT * FROM networks WHERE api_key IS NOT NULL AND api_url IS NOT NULL');
            
            // 存储上次在线状态
            $lastStatus = [];
            
            // 尝试读取上次状态
            $statusFile = $logsDir . '/member_status.json';
            if (file_exists($statusFile)) {
                $lastStatus = json_decode(file_get_contents($statusFile), true);
            }
            
            // 检查每个网络的成员状态
            foreach ($networks as $network) {
                try {
                    // 创建 ZeroTier API 实例
                    $api = new \App\Helpers\ZeroTierApi($network['api_url'], $network['api_key']);
                    
                    // 获取网络成员
                    $members = $api->getMembers($network['network_id']);
                    
                    // 从数据库获取成员名称
                    $memberNames = [];
                    $dbMembers = $db->fetchAll('SELECT member_id, member_name FROM network_members WHERE network_id = ?', [$network['network_id']]);
                    foreach ($dbMembers as $dbMember) {
                        $memberNames[$dbMember['member_id']] = $dbMember['member_name'];
                    }
                    
                    // 检查每个成员的状态
                    foreach ($members as $member) {
                        $memberId = $member['nodeId'];
                        $memberName = isset($memberNames[$memberId]) ? $memberNames[$memberId] : '';
                        $isOnline = isset($member['online']) && $member['online'];
                        
                        // 构建状态键
                        $statusKey = $network['id'] . '_' . $memberId;
                        
                        // 检查状态是否变更
                        if (isset($lastStatus[$statusKey])) {
                            $wasOnline = $lastStatus[$statusKey];
                            if ($isOnline != $wasOnline) {
                                // 状态变更，发送通知
                                $eventType = $isOnline ? 'online' : 'offline';
                                $status = $isOnline ? '在线' : '离线';
                                NotificationService::sendMemberStatusNotification($network['id'], $memberId, $memberName, $eventType, $status);
                            }
                        } else {
                            // 新成员，发送加入通知
                            // 生成手机授权页面链接
                            $authUrl = 'http://' . $_SERVER['HTTP_HOST'] . '/user/authorize-mobile?network_id=' . urlencode($network['id']) . '&member_id=' . urlencode($memberId);
                            // 构建包含授权链接的通知内容
                            $title = "网络成员加入通知"; 
                            $content = "**网络名称**: {$network['name']}\n";
                            $content .= "**成员名称**: {$memberName}\n";
                            $content .= "**成员ID**: {$memberId}\n";
                            $content .= "**事件类型**: 新成员加入\n";
                            $content .= "**状态**: 未授权\n";
                            $content .= "**授权链接**: [点击授权]($authUrl)\n";
                            $content .= "**时间**: " . date('Y-m-d H:i:s') . "\n";
                            
                            // 获取网络的通知配置
                            $notifications = $db->fetchAll('SELECT * FROM network_notifications WHERE network_id = ? AND is_enabled = 1', [$network['id']]);
                            if (!empty($notifications)) {
                                foreach ($notifications as $notification) {
                                    if ($notification['notify_on_join']) {
                                        if ($notification['notification_type'] === 'wecom') {
                                            NotificationService::sendWecomNotification(
                                                $notification['webhook_url'],
                                                $title,
                                                $content
                                            );
                                        }
                                    }
                                }
                            }
                        }
                        
                        // 更新状态
                        $lastStatus[$statusKey] = $isOnline;
                    }
                } catch (Exception $e) {
                    // 记录错误但继续处理其他网络
                    error_log('检查网络成员状态失败: ' . $e->getMessage());
                }
            }
            
            // 保存状态
            file_put_contents($statusFile, json_encode($lastStatus));
            
            // 确保响应头正确设置
            header('Content-Type: application/json');
            // 返回成功响应
            http_response_code(200);
            echo json_encode(['success' => true, 'message' => '定时任务执行成功']);
            exit;
        }
}
