<?php
$userTitle = '我的网络';
$userPageHeading = '我的网络';
$activePage = 'networks';
$userRole = $_SESSION['user']['role'] ?? 'user';
$h = function ($v) { return htmlspecialchars((string) $v); };
$counts = ['all' => count($networks), 'active' => 0, 'soon' => 0, 'expired' => 0, 'deleted' => 0];
foreach ($networks as $n) { $counts[$n['state']]++; }
$filter = $_GET['s'] ?? 'all';
if (!isset($counts[$filter])) { $filter = 'all'; }
$shown = $filter === 'all' ? $networks : array_values(array_filter($networks, function ($n) use ($filter) { return $n['state'] === $filter; }));
$tabs = ['all' => '全部', 'active' => '正常', 'soon' => '30 天内到期', 'expired' => '宽限期'];
if ($counts['deleted'] > 0) { $tabs['deleted'] = '已注销'; }
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>我的网络</h1>
        <p>在商城开通的网络都在这里。点进网络管理成员授权，到期前在这里续费。</p>
    </div>
    <?php if ($userRole !== 'admin'): ?>
    <div class="u-head-acts"><a href="/user/platform-mall" class="u-btn primary">开通网络</a></div>
    <?php endif; ?>
</header>

<?php if ($networks): ?>
<nav class="u-seg" aria-label="按状态筛选" style="overflow-x:auto;flex-wrap:nowrap;max-width:100%">
    <?php foreach ($tabs as $key => $label): ?>
    <a href="?s=<?php echo $key; ?>" class="<?php echo $filter === $key ? 'is-on' : ''; ?>"<?php echo $filter === $key ? ' aria-current="true"' : ''; ?>><?php echo $label; ?> <span class="mono"><?php echo (int) $counts[$key]; ?></span></a>
    <?php endforeach; ?>
</nav>
<?php endif; ?>

<?php if (!$networks): ?>
<div class="u-card">
    <div class="u-empty">
        <i class="bi bi-diagram-3"></i>
        <b>还没有网络</b>
        <span>去平台商城开通一个网络，选好授权档位就能用。</span>
        <a href="/user/platform-mall" class="u-btn primary sm">前往平台商城</a>
    </div>
</div>
<?php elseif (!$shown): ?>
<div class="u-card"><div class="u-empty"><i class="bi bi-funnel"></i><b>这个状态下没有网络</b><a href="?s=all">看全部</a></div></div>
<?php else: ?>
<section class="u-grid" aria-label="网络列表">
    <?php foreach ($shown as $n):
        $state = $n['state'];
        $limit = $n['seat_limit_n'];
        $tight = $limit && $n['seats_left'] !== null && $n['seats_left'] <= max(1, (int) floor($limit * 0.15));
        $rp = $n['renew_products'][0] ?? null;
        $cardCls = $state === 'soon' ? ' warn' : ($state === 'expired' || $state === 'deleted' ? ' dim' : '');
    ?>
    <article class="u-card pad u-stack<?php echo $cardCls; ?>" style="gap:16px">
        <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:12px">
            <div style="min-width:0">
                <h2 class="u-h2" style="font-size:17px<?php echo in_array($state, ['expired', 'deleted'], true) ? ';color:var(--u-ink-2)' : ''; ?>"><?php echo $h($n['name']); ?></h2>
                <span class="mono muted" style="font-size:12px"><?php echo $h($n['network_id']); ?></span>
            </div>
            <?php if ($state === 'deleted'): ?><span class="u-badge bad">已注销</span>
            <?php elseif ($state === 'expired'): ?><span class="u-badge bad">已过期</span>
            <?php elseif ($state === 'soon'): ?><span class="u-badge warn"><?php echo max(0, (int) $n['days_left']); ?> 天后到期</span>
            <?php else: ?><span class="u-badge ok">正常</span><?php endif; ?>
        </div>

        <?php if ($state === 'expired'): ?>
            <p class="u-bad-text" style="margin:0;font-size:13px;line-height:1.6">成员授权已暂停。<?php echo !empty($n['grace_until']) ? '宽限到 ' . $h(substr((string) $n['grace_until'], 0, 10)) . '，之后网络会被注销，' : ''; ?>续费后自动恢复授权。</p>
        <?php elseif ($state !== 'deleted'): ?>
        <div class="u-stack tight">
            <div class="u-kv"><span>授权席位</span><span class="mono<?php echo $tight ? ' u-warn-text' : ''; ?>"><?php echo (int) $n['seats_used']; ?> / <?php echo $limit ? (int) $limit : '不限'; ?></span></div>
            <div class="u-meter<?php echo $tight ? ' warn' : ''; ?>"><i style="width: <?php echo (int) $n['seat_pct']; ?>%"></i></div>
            <?php if ($tight): ?><span class="u-warn-text" style="font-size:12px">只剩 <?php echo (int) $n['seats_left']; ?> 个席位，开通更大档位可以扩容</span><?php endif; ?>
        </div>
        <?php endif; ?>

        <div class="u-stack tight" style="padding-top:14px;border-top:1px solid var(--u-line-soft)">
            <?php if ($state === 'expired'): ?>
                <div class="u-kv"><span>暂停的成员</span><span><span class="mono"><?php echo (int) $n['suspended_count']; ?></span> 台</span></div>
            <?php else: ?>
                <div class="u-kv"><span>在线</span><span><?php if ($n['controller_ok']): ?><span class="mono"><?php echo (int) $n['online_count']; ?></span> 台<?php else: ?><span class="muted">控制器未连上</span><?php endif; ?></span></div>
            <?php endif; ?>
            <div class="u-kv"><span>到期</span><span class="mono<?php echo $state === 'soon' ? ' u-warn-text' : ''; ?>"><?php echo $n['expiry_date'] ? $h(substr((string) $n['expiry_date'], 0, 10)) : '长期'; ?></span></div>
            <?php if ($state !== 'expired'): ?>
            <div class="u-kv"><span>Moon</span><span class="<?php echo $n['moon_id'] ? 'mono' : 'muted'; ?>"><?php echo $n['moon_id'] ? $h($n['moon_id']) : '未设置'; ?></span></div>
            <?php endif; ?>
        </div>

        <div style="display:flex;flex-wrap:wrap;gap:8px;margin-top:auto">
            <?php if ($state !== 'expired' && $state !== 'deleted'): ?>
            <a href="/user/network-detail/<?php echo (int) $n['id']; ?>" class="u-btn sm<?php echo $state === 'soon' ? '' : ' primary'; ?>" style="flex:1 1 auto">管理成员</a>
            <?php endif; ?>
            <?php foreach ($n['renew_products'] as $i => $rp): ?>
            <form action="/user/platform-mall/renew/post" method="post" style="flex:1 1 auto;display:flex" onsubmit="return confirm('确认续费 ¥<?php echo number_format((float) $rp['price'], 2); ?> / <?php echo (int) $rp['duration_days']; ?> 天？');">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="network_id" value="<?php echo (int) $n['id']; ?>">
                <input type="hidden" name="product_id" value="<?php echo (int) $rp['id']; ?>">
                <button type="submit" class="u-btn sm<?php echo ($i === 0 && in_array($state, ['soon', 'expired'], true)) ? ' primary' : ''; ?>" style="flex:1 1 auto"><?php echo $state === 'expired' ? '续费恢复' : '续费'; ?> ¥<?php echo rtrim(rtrim(number_format((float) $rp['price'], 2, '.', ''), '0'), '.'); ?> / <?php echo (int) $rp['duration_days']; ?> 天</button>
            </form>
            <?php endforeach; ?>
        </div>
    </article>
    <?php endforeach; ?>
</section>
<?php endif; ?>

<a href="/user/node-management" class="u-card only-m" style="display:flex;align-items:center;gap:12px;padding:14px 16px;color:var(--u-ink)">
    <span style="flex:1 1 auto"><b style="display:block;font-weight:500">把自己的电脑加入网络</b><small class="muted">填节点地址，直接授权</small></span>
    <i class="bi bi-chevron-right muted" aria-hidden="true"></i>
</a>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
