<?php
$adminTitle = '服务器网络管理 - 管理员后台';
$adminPageHeading = '服务器网络管理 - 管理员后台';
$adminExtraScripts = '<script>
        // 必须在 ready 外声明，删除/临时网络弹窗才能访问
        var serverId = ' . (int) $serverId . ';
        var csrfToken = ' . json_encode($csrfToken ?? '') . ';

        $(document).ready(function() {
            // 加载网络数据
            $.ajax({
                url: \'/api/servers/\' + serverId + \'/networks\',
                type: \'GET\',
                dataType: \'json\',
                timeout: 30000,
                success: function(response) {
                    if (response.success) {
                        var networks = response.data;
                        var tableBody = $(\'#network-table-body\');
                        tableBody.empty();
                        
                        if (networks.length === 0) {
                            tableBody.append(\'<tr><td colspan="7" class="text-center">系统内暂无网络</td></tr>\');
                        } else {
                            $.each(networks, function(index, network) {
                                // 处理IP分配池显示
                                var ipPoolText = \'未设置\';
                                if (network.ip_pool_configured) {
                                    ipPoolText = \'已配置\';
                                    if (network.ipAssignmentPools && network.ipAssignmentPools.length > 0) {
                                        var pool = network.ipAssignmentPools[0];
                                        ipPoolText = pool.ipRangeStart + \' ~ \' + pool.ipRangeEnd;
                                    }
                                }
                                
                                // 处理节点数显示
                                var nodeCount = network.total_count || 0;
                                
                                // 处理Moon ID显示
                                var moonId = network.moon_id || \'未设置\';
                                
                                // 处理自动IPv4地址状态显示
                                var assignIPv4Status = network.assign_ipv4 || false;
                                var statusIcon;
                                if (network.id > 0) {
                                    statusIcon = assignIPv4Status ? 
                                        \'<span class="text-success cursor-pointer" data-network-id="\' + network.id + \'"><i class="bi bi-check-circle"></i></span>\' : 
                                        \'<span class="text-danger cursor-pointer" data-network-id="\' + network.id + \'"><i class="bi bi-x-circle"></i></span>\';
                                } else {
                                    // 临时网络（id=0）禁用IPv4开关
                                    statusIcon = assignIPv4Status ? 
                                        \'<span class="text-success"><i class="bi bi-check-circle"></i></span>\' : 
                                        \'<span class="text-danger"><i class="bi bi-x-circle"></i></span>\';
                                }
                                
                                // 处理操作列，添加未分配提示
                                var actionColumn = \'\';
                                // 已分配到当前服务器的网络，显示查看详情和删除按钮
                                if (network.id > 0 && network.is_assigned_to_server) {
                                    actionColumn = \'<a href="/admin/network-detail/\' + network.id + \'?from=server&server_id=\' + serverId + \'" class="btn btn-sm btn-primary">查看详情</a> \';
                                    actionColumn += \'<button class="btn btn-sm btn-danger delete-network-btn" data-network-id="\' + network.id + \'" data-network-name="\' + network.name + \'">删除</button>\';
                                } else if (network.id > 0 && !network.is_assigned_to_server) {
                                    // 未分配网络只显示删除按钮
                                    actionColumn = \'<button class="btn btn-sm btn-danger delete-network-btn" data-network-id="\' + network.id + \'" data-network-name="\' + network.name + \'">删除</button>\';
                                } else if (network.id === 0) {
                                    // 临时网络（不在数据库中）显示添加到系统按钮
                                    actionColumn = \'<button class="btn btn-sm btn-success add-temp-network-btn" data-network-id="\' + network.network_id + \'" data-network-name="\' + network.name + \'">添加到系统</button> \';
                                    actionColumn += \'<button class="btn btn-sm btn-danger delete-temp-network-btn" data-network-id="\' + network.network_id + \'" data-network-name="\' + network.name + \'">删除</button>\';
                                }
                                // 检查网络是否未分配到当前服务器
                                if (!network.is_assigned_to_server) {
                                    actionColumn += \'<span class="ms-2 text-danger fw-bold">未分配</span>\';
                                }
                                
                                var row = \'<tr>\' +
                                    \'<td>\' + network.network_id + \'</td>\' +
                                    \'<td>\' + moonId + \'</td>\' +
                                    \'<td>\' + network.name + \'</td>\' +
                                    \'<td>\' + ipPoolText + \'</td>\' +
                                    \'<td>\' + statusIcon + \'</td>\' +
                                    \'<td>\' + nodeCount + \'</td>\' +
                                    \'<td>\' + actionColumn + \'</td>\' +
                                \'</tr>\';
                                tableBody.append(row);
                            });
                            
                            // 绑定状态切换点击事件
                            $(\'.cursor-pointer\').click(function() {
                                var networkId = $(this).data(\'network-id\');
                                var $element = $(this);
                                
                                // 显示loading状态
                                $element.html(\'<span class="spinner-border spinner-border-sm"></span>\');
                                
                                // 发送AJAX请求切换状态
                                $.ajax({
                                    url: \'/api/servers/\' + serverId + \'/networks/\' + networkId + \'/toggle-ipv4\',
                                    type: \'POST\',
                                    dataType: \'json\',
                                    success: function(response) {
                                        if (response.success) {
                                            // 更新状态图标
                                            if (response.data.assign_ipv4) {
                                                $element.html(\'<i class="bi bi-check-circle"></i>\').removeClass(\'text-danger\').addClass(\'text-success\');
                                            } else {
                                                $element.html(\'<i class="bi bi-x-circle"></i>\').removeClass(\'text-success\').addClass(\'text-danger\');
                                            }
                                            
                                            // 显示成功提示
                                            showToast(\'操作成功\', \'success\');
                                        } else {
                                            // 恢复原状态
                                            var currentStatus = $element.hasClass(\'text-success\');
                                            $element.html(currentStatus ? \'<i class="bi bi-check-circle"></i>\' : \'<i class="bi bi-x-circle"></i>\');
                                            $element.removeClass(\'text-danger text-success\').addClass(currentStatus ? \'text-success\' : \'text-danger\');
                                            
                                            // 检查是否需要IP地址池
                                            if (response.need_ip_pool) {
                                                showIpPoolModal(networkId);
                                            } else {
                                                // 显示其他错误提示
                                                showToast(\'操作失败: \' + response.message, \'danger\');
                                            }
                                        }
                                    },
                                    error: function() {
                                        // 恢复原状态
                                        var currentStatus = $element.hasClass(\'text-success\');
                                        $element.html(currentStatus ? \'<i class="bi bi-check-circle"></i>\' : \'<i class="bi bi-x-circle"></i>\');
                                        
                                        // 显示错误提示
                                        showToast(\'操作失败，请重试\', \'danger\');
                                    }
                                });
                            });
                            
                            // 绑定删除网络按钮点击事件
                            $(\'.delete-network-btn\').click(function() {
                                var networkId = $(this).data(\'network-id\');
                                var networkName = $(this).data(\'network-name\');
                                showDeleteNetworkModal(networkId, networkName);
                            });
                            
                            // 绑定删除临时网络按钮点击事件
                            $(\'.delete-temp-network-btn\').click(function() {
                                var networkId = $(this).data(\'network-id\');
                                var networkName = $(this).data(\'network-name\');
                                showDeleteTempNetworkModal(networkId, networkName);
                            });

                            $(\'.add-temp-network-btn\').click(function() {
                                var $btn = $(this);
                                var networkId = $btn.data(\'network-id\');
                                var networkName = $btn.data(\'network-name\') || networkId;
                                if (!confirm(\'将把网络 \' + networkId + \'（\' + networkName + \'）收入本系统，归属当前管理员。不会改控制器上的 IP 池和路由。确定？\')) {
                                    return;
                                }
                                $btn.prop(\'disabled\', true).text(\'添加中...\');
                                $.ajax({
                                    url: \'/api/servers/\' + serverId + \'/temp-network/adopt\',
                                    type: \'POST\',
                                    contentType: \'application/json\',
                                    data: JSON.stringify({ network_id: networkId, csrf_token: csrfToken }),
                                    dataType: \'json\',
                                    success: function(response) {
                                        if (response.success) {
                                            showToast(\'已添加到系统：\' + (response.name || networkId), \'success\');
                                            setTimeout(function() { location.reload(); }, 800);
                                        } else {
                                            showToast(response.message || \'添加失败\', \'danger\');
                                            $btn.prop(\'disabled\', false).text(\'添加到系统\');
                                        }
                                    },
                                    error: function() {
                                        showToast(\'添加失败，请重试\', \'danger\');
                                        $btn.prop(\'disabled\', false).text(\'添加到系统\');
                                    }
                                });
                            });
                        }
                    } else {
                        $(\'#network-table-body\').html(\'<tr><td colspan="7" class="text-center text-danger">加载网络数据失败</td></tr>\');
                    }
                },
                error: function() {
                    $(\'#network-table-body\').html(\'<tr><td colspan="7" class="text-center text-danger">加载网络数据失败</td></tr>\');
                }
            });
        });
        
        // 显示提示信息
        function showToast(message, type) {
            // 创建toast元素
            var toast = $(\'<div class="toast position-fixed top-20 end-0 z-50" role="alert" aria-live="assertive" aria-atomic="true">\' +
                \'<div class="toast-header bg-\' + type + \' text-white">\' +
                    \'<strong class="me-auto">提示</strong>\' +
                    \'<button type="button" class="btn-close btn-close-white" data-bs-dismiss="toast" aria-label="Close"></button>\' +
                \'</div>\' +
                \'<div class="toast-body">\' +
                    message +
                \'</div>\' +
            \'</div>\');
            
            // 添加到页面
            $(\'body\').append(toast);
            
            // 初始化并显示toast
            var toastInstance = new bootstrap.Toast(toast);
            toastInstance.show();
            
            // 3秒后自动移除
            setTimeout(function() {
                toast.remove();
            }, 3000);
        }
        
        // 显示IP地址池未分配的弹窗
        function showIpPoolModal(networkDbId) {
            // 检查是否已存在弹窗
            if ($(\'#ipPoolModal\').length > 0) {
                $(\'#ipPoolModal\').remove();
            }
            var poolLink = (parseInt(networkDbId, 10) > 0)
                ? \'<a href="/admin/ip-pool-config/\' + parseInt(networkDbId, 10) + \'" class="btn btn-primary">前往分配</a>\'
                : \'<button type="button" class="btn btn-primary" disabled>请先添加到系统</button>\';
            
            // 创建弹窗元素
            var modal = $(\'<div class="modal fade" id="ipPoolModal" tabindex="-1" aria-labelledby="ipPoolModalLabel" aria-hidden="true">\' +
                \'<div class="modal-dialog">\' +
                    \'<div class="modal-content">\' +
                        \'<div class="modal-header">\' +
                            \'<h5 class="modal-title" id="ipPoolModalLabel">IP地址池未分配</h5>\' +
                            \'<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>\' +
                        \'</div>\' +
                        \'<div class="modal-body">\' +
                            \'请先去分配IP地址池，然后再启用自动IPv4地址分配。\' +
                        \'</div>\' +
                        \'<div class="modal-footer">\' +
                            \'<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">取消</button>\' +
                            poolLink +
                        \'</div>\' +
                    \'</div>\' +
                \'</div>\' +
            \'</div>\');
            
            // 添加到页面
            $(\'body\').append(modal);
            
            // 初始化并显示弹窗
            var modalInstance = new bootstrap.Modal(modal);
            modalInstance.show();
            
            // 弹窗关闭后移除元素
            modal.on(\'hidden.bs.modal\', function () {
                modal.remove();
            });
        }
        
        // 显示删除网络确认弹窗
        function showDeleteNetworkModal(networkId, networkName) {
            // 检查是否已存在弹窗
            if ($(\'#deleteNetworkModal\').length > 0) {
                $(\'#deleteNetworkModal\').remove();
            }
            
            // 创建弹窗元素
            var modal = $(\'<div class="modal fade" id="deleteNetworkModal" tabindex="-1" aria-labelledby="deleteNetworkModalLabel" aria-hidden="true">\' +
                \'<div class="modal-dialog">\' +
                    \'<div class="modal-content">\' +
                        \'<div class="modal-header">\' +
                            \'<h5 class="modal-title" id="deleteNetworkModalLabel">删除网络</h5>\' +
                            \'<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>\' +
                        \'</div>\' +
                        \'<div class="modal-body">\' +
                            \'<p>确定要删除网络 <strong>\' + networkName + \'</strong> 吗？</p>\' +
                            \'<p class="text-danger">此操作不可恢复，请谨慎操作！</p>\' +
                            \'<div class="mt-3">\' +
                                \'<label for="confirmDeleteInput" class="form-label">请输入 "确认删除" 以确认操作：</label>\' +
                                \'<input type="text" class="form-control" id="confirmDeleteInput" placeholder="确认删除">\' +
                            \'</div>\' +
                        \'</div>\' +
                        \'<div class="modal-footer">\' +
                            \'<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">取消</button>\' +
                            \'<button type="button" class="btn btn-danger" id="confirmDeleteBtn" disabled>确认删除</button>\' +
                        \'</div>\' +
                    \'</div>\' +
                \'</div>\' +
            \'</div>\');
            
            // 添加到页面
            $(\'body\').append(modal);
            
            // 初始化并显示弹窗
            var modalInstance = new bootstrap.Modal(modal);
            modalInstance.show();
            
            // 绑定输入框事件
            var confirmInput = modal.find(\'#confirmDeleteInput\');
            var confirmBtn = modal.find(\'#confirmDeleteBtn\');
            var isConfirmed = false;
            
            confirmInput.on(\'input\', function() {
                var value = $(this).val();
                var $input = $(this);
                var $btn = confirmBtn;
                setTimeout(function() {
                    if ($input.val() === \'确认删除\') {
                        $btn.prop(\'disabled\', false);
                        isConfirmed = true;
                    } else {
                        $btn.prop(\'disabled\', true);
                        isConfirmed = false;
                    }
                }, 500);
            });
            
            // 绑定确认删除按钮事件
            confirmBtn.click(function() {
                if (confirmInput.val() === \'确认删除\') {
                    // 显示loading状态
                    confirmBtn.prop(\'disabled\', true);
                    confirmBtn.html(\'<span class="spinner-border spinner-border-sm"></span> 删除中...\');
                    
                    // 发送删除请求
                    $.ajax({
                        url: \'/api/servers/\' + serverId + \'/networks/\' + networkId + \'/delete\',
                        type: \'POST\',
                        dataType: \'json\',
                        timeout: 20000,
                        success: function(response) {
                            if (response.success) {
                                modalInstance.hide();
                                showToast(\'网络删除成功\', \'success\');
                                setTimeout(function() {
                                    location.reload();
                                }, 800);
                            } else {
                                showToast(\'删除失败: \' + (response.message || \'未知错误\'), \'danger\');
                                confirmBtn.prop(\'disabled\', false);
                                confirmBtn.html(\'确认删除\');
                            }
                        },
                        error: function(xhr, status) {
                            var msg = status === \'timeout\' ? \'删除超时，请重试\' : \'删除失败，请重试\';
                            try { showToast(msg, \'danger\'); } catch (e) {}
                            confirmBtn.prop(\'disabled\', false);
                            confirmBtn.html(\'确认删除\');
                        }
                    });
                }
            });
            
            // 弹窗关闭后移除元素
            modal.on(\'hidden.bs.modal\', function () {
                modal.remove();
            });
        }
        
        // 显示删除临时网络确认弹窗
        function showDeleteTempNetworkModal(networkId, networkName) {
            // 检查是否已存在弹窗
            if ($(\'#deleteTempNetworkModal\').length > 0) {
                $(\'#deleteTempNetworkModal\').remove();
            }
            
            // 创建弹窗元素
            var modal = $(\'<div class="modal fade" id="deleteTempNetworkModal" tabindex="-1" aria-labelledby="deleteTempNetworkModalLabel" aria-hidden="true">\' +
                \'<div class="modal-dialog">\' +
                    \'<div class="modal-content">\' +
                        \'<div class="modal-header">\' +
                            \'<h5 class="modal-title" id="deleteTempNetworkModalLabel">删除网络</h5>\' +
                            \'<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>\' +
                        \'</div>\' +
                        \'<div class="modal-body">\' +
                            \'<p>确定要在 ZeroTier 服务器上删除网络 <strong>\' + networkId + \'</strong> 吗？</p>\' +
                            \'<p class="text-warning">此操作将从 ZeroTier 服务器上删除网络，但不会删除数据库中的记录。</p>\' +
                            \'<p class="text-danger">此操作不可恢复，请谨慎操作！</p>\' +
                            \'<div class="mt-3">\' +
                                \'<label for="confirmDeleteTempInput" class="form-label">请输入 "确认删除" 以确认操作：</label>\' +
                                \'<input type="text" class="form-control" id="confirmDeleteTempInput" placeholder="确认删除">\' +
                            \'</div>\' +
                        \'</div>\' +
                        \'<div class="modal-footer">\' +
                            \'<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">取消</button>\' +
                            \'<button type="button" class="btn btn-danger" id="confirmDeleteTempBtn" disabled>确认删除</button>\' +
                        \'</div>\' +
                    \'</div>\' +
                \'</div>\' +
            \'</div>\');
            
            // 添加到页面
            $(\'body\').append(modal);
            
            // 初始化并显示弹窗
            var modalInstance = new bootstrap.Modal(modal);
            modalInstance.show();
            
            // 绑定输入框事件
            var confirmInput = modal.find(\'#confirmDeleteTempInput\');
            var confirmBtn = modal.find(\'#confirmDeleteTempBtn\');
            
            confirmInput.on(\'input\', function() {
                var value = $(this).val();
                var $input = $(this);
                var $btn = confirmBtn;
                // 延迟500毫秒后确认
                setTimeout(function() {
                    if ($input.val() === \'确认删除\') {
                        $btn.prop(\'disabled\', false);
                    } else {
                        $btn.prop(\'disabled\', true);
                    }
                }, 500);
            });
            
            // 绑定确认删除按钮事件
            confirmBtn.click(function() {
                if (confirmInput.val() === \'确认删除\') {
                    // 显示loading状态
                    confirmBtn.prop(\'disabled\', true);
                    confirmBtn.html(\'<span class="spinner-border spinner-border-sm"></span> 删除中...\');
                    
                    // 发送删除请求
                    $.ajax({
                        url: \'/api/servers/\' + serverId + \'/temp-network/delete\',
                        type: \'POST\',
                        contentType: \'application/json\',
                        data: JSON.stringify({ network_id: networkId }),
                        dataType: \'json\',
                        success: function(response) {
                            if (response.success) {
                                // 关闭弹窗
                                modalInstance.hide();
                                // 显示成功提示
                                showToast(\'网络删除成功\', \'success\');
                                // 重新加载网络列表
                                setTimeout(function() {
                                    location.reload();
                                }, 1000);
                            } else {
                                // 显示错误提示
                                showToast(\'删除失败: \' + response.message, \'danger\');
                                confirmBtn.prop(\'disabled\', false);
                                confirmBtn.html(\'确认删除\');
                            }
                        },
                        error: function() {
                            // 显示错误提示
                            showToast(\'删除失败，请重试\', \'danger\');
                            confirmBtn.prop(\'disabled\', false);
                            confirmBtn.html(\'确认删除\');
                        }
                    });
                }
            });
            
            // 弹窗关闭后移除元素
            modal.on(\'hidden.bs.modal\', function () {
                modal.remove();
            });
        }
    </script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card">
<h2>服务器网络管理 - <?php echo $server['name']; ?></h2>
<div class="mb-3">
                <a href="/admin/servers" class="btn btn-secondary">返回服务器列表</a>
            </div>
            
            <div class="card">
                <div class="card-body">
                    <table class="table table-striped">
                        <thead>
                            <tr>
                                <th>网络 ID</th>
                                <th>Moon ID</th>
                                <th>网络名称</th>
                                <th>IP 分配池</th>
                                <th>自动 IPv4 地址</th>
                                <th>节点数</th>
                                <th>操作</th>
                            </tr>
                        </thead>
                        <tbody id="network-table-body">
                            <!-- 网络数据将通过 AJAX 加载 -->
                            <tr>
                                <td colspan="7" class="text-center">加载中...</td>
                            </tr>
                        </tbody>
                        <tfoot>
                            <tr>
                                <td colspan="7" class="text-muted small">
                                    <i class="bi bi-info-circle"></i> 
                                    <span class="text-danger fw-bold">标注红色"未分配"</span> 的网络表示该网络未分配到当前服务器，但可以在其他服务器上查看和管理
                                </td>
                            </tr>
                        </tfoot>
                    </table>
                </div>
            </div>
        </div>
    </div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
