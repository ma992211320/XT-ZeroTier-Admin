<?php
$adminTitle = '分配网络 - 管理员后台';
$adminPageHeading = '分配网络 - 管理员后台';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>分配网络</h2>
<div class="card">
                <div class="card-body">
                    <form action="/admin/assign-network/post" method="POST">
                        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                        <input type="hidden" name="network_id" value="<?php echo $network['id']; ?>">
                        
                        <div class="mb-3">
                            <label for="network_name" class="form-label">网络名称</label>
                            <input type="text" class="form-control" id="network_name" value="<?php echo $network['name']; ?>" disabled>
                        </div>
                        
                        <div class="mb-3">
                            <label for="network_id" class="form-label">网络ID</label>
                            <input type="text" class="form-control" id="network_id" value="<?php echo $network['network_id']; ?>" disabled>
                        </div>
                        
                        <div class="mb-3">
                            <label for="user_id" class="form-label">选择用户</label>
                            <select class="form-select" id="user_id" name="user_id" required>
                                <option value="">请选择用户</option>
                                <?php foreach ($users as $user): ?>
                                    <option value="<?php echo $user['id']; ?>"><?php echo $user['username']; ?> (<?php echo $user['email']; ?>)</option>
                                <?php endforeach; ?>
                            </select>
                        </div>
                        
                        <button type="submit" class="btn btn-primary">分配网络</button>
                        <a href="/admin/unassigned-networks" class="btn btn-secondary">取消</a>
                    </form>
                </div>
            </div>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
