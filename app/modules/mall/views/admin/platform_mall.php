<?php
$adminTitle = '平台商城';
$adminPageHeading = '平台商城';
$adminExtraScripts = '<script>
(function () {
    var sel = document.getElementById("orderType");
    if (!sel) return;
    sel.addEventListener("change", function () {
        document.querySelectorAll("#orderRows tr[data-action]").forEach(function (r) {
            r.hidden = sel.value !== "all" && r.getAttribute("data-action") !== sel.value;
        });
    });
})();
</script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$typeName = ['network' => '网络', 'node' => '节点', 'storaged' => '储存端', 'exit_traffic' => '出口流量', 'print_share' => '打印共享端'];
$typeBadge = ['network' => 'info', 'node' => 'teal', 'storaged' => 'violet', 'exit_traffic' => 'info', 'print_share' => 'teal'];
// 订单不足 50 笔时，按最近订单统计的「已售」就是全部
$soldExact = count($orders ?: []) < 50;
$sold = [];
$amountSum = 0.0;
foreach ($orders ?: [] as $o) {
    $sold[$o['product_id']] = ($sold[$o['product_id']] ?? 0) + 1;
    if (($o['status'] ?? '') === 'completed') {
        $amountSum += (float) $o['amount'];
    }
}
$activeCount = 0;
foreach ($products ?: [] as $p) {
    $activeCount += $p['is_active'] ? 1 : 0;
}
$orderLabel = function ($o) {
    $type = $o['product_type'] ?? '';
    $renew = ($o['order_action'] ?? '') === 'renew';
    if ($type === 'network') {
        return $renew ? '续费网络' : '购买网络';
    }
    if ($type === 'storaged') {
        return $renew ? '续费储存端' : '储存端使用权';
    }
    if ($type === 'node') {
        return $renew ? '续费节点' : '购买节点';
    }
    if ($type === 'exit_traffic') {
        return '出口流量';
    }
    if ($type === 'print_share') {
        return '打印共享端使用权';
    }
    return $renew ? '续费' : '购买';
};
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>平台商城</h1>
            <p><?php echo $activeCount; ?> 个商品在售 · <?php echo $soldExact ? '累计' : '最近 50 笔'; ?> <?php echo count($orders ?: []); ?> 笔订单，成交 ¥<?php echo number_format($amountSum, 2); ?></p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/platform-mall/add" class="btn btn-primary"><i class="bi bi-plus-lg"></i>添加官方商品</a>
        </div>
    </div>

    <div class="pa-note">
        <i class="bi bi-info-circle"></i>
        <span><b>网络</b>：付款后自动创建网络（含 IP 池与路由）。<b>节点</b>：加入管理员已开通的网络。<b>储存端</b>：新版储存端登录后激活本机，服务自动与网站对码。<b>出口流量</b>：按档位卖每月流量，XT组网助手登录的账号走服务器出口时扣用，每月 1 号重算，多份额度相加；用户自己的路由器出口不计费。子管理员通过「节点定价」上架的节点只有本人和其邀请的用户能看到。</span>
    </div>

    <?php if (empty($products)): ?>
        <div class="pa-card"><div class="pa-empty"><b>暂无商品</b>点右上角「添加官方商品」。</div></div>
    <?php else: ?>
    <div class="pa-cards">
        <?php foreach ($products as $product):
            $type = $product['product_type'] ?? 'node';
            $official = empty($product['owner_user_id']);
        ?>
        <article class="pa-tile">
            <div class="pa-tile-top">
                <div style="display:flex;gap:6px;flex-wrap:wrap">
                    <span class="pa-badge <?php echo $h($typeBadge[$type] ?? ''); ?>"><?php echo $h($typeName[$type] ?? $type); ?></span>
                    <?php if (!$official): ?><span class="pa-badge">子管理员 <?php echo $h($product['owner_username'] ?? ('#' . $product['owner_user_id'])); ?></span><?php endif; ?>
                </div>
                <span class="pa-badge <?php echo $product['is_active'] ? 'ok' : ''; ?>"><?php echo $product['is_active'] ? '上架中' : '已下架'; ?></span>
            </div>
            <div>
                <h2><?php echo $h($product['name']); ?></h2>
                <?php if (!empty($product['description']) && $product['description'] !== $product['name']): ?><p><?php echo $h($product['description']); ?></p><?php endif; ?>
            </div>
            <?php if (in_array($type, ['network', 'exit_traffic'], true) && !empty($product['tiers'])): ?>
                <div class="pa-kvs">
                    <?php foreach ($product['tiers'] as $tier): ?>
                        <div><span><?php echo $type === 'exit_traffic' ? '每月 ' . (int) $tier['seats'] . ' GB' : (int) $tier['seats'] . ' 个授权'; ?></span><span><b>¥<?php echo number_format($tier['price'], 2); ?></b> / <?php echo (int) $product['duration_days']; ?> 天</span></div>
                    <?php endforeach; ?>
                </div>
            <?php else: ?>
                <div class="pa-price"><b>¥<?php echo $h(rtrim(rtrim(number_format((float) $product['price'], 2, '.', ''), '0'), '.')); ?></b><span>/ <?php echo (int) $product['duration_days']; ?> 天</span></div>
            <?php endif; ?>
            <div class="pa-kvs">
                <?php if ($type === 'network'): ?>
                    <div><span>开在服务器</span><span><?php echo $h($product['server_name'] ?? '未配置'); ?></span></div>
                <?php elseif ($type === 'node'): ?>
                    <div><span>加入网络</span><span><?php echo $h($product['target_network_name'] ?? '未配置'); ?><?php if (!empty($product['zt_network_id'])): ?> <span class="pa-mono pa-muted"><?php echo $h($product['zt_network_id']); ?></span><?php endif; ?></span></div>
                <?php elseif ($type === 'exit_traffic'): ?>
                    <div><span>使用方式</span><span>XT组网助手登录本账号后走服务器出口</span></div>
                    <div><span>计算方式</span><span>按账号每月 1 号重算，多份相加</span></div>
                <?php elseif ($type === 'print_share'): ?>
                    <div><span>使用方式</span><span>XT远程打印收费版登录后开启收款共享</span></div>
                    <div><span>Ultra 会员</span><span>会员期内不用单独购买</span></div>
                <?php else: ?>
                    <div><span>激活方式</span><span>储存端登录后绑定本机</span></div>
                <?php endif; ?>
                <?php if ($soldExact): ?><div><span>已售</span><span><?php echo (int) ($sold[$product['id']] ?? 0); ?> 份</span></div><?php endif; ?>
            </div>
            <div class="pa-tile-acts">
                <?php if ($official): ?>
                    <a href="/admin/platform-mall/edit/<?php echo (int) $product['id']; ?>" class="btn btn-sm btn-outline">编辑</a>
                    <form action="/admin/platform-mall/toggle/<?php echo (int) $product['id']; ?>" method="POST">
                        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                        <button type="submit" class="btn btn-sm btn-outline"><?php echo $product['is_active'] ? '下架' : '上架'; ?></button>
                    </form>
                    <form action="/admin/platform-mall/delete/<?php echo (int) $product['id']; ?>" method="POST" onsubmit="return confirm('确定删除该商品？');" style="margin-left:auto">
                        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                        <button type="submit" class="btn btn-sm btn-ghost-danger">删除</button>
                    </form>
                <?php else: ?>
                    <span class="help-text">子管理员自己定价的商品，在这里只能查看</span>
                <?php endif; ?>
            </div>
        </article>
        <?php endforeach; ?>
    </div>
    <?php endif; ?>

    <section class="pa-card pa-clip">
        <div class="pa-card-head">
            <h2>最近订单</h2>
            <label class="pa-filter">类型
                <select id="orderType"><option value="all">全部</option><option value="create">新开</option><option value="renew">续费</option></select>
            </label>
        </div>
        <?php if (empty($orders)): ?>
            <div class="pa-empty">暂无订单</div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>订单</th><th>用户</th><th>类型</th><th>商品</th><th class="num">金额</th><th>到期</th><th>下单时间</th><th>状态</th></tr></thead>
                <tbody id="orderRows">
                <?php foreach ($orders as $order): ?>
                    <tr data-action="<?php echo ($order['order_action'] ?? '') === 'renew' ? 'renew' : 'create'; ?>">
                        <td class="pa-mono">#<?php echo (int) $order['id']; ?></td>
                        <td><?php echo $h($order['username'] ?? '—'); ?></td>
                        <td class="nowrap"><?php echo $h($orderLabel($order)); ?></td>
                        <td><?php echo $order['product_name'] !== null ? $h($order['product_name']) : '<span class="pa-muted">已删除的商品</span>'; ?>
                            <?php if (!empty($order['network_name'])): ?><span class="pa-sub">网络「<?php echo $h($order['network_name']); ?>」<?php echo !empty($order['seat_count']) ? ' · ' . (int) $order['seat_count'] . ' 席' : ''; ?></span><?php endif; ?></td>
                        <td class="num nowrap"><b>¥<?php echo number_format($order['amount'], 2); ?></b></td>
                        <td class="nowrap"><?php echo $order['expiry_at'] ? $h(substr((string) $order['expiry_at'], 0, 10)) : '—'; ?></td>
                        <td class="nowrap pa-muted"><?php echo $h(substr((string) $order['created_at'], 0, 16)); ?></td>
                        <td><span class="pa-badge <?php echo $order['status'] === 'completed' ? 'ok' : 'warn'; ?>"><?php echo $order['status'] === 'completed' ? '已完成' : $h($order['status']); ?></span></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
    </section>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
