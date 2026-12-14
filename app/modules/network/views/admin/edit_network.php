<?php
$adminTitle = '编辑网络';
$adminPageHeading = $network['name'] ?? '编辑网络';
$networkDbId = (int) $network['id'];
$expiryValue = !empty($network['expiry_date']) ? date('Y-m-d\TH:i', strtotime($network['expiry_date'])) : '';
$hasIpPools = !empty($ipAssignmentPools);
$v4AssignEnabled = isset($v4AssignMode['zt']) && $v4AssignMode['zt'];

$selectedServerLabel = '未分配';
if (!empty($network['server_id'])) {
    foreach ($servers as $server) {
        if ((int) $server['id'] === (int) $network['server_id']) {
            $selectedServerLabel = $server['name'] . ' (' . $server['ip'] . ':' . (int) $server['port'] . ')';
            break;
        }
    }
}

include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-edit-page">
<div class="admin-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/networks">网络管理</a>
        <span class="admin-breadcrumb-sep">/</span>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>"><?php echo htmlspecialchars($network['name']); ?></a>
        <span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">编辑</span>
    </nav>
    <div class="admin-page-actions">
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm"><i class="bi bi-arrow-left"></i> 返回详情</a>
    </div>
</div>

<div class="admin-edit-hero-bar">
    <div class="admin-edit-hero-main">
        <span class="admin-edit-hero-name"><?php echo htmlspecialchars($network['name']); ?></span>
        <code class="font-mono admin-edit-hero-id"><?php echo htmlspecialchars($network['network_id']); ?></code>
    </div>
    <div class="admin-edit-hero-badges">
        <?php if (!empty($network['expiry_date'])): ?>
        <span class="admin-edit-tag admin-edit-tag-warn">到期 <?php echo htmlspecialchars($network['expiry_date']); ?></span>
        <?php else: ?>
        <span class="admin-edit-tag">未设到期</span>
        <?php endif; ?>
        <?php if (!empty($network['server_id'])): ?>
        <span class="admin-edit-tag admin-edit-tag-primary"><?php echo htmlspecialchars($selectedServerLabel); ?></span>
        <?php endif; ?>
    </div>
</div>

<form action="/admin/edit-network/post" method="post" class="admin-edit-form">
    <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
    <input type="hidden" name="network_id" value="<?php echo $networkDbId; ?>">

    <div class="admin-form-layout">
        <div class="admin-card">
            <h3 class="admin-card-title"><i class="bi bi-info-circle"></i> 基本信息</h3>

            <div class="form-group">
                <label for="name">网络名称</label>
                <input type="text" id="name" name="name" class="form-control form-control-sm" value="<?php echo htmlspecialchars($network['name']); ?>" required>
            </div>

            <div class="form-group">
                <label for="user_id">所属用户（可多选）</label>
                <select id="user_id" name="user_id[]" class="form-control form-control-sm admin-form-multiselect" multiple required size="4">
                    <?php foreach ($users as $user): ?>
                    <option value="<?php echo (int) $user['id']; ?>" <?php echo in_array($user['id'], $networkUserIds) ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($user['username'] . ' (' . $user['email'] . ')'); ?>
                    </option>
                    <?php endforeach; ?>
                </select>
                <p class="help-text">Ctrl/⌘ 多选；首位为主归属用户</p>
            </div>

            <div class="form-group">
                <label for="server_id">所属服务器</label>
                <select id="server_id" name="server_id" class="form-control form-control-sm">
                    <option value="">未设置</option>
                    <?php foreach ($servers as $server): ?>
                    <option value="<?php echo (int) $server['id']; ?>" <?php echo (int) $network['server_id'] === (int) $server['id'] ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($server['name'] . ' (' . $server['ip'] . ':' . (int) $server['port'] . ')'); ?>
                    </option>
                    <?php endforeach; ?>
                </select>
            </div>

            <div class="form-group admin-mb-0">
                <label for="expiry_date">网络到期时间</label>
                <input type="datetime-local" id="expiry_date" name="expiry_date" class="form-control form-control-sm" value="<?php echo htmlspecialchars($expiryValue); ?>">
                <p class="help-text">留空不限期；到期后停授权，宽限 7 天未续费将注销</p>
            </div>
        </div>

        <div class="admin-card">
            <h3 class="admin-card-title"><i class="bi bi-plug"></i> 连接与 API</h3>

            <div class="form-group">
                <label for="moon_id">Moon ID</label>
                <input type="text" id="moon_id" name="moon_id" class="form-control form-control-sm font-mono" value="<?php echo htmlspecialchars($network['moon_id'] ?? ''); ?>" placeholder="可选">
            </div>

            <div class="form-group">
                <label for="api_url">API URL</label>
                <input type="url" id="api_url" name="api_url" class="form-control form-control-sm font-mono" value="<?php echo htmlspecialchars($network['api_url'] ?? ''); ?>" placeholder="http://IP:9993">
                <p class="help-text">绑定服务器且留空时，保存沿用服务器 API 地址</p>
            </div>

            <div class="form-group">
                <label for="api_key">API 密钥</label>
                <input type="password" id="api_key" name="api_key" class="form-control form-control-sm font-mono" value="" autocomplete="new-password" placeholder="留空保留当前密钥">
                <p class="help-text">仅更换密钥时填写。切换服务器且留空时使用所选服务器配置；新配置验证通过后才会保存。</p>
                <div class="admin-form-inline-actions">
                    <button type="button" class="btn btn-outline btn-sm" id="toggle-api-key" aria-pressed="false">显示密钥</button>
                </div>
            </div>

            <div class="admin-edit-section-divider">
                <p class="admin-edit-section-label">高级选项</p>
                <div class="admin-form-check admin-form-check-compact">
                    <input type="checkbox" id="v4_assign_mode" name="v4_assign_mode" value="1" <?php echo $v4AssignEnabled ? 'checked' : ''; ?> <?php echo $hasIpPools ? '' : 'disabled'; ?>>
                    <label for="v4_assign_mode">
                        <span class="admin-form-check-title">自动从 IP 池分配 IPv4</span>
                        <span class="admin-form-check-desc">
                            <?php if ($hasIpPools): ?>
                            新节点加入时由控制器自动分配 IP
                            <?php else: ?>
                            请先在 IP 池页配置分配范围后再启用
                            <?php endif; ?>
                        </span>
                    </label>
                </div>
            </div>
        </div>
    </div>

    <div class="admin-form-footer">
        <button type="submit" class="btn btn-primary btn-sm"><i class="bi bi-check-lg"></i> 保存修改</button>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm">取消</a>
    </div>
</form>
</div>

<?php
$adminExtraScripts = <<<'HTML'
<script>
(function () {
    var apiKeyInput = document.getElementById('api_key');
    var toggleBtn = document.getElementById('toggle-api-key');
    if (!apiKeyInput || !toggleBtn) return;

    toggleBtn.addEventListener('click', function () {
        var show = apiKeyInput.type === 'password';
        apiKeyInput.type = show ? 'text' : 'password';
        toggleBtn.textContent = show ? '隐藏密钥' : '显示密钥';
        toggleBtn.setAttribute('aria-pressed', show ? 'true' : 'false');
    });
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_end.php';
?>
