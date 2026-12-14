<?php
$networkDbId = (int) $network['id'];
$adminTitle = '通知设置';
$adminPageHeading = $network['name'] ?? '通知设置';

$wecomNotification = null;
foreach ($notifications as $notification) {
    if (($notification['notification_type'] ?? '') === 'wecom') {
        $wecomNotification = $notification;
        break;
    }
}
$wecomEnabled = $wecomNotification && !empty($wecomNotification['is_enabled']);
$wecomConfigured = $wecomNotification && !empty($wecomNotification['webhook_url']);

include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-page-top admin-notify-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/networks">网络管理</a>
        <span class="admin-breadcrumb-sep">/</span>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>"><?php echo htmlspecialchars($network['name']); ?></a>
        <span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">通知</span>
    </nav>
    <div class="admin-page-actions">
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm"><i class="bi bi-arrow-left"></i> 返回详情</a>
    </div>
</div>

<div class="admin-notify-hero">
    <div class="admin-notify-hero-main">
        <span class="admin-notify-hero-name"><?php echo htmlspecialchars($network['name']); ?></span>
        <code class="font-mono admin-notify-hero-id"><?php echo htmlspecialchars($network['network_id']); ?></code>
    </div>
    <?php if ($wecomEnabled): ?>
    <span class="admin-notify-badge admin-notify-badge-on"><i class="bi bi-bell-fill"></i> 已启用</span>
    <?php elseif ($wecomConfigured): ?>
    <span class="admin-notify-badge admin-notify-badge-pending"><i class="bi bi-bell"></i> 未启用</span>
    <?php else: ?>
    <span class="admin-notify-badge admin-notify-badge-off"><i class="bi bi-bell-slash"></i> 未配置</span>
    <?php endif; ?>
</div>

<div class="admin-card admin-notify-card">
    <div class="admin-notify-channel-head">
        <h3 class="admin-card-title admin-mb-0 admin-notify-card-title">
            <i class="bi bi-wechat"></i> 企业微信通知
        </h3>
    </div>

    <form action="/admin/network-notification/post" method="post" class="admin-notify-form">
        <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
        <input type="hidden" name="network_id" value="<?php echo $networkDbId; ?>">
        <input type="hidden" name="notification_type" value="wecom">

        <div class="admin-notify-layout">
            <div class="admin-notify-panel admin-notify-panel-left">
                <p class="admin-notify-panel-label">连接配置</p>

                <div class="form-group admin-notify-webhook">
                    <label for="wecom_webhook">Webhook URL</label>
                    <input
                        type="url"
                        class="form-control form-control-sm font-mono"
                        id="wecom_webhook"
                        name="webhook_url"
                        value="<?php echo $wecomNotification ? htmlspecialchars($wecomNotification['webhook_url']) : ''; ?>"
                        placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."
                        autocomplete="off"
                        spellcheck="false"
                        required
                    >
                    <p class="help-text">群机器人 Webhook 完整地址</p>
                </div>

                <label class="admin-notify-option admin-notify-option-master">
                    <input type="checkbox" id="wecom_enabled" name="is_enabled" <?php echo $wecomEnabled ? 'checked' : ''; ?>>
                    <span>启用企业微信通知</span>
                </label>

                <div class="admin-notify-form-actions">
                    <button type="submit" class="btn btn-primary btn-sm"><i class="bi bi-check-lg"></i> 保存</button>
                    <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm">取消</a>
                </div>
            </div>

            <div class="admin-notify-panel admin-notify-panel-right">
                <p class="admin-notify-panel-label">推送事件</p>
                <p class="help-text admin-notify-events-hint">勾选需要在企业微信群推送的成员事件</p>

                <div class="admin-notify-events">
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_join" name="notify_on_join" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_join'])) ? 'checked' : ''; ?>>
                        <span>新设备申请加入</span>
                    </label>
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_leave" name="notify_on_leave" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_leave'])) ? 'checked' : ''; ?>>
                        <span>成员离开</span>
                    </label>
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_online" name="notify_on_online" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_online'])) ? 'checked' : ''; ?>>
                        <span>用户上线</span>
                    </label>
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_offline" name="notify_on_offline" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_offline'])) ? 'checked' : ''; ?>>
                        <span>用户离线</span>
                    </label>
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_router" name="notify_on_router" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_router'])) ? 'checked' : ''; ?>>
                        <span>路由器离线/恢复</span>
                    </label>
                    <label class="admin-notify-option">
                        <input type="checkbox" id="wecom_expiry" name="notify_on_expiry" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_expiry'])) ? 'checked' : ''; ?>>
                        <span>成员到期提醒</span>
                    </label>
                    <label class="admin-notify-option admin-notify-option-wide">
                        <input type="checkbox" id="wecom_authorization" name="notify_on_authorization" <?php echo ($wecomNotification && !empty($wecomNotification['notify_on_authorization'])) ? 'checked' : ''; ?>>
                        <span>授权状态变更</span>
                    </label>
                </div>
            </div>
        </div>
    </form>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
