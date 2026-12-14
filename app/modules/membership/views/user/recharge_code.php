<?php
$userTitle = '卡密充值';
$userPageHeading = '卡密充值';
$activePage = 'recharge-code';
$userExtraHead = ($userExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/user-recharge.css?v=20261027a">';
$h = function ($v) { return htmlspecialchars((string) $v); };
$shopUrl = 'https://www.kufaka.com/shop/RWGPVZKU';
$money = function ($v) { $s = number_format((float) $v, 2); return substr($s, -3) === '.00' ? substr($s, 0, -3) : $s; };
$recentRedeems = $recentRedeems ?? [];
$denominations = $denominations ?? [];
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>卡密充值</h1>
        <p>每张卡密只能用一次，兑换成功立即到账。</p>
    </div>
</header>

<div class="rc-split">
    <form class="u-card rc-redeem" action="/user/recharge-code/post" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <div class="rc-redeem-head">
            <div>
                <h2 class="u-h2">兑换卡密</h2>
                <span class="muted">粘贴购买到的卡密，点兑换。</span>
            </div>
            <div class="rc-balance">
                <span class="muted">当前余额</span>
                <b class="mono">¥<?php echo number_format((float) $userBalance, 2); ?></b>
            </div>
        </div>

        <div class="u-stack tight">
            <label for="code" class="u-label">卡密</label>
            <div class="rc-input-row">
                <input type="text" id="code" name="code" class="u-input mono rc-code" required maxlength="80" autocomplete="off" placeholder="粘贴购买到的卡密" spellcheck="false" autofocus>
                <button type="submit" class="u-btn primary lg rc-submit">立即兑换</button>
            </div>
        </div>

        <div class="rc-history">
            <div class="rc-history-head"><span>最近兑换</span><a href="/user/orders?tab=ledger">全部流水</a></div>
            <?php if (!$recentRedeems): ?>
                <p class="muted rc-empty">还没有兑换过卡密。</p>
            <?php else: foreach ($recentRedeems as $row): ?>
                <div class="rc-history-row">
                    <span><?php echo $h(substr((string) $row['used_at'], 0, 16)); ?></span>
                    <b class="mono">+¥<?php echo number_format((float) $row['amount'], 2); ?></b>
                </div>
            <?php endforeach; endif; ?>
        </div>
    </form>

    <aside class="u-card dark rc-buy" aria-labelledby="rc-buy-title">
        <h2 class="u-h2" id="rc-buy-title">还没有卡密？</h2>
        <?php if ($denominations): ?>
        <div class="rc-denoms">
            <?php foreach ($denominations as $amount): ?>
            <div><span>面额</span><b class="mono">¥<?php echo $h($money($amount)); ?></b></div>
            <?php endforeach; ?>
        </div>
        <?php endif; ?>
        <ol class="rc-steps">
            <li><span>1</span>点下面的按钮去发卡网，选面额付款</li>
            <li><span>2</span>复制拿到的卡密</li>
            <li><span>3</span>回到左边粘贴兑换，马上到账</li>
        </ol>
        <a class="u-btn mint lg rc-buy-btn" href="<?php echo $h($shopUrl); ?>" target="_blank" rel="noopener noreferrer">前往发卡网购买<i class="bi bi-box-arrow-up-right" aria-hidden="true"></i></a>
        <p class="rc-note">卡密转给别人等于把余额给对方，请尽快兑换。</p>
    </aside>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
