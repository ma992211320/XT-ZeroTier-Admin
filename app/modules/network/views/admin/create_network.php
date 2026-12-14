<?php
$adminTitle = '创建并开通网络';
$adminPageHeading = '创建并开通网络';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-card" style="max-width:720px;">
    <h2>创建并开通网络</h2>
    <p class="help-text">一次完成：名称查重、默认 IP 池、本地路由、IPv4 自动分配，并写入网络列表。</p>

    <form action="/admin/create-network/post" method="POST" id="create-network-form">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">

        <div class="form-group">
            <label for="server_id">服务器</label>
            <select class="form-control" id="server_id" name="server_id" required>
                <option value="">请选择服务器</option>
                <?php foreach ($servers as $i => $server): ?>
                    <option value="<?php echo (int) $server['id']; ?>" <?php echo $i === 0 ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($server['name'] . ' (' . $server['ip'] . ':' . $server['port'] . ')'); ?>
                    </option>
                <?php endforeach; ?>
            </select>
        </div>

        <div class="form-group">
            <label for="name">网络名称</label>
            <input type="text" class="form-control" id="name" name="name" required minlength="2" maxlength="50">
            <p class="help-text" id="name-check-msg">输入后自动检测是否可用</p>
        </div>

        <div class="form-group">
            <label>IP 池</label>
            <input type="text" class="form-control font-mono" id="cidr" name="cidr" required placeholder="10.147.18.0/24">
            <div style="display:flex;gap:8px;margin-top:8px;flex-wrap:wrap;">
                <input type="text" class="form-control font-mono" id="ip_start" name="ip_start" required placeholder="起始 IP">
                <input type="text" class="form-control font-mono" id="ip_end" name="ip_end" required placeholder="结束 IP">
                <button type="button" class="btn btn-outline" id="refresh-pool">换一个可用段</button>
            </div>
            <p class="help-text" id="pool-preview-status" aria-live="polite"></p>
        </div>

        <div class="form-group">
            <label for="owner_user_id">归属用户</label>
            <select class="form-control" id="owner_user_id" name="owner_user_id">
                <?php foreach ($users as $u): ?>
                    <option value="<?php echo (int) $u['id']; ?>" <?php echo (int) $u['id'] === (int) ($_SESSION['user']['id'] ?? 0) ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($u['username'] . ' (' . $u['role'] . ')'); ?>
                    </option>
                <?php endforeach; ?>
            </select>
            <p class="help-text">默认归当前管理员，可作为官方节点挂靠网络。</p>
        </div>

        <div class="form-group">
            <label for="duration_days">有效期（天，可留空表示不限期）</label>
            <input type="number" class="form-control" id="duration_days" name="duration_days" min="0" placeholder="例如 30">
        </div>

        <div class="form-actions">
            <button type="submit" class="btn btn-primary">创建并开通</button>
            <a href="/admin/networks" class="btn btn-outline">返回列表</a>
        </div>
    </form>
</div>

<?php
$csrfJs = json_encode($csrfToken);
$adminExtraScripts = <<<HTML
<script>
(function () {
    var csrf = {$csrfJs};
    var nameInput = document.getElementById('name');
    var msg = document.getElementById('name-check-msg');
    var timer;
    function checkName() {
        var name = nameInput.value.trim();
        if (name.length < 2) { msg.textContent = '输入后自动检测是否可用'; return; }
        var body = new URLSearchParams();
        body.set('csrf_token', csrf);
        body.set('server_id', document.getElementById('server_id').value);
        body.set('name', name);
        fetch('/admin/create-network/check-name', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: body })
            .then(function (r) { return r.json(); })
            .then(function (data) {
                msg.textContent = data.message || '';
                msg.style.color = data.available ? '#16a34a' : '#dc2626';
            });
    }
    nameInput.addEventListener('input', function () {
        clearTimeout(timer);
        timer = setTimeout(checkName, 400);
    });
    var poolSeq = 0;
    var server = document.getElementById('server_id');
    var poolStatus = document.getElementById('pool-preview-status');
    var poolInputs = ['cidr', 'ip_start', 'ip_end'].map(function (id) { return document.getElementById(id); });
    function loadPool() {
        var seq = ++poolSeq;
        if (!server.value) { poolStatus.textContent = ''; return; }
        var values = poolInputs.map(function (input) { return input.value; });
        poolStatus.textContent = '正在查询可用 IP 池…';
        var body = new URLSearchParams();
        body.set('csrf_token', csrf);
        body.set('server_id', server.value);
        fetch('/admin/create-network/preview-pool', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: body })
            .then(function (r) {
                if (!r.ok) throw new Error('请求失败');
                return r.json();
            })
            .then(function (data) {
                if (seq !== poolSeq) return;
                if (!data.success) throw new Error('查询失败');
                poolStatus.textContent = '';
                if (poolInputs.some(function (input, i) { return input.value !== values[i]; })) return;
                poolInputs[0].value = data.pool.cidr;
                poolInputs[1].value = data.pool.ipRangeStart;
                poolInputs[2].value = data.pool.ipRangeEnd;
            }).catch(function () {
                if (seq === poolSeq) poolStatus.textContent = '暂时查不到可用 IP 池，可以重试或手动填写。';
            });
    }
    document.getElementById('refresh-pool').addEventListener('click', loadPool);
    server.addEventListener('change', function () {
        loadPool();
        checkName();
    });
    loadPool();
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_end.php';
?>
