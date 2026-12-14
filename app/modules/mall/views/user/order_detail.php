<?php
$userTitle = '订单详情';
$userPageHeading = '订单详情 #' . (int)$order['id'];
$activePage = 'orders';
include APP_DIR . '/modules/account/views/user/layout_start.php';
$typeLabel = '未知';
if ($order['product_type'] === 'network') {
    $typeLabel = ($order['order_action'] ?? 'create') === 'renew' ? '续费网络' : '购买网络';
} elseif ($order['product_type'] === 'node') {
    $typeLabel = '购买节点';
}
$statusMap = ['completed' => '已完成', 'pending' => '待处理', 'failed' => '失败'];
?>

<div class="user-card user-center-narrow">
    <h3 class="user-card-title"><i class="bi bi-receipt"></i> 订单 #<?php echo (int)$order['id']; ?></h3>
    <dl class="user-dl">
        <div class="user-dl-row"><dt>类型</dt><dd><?php echo $typeLabel; ?></dd></div>
        <div class="user-dl-row"><dt>商品</dt><dd><?php echo htmlspecialchars($order['product_name']); ?></dd></div>
        <div class="user-dl-row"><dt>金额</dt><dd class="font-mono">¥<?php echo number_format($order['amount'], 2); ?></dd></div>
        <div class="user-dl-row"><dt>状态</dt><dd><?php echo $statusMap[$order['status']] ?? $order['status']; ?></dd></div>
        <div class="user-dl-row"><dt>有效时长</dt><dd><?php echo (int)$order['duration_days']; ?> 天</dd></div>
        <div class="user-dl-row"><dt>到期时间</dt><dd><?php echo $order['expiry_at'] ? htmlspecialchars($order['expiry_at']) : '-'; ?></dd></div>
        <?php if ($order['product_type'] === 'network'): ?>
        <div class="user-dl-row"><dt>网络名称</dt><dd><?php echo htmlspecialchars($order['network_name'] ?? '-'); ?></dd></div>
        <div class="user-dl-row"><dt>Network ID</dt><dd class="font-mono"><?php echo htmlspecialchars($order['zt_network_id'] ?? '-'); ?></dd></div>
        <?php else: ?>
        <div class="user-dl-row"><dt>My Address</dt><dd class="font-mono"><?php echo htmlspecialchars($order['member_address'] ?? '-'); ?></dd></div>
        <div class="user-dl-row"><dt>目标网络</dt><dd><?php echo htmlspecialchars(($order['network_name'] ?? '') . ' (' . ($order['zt_network_id'] ?? '') . ')'); ?></dd></div>
        <?php endif; ?>
        <div class="user-dl-row"><dt>下单时间</dt><dd><?php echo $order['created_at']; ?></dd></div>
    </dl>
    <p class="user-mt-4"><a href="/user/orders" class="user-btn user-btn-secondary"><i class="bi bi-arrow-left"></i> 返回订单列表</a></p>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
