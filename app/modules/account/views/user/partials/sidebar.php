<?php
$activePage = $activePage ?? '';
$userRole = $userRole ?? ($_SESSION['user']['role'] ?? 'user');
$navPendingStoraged = (int) ($navPendingStoraged ?? 0);
$navMoney = $navMoney ?? ('¥' . number_format((float) ($_SESSION['user']['balance'] ?? 0), 2));
$navName = (string) ($_SESSION['user']['username'] ?? '用户');
$navInitial = function_exists('mb_substr') ? mb_substr($navName, 0, 1) : substr($navName, 0, 1);

// [分组, [键, 文字, 链接, 图标, 角标], 哪些页面算高亮]
$navGroups = [
    ['概览', [
        ['dashboard', '仪表盘', '/user/dashboard', 'bi-grid-1x2', 0, ['dashboard']],
    ]],
    ['网络', [
        ['networks', '我的网络', '/user/networks', 'bi-diagram-3', 0, ['networks']],
        ['devices', '我的设备', '/user/devices', 'bi-laptop', 0, ['devices']],
        ['exit-subscription', 'Clash 订阅', '/user/exit-subscription', 'bi-link-45deg', 0, ['exit-subscription']],
        ['node-management', '节点接入', '/user/node-management', 'bi-hdd-network', 0, ['node-management']],
    ]],
];
if ($userRole === 'subadmin') {
    $navGroups[1][1][] = ['routers', '路由器管理', '/user/routers', 'bi-router', 0, ['routers']];
    $navGroups[1][1][] = ['mesh-devices', '组网助手', '/user/mesh-devices', 'bi-pc-display', 0, ['mesh-devices']];
    $navGroups[] = ['团队', [
        ['team', '下属用户', '/user/team', 'bi-people', 0, ['team']],
        ['node-pricing', '节点定价', '/user/node-pricing', 'bi-tag', 0, ['node-pricing']],
    ]];
}
$navGroups[] = ['交易', [
    ['membership', '我的会员', '/user/membership', 'bi-gem', 0, ['membership']],
    ['platform-mall', '平台商城', '/user/platform-mall', 'bi-bag', 0, ['platform-mall']],
    ['orders', '订单与流水', '/user/orders', 'bi-receipt', 0, ['orders']],
    ['print-billing', '打印收支', '/user/print-billing', 'bi-printer', 0, ['print-billing']],
]];
if ($userRole !== 'admin') {
    $navGroups[] = ['储存端', [
        ['storaged', '授权与成员', '/user/storaged-members', 'bi-pc-display', $navPendingStoraged, ['storaged-members', 'storaged-license']],
        ['cloud-files', '云端文件', '/user/cloud-files', 'bi-cloud-arrow-down', 0, ['cloud-files']],
    ]];
}
$accountItems = [];
if ($userRole !== 'admin') {
    $accountItems[] = ['recharge-code', '卡密充值', '/user/recharge-code', 'bi-ticket-perforated', 0, ['recharge-code']];
}
$accountItems[] = ['profile', '个人资料', '/user/profile', 'bi-person', 0, ['profile']];
if ($userRole === 'admin') {
    $accountItems[] = ['admin', '管理员控制台', '/admin/dashboard', 'bi-shield-check', 0, []];
}
$accountItems[] = ['home', '返回网站首页', '/', 'bi-house', 0, []];
$navGroups[] = ['账户', $accountItems];
?>
<aside class="u-side" id="userSidebar" aria-label="主导航">
    <a class="u-brand" href="/user/dashboard">
        <svg width="32" height="32" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="9" fill="#1F3A33"/><circle cx="10" cy="11" r="3" fill="none" stroke="#5FD3B5" stroke-width="2"/><circle cx="22" cy="11" r="3" fill="none" stroke="#5FD3B5" stroke-width="2"/><circle cx="16" cy="22" r="3" fill="none" stroke="#5FD3B5" stroke-width="2"/><path d="M12.6 12.5l2.2 7M19.4 12.5l-2.2 7M13 11h6" stroke="#5FD3B5" stroke-width="1.6" fill="none"/></svg>
        <span><strong>ZeroTier 控制台</strong><span><?php echo htmlspecialchars($userRoleLabel ?? ''); ?></span></span>
    </a>

    <?php if ($userRole !== 'admin'): ?>
    <a class="u-wallet" href="/user/recharge-code">
        <span><small>账户余额</small><b><?php echo $navMoney; ?></b></span>
        <em>充值</em>
    </a>
    <?php endif; ?>

    <nav class="u-nav">
        <?php foreach ($navGroups as $group): ?>
        <div class="u-nav-group">
            <div class="u-nav-label"><?php echo htmlspecialchars($group[0]); ?></div>
            <?php foreach ($group[1] as $item): $on = in_array($activePage, $item[5], true); ?>
            <a href="<?php echo $item[2]; ?>" class="<?php echo $on ? 'is-on' : ''; ?>"<?php echo $on ? ' aria-current="page"' : ''; ?>>
                <i class="bi <?php echo $item[3]; ?>" aria-hidden="true"></i>
                <span><?php echo htmlspecialchars($item[1]); ?></span>
                <?php if ((int) $item[4] > 0): ?><span class="u-count"><?php echo (int) $item[4]; ?></span><?php endif; ?>
            </a>
            <?php endforeach; ?>
        </div>
        <?php endforeach; ?>
    </nav>

    <div class="u-side-foot">
        <span class="u-avatar" aria-hidden="true"><?php echo htmlspecialchars($navInitial); ?></span>
        <span class="who">
            <b><?php echo htmlspecialchars($navName); ?></b>
            <small><?php echo $userRole === 'subadmin' && !empty($navInviteCode) ? '邀请码 ' . htmlspecialchars($navInviteCode) : htmlspecialchars($userRoleLabel ?? ''); ?></small>
        </span>
        <a href="/logout" class="u-icon-btn" aria-label="退出登录" title="退出登录"><i class="bi bi-box-arrow-right"></i></a>
    </div>
</aside>
