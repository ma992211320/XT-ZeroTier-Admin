<?php
$userTitle = '云端文件';
$userPageHeading = '云端文件';
$activePage = 'cloud-files';
$licenses = $licenses ?? [];
$csrfToken = $csrfToken ?? '';
$h = function ($v) { return htmlspecialchars((string) $v); };
$cfRoles = ['owner' => '机主', 'deputy' => '副管理员', 'member' => '成员'];
$userExtraHead = ($userExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/cloud-files.css?v=20261202f">';
// 页面内容（左栏储存端与共享、文件列表、预览弹窗）由 cloud-files.js 生成；所有文字用 textContent 写入。
$userExtraScripts = '<script src="/public/js/cloud-files.js?v=20261206-rootfiles"></script><script>XTCloudFiles.mount(document.getElementById(\'cfRoot\'));</script>';
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>云端文件</h1>
        <p>在权限内浏览和下载有云端副本的文件，点「查看」在线看图片、PDF、视频和文本；进了最里层的文件夹（里面没有子文件夹）可以「打包下载」里面的文件。网页端只能下载，上传和管理请在用户端操作。</p>
    </div>
    <div class="u-head-acts"><a class="u-btn" href="/user/storaged-members">授权与成员</a></div>
</header>

<div class="cf-root" id="cfRoot" data-cf data-cf-base="/user/cloud-files" data-cf-csrf="<?php echo $h($csrfToken); ?>">
    <select class="u-select" id="cfLicense" aria-label="储存端">
        <?php foreach ($licenses as $l): ?>
        <option value="<?php echo (int) $l['id']; ?>"><?php echo $h($l['name'] . ' · ' . ($cfRoles[$l['role']] ?? $l['role']) . ($l['bound'] ? '' : '（未激活）')); ?></option>
        <?php endforeach; ?>
    </select>
    <noscript><p class="muted">这个页面需要启用 JavaScript 才能浏览文件。</p></noscript>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
