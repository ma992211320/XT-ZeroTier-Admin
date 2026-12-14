<?php
use App\Helpers\Security;

$adminTitle = '服务器管理';
$adminPageHeading = '服务器管理';
$csrfForScript = Security::generateCsrfToken();
$adminExtraScripts = '<script>
$(document).ready(function() {
    $(\'.delete-server-btn\').click(function() {
        showDeleteServerModal($(this).data(\'server-id\'), $(this).data(\'server-name\'));
    });
    $(\'.check-status\').click(function() {
        var serverId = $(this).data(\'server-id\');
        var button = $(this);
        var originalText = button.text();
        button.text(\'检查中...\').prop(\'disabled\', true);
        $.ajax({
            url: \'/admin/check-server-status/\' + serverId,
            type: \'GET\',
            dataType: \'json\',
            success: function(response) {
                if (response.status === \'success\') {
                    var statusBadge = button.closest(\'.pa-tile\').find(\'.js-status\');
                    if (response.server_status === \'active\') {
                        statusBadge.removeClass(\'bad\').addClass(\'ok\').html(\'<span class="pa-dot"></span>运行中\');
                        alert(\'服务器状态已更新: 在线\');
                    } else {
                        statusBadge.removeClass(\'ok\').addClass(\'bad\').html(\'<span class="pa-dot bad"></span>离线\');
                        alert(\'服务器状态已更新: 离线\' + (response.error_message ? \'\\n原因: \' + response.error_message : \'\'));
                    }
                } else {
                    alert(\'检查服务器状态失败: \' + response.message);
                }
            },
            error: function() { alert(\'检查服务器状态失败\'); },
            complete: function() { button.text(originalText).prop(\'disabled\', false); }
        });
    });
});
function showDeleteServerModal(serverId, serverName) {
    $(\'#deleteServerModal\').remove();
    var csrfToken = \'' . addslashes($csrfForScript) . '\';
    var modal = $(\'<div class="modal fade" id="deleteServerModal" tabindex="-1"><div class="modal-dialog"><div class="modal-content"><div class="modal-header"><h5 class="modal-title">删除服务器</h5><button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="关闭"></button></div><div class="modal-body"><p>确定要删除服务器 <strong>\' + $(\'<div>\').text(serverName).html() + \'</strong> 吗？</p><p class="text-danger">注意：该服务器下的所有网络也将被同时删除！</p><div class="mt-3"><label class="form-label" for="confirmDeleteInput">请输入「确认删除」继续：</label><input type="text" class="form-control" id="confirmDeleteInput" placeholder="确认删除"></div></div><div class="modal-footer"><button type="button" class="btn btn-outline" data-bs-dismiss="modal">取消</button><button type="button" class="btn btn-danger" id="confirmDeleteBtn" disabled>删除服务器</button></div></div></div></div>\');
    $(\'body\').append(modal);
    var modalInstance = new bootstrap.Modal(modal);
    modalInstance.show();
    modal.find(\'#confirmDeleteInput\').on(\'input\', function() {
        modal.find(\'#confirmDeleteBtn\').prop(\'disabled\', $(this).val() !== \'确认删除\');
    });
    modal.find(\'#confirmDeleteBtn\').click(function() {
        if (modal.find(\'#confirmDeleteInput\').val() === \'确认删除\') {
            window.location.href = \'/admin/delete-server/\' + serverId + \'?csrf_token=\' + csrfToken;
        }
    });
    modal.on(\'hidden.bs.modal\', function() { modal.remove(); });
}
</script>';
$serverMetrics = $serverMetrics ?? [];
$adminExtraScripts .= '<script src="/design-system/server-metrics.js?v=20261028b"></script>'
    . '<script>ServerMetricsView.start(' . json_encode((object) $serverMetrics, JSON_UNESCAPED_UNICODE | JSON_HEX_TAG | JSON_HEX_AMP) . ');</script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$activeCount = 0;
foreach ($servers as $s) {
    $activeCount += $s['status'] === 'active' ? 1 : 0;
}
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>服务器管理</h1>
            <p>ZeroTier 控制器 <?php echo count($servers); ?> 台，<?php echo $activeCount; ?> 台运行中。网络开在哪台服务器上，由商城商品或开通时的选择决定。</p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/add-server" class="btn btn-primary"><i class="bi bi-plus-lg"></i>添加服务器</a>
        </div>
    </div>

    <?php if (empty($servers)): ?>
        <div class="pa-card"><div class="pa-empty"><b>还没有服务器</b>先添加一台 ZeroTier 控制器。</div></div>
    <?php else: ?>
    <div class="pa-cards srv-board">
        <?php foreach ($servers as $server): $on = $server['status'] === 'active'; $isExit = ($server['role'] ?? 'controller') === 'exit'; $nets = (int) ($server['network_count'] ?? 0); ?>
        <article class="pa-tile">
            <div class="pa-tile-top">
                <div style="display:flex;flex-direction:column;gap:4px;min-width:0">
                    <h2><?php echo $h($server['name']); ?><?php if ($isExit): ?> <span class="pa-badge info" style="vertical-align:middle">出口服务器</span><?php endif; ?></h2>
                    <p class="srv-sub"><span class="pa-mono"><?php echo $h($server['ip'] . ':' . (int) $server['port']); ?></span><?php if ($isExit): ?> · 节点 <span class="pa-mono"><?php echo $h($server['zt_node'] ?? ''); ?></span><?php elseif ($nets > 0): ?> · <?php echo $nets; ?> 个网络<?php else: ?> · 空闲<?php endif; ?></p>
                </div>
                <span class="pa-badge js-status <?php echo $on ? 'ok' : 'bad'; ?>"><span class="pa-dot<?php echo $on ? '' : ' bad'; ?>"></span><?php echo $on ? '运行中' : '离线'; ?></span>
            </div>
            <div class="srv-metrics is-compact js-metrics" data-compact="1" data-server-id="<?php echo (int) $server['id']; ?>"><div class="srv-m-empty">加载监控数据…</div></div>
            <div class="pa-tile-acts">
                <?php if (!$isExit): ?>
                <a href="/admin/servers/<?php echo (int) $server['id']; ?>/networks" class="btn btn-sm btn-outline">网络</a>
                <button type="button" class="btn btn-sm btn-outline check-status" data-server-id="<?php echo (int) $server['id']; ?>">检查状态</button>
                <?php endif; ?>
                <a href="/admin/edit-server/<?php echo (int) $server['id']; ?>" class="btn btn-sm btn-outline">编辑</a>
                <?php $clashInstalled = $serverMetrics[(int) $server['id']]['clashctl']['installed'] ?? null; ?>
                <a href="/admin/servers/<?= (int) $server['id'] ?>/clashctl" class="btn btn-sm btn-outline js-clashctl-entry" data-server-id="<?= (int) $server['id'] ?>"<?= $clashInstalled === null ? ' hidden' : '' ?>><?= $clashInstalled ? '代理管理' : '安装 clashctl' ?></a>
                <button type="button" class="btn btn-sm btn-ghost-danger delete-server-btn" style="margin-left:auto" data-server-id="<?php echo (int) $server['id']; ?>" data-server-name="<?php echo $h($server['name']); ?>">删除</button>
            </div>
        </article>
        <?php endforeach; ?>
    </div>
    <?php endif; ?>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
