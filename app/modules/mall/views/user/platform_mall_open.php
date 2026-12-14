<?php
$userTitle = '开通网络';
$userPageHeading = '开通网络';
$activePage = 'platform-mall';
$userBalance = $balance ?? ($_SESSION['user']['balance'] ?? 0);
$tiers = $product['tiers'] ?? [];
$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { return '¥' . number_format((float) $v, 2); };
$canPay = false;
$firstAffordable = null;
foreach ($tiers as $i => $tier) {
    if ((float) $userBalance >= (float) $tier['price']) {
        $canPay = true;
        if ($firstAffordable === null) { $firstAffordable = $i; }
    }
}
// 商城卡片里选好的档位（?tier=档位编号）余额够就默认选中它
$wantTier = (int) ($_GET['tier'] ?? 0);
foreach ($tiers as $i => $tier) {
    if ((int) $tier['id'] === $wantTier && (float) $userBalance >= (float) $tier['price']) { $firstAffordable = $i; }
}
$tierLabel = function ($tier) { return (int) $tier['seats'] > 0 ? (int) $tier['seats'] . ' 个授权' : '不限授权'; };
$expiry = date('Y-m-d', time() + (int) $product['duration_days'] * 86400);
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<nav class="u-crumb" aria-label="位置"><a href="/user/platform-mall">平台商城</a>/　开通网络</nav>

<header class="u-head">
    <div>
        <h1>开通「<?php echo $h($product['name']); ?>」</h1>
        <p>起个名字、选好授权档位就能开通。IP 池、路由和 IPv4 分配由平台自动配置，不能自选网段。</p>
    </div>
</header>

<?php if (empty($tiers)): ?>
<div class="u-card pad-lg u-stack">
    <div class="u-alert bad"><i class="bi bi-exclamation-triangle"></i><span>这个商品还没配置授权档位，请联系管理员。</span></div>
    <a href="/user/platform-mall" class="u-btn" style="align-self:flex-start">返回商城</a>
</div>
<?php else: ?>
<form action="/user/platform-mall/purchase/post" method="post" id="open-network-form" class="u-row">
    <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
    <input type="hidden" name="product_id" value="<?php echo (int) $product['id']; ?>">
    <input type="hidden" name="from" value="open">
    <input type="hidden" name="server_id" id="server_id" value="<?php echo (int) $product['server_id']; ?>">

    <section class="u-card pad-lg main u-stack" style="gap:24px">
        <div class="u-field">
            <label class="u-label" for="network_name" style="font-size:14px">网络名称</label>
            <input type="text" id="network_name" name="network_name" class="u-input big" required minlength="2" maxlength="50" placeholder="比如：仓库监控" autocomplete="off">
            <span class="u-help" id="name-check-msg">输入后自动检查名称能不能用</span>
        </div>

        <fieldset style="margin:0;padding:0;border:0" class="u-stack tight">
            <legend class="u-label" style="padding:0;margin-bottom:10px;font-size:14px">授权档位</legend>
            <?php foreach ($tiers as $i => $tier): $afford = (float) $userBalance >= (float) $tier['price']; ?>
            <label class="u-opt">
                <input type="radio" name="tier_id" value="<?php echo (int) $tier['id']; ?>" data-price="<?php echo (float) $tier['price']; ?>" data-label="<?php echo $h($tierLabel($tier)); ?>" <?php echo $i === $firstAffordable ? 'checked' : ''; ?> <?php echo $afford ? '' : 'disabled'; ?>>
                <span class="grow"><b><?php echo $h($tierLabel($tier)); ?></b><?php if (!$afford): ?><small class="u-bad-text">余额不足</small><?php endif; ?></span>
                <span class="mono" style="font-size:16px"><?php echo $money($tier['price']); ?></span>
            </label>
            <?php endforeach; ?>
        </fieldset>
        <?php if (!$canPay): ?>
            <div class="u-alert bad"><i class="bi bi-exclamation-triangle"></i><span>余额不够任何一个档位。<a href="/user/recharge-code">用卡密充值</a>，或联系上级给你充值。</span></div>
        <?php endif; ?>
    </section>

    <aside class="u-card pad-lg side u-stack" aria-label="订单确认" style="gap:16px">
        <h2 class="u-h2">确认订单</h2>
        <div class="u-stack tight" style="gap:12px">
            <div class="u-kv" style="font-size:14px"><span>网络名称</span><span id="sumName" class="muted">未填写</span></div>
            <div class="u-kv" style="font-size:14px"><span>档位</span><span id="sumTier">—</span></div>
            <div class="u-kv" style="font-size:14px"><span>有效期</span><span><?php echo (int) $product['duration_days']; ?> 天，到 <span class="mono"><?php echo $expiry; ?></span></span></div>
            <div class="u-kv" style="font-size:14px"><span>服务器</span><span><?php echo $h($product['server_name'] ?? '-'); ?></span></div>
        </div>
        <div class="u-stack tight" style="gap:10px;padding-top:16px;border-top:1px solid var(--u-line-soft)">
            <div class="u-kv" style="font-size:14px"><span>当前余额</span><span class="mono"><?php echo $money($userBalance); ?></span></div>
            <div class="u-kv" style="font-size:14px"><span>本次支付</span><span class="mono" id="sumPay">—</span></div>
            <div class="u-kv" style="font-size:14px;font-weight:500"><span style="color:var(--u-ink)">支付后余额</span><span class="mono" id="sumLeft">—</span></div>
        </div>
        <button type="submit" class="u-btn primary block lg" id="payBtn" <?php echo $canPay ? '' : 'disabled'; ?>>确认开通并支付</button>
        <a href="/user/platform-mall" class="u-btn block">返回商城</a>
    </aside>
</form>
<?php endif; ?>

<?php
$csrfJs = json_encode($csrfToken);
$balJs = json_encode((float) $userBalance);
$userExtraScripts = <<<HTML
<script>
(function () {
    var csrf = {$csrfJs}, bal = {$balJs};
    var nameInput = document.getElementById('network_name');
    var msg = document.getElementById('name-check-msg');
    if (!nameInput) return;
    var fmt = function (n) { return '¥' + n.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 }); };
    function sum() {
        var v = nameInput.value.trim();
        var sn = document.getElementById('sumName');
        sn.textContent = v || '未填写';
        sn.className = v ? '' : 'muted';
        var t = document.querySelector('input[name="tier_id"]:checked');
        var btn = document.getElementById('payBtn');
        if (!t) return;
        var p = parseFloat(t.dataset.price) || 0;
        document.getElementById('sumTier').textContent = t.dataset.label;
        document.getElementById('sumPay').textContent = '−' + fmt(p);
        document.getElementById('sumLeft').textContent = fmt(bal - p);
        btn.textContent = '确认开通并支付 ' + fmt(p);
    }
    document.querySelectorAll('input[name="tier_id"]').forEach(function (r) { r.addEventListener('change', sum); });
    var timer;
    function checkName() {
        var name = nameInput.value.trim();
        if (name.length < 2) { msg.textContent = '输入后自动检查名称能不能用'; msg.style.color = ''; return; }
        var body = new URLSearchParams();
        body.set('csrf_token', csrf);
        body.set('server_id', document.getElementById('server_id').value);
        body.set('name', name);
        fetch('/user/platform-mall/check-name', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: body })
            .then(function (r) { return r.json(); })
            .then(function (data) {
                msg.textContent = data.message || '';
                msg.style.color = data.available ? 'var(--u-accent-ink)' : 'var(--u-bad-ink)';
            });
    }
    nameInput.addEventListener('input', function () { sum(); clearTimeout(timer); timer = setTimeout(checkName, 400); });
    sum();
})();
</script>
HTML;
include APP_DIR . '/modules/account/views/user/layout_end.php';
