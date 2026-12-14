<?php
// 管理员控制器（使用分发器）
require APP_DIR . '/controllers/AdminDispatcher.php';

class AdminController {
    private $dispatcher;
    
    public function __construct() {
        // 延迟创建dispatcher，避免登录检查
    }
    
    private function getDispatcher() {
        if (!$this->dispatcher) {
            $this->dispatcher = new AdminDispatcher();
        }
        return $this->dispatcher;
    }
    
    // 仪表盘
    public function dashboard() {
        $this->getDispatcher()->dispatch('dashboard');
    }
    
    // 用户管理
    public function users() {
        $this->getDispatcher()->dispatch('users');
    }
    
    public function addUser() {
        $this->getDispatcher()->dispatch('add-user');
    }
    
    public function addUserPost() {
        $this->getDispatcher()->dispatch('add-user-post');
    }
    
    public function editUser($userId) {
        $this->getDispatcher()->dispatch('edit-user', [$userId]);
    }
    
    public function editUserPost() {
        $this->getDispatcher()->dispatch('edit-user-post');
    }
    
    public function rechargeUser($userId) {
        $this->getDispatcher()->dispatch('recharge-user', [$userId]);
    }
    
    public function rechargeUserPost() {
        $this->getDispatcher()->dispatch('recharge-user-post');
    }

    public function userExitTraffic($userId) {
        $this->getDispatcher()->dispatch('user-exit-traffic', [$userId]);
    }

    public function userExitTrafficPost() {
        $this->getDispatcher()->dispatch('user-exit-traffic-post');
    }
    
    // 网络管理
    public function networks() {
        $this->getDispatcher()->dispatch('networks');
    }
    
    public function addNetwork() {
        $this->getDispatcher()->dispatch('add-network');
    }
    
    public function addNetworkPost() {
        $this->getDispatcher()->dispatch('add-network-post');
    }
    
    public function networkStatus() {
        $this->getDispatcher()->dispatch('network-status');
    }
    
    public function networkDetail($id) {
        $this->getDispatcher()->dispatch('network-detail', [$id]);
    }
    
    public function editNetwork($networkId) {
        $this->getDispatcher()->dispatch('edit-network', [$networkId]);
    }
    
    public function editNetworkPost() {
        $this->getDispatcher()->dispatch('edit-network-post');
    }
    
    public function createNetwork() {
        $this->getDispatcher()->dispatch('create-network');
    }
    
    public function createNetworkPost() {
        $this->getDispatcher()->dispatch('create-network-post');
    }
    
    public function unassignedNetworks() {
        $this->getDispatcher()->dispatch('unassigned-networks');
    }
    
    public function assignNetwork($id) {
        $this->getDispatcher()->dispatch('assign-network', [$id]);
    }
    
    public function assignNetworkPost() {
        $this->getDispatcher()->dispatch('assign-network-post');
    }
    
    // 服务器管理
    public function servers() {
        $this->getDispatcher()->dispatch('servers');
    }
    
    public function addServer() {
        $this->getDispatcher()->dispatch('add-server');
    }
    
    public function addServerPost() {
        $this->getDispatcher()->dispatch('add-server-post');
    }

    public function addServerEnroll() {
        $this->getDispatcher()->dispatch('add-server-enroll');
    }

    public function addServerEnrollStatus() {
        $this->getDispatcher()->dispatch('add-server-enroll-status');
    }
    
    public function editServer($serverId) {
        $this->getDispatcher()->dispatch('edit-server', [$serverId]);
    }
    
    public function editServerPost() {
        $this->getDispatcher()->dispatch('edit-server-post');
    }
    
    public function deleteServer($serverId) {
        $this->getDispatcher()->dispatch('delete-server', [$serverId]);
    }
    
    public function checkServerStatus($serverId) {
        $this->getDispatcher()->dispatch('check-server-status', [$serverId]);
    }
    
    public function serverNetworks($serverId) {
        $this->getDispatcher()->dispatch('server-networks', [$serverId]);
    }

    public function serverMetrics() {
        $this->getDispatcher()->dispatch('server-metrics');
    }

    public function serverAgentCommand($serverId) {
        $this->getDispatcher()->dispatch('server-agent-command', [$serverId]);
    }
    
    // 设置
    public function settings() {
        $this->getDispatcher()->dispatch('settings');
    }
    
    public function settingsPost() {
        $this->getDispatcher()->dispatch('settings-post');
    }

    public function platformMall() {
        $this->getDispatcher()->dispatch('platform-mall');
    }

    public function platformMallAdd() {
        $this->getDispatcher()->dispatch('platform-mall-add');
    }

    public function platformMallAddPost() {
        $this->getDispatcher()->dispatch('platform-mall-add-post');
    }

    public function platformMallEdit($id) {
        $this->getDispatcher()->dispatch('platform-mall-edit', [$id]);
    }

    public function platformMallEditPost() {
        $this->getDispatcher()->dispatch('platform-mall-edit-post');
    }

    public function platformMallDelete($id) {
        $this->getDispatcher()->dispatch('platform-mall-delete', [$id]);
    }

    public function platformMallToggle($id) {
        $this->getDispatcher()->dispatch('platform-mall-toggle', [$id]);
    }

    public function createNetworkPreviewPool() {
        $this->getDispatcher()->dispatch('create-network-preview-pool');
    }

    public function createNetworkCheckName() {
        $this->getDispatcher()->dispatch('create-network-check-name');
    }

    public function adoptUnassigned($id) {
        $this->getDispatcher()->dispatch('adopt-unassigned', [$id]);
    }
    
    public function ipPoolConfig($id) {
        $this->getDispatcher()->dispatch('ip-pool-config', [$id]);
    }
    
    public function ipPoolConfigPost() {
        $this->getDispatcher()->dispatch('ip-pool-config-post');
    }
    
    public function getServerNetworks($serverId) {
        $this->getDispatcher()->dispatch('get-server-networks', [$serverId]);
    }
    
    public function testNetwork($id) {
        $this->getDispatcher()->dispatch('test-network', [$id]);
    }
    
    public function toggleAssignIPv4($serverId, $networkId) {
        $this->getDispatcher()->dispatch('toggle-assign-ipv4', [$serverId, $networkId]);
    }
    
    public function deleteNetwork($serverId, $networkId) {
        $this->getDispatcher()->dispatch('delete-network', [$serverId, $networkId]);
    }
    
    public function deleteTempNetwork($serverId) {
        $this->getDispatcher()->dispatch('delete-temp-network', [$serverId]);
    }

    public function adoptTempNetwork($serverId) {
        $this->getDispatcher()->dispatch('adopt-temp-network', [$serverId]);
    }
    
    public function networkRoutes($id) {
        $this->getDispatcher()->dispatch('network-routes', [$id]);
    }
    
    public function ipPools($id) {
        $this->getDispatcher()->dispatch('ip-pools', [$id]);
    }
    
    public function addIpPool($id) {
        $this->getDispatcher()->dispatch('add-ip-pool', [$id]);
    }
    
    public function deleteIpPool($id, $poolStart, $poolEnd) {
        $this->getDispatcher()->dispatch('delete-ip-pool', [$id, $poolStart, $poolEnd]);
    }
    
    public function getNetworkRoutes($id) {
        $this->getDispatcher()->dispatch('get-network-routes', [$id]);
    }
    
    public function addNetworkRoute($id) {
        $this->getDispatcher()->dispatch('add-network-route', [$id]);
    }
    
    public function deleteNetworkRoute($id) {
        $this->getDispatcher()->dispatch('delete-network-route', [$id]);
    }
    
    public function deleteUser($userId) {
        $this->getDispatcher()->dispatch('delete-user', [$userId]);
    }
    
    public function networkNotification($id) {
        $this->getDispatcher()->dispatch('network-notification', [$id]);
    }
    
    public function networkNotificationPost() {
        $this->getDispatcher()->dispatch('network-notification-post');
    }
    
    public function cronNotification() {
        // 检查网络成员状态并发送通知
        require_once APP_DIR . '/services/NotificationService.php';
        require_once APP_DIR . '/helpers/ZeroTierApi.php';
        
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

