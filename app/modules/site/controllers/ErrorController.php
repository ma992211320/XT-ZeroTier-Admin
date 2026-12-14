<?php
// 错误控制器
if (!class_exists('ErrorController')) {
    class ErrorController {
    public function notFound() {
        // 显示404页面
        http_response_code(404);
        include APP_DIR . '/modules/site/views/error/404.php';
    }
}
}
