<?php
$homePage = 'login';
$homeTitle = '登录 · ZeroTier 管理平台';
$homeDescription = '登录后管理网络和成员、下载桌面工具、给储存端批准用户。';
$loginError = isset($_SESSION['error']) ? (string) $_SESSION['error'] : '';
$loginSuccess = isset($_SESSION['success']) ? (string) $_SESSION['success'] : '';
unset($_SESSION['error'], $_SESSION['success']);
include APP_DIR . '/modules/site/views/home/layout_start.php';
?>

<div class="auth-main">
    <div class="auth-wrap">
        <div class="auth-intro">
            <h1>欢迎回来</h1>
            <p class="lead">登录后可以管理网络和成员、下载桌面工具、给储存端批准用户。</p>
            <div class="auth-points">
                <span>· 桌面工具（储存端 / 用户端 / 远程协助诊断）都用这个账号</span>
                <span>· 用户端「打开网站」可免密码直接进来</span>
            </div>
        </div>
        <form class="card auth-form" method="post" action="/login/post">
            <h2>登录</h2>
            <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars((string) $csrfToken); ?>">
            <div class="field"><label for="email">邮箱</label><input type="email" id="email" name="email" required placeholder="请输入注册时的邮箱" autocomplete="username"></div>
            <div class="field"><label for="password" style="display:flex;justify-content:space-between;align-items:baseline">密码<a href="/forgot-password" style="font-size:13px;font-weight:400">忘记密码？</a></label><input type="password" id="password" name="password" required placeholder="请输入密码" autocomplete="current-password"></div>
            <?php if ($loginSuccess !== ''): ?>
            <div class="alert alert-ok" role="status"><?php echo htmlspecialchars($loginSuccess); ?></div>
            <?php endif; ?>
            <?php if ($loginError !== ''): ?>
            <div class="alert alert-err" role="alert"><?php echo htmlspecialchars($loginError); ?></div>
            <?php endif; ?>
            <button class="btn btn-p btn-block" type="submit">登录</button>
            <span class="form-foot">还没有账号？<a href="/register">免费注册</a></span>
        </form>
    </div>
</div>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
