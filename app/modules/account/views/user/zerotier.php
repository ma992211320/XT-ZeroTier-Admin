<?php
$userTitle = '填写 ZeroTier ID';
$userPageHeading = '填写 ZeroTier ID';
$activePage = 'profile';
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<div class="user-card user-center-narrow">
    <h3 class="user-card-title"><i class="bi bi-hdd-network"></i> 完善账户信息</h3>
    <p class="user-text-muted">为正常使用节点功能，请填写您的 ZeroTier My Address（10 位）。</p>
    <form method="post" action="/user/zerotier/post" class="user-mt-4">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
        <div class="user-form-group">
            <label class="user-form-label" for="zerotier_id">ZeroTier My Address</label>
            <input type="text" id="zerotier_id" name="zerotier_id" class="user-form-input font-mono" placeholder="10位节点ID" required maxlength="10">
        </div>
        <div class="user-alert user-alert-success" style="margin-bottom:16px;">
            <i class="bi bi-info-circle"></i>
            <span>在 ZeroTier 客户端托盘图标中点击 My Address 即可复制。</span>
        </div>
        <div class="user-flex-wrap">
            <button type="submit" class="user-btn user-btn-primary">保存并继续</button>
            <a href="/logout" class="user-btn user-btn-secondary">退出</a>
        </div>
    </form>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
