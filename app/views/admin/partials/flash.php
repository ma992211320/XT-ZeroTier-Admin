<?php if (isset($_SESSION['success'])): ?>
<div class="admin-alert admin-alert-success">
    <i class="bi bi-check-circle-fill"></i>
    <span><?php echo $_SESSION['success']; unset($_SESSION['success']); ?></span>
</div>
<?php endif; ?>
<?php if (isset($_SESSION['error'])): ?>
<div class="admin-alert admin-alert-error">
    <i class="bi bi-exclamation-circle-fill"></i>
    <span><?php echo $_SESSION['error']; unset($_SESSION['error']); ?></span>
</div>
<?php endif; ?>
