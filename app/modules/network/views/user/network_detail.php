<?php
$userTitle = '网络详情';
$userPageHeading = $network['name'] ?? '网络详情';
$activePage = 'networks';
$h = function ($v) { return htmlspecialchars((string) $v); };
$exits = $exits ?? [];
$exitChoices = $exitChoices ?? [];
$exitByMember = array_column($exits, null, 'member_id');
$exitTraffic = $exitTraffic ?? [];
// 本月（1 号起）成员经出口的流量，出口设备按成员统计
$fmtBytes = function ($n) {
    $n = (float) $n; $u = ['B', 'KB', 'MB', 'GB', 'TB']; $i = 0;
    while ($n >= 1024 && $i < 4) { $n /= 1024; $i++; }
    return ($i === 0 ? (string) (int) $n : rtrim(rtrim(number_format($n, $n >= 100 ? 0 : 2, '.', ''), '0'), '.')) . ' ' . $u[$i];
};
$choiceStates = ['pending' => '等待客户端生效', 'active' => '已生效', 'error' => '客户端出错', 'standby' => '备用线路（主线路断了自动切换）'];
$lc = $network['lifecycle_status'] ?? 'active';
$controllerOnline = $network['controller_status']['online'] ?? null;
$seatLimit = !empty($network['seat_limit']) ? (int) $network['seat_limit'] : null;
$authorizedCount = 0;
$onlineCount = 0;
$pendingCount = 0;
foreach ($members as $m) {
    if (!empty($m['authorized'])) { $authorizedCount++; } else { $pendingCount++; }
    if (!empty($m['online'])) { $onlineCount++; }
}
$pools = [];
foreach ((array) ($network['zt_status']['ipAssignmentPools'] ?? []) as $pool) {
    if (!empty($pool['ipRangeStart'])) {
        $pools[] = $pool['ipRangeStart'] . ' – ' . ($pool['ipRangeEnd'] ?? '');
    }
}
foreach ((array) ($network['zt_status']['routes'] ?? []) as $route) {
    if (!empty($route['target']) && empty($route['via'])) { $pools = [$route['target']]; break; }
}
$daysLeft = !empty($network['expiry_date']) ? (int) ceil((strtotime($network['expiry_date']) - time()) / 86400) : null;
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>
<style>
.nd-row[hidden] { display: none; }
.nd-name { border: 1px solid transparent; background: transparent; height: 34px; padding: 0 8px; margin-left: -8px; border-radius: 8px; font-size: 14px; color: var(--u-ink); width: 100%; min-width: 120px; }
.nd-name:hover { border-color: var(--u-field); }
.nd-name:focus { border-color: var(--u-accent); outline: none; background: #FFFFFF; }
.nd-locked .u-sw, .nd-locked .nd-del { pointer-events: none; opacity: .45; }
</style>

<nav class="u-crumb" aria-label="位置"><a href="/user/networks">我的网络</a>/　<?php echo $h($network['name']); ?></nav>

<header class="u-head">
    <div>
        <div class="u-title-row">
            <h1><?php echo $h($network['name']); ?></h1>
            <?php if ($lc === 'expired'): ?><span class="u-badge bad">已过期</span>
            <?php elseif ($lc === 'deleted'): ?><span class="u-badge bad">已注销</span>
            <?php elseif ($daysLeft !== null && $daysLeft <= 30): ?><span class="u-badge warn"><?php echo max(0, $daysLeft); ?> 天后到期</span>
            <?php else: ?><span class="u-badge ok">正常</span><?php endif; ?>
            <span class="u-badge"><span class="u-dot<?php echo $controllerOnline === true ? '' : ' off'; ?>"></span><?php
                echo $controllerOnline === null ? '控制器状态未知' : ($controllerOnline ? '控制器在线' : '控制器离线');
            ?></span>
        </div>
        <div style="display:flex;align-items:center;gap:8px;margin-top:6px">
            <span class="mono" style="font-size:14px"><?php echo $h($network['network_id']); ?></span>
            <button type="button" class="u-btn ghost sm" style="height:32px;padding:0 8px" data-copy-text="<?php echo $h($network['network_id']); ?>">复制 ID</button>
        </div>
    </div>
    <div class="u-head-acts">
        <a href="/user/network-detail/<?php echo (int) $network['id']; ?>" class="u-btn">刷新</a>
        <?php if (!empty($canRenew)): foreach ($renewProducts as $rp): ?>
        <form action="/user/platform-mall/renew/post" method="post" style="display:flex" onsubmit="return confirm('确认续费 ¥<?php echo number_format((float) $rp['price'], 2); ?> / <?php echo (int) $rp['duration_days']; ?> 天？');">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <input type="hidden" name="network_id" value="<?php echo (int) $network['id']; ?>">
            <input type="hidden" name="product_id" value="<?php echo (int) $rp['id']; ?>">
            <button type="submit" class="u-btn primary" style="flex:1 1 auto">续费 ¥<?php echo number_format((float) $rp['price'], 2); ?> / <?php echo (int) $rp['duration_days']; ?> 天</button>
        </form>
        <?php endforeach; endif; ?>
    </div>
</header>

<section class="u-card u-infostrip" aria-label="网络信息">
    <div><span>授权席位</span><b><span class="mono"><?php echo $authorizedCount; ?></span> <span class="muted" style="font-size:14px">/ <?php echo $seatLimit ?: '不限'; ?></span></b></div>
    <div><span>在线成员</span><b class="mono"><?php echo $onlineCount; ?></b></div>
    <div><span>到期时间</span><b class="mono"><?php echo $network['expiry_date'] ? $h(substr((string) $network['expiry_date'], 0, 10)) : '长期'; ?></b></div>
    <div><span>Moon ID</span><b class="<?php echo $network['moon_id'] ? 'mono' : 'muted'; ?>"><?php echo $network['moon_id'] ? $h($network['moon_id']) : '未设置'; ?></b></div>
    <?php if ($pools): ?><div><span>IP 池</span><b class="mono" style="font-size:15px"><?php echo $h($pools[0]); ?></b></div><?php endif; ?>
</section>

<section class="u-card clip nd-locked" id="memberCard">
    <div class="u-card-head" style="justify-content:flex-start">
        <h2>成员 <span class="mono muted" style="font-weight:400"><?php echo count($members); ?></span></h2>
        <div class="u-chips" role="group" aria-label="筛选成员">
            <button type="button" class="u-chip is-on" data-filter="all">全部</button>
            <button type="button" class="u-chip" data-filter="online">在线 <?php echo $onlineCount; ?></button>
            <?php if ($pendingCount): ?><button type="button" class="u-chip" data-filter="pending">待授权 <?php echo $pendingCount; ?></button><?php endif; ?>
        </div>
        <label for="memberSearch" class="sr-only">搜索成员</label>
        <input id="memberSearch" class="u-input" style="flex:1 1 220px;height:40px" placeholder="搜索名称、成员 ID 或 IP">
        <button type="button" class="u-btn sm" id="lockBtn" aria-pressed="false">解锁编辑</button>
    </div>
    <p class="muted" style="margin:0;padding:10px 20px;font-size:12px;background:var(--u-subtle);border-bottom:1px solid var(--u-line-soft)">为防误触，授权、桥接和移除默认锁定。点「解锁编辑」后可以操作，操作一次后自动重新锁定。名称改完一秒后自动保存。</p>

    <?php if (!empty($apiError)): ?>
        <div style="padding:16px 20px"><div class="u-alert bad"><i class="bi bi-exclamation-triangle"></i><span>控制器连不上：<?php echo $h($apiError); ?></span></div></div>
    <?php elseif (!$members): ?>
        <div class="u-empty"><i class="bi bi-people"></i><b>还没有成员</b><span>设备加入这个网络后会出现在这里。</span></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table" id="memberTable">
            <thead><tr><th>名称</th><th>成员 ID</th><th>授权</th><th>授权到期</th><th>桥接</th><th>IP</th><th>状态</th><th>出口</th><th><span class="sr-only">操作</span></th></tr></thead>
            <tbody>
            <?php foreach ($members as $member):
                $mid = (string) $member['nodeId'];
                $authed = !empty($member['authorized']);
                $bridge = !empty($member['activeBridge']);
                $ips = implode(', ', $member['ipAssignments'] ?? []);
                $exp = $member['expiry_at'] ?? null;
                $expSoon = $exp && strtotime($exp) - time() < 7 * 86400;
            ?>
                <tr class="nd-row<?php echo $authed ? '' : ' is-warn'; ?>" data-online="<?php echo !empty($member['online']) ? '1' : '0'; ?>" data-pending="<?php echo $authed ? '0' : '1'; ?>" data-search="<?php echo $h(strtolower(($member['name'] ?? '') . ' ' . $mid . ' ' . $ips)); ?>">
                    <td>
                        <form class="member-name-form" action="/user/update-member-name" method="post">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="network_id" value="<?php echo (int) $network['id']; ?>">
                            <input type="hidden" name="member_id" value="<?php echo $h($mid); ?>">
                            <label class="sr-only" for="mn-<?php echo $h($mid); ?>">成员 <?php echo $h($mid); ?> 的名称</label>
                            <input type="text" id="mn-<?php echo $h($mid); ?>" name="member_name" value="<?php echo $h($member['name'] ?? ''); ?>" class="nd-name member-name-input" placeholder="<?php echo $authed ? '未命名' : '未命名设备'; ?>">
                        </form>
                    </td>
                    <td class="mono"><?php echo $h($mid); ?></td>
                    <td><button type="button" class="u-sw js-auth<?php echo $authed ? ' is-on' : ''; ?>" role="switch" aria-checked="<?php echo $authed ? 'true' : 'false'; ?>" aria-label="授权 <?php echo $h($mid); ?>" data-member-id="<?php echo $h($mid); ?>"></button></td>
                    <td class="js-exp <?php echo $exp ? 'mono' : 'muted'; ?><?php echo $expSoon ? ' u-warn-text' : ''; ?>"><?php echo $authed ? ($exp ? $h(substr((string) $exp, 0, 10)) : '永久') : '—'; ?></td>
                    <td><button type="button" class="u-sw js-bridge<?php echo $bridge ? ' is-on' : ''; ?>" role="switch" aria-checked="<?php echo $bridge ? 'true' : 'false'; ?>" aria-label="桥接 <?php echo $h($mid); ?>" data-member-id="<?php echo $h($mid); ?>"></button></td>
                    <td class="<?php echo $ips !== '' ? 'mono' : 'muted'; ?>" style="font-size:13px"><?php echo $ips !== '' ? $h($ips) : '—'; ?></td>
                    <td><?php if (!$authed): ?><span class="u-badge warn">待授权</span><?php elseif (!empty($member['online'])): ?><span class="u-badge ok"><span class="u-dot"></span>在线</span><?php else: ?><span class="u-badge"><span class="u-dot off"></span>离线</span><?php endif; ?></td>
                    <td>
                        <?php
                            $myExit = $exitByMember[strtolower($mid)] ?? null;
                            $myChoice = $exitChoices[strtolower($mid)] ?? null;
                        ?>
                        <?php if ($myExit): ?>
                            <span class="u-badge <?php echo $myExit['state'] === 'active' ? 'ok' : ($myExit['state'] === 'error' ? 'bad' : 'warn'); ?>">出口</span>
                        <?php elseif ($exits): ?>
                            <label class="sr-only" for="ex-<?php echo $h($mid); ?>">成员 <?php echo $h($mid); ?> 的出口</label>
                            <select id="ex-<?php echo $h($mid); ?>" class="u-select js-exit" style="width:auto;height:32px;font-size:13px" data-member-id="<?php echo $h($mid); ?>">
                                <option value="0">不走出口</option>
                                <?php foreach ($exits as $e): ?>
                                <option value="<?php echo (int) $e['id']; ?>"<?php echo $myChoice && (int) $myChoice['exit_id'] === (int) $e['id'] ? ' selected' : ''; ?>><?php echo $h($e['label'] !== '' ? $e['label'] : $e['member_id']); ?></option>
                                <?php endforeach; ?>
                            </select>
                            <?php if ($myChoice): ?><span class="muted" style="display:block;font-size:12px"><?php echo $h($choiceStates[$myChoice['state']] ?? ''); ?></span><?php endif; ?>
                            <?php if (!empty($exitTraffic[strtolower($mid)])): ?><span class="muted" style="display:block;font-size:12px" title="本月 1 日起经出口的流量">本月 ↑<?php echo $fmtBytes($exitTraffic[strtolower($mid)]['up']); ?> ↓<?php echo $fmtBytes($exitTraffic[strtolower($mid)]['down']); ?></span><?php endif; ?>
                        <?php else: ?>
                            <span class="muted">—</span>
                        <?php endif; ?>
                    </td>
                    <td class="acts">
                        <form class="member-delete-form" action="/user/remove-node" method="post" onsubmit="return confirmDeleteMember(this);">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="network_id" value="<?php echo (int) $network['id']; ?>">
                            <input type="hidden" name="member_id" value="<?php echo $h($mid); ?>">
                            <input type="hidden" name="from" value="network-detail">
                            <button type="submit" class="u-btn sm ghost danger nd-del">移除</button>
                        </form>
                    </td>
                </tr>
            <?php endforeach; ?>
            <tr id="authRow" class="is-warn" hidden>
                <td colspan="9" style="padding:0 16px 16px;white-space:normal">
                    <div style="display:flex;flex-wrap:wrap;align-items:center;gap:10px;padding:14px 16px;border-radius:12px;background:#FFFFFF;border:1px solid var(--u-warn-line)">
                        <span style="font-size:14px;font-weight:500">授权多久？</span>
                        <div class="u-chips" role="radiogroup" aria-label="授权时长">
                            <button type="button" class="u-chip is-on" data-days="30" aria-pressed="true">30 天</button>
                            <button type="button" class="u-chip" data-days="90" aria-pressed="false">90 天</button>
                            <button type="button" class="u-chip" data-days="365" aria-pressed="false">365 天</button>
                            <button type="button" class="u-chip" data-days="0" aria-pressed="false">永久</button>
                        </div>
                        <span class="muted" style="font-size:12px;flex:1 1 160px"><?php echo $seatLimit ? '占用 1 个席位，授权后剩 ' . max(0, $seatLimit - $authorizedCount - 1) . ' 个' : '这个网络不限席位'; ?></span>
                        <button type="button" class="u-btn sm ghost" id="authCancel">取消</button>
                        <button type="button" class="u-btn sm primary" id="authConfirm">确认授权</button>
                    </div>
                </td>
            </tr>
            </tbody>
        </table>
    </div>
    <div class="u-card-foot"><span id="memberCount">共 <?php echo count($members); ?> 个成员</span><a href="/user/networks">返回网络列表</a></div>
    <?php endif; ?>
</section>

<div id="authTip" class="u-tip" role="tooltip"></div>

<?php
$csrfJs = json_encode($csrfToken);
$networkIdJs = (int) $network['id'];
ob_start();
?>
<script>
(function () {
    var csrf = <?php echo $csrfJs; ?>;
    var networkId = <?php echo $networkIdJs; ?>;
    var card = document.getElementById('memberCard');
    var lockBtn = document.getElementById('lockBtn');
    var table = document.getElementById('memberTable');
    if (!card || !table) return;

    function setLocked(locked) {
        card.classList.toggle('nd-locked', locked);
        lockBtn.textContent = locked ? '解锁编辑' : '锁定';
        lockBtn.setAttribute('aria-pressed', locked ? 'false' : 'true');
        lockBtn.classList.toggle('primary', !locked);
    }
    lockBtn.addEventListener('click', function () { setLocked(!card.classList.contains('nd-locked')); });
    window.confirmDeleteMember = function (form) {
        if (card.classList.contains('nd-locked')) return false;
        return confirm('确定从本网络删除该成员？');
    };

    // 名称：停止输入 1 秒后自动保存
    // 名称只在回车时提交（表单原生行为）；输入法选字的回车不算
    table.querySelectorAll('.member-name-input').forEach(function (input) {
        input.addEventListener('keydown', function (e) {
            if (e.key === 'Enter' && (e.isComposing || e.keyCode === 229)) e.preventDefault();
        });
    });

    // 出口：选择后立即保存，由本机 XT组网助手生效
    table.querySelectorAll('.js-exit').forEach(function (sel) {
        var last = sel.value;
        sel.addEventListener('change', function () {
            sel.disabled = true;
            var body = new URLSearchParams({ csrf_token: csrf, network_id: networkId, member_id: sel.dataset.memberId, exit_id: sel.value });
            fetch('/user/network-exit/choose', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: body.toString() })
                .then(function (r) { return r.json(); })
                .then(function (data) {
                    sel.disabled = false;
                    if (data.ok) { window.location.reload(); } else { alert(data.message || '操作失败'); sel.value = last; }
                })
                .catch(function () { alert('操作失败，请重试'); sel.disabled = false; sel.value = last; });
        });
    });

    // 筛选与搜索
    var filter = 'all';
    var search = document.getElementById('memberSearch');
    function apply() {
        var q = (search.value || '').trim().toLowerCase();
        var n = 0;
        table.querySelectorAll('tr.nd-row').forEach(function (tr) {
            var ok = (filter === 'all' || (filter === 'online' && tr.dataset.online === '1') || (filter === 'pending' && tr.dataset.pending === '1'))
                && (q === '' || tr.dataset.search.indexOf(q) !== -1);
            tr.hidden = !ok;
            if (ok) n++;
        });
        hideAuthRow();
        document.getElementById('memberCount').textContent = '显示 ' + n + ' 个成员';
    }
    document.querySelectorAll('[data-filter]').forEach(function (b) {
        b.addEventListener('click', function () {
            filter = b.dataset.filter;
            document.querySelectorAll('[data-filter]').forEach(function (x) { x.classList.toggle('is-on', x === b); });
            apply();
        });
    });
    search.addEventListener('input', apply);

    function post(url, data) {
        var body = new URLSearchParams(data);
        body.set('csrf_token', csrf);
        body.set('network_id', networkId);
        return fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: body }).then(function (r) { return r.json(); });
    }
    function setSwitch(sw, on) {
        sw.classList.toggle('is-on', on);
        sw.setAttribute('aria-checked', on ? 'true' : 'false');
    }

    // 桥接
    table.querySelectorAll('.js-bridge').forEach(function (sw) {
        sw.addEventListener('click', function () {
            var next = sw.getAttribute('aria-checked') !== 'true';
            sw.disabled = true;
            post('/user/toggle-active-bridge', { member_id: sw.dataset.memberId, active_bridge: next ? 1 : 0 })
                .then(function (d) {
                    if (d.success) { setSwitch(sw, next); setLocked(true); } else { alert('操作失败：' + (d.message || '')); }
                })
                .catch(function () { alert('操作失败，请稍后再试'); })
                .then(function () { sw.disabled = false; });
        });
    });

    // 授权：开启时先选时长
    var authRow = document.getElementById('authRow');
    var pendingSw = null;
    var days = '30';
    function hideAuthRow() { if (authRow) authRow.hidden = true; pendingSw = null; }
    authRow.querySelectorAll('[data-days]').forEach(function (b) {
        b.addEventListener('click', function () {
            days = b.dataset.days;
            authRow.querySelectorAll('[data-days]').forEach(function (x) {
                x.classList.toggle('is-on', x === b);
                x.setAttribute('aria-pressed', x === b ? 'true' : 'false');
            });
        });
    });
    document.getElementById('authCancel').addEventListener('click', hideAuthRow);
    document.getElementById('authConfirm').addEventListener('click', function () {
        if (pendingSw) doAuth(pendingSw, true, days);
        hideAuthRow();
    });
    function doAuth(sw, on, d) {
        sw.disabled = true;
        post('/user/toggle-authorization', { member_id: sw.dataset.memberId, authorized: on ? 1 : 0, days: d })
            .then(function (res) {
                if (!res.success) { alert('操作失败：' + (res.message || '')); return; }
                setSwitch(sw, on);
                var tr = sw.closest('tr');
                tr.classList.toggle('is-warn', !on);
                tr.dataset.pending = on ? '0' : '1';
                var exp = tr.querySelector('.js-exp');
                if (exp) {
                    if (!on) { exp.textContent = '—'; }
                    else if (d === '0' || d === 0) { exp.textContent = '永久'; }
                    else { var t = new Date(Date.now() + d * 86400000); exp.textContent = t.toISOString().slice(0, 10); }
                }
                setLocked(true);
            })
            .catch(function () { alert('操作失败，请稍后再试'); })
            .then(function () { sw.disabled = false; });
    }
    table.querySelectorAll('.js-auth').forEach(function (sw) {
        sw.addEventListener('click', function () {
            if (sw.getAttribute('aria-checked') === 'true') {
                if (confirm('取消这台设备的授权？它会立刻断开网络。')) doAuth(sw, false, 0);
                return;
            }
            pendingSw = sw;
            var tr = sw.closest('tr');
            tr.parentNode.insertBefore(authRow, tr.nextSibling);
            authRow.hidden = false;
            pendingSw = sw;
        });
    });

    // 悬停已授权开关显示授权时间
    var tip = document.getElementById('authTip');
    table.querySelectorAll('.js-auth').forEach(function (sw) {
        sw.addEventListener('mouseenter', function (e) {
            if (sw.getAttribute('aria-checked') !== 'true') return;
            post('/user/get-authorization-info', { member_id: sw.dataset.memberId }).then(function (d) {
                if (!d.success) return;
                var left = '永久';
                if (d.expiry_at) {
                    var diff = Math.ceil((new Date(d.expiry_at) - new Date()) / 86400000);
                    left = diff > 0 ? diff + ' 天' : '已到期';
                }
                tip.innerHTML = '授权时间：' + (d.authorized_at || '未知') + '<br>到期时间：' + (d.expiry_at || '永久') + '<br>剩余：' + left;
                tip.style.display = 'block';
                tip.style.left = (e.pageX + 12) + 'px';
                tip.style.top = (e.pageY + 12) + 'px';
            });
        });
        sw.addEventListener('mouseleave', function () { tip.style.display = 'none'; });
    });
})();
</script>
<?php $userExtraScripts = ob_get_clean(); include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
