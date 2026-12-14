<?php
$userTitle = '操作成功';
$userPageHeading = '操作成功';
$activePage = '';
$message = isset($_GET['message']) ? $_GET['message'] : '操作已完成';
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>

<div class="user-card user-center-narrow" style="text-align:center;">
    <i class="bi bi-check-circle-fill" style="font-size:3rem;color:var(--user-success);"></i>
    <h2 style="margin:16px 0 24px;">操作成功</h2>
    <div class="user-alert user-alert-success">
        <i class="bi bi-check-circle-fill"></i>
        <span><?php echo htmlspecialchars($message); ?></span>
    </div>
    <a href="/user/dashboard" class="user-btn user-btn-primary" style="margin-top:24px;">返回仪表盘</a>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
