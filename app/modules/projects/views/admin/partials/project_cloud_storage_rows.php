<?php use App\Services\ProjectCloudService; ?>
<?php foreach ($licenses as $l): ?>
    <tr>
        <td><b><?php echo $h($l['machine_name']); ?></b><div class="pa-muted" style="font-size:12px">#<?php echo (int) $l['id']; ?> · 到期 <?php echo $h(substr((string) $l['expires_at'], 0, 10)); ?></div></td>
        <td><?php echo $h($l['username']); ?></td>
        <td><?php echo $l['online'] ? '<span class="pa-badge ok">在线</span>' : '<span class="pa-badge">离线</span>'; ?></td>
        <?php if (isset($l['used'])): ?>
            <td><?php echo $l['allowed'] ? '是' : '<span class="pa-muted">否</span>'; ?></td>
            <td><?php echo $h(ProjectCloudService::human($l['used'])); ?></td>
            <?php foreach (['up', 'down'] as $k): ?>
                <td><?php echo $h(ProjectCloudService::human($l['traffic_used'][$k])); ?><span class="pa-muted"> / <?php echo $h(ProjectCloudService::human($l['traffic_total'][$k])); ?></span></td>
            <?php endforeach; ?>
            <td><?php echo (int) $l['waiting'] ?: '<span class="pa-muted">0</span>'; ?></td>
            <td><?php echo (int) $l['mirrored'] ?: '<span class="pa-muted">0</span>'; ?></td>
        <?php else: ?>
            <td colspan="6" class="pa-muted">正在读取云端用量…</td>
        <?php endif; ?>
        <td><?php echo (int) $l['retain_projects'] ?: '<span class="pa-muted">0</span>'; ?></td>
        <td class="act"><a class="btn btn-sm btn-outline" href="#files" data-acf-browse="<?php echo (int) $l['id']; ?>" title="在「云端文件」里按目录浏览这台储存端的云端文件">浏览</a></td>
    </tr>
<?php endforeach; ?>
