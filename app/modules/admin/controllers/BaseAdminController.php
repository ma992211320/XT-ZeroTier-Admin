<?php
// 基础管理员控制器抽象类
require APP_DIR . '/common/helpers/ZeroTierApi.php';
require APP_DIR . '/common/helpers/Security.php';

use App\Helpers\ZeroTierApi;
use App\Helpers\Security;

abstract class BaseAdminController {
    protected $db;
    
    public function __construct() {
        // 初始化数据库连接
        $this->initDatabase();
    }
    
    /**
     * 初始化数据库连接
     */
    protected function initDatabase() {
        require_once DB_DIR . '/Connection.php';
        $this->db = Connection::getInstance();
    }
    
    /**
     * 生成CSRF令牌
     * @return string CSRF令牌
     */
    protected function generateCsrfToken() {
        return Security::generateCsrfToken();
    }
    
    /**
     * 验证CSRF令牌
     * @param string $token CSRF令牌
     * @return bool 是否有效
     */
    protected function verifyCsrfToken($token) {
        return Security::verifyCsrfToken($token);
    }
    
    /**
     * 清理输入数据
     * @param mixed $input 输入数据
     * @return mixed 清理后的数据
     */
    protected function sanitize($input) {
        return Security::sanitize($input);
    }
    
    /**
     * 记录日志
     * @param string $message 日志信息
     * @param string $level 日志级别
     */
    protected function log($message, $level = 'info') {
        Security::log($message, $level);
    }
    
    /**
     * 检查并添加用户表缺失字段
     * @param object $db 数据库连接
     */
    protected function checkAndAddUserFields($db) {
        // 检查并添加缺失的字段
        $fields = [
            'name' => 'VARCHAR(255) DEFAULT NULL',
            'phone' => 'VARCHAR(50) DEFAULT NULL',
            'created_at' => 'DATETIME DEFAULT CURRENT_TIMESTAMP',
            'updated_at' => 'DATETIME DEFAULT NULL'
        ];
        
        foreach ($fields as $field => $type) {
            try {
                // 直接尝试添加字段，如果字段已存在会抛出异常
                $db->execute("ALTER TABLE users ADD COLUMN $field $type");
            } catch (Exception $e) {
                // 忽略错误，继续执行
            }
        }
        
        // 更新现有记录的 created_at 和 updated_at 字段
        try {
            $db->execute('UPDATE users SET created_at = NOW() WHERE created_at IS NULL');
            $db->execute('UPDATE users SET updated_at = created_at WHERE updated_at IS NULL');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
    }
    
    /**
     * 检查并创建服务器表
     * @param object $db 数据库连接
     */
    protected function checkAndCreateServersTable($db) {
        // 检查并创建servers表
        try {
            $db->execute('CREATE TABLE IF NOT EXISTS servers (
                id INT AUTO_INCREMENT PRIMARY KEY,
                name VARCHAR(255) NOT NULL,
                ip VARCHAR(100) NOT NULL,
                port INT NOT NULL,
                api_token VARCHAR(255) NOT NULL,
                remark TEXT DEFAULT NULL,
                status VARCHAR(20) DEFAULT "inactive",
                created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
                updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
            )');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
        
        // 检查并添加缺失的字段
        try {
            $db->execute('ALTER TABLE servers ADD COLUMN api_token VARCHAR(255) NOT NULL');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
        
        try {
            $db->execute('ALTER TABLE servers ADD COLUMN remark TEXT DEFAULT NULL');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
        
        // 尝试删除type字段（如果存在）
        try {
            $db->execute('ALTER TABLE servers DROP COLUMN type');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
    }
    
    /**
     * 检查并创建网络表
     * @param object $db 数据库连接
     */
    protected function checkAndCreateNetworksTable($db) {
        // 检查并创建networks表
        try {
            $db->execute('CREATE TABLE IF NOT EXISTS networks (
                id INT AUTO_INCREMENT PRIMARY KEY,
                network_id VARCHAR(255) NOT NULL UNIQUE,
                name VARCHAR(255) NOT NULL,
                server_id INT NOT NULL,
                created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
                FOREIGN KEY (server_id) REFERENCES servers(id) ON DELETE CASCADE
            )');
        } catch (Exception $e) {
            // 忽略错误，继续执行
        }
    }
    
    /**
     * 检查用户是否登录
     */
    protected function checkLogin() {
        if (!isset($_SESSION['user']) || $_SESSION['user']['role'] !== 'admin') {
            $_SESSION['error'] = '请先登录管理员账户';
            header('Location: /login');
            exit;
        }
    }
    
    /**
     * 重定向到指定URL
     * @param string $url 目标URL
     * @param string $message 提示信息
     * @param string $type 信息类型 (success/error)
     */
    protected function redirect($url, $message = '', $type = 'success') {
        if ($message) {
            $_SESSION[$type] = $message;
        }
        header('Location: ' . $url);
        exit;
    }
}