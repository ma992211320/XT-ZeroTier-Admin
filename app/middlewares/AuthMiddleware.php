<?php
// 认证中间件
class AuthMiddleware {
    public function handle() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = $_SESSION['error'] ?? '请先登录';
            header('Location: /login');
            return false;
        }
        return true;
    }
}
