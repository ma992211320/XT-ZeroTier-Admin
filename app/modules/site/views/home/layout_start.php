<?php
$homePage = isset($homePage) ? $homePage : 'home';
$homeTitle = isset($homeTitle) ? $homeTitle : 'ZeroTier 管理平台';
$homeDescription = isset($homeDescription) ? $homeDescription : '组网、修锁、管项目文件，一个平台办齐。';
$navOn = function ($key) use ($homePage) {
    if ($key === 'projects' && in_array((string) $homePage, ['projects', 'projects-guide', 'projects-faq', 'projects-changelog'], true)) {
        return ' class="on"';
    }
    if (in_array($key, ['printer', 'repair', 'console', 'lock'], true) && $homePage === $key . '-guide') {
        return ' class="on"';
    }
    return $homePage === $key ? ' class="on"' : '';
};
$homeUser = $_SESSION['user'] ?? null;
$homeLoggedIn = is_array($homeUser) && !empty($homeUser['id']);
$homeAccountName = $homeLoggedIn ? (string) ($homeUser['username'] ?? '用户') : '';
$homeAccountHref = ($homeLoggedIn && (($homeUser['role'] ?? '') === 'admin')) ? '/admin/dashboard' : '/user/dashboard';

// 打勾图标，产品卡与价格卡共用。
$homeCheck = function ($color = '#2457D6') {
    return '<svg class="svg-ico" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="' . $color . '" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 6L9 17l-5-5"></path></svg>';
};

// 产品截图：design-system/shots/ 下有对应文件才显示，没有就不占位。
// 页面主色：每个工具用自己的识别色
$homeTone = '';
foreach (['printer' => 'tone-teal', 'projects' => 'tone-violet', 'lock' => 'tone-violet', 'repair' => 'tone-amber', 'assist' => 'tone-amber'] as $prefix => $tone) {
    if (strpos((string) $homePage, $prefix) === 0) {
        $homeTone = $tone;
    }
}

$homeShot = function ($file, $alt, $class = 'hero-shot') {
    $path = ROOT_DIR . '/design-system/shots/' . $file;
    if (!is_file($path)) {
        return '';
    }
    $src = '/design-system/shots/' . rawurlencode($file) . '?v=' . filemtime($path);
    return '<div class="' . $class . '"><img src="' . htmlspecialchars($src) . '" alt="' . htmlspecialchars($alt) . '" loading="lazy"></div>';
};
?>
<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title><?php echo htmlspecialchars($homeTitle); ?></title>
    <meta name="description" content="<?php echo htmlspecialchars($homeDescription); ?>">
    <link rel="icon" type="image/x-icon" href="/favicon.ico">
    <meta name="color-scheme" content="dark light">
    <script>
    // 皮肤：访客选过就用选的，没选过跟随系统；放在样式前面，避免闪一下
    (function () {
        try {
            var t = localStorage.getItem('zt-theme');
            if (t === 'light' || t === 'dark') { document.documentElement.setAttribute('data-theme', t); }
        } catch (e) {}
    })();
    </script>
    <link rel="stylesheet" href="/design-system/site.css?v=<?php echo filemtime(ROOT_DIR . '/design-system/site.css'); ?>">
</head>
<body<?php echo $homeTone !== '' ? ' class="' . $homeTone . '"' : ''; ?>>
    <header class="site-header">
        <div class="bar">
            <a href="/" class="brand">
                <span class="brand-mark"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="5" r="2.5"></circle><circle cx="5" cy="18" r="2.5"></circle><circle cx="19" cy="18" r="2.5"></circle><path d="M12 7.5v4M10.5 13L6.5 16M13.5 13l4 3"></path></svg></span>
                ZeroTier 管理平台
            </a>
            <nav class="main-nav" aria-label="主导航">
                <a href="/"<?php echo $navOn('home'); ?>>首页</a>
                <a href="/console"<?php echo $navOn('console'); ?>>网页控制台</a>
                <a href="/repair"<?php echo $navOn('repair'); ?>>远程协助诊断</a>
                <a href="/projects"<?php echo $navOn('projects'); ?>>XT项目管理</a>
                <a href="/printer"<?php echo $navOn('printer'); ?>>XT远程打印</a>
                <a href="/lock"<?php echo $navOn('lock'); ?>>XT网络锁助手</a>
                <a href="/#pricing">价格</a>
                <a href="/membership"<?php echo $navOn('membership'); ?>>会员</a>
                <a href="/download"<?php echo $navOn('download'); ?>>下载中心</a>
            </nav>
            <div class="header-actions">
                <div class="theme-seg" role="group" aria-label="皮肤">
                    <button type="button" data-theme-set="light" aria-pressed="false" title="白天"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"></circle><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"></path></svg><span>白天</span></button>
                    <button type="button" data-theme-set="dark" aria-pressed="false" title="黑夜"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"></path></svg><span>黑夜</span></button>
                </div>
                <?php if ($homeLoggedIn): ?>
                <a href="<?php echo htmlspecialchars($homeAccountHref); ?>" class="cta"><?php echo htmlspecialchars($homeAccountName); ?> · 用户中心</a>
                <?php else: ?>
                <a href="/login" class="link">登录</a>
                <a href="/register" class="cta">免费注册</a>
                <?php endif; ?>
                <button type="button" class="menu-btn" aria-label="打开菜单" aria-expanded="false" aria-controls="mobile-nav" onclick="var m=document.getElementById('mobile-nav');var o=m.classList.toggle('open');this.setAttribute('aria-expanded',o?'true':'false');">
                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M4 7h16M4 12h16M4 17h16"></path></svg>
                </button>
            </div>
        </div>
        <nav id="mobile-nav" class="mobile-nav" aria-label="手机导航">
            <a href="/"<?php echo $navOn('home'); ?>>首页</a>
            <a href="/console"<?php echo $navOn('console'); ?>>网页控制台</a>
            <a href="/repair"<?php echo $navOn('repair'); ?>>远程协助诊断</a>
            <a href="/projects"<?php echo $navOn('projects'); ?>>XT项目管理</a>
            <a href="/printer"<?php echo $navOn('printer'); ?>>XT远程打印</a>
            <a href="/lock"<?php echo $navOn('lock'); ?>>XT网络锁助手</a>
            <a href="/#pricing">价格</a>
            <a href="/membership"<?php echo $navOn('membership'); ?>>会员</a>
            <a href="/download"<?php echo $navOn('download'); ?>>下载中心</a>
            <?php if ($homeLoggedIn): ?>
            <a href="<?php echo htmlspecialchars($homeAccountHref); ?>"><?php echo htmlspecialchars($homeAccountName); ?> · 用户中心</a>
            <?php else: ?>
            <a href="/register">免费注册</a>
            <?php endif; ?>
        </nav>
    </header>
    <main class="page-main">
