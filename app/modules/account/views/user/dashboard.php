<?php
$userTitle = '仪表盘';
$userPageHeading = '仪表盘';
$activePage = 'dashboard';
$userBalance = $stats['balance'] ?? ($_SESSION['user']['balance'] ?? 0);
$userRole = $_SESSION['user']['role'] ?? 'user';
$isSub = $userRole === 'subadmin';
$isBuyer = in_array($userRole, ['subadmin', 'user'], true);
$storagedLicenseStatus = $storagedLicenseStatus ?? null;
$networkCards = $networkCards ?? [];
$todos = $todos ?? [];
$recentOrders = $recentOrders ?? [];
$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { return '¥' . number_format((float) $v, 2); };
$hour = (int) date('G');
$greet = $hour < 6 ? '夜深了' : ($hour < 12 ? '上午好' : ($hour < 18 ? '下午好' : '晚上好'));
$okNetworks = 0;
foreach ($networkCards as $c) {
    $okNetworks += in_array($c['state'], ['active', 'soon'], true) ? 1 : 0;
}
$seatLimitSum = 0;
$seatUnlimited = false;
foreach ($networkCards as $c) {
    if ($c['seat_limit_n'] === null) { $seatUnlimited = true; } else { $seatLimitSum += (int) $c['seat_limit_n']; }
}
$orderTypeLabel = function ($o) {
    $t = $o['product_type'] ?? '';
    if ($t === 'network') return ($o['order_action'] ?? 'create') === 'renew' ? '续费网络' : '开通网络';
    if ($t === 'storaged') return '储存端';
    if ($t === 'print_share') return '打印共享端';
    if ($t === 'exit_traffic') return '出口流量';
    return '购买节点';
};
$orderDesc = function ($o) use ($h) {
    $t = $o['product_type'] ?? '';
    if ($t === 'network') {
        $name = $o['network_name'] ?: ($o['result_network_name'] ?? $o['product_name']);
        return $h($name) . (!empty($o['seat_count']) ? ' · ' . (int) $o['seat_count'] . ' 个授权' : '');
    }
    if ($t === 'storaged' || $t === 'print_share') return $h($o['product_name']);
    if ($t === 'exit_traffic') return $h($o['product_name']) . (!empty($o['seat_count']) ? ' · 每月 ' . (int) $o['seat_count'] . ' GB' : '');
    return $h($o['product_name']) . (!empty($o['member_address']) ? ' · <span class="mono">' . $h($o['member_address']) . '</span>' : '');
};
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1><?php echo $greet; ?>，<?php echo $h($_SESSION['user']['username'] ?? ''); ?></h1>
        <p>
            <?php if ($networkCards): ?><?php echo $okNetworks; ?> 个网络运行正常<?php else: ?>还没有网络<?php endif; ?><?php echo $todos ? '，有 ' . count($todos) . ' 件事等你处理。' : '，暂时没有要处理的事。'; ?>
        </p>
    </div>
    <?php if ($isBuyer): ?>
    <div class="u-head-acts">
        <?php if ($isSub): ?><a href="/user/team" class="u-btn">邀请用户</a><?php endif; ?>
        <a href="/user/platform-mall" class="u-btn primary">开通网络</a>
    </div>
    <?php endif; ?>
</header>

<section class="u-stats<?php echo !empty($cloudUsage) ? ' five' : ''; ?>" aria-label="账户概况">
    <div class="u-card dark u-stat hero">
        <span class="lab">账户余额</span>
        <span class="val"><?php echo $money($userBalance); ?></span>
        <span class="foot"><?php if ($userRole !== 'admin'): ?><a href="/user/recharge-code">卡密充值</a><?php endif; ?><a href="/user/orders" style="color:var(--u-night-link)">查看流水</a></span>
    </div>
    <div class="u-card u-stat">
        <span class="lab">在线成员</span>
        <span class="val"><?php echo (int) ($stats['online_users'] ?? 0); ?><?php if ($networkCards): ?><small>/ <?php echo (int) ($totalSeatsUsed ?? 0); ?> 已授权</small><?php endif; ?></span>
        <?php $onlinePct = ($totalSeatsUsed ?? 0) > 0 ? min(100, (int) round(($stats['online_users'] ?? 0) * 100 / $totalSeatsUsed)) : 0; ?>
        <div class="u-meter"><i style="width: <?php echo $onlinePct; ?>%"></i></div>
    </div>
    <?php if ($isSub): ?>
    <div class="u-card u-stat">
        <span class="lab">下属用户</span>
        <span class="val"><?php echo (int) ($subCount ?? 0); ?></span>
        <span class="foot"><?php echo (int) ($subNewWeek ?? 0) > 0 ? '本周新增 ' . (int) $subNewWeek . ' 人' : '本周没有新增'; ?></span>
    </div>
    <div class="u-card u-stat">
        <span class="lab">节点商品</span>
        <span class="val"><?php echo (int) ($nodeListed ?? 0); ?><small>/ <?php echo count($nodeProductRows ?? []); ?> 已上架</small></span>
        <span class="foot"><a href="/user/node-pricing">去定价</a></span>
    </div>
    <?php else: ?>
    <div class="u-card u-stat">
        <span class="lab">我的网络</span>
        <span class="val"><?php echo count($networkCards); ?></span>
        <span class="foot"><?php echo (int) ($stats['remaining_days'] ?? 0) > 0 ? '最近一个 ' . (int) $stats['remaining_days'] . ' 天后到期' : '—'; ?></span>
    </div>
    <div class="u-card u-stat">
        <span class="lab">总订单</span>
        <span class="val"><?php echo (int) ($stats['total_orders'] ?? 0); ?></span>
        <span class="foot"><a href="/user/orders">查看订单</a></span>
    </div>
    <?php endif; ?>
    <?php if (!empty($cloudUsage)): $cu = $cloudUsage; ?>
    <div class="u-card u-stat" id="dashboardCloudUsage">
        <span class="lab">项目云端</span>
        <span class="val" style="font-size:22px"><span data-cloud-used aria-live="polite">读取中…</span><small data-cloud-quota><?php if ($cu['quota'] > 0): ?> / <?php echo $h(\App\Services\ProjectCloudService::human($cu['quota'])); ?><?php endif; ?></small></span>
        <div class="u-meter" hidden><i></i></div>
        <span class="foot">
            <?php if ($cu['mode'] === 'grace' || $cu['mode'] === 'paid'): ?><span style="color:var(--u-bad-ink)">会员已过期，只能取回</span>
            <?php elseif (!empty($cu['sub'])): ?>含扩容 <?php echo (int) $cu['sub']['gb']; ?> GB<?php echo (int) $cu['sub']['auto_renew'] ? '（连续订阅）' : ''; ?>
            <?php else: ?><span data-cloud-near-full style="color:var(--u-bad-ink)" hidden>快满了</span>
            <?php endif; ?>
            <a href="/user/storaged-members?tab=cloud">查看与扩容</a>
        </span>
    </div>
    <script>
    (function () {
        var card = document.getElementById('dashboardCloudUsage');
        var used = card.querySelector('[data-cloud-used]');
        fetch('/user/dashboard/cloud-usage', { credentials: 'same-origin' })
            .then(function (response) {
                if (!response.ok) { throw new Error('cloud usage unavailable'); }
                return response.json();
            })
            .then(function (data) {
                used.textContent = data.used;
                card.querySelector('[data-cloud-quota]').textContent = data.quota ? ' / ' + data.quota : '';
                if (data.quota) {
                    var meter = card.querySelector('.u-meter');
                    meter.hidden = false;
                    var fill = meter.querySelector('i');
                    fill.style.width = data.percent + '%';
                    if (data.percent >= 90) {
                        fill.style.background = 'var(--u-bad-ink)';
                        var warning = card.querySelector('[data-cloud-near-full]');
                        if (warning) { warning.hidden = false; }
                    }
                }
            })
            .catch(function () { used.textContent = '暂不可用'; });
    })();
    </script>
    <?php endif; ?>
</section>

<div class="u-row">
    <section class="u-card clip main">
        <div class="u-card-head"><h2>我的网络</h2><a href="/user/networks">全部网络</a></div>
        <?php if (!$networkCards): ?>
            <div class="u-empty"><i class="bi bi-diagram-3"></i><b>还没有网络</b><span>在商城开通一个网络，就能把设备连起来。</span><?php if ($isBuyer): ?><a href="/user/platform-mall" class="u-btn primary sm">去开通</a><?php endif; ?></div>
        <?php else: ?>
        <div class="u-list">
            <?php foreach (array_slice($networkCards, 0, 5) as $c): ?>
            <a class="u-netrow" href="/user/network-detail/<?php echo (int) $c['id']; ?>">
                <span class="name"><b><?php echo $h($c['name']); ?></b><small><?php echo $h($c['network_id']); ?></small></span>
                <span class="seat">
                    <span class="u-kv"><span>授权</span><span class="mono"><?php echo (int) $c['seats_used']; ?> / <?php echo $c['seat_limit_n'] ? (int) $c['seat_limit_n'] : '不限'; ?></span></span>
                    <span class="u-meter<?php echo $c['seat_pct'] >= 85 && $c['seat_limit_n'] ? ' warn' : ''; ?>"><i style="width: <?php echo (int) $c['seat_pct']; ?>%"></i></span>
                </span>
                <?php if ($c['state'] === 'expired'): ?><span class="u-badge bad">已过期</span>
                <?php elseif ($c['state'] === 'soon'): ?><span class="u-badge warn"><?php echo max(0, (int) $c['days_left']); ?> 天后到期</span>
                <?php elseif ($c['days_left'] !== null): ?><span class="u-badge ok">剩 <?php echo (int) $c['days_left']; ?> 天</span>
                <?php else: ?><span class="u-badge ok">长期</span><?php endif; ?>
            </a>
            <?php endforeach; ?>
        </div>
        <?php endif; ?>
    </section>

    <section class="u-card clip side">
        <div class="u-card-head"><h2>待处理</h2><?php if ($todos): ?><span class="u-badge warn"><?php echo count($todos); ?></span><?php endif; ?></div>
        <?php if (!$todos): ?>
            <div class="u-empty"><i class="bi bi-check2-circle"></i><b>都处理好了</b></div>
        <?php else: ?>
        <div class="u-list">
            <?php foreach ($todos as $t): ?>
            <a class="u-li" href="<?php echo $h($t['href']); ?>">
                <span class="u-dot <?php echo $t['level'] === 'warn' ? 'warn' : 'off'; ?>" aria-hidden="true"></span>
                <span><b><?php echo $h($t['title']); ?></b><small><?php echo $h($t['text']); ?></small></span>
            </a>
            <?php endforeach; ?>
        </div>
        <?php endif; ?>
    </section>
</div>

<?php if ($isBuyer): ?>
<div class="u-row">
    <section class="u-card clip main">
        <div class="u-card-head"><h2>最近订单</h2><a href="/user/orders">全部订单</a></div>
        <?php if (!$recentOrders): ?>
            <div class="u-empty"><i class="bi bi-receipt"></i><b>还没有订单</b></div>
        <?php else: ?>
        <div class="u-scroll">
            <table class="u-table">
                <thead><tr><th>订单</th><th>类型</th><th>内容</th><th class="num">金额</th><th>时间</th></tr></thead>
                <tbody>
                <?php foreach ($recentOrders as $o): ?>
                    <tr>
                        <td class="mono"><a href="/user/order-detail/<?php echo (int) $o['id']; ?>">#<?php echo (int) $o['id']; ?></a></td>
                        <td><span class="u-badge"><?php echo $orderTypeLabel($o); ?></span></td>
                        <td><?php echo $orderDesc($o); ?></td>
                        <td class="num mono"><?php echo $money($o['amount']); ?></td>
                        <td class="muted"><?php echo $h(date('m-d H:i', strtotime($o['created_at']))); ?></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
    </section>

    <?php if ($isSub): ?>
    <section class="u-card pad side u-stack">
        <h2 class="u-h2">邀请下属</h2>
        <p class="muted" style="margin:0;font-size:13px;line-height:1.6">用户通过这个链接注册，就会绑定为你的下属，能在商城买你上架的节点。</p>
        <?php if (!empty($registerLink)): ?>
        <label for="inviteLink" class="u-help">邀请链接</label>
        <div class="u-inline">
            <input id="inviteLink" class="u-input mono" style="font-size:12px" readonly value="<?php echo $h($registerLink); ?>">
            <button type="button" class="u-btn" data-copy="#inviteLink">复制</button>
        </div>
        <?php endif; ?>
        <a href="/user/team" class="u-btn block">给下属充值</a>
    </section>
    <?php else: ?>
    <section class="u-card pad side u-stack">
        <h2 class="u-h2">快捷入口</h2>
        <a href="/user/node-management" class="u-btn block">节点接入</a>
        <a href="/projects" class="u-btn block">下载 XT 软件</a>
        <?php if (!empty($wechatId)): ?>
        <p class="muted" style="margin:0;font-size:13px">需要帮助？微信 <span class="mono"><?php echo $h($wechatId); ?></span><?php echo !empty($wechatName) ? '（' . $h($wechatName) . '）' : ''; ?></p>
        <?php endif; ?>
    </section>
    <?php endif; ?>
</div>
<?php endif; ?>

<?php if (is_array($storagedLicenseStatus)): $st = $storagedLicenseStatus; ?>
<section class="u-card pad" aria-label="储存端" style="display:flex;flex-wrap:wrap;align-items:center;gap:12px 28px">
    <?php if (empty($st['purchased'])): ?>
        <span class="u-badge">还没有储存端使用权</span>
        <span class="muted">XT 储存端需先在商城开通使用权，再到软件里登录并激活本机。</span>
        <a href="/user/platform-mall" class="u-btn sm" style="margin-left:auto">前往购买</a>
    <?php else: ?>
        <?php if (!empty($st['disabled'])): ?><span class="u-badge bad">储存端授权已停用</span>
        <?php elseif (!empty($st['expired'])): ?><span class="u-badge bad">储存端授权已过期</span>
        <?php elseif (empty($st['bound'])): ?><span class="u-badge warn">储存端尚未激活</span>
        <?php else: ?><span class="u-badge ok">储存端授权有效</span><?php endif; ?>
        <span><span class="muted">绑定电脑</span>　<?php echo !empty($st['bound']) ? $h($st['machine_name']) : '未激活'; ?></span>
        <?php if (!empty($st['expires_at'])): ?><span><span class="muted">有效期至</span>　<span class="mono"><?php echo $h(substr((string) $st['expires_at'], 0, 10)); ?></span></span><?php endif; ?>
        <?php if (($st['daily_code'] ?? '') !== ''): ?><span><span class="muted">今日对码</span>　<span class="u-code"><?php echo $h($st['daily_code']); ?></span></span><?php endif; ?>
        <a href="/user/storaged-members" class="u-btn sm" style="margin-left:auto">管理储存端</a>
    <?php endif; ?>
</section>
<?php endif; ?>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
