<?php
// 服务器管理控制器
require_once APP_DIR . '/modules/admin/controllers/BaseAdminController.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
require_once APP_DIR . '/modules/server/helpers/ServerMetrics.php';
require_once APP_DIR . '/modules/server/helpers/ServerCredentialUpdate.php';

use App\Helpers\Schema;
use App\Helpers\RegionalExitDNS;
use App\Helpers\ServerEnroll;
use App\Helpers\ServerMetrics;
use App\Helpers\ServerCredentialUpdate;

class ServerAdminController extends BaseAdminController {
    public function __construct() {
        parent::__construct();
        $this->checkLogin();
    }
    
    public function servers() {
        // 显示服务器管理页面
        $servers = $this->db->fetchAll(
            "SELECT s.*, (SELECT COUNT(*) FROM networks n WHERE n.server_id = s.id
                AND (n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted')) AS network_count
             FROM servers s ORDER BY s.id ASC"
        );
        $serverMetrics = ServerMetrics::summaries($this->db);
        
        include APP_DIR . '/modules/admin/views/admin/servers.php';
    }

    public function serverMetrics() {
        if (session_status() === PHP_SESSION_ACTIVE) {
            session_write_close();
        }
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode(['ok' => true, 'servers' => (object) ServerMetrics::summaries($this->db)], JSON_UNESCAPED_UNICODE);
        exit;
    }

    public function serverAgentCommand($serverId) {
        header('Content-Type: application/json; charset=utf-8');
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            http_response_code(400);
            echo json_encode(['ok' => false, 'error' => '无效的请求'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        $server = $this->db->fetchOne('SELECT id, name FROM servers WHERE id = ?', [(int) $serverId]);
        if (!$server) {
            http_response_code(404);
            echo json_encode(['ok' => false, 'error' => '服务器不存在'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        $key = ServerMetrics::issueKey($this->db, (int) $server['id']);
        $this->log('生成服务器监控安装命令 server_id=' . (int) $server['id']);
        echo json_encode([
            'ok' => true,
            'command' => ServerMetrics::buildAgentCommand((int) $server['id'], $key),
        ], JSON_UNESCAPED_UNICODE);
        exit;
    }
    
    public function addServer() {
        Schema::ensure($this->db);
        $csrfToken = $this->generateCsrfToken();
        $panelIps = ServerEnroll::resolvePanelIps($this->db);
        $defaultServerName = '新服务器-' . date('YmdHi');
        // 出口服务器可选的网络
        $exitNetworkOptions = $this->db->fetchAll(
            "SELECT n.id, n.name, n.network_id, s.name AS server_name, u.username FROM networks n
             LEFT JOIN servers s ON s.id = n.server_id LEFT JOIN users u ON u.id = n.user_id
             WHERE n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted' ORDER BY n.id"
        ) ?: [];

        include APP_DIR . '/modules/server/views/admin/add_server.php';
    }

    public function addServerEnroll() {
        Schema::ensure($this->db);
        header('Content-Type: application/json; charset=utf-8');

        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            http_response_code(400);
            echo json_encode(['ok' => false, 'error' => '无效的请求'], JSON_UNESCAPED_UNICODE);
            exit;
        }

        $panelIps = ServerEnroll::resolvePanelIps($this->db);
        if (!$panelIps) {
            http_response_code(400);
            echo json_encode(['ok' => false, 'error' => '无法解析面板公网 IP，请先到系统设置填写'], JSON_UNESCAPED_UNICODE);
            exit;
        }

        $name = trim((string) ($_POST['name'] ?? ''));
        if ($name === '') {
            $name = (($_POST['purpose'] ?? '') === 'exit' ? '出口服务器-' : '新服务器-') . date('YmdHi');
        }
        $name = mb_substr($name, 0, 80);

        $createdBy = (int) ($_SESSION['user']['id'] ?? 0);
        // 出口服务器一键添加：同样装成控制器，另外给勾选的网络做出口
        $exitNetworkIds = [];
        if (($_POST['purpose'] ?? '') === 'exit') {
            $exitNetworkIds = array_values(array_filter(array_map('intval', (array) ($_POST['exit_network_ids'] ?? []))));
            if (!$exitNetworkIds) {
                http_response_code(400);
                echo json_encode(['ok' => false, 'error' => '出口服务器请至少勾选一个网络'], JSON_UNESCAPED_UNICODE);
                exit;
            }
        }

        try {
            require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
            $enroll = (new \App\Services\NetworkExitService($this->db))->createServerEnroll($exitNetworkIds, $name, $createdBy);
            $enrollId = (int) $enroll['id'];
            $this->log('生成一键接入命令 enroll_id=' . $enrollId . ($exitNetworkIds ? ' 出口网络=' . implode(',', $exitNetworkIds) : ''));
            echo json_encode([
                'ok' => true,
                'enroll_id' => $enrollId,
                'command' => $enroll['command'],
                'expires_in' => ServerEnroll::TOKEN_TTL,
                'name' => $name,
                'panel_ips' => $panelIps,
            ], JSON_UNESCAPED_UNICODE);
        } catch (Exception $e) {
            $this->log('生成一键接入命令失败: ' . $e->getMessage(), 'error');
            http_response_code(500);
            echo json_encode(['ok' => false, 'error' => '生成命令失败'], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }

    public function addServerEnrollStatus() {
        Schema::ensure($this->db);
        header('Content-Type: application/json; charset=utf-8');

        $enrollId = (int) ($_GET['id'] ?? 0);
        if ($enrollId <= 0) {
            http_response_code(400);
            echo json_encode(['ok' => false, 'error' => '缺少接入记录'], JSON_UNESCAPED_UNICODE);
            exit;
        }

        $row = $this->db->fetchOne('SELECT * FROM server_enroll_tokens WHERE id = ?', [$enrollId]);
        if (!$row) {
            http_response_code(404);
            echo json_encode(['ok' => false, 'error' => '接入记录不存在'], JSON_UNESCAPED_UNICODE);
            exit;
        }

        $status = 'pending';
        $server = null;
        if (!empty($row['used_at']) && !empty($row['server_id'])) {
            $status = 'used';
            $server = $this->db->fetchOne(
                'SELECT id, name, ip, port, status FROM servers WHERE id = ?',
                [(int) $row['server_id']]
            ) ?: null;
            if ($server && empty($_SESSION['enroll_flash_' . $enrollId])) {
                $_SESSION['success'] = '服务器已接入：' . $server['name'] . ' / ' . $server['ip'];
                $_SESSION['enroll_flash_' . $enrollId] = 1;
            }
        } elseif (strtotime((string) $row['expires_at']) <= time()) {
            $status = 'expired';
        }

        $exits = [];
        if (trim((string) ($row['exit_networks'] ?? '')) !== '') {
            require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
            $exits = (new \App\Services\NetworkExitService($this->db))->enrollExitProgress($row);
        }
        echo json_encode([
            'ok' => true,
            'status' => $status,
            'name' => $row['name'],
            'server' => $server,
            'exits' => $exits,
        ], JSON_UNESCAPED_UNICODE);
        exit;
    }
    
    public function addServerPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/servers', '无效的请求', 'error');
        }
        
        // 处理添加服务器请求
        $name = $this->sanitize($_POST['name'] ?? '');
        $ip = $this->sanitize($_POST['ip'] ?? '');
        $port = $this->sanitize($_POST['port'] ?? '');
        $apiToken = $this->sanitize($_POST['api_token'] ?? '');
        $remark = $this->sanitize($_POST['remark'] ?? '');
        
        // 验证输入
        if (empty($name) || empty($ip) || empty($port) || !is_numeric($port) || empty($apiToken)) {
            $this->redirect('/admin/add-server', '请填写所有字段并确保端口是数字', 'error');
        }
        
        // 添加服务器
        $this->checkAndCreateServersTable($this->db);
        
        try {
            $this->db->execute('INSERT INTO servers (name, ip, port, api_token, remark, status) VALUES (?, ?, ?, ?, ?, ?)', 
                [$name, $ip, $port, $apiToken, $remark, 'inactive']);
            
            $this->log('管理员添加服务器: ' . $name);
            $this->redirect('/admin/servers', '服务器添加成功！');
        } catch (Exception $e) {
            $this->log('添加服务器失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/add-server', '添加服务器失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function editServer($serverId) {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        $panelIps = ServerEnroll::resolvePanelIps($this->db);
        $panelIpExample = $panelIps[0] ?? '面板公网IP';
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            $this->redirect('/admin/servers', '服务器不存在', 'error');
        }

        // 这台服务器上的网络，侧栏展示用（只读）
        $serverNetworks = $this->db->fetchAll(
            "SELECT n.id, n.name, n.network_id, n.lifecycle_status, u.username FROM networks n
             LEFT JOIN users u ON u.id = n.user_id
             WHERE n.server_id = ? AND (n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted')
             ORDER BY n.id DESC",
            [$serverId]
        ) ?: [];
        $metricsAll = ServerMetrics::summaries($this->db);
        $serverMetric = $metricsAll[(int) $serverId] ?? null;
        // 出口服务器：在哪些网络做出口、对应的 Moon
        $exitRoles = [];
        if (!empty($server['zt_node'])) {
            $exitRoles = $this->db->fetchAll(
                "SELECT e.state, e.message, e.zt_ip, n.id AS network_db_id, n.name, n.network_id, n.moon_id FROM network_exits e
                 JOIN networks n ON n.network_id = e.network_id WHERE e.kind = 'server' AND e.ref_id = ? ORDER BY e.id",
                [(int) $serverId]
            ) ?: [];
        }
        
        $dnsSettings = RegionalExitDNS::settings();
        $exitDNSOptions = RegionalExitDNS::optionsFor($dnsSettings, array_column($exitRoles, 'network_id'));
        $exitDNSProfile = $exitRoles ? RegionalExitDNS::selected($this->db, $serverId, $dnsSettings) : '';
        // 显示编辑服务器页面
        include APP_DIR . '/modules/server/views/admin/edit_server.php';
    }
    
    public function editServerPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/servers', '无效的请求', 'error');
        }
        
        // 处理编辑服务器请求
        $serverId = $this->sanitize($_POST['server_id'] ?? '');
        $name = $this->sanitize($_POST['name'] ?? '');
        $ip = $this->sanitize($_POST['ip'] ?? '');
        $port = $this->sanitize($_POST['port'] ?? '');
        $submittedToken = $_POST['api_token'] ?? '';
        $remark = $this->sanitize($_POST['remark'] ?? '');
        $status = $this->sanitize($_POST['status'] ?? 'inactive');
        $bandwidth = trim((string) ($_POST['bandwidth_mbps'] ?? ''));
        $bandwidth = ctype_digit($bandwidth) && (int) $bandwidth > 0 ? min((int) $bandwidth, 1000000) : null;
        
        // 更新服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            $this->redirect('/admin/servers', '服务器不存在', 'error');
        }

        // 验证输入
        if (empty($serverId) || empty($name) || empty($ip) || !ctype_digit($port) || (int) $port < 1 || (int) $port > 65535) {
            $this->redirect('/admin/edit-server/' . $serverId, '请填写所有字段并确保端口是数字', 'error');
        }
        
        try {
            Schema::ensure($this->db);
            $dnsProfile = null;
            if (array_key_exists('exit_dns_profile', $_POST)) {
                $dnsProfile = $_POST['exit_dns_profile'];
                $roles = $this->db->fetchAll("SELECT network_id FROM network_exits WHERE kind = 'server' AND ref_id = ?", [$serverId]) ?: [];
                $options = RegionalExitDNS::optionsFor(RegionalExitDNS::settings(), array_column($roles, 'network_id'));
                if (!$roles || !is_string($dnsProfile) || ($dnsProfile !== '' && !isset($options[$dnsProfile]))) {
                    $this->redirect('/admin/edit-server/' . $serverId, '当前出口无法使用所选的 DNS', 'error');
                }
            }
            $this->db->beginTransaction();
            $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ? FOR UPDATE', [$serverId]);
            if (!$server) {
                throw new \RuntimeException('服务器不存在');
            }
            // 旧版出口成员没有控制器 API 令牌。
            $isExit = ($server['role'] ?? 'controller') === 'exit' && trim((string) $server['api_token']) === '';
            $next = $isExit
                ? array_merge($server, ['ip' => $ip, 'port' => (int) $port])
                : ServerCredentialUpdate::prepare($this->db, $server, $ip, $port, $submittedToken);
            $apiToken = $next['api_token'];
            $this->db->execute('UPDATE servers SET name = ?, ip = ?, port = ?, api_token = ?, remark = ?, status = ?, bandwidth_mbps = ?, updated_at = NOW() WHERE id = ?', 
                [$name, $ip, $port, $apiToken, $remark, $status, $bandwidth, $serverId]);
            $synchronized = ServerCredentialUpdate::synchronizeCopiedNetworks($this->db, $server, $next);
            if ($dnsProfile !== null) {
                RegionalExitDNS::save($this->db, $serverId, $dnsProfile);
            }
            $this->db->commit();
            
            $this->log('管理员编辑服务器: ' . $name . ' 同步网络配置数=' . $synchronized);
            $this->redirect('/admin/servers', '服务器编辑成功！');
        } catch (Exception $e) {
            if ($this->db->getPdo()->inTransaction()) { $this->db->rollBack(); }
            $this->log('编辑服务器失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/edit-server/' . $serverId, '编辑服务器失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function deleteServer($serverId) {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_GET['csrf_token'] ?? '')) {
            $this->redirect('/admin/servers', '无效的请求', 'error');
        }
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            $this->redirect('/admin/servers', '服务器不存在', 'error');
        }
        
        try {
            // 先删除关联的网络数据
            // 1. 删除绑定到该服务器的网络记录
            $this->db->execute('DELETE FROM networks WHERE server_id = ?', [$serverId]);
            
            // 2. 删除未分配网络中绑定到该服务器的记录
            $this->db->execute('DELETE FROM unassigned_networks WHERE server_id = ?', [$serverId]);
            
            // 最后删除服务器
            $this->db->execute('DELETE FROM servers WHERE id = ?', [$serverId]);
            try {
                $this->db->execute('DELETE FROM server_metrics WHERE server_id = ?', [$serverId]);
                $this->db->execute('DELETE FROM server_clashctl_commands WHERE server_id = ?', [$serverId]);
            } catch (Exception $e) {
                // 监控表不存在时忽略
            }
            
            $this->log('管理员删除服务器: ' . $server['name'] . ' 及其所有关联网络');
            $this->redirect('/admin/servers', '服务器及其关联网络删除成功！');
        } catch (Exception $e) {
            $this->log('删除服务器失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/servers', '删除服务器失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function checkServerStatus($serverId) {
        // 检查服务器状态
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            echo json_encode(['status' => 'error', 'message' => '服务器不存在']);
            exit;
        }
        
        // 尝试连接服务器以检查状态
        $status = 'inactive';
        $errorMessage = '';
        if (($server['role'] ?? 'controller') === 'exit' && trim((string) $server['api_token']) === '') {
            // 旧版只做出口的服务器没有控制器 API，按监控代理最近 3 分钟有没有上报判断
            $metric = ServerMetrics::summaries($this->db)[(int) $serverId] ?? null;
            $age = $metric['age'] ?? null;
            if ($age !== null && (int) $age <= 180) {
                $status = 'active';
            } else {
                $errorMessage = '出口服务器 3 分钟内没有监控上报，请检查这台服务器是否在线、zt-panel-agent 是否在运行';
            }
            $this->db->execute('UPDATE servers SET status = ?, updated_at = NOW() WHERE id = ?', [$status, $serverId]);
            echo json_encode(['status' => 'success', 'server_status' => $status, 'error_message' => $errorMessage]);
            exit;
        }
        try {
            // 所有服务器都必须使用API令牌进行状态检查（因为都是ZeroTier服务器）
            if (!empty($server['api_token'])) {
                $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
                require APP_DIR . '/common/helpers/ZeroTierApi.php';
                $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
                
                // 调用API获取服务器状态
                $api->getStatus();
                $status = 'active';
            } else {
                // 如果没有API令牌，无法检查状态
                throw new Exception('缺少API令牌，无法检查服务器状态');
            }
        } catch (Exception $e) {
            // 连接失败，状态为inactive，并记录错误信息
            $errorMessage = $e->getMessage();
        }
        
        // 更新服务器状态
        try {
            $this->db->execute('UPDATE servers SET status = ?, updated_at = NOW() WHERE id = ?', [$status, $serverId]);
        } catch (Exception $e) {
            // 忽略错误，继续返回状态
        }
        
        echo json_encode(['status' => 'success', 'server_status' => $status, 'error_message' => $errorMessage]);
        exit;
    }
    
    public function serverNetworks($serverId) {
        // 显示服务器网络列表
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            $this->redirect('/admin/servers', '服务器不存在', 'error');
        }
        
        // 获取服务器上的网络
        $networks = $this->db->fetchAll('SELECT * FROM networks WHERE server_id = ?', [$serverId]);
        $csrfToken = $this->generateCsrfToken();
        
        include APP_DIR . '/modules/server/views/admin/server_networks.php';
    }
    
    public function getServerNetworks($serverId) {
        // 获取所有系统内网络，并与服务器上的网络进行匹配
        
        // 引入ZeroTierApi类
        require APP_DIR . '/common/helpers/ZeroTierApi.php';
        
        // 获取服务器信息，用于构建API URL
        $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$serverId]);
        
        // 存储服务器上的网络 ID 列表
        $serverNetworkIds = [];
        
        // 尝试获取服务器上的所有网络 ID
        if ($server) {
            try {
                $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
                $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
                
                // 获取服务器上的所有网络 ID
                $serverNetworkIds = $api->getAllNetworks();
            } catch (Exception $e) {
                // 记录错误但不影响页面显示
                $this->log('获取服务器网络列表失败: ' . $e->getMessage(), 'error');
            }
        }
        
        // 查询所有系统内网络
        $dbNetworks = $this->db->fetchAll('SELECT * FROM networks');
        
        // 创建网络 ID 到网络信息的映射
        $networkMap = [];
        foreach ($dbNetworks as $network) {
            $networkMap[$network['network_id']] = $network;
        }
        
        // 存储最终要显示的网络列表
        $displayNetworks = [];
        
        // 处理服务器上的网络 ID
        foreach ($serverNetworkIds as $networkId) {
            if (isset($networkMap[$networkId])) {
                // 网络在数据库中存在
                $network = $networkMap[$networkId];
                // 检查网络是否已关联到当前服务器
                $isAssignedToServer = ($network['server_id'] == $serverId);
                $network['is_assigned'] = true;
                $network['is_assigned_to_server'] = $isAssignedToServer;
                $displayNetworks[] = $network;
                // 从映射中移除，避免重复处理
                unset($networkMap[$networkId]);
            } else {
                // 网络在数据库中不存在，创建临时记录
                $tempNetwork = [
                    'id' => 0,
                    'network_id' => $networkId,
                    'name' => '未知网络',
                    'server_id' => 0,
                    'moon_id' => '',
                    'created_at' => date('Y-m-d H:i:s'),
                    'updated_at' => date('Y-m-d H:i:s'),
                    'is_assigned' => true,
                    'is_assigned_to_server' => false
                ];
                $displayNetworks[] = $tempNetwork;
            }
        }
        
        // 处理数据库中剩余的网络（已关联到当前服务器的）
        foreach ($networkMap as $network) {
            if ($network['server_id'] == $serverId) {
                $network['is_assigned'] = in_array($network['network_id'], $serverNetworkIds);
                $network['is_assigned_to_server'] = true;
                $displayNetworks[] = $network;
            }
        }
        
        // 获取每个网络的 ZeroTier 状态信息
        foreach ($displayNetworks as $key => $network) {
            // 使用服务器的API信息
            if ($server) {
                try {
                    $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
                    $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
                    
                    // 只有当网络在服务器上分配时，才获取详细信息
                    if ($network['is_assigned']) {
                        try {
                            // 获取网络信息
                            $networkInfo = $api->getNetworkInfo($network['network_id']);
                            $displayNetworks[$key]['zt_status'] = $networkInfo;
                            if ((int) ($displayNetworks[$key]['id'] ?? 0) === 0) {
                                $ztName = trim((string) ($networkInfo['name'] ?? ''));
                                $displayNetworks[$key]['name'] = $ztName !== ''
                                    ? $ztName
                                    : ('未命名-' . substr((string) $network['network_id'], -6));
                            }
                            
                            // 获取成员列表以计算节点数
                            $members = $api->getMembers($network['network_id']);
                            $displayNetworks[$key]['total_count'] = count($members);
                            
                            // 检查IP分配池配置
                            if (isset($networkInfo['ipAssignmentPools']) && !empty($networkInfo['ipAssignmentPools'])) {
                                $displayNetworks[$key]['ip_pool_configured'] = true;
                                $displayNetworks[$key]['ipAssignmentPools'] = $networkInfo['ipAssignmentPools'];
                            } else {
                                $displayNetworks[$key]['ip_pool_configured'] = false;
                            }
                            
                            // 检查自动IPv4地址状态
                            if (isset($networkInfo['v4AssignMode']) && isset($networkInfo['v4AssignMode']['zt'])) {
                                $displayNetworks[$key]['assign_ipv4'] = $networkInfo['v4AssignMode']['zt'];
                            } else {
                                $displayNetworks[$key]['assign_ipv4'] = false;
                            }
                        } catch (Exception $e) {
                            // 网络信息获取失败，设置默认值
                            $displayNetworks[$key]['total_count'] = 0;
                            $displayNetworks[$key]['ip_pool_configured'] = false;
                            $displayNetworks[$key]['assign_ipv4'] = false;
                        }
                    } else {
                        // 网络未在服务器上分配，设置默认值
                        $displayNetworks[$key]['total_count'] = 0;
                        $displayNetworks[$key]['ip_pool_configured'] = false;
                        $displayNetworks[$key]['assign_ipv4'] = false;
                    }
                    
                    // 获取Moon ID
                    if (!empty($network['moon_id'])) {
                        $displayNetworks[$key]['moon_id'] = $network['moon_id'];
                    } else {
                        // 如果数据库中没有Moon ID，尝试从控制器状态中获取
                        try {
                            $controllerStatus = $api->getStatus();
                            if (isset($controllerStatus['address'])) {
                                $displayNetworks[$key]['moon_id'] = $controllerStatus['address'];
                            } else {
                                $displayNetworks[$key]['moon_id'] = '未设置';
                            }
                        } catch (Exception $e) {
                            $displayNetworks[$key]['moon_id'] = '未设置';
                        }
                    }
                } catch (Exception $e) {
                    // 记录错误但不影响页面显示
                    $this->log('获取网络状态失败: ' . $e->getMessage(), 'error');
                    $displayNetworks[$key]['total_count'] = 0;
                    $displayNetworks[$key]['ip_pool_configured'] = false;
                    $displayNetworks[$key]['assign_ipv4'] = false;
                    $displayNetworks[$key]['moon_id'] = '未设置';
                }
            } else {
                $displayNetworks[$key]['total_count'] = 0;
                $displayNetworks[$key]['ip_pool_configured'] = false;
                $displayNetworks[$key]['assign_ipv4'] = false;
                $displayNetworks[$key]['moon_id'] = '未设置';
            }
        }
        
        // 输出 JSON 格式的网络数据
        header('Content-Type: application/json');
        echo json_encode(['success' => true, 'data' => $displayNetworks]);
        exit;
    }
    
    public function toggleAssignIPv4($serverId, $networkId) {
        // 切换网络的自动IPv4地址状态
        
        // 引入ZeroTierApi类
        require APP_DIR . '/common/helpers/ZeroTierApi.php';
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$serverId]);
        if (!$server) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '服务器不存在']);
            exit;
        }
        
        // 获取网络信息
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ? AND server_id = ?', [$networkId, $serverId]);
        if (!$network) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '网络不存在']);
            exit;
        }
        
        try {
            // 初始化ZeroTier API
            $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
            $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
            
            // 获取当前网络配置
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 切换自动IPv4地址状态
            $currentStatus = isset($networkInfo['v4AssignMode']) && isset($networkInfo['v4AssignMode']['zt']) ? $networkInfo['v4AssignMode']['zt'] : false;
            $newStatus = !$currentStatus;
            
            // 如果是要启用自动IPv4分配，先检查IP地址池是否已配置
            if ($newStatus) {
                // 检查IP地址池是否已配置
                if (!isset($networkInfo['ipAssignmentPools']) || empty($networkInfo['ipAssignmentPools'])) {
                    header('Content-Type: application/json');
                    echo json_encode(['success' => false, 'message' => 'IP地址池未分配', 'need_ip_pool' => true]);
                    exit;
                }
            }
            
            // 更新网络配置
            $networkInfo['v4AssignMode'] = ['zt' => $newStatus];
            $api->updateNetwork($network['network_id'], $networkInfo);
            
            // 输出操作结果
            header('Content-Type: application/json');
            echo json_encode(['success' => true, 'data' => ['assign_ipv4' => $newStatus]]);
            exit;
        } catch (Exception $e) {
            // 记录错误
            $this->log('切换自动IPv4地址状态失败: ' . $e->getMessage(), 'error');
            
            // 输出错误信息
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '操作失败: ' . $e->getMessage()]);
            exit;
        }
    }
    
    public function deleteNetwork($serverId, $networkId) {
        // API 请求尽早释放 session 锁，避免与页面请求互相阻塞
        if (session_status() === PHP_SESSION_ACTIVE) {
            session_write_close();
        }

        // 获取网络信息（不限制服务器，因为可能是其他服务器的网络）
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        
        if (!$network) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '网络不存在']);
            exit;
        }
        
        // 查找该网络关联的服务器信息
        $server = null;
        if (!empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$network['server_id']]);
        }
        
        // 如果网络没有关联服务器，使用传入的serverId查找
        if (!$server && is_numeric($serverId)) {
            $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        }
        
        if (!$server) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '找不到服务器信息，无法删除网络']);
            exit;
        }
        
        try {
            // 调用ZeroTier API删除网络（服务器上已不存在时仍清理本地记录）
            require APP_DIR . '/common/helpers/ZeroTierApi.php';
            $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
            $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
            
            try {
                $api->deleteNetwork($network['network_id']);
            } catch (Exception $apiEx) {
                $msg = $apiEx->getMessage();
                $code = (int) $apiEx->getCode();
                $missingOnServer = ($code === 404) || (stripos($msg, 'HTTP 404') !== false);
                if (!$missingOnServer) {
                    throw $apiEx;
                }
                $this->log('删除网络时服务器无此网络，继续清理本地记录: ' . $network['network_id']);
            }
            
            // 从数据库中删除网络记录
            $this->db->execute('DELETE FROM networks WHERE id = ?', [$networkId]);
            
            // 删除相关的网络成员记录
            $this->db->execute('DELETE FROM network_members WHERE network_id = ?', [$network['network_id']]);
            
            // 删除相关的网络用户关联
            $this->db->execute('DELETE FROM network_users WHERE network_id = ?', [$networkId]);
            
            $this->log('管理员删除网络: 网络ID: ' . $networkId . ', 网络名称: ' . $network['name'] . ', 服务器: ' . $server['name']);
            
            header('Content-Type: application/json');
            echo json_encode(['success' => true, 'message' => '网络删除成功']);
            exit;
        } catch (Exception $e) {
            $this->log('删除网络失败: ' . $e->getMessage(), 'error');
            
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '删除网络失败: ' . $e->getMessage()]);
            exit;
        }
    }
    
    public function adoptTempNetwork($serverId) {
        header('Content-Type: application/json; charset=utf-8');

        $data = json_decode(file_get_contents('php://input'), true);
        if (!is_array($data)) {
            $data = $_POST;
        }

        if (!$this->verifyCsrfToken($data['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }

        $nwid = trim((string) ($data['network_id'] ?? $data['nwid'] ?? ''));
        $ownerUserId = (int) ($_SESSION['user']['id'] ?? 0);

        try {
            require_once APP_DIR . '/modules/network/services/NetworkProvisionService.php';
            $provisioner = new \App\Services\NetworkProvisionService($this->db);
            $result = $provisioner->adoptControllerNetwork((int) $serverId, $nwid, $ownerUserId);
            $this->log('管理员将控制器网络添加到系统: ' . $result['network_id'] . ' server_id=' . (int) $serverId);
            echo json_encode([
                'success' => true,
                'network_db_id' => $result['network_db_id'],
                'name' => $result['network_name'],
                'network_id' => $result['network_id'],
            ], JSON_UNESCAPED_UNICODE);
        } catch (Exception $e) {
            $this->log('添加到系统失败: ' . $e->getMessage(), 'error');
            echo json_encode(['success' => false, 'message' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }

    public function deleteTempNetwork($serverId) {
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$serverId]);
        
        if (!$server) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '服务器不存在']);
            exit;
        }
        
        // 获取网络ID（从请求体）
        $data = json_decode(file_get_contents('php://input'), true);
        $networkId = $data['network_id'] ?? '';
        
        if (empty($networkId)) {
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '网络ID不能为空']);
            exit;
        }
        
        try {
            // 调用ZeroTier API删除网络
            require APP_DIR . '/common/helpers/ZeroTierApi.php';
            $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'];
            $api = new \App\Helpers\ZeroTierApi($apiUrl, $server['api_token']);
            
            // 删除网络
            $api->deleteNetwork($networkId);
            
            $this->log('管理员删除临时网络: 网络ID: ' . $networkId . ', 服务器: ' . $server['name']);
            
            header('Content-Type: application/json');
            echo json_encode(['success' => true, 'message' => '网络删除成功']);
            exit;
        } catch (Exception $e) {
            $this->log('删除临时网络失败: ' . $e->getMessage(), 'error');
            
            header('Content-Type: application/json');
            echo json_encode(['success' => false, 'message' => '删除网络失败: ' . $e->getMessage()]);
            exit;
        }
    }
}
