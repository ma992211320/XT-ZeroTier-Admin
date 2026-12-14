<?php
$userTitle = '购买成功';
$userPageHeading = '购买成功';
$activePage = 'platform-mall';
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>

<div class="user-card user-center-narrow" style="text-align:center;">
    <i class="bi bi-check-circle-fill" style="font-size:3rem;color:var(--user-success);"></i>
    <h2 style="margin:16px 0 24px;">购买成功</h2>

    <?php if (($result['type'] ?? '') === 'exit_traffic'): ?>
    <dl class="user-dl" style="text-align:left;">
        <div class="user-dl-row"><dt>类型</dt><dd>出口流量</dd></div>
        <div class="user-dl-row"><dt>每月流量</dt><dd><?php echo (int) ($result['monthly_gb'] ?? 0); ?> GB</dd></div>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars($result['expiry_at'] ?? ''); ?></dd></div>
    </dl>
    <p class="muted" style="margin-top:12px">在 XT组网助手登录本账号，选服务器出口即可使用；每月 1 号重新计算用量。</p>
    <?php elseif (($result['type'] ?? '') === 'print_share'): ?>
    <dl class="user-dl" style="text-align:left;">
        <div class="user-dl-row"><dt>类型</dt><dd>收费打印共享端使用权</dd></div>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars($result['expiry_at'] ?? ''); ?></dd></div>
    </dl>
    <p class="muted" style="margin-top:12px">在 XT远程打印收费版登录本账号，即可开启「共享本机打印机」收款。</p>
    <?php elseif (($result['type'] ?? '') === 'storaged'): ?>
    <dl class="user-dl" style="text-align:left;">
        <div class="user-dl-row"><dt>类型</dt><dd>储存端使用权</dd></div>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars($result['expiry_at'] ?? ''); ?></dd></div>
    </dl>
    <?php elseif ($result['type'] === 'network'): ?>
    <dl class="user-dl" style="text-align:left;">
        <div class="user-dl-row"><dt>网络名称</dt><dd><?php echo htmlspecialchars($result['network_name']); ?></dd></div>
        <div class="user-dl-row"><dt>Network ID</dt><dd class="font-mono"><?php echo htmlspecialchars($result['network_id']); ?></dd></div>
        <?php if (!empty($result['seat_limit'])): ?>
        <div class="user-dl-row"><dt>授权上限</dt><dd><?php echo (int) $result['seat_limit']; ?> 个</dd></div>
        <?php endif; ?>
        <?php if (!empty($result['ip_pool'])): ?>
        <div class="user-dl-row"><dt>IP 池</dt><dd class="font-mono"><?php echo htmlspecialchars(($result['ip_pool']['cidr'] ?? '') . ' ' . $result['ip_pool']['ipRangeStart'] . ' ~ ' . $result['ip_pool']['ipRangeEnd']); ?></dd></div>
        <?php endif; ?>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars($result['expiry_at']); ?></dd></div>
    </dl>
    <?php else: ?>
    <dl class="user-dl" style="text-align:left;">
        <div class="user-dl-row"><dt>节点 ID</dt><dd class="font-mono"><?php echo htmlspecialchars($result['member_address']); ?></dd></div>
        <div class="user-dl-row"><dt>目标网络</dt><dd><?php echo htmlspecialchars($result['network_name']); ?></dd></div>
        <div class="user-dl-row"><dt>Network ID</dt><dd class="font-mono"><?php echo htmlspecialchars($result['network_id']); ?></dd></div>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?php echo htmlspecialchars($result['expiry_at']); ?></dd></div>
        <div class="user-dl-row"><dt>授权状态</dt><dd><?php echo !empty($result['authorized']) ? '已授权' : '待加入后自动授权'; ?></dd></div>
    </dl>
    <?php endif; ?>

    <div class="user-flex-wrap" style="justify-content:center;margin-top:24px;">
        <a href="/user/platform-mall" class="user-btn user-btn-secondary">继续购买</a>
        <?php if (($result['type'] ?? '') === 'exit_traffic'): ?>
            <a href="/user/platform-mall?t=exit_traffic" class="user-btn user-btn-primary">查看流量</a>
        <?php elseif (($result['type'] ?? '') === 'storaged'): ?>
            <a href="/user/storaged-license" class="user-btn user-btn-primary">查看授权</a>
        <?php elseif (($result['type'] ?? '') === 'print_share'): ?>
            <a href="/user/platform-mall?t=print_share" class="user-btn user-btn-primary">查看使用权</a>
        <?php elseif ($result['type'] === 'network'): ?>
            <a href="/user/network-detail/<?php echo (int) ($result['network_db_id'] ?? 0); ?>" class="user-btn user-btn-primary">管理网络</a>
        <?php else: ?>
            <a href="/user/node-management" class="user-btn user-btn-primary">节点管理</a>
        <?php endif; ?>
    </div>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
