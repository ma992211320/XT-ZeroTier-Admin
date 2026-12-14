<?php
/**
 * 储存端用户端授权列表。
 * @var array $shares
 * @var array $devices
 * @var string $csrfToken
 * @var string $formBase
 * @var int $licenseId
 * @var string $skin user|admin
 */
$shares = $shares ?? [];
$devices = $devices ?? [];
$csrfToken = $csrfToken ?? '';
$formBase = $formBase ?? '/user/storaged-members';
$licenseId = (int) ($licenseId ?? 0);
$isAdmin = (($skin ?? 'user') === 'admin');
$statusLabels = [
    'upgrade' => '请升级储存端',
    'offline' => '专机离线',
    'queued' => '已下发，等待专机',
    'pending' => '待批准',
    'approved' => '已生效',
    'revoked' => '已取消',
    'suspended' => '已冻结',
];
$userBadgeClass = [
    'upgrade' => 'user-badge user-badge-danger',
    'offline' => 'user-badge user-badge-danger',
    'queued' => 'user-badge user-badge-info',
    'pending' => 'user-badge user-badge-warning',
    'approved' => 'user-badge user-badge-success',
    'revoked' => 'user-badge user-badge-muted',
    'suspended' => 'user-badge user-badge-warning',
];
$adminBadgeClass = [
    'upgrade' => 'badge bg-danger',
    'offline' => 'badge bg-danger',
    'queued' => 'badge bg-info text-dark',
    'pending' => 'badge bg-warning text-dark',
    'approved' => 'badge bg-success',
    'revoked' => 'badge bg-secondary',
    'suspended' => 'badge bg-warning text-dark',
];
$cardClass = $isAdmin ? 'admin-acl-device' : 'user-card user-acl-device';
$mutedClass = $isAdmin ? 'help-text' : 'user-text-muted';
$headClass = $isAdmin ? 'admin-acl-head' : 'user-acl-head';
$tableClass = $isAdmin ? 'table table-striped' : 'user-table';
$primaryBtn = $isAdmin ? 'btn btn-primary' : 'user-btn user-btn-primary';
$secondaryBtn = $isAdmin ? 'btn btn-outline-secondary' : 'user-btn user-btn-secondary';
$dangerBtn = $isAdmin ? 'btn btn-outline-danger' : 'user-btn user-btn-danger';
$noteClass = $isAdmin ? 'form-control admin-acl-note' : 'user-form-input user-acl-note';
?>
<?php if (empty($devices)): ?>
    <p class="<?php echo $mutedClass; ?>">暂无用户端申请。用用户端连上储存端后刷新本页。</p>
<?php else: ?>
    <?php foreach ($devices as $d): ?>
        <?php
        $did = (string) ($d['device_id'] ?? '');
        $ui = (string) ($d['ui_status'] ?? '');
        $obs = (string) ($d['status'] ?? '');
        $perms = is_array($d['perms'] ?? null) ? $d['perms'] : [];
        $canEdit = in_array($ui, ['pending', 'approved', 'queued', 'offline'], true);
        $showPerms = $canEdit && !empty($shares);
        $wrapDetails = $showPerms && in_array($ui, ['approved', 'offline'], true);
        $formId = 'acl-perms-' . preg_replace('/[^A-Za-z0-9._-]/', '', $did);
        $badgeClass = $isAdmin
            ? ($adminBadgeClass[$ui] ?? 'badge bg-secondary')
            : ($userBadgeClass[$ui] ?? 'user-badge');
        $showApprove = $showPerms && $obs !== 'approved';
        $showSave = $showPerms && ($obs === 'approved' || $ui === 'queued');
        $showRevoke = ($obs === 'approved' || $obs === 'suspended' || $ui === 'queued');
        $permsAction = ($obs === 'approved' || $ui === 'queued') ? $formBase . '/perms' : $formBase . '/approve';
        ?>
        <div class="<?php echo $cardClass; ?>">
            <div class="<?php echo $headClass; ?>">
                <div>
                    <strong><?php echo htmlspecialchars((string) ($d['display_name'] ?? '')); ?></strong>
                    <div class="<?php echo $mutedClass; ?>">
                        电脑 <?php echo htmlspecialchars((string) ($d['machine'] ?? '')); ?>
                        · <?php echo htmlspecialchars((string) ($d['os_user'] ?? '')); ?>
                        · <?php echo htmlspecialchars((string) ($d['ip'] ?? '')); ?>
                        · 用户端 <?php $cv = (string) ($d['client_version'] ?? ''); echo $cv !== '' ? htmlspecialchars(preg_match('/^CS/', $cv) ? $cv . '（测试版）' : 'v' . $cv) : '版本未知'; ?>
                    </div>
                </div>
                <span class="<?php echo $badgeClass; ?>"><?php echo htmlspecialchars($statusLabels[$ui] ?? $ui); ?></span>
            </div>
            <?php if ($showPerms): ?>
            <form method="post" action="<?php echo htmlspecialchars($permsAction); ?>" id="<?php echo htmlspecialchars($formId); ?>">
                <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
                <input type="hidden" name="device_id" value="<?php echo htmlspecialchars($did); ?>">
                <?php if ($licenseId > 0): ?>
                    <input type="hidden" name="license_id" value="<?php echo $licenseId; ?>">
                <?php endif; ?>
                <?php if ($wrapDetails): ?><details class="user-acl-perms"><summary>改权限</summary><?php endif; ?>
                <div class="user-table-wrap user-acl-perms perm-batch">
                    <table class="<?php echo $tableClass; ?> perm-batch">
                        <thead>
                            <tr>
                                <th>共享</th>
                                <th><label><input type="checkbox" data-perm-all="download"> 可下载</label></th>
                                <th><label><input type="checkbox" data-perm-all="upload"> 可上传</label></th>
                                <th><label><input type="checkbox" data-perm-all="delete"> 可删除</label></th>
                                <th><label><input type="checkbox" data-perm-all="move"> 可移动</label></th>
                                <th><label title="项目右键「已存档」关闭云端快照，会删掉云端副本"><input type="checkbox" data-perm-all="cloud"> 关闭云端</label></th>
                            </tr>
                        </thead>
                        <tbody>
                        <?php foreach ($shares as $sh): ?>
                            <?php
                            $sid = (string) ($sh['share_id'] ?? '');
                            $p = $perms[$sid] ?? [];
                            $shareName = (string) ($sh['name'] ?? $sid);
                            if (($sh['kind'] ?? '') === 'scan') {
                                $shareName .= '（扫描）';
                            }
                            ?>
                            <tr>
                                <td><?php echo htmlspecialchars($shareName); ?></td>
                                <td><label><input type="checkbox" data-kind="download" name="perms[<?php echo htmlspecialchars($sid); ?>][download]" value="1" <?php echo !empty($p['download']) ? 'checked' : ''; ?>> 下载</label></td>
                                <td><label><input type="checkbox" data-kind="upload" name="perms[<?php echo htmlspecialchars($sid); ?>][upload]" value="1" <?php echo !empty($p['upload']) ? 'checked' : ''; ?>> 上传</label></td>
                                <td><label><input type="checkbox" data-kind="delete" name="perms[<?php echo htmlspecialchars($sid); ?>][delete]" value="1" <?php echo !empty($p['delete']) ? 'checked' : ''; ?>> 删除</label></td>
                                <td><?php if (($sh['kind'] ?? '') !== 'scan'): ?><label><input type="checkbox" data-kind="move" name="perms[<?php echo htmlspecialchars($sid); ?>][move]" value="1" <?php echo !empty($p['move']) ? 'checked' : ''; ?>> 移动</label><?php endif; ?></td>
                                <td><?php if (($sh['kind'] ?? '') !== 'scan'): ?><label><input type="checkbox" data-kind="cloud" name="perms[<?php echo htmlspecialchars($sid); ?>][cloud]" value="1" <?php echo !empty($p['cloud']) ? 'checked' : ''; ?>> 关闭云端</label><?php endif; ?></td>
                            </tr>
                        <?php endforeach; ?>
                        </tbody>
                    </table>
                </div>
                <?php if ($wrapDetails): ?></details><?php endif; ?>
            </form>
            <?php elseif ($canEdit && empty($shares)): ?>
                <p class="<?php echo $mutedClass; ?> user-mt-4">还没有共享，请先在储存端建共享后再批准。</p>
            <?php endif; ?>
            <?php if ($showApprove || $showSave || $showRevoke): ?>
            <div class="user-acl-actions">
                <div class="user-acl-actions-left">
                    <?php if ($showApprove): ?>
                        <button type="submit" form="<?php echo htmlspecialchars($formId); ?>" formaction="<?php echo htmlspecialchars($formBase . '/approve'); ?>" class="<?php echo $primaryBtn; ?>">批准</button>
                    <?php endif; ?>
                    <?php if ($showSave): ?>
                        <button type="submit" form="<?php echo htmlspecialchars($formId); ?>" class="<?php echo $secondaryBtn; ?>">保存权限</button>
                    <?php endif; ?>
                </div>
                <?php if ($showRevoke): ?>
                <form method="post" action="<?php echo htmlspecialchars($formBase . '/revoke'); ?>" class="user-acl-actions-right" onsubmit="return confirm('确定取消这台用户端的授权？');">
                    <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
                    <input type="hidden" name="device_id" value="<?php echo htmlspecialchars($did); ?>">
                    <?php if ($licenseId > 0): ?>
                        <input type="hidden" name="license_id" value="<?php echo $licenseId; ?>">
                    <?php endif; ?>
                    <input type="text" name="note" class="<?php echo $noteClass; ?>" placeholder="取消原因（可留空）">
                    <button type="submit" class="<?php echo $dangerBtn; ?>">取消授权</button>
                </form>
                <?php endif; ?>
            </div>
            <?php endif; ?>
        </div>
    <?php endforeach; ?>
<?php endif; ?>
<script>
(function () {
  function syncAll(table, kind) {
    var boxes = table.querySelectorAll('tbody input[data-kind="' + kind + '"]');
    var all = table.querySelector('thead input[data-perm-all="' + kind + '"]');
    if (!all || !boxes.length) return;
    var n = 0, i;
    for (i = 0; i < boxes.length; i++) {
      if (boxes[i].checked) n++;
    }
    all.checked = n === boxes.length;
    all.indeterminate = n > 0 && n < boxes.length;
  }
  function initTable(table) {
    ['download', 'upload', 'delete', 'move', 'cloud'].forEach(function (k) { syncAll(table, k); });
  }
  if (!window.xtPermColumnBound) {
    window.xtPermColumnBound = true;
    document.addEventListener('change', function (e) {
      var t = e.target;
      if (!t || t.tagName !== 'INPUT' || t.type !== 'checkbox') return;
      var table = t.closest('table.perm-batch');
      if (!table) return;
      var col = t.getAttribute('data-perm-all');
      if (col) {
        var on = t.checked;
        table.querySelectorAll('tbody input[data-kind="' + col + '"]').forEach(function (cb) {
          cb.checked = on;
        });
        t.indeterminate = false;
        return;
      }
      var kind = t.getAttribute('data-kind');
      if (kind) syncAll(table, kind);
    });
  }
  document.querySelectorAll('table.perm-batch').forEach(initTable);
})();
</script>
