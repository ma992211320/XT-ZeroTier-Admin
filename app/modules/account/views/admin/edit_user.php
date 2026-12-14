<?php
$adminTitle = '编辑用户 - ZeroTier Web管理平台';
$adminPageHeading = '编辑用户';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>编辑用户</h2>
<form action="/admin/edit-user/post" method="post">
                <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                <input type="hidden" name="user_id" value="<?php echo $user['id']; ?>">
                <div class="form-group">
                    <label for="username">用户名</label>
                    <input type="text" id="username" name="username" value="<?php echo $user['username']; ?>" required>
                </div>
                <div class="form-group">
                    <label for="email">邮箱</label>
                    <input type="email" id="email" name="email" value="<?php echo $user['email']; ?>" required>
                </div>
                <div class="form-group">
                    <label for="password">密码（留空表示不修改）</label>
                    <input type="password" id="password" name="password">
                </div>
                <div class="form-group">
                    <label for="name">姓名</label>
                    <input type="text" id="name" name="name" value="<?php echo isset($user['name']) ? $user['name'] : ''; ?>">
                </div>
                <div class="form-group">
                    <label for="phone">联系电话</label>
                    <input type="text" id="phone" name="phone" value="<?php echo isset($user['phone']) ? $user['phone'] : ''; ?>">
                </div>
                <div class="form-group">
                    <label for="zerotier_id">ZeroTier用户ID (My address)</label>
                    <input type="text" id="zerotier_id" name="zerotier_id" value="<?php echo isset($user['zerotier_id']) ? $user['zerotier_id'] : ''; ?>">
                </div>
                <div class="form-group">
                    <label for="role">角色</label>
                    <select id="role" name="role">
                        <option value="user" <?php echo $user['role'] === 'user' ? 'selected' : ''; ?>>普通用户</option>
                        <option value="subadmin" <?php echo $user['role'] === 'subadmin' ? 'selected' : ''; ?>>子管理员</option>
                        <option value="admin" <?php echo $user['role'] === 'admin' ? 'selected' : ''; ?>>管理员</option>
                    </select>
                </div>
                <div class="form-group">
                    <input type="submit" value="保存修改">
                    <a href="/admin/users" class="btn">返回列表</a>
                </div>
            </form>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
