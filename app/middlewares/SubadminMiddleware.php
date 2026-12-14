<?php
require_once __DIR__ . '/AuthMiddleware.php';

class SubadminMiddleware extends AuthMiddleware {
    public function handle() {
        if (!parent::handle()) { return false; }
        if (!in_array($_SESSION['user']['role'] ?? '', ['admin', 'subadmin'], true)) {
            http_response_code(403);
            echo '没有权限访问此页面';
            return false;
        }
        return true;
    }
}
