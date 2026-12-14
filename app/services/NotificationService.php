<?php
// 通知服务类

class NotificationService {
    /**
     * 发送企业微信通知
     * @param string $webhookUrl 企业微信Webhook URL
     * @param string $title 通知标题
     * @param string $content 通知内容
     * @return bool 是否发送成功
     */
    public static function sendWecomNotification($webhookUrl, $title, $content) {
        if (empty($webhookUrl)) {
            return false;
        }
        
        $data = [
            "msgtype" => "markdown",
            "markdown" => [
                "content" => "## {$title}\n{$content}"
            ]
        ];
        
        return self::sendHttpRequest($webhookUrl, $data);
    }
    
    /**
     * 发送HTTP请求
     * @param string $url 请求URL
     * @param array $data 请求数据
     * @return bool 是否请求成功
     */
    private static function sendHttpRequest($url, $data) {
        $ch = curl_init($url);
        curl_setopt($ch, CURLOPT_POST, true);
        curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($data));
        curl_setopt($ch, CURLOPT_HTTPHEADER, [
            'Content-Type: application/json'
        ]);
        curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
        curl_setopt($ch, CURLOPT_TIMEOUT, 10);
        
        $response = curl_exec($ch);
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        curl_close($ch);
        
        return $httpCode == 200;
    }
    
    /**
     * 按网络发送通知，只发给勾选了对应事件的配置
     * @param int $networkId 网络ID（networks.id）
     * @param string $flag 事件开关字段，如 notify_on_router
     * @return int 发送成功的条数
     */
    public static function sendToNetwork($networkId, $flag, $title, $content) {
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $notifications = $db->fetchAll('SELECT * FROM network_notifications WHERE network_id = ? AND is_enabled = 1', [$networkId]) ?: [];
        $sent = 0;
        foreach ($notifications as $notification) {
            if (empty($notification[$flag])) {
                continue;
            }
            if ($notification['notification_type'] === 'wecom' && self::sendWecomNotification($notification['webhook_url'], $title, $content)) {
                $sent++;
            }
        }
        return $sent;
    }

    /**
     * 发送网络成员状态变更通知
     * @param int $networkId 网络ID
     * @param string $memberId 成员ID
     * @param string $memberName 成员名称
     * @param string $eventType 事件类型：join, leave, online, offline, authorization
     * @param string $status 状态描述
     */
    public static function sendMemberStatusNotification($networkId, $memberId, $memberName, $eventType, $status) {
        // 获取网络信息
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $network = $db->fetchOne('SELECT name FROM networks WHERE id = ?', [$networkId]);
        if (!$network) {
            return;
        }
        
        // 获取网络的通知配置
        $notifications = $db->fetchAll('SELECT * FROM network_notifications WHERE network_id = ? AND is_enabled = 1', [$networkId]);
        if (empty($notifications)) {
            return;
        }
        
        // 构建通知内容
        $title = "网络成员状态变更通知";
        $content = "**网络名称**: {$network['name']}\n";
        $content .= "**成员名称**: {$memberName}\n";
        $content .= "**成员ID**: {$memberId}\n";
        $content .= "**事件类型**: " . self::getEventTypeText($eventType) . "\n";
        $content .= "**状态**: {$status}\n";
        $content .= "**时间**: " . date('Y-m-d H:i:s') . "\n";
        
        // 发送通知
        foreach ($notifications as $notification) {
            // 检查是否需要发送该类型的通知
            if (!self::shouldSendNotification($notification, $eventType)) {
                continue;
            }
            
            if ($notification['notification_type'] === 'wecom') {
                self::sendWecomNotification($notification['webhook_url'], $title, $content);
            }
        }
    }
    
    /**
     * 获取事件类型文本
     * @param string $eventType 事件类型
     * @return string 事件类型文本
     */
    private static function getEventTypeText($eventType) {
        switch ($eventType) {
            case 'join':
                return '新成员加入';
            case 'leave':
                return '成员离开';
            case 'online':
                return '用户上线';
            case 'offline':
                return '用户离线';
            case 'authorization':
                return '授权状态变更';
            default:
                return $eventType;
        }
    }
    
    /**
     * 检查是否需要发送该类型的通知
     * @param array $notification 通知配置
     * @param string $eventType 事件类型
     * @return bool 是否需要发送
     */
    private static function shouldSendNotification($notification, $eventType) {
        switch ($eventType) {
            case 'join':
                return $notification['notify_on_join'];
            case 'leave':
                return $notification['notify_on_leave'];
            case 'online':
                return $notification['notify_on_online'];
            case 'offline':
                return $notification['notify_on_offline'];
            case 'authorization':
                return $notification['notify_on_authorization'];
            default:
                return false;
        }
    }
}