<?php
$userTitle = $userTitle ?? '用户中心';
$userPageHeading = $userPageHeading ?? preg_replace('/\s*-\s*ZeroTier.*$/u', '', $userTitle);
$activePage = $activePage ?? '';
$userExtraHead = $userExtraHead ?? '';
$userRole = $_SESSION['user']['role'] ?? 'user';
$userName = $_SESSION['user']['username'] ?? '用户';
$roleLabels = ['subadmin' => '子管理员', 'user' => '普通用户', 'admin' => '管理员'];
$userRoleLabel = $roleLabels[$userRole] ?? $userRole;

// 侧栏要用的实时数据：余额、邀请码、储存端待批准数。查不到时用会话里的值。
$navBalance = $userBalance ?? ($_SESSION['user']['balance'] ?? 0);
$navInviteCode = '';
$navPendingStoraged = 0;
try {
    require_once DB_DIR . '/Connection.php';
    $navDb = Connection::getInstance();
    $navUser = $navDb->fetchOne('SELECT balance, invite_code FROM users WHERE id = ?', [(int) ($_SESSION['user']['id'] ?? 0)]);
    if ($navUser) {
        $navBalance = $navUser['balance'];
        $navInviteCode = (string) ($navUser['invite_code'] ?? '');
        $_SESSION['user']['balance'] = $navUser['balance'];
    }
    if ($userRole !== 'admin') {
        require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
        require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';
        $navLicense = \App\Helpers\StoragedLicense::findByUser($navDb, (int) ($_SESSION['user']['id'] ?? 0));
        if ($navLicense) {
            $navPendingStoraged = (int) \App\Helpers\StoragedAcl::pendingDeviceCount($navDb, (int) $navLicense['id']);
        }
    }
} catch (\Throwable $e) {
    // 侧栏数据不影响页面
}
$navMoney = '¥' . number_format((float) $navBalance, 2);
?>
<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover">
    <meta name="theme-color" content="#12201C">
    <title><?php echo htmlspecialchars($userTitle); ?> - ZeroTier 控制台</title>
    <link rel="icon" type="image/x-icon" href="/favicon.ico">
    <link rel="stylesheet" href="/design-system/icons/bootstrap-icons.css">
    <link rel="stylesheet" href="/design-system/user.css?v=20260920a">
    <link rel="stylesheet" href="/design-system/user-v2.css?v=20261209a">
    <?php echo $userExtraHead; ?>
</head>
<body>
<div class="u-overlay" id="userOverlay"></div>
<div class="u-app">
    <?php include APP_DIR . '/modules/account/views/user/partials/sidebar.php'; ?>
    <div class="u-main">
        <header class="u-topbar">
            <button type="button" class="u-icon-btn" id="userMenuToggle" aria-label="打开菜单" aria-controls="userSidebar" aria-expanded="false"><i class="bi bi-list" style="font-size:22px"></i></button>
            <strong><?php echo htmlspecialchars($userPageHeading); ?></strong>
            <?php if ($userRole !== 'admin'): ?>
            <a href="/user/recharge-code" class="wallet"><b><?php echo $navMoney; ?></b><em>充值</em></a>
            <?php endif; ?>
            <a href="/logout" class="u-logout">退出登录</a>
        </header>
        <main class="u-page" id="main">
