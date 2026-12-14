<?php
$adminTitle = '用户充值 - ZeroTier Web管理平台';
$adminPageHeading = '用户充值';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>用户充值</h2>
<div class="user-info">
                <h3>用户信息</h3>
                <p><strong>用户名：</strong><?php echo $user['username']; ?></p>
                <p><strong>邮箱：</strong><?php echo $user['email']; ?></p>
                <p><strong>当前余额：</strong>¥<?php echo $user['balance']; ?></p>
            </div>
            
            <form action="/admin/recharge-user/post" method="post">
                <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                <input type="hidden" name="user_id" value="<?php echo $user['id']; ?>">
                <div class="form-group">
                    <label for="amount">充值金额</label>
                    <input type="number" id="amount" name="amount" step="0.01" min="0.01" placeholder="请输入充值金额" required>
                </div>
                <div class="form-group">
                    <label for="description">备注</label>
                    <input type="text" id="description" name="description" placeholder="可选">
                </div>
                <div class="form-group">
                    <input type="submit" value="确认充值">
                    <a href="/admin/users" style="margin-left: 10px; text-decoration: none; color: #333; border: 1px solid #ddd; padding: 10px 20px; border-radius: 3px; display: inline-block;">取消</a>
                </div>
            </form>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
