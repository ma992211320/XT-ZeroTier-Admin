<?php
$userTitle = '下属用户';
$userPageHeading = '下属用户';
$activePage = 'team';
$userBalance = $_SESSION['user']['balance'] ?? 0;
$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { return '¥' . number_format((float) $v, 2); };
$inviteCode = '';
if (!empty($registerLink) && preg_match('/[?&](?:invite|ref|code)=([^&]+)/', $registerLink, $mm)) {
    $inviteCode = urldecode($mm[1]);
}
$first = $subordinates[0] ?? null;
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>
<style>
@media (max-width: 900px) {
  .tm-pay { display: none; }
  .tm-pay.open { display: flex; position: fixed; z-index: 55; left: 0; right: 0; bottom: 0; max-height: 92vh; overflow-y: auto; border-radius: 20px 20px 0 0; padding: 12px 16px calc(24px + env(safe-area-inset-bottom)); }
  .tm-pay .grab { display: block; }
  .tm-back.show { display: block; position: fixed; inset: 0; z-index: 54; background: rgba(18, 32, 28, .45); }
}
.tm-pay .grab { display: none; align-self: center; width: 40px; height: 4px; border-radius: 999px; background: var(--u-field); }
.tm-back { display: none; }
</style>

<header class="u-head">
    <div>
        <h1>下属用户</h1>
        <p>用邀请链接拉用户注册，再从你的余额给他们充值，他们就能在商城买你上架的节点。</p>
    </div>
</header>

<section class="u-card pad-lg" style="display:flex;flex-wrap:wrap;align-items:center;gap:16px 24px">
    <div class="u-field" style="flex:1 1 380px;min-width:0">
        <label for="registerLink" class="u-label">邀请注册链接</label>
        <?php if (!empty($registerLink)): ?>
        <div class="u-inline">
            <input type="text" id="registerLink" value="<?php echo $h($registerLink); ?>" class="u-input mono" style="font-size:13px" readonly>
            <button type="button" class="u-btn primary" data-copy="#registerLink">复制链接</button>
        </div>
        <?php else: ?>
        <span class="muted">邀请码生成中，请刷新页面重试。</span>
        <?php endif; ?>
    </div>
    <div style="display:flex;gap:32px">
        <?php if ($inviteCode !== ''): ?><div><span class="u-help">邀请码</span><div class="u-code" style="font-size:20px"><?php echo $h($inviteCode); ?></div></div><?php endif; ?>
        <div><span class="u-help">已注册</span><div class="mono" style="font-size:20px"><?php echo count($subordinates); ?></div></div>
    </div>
</section>

<div class="u-row">
    <section class="u-card clip main">
        <div class="u-card-head">
            <h2 style="flex:1 1 auto">全部下属 <span class="mono muted" style="font-weight:400"><?php echo count($subordinates); ?></span></h2>
            <?php if ($subordinates): ?>
            <label for="subFind" class="sr-only">搜索下属</label>
            <input id="subFind" class="u-input" style="flex:0 1 260px;height:40px" placeholder="搜索用户名或邮箱">
            <?php endif; ?>
        </div>
        <?php if (!$subordinates): ?>
            <div class="u-empty"><i class="bi bi-people"></i><b>还没有下属</b><span>把上面的邀请链接发给用户，注册后就会出现在这里。</span></div>
        <?php else: ?>
        <div class="u-scroll">
            <table class="u-table" id="subTable">
                <thead><tr><th>用户</th><th class="num">余额</th><th>节点</th><th>注册</th><th><span class="sr-only">操作</span></th></tr></thead>
                <tbody>
                <?php foreach ($subordinates as $i => $s): $initial = function_exists('mb_substr') ? mb_substr($s['username'], 0, 1) : substr($s['username'], 0, 1); ?>
                    <tr data-search="<?php echo $h(strtolower($s['username'] . ' ' . $s['email'])); ?>" class="<?php echo $i === 0 ? 'is-hl' : ''; ?>">
                        <td><span class="u-person"><span class="u-ava" aria-hidden="true"><?php echo $h($initial); ?></span><span><?php echo $h($s['username']); ?><span class="sub"><?php echo $h($s['email']); ?></span></span></span></td>
                        <td class="num mono"><?php echo $money($s['balance']); ?></td>
                        <td><?php echo (int) $s['node_count'] > 0 ? (int) $s['node_count'] . ' 个' : '<span class="muted">—</span>'; ?></td>
                        <td class="muted"><?php echo !empty($s['created_at']) ? $h(date('m-d', strtotime($s['created_at']))) : '—'; ?></td>
                        <td class="acts"><button type="button" class="u-btn sm js-pick<?php echo $i === 0 ? ' primary' : ''; ?>" data-id="<?php echo (int) $s['id']; ?>" data-name="<?php echo $h($s['username']); ?>" data-balance="<?php echo number_format((float) $s['balance'], 2, '.', ''); ?>">充值</button></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <div class="u-card-foot"><span id="subCount">共 <?php echo count($subordinates); ?> 人</span></div>
        <?php endif; ?>
    </section>

    <div class="tm-back" id="payBack"></div>
    <form class="u-card pad-lg side u-stack tm-pay" id="payPanel" action="/user/recharge-user" method="post" aria-labelledby="payTitle" style="gap:18px">
        <span class="grab" aria-hidden="true"></span>
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="user_id" id="payUser" value="<?php echo $first ? (int) $first['id'] : ''; ?>">
        <div style="display:flex;justify-content:space-between;gap:12px;align-items:flex-start">
            <div>
                <h2 class="u-h2" id="payTitle"><?php echo $first ? '给 ' . $h($first['username']) . ' 充值' : '给下属充值'; ?></h2>
                <span class="muted" style="font-size:13px" id="payTheirs"><?php echo $first ? '对方当前余额 <span class="mono">' . $money($first['balance']) . '</span>' : '先邀请用户注册'; ?></span>
            </div>
            <button type="button" class="u-icon-btn only-m" id="payClose" aria-label="关闭" style="color:var(--u-muted)"><i class="bi bi-x-lg"></i></button>
        </div>
        <fieldset style="margin:0;padding:0;border:0" class="u-stack tight">
            <legend class="u-label" style="padding:0;margin-bottom:10px">金额</legend>
            <div class="u-amts">
                <button type="button" class="u-amt" data-amt="50">¥50</button>
                <button type="button" class="u-amt is-on" data-amt="100">¥100</button>
                <button type="button" class="u-amt" data-amt="200">¥200</button>
            </div>
            <label for="payAmount" class="u-help">或输入其他金额</label>
            <input type="number" step="0.01" min="0.01" id="payAmount" name="amount" value="100.00" class="u-input big mono" required>
        </fieldset>
        <div class="u-summary">
            <div><span>从你的余额扣</span><span class="mono" id="payMinus">−¥100.00</span></div>
            <div><span>你充值后剩</span><span class="mono" id="payMine"></span></div>
            <div><span>对方充值后</span><span class="mono" style="color:var(--u-accent-ink)" id="payAfter"></span></div>
        </div>
        <button type="submit" class="u-btn primary block lg" id="paySubmit" <?php echo $first ? '' : 'disabled'; ?>>确认充值</button>
        <p class="muted" style="margin:0;font-size:12px;line-height:1.6">充值立即到账，不能撤回。双方的流水都会记一笔。</p>
    </form>
</div>

<a href="/user/node-pricing" class="u-card only-m" style="display:flex;align-items:center;gap:12px;padding:14px 16px;color:var(--u-ink)">
    <span style="flex:1 1 auto"><b style="display:block;font-weight:500">节点定价</b><small class="muted">给自己的网络上架节点商品</small></span>
    <i class="bi bi-chevron-right muted" aria-hidden="true"></i>
</a>

<?php
$mineJs = json_encode((float) $userBalance);
$theirJs = json_encode($first ? (float) $first['balance'] : 0);
ob_start();
?>
<script>
(function () {
    var mine = <?php echo $mineJs; ?>, theirs = <?php echo $theirJs; ?>;
    var panel = document.getElementById('payPanel'), back = document.getElementById('payBack');
    var amount = document.getElementById('payAmount');
    var fmt = function (n) { return '¥' + n.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 }); };
    function refresh() {
        var a = Math.max(0, parseFloat(amount.value) || 0);
        document.getElementById('payMinus').textContent = '−' + fmt(a);
        var left = mine - a;
        var el = document.getElementById('payMine');
        el.textContent = fmt(left);
        el.style.color = left < 0 ? 'var(--u-bad-ink)' : '';
        document.getElementById('payAfter').textContent = fmt(theirs + a);
        var btn = document.getElementById('paySubmit');
        btn.textContent = left < 0 ? '余额不足' : '确认充值 ' + fmt(a);
        btn.disabled = left < 0 || a <= 0 || !document.getElementById('payUser').value;
        document.querySelectorAll('.u-amt').forEach(function (b) { b.classList.toggle('is-on', parseFloat(b.dataset.amt) === a); });
    }
    document.querySelectorAll('.u-amt').forEach(function (b) {
        b.addEventListener('click', function () { amount.value = parseFloat(b.dataset.amt).toFixed(2); refresh(); });
    });
    amount.addEventListener('input', refresh);
    function close() { panel.classList.remove('open'); back.classList.remove('show'); }
    back.addEventListener('click', close);
    var closeBtn = document.getElementById('payClose');
    if (closeBtn) closeBtn.addEventListener('click', close);
    document.querySelectorAll('.js-pick').forEach(function (b) {
        b.addEventListener('click', function () {
            document.getElementById('payUser').value = b.dataset.id;
            theirs = parseFloat(b.dataset.balance) || 0;
            document.getElementById('payTitle').textContent = '给 ' + b.dataset.name + ' 充值';
            document.getElementById('payTheirs').innerHTML = '对方当前余额 <span class="mono">' + fmt(theirs) + '</span>';
            document.querySelectorAll('.js-pick').forEach(function (x) {
                x.classList.toggle('primary', x === b);
                x.closest('tr').classList.toggle('is-hl', x === b);
            });
            refresh();
            if (window.matchMedia('(max-width: 900px)').matches) { panel.classList.add('open'); back.classList.add('show'); }
        });
    });
    panel.addEventListener('submit', function (e) {
        var name = document.getElementById('payTitle').textContent.replace(/^给 | 充值$/g, '');
        if (!confirm('确认给 ' + name + ' 充值 ' + fmt(parseFloat(amount.value) || 0) + '？充值后不能撤回。')) e.preventDefault();
    });
    var find = document.getElementById('subFind');
    if (find) find.addEventListener('input', function () {
        var q = find.value.trim().toLowerCase(), n = 0;
        document.querySelectorAll('#subTable tbody tr').forEach(function (tr) {
            var ok = q === '' || tr.dataset.search.indexOf(q) !== -1;
            tr.hidden = !ok; if (ok) n++;
        });
        document.getElementById('subCount').textContent = q ? '找到 ' + n + ' 人' : '共 ' + n + ' 人';
    });
    refresh();
})();
</script>
<?php $userExtraScripts = ob_get_clean(); include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
