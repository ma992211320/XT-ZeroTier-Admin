<?php
$adminTitle = $adminPageHeading = '打印账单与手续费';
$h = function ($v) { return htmlspecialchars((string)$v, ENT_QUOTES, 'UTF-8'); };
$m = function ($v) { return \App\Services\PrintBillingService::money((int)$v); };
$x = function ($v) { return \App\Services\PrintBillingService::exact((int)$v); };
$page = $page ?? 1; $status = $status ?? '';
$states = ['authorized'=>'待提交（未扣款）','reserved'=>'已扣款待提交','submitting'=>'提交结果待核对','review'=>'异常待核对','succeeded'=>'已结算','refunded'=>'已退款'];
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>
<div class="pa-stack">
    <div class="pa-head"><div><h1>打印账单与手续费</h1><p>双面算两页。每份任务记录用户扣款、共享方收入及平台手续费。</p></div></div>
    <?php if (isset($_SESSION['print_feedback'])): ?><div class="pa-note" role="status"><?= $h($_SESSION['print_feedback']) ?></div><?php unset($_SESSION['print_feedback']); endif; ?>
    <section class="pa-card pa-card-body">
        <h2 class="admin-card-title">手续费设置</h2>
        <form action="/admin/print-billing/settings" method="post" class="pa-form-row">
            <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
            <label class="form-check"><input class="form-check-input" name="enabled" value="1" type="checkbox" <?= $settings['enabled'] ? 'checked' : '' ?>>启用平台手续费</label>
            <label class="pa-field" for="print-fee">手续费比例（%）<input class="form-control" type="number" id="print-fee" name="percent" min="0" max="100" step="0.01" required value="<?= $h($settings['percent']) ?>"></label>
            <button class="btn btn-primary" type="submit">保存手续费</button>
        </form>
        <p class="help-text">关闭后共享方获得全部打印费。仅新授权任务使用新费率，账单保留原费率。收入精确到六位小数，不足一分钱的部分累计后自动转入账户余额。</p>
    </section>
    <section class="pa-card pa-card-body"><h2 class="admin-card-title">累计已结算</h2><div class="pa-form-row"><span>任务 <?= (int)$summary['count'] ?> 笔</span><span>用户支付 ¥<?= $m($summary['gross_cents']) ?></span><span>共享方收入 ¥<?= $x($summary['income_units']) ?></span><strong>平台手续费 ¥<?= $x($summary['fee_units']) ?></strong></div></section>
    <section class="pa-card pa-card-body"><h2 class="admin-card-title">打印任务 · 第 <?= (int)$page ?> 页</h2>
        <form method="get" class="pa-form-row"><label for="print-status">任务状态</label><select class="form-select" name="status" id="print-status"><option value="">全部状态</option><?php foreach ($states as $key => $label): ?><option value="<?= $h($key) ?>" <?= $status === $key ? 'selected' : '' ?>><?= $h($label) ?></option><?php endforeach; ?></select><button class="btn btn-outline" type="submit">筛选</button></form>
        <p class="help-text">提交到系统打印队列后结算；缺纸、卡纸或断电不能仅靠软件确认实际出纸。待核对任务不会自动重打，请与共享方核实后结算或退款。</p>
        <div style="overflow:auto"><table class="pa-table"><thead><tr><th>时间 / 任务</th><th>打印用户 / 共享账户</th><th>打印机 / 文档</th><th>页数 / 单价</th><th>用户支付</th><th>费率 / 平台手续费</th><th>共享方收入</th><th>状态 / 处理</th></tr></thead><tbody>
        <?php foreach ($jobs as $j): ?><tr>
            <td><?= $h($j['created_at']) ?><small style="display:block"><?= $h($j['id']) ?></small></td>
            <td><?= $h($j['payer_name']) ?> → <?= $h($j['owner_name']) ?></td>
            <td><?= $h($j['printer_name']) ?><small style="display:block"><?= $h($j['document_name']) ?></small></td>
            <td><?= (int)$j['pages'] ?> 页 × ¥<?= $m($j['unit_cents']) ?></td>
            <td>¥<?= $m($j['gross_cents']) ?></td><td><?= $m($j['fee_bps']) ?>% / ¥<?= $x($j['fee_units']) ?></td><td>¥<?= $x($j['income_units']) ?></td>
            <td><?= $h($states[$j['status']] ?? $j['status']) ?>
                <?php if (in_array($j['status'], ['reserved','submitting','review'], true)): ?>
                <form action="/admin/print-billing/resolve" method="post" onsubmit="return confirm('请先确认打印机队列中没有尚未完成的此任务，再处理。确定保存核对结果？');">
                    <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="id" value="<?= $h($j['id']) ?>">
                    <label>核对备注<input class="form-control" name="note" required maxlength="200" placeholder="填写核对结果"></label>
                    <button class="btn btn-sm btn-outline" name="action" value="settle">已交付，结算</button><button class="btn btn-sm btn-outline" name="action" value="refund">未交付，退款</button>
                </form><?php endif; ?>
                <?php if (!empty($j['resolution_note'])): ?><small style="display:block">管理员 #<?= (int)$j['resolved_by'] ?>：<?= $h($j['resolution_note']) ?></small><?php endif; ?>
            </td>
        </tr><?php endforeach; ?>
        <?php if (!$jobs): ?><tr><td colspan="8">暂无收费打印任务</td></tr><?php endif; ?>
        </tbody></table></div>
        <nav class="pa-form-row" aria-label="账单分页"><?php if ($page > 1): ?><a class="btn btn-outline" href="?status=<?= $h(rawurlencode($status)) ?>&amp;page=<?= $page-1 ?>">上一页</a><?php endif; ?><?php if (count($jobs) === 200): ?><a class="btn btn-outline" href="?status=<?= $h(rawurlencode($status)) ?>&amp;page=<?= $page+1 ?>">下一页</a><?php endif; ?></nav>
    </section>
</div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
