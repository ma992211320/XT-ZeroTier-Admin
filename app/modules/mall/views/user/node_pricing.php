<?php
$userTitle = '节点定价';
$userPageHeading = '节点定价';
$activePage = 'node-pricing';
$h = function ($v) { return htmlspecialchars((string) $v); };
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>节点定价</h1>
        <p>给自己的网络定一个节点价格并上架。下属用户买了以后，设备加入网络会被自动授权。</p>
    </div>
</header>

<section class="u-card pad-lg u-steps" aria-label="流程">
    <div class="u-step"><span class="n">1</span><span><b>邀请用户</b><small>在「下属用户」分享邀请链接，注册后成为你的下属</small></span></div>
    <div class="u-step"><span class="n">2</span><span><b>给下属充值</b><small>从你的余额划给他们</small></span></div>
    <div class="u-step"><span class="n">3</span><span><b>下属自助购买</b><small>填节点地址下单，加入网络即授权</small></span></div>
</section>

<?php if (empty($networkRows)): ?>
<div class="u-card">
    <div class="u-empty">
        <i class="bi bi-diagram-3"></i>
        <b>还没有可以定价的网络</b>
        <span>先在平台商城开通网络，再回来给它上架节点商品。</span>
        <a href="/user/platform-mall" class="u-btn primary sm">前往平台商城</a>
    </div>
</div>
<?php else: ?>
<div class="u-grid wide">
    <?php foreach ($networkRows as $row):
        $network = $row['network'];
        $product = $row['product'];
        $active = $product && !empty($product['is_active']);
        $nid = (int) $network['id'];
        $left = $row['seats_left'];
        $tight = $left !== null && $left <= 1;
        $priceVal = $product ? number_format((float) $product['price'], 2, '.', '') : '';
        $daysVal = $product ? (int) $product['duration_days'] : 30;
    ?>
    <form class="u-card pad-lg u-stack<?php echo $active ? '' : ' dashed'; ?>" action="/user/node-pricing/post" method="post" style="gap:16px">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="network_id" value="<?php echo $nid; ?>">
        <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:12px">
            <div style="min-width:0">
                <h2 class="u-h2" style="font-size:17px"><?php echo $h($network['name']); ?></h2>
                <span class="mono muted" style="font-size:12px"><?php echo $h($network['network_id']); ?> · <?php echo $left === null ? '不限席位' : '剩 ' . (int) $left . ' 个席位'; ?></span>
            </div>
            <label style="display:flex;align-items:center;gap:8px">
                <span class="u-badge js-state <?php echo $active ? 'ok' : ''; ?>"><?php echo $active ? '已上架' : '未上架'; ?></span>
                <input type="checkbox" class="u-toggle js-active" name="is_active" value="1" <?php echo $active ? 'checked' : ''; ?> aria-label="上架<?php echo $h($network['name']); ?>的节点商品">
            </label>
        </div>
        <div class="u-field"><label class="u-label" for="pn-<?php echo $nid; ?>">商品名称</label><input id="pn-<?php echo $nid; ?>" type="text" name="name" class="u-input" maxlength="100" value="<?php echo $h($product['name'] ?? ($network['name'] . ' 节点授权')); ?>"></div>
        <div class="u-form-2">
            <div class="u-field"><label class="u-label" for="pp-<?php echo $nid; ?>">价格（元）</label><input id="pp-<?php echo $nid; ?>" type="number" name="price" class="u-input mono js-price" step="0.01" min="0" value="<?php echo $h($priceVal); ?>" placeholder="0.00" required></div>
            <div class="u-field"><label class="u-label" for="pd-<?php echo $nid; ?>">授权天数</label><input id="pd-<?php echo $nid; ?>" type="number" name="duration_days" class="u-input mono js-days" min="1" value="<?php echo $daysVal; ?>" required></div>
        </div>
        <?php if ($tight): ?>
        <p class="u-alert warn" style="margin:0">席位只剩 <?php echo (int) $left; ?> 个，卖完后下属会买不了。可以先去商城开通更大档位的网络。</p>
        <?php else: ?>
        <div class="u-summary" style="flex-direction:row;justify-content:space-between"><span class="muted">下属在商城看到</span><span><span class="mono js-preview-price">¥<?php echo $priceVal !== '' ? $h($priceVal) : '—'; ?></span> / <span class="js-preview-days"><?php echo $daysVal; ?></span> 天</span></div>
        <?php endif; ?>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px">
            <span class="muted" style="font-size:12px"><?php echo $product ? '已售 ' . (int) $row['sold'] . ' 个' : '填好价格并打开上架开关'; ?></span>
            <button type="submit" class="u-btn<?php echo $product ? ' primary' : ''; ?>">保存</button>
        </div>
    </form>
    <?php endforeach; ?>
</div>
<?php endif; ?>

<?php ob_start(); ?>
<script>
document.querySelectorAll('form .js-active').forEach(function (cb) {
    var form = cb.closest('form');
    var badge = form.querySelector('.js-state');
    cb.addEventListener('change', function () {
        badge.textContent = cb.checked ? '上架（未保存）' : '下架（未保存）';
        badge.className = 'u-badge js-state ' + (cb.checked ? 'warn' : '');
    });
    var price = form.querySelector('.js-price'), days = form.querySelector('.js-days');
    var pp = form.querySelector('.js-preview-price'), pd = form.querySelector('.js-preview-days');
    if (pp) price.addEventListener('input', function () { pp.textContent = price.value ? '¥' + (parseFloat(price.value) || 0).toFixed(2) : '—'; });
    if (pd) days.addEventListener('input', function () { pd.textContent = days.value || '—'; });
});
</script>
<?php $userExtraScripts = ob_get_clean(); include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
