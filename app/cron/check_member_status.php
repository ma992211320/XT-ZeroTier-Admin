<?php
// 检查网络成员状态并发送通知

// 设置应用目录常量
define('ROOT_DIR', dirname(dirname(__DIR__)));
define('APP_DIR', dirname(__DIR__));
define('DB_DIR', APP_DIR . '/../db');

// 引入必要的文件
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/services/NotificationService.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
// 使用命名空间
use App\Helpers\ZeroTierApi;

// 获取所有网络
$db = Connection::getInstance();
$networks = $db->fetchAll('SELECT * FROM networks WHERE api_key IS NOT NULL AND api_url IS NOT NULL');

// 存储上次在线状态
$lastStatus = [];

// 尝试读取上次状态
$statusFile = APP_DIR . '/../logs/member_status.json';
if (file_exists($statusFile)) {
    $lastStatus = json_decode(file_get_contents($statusFile), true);
}

// 检查每个网络的成员状态
foreach ($networks as $network) {
    try {
        // 创建 ZeroTier API 实例
        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
        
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

echo '检查完成';
?>