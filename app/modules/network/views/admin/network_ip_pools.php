<?php
use App\Helpers\Security;

$networkDbId = (int) $network['id'];
$isOnline = isset($ztStatus) && is_array($ztStatus);
$csrfToken = Security::generateCsrfToken();
$poolCount = count($ipAssignmentPools);
$v4AssignEnabled = $isOnline && !empty($ztStatus['v4AssignMode']['zt']);
$existingPoolStarts = array_values(array_map(function ($pool) {
    return $pool['ipRangeStart'] ?? '';
}, $ipAssignmentPools));

$adminTitle = 'IP 分配池';
$adminPageHeading = $network['name'] ?? 'IP 分配池';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/networks">网络管理</a>
        <span class="admin-breadcrumb-sep">/</span>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>"><?php echo htmlspecialchars($network['name']); ?></a>
        <span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">IP 分配池</span>
    </nav>
    <div class="admin-page-actions">
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>/routes" class="btn btn-secondary btn-sm"><i class="bi bi-signpost-split"></i> 路由</a>
        <a href="/admin/network-detail/<?php echo $networkDbId; ?>" class="btn btn-outline btn-sm"><i class="bi bi-arrow-left"></i> 返回详情</a>
    </div>
</div>

<div class="admin-ip-pool-page">
<div class="admin-detail-hero admin-edit-hero admin-ip-pool-hero">
    <div class="admin-detail-hero-row">
        <span class="admin-detail-hero-id">
            Network ID
            <code class="font-mono"><?php echo htmlspecialchars($network['network_id']); ?></code>
        </span>
        <span class="status-<?php echo $isOnline ? 'active' : 'inactive'; ?>">
            <i class="bi bi-<?php echo $isOnline ? 'check-circle' : 'x-circle'; ?>"></i>
            <?php echo $isOnline ? '控制器在线' : '控制器离线'; ?>
        </span>
        <span class="badge bg-primary"><?php echo $poolCount; ?> 个 IP 池</span>
        <?php if ($v4AssignEnabled): ?>
        <span class="badge bg-success">已启用自动分配 IPv4</span>
        <?php else: ?>
        <span class="badge bg-secondary">未启用自动分配 IPv4</span>
        <?php endif; ?>
    </div>
    <p class="admin-route-hero-desc">
        IP 分配池定义 ZeroTier 可为成员自动分配的 IPv4 范围。需配合 CIDR 本地路由，并启用自动分配后成员加入才会获得地址。
    </p>
</div>

<div class="admin-ip-pool-split">
<div class="admin-card admin-ip-pool-panel">
    <div class="admin-section-head">
        <h3 class="admin-card-title admin-mb-0">
            <i class="bi bi-hdd-network"></i> 已配置的 IP 分配池
            <span class="admin-card-title-meta"><?php echo $poolCount; ?> 个</span>
        </h3>
        <p class="help-text">从下列范围为节点分配 IPv4（建议 .1–.254）</p>
    </div>

    <?php if (empty($ipAssignmentPools)): ?>
    <div class="admin-table-empty admin-ip-pool-empty">
        <i class="bi bi-hdd-network"></i>
        <span>暂无 IP 分配池，请在右侧添加或自动生成</span>
    </div>
    <?php else: ?>
    <div class="admin-data-wrap">
        <table class="admin-data-table admin-ip-pool-table">
            <thead>
                <tr>
                    <th class="col-start">起始 IP</th>
                    <th class="col-end">结束 IP</th>
                    <th class="col-size">可用数量</th>
                    <th class="col-actions">操作</th>
                </tr>
            </thead>
            <tbody>
                <?php foreach ($ipAssignmentPools as $pool): ?>
                <?php
                    $start = $pool['ipRangeStart'] ?? '';
                    $end = $pool['ipRangeEnd'] ?? '';
                    $size = 0;
                    if ($start !== '' && $end !== '' && filter_var($start, FILTER_VALIDATE_IP) && filter_var($end, FILTER_VALIDATE_IP)) {
                        $size = max(0, ip2long($end) - ip2long($start) + 1);
                    }
                ?>
                <tr>
                    <td class="font-mono"><?php echo htmlspecialchars($start); ?></td>
                    <td class="font-mono"><?php echo htmlspecialchars($end); ?></td>
                    <td><?php echo $size > 0 ? (int) $size . ' 个地址' : '—'; ?></td>
                    <td class="col-actions">
                        <a href="/admin/network-detail/<?php echo $networkDbId; ?>/ip-pools/delete/<?php echo urlencode($start); ?>/<?php echo urlencode($end); ?>"
                           class="btn btn-outline btn-sm btn-route-delete"
                           onclick="return confirm('确定要删除 IP 池 <?php echo htmlspecialchars($start, ENT_QUOTES); ?> – <?php echo htmlspecialchars($end, ENT_QUOTES); ?> 吗？');">
                            <i class="bi bi-trash"></i> 删除
                        </a>
                    </td>
                </tr>
                <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</div>

<div class="admin-card admin-ip-pool-panel">
    <h3 class="admin-card-title"><i class="bi bi-plus-circle"></i> 添加 IP 分配池</h3>

    <form method="post" action="/admin/network-detail/<?php echo $networkDbId; ?>/ip-pools/add" class="admin-ip-pool-form" id="ip-pool-form">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">

        <div class="admin-ip-pool-generate-bar">
            <div>
                <strong>自动生成（符合 ZeroTier 规范）</strong>
                <p class="help-text">在 10.147.x.0/24 私有网段内生成池（RFC1918 + ZeroTier 常用范围），起始 .1、结束 .254，并自动勾选路由与自动分配。</p>
            </div>
            <button type="button" class="btn btn-secondary" id="generate-ip-pool-btn">
                <i class="bi bi-magic"></i> 自动生成
            </button>
        </div>

        <div class="admin-ip-pool-fields">
            <div class="form-group admin-ip-pool-field">
                <label for="cidr">CIDR 网段</label>
                <input type="text" id="cidr" name="cidr" class="form-control font-mono" placeholder="10.147.18.0/24" autocomplete="off" spellcheck="false">
                <p class="help-text">对应本地路由的目标网段，留空则按起始 IP 推导为 x.x.x.0/24</p>
            </div>
            <div class="form-group admin-ip-pool-field">
                <label for="ip_start">起始 IP</label>
                <input type="text" id="ip_start" name="ip_start" class="form-control font-mono" placeholder="10.147.18.1" required autocomplete="off" spellcheck="false">
                <p class="help-text">分配范围起点，建议 .1</p>
            </div>
            <div class="form-group admin-ip-pool-field">
                <label for="ip_end">结束 IP</label>
                <input type="text" id="ip_end" name="ip_end" class="form-control font-mono" placeholder="10.147.18.254" required autocomplete="off" spellcheck="false">
                <p class="help-text">分配范围终点，建议 .254</p>
            </div>
        </div>

        <div class="admin-ip-pool-options">
            <label class="admin-form-check admin-form-check-inline">
                <input type="checkbox" id="auto_add_route" name="auto_add_route" value="1" checked>
                <span>
                    <span class="admin-form-check-title">同步添加本地路由</span>
                    <span class="admin-form-check-desc">为 CIDR 网段添加 via 为空的本地路由（ZeroTier 分配 IP 的必要条件）</span>
                </span>
            </label>
            <label class="admin-form-check admin-form-check-inline">
                <input type="checkbox" id="enable_v4_assign" name="enable_v4_assign" value="1" checked>
                <span>
                    <span class="admin-form-check-title">启用 ZeroTier 自动分配 IPv4</span>
                    <span class="admin-form-check-desc">设置 v4AssignMode.zt = true，成员加入后可自动获得池内地址</span>
                </span>
            </label>
        </div>

        <div class="admin-form-footer admin-ip-pool-footer">
            <button type="submit" class="btn btn-primary"><i class="bi bi-check-lg"></i> 添加 IP 池</button>
            <button type="reset" class="btn btn-outline">重置</button>
        </div>
    </form>
</div>
</div>
</div>

<?php
$existingPoolStartsJson = json_encode($existingPoolStarts, JSON_UNESCAPED_UNICODE);
$adminExtraScripts = <<<HTML
<script>
(function () {
    var existingStarts = {$existingPoolStartsJson};

    function isValidIpv4(ip) {
        return /^(?:25[0-5]|2[0-4]\d|1?\d?\d)(?:\.(?:25[0-5]|2[0-4]\d|1?\d?\d)){3}$/.test(ip);
    }

    function isValidCidr(cidr) {
        var match = cidr.match(/^((?:25[0-5]|2[0-4]\d|1?\d?\d)(?:\.(?:25[0-5]|2[0-4]\d|1?\d?\d)){3})\/(\d{1,2})$/);
        if (!match) return false;
        var prefix = parseInt(match[2], 10);
        return prefix >= 8 && prefix <= 30 && isValidIpv4(match[1]);
    }

    function ipToLong(ip) {
        return ip.split('.').reduce(function(acc, octet) {
            return (acc << 8) + parseInt(octet, 10);
        }, 0) >>> 0;
    }

    function ipInCidr(ip, cidr) {
        var parts = cidr.split('/');
        var subnet = parts[0];
        var prefix = parseInt(parts[1], 10);
        var mask = prefix === 0 ? 0 : (~0 << (32 - prefix)) >>> 0;
        return (ipToLong(ip) & mask) === (ipToLong(subnet) & mask);
    }

    function generateZeroTierPool() {
        for (var attempt = 0; attempt < 40; attempt++) {
            var third = Math.floor(Math.random() * 254) + 1;
            var cidr = '10.147.' + third + '.0/24';
            var start = '10.147.' + third + '.1';
            var end = '10.147.' + third + '.254';

            if (existingStarts.indexOf(start) !== -1) {
                continue;
            }

            document.getElementById('cidr').value = cidr;
            document.getElementById('ip_start').value = start;
            document.getElementById('ip_end').value = end;
            document.getElementById('auto_add_route').checked = true;
            document.getElementById('enable_v4_assign').checked = true;
            return true;
        }

        alert('未能生成不冲突的网段，请手动填写或删除已有 IP 池后重试');
        return false;
    }

    document.getElementById('generate-ip-pool-btn').addEventListener('click', generateZeroTierPool);

    document.getElementById('ip-pool-form').addEventListener('submit', function(e) {
        var start = document.getElementById('ip_start').value.trim();
        var end = document.getElementById('ip_end').value.trim();
        var cidr = document.getElementById('cidr').value.trim();

        if (!isValidIpv4(start) || !isValidIpv4(end)) {
            e.preventDefault();
            alert('请输入合法的 IPv4 起始/结束地址');
            return;
        }

        if (ipToLong(start) > ipToLong(end)) {
            e.preventDefault();
            alert('起始 IP 不能大于结束 IP');
            return;
        }

        if (cidr === '') {
            var parts = start.split('.');
            cidr = parts[0] + '.' + parts[1] + '.' + parts[2] + '.0/24';
            document.getElementById('cidr').value = cidr;
        }

        if (!isValidCidr(cidr)) {
            e.preventDefault();
            alert('CIDR 格式无效，示例：10.147.18.0/24');
            return;
        }

        if (!ipInCidr(start, cidr) || !ipInCidr(end, cidr)) {
            e.preventDefault();
            alert('起始/结束 IP 必须位于 CIDR 网段内');
            return;
        }

        var lastOctetStart = parseInt(start.split('.')[3], 10);
        var lastOctetEnd = parseInt(end.split('.')[3], 10);
        if (lastOctetStart < 1 || lastOctetEnd > 254) {
            if (!confirm('ZeroTier 通常建议使用 .1–.254 作为分配范围（避开网络号与广播地址）。是否仍要继续？')) {
                e.preventDefault();
            }
        }
    });
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_end.php';
?>
