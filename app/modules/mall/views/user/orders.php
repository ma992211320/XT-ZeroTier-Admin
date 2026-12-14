<?php
$userTitle = '订单与流水';
$userPageHeading = '订单与流水';
$activePage = 'orders';
$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { return '¥' . number_format((float) $v, 2); };
$tab = ($_GET['tab'] ?? '') === 'ledger' ? 'ledger' : 'orders';

$typeOf = function ($o) {
    $t = $o['product_type'] ?? '';
    if ($t === 'network') return ($o['order_action'] ?? 'create') === 'renew' ? 'renew' : 'create';
    if ($t === 'storaged') return 'storaged';
    if ($t === 'print_share') return 'print_share';
    if ($t === 'exit_traffic') return 'exit_traffic';
    return 'node';
};
$typeNames = ['create' => '开通网络', 'renew' => '续费网络', 'node' => '购买节点', 'storaged' => '储存端', 'exit_traffic' => '出口流量', 'print_share' => '打印共享端'];
$txKind = function ($t) {
    $d = (string) ($t['description'] ?? '');
    if (strpos($d, '打印收入 #') === 0) return ['打印收入', 'ok'];
    if (strpos($d, '打印退款 #') === 0) return ['打印退款', 'ok'];
    if (strpos($d, '打印消费 #') === 0) return ['打印消费', ''];
    if ($t['type'] === 'recharge') return strpos($d, '卡密') !== false ? ['卡密充值', 'ok'] : ['充值', 'ok'];
    if (strpos($d, '为下属用户') === 0) return ['给下属充值', 'warn'];
    return ['商城消费', ''];
};

// 本月汇总
$monthStart = strtotime(date('Y-m-01'));
$sumIn = 0; $sumMall = 0; $sumSub = 0;
foreach ($transactions as $t) {
    if (strtotime($t['created_at']) < $monthStart) continue;
    if ($t['type'] === 'recharge') { $sumIn += (float) $t['amount']; continue; }
    if (strpos((string) $t['description'], '为下属用户') === 0) { $sumSub += (float) $t['amount']; } else { $sumMall += (float) $t['amount']; }
}
$isSub = ($_SESSION['user']['role'] ?? '') === 'subadmin';

// 订单筛选
$fType = $_GET['type'] ?? '';
$fRange = $_GET['range'] ?? '90';
$since = ['30' => strtotime('-30 days'), '90' => strtotime('-90 days'), 'all' => 0][$fRange] ?? strtotime('-90 days');
$shown = array_values(array_filter($orders, function ($o) use ($fType, $since, $typeOf) {
    return ($fType === '' || $typeOf($o) === $fType) && strtotime($o['created_at']) >= $since;
}));
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>订单与流水</h1>
        <p>商城订单和每一笔余额变动都在这里<?php echo $isSub ? '，包括你给下属的充值' : ''; ?>。</p>
    </div>
</header>

<section class="u-stats" aria-label="本月汇总">
    <div class="u-card u-stat hero"><span class="lab">当前余额</span><span class="val" style="font-size:24px"><?php echo $money($userBalance); ?></span><span class="foot"><a href="/user/recharge-code">卡密充值</a></span></div>
    <div class="u-card u-stat"><span class="lab">本月充值</span><span class="val" style="font-size:24px;color:var(--u-accent-ink)">+<?php echo $money($sumIn); ?></span></div>
    <div class="u-card u-stat"><span class="lab">本月商城消费</span><span class="val" style="font-size:24px">−<?php echo $money($sumMall); ?></span></div>
    <?php if ($isSub): ?><div class="u-card u-stat"><span class="lab">本月给下属充值</span><span class="val" style="font-size:24px">−<?php echo $money($sumSub); ?></span></div><?php endif; ?>
</section>

<nav class="u-tabs" aria-label="切换">
    <a href="?tab=orders" class="<?php echo $tab === 'orders' ? 'is-on' : ''; ?>"<?php echo $tab === 'orders' ? ' aria-current="true"' : ''; ?>>商城订单 <span class="mono muted" style="font-weight:400;font-size:13px"><?php echo count($orders); ?></span></a>
    <a href="?tab=ledger" class="<?php echo $tab === 'ledger' ? 'is-on' : ''; ?>"<?php echo $tab === 'ledger' ? ' aria-current="true"' : ''; ?>>余额流水 <span class="mono muted" style="font-weight:400;font-size:13px"><?php echo count($transactions); ?></span></a>
</nav>

<?php if ($tab === 'orders'): ?>
<section class="u-card clip">
    <form method="get" style="display:flex;flex-wrap:wrap;gap:10px;padding:14px 20px;border-bottom:1px solid var(--u-line-soft)">
        <input type="hidden" name="tab" value="orders">
        <label for="fType" class="sr-only">订单类型</label>
        <select id="fType" name="type" class="u-select" style="width:auto;height:40px" onchange="this.form.submit()">
            <option value="">全部类型</option>
            <?php foreach ($typeNames as $k => $v): ?><option value="<?php echo $k; ?>" <?php echo $fType === $k ? 'selected' : ''; ?>><?php echo $v; ?></option><?php endforeach; ?>
        </select>
        <label for="fRange" class="sr-only">时间范围</label>
        <select id="fRange" name="range" class="u-select" style="width:auto;height:40px" onchange="this.form.submit()">
            <option value="30" <?php echo $fRange === '30' ? 'selected' : ''; ?>>最近 30 天</option>
            <option value="90" <?php echo $fRange === '90' ? 'selected' : ''; ?>>最近 90 天</option>
            <option value="all" <?php echo $fRange === 'all' ? 'selected' : ''; ?>>全部</option>
        </select>
        <noscript><button type="submit" class="u-btn sm">筛选</button></noscript>
    </form>
    <?php if (!$shown): ?>
        <div class="u-empty"><i class="bi bi-receipt"></i><b><?php echo $orders ? '这个范围内没有订单' : '还没有订单'; ?></b><?php if (!$orders): ?><a href="/user/platform-mall" class="u-btn primary sm">去商城看看</a><?php endif; ?></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table">
            <thead><tr><th>订单</th><th>类型</th><th>内容</th><th class="num">金额</th><th>状态</th><th>到期</th><th>时间</th><th><span class="sr-only">操作</span></th></tr></thead>
            <tbody>
            <?php foreach ($shown as $o): $ty = $typeOf($o); ?>
                <tr>
                    <td class="mono">#<?php echo (int) $o['id']; ?></td>
                    <td><span class="u-badge"><?php echo $typeNames[$ty]; ?></span></td>
                    <td>
                        <?php if ($ty === 'create' || $ty === 'renew'): ?>
                            <?php echo $h($o['network_name'] ?: ($o['product_name'] ?? '')); ?><span class="sub"><?php echo $h($o['product_name']); ?><?php echo !empty($o['seat_count']) ? ' · ' . (int) $o['seat_count'] . ' 个授权' : ''; ?><?php echo !empty($o['zt_network_id']) ? ' · ' . $h($o['zt_network_id']) : ''; ?></span>
                        <?php elseif ($ty === 'node'): ?>
                            <?php echo $h($o['product_name']); ?><span class="sub mono"><?php echo $h($o['member_address'] ?? ''); ?></span>
                        <?php else: ?>
                            <?php echo $h($o['product_name']); ?><span class="sub"><?php echo (int) ($o['duration_days'] ?? 0); ?> 天</span>
                        <?php endif; ?>
                    </td>
                    <td class="num mono"><?php echo $money($o['amount']); ?></td>
                    <td><?php if ($o['status'] === 'completed'): ?><span class="u-badge ok">已完成</span><?php elseif ($o['status'] === 'pending'): ?><span class="u-badge warn">处理中</span><?php else: ?><span class="u-badge bad" title="<?php echo $h($o['fail_reason'] ?? ''); ?>">失败</span><?php endif; ?></td>
                    <td class="<?php echo !empty($o['expiry_at']) ? 'mono' : 'muted'; ?>"><?php echo !empty($o['expiry_at']) ? $h(substr((string) $o['expiry_at'], 0, 10)) : '—'; ?></td>
                    <td class="muted"><?php echo $h(date('Y-m-d H:i', strtotime($o['created_at']))); ?></td>
                    <td class="acts"><a href="/user/order-detail/<?php echo (int) $o['id']; ?>" class="u-btn sm ghost">详情</a></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <div class="u-card-foot"><span>共 <?php echo count($shown); ?> 笔</span></div>
    <?php endif; ?>
</section>
<?php else: ?>
<section class="u-card clip">
    <?php if (!$transactions): ?>
        <div class="u-empty"><i class="bi bi-credit-card"></i><b>还没有余额变动</b></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table">
            <thead><tr><th>时间</th><th>类型</th><th>说明</th><th class="num">变动</th></tr></thead>
            <tbody>
            <?php foreach ($transactions as $t): $k = $txKind($t); $in = $t['type'] === 'recharge'; ?>
                <tr>
                    <td class="muted"><?php echo $h(date('Y-m-d H:i', strtotime($t['created_at']))); ?></td>
                    <td><span class="u-badge <?php echo $k[1]; ?>"><?php echo $k[0]; ?></span></td>
                    <td style="white-space:normal"><?php echo $h($t['description']); ?></td>
                    <td class="num mono" style="<?php echo $in ? 'color:var(--u-accent-ink)' : ''; ?>"><?php echo ($in ? '+' : '−') . $money($t['amount']); ?></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</section>
<?php endif; ?>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
