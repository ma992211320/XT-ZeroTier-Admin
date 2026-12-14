<?php
$userTitle = '平台商城';
$userPageHeading = '平台商城';
$activePage = 'platform-mall';
$userBalance = $balance ?? ($_SESSION['user']['balance'] ?? 0);
$isRegularUser = ($_SESSION['user']['role'] ?? '') === 'user';
$parentSubadmin = $parentSubadmin ?? null;
$storagedStatus = $storagedStatus ?? null;
$exitAllowance = $exitAllowance ?? null;
$ownedNodes = $ownedNodes ?? [];
$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { return '¥' . number_format((float) $v, 2); };
$gb = function ($bytes) { $v = (float) $bytes / 1073741824; return ($v >= 100 ? number_format($v, 0, '.', '') : rtrim(rtrim(number_format($v, 2, '.', ''), '0'), '.')) . ' GB'; };
$dateIn = function ($days, $from = null) { $base = $from !== null && strtotime((string) $from) > time() ? strtotime((string) $from) : time(); return date('Y-m-d', $base + (int) $days * 86400); };
$daysLeft = function ($at) { return (int) floor((strtotime((string) $at) - time()) / 86400); };

// 分类：和后台商品类型一一对应，子管理员上架的节点归到节点授权
$groups = ['network' => [], 'exit_traffic' => [], 'node' => [], 'storaged' => [], 'print_share' => []];
foreach ($products as $p) {
    $t = in_array($p['product_type'], ['network', 'storaged', 'exit_traffic', 'print_share'], true) ? $p['product_type'] : 'node';
    $groups[$t][] = $p;
}
$titles = ['network' => '开通网络', 'exit_traffic' => '出口流量', 'node' => '节点授权', 'storaged' => '储存端', 'print_share' => '打印共享端'];
$filter = $_GET['t'] ?? 'all';
if (!isset($groups[$filter])) { $filter = 'all'; }

// 我已拥有：出口流量额度、储存端使用权、最先到期的节点授权
$owned = [];
if (is_array($exitAllowance) && (!empty($exitAllowance['unlimited']) || $exitAllowance['quota'] > 0)) {
    $owned[] = ['exit', $exitAllowance];
}
if (is_array($storagedStatus) && !empty($storagedStatus['purchased'])) {
    $owned[] = ['storaged', $storagedStatus];
}
$printShareStatus = isset($printShareStatus) && is_array($printShareStatus) ? $printShareStatus : null;
$printShareLicense = $printShareStatus['license'] ?? null;
if ($printShareLicense) {
    $owned[] = ['print_share', $printShareLicense];
}
if ($ownedNodes) {
    $owned[] = ['node', $ownedNodes];
}
$exitQuotaGb = is_array($exitAllowance) && empty($exitAllowance['unlimited']) ? round($exitAllowance['quota'] / 1073741824, 2) : null;

include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>平台商城</h1>
        <p>
            官方上架的网络、节点、出口流量、储存端使用权和打印共享端使用权。余额直接支付，付款后马上开通，订单在「订单与流水」里查。<?php if ($parentSubadmin): ?>你还能买所属子管理员「<?php echo $h($parentSubadmin['username']); ?>」上架的节点。<?php elseif ($isRegularUser): ?>通过子管理员的邀请链接注册后，还能买对方上架的节点。<?php endif; ?>
        </p>
    </div>
    <div class="u-card mall-balance">
        <span class="muted" style="font-size:13px">余额</span>
        <span class="mono" style="font-size:18px;font-weight:500"><?php echo $money($userBalance); ?></span>
        <a href="/user/recharge-code" class="u-btn sm">充值</a>
    </div>
</header>

<?php if ($owned): ?>
<section aria-labelledby="mall-owned" class="u-stack tight">
    <h2 id="mall-owned" class="u-h2">我已拥有</h2>
    <div class="mall-owned">
        <?php foreach ($owned as [$kind, $data]): ?>
        <?php if ($kind === 'exit'): $a = $data; $pct = $a['quota'] > 0 ? min(100, max(1, (int) round($a['used'] * 100 / $a['quota']))) : 0; ?>
        <div class="u-card mall-own">
            <div class="mall-own-top"><span>出口流量 · <?php echo (int) date('n'); ?> 月</span>
                <?php if (!empty($a['unlimited'])): ?><span class="u-badge ok">不限</span><?php elseif ($a['allowed']): ?><span class="u-badge ok">可用</span><?php else: ?><span class="u-badge bad">本月已用完</span><?php endif; ?></div>
            <?php if (!empty($a['unlimited'])): ?>
            <div class="mall-own-val"><?php echo $gb($a['used']); ?> <small>本月已用</small></div>
            <span class="mall-own-foot">管理员账号不限流量</span>
            <?php else: ?>
            <div class="mall-own-val"><?php echo $h(str_replace(' GB', '', $gb($a['used']))); ?> <small>/ <?php echo $gb($a['quota']); ?></small></div>
            <div class="mall-bar" role="img" aria-label="已用 <?php echo $pct; ?>%"><span style="width:<?php echo $pct; ?>%"></span></div>
            <span class="mall-own-foot">每月 1 号重算<?php echo !empty($a['expires_at']) ? ' · 套餐到期 ' . $h(substr((string) $a['expires_at'], 0, 10)) : ''; ?></span>
            <?php endif; ?>
        </div>
        <?php elseif ($kind === 'storaged'): $s = $data; $bad = !empty($s['expired']) || !empty($s['disabled']); ?>
        <div class="u-card mall-own<?php echo $bad ? ' warn' : ''; ?>">
            <div class="mall-own-top"><span>储存端使用权</span><span class="u-badge <?php echo $bad ? 'bad' : 'ok'; ?>"><?php echo !empty($s['disabled']) ? '已停用' : (!empty($s['expired']) ? '已过期' : '生效中'); ?></span></div>
            <div class="mall-own-val"><?php echo $h(substr((string) $s['expires_at'], 0, 10)); ?></div>
            <span class="mall-own-foot">到期日 · 续费从到期日往后顺延</span>
        </div>
        <?php elseif ($kind === 'print_share'): $bad = strtotime((string) $data['expires_at']) <= time(); ?>
        <div class="u-card mall-own<?php echo $bad ? ' warn' : ''; ?>">
            <div class="mall-own-top"><span>收费打印共享端使用权</span><span class="u-badge <?php echo $bad ? 'bad' : 'ok'; ?>"><?php echo $bad ? '已过期' : '生效中'; ?></span></div>
            <div class="mall-own-val"><?php echo $h(substr((string) $data['expires_at'], 0, 10)); ?></div>
            <span class="mall-own-foot">到期日 · 续费从到期日往后顺延</span>
        </div>
        <?php else: $first = $data[0]; $permanent = !empty($first['permanent']); $left = $permanent ? PHP_INT_MAX : $daysLeft($first['expiry_at']); $soon = $left <= 7; ?>
        <div class="u-card mall-own<?php echo $soon ? ' warn' : ''; ?>">
            <div class="mall-own-top"><span>节点授权<?php echo !empty($first['network_name']) ? ' · ' . $h($first['network_name']) : ''; ?></span>
                <?php if ($permanent): ?><span class="u-badge ok">长期有效</span><?php elseif ($left < 0): ?><span class="u-badge bad">已过期</span><?php elseif ($soon): ?><span class="u-badge warn"><?php echo $left === 0 ? '今天到期' : $left . ' 天后到期'; ?></span><?php else: ?><span class="u-badge ok">生效中</span><?php endif; ?></div>
            <div class="mall-own-val"><?php echo $permanent ? '长期' : $h(substr((string) $first['expiry_at'], 0, 10)); ?></div>
            <span class="mall-own-foot"><span class="mono"><?php echo $h($first['member_address']); ?></span><?php echo count($data) > 1 ? ' · 共 ' . count($data) . ' 个节点授权' : ''; ?><?php echo $permanent ? ' · 不用续费' : ' · <a href="?t=node#node">去续费</a>'; ?></span>
        </div>
        <?php endif; ?>
        <?php endforeach; ?>
    </div>
</section>
<?php endif; ?>

<?php if (empty($products)): ?>
<div class="u-card">
    <div class="u-empty">
        <i class="bi bi-bag-x"></i>
        <b>暂时没有可买的商品</b>
        <span>请联系管理员上架官方网络或节点商品<?php echo $parentSubadmin ? '，或请你的子管理员在「节点定价」上架' : ''; ?>。</span>
    </div>
</div>
<?php else: ?>
<nav class="u-seg mall-tabs" aria-label="商品分类">
    <a href="?t=all" class="<?php echo $filter === 'all' ? 'is-on' : ''; ?>"<?php echo $filter === 'all' ? ' aria-current="page"' : ''; ?>>全部 <span class="mono"><?php echo count($products); ?></span></a>
    <?php foreach ($groups as $key => $list): if (!$list) continue; ?>
    <a href="?t=<?php echo $key; ?>" class="<?php echo $filter === $key ? 'is-on' : ''; ?>"<?php echo $filter === $key ? ' aria-current="page"' : ''; ?>><?php echo $titles[$key]; ?> <span class="mono"><?php echo count($list); ?></span></a>
    <?php endforeach; ?>
</nav>

<div class="mall-grid">
<?php foreach ($groups as $key => $list): if (!$list || ($filter !== 'all' && $filter !== $key)) continue; ?>
    <?php foreach ($list as $p):
        $pid = (int) $p['id'];
        $isOfficial = empty($p['owner_user_id']);
        $source = $isOfficial ? '官方' : ($p['owner_username'] ?? '子管理员');
        $days = (int) $p['duration_days'];
        $tiers = $p['tiers'] ?? [];
    ?>
    <?php if ($key === 'network'): ?>
    <form class="u-card mall-card" action="/user/platform-mall/open/<?php echo $pid; ?>" method="get">
        <div class="mall-card-body">
            <div class="mall-card-top"><span class="u-kind">开通网络 · <?php echo $h($source); ?></span><span class="muted">有效期 <?php echo $days; ?> 天</span></div>
            <h3><?php echo $h($p['name']); ?></h3>
            <p><?php echo !empty($p['description']) ? nl2br($h($p['description'])) : '创建一个网络，自己添加授权成员。'; ?>开在「<?php echo $h($p['server_name'] ?? '-'); ?>」，IP 池和路由自动配好。</p>
        </div>
        <?php if ($tiers): ?>
        <fieldset class="mall-tiers">
            <legend>选择授权数</legend>
            <?php foreach ($tiers as $i => $t): ?>
            <label class="u-opt mall-tier"><input type="radio" name="tier" value="<?php echo (int) $t['id']; ?>" data-price="<?php echo (float) $t['price']; ?>"<?php echo $i === 0 ? ' checked' : ''; ?>><span class="grow"><?php echo (int) $t['seats'] > 0 ? (int) $t['seats'] . ' 个授权' : '不限授权'; ?></span><span class="mono"><?php echo $money($t['price']); ?></span></label>
            <?php endforeach; ?>
        </fieldset>
        <?php endif; ?>
        <div class="mall-card-foot">
            <span><span class="mall-total mono js-total"><?php echo $money($p['price']); ?></span> <span class="muted">/ <?php echo $days; ?> 天</span></span>
            <button type="submit" class="u-btn primary">下一步：填写网络名称</button>
        </div>
    </form>

    <?php elseif ($key === 'exit_traffic'): ?>
    <form class="u-card mall-card js-buy" action="/user/platform-mall/purchase/post" method="post"
          data-name="<?php echo $h($p['name']); ?>" data-validity="现在起 <?php echo $days; ?> 天，到 <?php echo $dateIn($days); ?>"<?php echo $exitQuotaGb !== null ? ' data-quota-gb="' . $h($exitQuotaGb) . '"' : ''; ?>>
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="product_id" value="<?php echo $pid; ?>">
        <div class="mall-card-body">
            <div class="mall-card-top"><span class="u-kind">出口流量 · 官方</span><span class="muted">有效期 <?php echo $days; ?> 天</span></div>
            <h3><?php echo $h($p['name']); ?></h3>
            <p><?php echo !empty($p['description']) ? nl2br($h($p['description'])) . '。' : ''; ?>XT组网助手或路由器登录本账号后，走服务器出口时扣用；每月 1 号重算，多份额度相加。</p>
        </div>
        <fieldset class="mall-tiers">
            <legend>选择每月流量</legend>
            <?php foreach ($tiers as $i => $t): ?>
            <label class="u-opt mall-tier"><input type="radio" name="tier_id" value="<?php echo (int) $t['id']; ?>" data-price="<?php echo (float) $t['price']; ?>" data-label="每月 <?php echo (int) $t['seats']; ?> GB" data-gb="<?php echo (int) $t['seats']; ?>"<?php echo $i === 0 ? ' checked' : ''; ?>><span class="grow">每月 <?php echo (int) $t['seats']; ?> GB</span><span class="mono"><?php echo $money($t['price']); ?></span></label>
            <?php endforeach; ?>
        </fieldset>
        <div class="mall-card-foot">
            <span><span class="mall-total mono js-total"><?php echo $money($p['price']); ?></span> <span class="muted">/ <?php echo $days; ?> 天</span></span>
            <button type="submit" class="u-btn primary">立即购买</button>
        </div>
    </form>

    <?php elseif ($key === 'node'): ?>
    <form id="node" class="u-card mall-card js-buy" action="/user/platform-mall/purchase/post" method="post"
          data-name="<?php echo $h($p['name']); ?>" data-price="<?php echo (float) $p['price']; ?>" data-validity="加入网络后授权 <?php echo $days; ?> 天；这个节点已有授权时从到期日顺延">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="product_id" value="<?php echo $pid; ?>">
        <div class="mall-card-body">
            <div class="mall-card-top"><span class="u-kind">节点授权 · <?php echo $h($source); ?></span><span class="muted">有效期 <?php echo $days; ?> 天</span></div>
            <h3><?php echo $h($p['name']); ?></h3>
            <p>加入「<?php echo $h($p['target_network_name'] ?? ''); ?>」<span class="mono"> <?php echo $h($p['zt_network_id'] ?? ''); ?></span><?php echo !empty($p['description']) ? '。' . nl2br($h($p['description'])) : '。'; ?></p>
        </div>
        <div class="mall-field">
            <label class="u-label" for="ma-<?php echo $pid; ?>">节点地址</label>
            <input type="text" id="ma-<?php echo $pid; ?>" name="member_address" class="u-input addr" placeholder="10 位节点地址" required maxlength="10" pattern="[a-fA-F0-9]{10}" value="<?php echo $h($_SESSION['user']['zerotier_id'] ?? ''); ?>" autocomplete="off" spellcheck="false">
            <span class="u-help">加入网络后自动授权；这个节点已有授权时从到期日顺延。</span>
        </div>
        <div class="mall-card-foot">
            <span><span class="mall-total mono"><?php echo $money($p['price']); ?></span> <span class="muted">/ <?php echo $days; ?> 天</span></span>
            <button type="submit" class="u-btn primary">立即购买</button>
        </div>
    </form>

    <?php elseif ($key === 'print_share'):
        $lic = $printShareLicense;
        $licLive = $lic && strtotime((string) $lic['expires_at']) > time();
        $until = $dateIn($days, $lic ? $lic['expires_at'] : null);
        $isUltra = ($printShareStatus['source'] ?? '') === 'ultra';
    ?>
    <form id="print_share" class="u-card mall-card js-buy" action="/user/platform-mall/purchase/post" method="post"
          data-name="<?php echo $h($p['name']); ?>" data-price="<?php echo (float) $p['price']; ?>" data-validity="<?php echo $licLive ? '从 ' . $h(substr((string) $lic['expires_at'], 0, 10)) . ' 顺延到 ' . $until : '现在起 ' . $days . ' 天，到 ' . $until; ?>">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="product_id" value="<?php echo $pid; ?>">
        <div class="mall-card-body">
            <div class="mall-card-top"><span class="u-kind">打印共享端 · 官方</span>
                <?php if ($lic): ?><span class="u-badge <?php echo $licLive ? 'ok' : 'bad'; ?>">已拥有 · 到期 <?php echo $h(substr((string) $lic['expires_at'], 0, 10)); ?></span><?php else: ?><span class="muted">有效期 <?php echo $days; ?> 天</span><?php endif; ?></div>
            <h3><?php echo $h($p['name']); ?></h3>
            <p><?php echo !empty($p['description']) && $p['description'] !== $p['name'] ? nl2br($h($p['description'])) . '。' : ''; ?>买好后在 XT远程打印收费版登录本账号，即可开启「共享本机打印机」收款。<?php echo $isUltra ? '你是 Ultra 会员，会员期内不用单独购买。' : 'Ultra 会员不用单独购买。'; ?></p>
        </div>
        <div class="mall-note"><span class="muted"><?php echo $licLive ? '续费后到期' : '买后到期'; ?></span><span class="mono"><?php echo $until; ?></span></div>
        <div class="mall-card-foot">
            <span><span class="mall-total mono"><?php echo $money($p['price']); ?></span> <span class="muted">/ <?php echo $days; ?> 天</span></span>
            <button type="submit" class="u-btn<?php echo $licLive ? '' : ' primary'; ?>"><?php echo $licLive ? '续费' : '立即购买'; ?></button>
        </div>
    </form>

    <?php else:
        $owns = is_array($storagedStatus) && !empty($storagedStatus['purchased']);
        $until = $dateIn($days, $owns ? $storagedStatus['expires_at'] : null);
    ?>
    <form class="u-card mall-card js-buy" action="/user/platform-mall/purchase/post" method="post"
          data-name="<?php echo $h($p['name']); ?>" data-price="<?php echo (float) $p['price']; ?>" data-validity="<?php echo $owns && strtotime((string) $storagedStatus['expires_at']) > time() ? '从 ' . $h(substr((string) $storagedStatus['expires_at'], 0, 10)) . ' 顺延到 ' . $until : '现在起 ' . $days . ' 天，到 ' . $until; ?>">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="product_id" value="<?php echo $pid; ?>">
        <div class="mall-card-body">
            <div class="mall-card-top"><span class="u-kind">储存端 · 官方</span>
                <?php if ($owns): ?><span class="u-badge <?php echo !empty($storagedStatus['expired']) || !empty($storagedStatus['disabled']) ? 'bad' : 'ok'; ?>">已拥有 · 到期 <?php echo $h(substr((string) $storagedStatus['expires_at'], 0, 10)); ?></span><?php else: ?><span class="muted">有效期 <?php echo $days; ?> 天</span><?php endif; ?></div>
            <h3><?php echo $h($p['name']); ?></h3>
            <p><?php echo !empty($p['description']) && $p['description'] !== $p['name'] ? nl2br($h($p['description'])) . '。' : ''; ?>买好后在储存端登录本账号并激活本机，之后自动对码。</p>
        </div>
        <div class="mall-note"><span class="muted"><?php echo $owns ? '续费后到期' : '买后到期'; ?></span><span class="mono"><?php echo $until; ?></span></div>
        <div class="mall-card-foot">
            <span><span class="mall-total mono"><?php echo $money($p['price']); ?></span> <span class="muted">/ <?php echo $days; ?> 天</span></span>
            <button type="submit" class="u-btn<?php echo $owns ? '' : ' primary'; ?>"><?php echo $owns ? '续费' : '立即购买'; ?></button>
        </div>
    </form>
    <?php endif; ?>
    <?php endforeach; ?>
<?php endforeach; ?>
</div>

<section class="mall-notes" aria-label="购买须知">
    <div><b>余额支付，即时开通</b>付款前会弹出确认，写明支付后余额和到期日。</div>
    <div><b>续费顺延</b>已有的授权或使用权续费，从当前到期日往后加，不会浪费剩余天数。</div>
    <div><b>查订单</b>每一笔都在 <a href="/user/orders">订单与流水</a>，节点授权状态在「节点接入」。</div>
</section>
<?php endif; ?>

<dialog class="mall-dialog" id="mallConfirm" aria-labelledby="mallConfirmTitle">
    <form method="dialog">
        <div class="mall-dialog-head">
            <div>
                <h2 id="mallConfirmTitle">确认购买</h2>
                <p class="muted">用账户余额支付，付款后马上开通。</p>
            </div>
            <button type="submit" value="cancel" class="u-btn ghost mall-dialog-x" aria-label="关闭"><i class="bi bi-x-lg"></i></button>
        </div>
        <dl class="mall-dl" id="mallConfirmRows"></dl>
        <div class="mall-sum">
            <div><span class="muted">应付</span><span class="mono mall-sum-big" id="mallConfirmAmount"></span></div>
            <div><span class="muted">当前余额</span><span class="mono"><?php echo $money($userBalance); ?></span></div>
            <div><span class="muted">支付后余额</span><span class="mono" id="mallConfirmAfter"></span></div>
        </div>
        <p class="mall-short" id="mallConfirmShort" hidden>余额不够，请先 <a href="/user/recharge-code">充值</a>。</p>
        <div class="mall-dialog-foot">
            <button type="submit" value="cancel" class="u-btn">取消</button>
            <button type="button" class="u-btn primary" id="mallConfirmPay">确认支付</button>
        </div>
    </form>
</dialog>

<script>
(function () {
    var balance = <?php echo json_encode((float) $userBalance); ?>;
    var money = function (v) { return '¥' + Number(v).toFixed(2); };
    var gbText = function (v) { v = Math.round(v * 100) / 100; return v + ' GB'; };

    // 档位点选：总价跟着变
    document.querySelectorAll('.mall-card').forEach(function (card) {
        var total = card.querySelector('.js-total');
        if (!total) return;
        card.querySelectorAll('input[type="radio"]').forEach(function (r) {
            r.addEventListener('change', function () { if (r.checked) total.textContent = money(r.dataset.price); });
        });
    });

    // 购买确认：替代浏览器自带的确认框
    var dlg = document.getElementById('mallConfirm');
    var rows = document.getElementById('mallConfirmRows');
    var pay = document.getElementById('mallConfirmPay');
    var pending = null;
    function row(label, value) {
        var dt = document.createElement('dt'); dt.textContent = label;
        var dd = document.createElement('dd'); dd.textContent = value;
        rows.appendChild(dt); rows.appendChild(dd);
    }
    document.querySelectorAll('form.js-buy').forEach(function (form) {
        form.addEventListener('submit', function (e) {
            if (form.dataset.confirmed === '1') return;
            e.preventDefault();
            if (!form.reportValidity()) return;
            var tier = form.querySelector('input[name="tier_id"]:checked');
            var price = Number(tier ? tier.dataset.price : form.dataset.price);
            rows.innerHTML = '';
            row('商品', form.dataset.name);
            if (tier) row('档位', tier.dataset.label);
            var addr = form.querySelector('input[name="member_address"]');
            if (addr) row('节点', addr.value.trim().toLowerCase());
            row('生效', form.dataset.validity);
            if (tier && tier.dataset.gb && form.dataset.quotaGb !== undefined) {
                var now = Number(form.dataset.quotaGb);
                row('本月额度', gbText(now) + ' → ' + gbText(now + Number(tier.dataset.gb)));
            }
            var after = balance - price;
            document.getElementById('mallConfirmAmount').textContent = money(price);
            document.getElementById('mallConfirmAfter').textContent = money(after);
            document.getElementById('mallConfirmShort').hidden = after >= 0;
            pay.hidden = after < 0;
            pay.textContent = '确认支付 ' + money(price);
            pending = form;
            dlg.showModal();
        });
    });
    pay.addEventListener('click', function () {
        if (!pending) return;
        pay.disabled = true;
        pay.textContent = '正在支付…';
        pending.dataset.confirmed = '1';
        pending.requestSubmit ? pending.requestSubmit() : pending.submit();
    });
    dlg.addEventListener('close', function () { if (pending && pending.dataset.confirmed !== '1') pending = null; });
})();
</script>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
