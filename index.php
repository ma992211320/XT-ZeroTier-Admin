<?php
// 系统入口文件

// 定义常量
define('ROOT_DIR', __DIR__);
define('APP_DIR', ROOT_DIR . '/app');
define('PUBLIC_DIR', ROOT_DIR . '/public');
define('CONFIG_DIR', ROOT_DIR . '/config');
define('ROUTES_DIR', ROOT_DIR . '/routes');
define('DB_DIR', ROOT_DIR . '/db');

// 自动加载器
require ROOT_DIR . '/vendor/autoload.php';

// 加载配置
$config = require CONFIG_DIR . '/app.php';

// 高频服务器心跳使用独立密钥，不创建或锁定浏览器会话。
$clashctlAgentRequest = ($_SERVER['REQUEST_METHOD'] ?? '') === 'POST'
    && parse_url($_SERVER['REQUEST_URI'] ?? '', PHP_URL_PATH) === '/api/server-agent/clashctl';
$subscriptionPath = parse_url($_SERVER['REQUEST_URI'] ?? '', PHP_URL_PATH) ?: '';
$subscriptionRequest = strpos($subscriptionPath, '/subscribe/clash/') === 0
    || in_array($subscriptionPath, ['/api/server-agent/exit-subscription', '/api/server-agent/exit-subscription/config', '/server-subscription.sh'], true);
$relayDeviceRequest = ($_SERVER['REQUEST_METHOD'] ?? '') === 'POST' && in_array($subscriptionPath, [
    '/api/box/relay/challenge', '/api/box/relay/exchange', '/api/box/relay/events', '/api/box/relay/stream-authorize',
], true);
if (!$clashctlAgentRequest && !$subscriptionRequest && !$relayDeviceRequest) { session_start(); }

// 后台网页登录登记与撤销校验；现有登录在首次访问时自动补登记。
if (isset($_SESSION['user']) && ($_SESSION['user']['role'] ?? '') === 'admin') {
    require_once DB_DIR . '/Connection.php';
    require_once APP_DIR . '/modules/account/helpers/WebLoginSession.php';
    if (!\App\Helpers\WebLoginSession::validate(Connection::getInstance(), $_SESSION, session_id(), $_SERVER)) {
        $_SESSION = [];
        session_regenerate_id(true);
        $_SESSION['error'] = '登录已失效，请重新登录';
    }
} elseif (isset($_SESSION['user']['id'])) {
    // 普通用户 / 子管理员：密码改过（或账号已删除）后，其他浏览器的旧会话失效。
    require_once DB_DIR . '/Connection.php';
    $freshUser = Connection::getInstance()->fetchOne('SELECT password FROM users WHERE id = ?', [(int) $_SESSION['user']['id']]);
    if (!$freshUser) {
        $_SESSION = [];
        session_regenerate_id(true);
        $_SESSION['error'] = '登录已失效，请重新登录';
    } elseif (!isset($_SESSION['user']['password'])) {
        $_SESSION['user']['password'] = $freshUser['password'];
    } elseif (!hash_equals((string) $freshUser['password'], (string) $_SESSION['user']['password'])) {
        $_SESSION = [];
        session_regenerate_id(true);
        $_SESSION['error'] = '密码已修改，请重新登录';
    }
    unset($freshUser);
}

// 路由处理
require ROUTES_DIR . '/web.php';
