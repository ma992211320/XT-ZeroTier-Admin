<?php
$adminTitle = '充值卡密';
$adminPageHeading = '充值卡密';
$filterStatus = $filterStatus ?? '';
$issuedCodes = $issuedCodes ?? [];
$issuedNotice = $issuedNotice ?? '';
$csrfToken = $csrfToken ?? '';
$missingPlainCount = (int) ($missingPlainCount ?? 0);
$statusTotals = $statusTotals ?? [];
$copyableLines = [];
foreach ($codes as $row) {
    if (($row['status'] ?? '') === 'unused') {
        $plain = trim((string) ($row['code_plain'] ?? ''));
        if ($plain !== '') {
            $copyableLines[] = $plain;
        }
    }
}
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$tot = function ($k, $f) use ($statusTotals) { return $statusTotals[$k][$f] ?? 0; };
$allCount = $tot('unused', 'c') + $tot('used', 'c') + $tot('revoked', 'c');
$amt = function ($v) { return rtrim(rtrim(number_format((float) $v, 2, '.', ''), '0'), '.'); };
$shortTime = function ($t) { return $t ? substr((string) $t, 5, 11) : '—'; };
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>充值卡密</h1>
            <p>按面额批量生成，放到发卡网售卖，用户在用户中心兑换成余额。每张只能兑一次，没有有效期。</p>
        </div>
    </div>

    <?php if (!empty($flashError)): ?>
        <div class="alert alert-danger"><?php echo $h($flashError); ?></div>
    <?php endif; ?>

    <?php if (!empty($issuedCodes)): ?>
        <div class="pa-card pa-card-body">
            <div class="pa-note ok" style="margin-bottom:12px">
                <i class="bi bi-check-circle"></i>
                <span><b><?php echo $h($issuedNotice !== '' ? $issuedNotice : ('已生成 ' . count($issuedCodes) . ' 张，下方列表也能再复制。')); ?></b>
                <?php if (!empty($issuedAmount)): ?> 面额 ¥<?php echo $h($issuedAmount); ?><?php endif; ?>
                <?php if (!empty($issuedBatchId)): ?> · 批次 <span class="pa-mono"><?php echo $h($issuedBatchId); ?></span><?php endif; ?></span>
            </div>
            <textarea id="issued-codes" class="form-control font-monospace" rows="<?php echo min(12, count($issuedCodes) + 1); ?>" readonly><?php
                $lines = [];
                foreach ($issuedCodes as $c) {
                    $lines[] = (string) ($c['plain'] ?? '');
                }
                echo $h(implode("\n", $lines));
            ?></textarea>
            <div style="margin-top:10px"><button type="button" class="btn btn-sm btn-primary" id="copy-issued-codes">复制全部</button></div>
        </div>
    <?php endif; ?>

    <section class="pa-card pa-card-body">
        <h2 class="admin-card-title">生成卡密</h2>
        <form action="/admin/recharge-codes/generate" method="post" class="pa-form-row">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <label class="pa-field" style="flex:0 1 160px" for="amount">面额（元）
                <input type="text" id="amount" name="amount" class="form-control" inputmode="decimal" required placeholder="例如 50" maxlength="10">
            </label>
            <label class="pa-field" style="flex:0 1 120px" for="count">张数
                <input type="number" id="count" name="count" class="form-control" required min="1" max="50" value="1">
            </label>
            <label class="pa-field" style="flex:1 1 260px" for="note">备注（选填）
                <input type="text" id="note" name="note" class="form-control" maxlength="80" placeholder="例如：发卡网 50 元档">
            </label>
            <button type="submit" class="btn btn-primary">生成</button>
        </form>
        <p class="help-text" style="margin:10px 0 0">单次最多 50 张，面额大于 0、不超过 10000。</p>
    </section>

    <div class="pa-stats">
        <a class="pa-stat" href="/admin/recharge-codes?status=unused">
            <span class="pa-stat-label">未使用</span>
            <span class="pa-stat-value"><?php echo (int) $tot('unused', 'c'); ?> <small>张 · ¥<?php echo $h($amt($tot('unused', 'amount'))); ?></small></span>
        </a>
        <a class="pa-stat" href="/admin/recharge-codes?status=used">
            <span class="pa-stat-label">已使用</span>
            <span class="pa-stat-value"><?php echo (int) $tot('used', 'c'); ?> <small>张 · ¥<?php echo $h($amt($tot('used', 'amount'))); ?></small></span>
        </a>
        <a class="pa-stat" href="/admin/recharge-codes?status=revoked">
            <span class="pa-stat-label">已作废</span>
            <span class="pa-stat-value"><?php echo (int) $tot('revoked', 'c'); ?> <small>张</small></span>
        </a>
    </div>

    <section class="pa-card pa-clip">
        <div class="pa-toolbar">
            <div class="pa-seg" role="group" aria-label="按状态筛选">
                <a class="<?php echo $filterStatus === '' ? 'on' : ''; ?>" href="/admin/recharge-codes">全部 <?php echo (int) $allCount; ?></a>
                <a class="<?php echo $filterStatus === 'unused' ? 'on' : ''; ?>" href="/admin/recharge-codes?status=unused">未使用 <?php echo (int) $tot('unused', 'c'); ?></a>
                <a class="<?php echo $filterStatus === 'used' ? 'on' : ''; ?>" href="/admin/recharge-codes?status=used">已使用 <?php echo (int) $tot('used', 'c'); ?></a>
                <a class="<?php echo $filterStatus === 'revoked' ? 'on' : ''; ?>" href="/admin/recharge-codes?status=revoked">已作废 <?php echo (int) $tot('revoked', 'c'); ?></a>
            </div>
            <?php if ($copyableLines): ?>
                <button type="button" class="btn btn-sm btn-outline" style="margin-left:auto" id="copy-listed-codes" data-codes="<?php echo $h(implode("\n", $copyableLines)); ?>"><i class="bi bi-files"></i>复制本页未使用卡密（<?php echo count($copyableLines); ?>）</button>
            <?php endif; ?>
        </div>

        <?php if ($missingPlainCount > 0): ?>
            <div class="pa-note warn" style="margin:14px 16px 0">
                <i class="bi bi-exclamation-triangle"></i>
                <span>有 <?php echo $missingPlainCount; ?> 张未使用卡密没有保存明文（生成时未入库），原码找不回。「补出缺失明文」会换成新卡密，请确认这些卡还没导入发卡网。
                <form action="/admin/recharge-codes/reissue-missing" method="post" style="display:inline;margin-left:8px" onsubmit="return confirm('将为无明文的未使用卡密换发新码，旧码不能再兑。确定？');">
                    <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                    <button type="submit" class="btn btn-sm btn-primary">补出缺失明文</button>
                </form></span>
            </div>
        <?php endif; ?>

        <?php if (empty($codes)): ?>
            <div class="pa-empty"><b>还没有卡密</b>在上面生成第一批。</div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>卡密</th><th class="num">面额</th><th>状态</th><th>批次</th><th>备注</th><th>使用人</th><th>使用/作废时间</th><th>创建时间</th><th class="act">操作</th></tr></thead>
                <tbody>
                <?php foreach ($codes as $c):
                    $st = (string) ($c['status'] ?? '');
                    $plain = $st === 'unused' ? trim((string) ($c['code_plain'] ?? '')) : '';
                ?>
                    <tr>
                        <td class="nowrap">
                            <?php if ($plain !== ''): ?>
                                <span class="pa-mono js-code" data-code="<?php echo $h($plain); ?>" style="letter-spacing:.04em">••••••••••••</span>
                            <?php elseif ($st === 'unused'): ?>
                                <span class="pa-muted">无明文</span>
                            <?php else: ?>
                                <span class="pa-muted">—</span>
                            <?php endif; ?>
                        </td>
                        <td class="num nowrap"><b>¥<?php echo $h($amt($c['amount'])); ?></b></td>
                        <td>
                            <?php if ($st === 'unused'): ?><span class="pa-badge ok">未使用</span>
                            <?php elseif ($st === 'used'): ?><span class="pa-badge">已使用</span>
                            <?php else: ?><span class="pa-badge bad">已作废</span><?php endif; ?>
                        </td>
                        <td class="pa-mono pa-muted" title="<?php echo $h($c['batch_id']); ?>"><?php echo $h(substr((string) $c['batch_id'], 0, 8)); ?></td>
                        <td><?php echo $h($c['note'] ?? ''); ?></td>
                        <td><?php echo $st === 'used' ? $h(($c['used_by_name'] ?? '') !== '' ? $c['used_by_name'] : ('#' . (int) ($c['used_by'] ?? 0))) : '<span class="pa-muted">—</span>'; ?></td>
                        <td class="nowrap pa-muted"><?php echo $h($st === 'used' ? $shortTime($c['used_at'] ?? '') : ($st === 'revoked' ? $shortTime($c['revoked_at'] ?? '') : '—')); ?></td>
                        <td class="nowrap pa-muted"><?php echo $h($shortTime($c['created_at'] ?? '')); ?></td>
                        <td class="act">
                            <?php if ($st === 'unused'): ?>
                            <div class="pa-acts">
                                <?php if ($plain !== ''): ?>
                                    <button type="button" class="btn btn-sm btn-outline js-show-one">显示</button>
                                    <button type="button" class="btn btn-sm btn-outline js-copy-one" data-code="<?php echo $h($plain); ?>">复制</button>
                                <?php else: ?>
                                    <form action="/admin/recharge-codes/reissue" method="post" onsubmit="return confirm('原码无法找回，将生成一张新卡密替换。确定？');">
                                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                                        <input type="hidden" name="id" value="<?php echo (int) $c['id']; ?>">
                                        <button type="submit" class="btn btn-sm btn-primary">补出</button>
                                    </form>
                                <?php endif; ?>
                                <form action="/admin/recharge-codes/revoke" method="post" onsubmit="return confirm('作废后这张卡密不能再兑换。确定？');">
                                    <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                                    <input type="hidden" name="id" value="<?php echo (int) $c['id']; ?>">
                                    <button type="submit" class="btn btn-sm btn-ghost-danger">作废</button>
                                </form>
                            </div>
                            <?php else: ?><span class="pa-muted">—</span><?php endif; ?>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <div class="pa-card-foot"><span>最多显示最近 300 条。已使用、已作废的不再保存明文。</span></div>
        <?php endif; ?>
    </section>
</div>

<script>
(function () {
    function copyText(text, btn, doneLabel) {
        function ok() {
            if (!btn) return;
            var old = btn.innerHTML;
            btn.textContent = doneLabel || '已复制';
            setTimeout(function () { btn.innerHTML = old; }, 1500);
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(text).then(ok);
            return;
        }
        var ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
        ok();
    }

    var issuedBtn = document.getElementById('copy-issued-codes');
    var issuedBox = document.getElementById('issued-codes');
    if (issuedBtn && issuedBox) {
        issuedBtn.addEventListener('click', function () { copyText(issuedBox.value, issuedBtn, '已复制'); });
    }
    var listBtn = document.getElementById('copy-listed-codes');
    if (listBtn) {
        listBtn.addEventListener('click', function () { copyText(listBtn.getAttribute('data-codes') || '', listBtn, '已复制'); });
    }
    document.querySelectorAll('.js-copy-one').forEach(function (btn) {
        btn.addEventListener('click', function () { copyText(btn.getAttribute('data-code') || '', btn, '已复制'); });
    });
    // 卡密默认打码，点「显示」才露出明文，再点隐藏
    document.querySelectorAll('.js-show-one').forEach(function (btn) {
        btn.addEventListener('click', function () {
            var cell = btn.closest('tr').querySelector('.js-code');
            if (!cell) return;
            var shown = cell.getAttribute('data-shown') === '1';
            cell.textContent = shown ? '••••••••••••' : cell.getAttribute('data-code');
            cell.setAttribute('data-shown', shown ? '0' : '1');
            btn.textContent = shown ? '显示' : '隐藏';
        });
    });
})();
</script>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
