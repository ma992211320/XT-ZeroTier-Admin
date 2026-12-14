<?php
$adminTitle = '出口流量套餐 - ' . $user['username'];
$adminPageHeading = '出口流量套餐';
$adminExtraHead = ($adminExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/user-exit-traffic.css?v=20261025c">';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h = static function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$gb = static function ($bytes) { return rtrim(rtrim(number_format(max(0, (float) $bytes) / 1073741824, 2, '.', ''), '0'), '.') . ' GB'; };
$fmtDate = static function ($date) { return $date ? substr((string) $date, 0, 16) : '—'; };
$statusText = ['active' => ['生效中', 'ok'], 'pending' => ['未开始', 'warn'], 'expired' => ['已过期', ''], 'voided' => ['已作废', 'bad']];
$roleText = ['admin' => '管理员', 'subadmin' => '子管理员', 'user' => '普通用户'];
$activePlans = array_values(array_filter($plans, static function ($p) { return $p['status'] === 'active'; }));
$expiries = array_filter(array_column($activePlans, 'expires_at'));
$nextExpiry = $expiries ? min($expiries) : ($allowance['expires_at'] ?? null);
$remaining = max(0, $allowance['quota'] - $allowance['used']);
$usedPercent = !$allowance['unlimited'] && $allowance['quota'] > 0 ? min(100, round($allowance['used'] / $allowance['quota'] * 100, 2)) : 0;
$accountStatus = $allowance['unlimited'] ? ['管理员不限流量', 'ok'] : ($allowance['allowed'] ? ['可走服务器出口', 'ok'] : ($allowance['quota'] > 0 ? ['本月已用完', 'bad'] : ['没有有效套餐', 'warn']));
?>
<?php $ringLen = 414.69; // 2πr，r = 66 ?>
<div class="et-page" id="exitTrafficPage">
    <div class="et-crumbs">
        <span class="et-account"><a href="/admin/users">用户管理</a> / <b><?php echo $h($user['username']); ?></b><span class="pa-badge info"><?php echo $h($roleText[$user['role']] ?? $user['role']); ?></span><span><?php echo $h($user['email']); ?></span><span>账号 #<?php echo (int) $user['id']; ?></span></span>
        <div class="et-actions"><a href="/admin/mesh-devices" class="btn btn-outline"><i class="bi bi-diagram-3" aria-hidden="true"></i>组网助手</a><a href="/admin/users" class="btn btn-outline">返回用户列表</a></div>
    </div>

    <section class="et-hero" aria-labelledby="etUsageTitle">
        <?php if (!$allowance['unlimited'] && $allowance['quota'] > 0): ?>
        <div class="et-ring<?php echo !$allowance['allowed'] ? ' is-bad' : ''; ?>" role="progressbar" aria-label="本月流量使用比例" aria-valuemin="0" aria-valuemax="100" aria-valuenow="<?php echo $usedPercent; ?>">
            <svg viewBox="0 0 160 160" aria-hidden="true"><circle cx="80" cy="80" r="66" class="et-ring-track"></circle><circle cx="80" cy="80" r="66" class="et-ring-value" stroke-dasharray="<?php echo max(2, round($ringLen * $usedPercent / 100, 2)); ?> <?php echo $ringLen; ?>" transform="rotate(-90 80 80)"></circle></svg>
            <span class="et-ring-text"><b><?php echo $usedPercent; ?>%</b><small>本月已用</small></span>
        </div>
        <?php else: ?>
        <div class="et-ring is-flat"><span class="et-ring-text"><b><?php echo $allowance['unlimited'] ? '∞' : '0'; ?></b><small><?php echo $allowance['unlimited'] ? '不限流量' : '没有额度'; ?></small></span></div>
        <?php endif; ?>
        <div class="et-hero-main">
            <div class="et-hero-title"><h1 id="etUsageTitle"><?php echo $h($user['username']); ?> 的出口流量</h1><span class="pa-badge <?php echo $accountStatus[1]; ?>"><?php echo $accountStatus[0]; ?></span></div>
            <div class="et-hero-big"><b class="et-value <?php echo !$allowance['unlimited'] && $allowance['quota'] > 0 && $remaining === 0 ? 'is-bad' : 'is-primary'; ?>" data-summary="remaining"><?php echo $allowance['unlimited'] ? '不限量' : $h($gb($remaining)); ?></b><span>本月剩余 · 已用 <b data-summary="used"><?php echo $h($gb($allowance['used'])); ?></b> / 共 <b data-summary="quota"><?php echo $allowance['unlimited'] ? '不限量' : $h($gb($allowance['quota'])); ?></b></span></div>
            <p class="et-hero-note"><?php echo $h(date('Y 年 n 月')); ?> · 每月 1 号重置 · 额度按账号共享，只算服务器出口的上传 + 下载，自有路由器出口不扣。<?php if (count($activePlans) > 1): ?>当前 <?php echo count($activePlans); ?> 份套餐生效中，每月额度相加。<?php endif; ?><?php if ($allowance['unlimited']): ?>管理员账号不限流量。<?php endif; ?></p>
        </div>
        <div class="et-hero-tiles">
            <div><span>生效套餐</span><b><?php echo count($activePlans); ?> 份</b></div>
            <div><span>关联设备</span><b><?php echo count($nodes); ?> 台</b></div>
            <div class="is-wide"><span><?php echo count($activePlans) > 1 && !$allowance['unlimited'] ? '最近一笔套餐到期' : '套餐到期'; ?></span><b class="et-mono" data-summary="expiry"><?php echo $allowance['unlimited'] ? '长期有效' : ($nextExpiry ? $h($fmtDate($nextExpiry)) : '暂无有效套餐'); ?></b></div>
        </div>
    </section>

    <section class="et-card" aria-labelledby="etGrantTitle">
        <div class="et-card-head"><h2 id="etGrantTitle"><i class="bi bi-gift" aria-hidden="true"></i>一键赠送</h2><span class="et-meta">从现在起生效，与已有额度叠加；记录操作人和备注</span></div>
        <div class="et-body">
            <form action="/admin/user-exit-traffic/post" method="post" class="et-grant-form" id="etGrant">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="user_id" value="<?php echo (int) $user['id']; ?>">
                <input type="hidden" name="action" value="grant">
                <div class="et-presets" role="group" aria-label="常用套餐">
                    <?php foreach ([[100, 30], [300, 30], [1000, 365]] as $i => [$pg, $pd]): ?>
                    <button type="button" class="et-preset" data-gb="<?php echo $pg; ?>" data-days="<?php echo $pd; ?>" aria-pressed="<?php echo $i === 0 ? 'true' : 'false'; ?>"><b><?php echo $pg; ?> GB / 月</b><span><?php echo $pd; ?> 天</span></button>
                    <?php endforeach; ?>
                    <button type="button" class="et-preset" data-custom aria-pressed="false"><b>自定义</b><span>填写流量和天数</span></button>
                </div>
                <div class="et-input-row">
                    <div class="et-field"><label for="monthly_gb">每月流量</label><div class="et-input-unit"><input type="number" id="monthly_gb" name="monthly_gb" min="1" max="1000000" required class="form-control" value="100"><span>GB</span></div></div>
                    <div class="et-field"><label for="days">有效天数</label><div class="et-input-unit"><input type="number" id="days" name="days" min="1" max="3650" required class="form-control" value="30"><span>天</span></div></div>
                    <div class="et-field et-note-field"><label for="note">备注 <span class="et-meta">选填</span></label><input type="text" id="note" name="note" maxlength="120" class="form-control" placeholder="例如：活动赠送、到期补偿"></div>
                    <div class="et-field et-submit-field"><button type="submit" class="btn btn-primary" id="etGrantBtn" onclick="return confirm('确认赠送？从现在起生效，和已有套餐额度相加。');"><i class="bi bi-plus-lg" aria-hidden="true"></i><span>赠送 100 GB / 30 天</span></button></div>
                </div>
            </form>
        </div>
    </section>

    <div class="et-split">
<section class="et-card" aria-labelledby="etPlansTitle">
        <div class="et-card-head"><h2 id="etPlansTitle"><i class="bi bi-collection" aria-hidden="true"></i>全部套餐<span class="et-count"><?php echo count($plans); ?> 份</span></h2><span class="et-meta"><?php echo count($activePlans); ?> 份生效中 · 包含历史记录</span></div>
        <?php if (!$plans): ?>
        <div class="et-empty"><i class="bi bi-box-seam" aria-hidden="true"></i><b>还没有套餐</b><p>可通过上方表单赠送流量，或由用户在平台商城购买。</p></div>
        <?php else: ?>
        <div class="et-table-wrap">
            <table class="et-table" aria-label="账号全部流量套餐">
                <thead><tr><th scope="col">套餐编号</th><th scope="col">来源与备注</th><th scope="col" class="et-num">每月流量</th><th scope="col">有效期</th><th scope="col">状态</th><th scope="col" class="et-act">操作</th></tr></thead>
                <tbody>
                <?php foreach ($plans as $p): $st = $statusText[$p['status']] ?? ['未知状态', '']; ?>
                    <tr>
                        <td class="et-plan-id" data-label="套餐编号"><span>#<?php echo (int) $p['id']; ?></span></td>
                        <td data-label="来源与备注"><div class="et-source">
                            <?php if (!empty($p['order_id'])): ?>商城订单 #<?php echo (int) $p['order_id']; ?><?php if (!empty($p['product_name'])): ?><span class="et-sub"><?php echo $h($p['product_name']); ?></span><?php endif; ?>
                            <?php else: ?>后台赠送<?php echo !empty($p['granted_by_name']) ? '（' . $h($p['granted_by_name']) . '）' : ''; ?><?php endif; ?>
                            <?php if (($p['note'] ?? '') !== ''): ?><span class="et-sub"><?php echo $h($p['note']); ?></span><?php endif; ?>
                        </div></td>
                        <td class="et-num" data-label="每月流量"><b><?php echo $h($gb($p['monthly_bytes'])); ?></b></td>
                        <td data-label="有效期"><div class="et-period"><span><?php echo $h($fmtDate($p['starts_at'])); ?> 起</span><span><?php echo $h($fmtDate($p['expires_at'])); ?> 止</span></div></td>
                        <td data-label="状态"><div><span class="pa-badge <?php echo $st[1]; ?>"><?php echo $st[0]; ?></span><?php if (!empty($p['voided_at'])): ?><span class="et-sub">作废于 <?php echo $h($fmtDate($p['voided_at'])); ?></span><?php endif; ?></div></td>
                        <td class="et-act" data-label="操作">
                            <?php if (in_array($p['status'], ['active', 'pending'], true)): ?>
                            <form action="/admin/user-exit-traffic/post" method="post" onsubmit="return confirm('作废套餐 #<?php echo (int) $p['id']; ?>？立即不再计入额度<?php echo !empty($p['order_id']) ? '，用户已付的钱不会自动退回' : ''; ?>。');">
                                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                                <input type="hidden" name="user_id" value="<?php echo (int) $user['id']; ?>">
                                <input type="hidden" name="action" value="void">
                                <input type="hidden" name="plan_id" value="<?php echo (int) $p['id']; ?>">
                                <button type="submit" class="btn btn-sm btn-ghost-danger" aria-label="作废套餐 #<?php echo (int) $p['id']; ?>">作废</button>
                            </form>
                            <?php else: ?><span class="et-meta">—</span><?php endif; ?>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <div class="et-table-foot"><i class="bi bi-info-circle" aria-hidden="true"></i><span>只有生效中的套餐计入每月额度。作废后立即停止计入；商城订单的付款不会自动退回。</span></div>
        <?php endif; ?>
    </section>
    <section class="et-card" aria-labelledby="etNodesTitle">
        <div class="et-card-head"><h2 id="etNodesTitle"><i class="bi bi-pc-display" aria-hidden="true"></i>关联设备<span class="et-count"><?php echo count($nodes); ?> 台</span></h2><a class="et-node-link" href="/admin/mesh-devices">看连接和延迟<i class="bi bi-arrow-up-right" aria-hidden="true"></i></a></div>
        <div class="et-body">
            <?php if ($nodes): ?>
            <div class="et-nodes">
                <?php foreach ($nodes as $n): ?><div class="et-node"><span class="et-node-icon"><i class="bi bi-<?php echo ($n['kind'] ?? '') === '路由器' ? 'router' : 'pc-display'; ?>" aria-hidden="true"></i></span><div><b><?php echo $h(($n['name'] ?? '') !== '' ? $n['name'] : $n['member_id']); ?></b><small><span class="et-mono"><?php echo $h($n['member_id']); ?></span><?php echo ($n['kind'] ?? '') !== '' ? ' · ' . $h($n['kind']) : ''; ?> · 登记 <?php echo $h($fmtDate($n['updated_at'])); ?></small></div></div><?php endforeach; ?>
            </div>
            <p class="et-node-note">这些设备用本账号登录 XT组网助手或路由器插件，服务器出口流量共用本账号额度。</p>
            <?php else: ?>
            <div class="et-empty"><i class="bi bi-pc-display" aria-hidden="true"></i><b>还没有关联设备</b><p>在 XT组网助手中登录本账号后，设备会自动出现在这里。</p></div>
            <?php endif; ?>
        </div>
    </section>
    </div>
</div>
<script>
(function () {
    // 常用套餐：点一下填好流量和天数；手动改数字就算自定义
    var form = document.getElementById('etGrant');
    if (!form) { return; }
    var gb = form.querySelector('[name="monthly_gb"]'), days = form.querySelector('[name="days"]'), label = document.querySelector('#etGrantBtn span');
    var presets = form.querySelectorAll('.et-preset');
    function sync() {
        label.textContent = '赠送 ' + (gb.value || '?') + ' GB / ' + (days.value || '?') + ' 天';
        presets.forEach(function (b) {
            var on = b.hasAttribute('data-custom') ? !Array.prototype.some.call(presets, function (p) { return p.dataset.gb === gb.value && p.dataset.days === days.value; }) : b.dataset.gb === gb.value && b.dataset.days === days.value;
            b.setAttribute('aria-pressed', on ? 'true' : 'false');
        });
    }
    presets.forEach(function (b) {
        b.addEventListener('click', function () {
            if (b.hasAttribute('data-custom')) { gb.focus(); gb.select(); return; }
            gb.value = b.dataset.gb;
            days.value = b.dataset.days;
            sync();
        });
    });
    gb.addEventListener('input', sync);
    days.addEventListener('input', sync);
    sync();
})();
</script>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
