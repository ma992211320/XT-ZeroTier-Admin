<?php
$userTitle = '储存端授权';
$userPageHeading = '储存端授权';
$activePage = 'storaged-license';
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<div class="user-page-header">
    <h2>储存端授权</h2>
    <p>网站购买使用权后，在储存端登录本账号并激活本机。之后由储存端服务自动与网站对码，不必手抄或每天操作。下面这串是当前自动对码结果，供核对。</p>
</div>

<div class="user-card" style="max-width:640px;">
    <?php if (empty($status['purchased'])): ?>
        <p>还没有储存端使用权。</p>
        <a href="/user/platform-mall" class="user-btn user-btn-primary">前往商城购买</a>
    <?php else: ?>
        <dl class="user-dl">
            <div class="user-dl-row"><dt>状态</dt><dd>
                <?php
                if (!empty($status['disabled'])) {
                    echo '已停用';
                } elseif (!empty($status['expired'])) {
                    echo '已过期';
                } else {
                    echo '有效';
                }
                ?>
            </dd></div>
            <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars((string) ($status['expires_at'] ?? '')); ?></dd></div>
            <div class="user-dl-row"><dt>绑定电脑</dt><dd><?php echo !empty($status['bound']) ? htmlspecialchars((string) $status['machine_name']) : '未激活'; ?></dd></div>
            <div class="user-dl-row"><dt>今日对码</dt><dd class="font-mono" style="font-size:1.25rem;letter-spacing:0.08em;">
                <?php echo $status['daily_code'] !== '' ? htmlspecialchars($status['daily_code']) : '激活后由软件自动同步'; ?>
            </dd></div>
            <div class="user-dl-row"><dt>对码方式</dt><dd>自动（服务每小时向本站续票，不必手抄）</dd></div>
        </dl>
        <?php if (!empty($status['expired']) || !empty($status['disabled'])): ?>
            <p class="user-text-muted" style="margin-top:16px;">过期或停用后请续费或联系管理员。续费走平台商城同一商品。</p>
            <a href="/user/platform-mall" class="user-btn user-btn-primary">去商城续费</a>
        <?php endif; ?>
        <?php if (!empty($status['bound'])): ?>
        <form action="/user/storaged-license/unbind" method="post" style="margin-top:20px;" onsubmit="return confirm('解绑后这台储存端将无法续票，需在新电脑重新激活。确定？');">
            <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
            <button type="submit" class="user-btn user-btn-secondary">解绑换机</button>
        </form>
        <?php endif; ?>
    <?php endif; ?>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
