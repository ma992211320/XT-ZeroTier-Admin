<?php
// 监控网络状态并记录变化

// 定义常量
define('ROOT_DIR', __DIR__ . '/../../');
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');

// 自动加载器
require ROOT_DIR . '/vendor/autoload.php';

// 加载配置
$config = require ROOT_DIR . '/config/app.php';

// 连接数据库
require_once DB_DIR . '/Connection.php';
$db = Connection::getInstance();

// 获取所有网络
$networks = $db->fetchAll('SELECT * FROM networks');

// 监控每个网络
foreach ($networks as $network) {
    if ($network['api_key'] && $network['api_url']) {
        try {
            require APP_DIR . '/common/helpers/ZeroTierApi.php';
            $api = new ZeroTierApi($network['api_url'], $network['api_key']);
            
            // 获取网络状态
            $status = $api->getStatus();
            $networkInfo = $api->getNetworkInfo($network['network_id']);
            
            // 获取成员列表
            $members = $api->getMembers($network['network_id']);
            
            // 记录状态
            $statusData = [
                'network_id' => $network['id'],
                'status' => json_encode([
                    'controller_status' => $status,
                    'network_info' => $networkInfo,
                    'members' => $members,
                    'timestamp' => date('Y-m-d H:i:s')
                ])
            ];
            
            // 检查是否已存在状态记录
            $existingStatus = $db->fetchOne('SELECT * FROM network_status WHERE network_id = ?', [$network['id']]);
            
            if ($existingStatus) {
                // 更新状态
                $db->execute('UPDATE network_status SET status = ?, updated_at = ? WHERE id = ?', 
                    [$statusData['status'], date('Y-m-d H:i:s'), $existingStatus['id']]);
            } else {
                // 插入新状态
                $db->execute('INSERT INTO network_status (network_id, status, created_at, updated_at) VALUES (?, ?, ?, ?)', 
                    [$statusData['network_id'], $statusData['status'], date('Y-m-d H:i:s'), date('Y-m-d H:i:s')]);
            }
            
            // 记录日志
            $logMessage = "Network status updated: {$network['name']} (ID: {$network['network_id']})";
            file_put_contents(ROOT_DIR . '/logs/network_status.log', date('Y-m-d H:i:s') . ' ' . $logMessage . "\n", FILE_APPEND);
            
        } catch (Exception $e) {
            // 记录错误
            $errorMessage = "Error monitoring network {$network['name']}: " . $e->getMessage();
            file_put_contents(ROOT_DIR . '/logs/network_status_error.log', date('Y-m-d H:i:s') . ' ' . $errorMessage . "\n", FILE_APPEND);
        }
    }
}

echo "Network status monitoring completed.\n";
?>