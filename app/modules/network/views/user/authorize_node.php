<?php
$userTitle = '授权节点';
$userPageHeading = '授权节点';
$activePage = 'networks';
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<div class="user-card" style="max-width:640px;">
    <h3 class="user-card-title"><i class="bi bi-shield-check"></i> 授权节点</h3>
    <p class="user-text-muted">网络：<?php echo htmlspecialchars($network['name'] ?? ''); ?></p>
    <form action="/user/authorize-node/post" method="post" class="user-mt-4">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
        <input type="hidden" name="network_id" value="<?php echo $network['id']; ?>">
        <div class="user-form-group">
            <label class="user-form-label" for="node_id">节点 ID</label>
            <input type="text" id="node_id" name="node_id" class="user-form-input font-mono" placeholder="请输入 ZeroTier 节点 ID" required>
        </div>
        <button type="submit" class="user-btn user-btn-primary">授权节点</button>
        <a href="/user/networks" class="user-btn user-btn-secondary" style="margin-left:8px;">返回</a>
    </form>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
