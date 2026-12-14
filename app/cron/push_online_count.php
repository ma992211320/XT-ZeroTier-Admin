<?php
// 推送网络在线人数通知

// 设置应用目录常量
define('ROOT_DIR', dirname(dirname(__DIR__)));
define('APP_DIR', dirname(__DIR__));
define('DB_DIR', APP_DIR . '/../db');

// 引入必要的文件
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/services/NotificationService.php';
// 引入 ZeroTierApi 类
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
// 使用命名空间
use App\Helpers\ZeroTierApi;

// 获取所有网络
$db = Connection::getInstance();
$networks = $db->fetchAll('SELECT * FROM networks WHERE api_key IS NOT NULL AND api_url IS NOT NULL');

$totalOnline = 0;
$networkStats = [];

// 检查每个网络的在线人数
foreach ($networks as $network) {
    try {
        // 创建 ZeroTier API 实例
        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
        
        // 获取网络成员
        $members = $api->getMembers($network['network_id']);
        
        // 计算在线人数
        $onlineCount = 0;
        foreach ($members as $member) {
            if (isset($member['online']) && $member['online']) {
                $onlineCount++;
            }
        }
        
        $totalOnline += $onlineCount;
        $networkStats[] = [
            'name' => $network['name'],
            'online' => $onlineCount,
            'total' => count($members)
        ];
    } catch (Exception $e) {
        // 记录错误但继续处理其他网络
        error_log('获取网络在线人数失败: ' . $e->getMessage());
    }
}

// 构建通知内容
$title = '网络在线人数统计';
$content = "**总在线人数**: {$totalOnline}\n\n";

foreach ($networkStats as $stat) {
    $content .= "**网络**: {$stat['name']}\n";
    $content .= "**在线人数**: {$stat['online']}/{$stat['total']}\n\n";
}

$content .= "**统计时间**: " . date('Y-m-d H:i:s') . "\n";

// 获取所有启用的通知配置
$notifications = $db->fetchAll('SELECT * FROM network_notifications WHERE is_enabled = 1');

// 发送通知
foreach ($notifications as $notification) {
    if ($notification['notification_type'] === 'wecom') {
        NotificationService::sendWecomNotification(
            $notification['webhook_url'],
            $title,
            $content
        );
    }
}

echo "发送通知成功，总在线人数: {$totalOnline}\n";
?>