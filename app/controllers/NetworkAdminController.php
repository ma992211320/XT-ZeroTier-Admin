<?php
// 网络管理控制器
require_once APP_DIR . '/controllers/BaseAdminController.php';
require_once APP_DIR . '/helpers/ZeroTierApi.php';
require_once APP_DIR . '/services/NetworkRouteService.php';
require_once APP_DIR . '/services/NetworkExitService.php';
use App\Helpers\ZeroTierApi;

class NetworkAdminController extends BaseAdminController {
    public function __construct() {
        parent::__construct();
        $this->checkLogin();
    }
    
    public function networks() {
        // 显示网络管理页面
        
        // 分页参数
        $page = isset($_GET['page']) ? (int)$_GET['page'] : 1;
        $limit = 10;
        $offset = ($page - 1) * $limit;
        
        // 获取网络总数
        $totalNetworks = $this->db->fetchOne('SELECT COUNT(DISTINCT n.id) FROM networks n JOIN users u ON n.user_id = u.id')['COUNT(DISTINCT n.id)'];
        $totalPages = ceil($totalNetworks / $limit);
        
        // 获取网络记录，使用DISTINCT避免重复，并确保所有网络都能显示
        $networks = $this->db->fetchAll('SELECT DISTINCT n.*, u.username, s.name AS server_name FROM networks n JOIN users u ON n.user_id = u.id LEFT JOIN servers s ON s.id = n.server_id ORDER BY n.id DESC LIMIT ? OFFSET ?', [$limit, $offset]);

        // 各生命周期状态的网络数，列表顶部筛选用
        $lifeCounts = ['active' => 0, 'expired' => 0, 'deleted' => 0];
        foreach ($this->db->fetchAll("SELECT COALESCE(lifecycle_status, 'active') AS st, COUNT(*) AS c FROM networks GROUP BY COALESCE(lifecycle_status, 'active')") ?: [] as $row) {
            $lifeCounts[$row['st']] = (int) $row['c'];
        }
        
        // 预处理网络数据，获取服务器信息
        foreach ($networks as $key => $network) {
            // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
            if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
                $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
                if ($server) {
                    // 构建API URL并设置API密钥
                    $networks[$key]['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                    $networks[$key]['api_key'] = $server['api_token'];
                }
            }
        }
        
        // 处理网络状态信息（使用优化的方式）
        $this->processNetworkStatus($networks);
        
        include APP_DIR . '/views/admin/networks.php';
    }
    
    /**
     * 处理网络状态信息（优化版）
     * @param array $networks 网络列表
     */
    private function processNetworkStatus(&$networks) {
        foreach ($networks as $key => $network) {
            // 初始化状态
            $networks[$key]['zt_status'] = false;
            $networks[$key]['status_message'] = '离线';
            
            if ($network['api_key'] && $network['api_url']) {
                // 使用curl_multi进行并行请求，提高性能
                $this->checkNetworkStatusAsync($networks, $key);
            } else {
                // 处理没有 API 信息的网络
                $networks[$key]['zt_status'] = false;
                $networks[$key]['status_message'] = 'API 信息未设置';
            }
        }
    }
    
    /**
     * 异步检查网络状态
     * @param array $networks 网络列表
     * @param int $key 网络索引
     */
    private function checkNetworkStatusAsync(&$networks, $key) {
        $network = $networks[$key];
        $url = $network['api_url'] . '/controller/network';
        
        $ch = curl_init($url);
        curl_setopt($ch, CURLOPT_HTTPHEADER, [
            'X-ZT1-Auth: ' . $network['api_key'],
            'Content-Type: application/json'
        ]);
        curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
        curl_setopt($ch, CURLOPT_CONNECTTIMEOUT, 2); // 减少连接超时时间
        curl_setopt($ch, CURLOPT_TIMEOUT, 3); // 减少总超时时间
        
        $response = curl_exec($ch);
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        $curlError = curl_error($ch);
        curl_close($ch);
        
        if ($httpCode == 200) {
            $allNetworks = json_decode($response, true);
            if (is_array($allNetworks)) {
                // 检查当前网络 ID 是否存在于控制器的网络列表中
                if (in_array($network['network_id'], $allNetworks)) {
                    $networks[$key]['zt_status'] = true;
                    $networks[$key]['status_message'] = '正常';
                    
                    // 可选：获取控制器状态以获取 Moon ID
                    try {
                        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                        $controllerStatus = $api->getStatus();
                        if (is_array($controllerStatus) && isset($controllerStatus['address'])) {
                            // 如果网络的 Moon ID 未设置，从控制器状态中获取
                            if (empty($networks[$key]['moon_id'])) {
                                $networks[$key]['moon_id'] = $controllerStatus['address'];
                            }
                        }
                        
                        // 获取网络成员数量和在线状态
                        try {
                            $members = $api->getMembers($network['network_id']);
                            if (is_array($members)) {
                                $totalNodes = count($members);
                                $onlineNodes = 0;
                                
                                // 计算在线节点数量
                                foreach ($members as $member) {
                                    if (isset($member['online']) && $member['online'] === true) {
                                        $onlineNodes++;
                                    }
                                }
                                
                                $networks[$key]['node_count'] = $totalNodes;
                                $networks[$key]['online_nodes'] = $onlineNodes;
                            } else {
                                $networks[$key]['node_count'] = 0;
                                $networks[$key]['online_nodes'] = 0;
                            }
                        } catch (Exception $e) {
                            // 忽略错误，继续执行
                            $networks[$key]['node_count'] = 0;
                            $networks[$key]['online_nodes'] = 0;
                        }
                    } catch (Exception $e) {
                        // 忽略错误，继续执行
                        $networks[$key]['node_count'] = 0;
                        $networks[$key]['online_nodes'] = 0;
                    }
                } else {
                    // 网络不存在于控制器中
                    $networks[$key]['zt_status'] = false;
                    $networks[$key]['status_message'] = '服务器无此网络';
                }
            } else {
                $networks[$key]['status_message'] = '响应格式错误';
            }
        } else {
            // 记录 HTTP 错误
            $errorMsg = $curlError ? $curlError : 'HTTP 错误: ' . $httpCode;
            $this->log('网络连接失败 (' . $networks[$key]['network_id'] . '): ' . $errorMsg, 'error');
            $networks[$key]['status_message'] = $errorMsg;
        }
    }
    
    public function addNetwork() {
        $this->redirect('/admin/networks', '手动添加网络已下线，请通过平台商城创建网络', 'error');
    }
    
    public function addNetworkPost() {
        $this->redirect('/admin/networks', '手动添加网络已下线，请通过平台商城创建网络', 'error');
    }
    
    public function networkStatus() {
        // 显示网络状态监控页面
        $networkStatus = $this->db->fetchAll('SELECT n.id, n.name, n.network_id, n.status, ns.status as status_data, ns.updated_at FROM networks n LEFT JOIN network_status ns ON n.id = ns.network_id');
        
        include APP_DIR . '/views/admin/network_status.php';
    }
    
    public function networkDetail($id) {
        // 连接数据库
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT n.*, u.username FROM networks n JOIN users u ON n.user_id = u.id WHERE n.id = ?', [$id]);
        
        // 获取网络的所有所属用户
        $networkUsers = $this->db->fetchAll('SELECT u.id, u.username, u.email FROM network_users nu JOIN users u ON nu.user_id = u.id WHERE nu.network_id = ?', [$id]);
        
        // 获取网络所属服务器信息
        $serverInfo = null;
        if (!empty($network['server_id'])) {
            $serverInfo = $this->db->fetchOne('SELECT id, name, ip, port FROM servers WHERE id = ?', [$network['server_id']]);
        }
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 获取ZeroTier网络状态
        $ztStatus = null;
        $members = [];
        if ($network['api_key'] && $network['api_url']) {
            try {
                    $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                    
                    // 获取网络信息
                    $networkInfo = $api->getNetworkInfo($network['network_id']);
                    $ztStatus = $networkInfo;
                    
                    // 获取网络成员
                    $members = $api->getMembers($network['network_id']);
                    
                    // 从数据库获取成员信息
                    $memberInfo = [];
                    $dbMembers = $this->db->fetchAll('SELECT member_id, member_name, authorized_at, expiry_at, authorization_status FROM network_members WHERE network_id = ?', [$network['network_id']]);
                    foreach ($dbMembers as $dbMember) {
                        $memberInfo[$dbMember['member_id']] = [
                            'name' => $dbMember['member_name'],
                            'authorized_at' => $dbMember['authorized_at'],
                            'expiry_at' => $dbMember['expiry_at'],
                            'authorization_status' => $dbMember['authorization_status']
                        ];
                    }
                    
                    // 合并成员信息
                    foreach ($members as &$member) {
                        if (isset($memberInfo[$member['nodeId']])) {
                            $member['name'] = $memberInfo[$member['nodeId']]['name'];
                            $member['authorized_at'] = $memberInfo[$member['nodeId']]['authorized_at'];
                            $member['expiry_at'] = $memberInfo[$member['nodeId']]['expiry_at'];
                            $member['authorization_status'] = $memberInfo[$member['nodeId']]['authorization_status'];
                            // 保留ZeroTier API返回的授权状态，确保与实际状态一致
                            // 只在API未返回authorized字段时才使用数据库中的状态
                            if (!isset($member['authorized'])) {
                                $member['authorized'] = $memberInfo[$member['nodeId']]['authorization_status'] == 1;
                            }
                        }
                        // 确保 ipAssignments 字段存在
                        if (!isset($member['ipAssignments'])) {
                            $member['ipAssignments'] = [];
                        }
                        // 确保authorized字段存在
                        if (!isset($member['authorized'])) {
                            $member['authorized'] = false;
                        }
                    }
                    // 取消引用，避免后续操作影响最后一个元素
                    unset($member);

                    usort($members, function ($a, $b) {
                        $aCtrl = !empty($a['isController']) ? 1 : 0;
                        $bCtrl = !empty($b['isController']) ? 1 : 0;
                        if ($aCtrl !== $bCtrl) {
                            return $bCtrl - $aCtrl;
                        }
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
                    
                    // 获取 ZeroTier 控制器状态
                    $controllerStatus = $api->getStatus();
                    
                    // 如果网络的 Moon ID 未设置，从控制器状态中获取
                    if (empty($network['moon_id']) && isset($controllerStatus['address'])) {
                        $network['moon_id'] = $controllerStatus['address'];
                    }
            } catch (Exception $e) {
                // 记录错误但不影响页面显示
                $this->log('获取网络信息失败: ' . $e->getMessage(), 'error');
            }
        }

        // 出口转发：已标记的出口、各成员的选择、哪些成员可以设为出口
        $exits = [];
        $exitChoices = [];
        $exitCandidates = [];
        try {
            $exitService = new \App\Services\NetworkExitService($this->db);
            $exits = $exitService->exits($network['network_id']);
            $exitChoices = $exitService->choices($network['network_id']);
            $exitCandidates = $exitService->candidates($network, array_column($members, 'nodeId'));
            $exitTraffic = $exitService->monthTraffic($network['network_id']);
        } catch (Exception $e) {
            $this->log('读取出口转发失败: ' . $e->getMessage(), 'error');
        }
        
        include APP_DIR . '/views/admin/network_detail.php';
    }
    
    public function editNetwork($networkId) {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        // 获取网络信息
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 获取所有用户，用于管理员可以修改网络所属用户
        $users = $this->db->fetchAll('SELECT id, username, email FROM users');
        
        // 获取该网络的所有关联用户
        $networkUsers = $this->db->fetchAll('SELECT user_id FROM network_users WHERE network_id = ?', [$networkId]);
        $networkUserIds = array_column($networkUsers, 'user_id');
        
        // 获取所有服务器，用于管理员可以修改网络所属服务器
        $servers = $this->db->fetchAll('SELECT id, name, ip, port FROM servers WHERE role <> \'exit\'');
        
        // 获取网络的IP池配置和v4AssignMode
        $ipAssignmentPools = [];
        $v4AssignMode = ['zt' => true]; // 默认开启
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 获取ZeroTier网络状态
        if ($network['api_key'] && $network['api_url']) {
            try {
                $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                
                // 获取网络信息
                $networkInfo = $api->getNetworkInfo($network['network_id']);
                
                // 获取IP分配池配置
                if (isset($networkInfo['ipAssignmentPools'])) {
                    $ipAssignmentPools = $networkInfo['ipAssignmentPools'];
                }
                
                // 获取v4AssignMode配置
                if (isset($networkInfo['v4AssignMode'])) {
                    $v4AssignMode = $networkInfo['v4AssignMode'];
                }
            } catch (Exception $e) {
                // 记录错误但不影响页面显示
                $this->log('获取网络信息失败: ' . $e->getMessage(), 'error');
            }
        }
        
        // 显示编辑网络页面
        include APP_DIR . '/views/admin/edit_network.php';
    }
    
    public function editNetworkPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/networks', '无效的请求', 'error');
        }
        
        // 处理编辑网络请求
        $networkId = $this->sanitize($_POST['network_id'] ?? '');
        $userIds = $_POST['user_id'] ?? [];
        $name = $this->sanitize($_POST['name'] ?? '');
        $moonId = $this->sanitize($_POST['moon_id'] ?? '');
        $apiKey = $this->sanitize($_POST['api_key'] ?? '');
        $apiUrl = $this->sanitize($_POST['api_url'] ?? '');
        $serverId = $this->sanitize($_POST['server_id'] ?? '');
        $v4AssignMode = isset($_POST['v4_assign_mode']) ? true : false;
        $expiryDateRaw = trim($_POST['expiry_date'] ?? '');
        $expiryDate = null;
        if ($expiryDateRaw !== '') {
            $expiryTimestamp = strtotime(str_replace('T', ' ', $expiryDateRaw));
            if ($expiryTimestamp === false) {
                $this->redirect('/admin/edit-network/' . $networkId, '网络到期时间格式无效', 'error');
            }
            $expiryDate = date('Y-m-d H:i:s', $expiryTimestamp);
        }
        
        // 验证输入
        if (empty($networkId) || empty($userIds) || empty($name)) {
            $this->redirect('/admin/edit-network/' . $networkId, '请填写网络名称和用户', 'error');
        }
        
        // 取第一个用户作为主要用户（暂时保持一对多关系）
        $userId = $this->sanitize($userIds[0]);
        
        // 更新网络
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 更新网络信息
        try {
            // 开始事务
            $this->db->beginTransaction();
            
            // 更新网络基本信息，保留第一个用户作为主要用户
            $this->db->execute('UPDATE networks SET user_id = ?, name = ?, moon_id = ?, api_key = ?, api_url = ?, server_id = ?, expiry_date = ? WHERE id = ?', [$userId, $name, $moonId, $apiKey, $apiUrl, $serverId, $expiryDate, $networkId]);
            
            // 删除该网络的所有现有用户关联
            $this->db->execute('DELETE FROM network_users WHERE network_id = ?', [$networkId]);
            
            // 保存所有选择的用户到关联表
            foreach ($userIds as $uid) {
                $sanitizedUid = $this->sanitize($uid);
                $this->db->execute('INSERT INTO network_users (network_id, user_id) VALUES (?, ?)', [$networkId, $sanitizedUid]);
            }
            
            // 提交事务
            $this->db->commit();

            // 把已过期/已注销的网络改到将来的到期日 = 后台手工续期：恢复网络和成员授权。
            // 以前这里只改日期，网络在控制器上已被删的话照样用不了。
            $lifecycle = $network['lifecycle_status'] ?? 'active';
            if ($lifecycle !== 'active' && !empty($expiryDate) && strtotime($expiryDate) > time()) {
                try {
                    require_once APP_DIR . '/helpers/NetworkLifecycle.php';
                    $fresh = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$networkId]);
                    $restored = \App\Helpers\NetworkLifecycle::restore($this->db, $fresh);
                    $this->log('后台续期恢复网络: ' . $network['network_id'] . '，重新授权 ' . $restored['authorized'] . ' 个成员'
                        . ($restored['recreated'] ? '，控制器上已按原 ID 重建（网段 ' . $restored['pool']['cidr'] . '）' : ''));
                } catch (Exception $e) {
                    $this->log('后台续期恢复网络失败: ' . $e->getMessage(), 'error');
                }
            }
            
            // 更新ZeroTier API的v4AssignMode
            if ($apiKey && $apiUrl) {
                try {
                    $api = new ZeroTierApi($apiUrl, $apiKey);
                    
                    // 获取当前网络信息
                    $networkInfo = $api->getNetworkInfo($network['network_id']);
                    
                    // 更新v4AssignMode
                    $networkInfo['v4AssignMode'] = ['zt' => $v4AssignMode];
                    // 整份配置写回，名称要换成新的，否则又把控制器上的旧名写回去
                    $networkInfo['name'] = htmlspecialchars_decode($name, ENT_QUOTES);
                    
                    // 调用API更新网络配置
                    $api->updateNetwork($network['network_id'], $networkInfo);
                } catch (Exception $e) {
                    // 记录错误但不影响页面显示
                    $this->log('更新v4AssignMode失败: ' . $e->getMessage(), 'error');
                }
            } else {
                // 表单没填 API，走服务器凭据：只同步名称，其余配置照旧
                require_once APP_DIR . '/helpers/NetworkLifecycle.php';
                $credentials = \App\Helpers\NetworkLifecycle::resolveApiCredentials($this->db, ['server_id' => $serverId]);
                if ($credentials) {
                    try {
                        (new ZeroTierApi($credentials['api_url'], $credentials['api_key']))->setNetworkName($network['network_id'], $name);
                    } catch (Exception $e) {
                        $this->log('网络名称写入控制器失败: ' . $e->getMessage(), 'error');
                    }
                }
            }

            $this->log('管理员编辑网络: 网络ID: ' . $networkId . ', 网络名称: ' . $name . ', 用户ID: ' . implode(', ', $userIds) . ', 服务器ID: ' . $serverId . ', v4AssignMode: ' . ($v4AssignMode ? 'true' : 'false'));
            $this->redirect('/admin/network-detail/' . $networkId, '网络编辑成功！');
        } catch (Exception $e) {
            // 回滚事务
            $this->db->rollBack();
            $this->log('编辑网络失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/edit-network/' . $networkId, '编辑网络失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function createNetwork() {
        require_once APP_DIR . '/services/NetworkProvisionService.php';
        $csrfToken = $this->generateCsrfToken();
        $this->checkAndCreateNetworksTable($this->db);
        $servers = $this->db->fetchAll('SELECT * FROM servers WHERE role <> \'exit\' ORDER BY id DESC');
        $users = $this->db->fetchAll("SELECT id, username, role FROM users WHERE role IN ('admin', 'subadmin', 'user') ORDER BY role, id");
        $previewPool = null;
        if (!empty($servers)) {
            try {
                $provisioner = new \App\Services\NetworkProvisionService($this->db);
                $previewPool = $provisioner->previewPool((int) $servers[0]['id']);
            } catch (Exception $e) {
                $previewPool = null;
            }
        }
        include APP_DIR . '/views/admin/create_network.php';
    }
    
    public function createNetworkPost() {
        require_once APP_DIR . '/services/NetworkProvisionService.php';
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/create-network', '无效的请求', 'error');
        }

        $serverId = (int) $this->sanitize($_POST['server_id'] ?? '0');
        $name = $this->sanitize($_POST['name'] ?? '');
        $ownerUserId = (int) $this->sanitize($_POST['owner_user_id'] ?? (string) ($_SESSION['user']['id'] ?? 0));
        $durationDays = (int) $this->sanitize($_POST['duration_days'] ?? '0');

        try {
            $provisioner = new \App\Services\NetworkProvisionService($this->db);
            $ipStart = $this->sanitize($_POST['ip_start'] ?? '');
            $ipEnd = $this->sanitize($_POST['ip_end'] ?? '');
            $pool = ($ipStart !== '' && $ipEnd !== '') ? [
                'cidr' => $this->sanitize($_POST['cidr'] ?? ''),
                'ipRangeStart' => $ipStart,
                'ipRangeEnd' => $ipEnd,
            ] : null;
            $result = $provisioner->provision([
                'server_id' => $serverId,
                'name' => $name,
                'owner_user_id' => $ownerUserId > 0 ? $ownerUserId : (int) $_SESSION['user']['id'],
                'pool' => $pool,
                'duration_days' => $durationDays > 0 ? $durationDays : null,
            ]);
            $this->log('管理员开通网络: ' . $name . ' NWID=' . $result['network_id']);
            $this->redirect('/admin/network-detail/' . $result['network_db_id'], '网络开通成功');
        } catch (Exception $e) {
            $this->log('创建网络失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/create-network', '创建网络失败: ' . $e->getMessage(), 'error');
        }
    }

    public function previewPool() {
        require_once APP_DIR . '/services/NetworkProvisionService.php';
        header('Content-Type: application/json; charset=utf-8');
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['success' => false, 'message' => '无效的请求']);
            exit;
        }
        try {
            $provisioner = new \App\Services\NetworkProvisionService($this->db);
            $pool = $provisioner->previewPool((int) ($_POST['server_id'] ?? 0));
            echo json_encode(['success' => true, 'pool' => $pool]);
        } catch (Exception $e) {
            echo json_encode(['success' => false, 'message' => $e->getMessage()]);
        }
        exit;
    }

    public function checkName() {
        require_once APP_DIR . '/services/NetworkProvisionService.php';
        header('Content-Type: application/json; charset=utf-8');
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            echo json_encode(['available' => false, 'message' => '无效的请求']);
            exit;
        }
        $provisioner = new \App\Services\NetworkProvisionService($this->db);
        echo json_encode($provisioner->isNameAvailable(
            (int) ($_POST['server_id'] ?? 0),
            $this->sanitize($_POST['name'] ?? '')
        ));
        exit;
    }

    public function adoptUnassigned($id) {
        require_once APP_DIR . '/services/NetworkProvisionService.php';
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/unassigned-networks', '无效的请求', 'error');
        }
        try {
            $provisioner = new \App\Services\NetworkProvisionService($this->db);
            $result = $provisioner->adoptUnassigned((int) $id, (int) $_SESSION['user']['id']);
            $this->log('未分配网络补开通: ' . $result['network_id']);
            $this->redirect('/admin/network-detail/' . $result['network_db_id'], '补开通成功');
        } catch (Exception $e) {
            $this->redirect('/admin/unassigned-networks', '补开通失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function unassignedNetworks() {
        $csrfToken = $this->generateCsrfToken();
        $networks = $this->db->fetchAll('SELECT n.*, s.name as server_name FROM unassigned_networks n LEFT JOIN servers s ON n.server_id = s.id');
        include APP_DIR . '/views/admin/unassigned_networks.php';
    }
    
    public function assignNetwork($id) {
        // 显示分配网络页面
        $csrfToken = $this->generateCsrfToken();
        
        // 获取未分配网络信息
        $network = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [$id]);
        if (!$network) {
            $this->redirect('/admin/unassigned-networks', '网络不存在', 'error');
        }
        
        // 获取所有用户
        $users = $this->db->fetchAll('SELECT id, username, email FROM users');
        
        include APP_DIR . '/views/admin/assign_network.php';
    }
    
    public function assignNetworkPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/unassigned-networks', '无效的请求', 'error');
        }
        
        // 处理分配网络请求
        $networkId = $this->sanitize($_POST['network_id'] ?? '');
        $userId = $this->sanitize($_POST['user_id'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($userId)) {
            $this->redirect('/admin/assign-network/' . $networkId, '请填写所有字段', 'error');
        }
        
        // 分配网络
        // 获取未分配网络信息
        $network = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [$networkId]);
        if (!$network) {
            $this->redirect('/admin/unassigned-networks', '网络不存在', 'error');
        }
        
        // 检查网络ID是否已存在于networks表中
        $existingNetwork = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$network['network_id']]);
        if ($existingNetwork) {
            $this->redirect('/admin/assign-network/' . $networkId, '该网络ID已存在', 'error');
        }
        
        // 开始事务
        $this->db->beginTransaction();
        
        try {
            // 将网络从unassigned_networks表移动到networks表
            $this->db->execute('INSERT INTO networks (user_id, network_id, name, server_id, status) VALUES (?, ?, ?, ?, ?)', 
                [$userId, $network['network_id'], $network['name'], $network['server_id'], 'inactive']);
            
            // 从unassigned_networks表中删除该网络
            $this->db->execute('DELETE FROM unassigned_networks WHERE id = ?', [$networkId]);
            
            // 提交事务
            $this->db->commit();
            
            $this->log('管理员分配网络: ' . $network['name'] . ' 给用户ID: ' . $userId);
            $this->redirect('/admin/unassigned-networks', '网络分配成功！');
        } catch (Exception $e) {
            // 回滚事务
            $this->db->rollBack();
            
            $this->log('分配网络失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/assign-network/' . $networkId, '分配网络失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function ipPoolConfig($id) {
        // 显示IP池配置页面
        $csrfToken = $this->generateCsrfToken();
        
        // 获取未分配网络信息
        $network = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [$id]);
        if (!$network) {
            $this->redirect('/admin/unassigned-networks', '网络不存在', 'error');
        }
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$network['server_id']]);
        if (!$server) {
            $this->redirect('/admin/unassigned-networks', '服务器不存在', 'error');
        }
        
        include APP_DIR . '/views/admin/ip_pool_config.php';
    }
    
    public function ipPoolConfigPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/unassigned-networks', '无效的请求', 'error');
        }
        
        // 处理 IP 池配置请求
        $networkId = $this->sanitize($_POST['network_id'] ?? '');
        $cidr = $this->sanitize($_POST['cidr'] ?? '');
        $ipStart = $this->sanitize($_POST['ip_start'] ?? '');
        $ipEnd = $this->sanitize($_POST['ip_end'] ?? '');
        
        // 验证输入
        if (empty($networkId) || empty($cidr) || empty($ipStart) || empty($ipEnd)) {
            $this->redirect('/admin/ip-pool-config/' . $networkId, '请填写所有字段', 'error');
        }
        
        // 获取网络信息
        $network = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [$networkId]);
        if (!$network) {
            $this->redirect('/admin/unassigned-networks', '网络不存在', 'error');
        }
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$network['server_id']]);
        if (!$server) {
            $this->redirect('/admin/unassigned-networks', '服务器不存在', 'error');
        }
        
        // 构造 API URL
        $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'] . '/controller/network/' . $network['network_id'];
        $apiToken = $server['api_token'];
        
        // 构造 IP 池配置数据
        $postData = [
            "ipAssignmentPools" => [
                [
                    "ipRangeStart" => $ipStart,
                    "ipRangeEnd" => $ipEnd
                ]
            ],
            "routes" => [
                [
                    "target" => $cidr,
                    "via" => null
                ]
            ],
            "v4AssignMode" => ["zt" => true] // 启用 ZeroTier 自动分配 IP
        ];
        
        // 调用 API 更新该网络 ID 的 IP 池配置
        $ch = curl_init();
        curl_setopt($ch, CURLOPT_URL, $apiUrl);
        curl_setopt($ch, CURLOPT_POST, true); // 使用 POST 方法
        curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($postData));
        curl_setopt($ch, CURLOPT_HTTPHEADER, [
            "X-ZT1-Auth: {$apiToken}",
            "Content-Type: application/json"
        ]);
        curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
        curl_setopt($ch, CURLOPT_TIMEOUT, 10); // 设置超时时间
        curl_setopt($ch, CURLOPT_SSL_VERIFYPEER, false); // 禁用 SSL 验证（如果需要）
        curl_setopt($ch, CURLOPT_SSL_VERIFYHOST, false); // 禁用 SSL 验证（如果需要）
        
        // 记录请求信息
        $this->log('IP 池配置请求 - API URL: ' . $apiUrl, 'info');
        $this->log('IP 池配置请求 - API Token: ' . $apiToken, 'info');
        $this->log('IP 池配置请求 - 数据: ' . json_encode($postData), 'info');
        
        $response = curl_exec($ch);
        
        // 检查 CURL 错误
        if (curl_errno($ch)) {
            $curlError = curl_error($ch);
            $curlErrno = curl_errno($ch);
            curl_close($ch);
            $this->log('配置网络 IP 池失败 - CURL 错误: ' . $curlError . ' (错误码: ' . $curlErrno . ')', 'error');
            $this->redirect('/admin/ip-pool-config/' . $networkId, '配置失败：CURL 错误 - ' . $curlError . ' (错误码: ' . $curlErrno . ')', 'error');
        }
        
        // 获取 HTTP 状态码
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        curl_close($ch);
        
        $this->log('IP 池配置响应 - HTTP 状态码: ' . $httpCode, 'info');
        $this->log('IP 池配置响应 - 内容: ' . $response, 'info');
        
        // 检查响应是否为空
        if (empty($response)) {
            $this->log('配置网络 IP 池失败 - 空响应', 'error');
            $this->redirect('/admin/ip-pool-config/' . $networkId, '配置失败：服务器无响应 (HTTP 状态码: ' . $httpCode . ')', 'error');
        }
        
        // 处理 API 响应
        $responseData = json_decode($response, true);
        
        // 检查 JSON 解码是否成功
        if (json_last_error() !== JSON_ERROR_NONE) {
            $this->log('配置网络 IP 池失败 - JSON 解码错误: ' . json_last_error_msg(), 'error');
            $this->log('响应内容: ' . $response, 'error');
            $this->redirect('/admin/ip-pool-config/' . $networkId, '配置失败：服务器响应格式错误', 'error');
        }
        
        if (isset($responseData['id']) && $responseData['id'] == $network['network_id']) {
            $this->log('管理员配置网络 IP 池: ' . $network['name'] . ' 网络ID: ' . $network['network_id']);
            $this->redirect('/admin/unassigned-networks', '该网络ID的IP池配置添加成功');
        } else {
            $this->log('配置网络 IP 池失败: ' . ($responseData['error'] ?? '未知错误'), 'error');
            $this->log('响应内容: ' . json_encode($responseData), 'error');
            $this->redirect('/admin/ip-pool-config/' . $networkId, '配置失败：' . ($responseData['error'] ?? '未知错误'), 'error');
        }
    }
    
    public function testNetwork($id) {
        // 显示网络测试页面
        
        // 获取未分配网络信息
        $network = $this->db->fetchOne('SELECT * FROM unassigned_networks WHERE id = ?', [$id]);
        if (!$network) {
            $this->redirect('/admin/unassigned-networks', '网络不存在', 'error');
        }
        
        // 获取服务器信息
        $server = $this->db->fetchOne('SELECT * FROM servers WHERE id = ?', [$network['server_id']]);
        if (!$server) {
            $this->redirect('/admin/unassigned-networks', '服务器不存在', 'error');
        }
        
        // 构造 API URL
        $apiUrl = 'http://' . $server['ip'] . ':' . $server['port'] . '/controller/network/' . $network['network_id'];
        $apiToken = $server['api_token'];
        
        // 调用 API 测试网络是否存在
        $ch = curl_init();
        curl_setopt($ch, CURLOPT_URL, $apiUrl);
        curl_setopt($ch, CURLOPT_HTTPHEADER, [
            "X-ZT1-Auth: {$apiToken}"
        ]);
        curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
        curl_setopt($ch, CURLOPT_TIMEOUT, 10); // 设置超时时间
        $response = curl_exec($ch);
        
        // 检查 CURL 错误
        $curlError = null;
        if (curl_errno($ch)) {
            $curlError = curl_error($ch);
        }
        
        curl_close($ch);
        
        // 处理 API 响应
        $testResult = null;
        $errorMessage = null;
        
        if ($curlError) {
            $errorMessage = 'CURL 错误: ' . $curlError;
        } elseif (empty($response)) {
            $errorMessage = '服务器无响应';
        } else {
            $responseData = json_decode($response, true);
            
            if (json_last_error() !== JSON_ERROR_NONE) {
                $errorMessage = '服务器响应格式错误: ' . json_last_error_msg();
            } elseif (isset($responseData['id']) && $responseData['id'] == $network['network_id']) {
                $testResult = $responseData;
            } else {
                $errorMessage = '网络不存在或 API 调用失败';
            }
        }
        
        include APP_DIR . '/views/admin/test_network.php';
    }
    
    public function networkRoutes($id) {
        // 显示网络路由管理页面
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT n.*, u.username FROM networks n JOIN users u ON n.user_id = u.id WHERE n.id = ?', [$id]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 检查网络ID是否为空
        if (empty($network['network_id'])) {
            $_SESSION['error'] = '网络ID为空，无法加载路由列表';
            $this->redirect('/admin/network-detail/' . $id, '网络ID为空，无法加载路由列表', 'error');
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server && !empty($server['ip']) && !empty($server['port']) && !empty($server['api_token'])) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 检查API信息是否完整
        if (empty($network['api_key']) || empty($network['api_url'])) {
            $_SESSION['error'] = 'API信息不完整，无法加载路由列表';
            $this->redirect('/admin/network-detail/' . $id, 'API信息不完整，无法加载路由列表', 'error');
        }
        
        // 获取ZeroTier网络状态
        $ztStatus = null;
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取网络信息
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            $ztStatus = $networkInfo;
        } catch (Exception $e) {
            // 记录错误但不影响页面显示
            $this->log('获取网络信息失败: ' . $e->getMessage(), 'error');
        }
        
        include APP_DIR . '/views/admin/network_routes.php';
    }
    
    public function ipPools($id) {
        // 显示IP分配池管理页面
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT n.*, u.username FROM networks n JOIN users u ON n.user_id = u.id WHERE n.id = ?', [$id]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 获取ZeroTier网络状态和IP分配池
        $ztStatus = null;
        $ipAssignmentPools = [];
        if ($network['api_key'] && $network['api_url']) {
            try {
                    $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                    
                    // 获取网络信息
                    $networkInfo = $api->getNetworkInfo($network['network_id']);
                    $ztStatus = $networkInfo;
                    
                    // 获取IP分配池配置
                    if (isset($networkInfo['ipAssignmentPools'])) {
                        $ipAssignmentPools = $networkInfo['ipAssignmentPools'];
                    }
            } catch (Exception $e) {
                // 记录错误但不影响页面显示
                $this->log('获取网络信息失败: ' . $e->getMessage(), 'error');
            }
        }
        
        include APP_DIR . '/views/admin/network_ip_pools.php';
    }
    
    public function addIpPool($id) {
        // 处理添加IP分配池请求
        
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '无效的请求', 'error');
        }
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 验证网络是否有API信息
        if (!$network['api_key'] || !$network['api_url']) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '网络未分配到服务器，无法配置IP分配池', 'error');
        }
        
        // 获取表单数据
        $ipStart = trim($this->sanitize($_POST['ip_start'] ?? ''));
        $ipEnd = trim($this->sanitize($_POST['ip_end'] ?? ''));
        $cidr = trim($this->sanitize($_POST['cidr'] ?? ''));
        $autoAddRoute = isset($_POST['auto_add_route']);
        $enableV4Assign = isset($_POST['enable_v4_assign']);
        
        // 验证输入
        if (empty($ipStart) || empty($ipEnd)) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '请填写 IP 池起始与结束地址', 'error');
        }

        if (!$this->isValidIpv4($ipStart) || !$this->isValidIpv4($ipEnd)) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', 'IP 地址格式无效，请输入合法的 IPv4 地址', 'error');
        }

        if (ip2long($ipStart) > ip2long($ipEnd)) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '起始 IP 不能大于结束 IP', 'error');
        }

        if ($cidr === '') {
            $cidr = $this->deriveCidrFromIp($ipStart);
        }

        if (!$this->isValidCidr($cidr)) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', 'CIDR 网段格式无效，示例：10.147.18.0/24', 'error');
        }

        if (!$this->ipInCidr($ipStart, $cidr) || !$this->ipInCidr($ipEnd, $cidr)) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', 'IP 池范围必须位于 CIDR 网段内', 'error');
        }
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取当前网络信息
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 确保ipAssignmentPools字段存在
            if (!isset($networkInfo['ipAssignmentPools'])) {
                $networkInfo['ipAssignmentPools'] = [];
            }

            foreach ($networkInfo['ipAssignmentPools'] as $pool) {
                if (($pool['ipRangeStart'] ?? '') === $ipStart && ($pool['ipRangeEnd'] ?? '') === $ipEnd) {
                    $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '该 IP 分配池已存在', 'error');
                }
            }
            
            // 添加新的IP分配池
            $networkInfo['ipAssignmentPools'][] = [
                'ipRangeStart' => $ipStart,
                'ipRangeEnd' => $ipEnd
            ];

            if ($autoAddRoute) {
                if (!isset($networkInfo['routes']) || !is_array($networkInfo['routes'])) {
                    $networkInfo['routes'] = [];
                }

                $routeExists = false;
                foreach ($networkInfo['routes'] as $route) {
                    if (($route['target'] ?? '') === $cidr) {
                        $routeExists = true;
                        break;
                    }
                }

                if (!$routeExists) {
                    $networkInfo['routes'][] = [
                        'target' => $cidr,
                        'via' => null,
                    ];
                }
            }

            if ($enableV4Assign) {
                $networkInfo['v4AssignMode'] = ['zt' => true];
            }
            
            // 调用API更新网络配置
            $api->updateNetwork($network['network_id'], $networkInfo);
            
            $this->log('管理员添加IP分配池: 网络ID: ' . $network['id'] . ', CIDR: ' . $cidr . ', 起始IP: ' . $ipStart . ', 结束IP: ' . $ipEnd);
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', 'IP 分配池添加成功');
        } catch (Exception $e) {
            $this->log('添加IP分配池失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '添加IP分配池失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function deleteIpPool($id, $poolStart, $poolEnd) {
        // 处理删除IP分配池请求
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 验证网络是否有API信息
        if (!$network['api_key'] || !$network['api_url']) {
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '网络未分配到服务器，无法配置IP分配池', 'error');
        }
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取当前网络信息
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 确保ipAssignmentPools字段存在
            if (!isset($networkInfo['ipAssignmentPools'])) {
                $networkInfo['ipAssignmentPools'] = [];
            }
            
            // 过滤掉要删除的IP分配池
            $newPools = [];
            foreach ($networkInfo['ipAssignmentPools'] as $pool) {
                if ($pool['ipRangeStart'] !== $poolStart || $pool['ipRangeEnd'] !== $poolEnd) {
                    $newPools[] = $pool;
                }
            }
            
            // 更新IP分配池
            $networkInfo['ipAssignmentPools'] = $newPools;
            
            // 调用API更新网络配置
            $api->updateNetwork($network['network_id'], $networkInfo);
            
            $this->log('管理员删除IP分配池: 网络ID: ' . $network['id'] . ', 起始IP: ' . $poolStart . ', 结束IP: ' . $poolEnd);
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', 'IP分配池删除成功！');
        } catch (Exception $e) {
            $this->log('删除IP分配池失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/network-detail/' . $id . '/ip-pools', '删除IP分配池失败: ' . $e->getMessage(), 'error');
        }
    }
    
    /**
     * 获取网络路由列表（API）
     * @param int $id 网络ID
     */
    public function getNetworkRoutes($id) {
        header('Content-Type: application/json; charset=utf-8');
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            http_response_code(404);
            echo json_encode(['error' => '网络不存在']);
            return;
        }
        
        // 检查网络ID是否为空
        if (empty($network['network_id'])) {
            http_response_code(400);
            echo json_encode(['error' => '网络ID为空，无法加载路由列表']);
            return;
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server && !empty($server['ip']) && !empty($server['port']) && !empty($server['api_token'])) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 检查API信息是否完整
        if (empty($network['api_key']) || empty($network['api_url'])) {
            http_response_code(400);
            echo json_encode(['error' => 'API信息不完整，无法加载路由列表']);
            return;
        }
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取网络信息
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 获取路由列表
            $routes = isset($networkInfo['routes']) ? $networkInfo['routes'] : [];
            
            http_response_code(200);
            echo json_encode(['routes' => $routes]);
        } catch (Exception $e) {
            $this->log('获取网络路由失败: ' . $e->getMessage(), 'error');
            http_response_code(500);
            echo json_encode(['error' => '获取网络路由失败: ' . $e->getMessage()]);
        }
    }
    
    /**
     * 添加网络路由（API）
     * @param int $id 网络ID
     */
    public function addNetworkRoute($id) {
        header('Content-Type: application/json; charset=utf-8');
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            http_response_code(404);
            echo json_encode(['error' => '网络不存在']);
            return;
        }
        
        // 检查网络ID是否为空
        if (empty($network['network_id'])) {
            http_response_code(400);
            echo json_encode(['error' => '网络ID为空，无法添加路由']);
            return;
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server && !empty($server['ip']) && !empty($server['port']) && !empty($server['api_token'])) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 检查API信息是否完整
        if (empty($network['api_key']) || empty($network['api_url'])) {
            http_response_code(400);
            echo json_encode(['error' => 'API信息不完整，无法添加路由']);
            return;
        }
        
        // 获取POST数据
        $data = json_decode(file_get_contents('php://input'), true);
        if (!isset($data['target'])) {
            http_response_code(400);
            echo json_encode(['error' => '缺少目标网段']);
            return;
        }
        
        $target = $data['target'];
        $via = isset($data['via']) ? $data['via'] : null;
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取当前网络信息
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 确保routes字段存在
            if (!isset($networkInfo['routes'])) {
                $networkInfo['routes'] = [];
            }
            
            // 检查路由是否已存在
            $routeExists = false;
            foreach ($networkInfo['routes'] as $route) {
                if ($route['target'] === $target) {
                    $routeExists = true;
                    break;
                }
            }
            
            if ($routeExists) {
                http_response_code(400);
                echo json_encode(['error' => '路由目标网段已存在']);
                return;
            }
            
            // 添加新路由
            $networkInfo['routes'][] = [
                'target' => $target,
                'via' => $via
            ];
            
            // 调用API更新网络配置
            $updatedNetwork = $api->updateNetwork($network['network_id'], $networkInfo);
            
            $this->log('管理员添加路由: 网络ID: ' . $network['id'] . ', 目标: ' . $target . ', 网关: ' . ($via ?? '本地网段'));
            http_response_code(200);
            echo json_encode(['routes' => $updatedNetwork['routes']]);
        } catch (Exception $e) {
            $this->log('添加路由失败: ' . $e->getMessage(), 'error');
            http_response_code(500);
            echo json_encode(['error' => '添加路由失败: ' . $e->getMessage()]);
        }
    }
    
    /**
     * 删除网络路由（API）
     * @param int $id 网络ID
     */
    public function networkNotification($id) {
        // 生成CSRF令牌
        $csrfToken = $this->generateCsrfToken();
        
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            $this->redirect('/admin/networks', '网络不存在', 'error');
        }
        
        // 获取网络的通知配置
        $notifications = $this->db->fetchAll('SELECT * FROM network_notifications WHERE network_id = ?', [$id]);
        
        include APP_DIR . '/views/admin/network_notification.php';
    }
    
    public function networkNotificationPost() {
        // 验证CSRF令牌
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/networks', '无效的请求', 'error');
        }
        
        // 处理通知配置请求
        $networkId = $this->sanitize($_POST['network_id'] ?? '');
        $notificationType = $this->sanitize($_POST['notification_type'] ?? '');
        $webhookUrl = $this->sanitize($_POST['webhook_url'] ?? '');
        $isEnabled = isset($_POST['is_enabled']) ? 1 : 0;
        $notifyOnJoin = isset($_POST['notify_on_join']) ? 1 : 0;
        $notifyOnLeave = isset($_POST['notify_on_leave']) ? 1 : 0;
        $notifyOnOnline = isset($_POST['notify_on_online']) ? 1 : 0;
        $notifyOnOffline = isset($_POST['notify_on_offline']) ? 1 : 0;
        $notifyOnAuthorization = isset($_POST['notify_on_authorization']) ? 1 : 0;
        $notifyOnRouter = isset($_POST['notify_on_router']) ? 1 : 0;
        $notifyOnExpiry = isset($_POST['notify_on_expiry']) ? 1 : 0;
        
        // 验证输入
        if (empty($networkId) || empty($notificationType)) {
            $this->redirect('/admin/network-notification/' . $networkId, '请填写所有字段', 'error');
        }
        
        // 只支持企业微信通知
        if ($notificationType !== 'wecom') {
            $this->redirect('/admin/network-notification/' . $networkId, '只支持企业微信通知', 'error');
        }
        
        // 对于企业微信通知，必须填写 Webhook URL
        if (empty($webhookUrl)) {
            $this->redirect('/admin/network-notification/' . $networkId, '企业微信通知请填写 Webhook URL', 'error');
        }
        
        // 检查是否已存在相同类型的通知配置
        $existingNotification = $this->db->fetchOne('SELECT * FROM network_notifications WHERE network_id = ? AND notification_type = ?', [$networkId, $notificationType]);
        
        try {
            if ($existingNotification) {
                // 更新现有配置
                $this->db->execute('UPDATE network_notifications SET webhook_url = ?, is_enabled = ?, notify_on_join = ?, notify_on_leave = ?, notify_on_online = ?, notify_on_offline = ?, notify_on_authorization = ?, notify_on_router = ?, notify_on_expiry = ? WHERE id = ?', 
                    [$webhookUrl, $isEnabled, $notifyOnJoin, $notifyOnLeave, $notifyOnOnline, $notifyOnOffline, $notifyOnAuthorization, $notifyOnRouter, $notifyOnExpiry, $existingNotification['id']]);
            } else {
                // 添加新配置
                $this->db->execute('INSERT INTO network_notifications (network_id, notification_type, webhook_url, is_enabled, notify_on_join, notify_on_leave, notify_on_online, notify_on_offline, notify_on_authorization, notify_on_router, notify_on_expiry) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)', 
                    [$networkId, $notificationType, $webhookUrl, $isEnabled, $notifyOnJoin, $notifyOnLeave, $notifyOnOnline, $notifyOnOffline, $notifyOnAuthorization, $notifyOnRouter, $notifyOnExpiry]);
            }
            
            $this->log('管理员配置网络通知: 网络ID: ' . $networkId . ', 通知类型: ' . $notificationType);
            $this->redirect('/admin/network-notification/' . $networkId, '通知配置保存成功！');
        } catch (Exception $e) {
            $this->log('配置网络通知失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/network-notification/' . $networkId, '配置通知失败: ' . $e->getMessage(), 'error');
        }
    }
    
    public function deleteNetworkRoute($id) {
        header('Content-Type: application/json; charset=utf-8');
        // 获取网络详情
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id]);
        
        if (!$network) {
            http_response_code(404);
            echo json_encode(['error' => '网络不存在']);
            return;
        }
        
        // 检查网络ID是否为空
        if (empty($network['network_id'])) {
            http_response_code(400);
            echo json_encode(['error' => '网络ID为空，无法删除路由']);
            return;
        }
        
        // 如果网络的API URL或API密钥未设置，但有服务器ID，则从服务器管理中读取
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server && !empty($server['ip']) && !empty($server['port']) && !empty($server['api_token'])) {
                // 构建API URL并设置API密钥
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        
        // 检查API信息是否完整
        if (empty($network['api_key']) || empty($network['api_url'])) {
            http_response_code(400);
            echo json_encode(['error' => 'API信息不完整，无法删除路由']);
            return;
        }
        
        // 获取POST数据
        $data = json_decode(file_get_contents('php://input'), true);
        if (!isset($data['target'])) {
            http_response_code(400);
            echo json_encode(['error' => '缺少目标网段']);
            return;
        }
        
        $target = $data['target'];
        
        try {
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            $routes=\App\Services\NetworkRouteService::remove($api,$network['network_id'],$target);

            $this->log('管理员删除路由: 网络ID: ' . $network['id'] . ', 目标: ' . $target);
            http_response_code(200);
            echo json_encode(['routes' => $routes]);
        } catch (\InvalidArgumentException $e) {
            http_response_code(400);echo json_encode(['error'=>$e->getMessage()]);
        } catch (Exception $e) {
            $this->log('删除路由失败: ' . $e->getMessage(), 'error');
            http_response_code(500);
            echo json_encode(['error' => '删除路由失败: ' . $e->getMessage()]);
        }
    }

    private function isValidIpv4($ip) {
        return filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) !== false;
    }

    private function isValidCidr($cidr) {
        if (!preg_match('#^(\d{1,3}\.){3}\d{1,3}/(\d{1,2})$#', $cidr, $matches)) {
            return false;
        }

        $prefix = (int) $matches[2];
        if ($prefix < 8 || $prefix > 30) {
            return false;
        }

        $subnet = $matches[1];
        return $this->isValidIpv4($subnet);
    }

    private function ipInCidr($ip, $cidr) {
        if (!$this->isValidIpv4($ip) || !$this->isValidCidr($cidr)) {
            return false;
        }

        list($subnet, $prefix) = explode('/', $cidr, 2);
        $prefix = (int) $prefix;
        $ipLong = ip2long($ip);
        $subnetLong = ip2long($subnet);

        if ($ipLong === false || $subnetLong === false) {
            return false;
        }

        $mask = -1 << (32 - $prefix);
        return ($ipLong & $mask) === ($subnetLong & $mask);
    }

    private function deriveCidrFromIp($ip) {
        $parts = explode('.', $ip);
        return $parts[0] . '.' . $parts[1] . '.' . $parts[2] . '.0/24';
    }
}
