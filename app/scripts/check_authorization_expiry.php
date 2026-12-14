<?php
// 授权到期检查脚本

// 定义常量
define('ROOT_DIR', dirname(dirname(__DIR__)));
define('APP_DIR', ROOT_DIR . '/app');
// 数据库目录在根目录下，不是在 app 目录下

// 引入必要的文件
require_once ROOT_DIR . '/db/Connection.php';
require APP_DIR . '/common/helpers/ZeroTierApi.php';
require APP_DIR . '/common/helpers/Security.php';

use App\Helpers\Security;
use App\Helpers\ZeroTierApi;

// 检查授权到期
function checkAuthorizationExpiry() {
    try {
        // 连接数据库
        $db = Connection::getInstance();
        
        // 获取当前时间
        $now = date('Y-m-d H:i:s');
        
        // 查询所有授权状态为已授权且到期时间小于当前时间的成员
        $expiredMembers = $db->fetchAll('SELECT * FROM network_members WHERE authorization_status = 1 AND expiry_at IS NOT NULL AND expiry_at < ?', [$now]);
        
        if (empty($expiredMembers)) {
            Security::log('没有到期的授权', 'info');
            return;
        }
        
        Security::log('发现 ' . count($expiredMembers) . ' 个到期的授权', 'info');
        
        // 处理每个到期的成员
        foreach ($expiredMembers as $member) {
            try {
                // 获取网络信息
                $network = $db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$member['network_id']]);
                
                if (!$network) {
                    Security::log('网络不存在: ' . $member['network_id'], 'error');
                    continue;
                }
                
                // 检查API配置
                if (!$network['api_url'] || !$network['api_key']) {
                    Security::log('网络API配置不完整: ' . $member['network_id'], 'error');
                    continue;
                }
                
                // 调用API取消授权
                $api = new ZeroTierApi($network['api_url'], $network['api_key']);
                $api->deauthorizeMember($network['network_id'], $member['member_id']);
                
                // 更新数据库
                $db->execute('UPDATE network_members SET authorization_status = 0 WHERE network_id = ? AND member_id = ?', [$member['network_id'], $member['member_id']]);
                
                Security::log('取消授权成功: 网络ID=' . $member['network_id'] . ', 成员ID=' . $member['member_id'], 'info');
            } catch (Exception $e) {
                Security::log('取消授权失败: ' . $e->getMessage(), 'error');
            }
        }
        
        Security::log('授权到期检查完成', 'info');
    } catch (Exception $e) {
        Security::log('检查授权到期失败: ' . $e->getMessage(), 'error');
    }
}

// 执行检查
checkAuthorizationExpiry();
echo '授权到期检查完成';
?>