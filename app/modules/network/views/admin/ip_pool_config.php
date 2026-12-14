<?php
$adminTitle = 'IP 池配置 - 管理员后台';
$adminPageHeading = 'IP 池配置 - 管理员后台';
$adminExtraScripts = '<script>
        // 生成 CIDR 网段功能
        document.getElementById(\'generate_cidr\').addEventListener(\'click\', function() {
            // 生成一个随机的 192.168.x.0/24 网段
            const randomOctet = Math.floor(Math.random() * 256);
            const cidr = `192.168.${randomOctet}.0/24`;
            document.getElementById(\'cidr\').value = cidr;
            
            // 自动填充 IP 池起始/结束地址
            const ipBase = `192.168.${randomOctet}`;
            document.getElementById(\'ip_start\').value = `${ipBase}.1`;
            document.getElementById(\'ip_end\').value = `${ipBase}.254`;
        });
    </script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>IP 池配置</h2>
<div class="card">
                <div class="card-body">
                    <form action="/admin/ip-pool-config/post" method="POST">
                        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                        <input type="hidden" name="network_id" value="<?php echo $network['id']; ?>">
                        
                        <div class="mb-3">
                            <label for="network_name" class="form-label">网络名称</label>
                            <input type="text" class="form-control" id="network_name" value="<?php echo $network['name']; ?>" disabled>
                        </div>
                        
                        <div class="mb-3">
                            <label for="network_id_display" class="form-label">网络ID</label>
                            <input type="text" class="form-control" id="network_id_display" value="<?php echo $network['network_id']; ?>" disabled>
                        </div>
                        
                        <div class="mb-3">
                            <label for="cidr" class="form-label">CIDR 网段</label>
                            <div class="input-group">
                                <input type="text" class="form-control" id="cidr" name="cidr" placeholder="如 192.168.42.0/24" required>
                                <button type="button" class="btn btn-outline-secondary" id="generate_cidr">生成网络地址</button>
                            </div>
                        </div>
                        
                        <div class="mb-3">
                            <label for="ip_start" class="form-label">IP 分配池起始地址</label>
                            <input type="text" class="form-control" id="ip_start" name="ip_start" placeholder="如 192.168.42.1" required>
                        </div>
                        
                        <div class="mb-3">
                            <label for="ip_end" class="form-label">IP 分配池结束地址</label>
                            <input type="text" class="form-control" id="ip_end" name="ip_end" placeholder="如 192.168.42.254" required>
                        </div>
                        
                        <button type="submit" class="btn btn-primary">提交配置</button>
                        <button type="reset" class="btn btn-secondary">重置</button>
                        <a href="/admin/unassigned-networks" class="btn btn-secondary">返回</a>
                    </form>
                </div>
            </div>
        </div>
    </div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
