<?php
$adminTitle = '网络状态监控 - ZeroTier Web管理平台';
$adminPageHeading = '网络状态监控';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>网络状态监控</h2>
            <?php if (empty($networkStatus)): ?>
                <div class="no-data">暂无网络状态数据</div>
            <?php else: ?>
                <table class="table table-striped table-hover">
                    <thead>
                        <tr>
                            <th>网络名称</th>
                            <th>网络ID</th>
                            <th>状态</th>
                            <th>更新时间</th>
                            <th>状态详情</th>
                        </tr>
                    </thead>
                    <tbody>
                        <?php foreach ($networkStatus as $status): ?>
                            <tr>
                                <td><?php echo $status['name']; ?></td>
                                <td><?php echo $status['network_id']; ?></td>
                                <td class="status-<?php echo $status['status']; ?>">
                                    <?php echo $status['status'] === 'active' ? '活跃' : '未激活'; ?>
                                </td>
                                <td><?php echo $status['updated_at']; ?></td>
                                <td>
                                    <div class="status-details">
                                        <?php echo json_encode(json_decode($status['status_data'], true), JSON_PRETTY_PRINT); ?>
                                    </div>
                                </td>
                            </tr>
                        <?php endforeach; ?>
                    </tbody>
                </table>
            <?php endif; ?>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
