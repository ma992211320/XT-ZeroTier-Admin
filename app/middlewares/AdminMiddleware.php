<?php
// 管理员中间件
class AdminMiddleware {
    public function handle() {
        // 检查用户是否登录
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            return false;
        }
        
        // 检查用户是否为管理员
        if ($_SESSION['user']['role'] !== 'admin') {
            $_SESSION['error'] = '没有权限访问此页面';
            header('Location: /');
            return false;
        }
        
        return true;
    }
}
