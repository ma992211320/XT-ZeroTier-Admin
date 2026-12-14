<?php
// 包含在设备卡片中；账号流量由服务端提供，所有文字均转义后展示。
$t = $d['traffic'] ?? null;
$trafficState = $t['state'] ?? 'unknown';
$trafficStatusLabels = ['unlimited' => '不限流量', 'available' => '套餐生效中', 'exhausted' => '本月流量已用完', 'expired' => '套餐已到期', 'pending' => '套餐尚未生效', 'none' => '未开通套餐', 'unknown' => '账号信息不可用'];
$trafficBadge = in_array($trafficState, ['unlimited', 'available'], true) ? 'ok' : (in_array($trafficState, ['exhausted', 'expired'], true) ? 'bad' : 'warn');
$trafficExpiryLabel = '套餐到期';
$trafficExpiry = '—';
$trafficNote = '账号未关联或已删除';
if ($t) {
    $trafficNote = '每月 1 号重置用量';
    if ($t['unlimited']) { $trafficExpiry = '长期有效'; $trafficNote = '管理员账号不限流量'; }
    elseif ($t['active_plans'] > 0) {
        $trafficExpiry = substr((string) ($t['next_expires_at'] ?: $t['expires_at']), 0, 16);
        if ($t['active_plans'] > 1) {
            $trafficExpiryLabel = '最近一笔到期';
            $trafficNote .= ' · ' . (int) $t['active_plans'] . ' 份有效套餐，最晚结束于 ' . substr((string) $t['expires_at'], 0, 16);
        }
    } elseif ($trafficState === 'pending') { $trafficExpiry = '尚未生效'; $trafficNote = '将于 ' . substr((string) $t['starts_at'], 0, 16) . ' 开始生效'; }
    elseif ($trafficState === 'expired') { $trafficExpiryLabel = '最近到期'; $trafficExpiry = substr((string) $t['expired_at'], 0, 16); $trafficNote = '套餐已到期，可在套餐管理中续增额度'; }
    else { $trafficExpiry = '未开通'; $trafficNote = '暂无有效的服务器出口流量套餐'; }
}
$trafficPercent = $t ? max(0, min(100, (float) $t['used_percent'])) : 0;
?>
<section class="md-account" data-traffic data-state="<?php echo $h($trafficState); ?>" aria-label="账号流量与套餐">
    <div class="md-account-head">
        <div class="md-account-title"><i class="bi bi-person" aria-hidden="true"></i><b><?php echo $d['account'] !== '' ? $h($d['account']) : '未关联账号'; ?></b><span class="pa-badge <?php echo $trafficBadge; ?>" data-traffic-status data-traffic-field="status"><?php echo $h($trafficStatusLabels[$trafficState] ?? $trafficStatusLabels['unknown']); ?></span></div>
        <a class="md-account-link" data-traffic-link<?php if ($meshCanManageTraffic ?? true): ?> href="/admin/user-exit-traffic/<?php echo (int) ($t['user_id'] ?? 0); ?>"<?php endif; ?><?php echo $t && ($meshCanManageTraffic ?? true) ? '' : ' hidden'; ?>>套餐 <i class="bi bi-arrow-up-right" aria-hidden="true"></i></a>
    </div>
    <div class="md-account-metrics">
        <div class="md-account-remaining"><span class="md-account-label">本月剩余</span><b data-traffic-field="remaining"><?php echo $t ? ($t['unlimited'] ? '不限量' : $h($fmtTrafficBytes($t['remaining']))) : '—'; ?></b></div>
        <div><span class="md-account-label">已用 / 额度</span><b><span data-traffic-field="used"><?php echo $t ? $h($fmtTrafficBytes($t['used'])) : '—'; ?></span> / <span data-traffic-field="quota"><?php echo $t ? ($t['unlimited'] ? '不限量' : $h($fmtTrafficBytes($t['quota']))) : '—'; ?></span></b></div>
        <div class="md-account-expiry"><span class="md-account-label" data-traffic-field="expiry-label"><?php echo $h($trafficExpiryLabel); ?></span><b data-traffic-field="expiry"><?php echo $h($trafficExpiry); ?></b></div>
    </div>
    <div class="md-account-progress" data-traffic-progress role="progressbar" aria-label="账号本月流量使用比例" aria-valuemin="0" aria-valuemax="100" aria-valuenow="<?php echo $trafficPercent; ?>" aria-valuetext="本月已用 <?php echo $trafficPercent; ?>%"<?php echo !$t || $t['unlimited'] || $t['quota'] <= 0 ? ' hidden' : ''; ?>><span style="width:<?php echo $trafficPercent; ?>%"></span></div>
    <div class="md-account-notes"><span data-traffic-field="month"><?php echo $t ? $h($t['month']) . ' · ' : ''; ?>同账号设备共享</span><span data-traffic-field="note"><?php echo $h($trafficNote); ?></span></div>
    <span class="md-sub is-bad" data-traffic-stale hidden>流量更新失败，当前显示上次数据</span>
</section>
