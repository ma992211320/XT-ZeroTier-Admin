<?php
// 安全助手类
namespace App\Helpers;

if (!class_exists('App\Helpers\Security')) {
    class Security {
    // 输入验证和过滤
    public static function sanitize($input) {
        if (is_array($input)) {
            foreach ($input as $key => $value) {
                $input[$key] = self::sanitize($value);
            }
            return $input;
        } else {
            return htmlspecialchars(stripslashes(trim($input)));
        }
    }
    
    // 防SQL注入
    public static function escape($input) {
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $pdo = $db->getPdo();
        return $pdo->quote($input);
    }
    
    // 生成密码哈希
    public static function hashPassword($password) {
        return password_hash($password, PASSWORD_DEFAULT);
    }
    
    // 验证密码
    public static function verifyPassword($password, $hash) {
        return password_verify($password, $hash);
    }
    
    // 生成随机令牌
    public static function generateToken($length = 32) {
        return bin2hex(random_bytes($length));
    }
    
    // 验证CSRF令牌
    public static function verifyCsrfToken($token) {
        return !empty($_SESSION['csrf_token']) && $token === $_SESSION['csrf_token'];
    }
    
    // 生成CSRF令牌
    public static function generateCsrfToken() {
        if (!isset($_SESSION['csrf_token']) || empty($_SESSION['csrf_token'])) {
            $_SESSION['csrf_token'] = self::generateToken();
        }
        return $_SESSION['csrf_token'];
    }
    
    // 记录日志
    public static function log($message, $level = 'info') {
        $logFile = ROOT_DIR . '/logs/' . date('Y-m-d') . '.log';
        $logDir = dirname($logFile);
        
        if (!is_dir($logDir)) {
            @mkdir($logDir, 0755, true);
        }
        
        $logMessage = date('Y-m-d H:i:s') . ' [' . strtoupper($level) . '] ' . $message . "\n";
        @file_put_contents($logFile, $logMessage, FILE_APPEND);
    }
    
    // 处理异常
    public static function handleException($exception) {
        self::log('Exception: ' . $exception->getMessage(), 'error');
        if (isset($GLOBALS['config']) && $GLOBALS['config']['debug']) {
            echo 'Error: ' . $exception->getMessage();
        } else {
            header('Location: /error/500');
        }
    }
}
}
