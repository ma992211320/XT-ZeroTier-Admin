<?php
$adminTitle = $adminTitle ?? '管理后台';
$adminPageHeading = preg_replace('/\s*-\s*(ZeroTier|管理员后台).*$/u', '', $adminPageHeading ?? $adminTitle);
$adminExtraHead = $adminExtraHead ?? '';
$currentPath = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH) ?: '/';
$adminUserName = $_SESSION['user']['username'] ?? '管理员';
$adminDisplayName = trim((string) ($_SESSION['user']['name'] ?? '')) !== '' ? $_SESSION['user']['name'] : $adminUserName;
$adminSearchQ = $adminSearchQ ?? '';
$adminMenuCsrf = \App\Helpers\Security::generateCsrfToken();

// 侧栏分组。match：除了自身前缀，还算作这一项的子页面路径前缀
$navSections = [
    '概览' => [
        ['url' => '/admin/dashboard', 'text' => '仪表盘', 'icon' => 'dashboard', 'exact' => true],
    ],
    '用户与交易' => [
        ['url' => '/admin/users', 'text' => '用户管理', 'icon' => 'users', 'match' => ['/admin/add-user', '/admin/edit-user', '/admin/recharge-user']],
        ['url' => '/admin/platform-mall', 'text' => '平台商城', 'icon' => 'mall'],
        ['url' => '/admin/membership', 'text' => '会员管理', 'icon' => 'users'],
        ['url' => '/admin/recharge-codes', 'text' => '充值卡密', 'icon' => 'ticket'],
        ['url' => '/admin/print-billing', 'text' => '打印账单与手续费', 'icon' => 'ticket'],
    ],
    '网络' => [
        ['url' => '/admin/routers', 'text' => '路由器管理', 'icon' => 'server'],
        ['url' => '/admin/mesh-devices', 'text' => '组网助手', 'icon' => 'mesh'],
        ['url' => '/admin/networks', 'text' => '网络管理', 'icon' => 'network', 'match' => ['/admin/network-detail', '/admin/edit-network', '/admin/create-network', '/admin/network-notification', '/admin/ip-pool-config', '/admin/network-status', '/admin/test-network']],
        ['url' => '/admin/unassigned-networks', 'text' => '未分配网络', 'icon' => 'unassigned', 'match' => ['/admin/assign-network']],
        ['url' => '/admin/servers', 'text' => '服务器管理', 'icon' => 'server', 'match' => ['/admin/add-server', '/admin/edit-server']],
    ],
    '储存端与协助端' => [
        ['url' => '/admin/assist-access', 'text' => '品茗激活授权', 'icon' => 'key'],
        ['url' => '/admin/storaged-members', 'text' => '储存端用户', 'icon' => 'storage'],
        ['url' => '/admin/project-cloud', 'text' => '项目云端', 'icon' => 'storage'],
        ['url' => '/admin/assist-tokens', 'text' => '协助端令牌', 'icon' => 'key'],
    ],
    '系统' => [
        ['url' => '/admin/box-apps', 'text' => 'XT盒子', 'icon' => 'box'],
        ['url' => '/admin/settings', 'text' => '系统设置', 'icon' => 'settings', 'match' => ['/admin/cron-notification']],
    ],
];

function adminNavActive(array $item, $currentPath) {
    if (!empty($item['exact'])) {
        return $currentPath === $item['url'];
    }
    foreach (array_merge([$item['url']], $item['match'] ?? []) as $prefix) {
        $prefix = rtrim($prefix, '/');
        if ($currentPath === $prefix || strpos($currentPath, $prefix . '/') === 0) {
            return true;
        }
    }
    return false;
}

function adminNavIcon($name) {
    $a = 'width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"';
    $icons = [
        'dashboard' => '<svg ' . $a . '><rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/></svg>',
        'users' => '<svg ' . $a . '><circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c.8-3.6 3.4-5.5 6.5-5.5s5.7 1.9 6.5 5.5"/><path d="M16 4.6a3.5 3.5 0 0 1 0 6.8M18.5 14.8c1.6.8 2.6 2.5 3 5.2"/></svg>',
        'mall' => '<svg ' . $a . '><path d="M4 8h16l-1.2 11.2a2 2 0 0 1-2 1.8H7.2a2 2 0 0 1-2-1.8z"/><path d="M8.5 8V6.5a3.5 3.5 0 0 1 7 0V8"/></svg>',
        'ticket' => '<svg ' . $a . '><path d="M3 8.5a1.5 1.5 0 0 0 0 3 1.5 1.5 0 0 0 0 3V18a1 1 0 0 0 1 1h16a1 1 0 0 0 1-1v-3.5a1.5 1.5 0 0 1 0-3 1.5 1.5 0 0 1 0-3V6a1 1 0 0 0-1-1H4a1 1 0 0 0-1 1z"/><path d="M14 5v14" stroke-dasharray="2 2.5"/></svg>',
        'network' => '<svg ' . $a . '><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z"/></svg>',
        'unassigned' => '<svg ' . $a . '><path d="M10 14a4.5 4.5 0 0 0 6.4 0l3-3a4.5 4.5 0 0 0-6.4-6.4l-1.2 1.2"/><path d="M14 10a4.5 4.5 0 0 0-6.4 0l-3 3a4.5 4.5 0 0 0 6.4 6.4l1.2-1.2"/></svg>',
        'server' => '<svg ' . $a . '><rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/></svg>',
        'mesh' => '<svg ' . $a . '><circle cx="12" cy="5" r="2.5"/><circle cx="5" cy="18" r="2.5"/><circle cx="19" cy="18" r="2.5"/><path d="M10.8 7.2 6.2 15.8M13.2 7.2l4.6 8.6M7.5 18h9"/></svg>',
        'box' => '<svg ' . $a . '><path d="M21 8 12 3 3 8v8l9 5 9-5z"/><path d="M3 8l9 5 9-5M12 13v8"/></svg>',
        'storage' => '<svg ' . $a . '><ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"/><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/></svg>',
        'key' => '<svg ' . $a . '><circle cx="8" cy="15" r="4"/><path d="M11 12l9-9M16 7l3 3M14 9l2 2"/></svg>',
        'settings' => '<svg ' . $a . '><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1A1.7 1.7 0 0 0 9 19.4a1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1A1.7 1.7 0 0 0 4.6 9a1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
        'site' => '<svg ' . $a . '><path d="M14 4h6v6M20 4l-9 9"/><path d="M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/></svg>',
        'logout' => '<svg ' . $a . '><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="M16 17l5-5-5-5M21 12H9"/></svg>',
    ];
    return $icons[$name] ?? $icons['dashboard'];
}

// 当前页所在分组和菜单项，给顶栏面包屑用
$adminCrumbGroup = '';
$adminCrumbItem = null;
foreach ($navSections as $sectionLabel => $items) {
    foreach ($items as $item) {
        if (adminNavActive($item, $currentPath)) {
            $adminCrumbGroup = $sectionLabel;
            $adminCrumbItem = $item;
        }
    }
}

// 待批准的储存端用户：顶栏铃铛上的数字，查不到就不显示
$adminPendingCount = 0;
try {
    if (class_exists('Connection')) {
        $row = Connection::getInstance()->fetchOne("SELECT COUNT(*) AS c FROM storaged_acl_devices WHERE status = 'pending'");
        $adminPendingCount = (int) ($row['c'] ?? 0);
    }
} catch (\Throwable $e) {
    $adminPendingCount = 0;
}
$adminInitial = function_exists('mb_substr') ? mb_substr((string) $adminDisplayName, 0, 1) : substr((string) $adminDisplayName, 0, 1);
?>
<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title><?php echo htmlspecialchars($adminPageHeading); ?> - ZeroTier 管理平台</title>
    <link rel="icon" type="image/x-icon" href="/favicon.ico">
    <link rel="stylesheet" href="/design-system/vendor/bootstrap.min.css">
    <link rel="stylesheet" href="/design-system/icons/bootstrap-icons.css">
    <link rel="stylesheet" href="/design-system/admin.css?v=20260920a">
    <link rel="stylesheet" href="/design-system/admin-v2.css?v=20261028b">
    <?php echo $adminExtraHead; ?>
    <script src="/design-system/vendor/jquery.min.js"></script>
    <script src="/design-system/vendor/bootstrap.bundle.min.js"></script>
</head>
<body data-theme="light">
<div class="admin-overlay" id="adminOverlay"></div>
<div class="admin-app">
    <aside class="admin-sidebar" id="adminSidebar">
        <div class="admin-brand">
            <div class="admin-brand-logo">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="5" r="2.5"/><circle cx="5" cy="18" r="2.5"/><circle cx="19" cy="18" r="2.5"/><path d="M12 7.5v4M10.5 13L6.5 16M13.5 13l4 3"/></svg>
            </div>
            <div class="admin-brand-text">
                <p class="admin-brand-title">ZeroTier 管理平台</p>
                <p class="admin-brand-sub">管理员控制台</p>
            </div>
        </div>
        <nav class="admin-nav" aria-label="后台导航">
            <?php foreach ($navSections as $sectionLabel => $items): ?>
                <div class="admin-nav-section">
                    <div class="admin-nav-label"><?php echo htmlspecialchars($sectionLabel); ?></div>
                    <?php foreach ($items as $item): ?>
                        <?php $active = adminNavActive($item, $currentPath); ?>
                        <a href="<?php echo htmlspecialchars($item['url']); ?>" class="admin-nav-link<?php echo $active ? ' active' : ''; ?>"<?php echo $active ? ' aria-current="page"' : ''; ?>>
                            <?php echo adminNavIcon($item['icon']); ?>
                            <span><?php echo htmlspecialchars($item['text']); ?></span>
                            <?php if ($item['url'] === '/admin/storaged-members' && $adminPendingCount > 0): ?>
                                <span class="admin-nav-badge" title="待批准"><?php echo $adminPendingCount; ?></span>
                            <?php endif; ?>
                        </a>
                    <?php endforeach; ?>
                </div>
            <?php endforeach; ?>
        </nav>
        <div class="admin-sidebar-footer">
            <a href="/" class="admin-nav-link"><?php echo adminNavIcon('site'); ?><span>返回网站</span></a>
            <a href="/logout" class="admin-nav-link logout"><?php echo adminNavIcon('logout'); ?><span>退出登录</span></a>
        </div>
    </aside>

    <div class="admin-main">
        <header class="admin-topbar">
            <button type="button" class="admin-menu-toggle" id="adminMenuToggle" aria-label="打开菜单">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="18" x2="21" y2="18"/></svg>
            </button>
            <nav class="admin-crumbs" aria-label="当前位置">
                <a href="/admin/dashboard">控制台</a>
                <?php if ($adminCrumbGroup !== '' && $adminCrumbGroup !== '概览'): ?>
                    <span aria-hidden="true">/</span><span><?php echo htmlspecialchars($adminCrumbGroup); ?></span>
                <?php endif; ?>
                <?php if ($adminCrumbItem && $adminCrumbItem['text'] !== $adminPageHeading && $currentPath !== $adminCrumbItem['url']): ?>
                    <span aria-hidden="true">/</span><a href="<?php echo htmlspecialchars($adminCrumbItem['url']); ?>"><?php echo htmlspecialchars($adminCrumbItem['text']); ?></a>
                <?php endif; ?>
                <span aria-hidden="true">/</span><span class="cur"><?php echo htmlspecialchars($adminPageHeading); ?></span>
            </nav>
            <div class="admin-topbar-actions">
                <form class="admin-search" method="get" action="/admin/search" role="search">
                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg>
                    <input type="search" name="q" value="<?php echo htmlspecialchars($adminSearchQ); ?>" aria-label="全局搜索" placeholder="搜索用户、网络 ID、服务器…">
                </form>
                <a href="/admin/storaged-members" class="admin-icon-btn" aria-label="<?php echo $adminPendingCount > 0 ? '有 ' . $adminPendingCount . ' 个储存端用户待批准' : '没有待批准事项'; ?>" title="<?php echo $adminPendingCount > 0 ? '储存端用户待批准' : '没有待批准事项'; ?>">
                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 9a6 6 0 0 1 12 0c0 6 2.5 7.5 2.5 7.5h-17S6 15 6 9z"/><path d="M10 20a2 2 0 0 0 4 0"/></svg>
                    <?php if ($adminPendingCount > 0): ?><span class="admin-icon-dot"><?php echo $adminPendingCount; ?></span><?php endif; ?>
                </a>
                <button type="button" class="admin-theme-btn" id="adminThemeToggle" aria-label="切换深色/浅色">
                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
                </button>
                <div class="admin-account-menu" id="adminAccountMenu">
                    <button type="button" class="admin-user-chip" id="adminUserToggle" aria-haspopup="menu" aria-expanded="false" aria-controls="adminUserMenu" title="账号菜单">
                        <span class="admin-avatar"><?php echo htmlspecialchars($adminInitial); ?></span>
                        <span class="admin-user-name"><?php echo htmlspecialchars($adminDisplayName); ?></span>
                        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>
                    </button>
                    <div class="admin-account-panel" id="adminUserMenu" role="menu" aria-labelledby="adminUserToggle" hidden>
                        <div class="admin-account-summary"><strong><?php echo htmlspecialchars($adminDisplayName); ?></strong><span><?php echo htmlspecialchars($_SESSION['user']['email'] ?? ''); ?></span><span class="pa-badge">网站管理员</span></div>
                        <a role="menuitem" href="/admin/account/profile"><?php echo adminNavIcon('users'); ?><span>个人资料</span></a>
                        <a role="menuitem" href="/admin/account/password"><?php echo adminNavIcon('key'); ?><span>修改密码</span></a>
                        <a role="menuitem" href="/admin/account/devices"><?php echo adminNavIcon('server'); ?><span>登录设备</span></a>
                        <a role="menuitem" href="/"><?php echo adminNavIcon('site'); ?><span>返回网站首页</span></a>
                        <form method="post" action="/admin/account/logout" class="admin-account-signout"><input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($adminMenuCsrf, ENT_QUOTES); ?>"><button type="submit" role="menuitem"><?php echo adminNavIcon('logout'); ?><span>退出登录</span></button></form>
                    </div>
                </div>
            </div>
        </header>
        <div class="admin-page">
            <?php include APP_DIR . '/modules/admin/views/admin/partials/flash.php'; ?>
