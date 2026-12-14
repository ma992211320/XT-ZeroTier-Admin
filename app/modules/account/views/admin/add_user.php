<?php
$adminTitle = '添加用户 - ZeroTier Web管理平台';
$adminPageHeading = '添加用户';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>添加用户</h2>
<form action="/admin/add-user/post" method="post">
                <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                <div class="form-group">
                    <label for="username">用户名</label>
                    <input type="text" id="username" name="username" required>
                </div>
                <div class="form-group">
                    <label for="email">邮箱</label>
                    <input type="email" id="email" name="email" required>
                </div>
                <div class="form-group">
                    <label for="password">密码</label>
                    <input type="password" id="password" name="password" required>
                </div>
                <div class="form-group">
                    <label for="name">姓名</label>
                    <input type="text" id="name" name="name">
                </div>
                <div class="form-group">
                    <label for="phone">联系电话</label>
                    <input type="text" id="phone" name="phone">
                </div>
                <div class="form-group">
                    <label for="zerotier_id">ZeroTier用户ID (My address)</label>
                    <input type="text" id="zerotier_id" name="zerotier_id">
                </div>
                <div class="form-group">
                    <label for="role">角色</label>
                    <select id="role" name="role">
                        <option value="user">普通用户</option>
                        <option value="subadmin">子管理员</option>
                        <option value="admin">管理员</option>
                    </select>
                </div>
                <div class="form-group">
                    <input type="submit" value="添加用户">
                    <a href="/admin/users" class="btn">返回列表</a>
                </div>
            </form>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
