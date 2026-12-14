<?php
$userTitle = '编辑网络';
$userPageHeading = '编辑网络';
$activePage = 'networks';
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<div class="user-card" style="max-width:640px;">
    <h3 class="user-card-title"><i class="bi bi-pencil-square"></i> 编辑网络</h3>
    <form action="/user/edit-network/post" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
        <input type="hidden" name="network_id" value="<?php echo $network['id']; ?>">
        <div class="user-form-group">
            <label class="user-form-label" for="name">网络名称</label>
            <input type="text" id="name" name="name" value="<?php echo htmlspecialchars($network['name']); ?>" class="user-form-input" required>
        </div>
        <div class="user-form-group">
            <label class="user-form-label">Network ID</label>
            <input type="text" value="<?php echo htmlspecialchars($network['network_id']); ?>" class="user-form-input font-mono" disabled>
        </div>
        <div class="user-form-group">
            <label class="user-form-label" for="moon_id">Moon ID</label>
            <input type="text" id="moon_id" name="moon_id" value="<?php echo htmlspecialchars($network['moon_id'] ?? ''); ?>" class="user-form-input font-mono">
        </div>
        <div class="user-form-group">
            <label class="user-form-label" for="api_key">API 密钥</label>
            <input type="password" id="api_key" name="api_key" value="" autocomplete="new-password" placeholder="留空保留当前密钥" class="user-form-input font-mono">
            <p class="user-form-help">仅更换密钥时填写，新配置验证通过后才会保存。</p>
        </div>
        <div class="user-form-group">
            <label class="user-form-label" for="api_url">API URL</label>
            <input type="text" id="api_url" name="api_url" value="<?php echo htmlspecialchars($network['api_url'] ?? ''); ?>" placeholder="http://IP:9993" class="user-form-input">
        </div>
        <button type="submit" class="user-btn user-btn-primary">保存修改</button>
        <a href="/user/networks" class="user-btn user-btn-secondary" style="margin-left:8px;">取消</a>
    </form>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
