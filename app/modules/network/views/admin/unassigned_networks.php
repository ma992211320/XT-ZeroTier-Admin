<?php
$adminTitle = '未分配网络';
$adminPageHeading = '未分配网络';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>未分配网络</h1>
            <p>控制器上已有、但还没登记归属的网络。「补开通」写好 IP 池和路由后归到当前管理员名下；「分配」可以指定给其他用户。</p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/create-network" class="btn btn-primary"><i class="bi bi-plus-lg"></i>创建网络</a>
        </div>
    </div>

    <section class="pa-card pa-clip">
        <?php if (empty($networks)): ?>
            <div class="pa-empty">
                <span class="pa-av" style="margin:0 auto 10px;width:44px;height:44px;border-radius:12px"><i class="bi bi-check2"></i></span>
                <b>所有网络都已归属用户</b>
                控制器上新出现、网站还没登记的网络会列在这里。
            </div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>网络</th><th>服务器</th><th>登记时间</th><th class="act">操作</th></tr></thead>
                <tbody>
                <?php foreach ($networks as $network): ?>
                    <tr>
                        <td><div class="pa-name"><b><?php echo $h($network['name'] !== '' ? $network['name'] : '未命名'); ?></b><span class="pa-mono"><?php echo $h($network['network_id']); ?></span></div></td>
                        <td><?php echo $h($network['server_name'] ?? '—'); ?></td>
                        <td class="nowrap pa-muted"><?php echo $h(substr((string) $network['created_at'], 0, 16)); ?></td>
                        <td class="act">
                            <div class="pa-acts">
                                <form action="/admin/unassigned-networks/adopt/<?php echo (int) $network['id']; ?>" method="post" onsubmit="return confirm('将补写 IP 池与路由并迁入网络列表，归属当前管理员。确定？');">
                                    <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                                    <button type="submit" class="btn btn-sm btn-primary">补开通</button>
                                </form>
                                <a href="/admin/assign-network/<?php echo (int) $network['id']; ?>" class="btn btn-sm btn-outline">分配</a>
                                <a href="/admin/ip-pool-config/<?php echo (int) $network['id']; ?>" class="btn btn-sm btn-outline">IP 池</a>
                                <a href="/admin/test-network/<?php echo (int) $network['id']; ?>" class="btn btn-sm btn-outline">测试</a>
                            </div>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
    </section>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
