<?php
/**
 * 储存端版本 + 远程更新。
 * @var array  $page      StoragedAcl::pageData
 * @var string $csrfToken
 * @var string $formBase  /user/storaged-members 或 /admin/storaged-members
 * @var int    $licenseId 后台页要带
 * @var string $skin      user|admin
 */
$isAdminSkin = (($skin ?? 'user') === 'admin');
$sv = (string) ($page['storage_version'] ?? '');
$svText = $sv === '' ? '未知（储存端升级到新版后显示）' : (preg_match('/^CS/', $sv) ? $sv . '（测试版）' : 'v' . $sv);
$online = !empty($page['synced']) && empty($page['offline']);
$note = (string) ($page['update_note'] ?? '');
?>
<div style="display:flex;flex-wrap:wrap;align-items:center;gap:10px 16px">
    <span>储存端版本 <b class="<?php echo $isAdminSkin ? 'pa-mono' : 'mono'; ?>"><?php echo htmlspecialchars($svText); ?></b></span>
    <?php if (!empty($page['update_pending'])): ?>
        <span class="<?php echo $isAdminSkin ? 'pa-muted' : 'muted'; ?>">已发出远程更新，等储存端接收（约 15 秒）</span>
    <?php elseif ($note !== ''): ?>
        <span class="<?php echo $isAdminSkin ? 'pa-muted' : 'muted'; ?>">远程更新：<?php echo htmlspecialchars($note); ?></span>
    <?php endif; ?>
    <form method="post" action="<?php echo htmlspecialchars($formBase . '/remote-update'); ?>" style="margin:0" onsubmit="return confirm('让储存端立即检查并安装新版本？更新时服务会重启，正在传的文件会中断（有上传进行中时储存端会自动推后）。');">
        <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
        <?php if (!empty($licenseId)): ?><input type="hidden" name="license_id" value="<?php echo (int) $licenseId; ?>"><?php endif; ?>
        <button type="submit" class="<?php echo $isAdminSkin ? 'btn btn-outline-secondary btn-sm' : 'u-btn sm'; ?>"<?php echo $online ? '' : ' disabled title="储存端在线时才能远程更新"'; ?>>远程更新</button>
    </form>
</div>
