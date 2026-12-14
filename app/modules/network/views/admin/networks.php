<?php
$adminTitle = '网络管理';
$adminPageHeading = '网络管理';
$adminExtraScripts = '<script>
(function () {
    var life = "all";
    var box = document.getElementById("netFind");
    var rows = document.querySelectorAll("#netRows tr[data-life]");
    function apply() {
        var q = (box && box.value || "").trim().toLowerCase();
        rows.forEach(function (r) {
            r.hidden = !((life === "all" || r.getAttribute("data-life") === life) && (!q || r.getAttribute("data-find").indexOf(q) >= 0));
        });
    }
    document.querySelectorAll("#lifeSeg button").forEach(function (b) {
        b.addEventListener("click", function () {
            life = b.getAttribute("data-life");
            document.querySelectorAll("#lifeSeg button").forEach(function (x) {
                x.classList.toggle("on", x === b);
                x.setAttribute("aria-pressed", x === b ? "true" : "false");
            });
            apply();
        });
    });
    if (box) box.addEventListener("input", apply);
    document.querySelectorAll(".js-copy-id").forEach(function (btn) {
        btn.addEventListener("click", function () {
            var t = btn.getAttribute("data-id");
            if (navigator.clipboard) navigator.clipboard.writeText(t);
            btn.innerHTML = "<i class=\"bi bi-check2\"></i>";
            setTimeout(function () { btn.innerHTML = "<i class=\"bi bi-files\"></i>"; }, 1200);
        });
    });
    var liveRows = Array.from(document.querySelectorAll("#netRows tr[data-live-id]"));
    var ids = liveRows.map(function (row) { return row.getAttribute("data-live-id"); });
    function drawStatus(data) {
        liveRows.forEach(function (row) {
            var result = data[row.getAttribute("data-live-id")] || {};
            var label = row.querySelector("[data-live-status]");
            var labels = {normal: "正常", missing: "控制器上没有", unconfigured: "未配置 API"};
            if (label) {
                label.textContent = labels[result.state] || "状态未知";
                label.classList.toggle("ok", result.state === "normal");
                label.classList.toggle("bad", result.state === "missing");
            }
            if (Number.isInteger(result.total)) {
                var cell = row.querySelector("[data-live-count]");
                cell.querySelector("[data-online]").textContent = Number.isInteger(result.online) ? result.online : "—";
                cell.querySelector("[data-total]").textContent = result.total;
                var limit = Number(cell.getAttribute("data-seat") || result.total);
                cell.querySelector(".pa-bar i").style.width = (limit ? Math.min(100, Math.round(result.total / limit * 100)) : 0) + "%";
            }
        });
    }
    if (ids.length) {
        fetch("/admin/networks/live-status?ids=" + encodeURIComponent(ids.join(",")), {credentials: "same-origin"}).then(function (response) {
            if (!response.ok) throw new Error("状态暂不可用");
            return response.json();
        }).then(function (result) {
            drawStatus(result.networks || {});
        }).catch(function () { drawStatus({}); });
    }
})();
</script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$lifeCounts = $lifeCounts ?? ['active' => 0, 'expired' => 0, 'deleted' => 0];
$lifeAll = array_sum($lifeCounts);
$daysLeft = function ($date) {
    $ts = $date ? strtotime((string) $date) : 0;
    return $ts ? (int) floor(($ts - time()) / 86400) : null;
};
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>网络管理</h1>
            <p>共 <?php echo (int) ($totalNetworks ?? count($networks)); ?> 个网络。节点数和在线状态直接从各台 ZeroTier 控制器读取。</p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/create-network" class="btn btn-primary"><i class="bi bi-plus-lg"></i>创建并开通网络</a>
        </div>
    </div>

    <section class="pa-card pa-clip">
        <div class="pa-toolbar">
            <div class="pa-seg" id="lifeSeg" role="group" aria-label="按状态筛选">
                <button type="button" class="on" aria-pressed="true" data-life="all">全部 <?php echo (int) $lifeAll; ?></button>
                <button type="button" aria-pressed="false" data-life="active">正常 <?php echo (int) $lifeCounts['active']; ?></button>
                <button type="button" aria-pressed="false" data-life="expired">宽限期 <?php echo (int) $lifeCounts['expired']; ?></button>
                <button type="button" aria-pressed="false" data-life="deleted">已注销 <?php echo (int) $lifeCounts['deleted']; ?></button>
            </div>
            <label class="pa-find">
                <i class="bi bi-search"></i>
                <input id="netFind" type="search" aria-label="搜索网络" placeholder="网络名称 / Network ID / 用户">
            </label>
        </div>

        <?php if (empty($networks)): ?>
            <div class="pa-empty"><b>暂无网络</b>点右上角「创建并开通网络」。</div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>网络</th><th>所属用户</th><th>服务器</th><th>节点（在线 / 全部）</th><th>到期</th><th>状态</th><th class="act">操作</th></tr></thead>
                <tbody id="netRows">
                <?php foreach ($networks as $network):
                    $life = $network['lifecycle_status'] ?: 'active';
                    $left = $daysLeft($network['expiry_date'] ?? '');
                    $seat = (int) ($network['seat_limit'] ?? 0);
                    $find = strtolower($network['name'] . ' ' . $network['network_id'] . ' ' . ($network['username'] ?? ''));
                ?>
                    <tr data-life="<?php echo $h($life); ?>" data-find="<?php echo $h($find); ?>"<?php if ($life !== 'deleted'): ?> data-live-id="<?php echo (int) $network['id']; ?>"<?php endif; ?>>
                        <td>
                            <div class="pa-name">
                                <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>"><?php echo $h($network['name']); ?></a>
                                <span style="display:flex;align-items:center;gap:4px"><span class="pa-mono"><?php echo $h($network['network_id']); ?></span>
                                    <button type="button" class="btn btn-sm btn-icon btn-outline js-copy-id" data-id="<?php echo $h($network['network_id']); ?>" aria-label="复制 Network ID" style="height:24px;width:24px;border:0"><i class="bi bi-files"></i></button></span>
                            </div>
                        </td>
                        <td><?php echo $h($network['username'] ?? '—'); ?></td>
                        <td><?php echo $h($network['server_name'] ?? '—'); ?></td>
                        <td class="nowrap" data-live-count data-seat="<?php echo $seat > 0 ? $seat : ''; ?>">
                            <span data-online>—</span> <span class="pa-muted">/ <span data-total>—</span><?php echo $seat > 0 ? '（上限 ' . $seat . '）' : ''; ?></span>
                            <div class="pa-bar"><i style="width:0%"></i></div>
                        </td>
                        <td class="nowrap">
                            <?php if ($left === null): ?><span class="pa-muted">长期</span>
                            <?php else: ?><?php echo $h(substr((string) $network['expiry_date'], 0, 10)); ?><span class="pa-sub"><?php echo $left >= 0 ? '剩 ' . $left . ' 天' : '已过期 ' . abs($left) . ' 天'; ?></span><?php endif; ?>
                        </td>
                        <td>
                            <?php if ($life === 'expired'): ?>
                                <span class="pa-badge warn">宽限期</span>
                            <?php elseif ($life === 'deleted'): ?>
                                <span class="pa-badge bad">已注销</span>
                            <?php else: ?>
                                <span class="pa-badge" data-live-status>正在读取</span>
                            <?php endif; ?>
                        </td>
                        <td class="act">
                            <div class="pa-acts">
                                <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>" class="btn btn-sm btn-outline">详情</a>
                                <a href="/admin/edit-network/<?php echo (int) $network['id']; ?>" class="btn btn-sm btn-outline">编辑</a>
                            </div>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>

        <?php if (isset($totalPages) && $totalPages > 1): ?>
        <div class="pa-card-foot">
            <span>第 <?php echo (int) $page; ?> / <?php echo (int) $totalPages; ?> 页</span>
            <ul class="pagination">
                <li class="page-item <?php echo $page > 1 ? '' : 'disabled'; ?>"><a class="page-link" href="/admin/networks?page=<?php echo max(1, (int) $page - 1); ?>">上一页</a></li>
                <?php for ($i = 1; $i <= $totalPages; $i++): ?>
                <li class="page-item <?php echo $i === (int) $page ? 'active' : ''; ?>"><a class="page-link" href="/admin/networks?page=<?php echo $i; ?>"><?php echo $i; ?></a></li>
                <?php endfor; ?>
                <li class="page-item <?php echo $page < $totalPages ? '' : 'disabled'; ?>"><a class="page-link" href="/admin/networks?page=<?php echo min((int) $totalPages, (int) $page + 1); ?>">下一页</a></li>
            </ul>
        </div>
        <?php endif; ?>
        <?php endif; ?>
    </section>

    <div class="pa-note" style="background:transparent;padding:0;color:var(--admin-text-muted);flex-wrap:wrap;gap:18px">
        <span><span class="pa-badge ok">正常</span> 成员可以连接</span>
        <span><span class="pa-badge warn">宽限期</span> 到期后 7 天内，成员授权已暂停，续费即恢复</span>
        <span><span class="pa-badge bad">已注销</span> 已从控制器删除，后台改到期日可按原 ID 重建</span>
    </div>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
