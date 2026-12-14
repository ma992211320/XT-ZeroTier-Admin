<?php
use App\Services\BoxRelayEventService;
use App\Services\BoxRelayDiagnosis;
$adminTitle = '中转故障时间线';
$adminPageHeading = $network['name'];
$detail = '/admin/network-detail/'.(int)$network['id'];
$h = static fn($v) => htmlspecialchars((string)$v, ENT_QUOTES | ENT_SUBSTITUTE, 'UTF-8');
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>
<div class="admin-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/networks">网络管理</a><span class="admin-breadcrumb-sep">/</span>
        <a href="<?= $detail ?>"><?= $h($network['name']) ?></a><span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">中转故障时间线</span>
    </nav>
    <a href="<?= $detail ?>/relay-events" class="btn btn-outline btn-sm">刷新</a>
</div>
<section class="admin-card">
    <div class="admin-section-head">
        <h3 class="admin-card-title">中转故障时间线</h3>
        <p class="help-text">展示最近七个 UTC 日期内收到的设备上报，按接收顺序排列。事件时间来自上报设备。</p>
    </div>
    <?php if ($unavailable): ?>
        <p class="no-data">暂时无法读取事件，请检查数据库迁移和服务状态。</p>
    <?php elseif (!$events): ?>
        <p class="no-data">此页暂无故障事件。</p>
    <?php else: ?>
        <div class="table-responsive"><table class="admin-table">
            <thead><tr><th>事件时间</th><th>收到时间</th><th>上报节点</th><th>目标节点</th><th>中转节点</th><th>事件</th><th>原因</th><th>延迟</th></tr></thead>
            <tbody>
            <?php foreach ($events as $row): ?>
                <tr>
                    <td><?= $h(date('m-d H:i:s',(int)$row['occurred_at'])) ?></td>
                    <td><?= $h(date('m-d H:i:s',(int)$row['received_at'])) ?></td>
                    <td class="font-mono"><?= $h($row['node_id']) ?></td>
                    <td class="font-mono"><?= $h($row['peer_id']) ?></td>
                    <td class="font-mono"><?= $h($row['relay_id'] ?? '—') ?></td>
                    <td title="故障编号 <?= $h($row['incident_id']) ?>"><?= $h(BoxRelayEventService::KINDS[$row['kind']] ?? '未知') ?></td>
                    <td><?= $h(BoxRelayEventService::REASONS[$row['reason'] ?? ''] ?? '—') ?></td>
                    <td><?= $row['latency_ms'] === null ? '—' : (int)$row['latency_ms'].' ms' ?></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table></div>
        <?php if ($nextBefore !== null): ?>
            <a class="btn btn-outline btn-sm" href="<?= $detail ?>/relay-events?before=<?= $nextBefore ?>">更早的事件</a>
        <?php endif; ?>
    <?php endif; ?>
</section>
<?php if (!$unavailable): ?>
<section class="admin-card">
    <h3 class="admin-card-title">故障诊断</h3>
    <p class="help-text">显示近 30 天最近 20 起进入分析队列的故障。设备上报多次失败、业务在 3 分钟内未报告恢复，或实测恢复耗时达到 3 分钟时，后台可按站点日限额生成一次诊断。</p>
    <?php if (!$analyses): ?><p class="no-data">暂无故障诊断。</p><?php endif; ?>
    <?php foreach ($analyses as $analysis):
        $facts = json_decode((string)$analysis['facts_json'],true) ?: [];
        $result = json_decode((string)$analysis['result_json'],true) ?: [];
        $status = ['pending'=>'等待分析','running'=>'分析中','failed'=>'本次分析未完成','complete'=>'分析完成'];
    ?>
    <details>
        <summary><?= $h(date('m-d H:i:s',(int)$analysis['created_at'])) ?> · 节点 <?= $h($analysis['node_id']) ?> · <?= $h($status[$analysis['state']] ?? '未知状态') ?></summary>
        <p>故障编号 <code><?= $h($analysis['incident_id']) ?></code></p>
        <?php if ($facts): ?>
            <p><strong>设备上报实测</strong> · 事件跨度 <?= (int)$facts['observed_span_s'] ?> 秒</p>
            <ul><?php foreach ($facts['event_counts'] as $kind=>$n): ?>
                <li><?= $h(BoxRelayEventService::KINDS[$kind] ?? '未知事件') ?> <?= (int)$n ?> 次</li>
            <?php endforeach; ?></ul>
        <?php endif; ?>
        <?php if ($result): ?>
            <p><strong>DeepSeek 推测</strong> · <?= $h(BoxRelayDiagnosis::HYPOTHESES[$result['hypothesis']] ?? '') ?>（置信度<?= ($result['confidence'] === 'medium' ? '中' : '低') ?>）</p>
            <p>依据为设备上报的「<?= $h(BoxRelayEventService::KINDS[$result['basis']] ?? '') ?>」。建议人工<?= $h(BoxRelayDiagnosis::CHECKS[$result['check']] ?? '') ?>。</p>
        <?php endif; ?>
    </details>
    <?php endforeach; ?>
</section>
<section class="admin-card">
    <details><summary>近 30 天每日事件计数（UTC）</summary>
        <?php if (!$daily): ?><p>暂无记录。</p><?php else: ?>
        <table class="admin-table"><thead><tr><th>日期</th><th>设备上报事件</th><th>次数</th></tr></thead><tbody>
        <?php foreach ($daily as $day): ?><tr><td><?= gmdate('Y-m-d',(int)$day['day_start']) ?></td><td><?= $h(BoxRelayEventService::KINDS[$day['kind']] ?? '') ?></td><td><?= (int)$day['n'] ?></td></tr><?php endforeach; ?>
        </tbody></table><?php endif; ?>
    </details>
</section>
<?php endif; ?>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
