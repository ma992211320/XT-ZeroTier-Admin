<?php
$userTitle = $userPageHeading = '打印收支'; $activePage = 'print-billing';
$h = function ($v) { return htmlspecialchars((string)$v, ENT_QUOTES, 'UTF-8'); };
$m = function ($v) { return \App\Services\PrintBillingService::money((int)$v); };
$x = function ($v) { return \App\Services\PrintBillingService::exact((int)$v); };
$page = $page ?? 1;
$states = ['authorized'=>'待提交（未扣款）','reserved'=>'已扣款待提交','submitting'=>'待核对','review'=>'异常待核对','succeeded'=>'已结算','refunded'=>'已退款'];
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>
<header class="u-head"><div><h1>打印收支</h1><p>双面按两页收费。收入扣除平台手续费后归共享账户，不足一分钱的部分累计保存。</p></div></header>
<section class="u-stats"><div class="u-card u-stat"><span class="lab">账户余额</span><span class="val">¥<?= $h($wallet['balance']) ?></span></div><div class="u-card u-stat"><span class="lab">打印收入累计尾数</span><span class="val">¥<?= $h($wallet['remainder']) ?></span><span class="foot">累计满 0.01 元自动转入余额</span></div><div class="u-card u-stat"><span class="lab">余额与尾数合计</span><span class="val">¥<?= $h($wallet['total']) ?></span></div></section>
<?php if (!empty($printUsers)): ?>
<section class="u-card clip"><div class="u-card-head" style="padding:16px 20px 0"><h2 style="margin:0;font-size:16px">我的打印机用户</h2><p style="margin:4px 0 12px;color:var(--u-muted,#64748b);font-size:13px">在用户端添加过你的收费打印机的用户。次数、页数、金额只算已结算的打印。</p></div><div class="u-scroll"><table class="u-table"><thead><tr><th>用户</th><th>添加的打印机</th><th>首次添加</th><th>次数</th><th>页数</th><th>金额</th><th>你的收入</th><th>最近打印</th><th></th></tr></thead><tbody>
<?php foreach ($printUsers as $pu): ?><tr><td><?= $h($pu['username']) ?><span class="sub"><?= $h($pu['email']) ?></span></td><td><?= $h($pu['printers'] ?: '—') ?></td><td><?= $h($pu['added_at']) ?></td><td><?= (int)$pu['jobs'] ?></td><td><?= (int)$pu['pages'] ?></td><td>¥<?= $h($pu['gross']) ?></td><td>¥<?= $h($pu['income']) ?></td><td><?= $h($pu['last_print_at'] ?: '—') ?></td><td><a href="?payer=<?= (int)$pu['user_id'] ?>">明细</a></td></tr><?php endforeach; ?>
</tbody></table></div></section>
<?php endif; ?>
<?php if (!empty($payer)): ?><p class="u-row" style="margin:0">只看 <b style="margin:0 4px"><?= $h($payerName) ?></b> 在你的打印机上的打印 · <a href="?">看全部收支</a></p><?php endif; ?>
<section class="u-card clip"><div class="u-scroll"><table class="u-table"><thead><tr><th>时间</th><th>类型 / 打印机</th><th>页数 × 单价</th><th>打印费</th><th>手续费</th><th>共享方收入</th><th>状态</th></tr></thead><tbody>
<?php foreach ($jobs as $j): ?><tr><td><?= $h($j['created_at']) ?></td><td><?= (int)$j['payer_id'] === $uid ? '打印消费' : '打印收入' ?> · <?= $h($j['printer_name']) ?><span class="sub"><?= $h($j['document_name']) ?><?php if ((int)$j['payer_id'] !== $uid && !empty($j['payer_name'])): ?> · <?= $h($j['payer_name']) ?><?php endif; ?></span></td><td><?= (int)$j['pages'] ?> × ¥<?= $m($j['unit_cents']) ?><?php if (!empty($j['copies']) && (int)$j['copies'] > 1): ?><span class="sub">每份 <?= intdiv((int)$j['pages'], (int)$j['copies']) ?> 页 × <?= (int)$j['copies'] ?> 份</span><?php endif; ?></td><td>¥<?= $m($j['gross_cents']) ?></td><td><?= $m($j['fee_bps']) ?>% / ¥<?= $x($j['fee_units']) ?></td><td>¥<?= $x($j['income_units']) ?></td><td><?= $h($states[$j['status']] ?? $j['status']) ?></td></tr><?php endforeach; ?>
<?php if (!$jobs): ?><tr><td colspan="7">暂无打印收支</td></tr><?php endif; ?>
</tbody></table></div></section>
<nav class="u-row" aria-label="打印收支分页"><?php $pq = !empty($payer) ? '&payer=' . (int)$payer : ''; ?><?php if ($page > 1): ?><a class="u-btn" href="?page=<?= $page-1 ?><?= $pq ?>">上一页</a><?php endif; ?><?php if (count($jobs) === 200): ?><a class="u-btn" href="?page=<?= $page+1 ?><?= $pq ?>">下一页</a><?php endif; ?></nav>
<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
