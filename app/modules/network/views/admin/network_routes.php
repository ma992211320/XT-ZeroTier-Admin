<?php
$networkDbId = (int) $network['id'];
$isOnline = isset($ztStatus) && is_array($ztStatus);
$adminTitle = '路由管理';
$adminPageHeading = $network['name'] ?? '路由管理';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/networks">网络管理</a>
        <span class="admin-breadcrumb-sep">/</span>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>"><?php echo htmlspecialchars($network['name']); ?></a>
        <span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">路由</span>
    </nav>
    <div class="admin-page-actions">
        <button type="button" id="refresh-routes-btn" class="btn btn-outline btn-sm"><i class="bi bi-arrow-clockwise"></i> 刷新</button>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>/ip-pools" class="btn btn-secondary btn-sm"><i class="bi bi-hdd-network"></i> IP 池</a>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm"><i class="bi bi-arrow-left"></i> 返回详情</a>
    </div>
</div>

<div class="admin-detail-hero admin-edit-hero">
    <div class="admin-detail-hero-row">
        <span class="admin-detail-hero-id">
            Network ID
            <code class="font-mono"><?php echo htmlspecialchars($network['network_id']); ?></code>
        </span>
        <span class="status-<?php echo $isOnline ? 'active' : 'inactive'; ?>">
            <i class="bi bi-<?php echo $isOnline ? 'check-circle' : 'x-circle'; ?>"></i>
            <?php echo $isOnline ? '控制器在线' : '控制器离线'; ?>
        </span>
    </div>
    <p class="admin-route-hero-desc">管理 ZeroTier 网络的静态路由规则，用于将特定网段流量转发至指定成员节点。</p>
</div>

<div id="route-flash" class="admin-route-flash" hidden role="status"></div>

<div class="admin-card">
    <div class="admin-section-head">
        <h3 class="admin-card-title admin-mb-0">
            <i class="bi bi-signpost-split"></i> 现有路由
            <span class="admin-card-title-meta" id="route-count">加载中…</span>
        </h3>
        <p class="help-text">目标网段使用 CIDR 格式；网关留空表示本地网段路由</p>
    </div>

    <div class="admin-data-wrap">
        <table class="admin-data-table admin-route-table">
            <thead>
                <tr>
                    <th class="col-target">目标网段</th>
                    <th class="col-gateway">网关</th>
                    <th class="col-actions">操作</th>
                </tr>
            </thead>
            <tbody id="route-list">
                <tr class="admin-table-state">
                    <td colspan="3">
                        <span class="admin-table-loading"><i class="bi bi-arrow-repeat"></i> 加载路由列表…</span>
                    </td>
                </tr>
            </tbody>
        </table>
    </div>
</div>

<div class="admin-card">
    <h3 class="admin-card-title"><i class="bi bi-plus-circle"></i> 添加路由</h3>
    <form id="add-route-form" class="admin-route-add-form" novalidate>
        <div class="form-group admin-route-field">
            <label for="target">目标网段</label>
            <input type="text" id="target" class="form-control font-mono" placeholder="192.168.44.0/24" autocomplete="off" spellcheck="false">
            <p class="help-text">格式示例：192.168.44.0/24</p>
        </div>
        <div class="form-group admin-route-field">
            <label for="gateway">网关 IP</label>
            <input type="text" id="gateway" class="form-control font-mono" placeholder="留空 = 本地网段" autocomplete="off" spellcheck="false">
            <p class="help-text">指定成员 ZeroTier IP，留空则为本网段路由</p>
        </div>
        <div class="admin-route-submit">
            <button type="submit" id="add-route-btn" class="btn btn-primary">
                <i class="bi bi-plus-lg"></i> 添加路由
            </button>
        </div>
    </form>
</div>

<?php
$adminExtraScripts = <<<HTML
<script>
(function () {
    var networkId = {$networkDbId};
    var routeList = $('#route-list');
    var routeCount = $('#route-count');
    var routeFlash = $('#route-flash');
    var addBtn = $('#add-route-btn');

    function escapeHtml(value) {
        return String(value)
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
    }

    function showFlash(type, message) {
        routeFlash
            .removeClass('admin-alert-success admin-alert-error')
            .addClass('admin-alert admin-route-flash-inner ' + (type === 'success' ? 'admin-alert-success' : 'admin-alert-error'))
            .html('<i class="bi bi-' + (type === 'success' ? 'check-circle' : 'exclamation-triangle') + '"></i><span>' + escapeHtml(message) + '</span>')
            .prop('hidden', false);

        clearTimeout(showFlash._timer);
        showFlash._timer = setTimeout(function() {
            routeFlash.prop('hidden', true);
        }, 4000);
    }

    function setLoading() {
        routeCount.text('加载中…');
        routeList.html(
            '<tr class="admin-table-state"><td colspan="3">' +
            '<span class="admin-table-loading"><i class="bi bi-arrow-repeat"></i> 加载路由列表…</span>' +
            '</td></tr>'
        );
    }

    function setRouteCount(count) {
        routeCount.text(count + ' 条规则');
    }

    function renderEmpty() {
        setRouteCount(0);
        routeList.html(
            '<tr class="admin-table-state"><td colspan="3">' +
            '<div class="admin-table-empty"><i class="bi bi-signpost-split"></i><span>暂无路由规则</span></div>' +
            '</td></tr>'
        );
    }

    function renderError(message) {
        routeCount.text('—');
        routeList.html(
            '<tr class="admin-table-state"><td colspan="3">' +
            '<div class="admin-table-error"><i class="bi bi-exclamation-triangle"></i><span>' + escapeHtml(message) + '</span></div>' +
            '</td></tr>'
        );
    }

    function renderGateway(via) {
        if (!via) {
            return '<span class="admin-route-badge-local">本地网段</span>';
        }
        return '<span class="font-mono">' + escapeHtml(via) + '</span>';
    }

    function loadRoutes() {
        setLoading();

        $.ajax({
            url: '/api/admin/network/' + networkId + '/routes',
            type: 'GET',
            dataType: 'json',
            timeout: 15000,
            success: function(response) {
                if (!response || typeof response !== 'object') {
                    renderError('响应格式错误');
                    return;
                }

                if (response.error) {
                    renderError('加载失败：' + response.error);
                    return;
                }

                var routes = response.routes || [];
                routeList.empty();

                if (routes.length === 0) {
                    renderEmpty();
                    return;
                }

                setRouteCount(routes.length);

                $.each(routes, function(index, route) {
                    var target = route.target || '';
                    var row = '<tr>' +
                        '<td class="col-target font-mono">' + escapeHtml(target) + '</td>' +
                        '<td class="col-gateway">' + renderGateway(route.via) + '</td>' +
                        '<td class="col-actions">' +
                            '<button type="button" class="btn btn-outline btn-sm btn-route-delete delete-route" data-target="' + escapeHtml(target) + '">' +
                                '<i class="bi bi-trash"></i> 删除' +
                            '</button>' +
                        '</td>' +
                    '</tr>';
                    routeList.append(row);
                });
            },
            error: function(xhr, status) {
                var errorMsg = '加载路由列表失败';
                if (xhr.status === 401) {
                    errorMsg = '认证失败，请重新登录';
                } else if (xhr.status === 404) {
                    errorMsg = '网络不存在';
                } else if (status === 'timeout') {
                    errorMsg = '请求超时，请检查 ZeroTier API 连接';
                } else if (xhr.responseJSON && xhr.responseJSON.error) {
                    errorMsg = xhr.responseJSON.error;
                } else if (xhr.status) {
                    errorMsg = 'HTTP ' + xhr.status;
                }
                renderError(errorMsg);
            }
        });
    }

    function deleteRoute(target) {
        $.ajax({
            url: '/api/admin/network/' + networkId + '/routes/delete',
            type: 'POST',
            contentType: 'application/json',
            dataType: 'json',
            data: JSON.stringify({ target: target }),
            success: function(response) {
                if (response && response.error) {
                    showFlash('error', '删除失败：' + response.error);
                    return;
                }
                showFlash('success', '已删除路由 ' + target);
                loadRoutes();
            },
            error: function(xhr) {
                var message = (xhr.responseJSON && xhr.responseJSON.error) ? xhr.responseJSON.error : '删除路由失败';
                showFlash('error', message);
            }
        });
    }

    $(document).ready(function() {
        loadRoutes();

        $('#refresh-routes-btn').on('click', function() {
            loadRoutes();
        });

        $('#add-route-form').on('submit', function(e) {
            e.preventDefault();

            var target = $('#target').val().trim();
            var gateway = $('#gateway').val().trim();

            if (!target) {
                showFlash('error', '请输入目标网段');
                $('#target').focus();
                return;
            }

            var targetRegex = /^\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\/\d{1,2}$/;
            if (!targetRegex.test(target)) {
                showFlash('error', '目标网段格式不正确，请输入如 192.168.44.0/24');
                $('#target').focus();
                return;
            }

            var newRoute = { target: target };
            if (gateway) {
                newRoute.via = gateway;
            }

            addBtn.prop('disabled', true).addClass('is-loading');

            $.ajax({
                url: '/api/admin/network/' + networkId + '/routes/add',
                type: 'POST',
                contentType: 'application/json',
                dataType: 'json',
                data: JSON.stringify(newRoute),
                success: function(response) {
                    if (response && response.error) {
                        showFlash('error', '添加失败：' + response.error);
                        return;
                    }
                    showFlash('success', '已添加路由 ' + target);
                    $('#target').val('');
                    $('#gateway').val('');
                    loadRoutes();
                },
                error: function(xhr) {
                    var message = (xhr.responseJSON && xhr.responseJSON.error) ? xhr.responseJSON.error : '添加路由失败';
                    showFlash('error', message);
                },
                complete: function() {
                    addBtn.prop('disabled', false).removeClass('is-loading');
                }
            });
        });

        $(document).on('click', '.delete-route', function() {
            var target = $(this).data('target');
            if (confirm('确定要删除路由 ' + target + ' 吗？')) {
                deleteRoute(target);
            }
        });
    });
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_end.php';
?>
