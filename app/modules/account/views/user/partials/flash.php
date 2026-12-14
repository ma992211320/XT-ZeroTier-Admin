<?php if (isset($_SESSION['success'])): ?>
<div class="u-alert ok" role="status">
    <i class="bi bi-check-circle-fill" aria-hidden="true"></i>
    <span><?php echo $_SESSION['success']; unset($_SESSION['success']); ?></span>
</div>
<?php endif; ?>
<?php if (isset($_SESSION['error'])): ?>
<div class="u-alert bad" role="alert">
    <i class="bi bi-exclamation-circle-fill" aria-hidden="true"></i>
    <span><?php echo $_SESSION['error']; unset($_SESSION['error']); ?></span>
</div>
<?php endif; ?>
