<?php
$adminTitle = '编辑服务器';
$panelIps = $panelIps ?? [];
$panelIpExample = $panelIpExample ?? '面板公网IP';
$serverNetworks = $serverNetworks ?? [];
$adminPageHeading = $server['name'] ?? '编辑服务器';
$adminExtraScripts = '<script>
(function () {
    var tok = document.getElementById("api_token");
    var btn = document.getElementById("toggleToken");
    if (tok && btn) {
        btn.addEventListener("click", function () {
            var hidden = tok.classList.toggle("pa-masked");
            btn.textContent = hidden ? "显示" : "隐藏";
        });
    }
    document.querySelectorAll(".js-copy-pre").forEach(function (b) {
        b.addEventListener("click", function () {
            var pre = document.getElementById(b.getAttribute("data-target"));
            if (!pre || !navigator.clipboard) return;
            navigator.clipboard.writeText(pre.textContent).then(function () {
                b.textContent = "已复制";
                setTimeout(function () { b.textContent = "复制"; }, 1500);
            });
        });
    });
    var check = document.getElementById("checkStatus");
    if (check) {
        check.addEventListener("click", function () {
            var badge = document.getElementById("serverStatusBadge");
            check.disabled = true;
            check.textContent = "检查中…";
            fetch("/admin/check-server-status/" + check.getAttribute("data-server-id"), { headers: { "Accept": "application/json" } })
                .then(function (r) { return r.json(); })
                .then(function (res) {
                    if (res.status !== "success") { alert("检查失败：" + (res.message || "")); return; }
                    var on = res.server_status === "active";
                    badge.className = "pa-badge " + (on ? "ok" : "bad");
                    badge.innerHTML = "<span class=\"pa-dot" + (on ? "" : " bad") + "\"></span>" + (on ? "运行中" : "离线");
                    var sel = document.getElementById("status");
                    if (sel) sel.value = on ? "active" : "inactive";
                    if (!on && res.error_message) alert("控制器连不上：" + res.error_message);
                })
                .catch(function () { alert("检查失败，请稍后再试"); })
                .then(function () { check.disabled = false; check.textContent = "检查状态"; });
        });
    }
})();
</script>';
$serverMetric = $serverMetric ?? null;
$metricInit = $serverMetric ? [(int) $server['id'] => $serverMetric] : [];
$adminExtraScripts .= '<script src="/design-system/server-metrics.js?v=20261028b"></script>'
    . '<script>ServerMetricsView.start(' . json_encode((object) $metricInit, JSON_UNESCAPED_UNICODE | JSON_HEX_TAG | JSON_HEX_AMP) . ');</script>'
    . '<script>
(function () {
    var btn = document.getElementById("agentCmdBtn");
    if (!btn) return;
    btn.addEventListener("click", function () {
        if (btn.getAttribute("data-installed") === "1"
            && !confirm("重新生成后旧密钥立即失效，这台服务器上的监控会停止上报，直到你执行新命令。继续吗？")) return;
        btn.disabled = true;
        var body = new URLSearchParams();
        body.set("csrf_token", ' . json_encode($csrfToken) . ');
        fetch("/admin/server-agent-command/' . (int) $server['id'] . '", { method: "POST", credentials: "same-origin", body: body })
            .then(function (r) { return r.json(); })
            .then(function (res) {
                if (!res.ok) { alert(res.error || "生成失败"); return; }
                document.getElementById("agentCmd").textContent = res.command;
                document.getElementById("agentCmdBox").hidden = false;
                btn.setAttribute("data-installed", "1");
                btn.textContent = "重新生成命令";
            })
            .catch(function () { alert("生成失败，请稍后再试"); })
            .then(function () { btn.disabled = false; });
    });
})();
</script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$on = ($server['status'] ?? '') === 'active';
// 旧版一键添加的出口服务器只是成员、没有令牌；新版出口服务器本身也是控制器，照常显示令牌
$isExit = ($server['role'] ?? 'controller') === 'exit' && trim((string) $server['api_token']) === '';
$exitRoles = $exitRoles ?? [];
$exitStates = ['active' => ['转发中', 'ok'], 'pending' => ['配置中', 'warn'], 'error' => ['出错', 'bad']];
$renderExitRoles = function () use ($exitRoles, $exitStates, $h) {
?>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label>做出口的网络</label><span>出口状态由监控代理每分钟回报；Moon 由代理自动加入</span></div>
                    <div class="pa-set-val" style="padding-top:8px">
                        <?php if (!$exitRoles): ?><span class="pa-muted">还没有设为任何网络的出口</span><?php endif; ?>
                        <?php foreach ($exitRoles as $r): $st = $exitStates[$r['state']] ?? $exitStates['pending']; ?>
                        <div style="margin-bottom:6px">
                            <a href="/admin/network-detail/<?php echo (int) $r['network_db_id']; ?>"><?php echo $h($r['name']); ?></a>
                            <span class="pa-mono pa-muted"><?php echo $h($r['network_id']); ?> · <?php echo $h($r['zt_ip']); ?></span>
                            <span class="pa-badge <?php echo $st[1]; ?>"><?php echo $st[0]; ?></span>
                            <span class="pa-muted">Moon <span class="pa-mono"><?php echo $h($r['moon_id'] ?: '未设置'); ?></span></span>
                            <?php if ($r['state'] === 'error' && $r['message'] !== ''): ?><div class="pa-muted" style="color:var(--admin-danger,#c42b1c)"><?php echo $h($r['message']); ?></div><?php endif; ?>
                        </div>
                        <?php endforeach; ?>
                    </div>
                </div>
<?php
};
$allowJson = json_encode(
    array_map(function ($ip) { return strpos($ip, ':') !== false ? $ip . '/128' : $ip . '/32'; }, !empty($panelIps) ? $panelIps : [$panelIpExample]),
    JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES
);
?>
<style>
.pa-masked { -webkit-text-security: disc; text-security: disc; }
</style>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <div class="pa-title-row">
                <h1>编辑服务器</h1>
                <span id="serverStatusBadge" class="pa-badge <?php echo $on ? 'ok' : 'bad'; ?>"><span class="pa-dot<?php echo $on ? '' : ' bad'; ?>"></span><?php echo $on ? '运行中' : '离线'; ?></span>
            </div>
            <p><?php echo $h($server['name']); ?> · <span class="pa-mono"><?php echo $h($server['ip'] . ':' . (int) $server['port']); ?></span><?php if (!empty($server['created_at'])): ?> · 添加于 <?php echo $h(substr((string) $server['created_at'], 0, 10)); ?><?php endif; ?></p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/servers" class="btn btn-outline"><i class="bi bi-arrow-left"></i>返回服务器列表</a>
        </div>
    </div>

    <div class="pa-row">
        <section class="pa-main pa-card pa-card-body">
            <form action="/admin/edit-server/post" method="POST">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="server_id" value="<?php echo (int) $server['id']; ?>">

                <h2 class="admin-card-title">基本信息</h2>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="name">服务器名称<span class="req">*</span></label><span>后台和商城里显示的名字，方便区分多台控制器</span></div>
                    <div class="pa-set-val"><input type="text" class="form-control" id="name" name="name" value="<?php echo $h($server['name']); ?>" required></div>
                </div>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="status">服务器状态</label><span><?php echo $isExit ? '手动标记；也可以点右侧「检查状态」，按监控代理最近有没有上报自动更新' : '手动标记；也可以点右侧「检查状态」，按控制器实际能不能连上自动更新'; ?></span></div>
                    <div class="pa-set-val">
                        <select class="form-select" id="status" name="status">
                            <option value="active" <?php echo $on ? 'selected' : ''; ?>>在线</option>
                            <option value="inactive" <?php echo ($server['status'] ?? '') === 'inactive' ? 'selected' : ''; ?>>离线</option>
                        </select>
                    </div>
                </div>

                <?php if ($isExit): ?>
                <h2 class="admin-card-title" style="margin-top:20px">出口服务器</h2>
                <div class="pa-note" style="margin-bottom:12px"><i class="bi bi-info-circle"></i><span>这台是在网络详情里一键添加的出口服务器：它只是网络里的一个成员，帮选了它的设备转发上网，不是 ZeroTier 控制器，所以<b>没有也不需要 API 令牌</b>。出口规则和流量统计由服务器上的监控代理（zt-panel-agent）完成。</span></div>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="ip">公网 IP<span class="req">*</span></label><span>安装时自动探测的公网 IP，换了 IP 可以在这里改</span></div>
                    <div class="pa-set-val"><input type="text" class="form-control pa-mono" id="ip" name="ip" value="<?php echo $h($server['ip']); ?>" required></div>
                </div>
                <input type="hidden" name="port" value="<?php echo (int) $server['port']; ?>">
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label>ZeroTier 节点</label><span>这台服务器在网络里的成员地址</span></div>
                    <div class="pa-set-val pa-mono" style="padding-top:8px"><?php echo $h($server['zt_node'] ?: '—'); ?></div>
                </div>
                <?php $renderExitRoles(); ?>
                <?php else: ?>
                <h2 class="admin-card-title" style="margin-top:20px">控制器连接</h2>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="ip">服务器 IP<span class="req">*</span></label><span>控制器的公网 IP 或域名；面板和控制器在同一台机器上时填 localhost</span></div>
                    <div class="pa-set-val"><input type="text" class="form-control pa-mono" id="ip" name="ip" value="<?php echo $h($server['ip']); ?>" required></div>
                </div>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="port">端口<span class="req">*</span></label><span>ZeroTier API 端口，默认 9993</span></div>
                    <div class="pa-set-val"><input type="number" class="form-control pa-mono" id="port" name="port" value="<?php echo (int) $server['port']; ?>" min="1" max="65535" required style="max-width:180px"></div>
                </div>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="api_token">API 令牌</label><span>留空保留当前令牌。新地址或令牌通过验证后，会同步更新使用原配置的网络。</span></div>
                    <div class="pa-set-val">
                        <div class="pa-inline">
                            <input type="text" class="form-control pa-mono pa-masked" id="api_token" name="api_token" value="" autocomplete="new-password" spellcheck="false" placeholder="留空保留当前令牌">
                            <button type="button" class="btn btn-outline" id="toggleToken">显示</button>
                        </div>
                    </div>
                </div>

                <?php endif; ?>

                <?php if (!$isExit && $exitRoles): ?>
                <h2 class="admin-card-title" style="margin-top:20px">出口</h2>
                <?php $renderExitRoles(); ?>
                <?php endif; ?>

                <?php if ($exitRoles): ?>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="exit_dns_profile">出口 DNS</label><span>用于开启 DNS 防护的 XT 组网助手 CS1.3.16 及以上版本。只设置本出口的公网解析。</span></div>
                    <div class="pa-set-val">
                        <select class="form-control" id="exit_dns_profile" name="exit_dns_profile">
                            <option value="">公共加密 DNS（通过本出口）</option>
                            <?php if ($exitDNSProfile !== '' && !isset($exitDNSOptions[$exitDNSProfile])): ?>
                            <option selected disabled>当前地区 DNS 不可用，请重新选择</option>
                            <?php endif; ?>
                            <?php foreach ($exitDNSOptions as $key => $label): ?>
                            <option value="<?php echo $h($key); ?>" <?php echo $exitDNSProfile === $key ? 'selected' : ''; ?>><?php echo $h($label); ?></option>
                            <?php endforeach; ?>
                        </select>
                    </div>
                </div>
                <?php endif; ?>

                <h2 class="admin-card-title" style="margin-top:20px">监控</h2>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="bandwidth_mbps">公网带宽上限</label><span>云服务器买的带宽，单位 Mbps，比如 5。填了才能算出带宽还剩多少；不填只显示实时网速</span></div>
                    <div class="pa-set-val"><input type="number" class="form-control pa-mono" id="bandwidth_mbps" name="bandwidth_mbps" value="<?php echo !empty($server['bandwidth_mbps']) ? (int) $server['bandwidth_mbps'] : ''; ?>" min="1" placeholder="未填" style="max-width:180px"></div>
                </div>

                <h2 class="admin-card-title" style="margin-top:20px">其他</h2>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><label for="remark">备注</label><span>选填，比如机房、主机名、到期时间</span></div>
                    <div class="pa-set-val"><textarea class="form-control" id="remark" name="remark" rows="3"><?php echo $h($server['remark'] ?? ''); ?></textarea></div>
                </div>

                <div class="pa-form-foot">
                    <a href="/admin/servers" class="btn btn-outline">取消</a>
                    <button type="submit" class="btn btn-primary">保存更改</button>
                </div>
            </form>
        </section>

        <aside class="pa-side pa-stack">
            <section class="pa-card pa-clip">
                <div class="pa-card-head">
                    <h2>运行情况</h2>
                    <button type="button" class="btn btn-sm btn-outline" id="checkStatus" data-server-id="<?php echo (int) $server['id']; ?>">检查状态</button>
                </div>
                <div class="pa-card-body pa-kvs">
                    <div><span>地址</span><span class="pa-mono"><?php echo $h($server['ip'] . ':' . (int) $server['port']); ?></span></div>
                    <div><span>承载网络</span><span><?php echo count($serverNetworks); ?> 个</span></div>
                    <?php if (!empty($server['updated_at'])): ?><div><span>最近修改</span><span><?php echo $h(substr((string) $server['updated_at'], 0, 16)); ?></span></div><?php endif; ?>
                </div>
                <?php if ($serverNetworks): ?>
                <div class="pa-list" style="border-top:1px solid var(--admin-border)">
                    <?php foreach (array_slice($serverNetworks, 0, 6) as $n): ?>
                        <a class="pa-list-item" href="/admin/network-detail/<?php echo (int) $n['id']; ?>">
                            <span class="grow"><b><?php echo $h($n['name']); ?></b><span class="pa-mono pa-muted"><?php echo $h($n['network_id']); ?> · <?php echo $h($n['username'] ?? '—'); ?></span></span>
                            <i class="bi bi-chevron-right pa-muted"></i>
                        </a>
                    <?php endforeach; ?>
                </div>
                <?php endif; ?>
                <div class="pa-card-foot"><a href="/admin/servers/<?php echo (int) $server['id']; ?>/networks">管理这台服务器上的网络</a></div>
            </section>

            <section class="pa-card pa-clip" id="monitor">
                <div class="pa-card-head">
                    <h2>资源监控</h2>
                    <button type="button" class="btn btn-sm btn-outline" id="agentCmdBtn" data-installed="<?php echo $serverMetric ? '1' : '0'; ?>"><?php echo $serverMetric ? '重新生成命令' : '生成安装命令'; ?></button>
                </div>
                <div class="pa-card-body pa-stack" style="gap:12px">
                    <div class="srv-metrics js-metrics" data-server-id="<?php echo (int) $server['id']; ?>" style="padding-top:0;border-top:0"><div class="srv-m-empty">加载监控数据…</div></div>
                    <div id="agentCmdBox" hidden>
                        <p class="pa-muted" style="margin:0 0 6px;font-size:13px">用 root 在这台服务器上执行一次。装好后每分钟上报一次，服务器不用开新端口：</p>
                        <pre id="agentCmd" style="white-space:pre-wrap;word-break:break-all"></pre>
                        <button type="button" class="btn btn-sm btn-outline js-copy-pre" data-target="agentCmd" style="margin-top:6px">复制</button>
                    </div>
                </div>
            </section>

            <?php if (!$isExit): ?>
            <section>
                <details class="pa-guide">
                    <summary><i class="bi bi-key"></i>怎么拿到 API 令牌</summary>
                    <div class="pa-guide-body">
                        <ol>
                            <li>ZeroTier 控制器自动生成认证令牌，存在 <code>/var/lib/zerotier-one/authtoken.secret</code></li>
                            <li>在控制器上执行，输出的那串字符就是令牌（后面紧跟着命令提示符，复制时别带上）：
                                <pre>sudo cat /var/lib/zerotier-one/authtoken.secret</pre></li>
                        </ol>
                    </div>
                </details>
                <details class="pa-guide">
                    <summary><i class="bi bi-shield-lock"></i>开放远程访问（只放行本面板）</summary>
                    <div class="pa-guide-body">
                        <p style="margin:0 0 10px">9993 端口默认只监听 127.0.0.1。要让本面板远程管理，按下面改配置：</p>
                        <ol>
                            <li>新建或修改 <code>/var/lib/zerotier-one/local.conf</code>，只放行本面板 IP，不要写 <code>0.0.0.0/0</code>：
                                <pre id="localConf">{
  "settings": {
    "local": "0.0.0.0",
    "allowManagementFrom": <?php echo $h($allowJson); ?>

  }
}</pre>
                                <button type="button" class="btn btn-sm btn-outline js-copy-pre" data-target="localConf" style="margin-top:6px">复制</button></li>
                            <li>重启服务：<pre>sudo systemctl restart zerotier-one</pre></li>
                            <li>确认已监听所有地址，输出里应有 <code>0.0.0.0:9993</code> 或 <code>:::9993</code>：<pre>sudo netstat -tulnp | grep 9993</pre></li>
                            <li>从别的机器测试：<pre>curl -H "X-ZT1-Auth: 你的令牌" http://服务器公网IP:9993/status</pre></li>
                        </ol>
                        <div class="pa-note warn" style="margin-top:12px"><i class="bi bi-exclamation-triangle"></i><span>云服务器的安全组 / 防火墙必须放行 TCP 9993，否则连不上。API 令牌拥有控制器最高权限，只允许信任的 IP 访问。</span></div>
                    </div>
                </details>
            </section>
            <?php endif; ?>
        </aside>
    </div>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
