<?php
$adminTitle = '添加服务器';
$adminPageHeading = '添加服务器';
$panelIps = $panelIps ?? [];
$defaultServerName = $defaultServerName ?? ('新服务器-' . date('YmdHi'));
$exitNetworkOptions = $exitNetworkOptions ?? [];
$presetExitNetwork = (int) ($_GET['exit_network'] ?? 0);
$csrfTokenJs = json_encode($csrfToken, JSON_UNESCAPED_UNICODE);
$defaultNameJs = json_encode($defaultServerName, JSON_UNESCAPED_UNICODE);
$defaultStampJs = json_encode(date('YmdHi'));
$adminExtraScripts = <<<HTML
<script>
(function () {
    var csrfToken = {$csrfTokenJs};
    var form = document.getElementById('enrollForm');
    var generateBtn = document.getElementById('generateEnrollBtn');
    var waitBox = document.getElementById('enrollWait');
    var commandBox = document.getElementById('enrollCommand');
    var statusText = document.getElementById('enrollStatusText');
    var copyBtn = document.getElementById('copyEnrollBtn');
    var regenBtn = document.getElementById('regenEnrollBtn');
    var nameInput = document.getElementById('enrollName');
    var exitBox = document.getElementById('exitNetworks');
    var exitProgress = document.getElementById('enrollExits');
    var timer = null;
    var exitStateText = { waiting: '等待加入', pending: '配置中', active: '已就绪', error: '出错' };

    function purpose() {
        var el = form.querySelector('input[name="purpose"]:checked');
        return el ? el.value : 'controller';
    }
    function syncPurpose() {
        exitBox.hidden = purpose() !== 'exit';
        nameInput.placeholder = purpose() === 'exit' ? '出口服务器-' + {$defaultStampJs} : {$defaultNameJs};
    }
    form.querySelectorAll('input[name="purpose"]').forEach(function (el) { el.addEventListener('change', syncPurpose); });
    syncPurpose();

    function renderExits(list) {
        if (!list || !list.length) { exitProgress.hidden = true; return true; }
        exitProgress.hidden = false;
        var allReady = true;
        exitProgress.innerHTML = '';
        list.forEach(function (e) {
            if (e.state !== 'active') allReady = false;
            var li = document.createElement('li');
            li.textContent = e.name + '（' + e.network_id + '）：' + (exitStateText[e.state] || e.state) + (e.state === 'error' && e.message ? ' — ' + e.message : '');
            li.className = e.state === 'active' ? 'is-ok' : (e.state === 'error' ? 'is-bad' : '');
            exitProgress.appendChild(li);
        });
        return allReady;
    }
    var polls = 0;
    var enrollId = 0;

    function setStatus(text, kind) {
        statusText.textContent = text;
        statusText.className = 'admin-enroll-status' + (kind ? ' is-' + kind : '');
    }

    function stopPoll() {
        if (timer) {
            clearInterval(timer);
            timer = null;
        }
    }

    function copyCommand() {
        var text = commandBox.value;
        if (!text) return;
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(text).then(function () {
                copyBtn.textContent = '已复制';
                setTimeout(function () { copyBtn.textContent = '复制命令'; }, 1600);
            }).catch(fallbackCopy);
        } else {
            fallbackCopy();
        }
    }

    function fallbackCopy() {
        commandBox.focus();
        commandBox.select();
        try { document.execCommand('copy'); } catch (e) {}
        copyBtn.textContent = '已复制';
        setTimeout(function () { copyBtn.textContent = '复制命令'; }, 1600);
    }

    function pollStatus() {
        if (!enrollId) return;
        polls += 1;
        if (polls > 100) {
            stopPoll();
            setStatus('超过约 3 分钟仍未回填。请确认命令已在新机器以 root 跑完，且云安全组已放行 TCP 9993。', 'warn');
            return;
        }
        fetch('/admin/add-server/enroll-status?id=' + encodeURIComponent(enrollId), { credentials: 'same-origin' })
            .then(function (res) { return res.json(); })
            .then(function (data) {
                if (!data || !data.ok) return;
                if (data.status === 'used') {
                    var ip = data.server && data.server.ip ? data.server.ip : '';
                    // 出口服务器：控制器接入后还要等各网络的出口生效
                    if (!renderExits(data.exits) && polls < 100) {
                        setStatus('控制器已接入 ' + (data.name || '') + (ip ? ' / ' + ip : '') + '，正在加入网络并设为出口…', '');
                        return;
                    }
                    stopPoll();
                    setStatus('已接入 ' + (data.name || '') + (ip ? ' / ' + ip : '') + (data.exits && data.exits.length ? '，出口已处理' : '') + '，正在跳转列表…', 'ok');
                    setTimeout(function () { window.location.href = '/admin/servers'; }, 1500);
                } else if (data.status === 'expired') {
                    stopPoll();
                    setStatus('接入密钥已过期，请重新生成命令。', 'warn');
                } else {
                    setStatus('等待新机器执行命令并回填…（' + polls + '）', '');
                }
            })
            .catch(function () {});
    }

    function startWait(payload) {
        enrollId = payload.enroll_id;
        polls = 0;
        waitBox.hidden = false;
        exitProgress.hidden = true;
        commandBox.value = payload.command;
        setStatus('命令已生成，正在等待接入…', '');
        copyCommand();
        stopPoll();
        timer = setInterval(pollStatus, 3000);
    }

    form.addEventListener('submit', function (e) {
        e.preventDefault();
        generateBtn.disabled = true;
        generateBtn.textContent = '生成中…';
        var body = new URLSearchParams();
        body.set('csrf_token', csrfToken);
        body.set('name', nameInput.value.trim());
        body.set('purpose', purpose());
        if (purpose() === 'exit') {
            var picked = form.querySelectorAll('input[name="exit_network_ids[]"]:checked');
            if (!picked.length) {
                setStatus('出口服务器请至少勾选一个网络', 'warn');
                waitBox.hidden = false;
                generateBtn.disabled = false;
                generateBtn.innerHTML = '<i class="bi bi-terminal"></i> 生成一键命令';
                return;
            }
            picked.forEach(function (el) { body.append('exit_network_ids[]', el.value); });
        }
        fetch('/admin/add-server/enroll', {
            method: 'POST',
            credentials: 'same-origin',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded; charset=UTF-8' },
            body: body.toString()
        }).then(function (res) { return res.json().then(function (data) { return { res: res, data: data }; }); })
          .then(function (result) {
              if (!result.data || !result.data.ok) {
                  setStatus((result.data && result.data.error) || '生成失败', 'warn');
                  waitBox.hidden = false;
                  return;
              }
              startWait(result.data);
          })
          .catch(function () {
              setStatus('生成失败，请稍后重试', 'warn');
              waitBox.hidden = false;
          })
          .finally(function () {
              generateBtn.disabled = false;
              generateBtn.innerHTML = '<i class="bi bi-terminal"></i> 生成一键命令';
          });
    });

    copyBtn.addEventListener('click', copyCommand);
    regenBtn.addEventListener('click', function () {
        stopPoll();
        form.requestSubmit();
    });
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>

<div class="admin-page-top">
    <nav class="admin-breadcrumb" aria-label="面包屑">
        <a href="/admin/servers">服务器管理</a>
        <span class="admin-breadcrumb-sep">/</span>
        <span class="admin-breadcrumb-current">添加服务器</span>
    </nav>
    <a href="/admin/servers" class="btn btn-outline btn-sm"><i class="bi bi-arrow-left"></i> 返回列表</a>
</div>

<div class="admin-server-split">
    <div>
        <div class="admin-card">
            <h3 class="admin-card-title"><i class="bi bi-lightning-charge"></i> 一键接入</h3>
            <p class="help-text admin-server-form-lead">只需名称，复制一行命令到新机器（root）运行。脚本会安装 ZeroTier、只放行本面板 IP，并把长期 API 令牌写入本系统。选「控制器 + 出口服务器」时，还会加入勾选的网络和它们的 Moon，并设为这些网络的出口。</p>

            <form id="enrollForm" class="admin-server-form">
                <div class="form-group">
                    <label>用途</label>
                    <label class="admin-radio" style="display:block;font-weight:normal"><input type="radio" name="purpose" value="controller"<?php echo $presetExitNetwork ? '' : ' checked'; ?>> 只做 ZeroTier 控制器</label>
                    <label class="admin-radio" style="display:block;font-weight:normal"><input type="radio" name="purpose" value="exit"<?php echo $presetExitNetwork ? ' checked' : ''; ?>> 控制器 + 出口服务器（帮选了它的设备转发上网）</label>
                </div>
                <div class="form-group" id="exitNetworks" hidden>
                    <label>给哪些网络做出口</label>
                    <?php if (!$exitNetworkOptions): ?>
                        <p class="help-text">还没有网络。</p>
                    <?php endif; ?>
                    <div style="display:flex;flex-direction:column;gap:6px;max-height:240px;overflow:auto">
                    <?php foreach ($exitNetworkOptions as $n): ?>
                        <label style="font-weight:normal"><input type="checkbox" name="exit_network_ids[]" value="<?php echo (int) $n['id']; ?>"<?php echo (int) $n['id'] === $presetExitNetwork ? ' checked' : ''; ?>>
                            <?php echo htmlspecialchars($n['name']); ?> <span class="help-text"><?php echo htmlspecialchars($n['network_id']); ?> · <?php echo htmlspecialchars($n['server_name'] ?? '—'); ?> · <?php echo htmlspecialchars($n['username'] ?? '—'); ?></span></label>
                    <?php endforeach; ?>
                    </div>
                    <p class="help-text">新服务器会以成员身份加入这些网络（由各网络的控制器自动授权），并加入网络的 Moon。出口服务器需要 iptables，云安全组还要放行 UDP 9993。</p>
                </div>
                <div class="form-group">
                    <label for="enrollName">服务器名称 <span class="admin-optional">可空</span></label>
                    <input type="text" class="form-control" id="enrollName" name="name" maxlength="80" placeholder="<?php echo htmlspecialchars($defaultServerName); ?>" autocomplete="off">
                    <p class="help-text">不填则使用 <?php echo htmlspecialchars($defaultServerName); ?></p>
                </div>
                <div class="admin-form-footer">
                    <button type="submit" class="btn btn-primary" id="generateEnrollBtn"><i class="bi bi-terminal"></i> 生成一键命令</button>
                </div>
            </form>

            <div id="enrollWait" class="admin-enroll-wait" hidden>
                <label for="enrollCommand">在新机器执行</label>
                <textarea id="enrollCommand" class="form-control admin-enroll-command" rows="3" readonly spellcheck="false"></textarea>
                <div class="admin-enroll-actions">
                    <button type="button" class="btn btn-primary btn-sm" id="copyEnrollBtn">复制命令</button>
                    <button type="button" class="btn btn-outline btn-sm" id="regenEnrollBtn">重新生成</button>
                </div>
                <p id="enrollStatusText" class="admin-enroll-status">等待新机器执行命令并回填…</p>
                <ul id="enrollExits" class="admin-enroll-exits" hidden style="margin:8px 0 0 18px"></ul>
            </div>
        </div>

        <details class="admin-card admin-enroll-manual">
            <summary>已有控制器，手动填写</summary>
            <p class="help-text admin-server-form-lead">仅当令牌已在手里时使用。日常添加请走上方一键接入。</p>
            <form action="/admin/add-server/post" method="POST" class="admin-server-form">
                <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken); ?>">
                <div class="admin-form-layout">
                    <div class="form-group admin-form-layout-full">
                        <label for="name">服务器名称</label>
                        <input type="text" class="form-control" id="name" name="name" required maxlength="80" placeholder="例如：网络锁服务器" autocomplete="off">
                    </div>
                    <div class="form-group">
                        <label for="ip">服务器 IP</label>
                        <input type="text" class="form-control" id="ip" name="ip" required placeholder="127.0.0.1 或公网 IP" autocomplete="off">
                    </div>
                    <div class="form-group">
                        <label for="port">端口</label>
                        <input type="number" class="form-control" id="port" name="port" value="9993" required min="1" max="65535">
                    </div>
                    <div class="form-group admin-form-layout-full">
                        <label for="api_token">API 令牌</label>
                        <input type="text" class="form-control" id="api_token" name="api_token" required placeholder="authtoken.secret 中的字符串" autocomplete="off" spellcheck="false">
                    </div>
                    <div class="form-group admin-form-layout-full">
                        <label for="remark">备注 <span class="admin-optional">选填</span></label>
                        <textarea class="form-control" id="remark" name="remark" rows="3" placeholder="用途、机房或负责人"></textarea>
                    </div>
                </div>
                <div class="admin-form-footer">
                    <button type="submit" class="btn btn-primary"><i class="bi bi-plus-lg"></i> 添加服务器</button>
                </div>
            </form>
        </details>
    </div>

    <aside class="admin-card admin-server-help">
        <h3 class="admin-card-title"><i class="bi bi-info-circle"></i> 接入说明</h3>

        <section class="admin-server-help-block">
            <h4>将放行的面板 IP</h4>
            <?php if ($panelIps): ?>
                <pre class="admin-code"><?php echo htmlspecialchars(implode("\n", $panelIps)); ?></pre>
            <?php else: ?>
                <p class="help-text">尚未解析出面板 IP。请先到 <a href="/admin/settings">系统设置</a> 填写面板公网 IP。</p>
            <?php endif; ?>
            <p class="help-text">控制器 <code>allowManagementFrom</code> 只包含这些地址，不会开放 <code>0.0.0.0/0</code>。</p>
        </section>

        <section class="admin-server-help-block">
            <h4>两把密钥</h4>
            <p>命令里的接入密钥只用于这次回填，2 小时有效，用过即废。</p>
            <p>本系统后期管网用的是脚本写入的 <code>authtoken.secret</code>，和手填添加后一样。</p>
        </section>

        <div class="alert alert-warning">
            <strong>云安全组</strong>
            <p class="mb-0">脚本改不了云控制台。请在阿里云 / 腾讯云安全组放行 <strong>TCP 9993</strong>，否则能入库但探活为离线；出口服务器还要放行 <strong>UDP 9993</strong>，否则成员绕中转、速度慢。</p>
        </div>
    </aside>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
