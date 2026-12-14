<?php
use App\Helpers\Security;

$csrfToken = Security::generateCsrfToken();
$adminTitle = '网络详情';
$adminPageHeading = $network['name'] ?? '网络详情';

$onlineCount = 0;
foreach ($members as $member) {
    if (!empty($member['online'])) {
        $onlineCount++;
    }
}
$memberTotal = count($members);
$isOnline = isset($ztStatus) && is_array($ztStatus);
$controllerOnline = $controllerStatus['online'] ?? null;
$returnUrl = '/admin/networks';
$breadcrumbParent = ['url' => '/admin/networks', 'label' => '网络管理'];
if (isset($_GET['from']) && $_GET['from'] === 'server' && isset($_GET['server_id'])) {
    $returnUrl = '/admin/servers/' . (int) $_GET['server_id'] . '/networks';
    $breadcrumbParent = ['url' => $returnUrl, 'label' => '服务器网络'];
}

$userLabels = [];
if (!empty($networkUsers)) {
    foreach ($networkUsers as $u) {
        $userLabels[] = htmlspecialchars($u['username']) . ' (' . htmlspecialchars($u['email']) . ')';
    }
} else {
    $userLabels[] = htmlspecialchars($network['username'] ?? '未知');
}
$usersText = implode('，', $userLabels);

$exits = $exits ?? [];
$exitChoices = $exitChoices ?? [];
$exitCandidates = $exitCandidates ?? [];
$exitByMember = array_column($exits, null, 'member_id');
$exitTraffic = $exitTraffic ?? [];
// 本月（1 号起）成员经出口的流量，出口设备按成员统计
$fmtBytes = function ($n) {
    $n = (float) $n; $u = ['B', 'KB', 'MB', 'GB', 'TB']; $i = 0;
    while ($n >= 1024 && $i < 4) { $n /= 1024; $i++; }
    return ($i === 0 ? (string) (int) $n : rtrim(rtrim(number_format($n, $n >= 100 ? 0 : 2, '.', ''), '0'), '.')) . ' ' . $u[$i];
};
$exitStates = ['pending' => ['配置中', 'is-wait'], 'active' => ['已就绪', 'is-ok'], 'error' => ['出错', 'is-bad']];
$choiceStates = ['pending' => '等待客户端生效', 'active' => '已生效', 'error' => '客户端出错', 'standby' => '备用线路（主线路断了自动切换）'];

$adminExtraHead = ($adminExtraHead ?? '') . '<style>
.admin-member-table .col-ip { width: 18%; }
.admin-member-table .col-exit { width: 16%; }
.exit-badge { display: inline-flex; align-items: center; height: 22px; padding: 0 10px; border-radius: 999px; font-size: 12px; font-weight: 600; background: var(--admin-primary-soft); color: var(--admin-info); }
.exit-badge.is-ok { background: var(--admin-success-soft); color: var(--admin-success); }
.exit-badge.is-bad { background: var(--admin-danger-soft); color: var(--admin-danger); }
.exit-cell { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.exit-cell select { height: 30px; max-width: 180px; font-size: 13px; padding: 0 8px; border: 1px solid var(--ad-input-border); border-radius: 8px; background: var(--admin-card); color: inherit; }
.exit-note { display: block; width: 100%; font-size: 12px; color: var(--ad-mute); }
.exit-note.is-bad { color: var(--admin-danger); }
.exit-add-btn { margin-left: auto; }
.exit-dialog { width: min(640px, calc(100vw - 32px)); border: 1px solid var(--admin-border); border-radius: 14px; padding: 0; background: var(--admin-card); color: inherit; }
.exit-dialog::backdrop { background: rgba(15, 23, 42, .45); }
.exit-dialog form { display: flex; flex-direction: column; gap: 14px; padding: 22px; }
.exit-dialog h3 { margin: 0; font-size: 17px; }
.exit-dialog p { margin: 0; font-size: 13px; line-height: 1.7; color: var(--ad-mute); }
.exit-dialog label { display: flex; flex-direction: column; gap: 6px; font-size: 13px; }
.exit-cmd { display: flex; gap: 8px; align-items: stretch; }
.exit-cmd code { flex: 1; min-width: 0; padding: 10px 12px; border-radius: 8px; background: var(--ad-mute-soft); font-size: 12px; line-height: 1.6; word-break: break-all; }
.exit-progress { font-size: 13px; font-weight: 600; }
.exit-progress.is-ok { color: var(--admin-success); }
.exit-progress.is-bad { color: var(--admin-danger); }
.exit-dialog-acts { display: flex; justify-content: flex-end; gap: 8px; }
</style>';

$adminExtraScripts = '<script>
function exitPost(url, data) {
    data.csrf_token = "' . addslashes($csrfToken) . '";
    data.network_id = "' . (int) $network['id'] . '";
    return fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams(data).toString()
    }).then(function(r) { return r.json(); });
}

// 添加出口服务器：生成一键命令，轮询执行进度，出口就绪后刷新
(function() {
    var dlg = document.getElementById("exitDialog");
    var addBtn = document.getElementById("exitAddBtn");
    if (!dlg || !addBtn) return;
    var gen = document.getElementById("exitGen"), progress = document.getElementById("exitProgress");
    var timer = null, enrollId = 0, done = false;
    var texts = { pending: ["等待在服务器上执行命令…", ""], joined: ["服务器已加入网络，正在设为出口…", ""], ready: ["出口已就绪，正在刷新页面…", "is-ok"], expired: ["命令已过期，请关闭后重新生成", "is-bad"] };
    addBtn.addEventListener("click", function() {
        document.getElementById("exitStep1").hidden = false;
        document.getElementById("exitStep2").hidden = true;
        gen.hidden = false;
        gen.disabled = false;
        dlg.showModal();
    });
    dlg.addEventListener("close", function() {
        clearInterval(timer);
        if (done) window.location.reload();
    });
    gen.addEventListener("click", function() {
        gen.disabled = true;
        exitPost("/admin/network-exit/enroll", { name: document.getElementById("exitName").value }).then(function(data) {
            if (!data.ok) { alert(data.message || "生成失败"); gen.disabled = false; return; }
            enrollId = data.data.id;
            document.getElementById("exitCmd").textContent = data.data.command;
            document.getElementById("exitStep1").hidden = true;
            document.getElementById("exitStep2").hidden = false;
            gen.hidden = true;
            clearInterval(timer);
            timer = setInterval(poll, 4000);
        }).catch(function() { alert("生成失败，请重试"); gen.disabled = false; });
    });
    document.getElementById("exitCopy").addEventListener("click", function() {
        var btn = this;
        navigator.clipboard && navigator.clipboard.writeText(document.getElementById("exitCmd").textContent).then(function() { btn.textContent = "已复制"; });
    });
    function poll() {
        exitPost("/admin/network-exit/enroll-status", { enroll_id: enrollId }).then(function(data) {
            if (!data.ok) return;
            var st = data.data.status, t = texts[st] || texts.pending;
            progress.textContent = t[0] + (data.data.message ? "（" + data.data.message + "）" : "");
            progress.className = "exit-progress " + t[1];
            if (st === "joined") done = true;
            if (st === "ready" || st === "expired") {
                clearInterval(timer);
                if (st === "ready") { done = true; setTimeout(function() { dlg.close(); }, 1200); }
            }
        });
    }
})();

document.querySelectorAll("[data-exit-mark]").forEach(function(btn) {
    btn.addEventListener("click", function() {
        var on = this.dataset.exitMark === "1";
        var id = this.dataset.memberId;
        if (!on && !confirm("取消出口 " + id + "？正在走这个出口的设备会回到直连。")) return;
        btn.disabled = true;
        exitPost("/admin/network-exit/mark", { member_id: id, enabled: on ? "1" : "0" }).then(function(data) {
            if (data.ok) { window.location.reload(); }
            else { alert(data.message || "操作失败"); btn.disabled = false; }
        }).catch(function() { alert("操作失败，请重试"); btn.disabled = false; });
    });
});

// 分流方式：跟随设备 / 全局 / 智能分流 / 指定网站（无桌面的 Linux 只能在这里改）
document.querySelectorAll("[data-exit-mode]").forEach(function(sel) {
    var last = sel.value;
    sel.addEventListener("change", function() {
        var items = "";
        if (sel.value === "list") {
            items = prompt("走出口的网站或 IP 段，用空格分隔（如 chatgpt.com github.com 8.8.8.0/24）", sel.dataset.items || "");
            if (items === null) { sel.value = last; return; }
        }
        sel.disabled = true;
        exitPost("/user/network-exit/mode", { member_id: sel.dataset.memberId, mode: sel.value, items: items }).then(function(data) {
            sel.disabled = false;
            if (data.ok) { window.location.reload(); }
            else { alert(data.message || "操作失败"); sel.value = last; }
        }).catch(function() { alert("操作失败，请重试"); sel.disabled = false; sel.value = last; });
    });
});

// 添加 Linux 设备：生成 XT组网助手 Linux 版一键命令，登记成功后刷新
(function() {
    var dlg = document.getElementById("linuxDialog");
    var addBtn = document.getElementById("linuxAddBtn");
    if (!dlg || !addBtn) return;
    var gen = document.getElementById("linuxGen"), progress = document.getElementById("linuxProgress");
    var timer = null, enrollId = 0, done = false;
    addBtn.addEventListener("click", function() {
        document.getElementById("linuxStep1").hidden = false;
        document.getElementById("linuxStep2").hidden = true;
        gen.hidden = false;
        gen.disabled = false;
        dlg.showModal();
    });
    dlg.addEventListener("close", function() {
        clearInterval(timer);
        if (done) window.location.reload();
    });
    gen.addEventListener("click", function() {
        gen.disabled = true;
        exitPost("/admin/network-exit/linux-enroll", { name: document.getElementById("linuxName").value }).then(function(data) {
            if (!data.ok) { alert(data.message || "生成失败"); gen.disabled = false; return; }
            enrollId = data.data.id;
            document.getElementById("linuxCmd").textContent = data.data.command;
            document.getElementById("linuxStep1").hidden = true;
            document.getElementById("linuxStep2").hidden = false;
            gen.hidden = true;
            clearInterval(timer);
            timer = setInterval(poll, 4000);
        }).catch(function() { alert("生成失败，请重试"); gen.disabled = false; });
    });
    document.getElementById("linuxCopy").addEventListener("click", function() {
        var btn = this;
        navigator.clipboard && navigator.clipboard.writeText(document.getElementById("linuxCmd").textContent).then(function() { btn.textContent = "已复制"; });
    });
    function poll() {
        exitPost("/admin/network-exit/linux-enroll-status", { enroll_id: enrollId }).then(function(data) {
            if (!data.ok) return;
            var st = data.data.status;
            if (st === "done") {
                clearInterval(timer);
                done = true;
                progress.textContent = "已登记（节点 " + data.data.node_id + "），正在刷新页面，之后在成员列表里给它选出口";
                progress.className = "exit-progress is-ok";
                setTimeout(function() { dlg.close(); }, 1500);
            } else if (st === "expired") {
                clearInterval(timer);
                progress.textContent = "命令已过期，请关闭后重新生成";
                progress.className = "exit-progress is-bad";
            }
        });
    }
})();

document.querySelectorAll("[data-exit-choose]").forEach(function(sel) {
    var last = sel.value;
    sel.addEventListener("change", function() {
        sel.disabled = true;
        exitPost("/user/network-exit/choose", { member_id: sel.dataset.memberId, exit_id: sel.value }).then(function(data) {
            sel.disabled = false;
            if (data.ok) { window.location.reload(); }
            else { alert(data.message || "操作失败"); sel.value = last; }
        }).catch(function() { alert("操作失败，请重试"); sel.disabled = false; sel.value = last; });
    });
});

// 名称只在回车时提交（表单原生行为）；输入法选字的回车不算
document.querySelectorAll(".member-name-input").forEach(function(input) {
    input.addEventListener("keydown", function(e) {
        if (e.key === "Enter" && (e.isComposing || e.keyCode === 229)) e.preventDefault();
    });
});

document.querySelectorAll("[data-active-bridge]").forEach(function(cell) {
    cell.addEventListener("click", function() {
        var networkId = this.dataset.networkId;
        var memberId = this.dataset.memberId;
        var newState = this.dataset.activeBridge !== "true";
        fetch("/user/toggle-active-bridge", {
            method: "POST",
            headers: { "Content-Type": "application/x-www-form-urlencoded" },
            body: "csrf_token=' . addslashes($csrfToken) . '&network_id=" + networkId + "&member_id=" + memberId + "&active_bridge=" + (newState ? 1 : 0)
        })
        .then(function(r) { return r.json(); })
        .then(function(data) {
            if (data.success) {
                cell.dataset.activeBridge = newState ? "true" : "false";
                cell.textContent = newState ? "是" : "否";
                cell.classList.remove("bridge-yes", "bridge-no");
                cell.classList.add(newState ? "bridge-yes" : "bridge-no");
            } else {
                alert("操作失败: " + data.message);
            }
        })
        .catch(function() { alert("操作失败，请重试"); });
    });
});

var currentAuthCell = null, currentNetworkId = null, currentMemberId = null;
var authModal = document.getElementById("authorization-modal");

function openAuthModal() {
    if (!authModal) return;
    authModal.hidden = false;
    authModal.classList.add("show");
    authModal.setAttribute("aria-hidden", "false");
}

function closeAuthModal() {
    if (!authModal) return;
    authModal.classList.remove("show");
    authModal.hidden = true;
    authModal.setAttribute("aria-hidden", "true");
    currentAuthCell = currentNetworkId = currentMemberId = null;
}

document.querySelectorAll("[data-authorized]").forEach(function(cell) {
    cell.addEventListener("click", function() {
        currentAuthCell = this;
        currentNetworkId = this.dataset.networkId;
        currentMemberId = this.dataset.memberId;
        if (this.dataset.authorized !== "true") {
            openAuthModal();
        } else {
            toggleAuthorization(false, 0);
        }
    });
});

var cancelAuthBtn = document.getElementById("cancel-auth");
if (cancelAuthBtn) cancelAuthBtn.addEventListener("click", closeAuthModal);

var confirmAuthBtn = document.getElementById("confirm-auth");
if (confirmAuthBtn) confirmAuthBtn.addEventListener("click", function() {
    var selected = document.querySelector("input[name=auth-days]:checked");
    if (!selected) return;
    toggleAuthorization(true, selected.value);
    closeAuthModal();
});

if (authModal) {
    authModal.addEventListener("click", function(e) {
        if (e.target === authModal) closeAuthModal();
    });
}

function toggleAuthorization(authorized, days) {
    if (!currentNetworkId || !currentMemberId) return;
    fetch("/user/toggle-authorization", {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: "csrf_token=' . addslashes($csrfToken) . '&network_id=" + currentNetworkId + "&member_id=" + currentMemberId + "&authorized=" + (authorized ? 1 : 0) + "&days=" + days
    })
    .then(function(r) { return r.json(); })
    .then(function(data) {
        if (data.success) {
            if (currentAuthCell) {
                currentAuthCell.dataset.authorized = authorized ? "true" : "false";
                currentAuthCell.textContent = authorized ? "已授权" : "未授权";
                currentAuthCell.classList.remove("auth-yes", "auth-no");
                currentAuthCell.classList.add(authorized ? "auth-yes" : "auth-no");
            }
            // 稍作延迟等控制器分配 IP，再整页刷新展示最新成员状态
            setTimeout(function() { window.location.reload(); }, 800);
        } else {
            alert("操作失败: " + data.message);
        }
        currentAuthCell = currentNetworkId = currentMemberId = null;
    })
    .catch(function() {
        alert("操作失败，请重试");
        currentAuthCell = currentNetworkId = currentMemberId = null;
    });
}

// 授权、桥接标签也能用键盘切换（Tab 过去按回车或空格）
document.querySelectorAll("[data-authorized], [data-active-bridge]").forEach(function(cell) {
    cell.setAttribute("role", "button");
    cell.setAttribute("tabindex", "0");
    cell.addEventListener("keydown", function(e) {
        if (e.key === "Enter" || e.key === " ") { e.preventDefault(); cell.click(); }
    });
});

var tooltip = document.getElementById("auth-info-tooltip");

function showTooltip(e, html) {
    if (!tooltip) return;
    tooltip.innerHTML = html;
    tooltip.hidden = false;
    tooltip.classList.add("show");
    tooltip.style.left = (e.clientX + 12) + "px";
    tooltip.style.top = (e.clientY + 12) + "px";
}

function hideTooltip() {
    if (!tooltip) return;
    tooltip.classList.remove("show");
    tooltip.hidden = true;
    tooltip.innerHTML = "";
}

document.querySelectorAll("[data-authorized]").forEach(function(cell) {
    cell.addEventListener("mouseenter", function(e) {
        if (this.dataset.authorized !== "true") return;
        var networkId = this.dataset.networkId;
        var memberId = this.dataset.memberId;
        fetch("/user/get-authorization-info", {
            method: "POST",
            headers: { "Content-Type": "application/x-www-form-urlencoded" },
            body: "csrf_token=' . addslashes($csrfToken) . '&network_id=" + networkId + "&member_id=" + memberId
        })
        .then(function(r) { return r.json(); })
        .then(function(data) {
            if (!data.success) return;
            var remainingTime = "永久";
            if (data.expiry_at) {
                var diffDays = Math.ceil((new Date(data.expiry_at) - new Date()) / 86400000);
                remainingTime = diffDays > 0 ? diffDays + "天" : "已到期";
            }
            showTooltip(e, "<div>授权: " + (data.authorized_at || "未知") + "</div><div>到期: " + (data.expiry_at || "永久") + "</div><div>剩余: " + remainingTime + "</div>");
        });
    });
    cell.addEventListener("mousemove", function(e) {
        if (tooltip && tooltip.classList.contains("show")) {
            tooltip.style.left = (e.clientX + 12) + "px";
            tooltip.style.top = (e.clientY + 12) + "px";
        }
    });
    cell.addEventListener("mouseleave", hideTooltip);
});
</script>';

include APP_DIR . '/modules/admin/views/admin/layout_start.php';

ob_start();
include APP_DIR . '/modules/network/views/admin/partials/network_detail_overlays.php';
$adminBodyEnd = ob_get_clean();
?>

<?php
$life = $network['lifecycle_status'] ?? 'active';
$life = $life ?: 'active';
$expTs = !empty($network['expiry_date']) ? strtotime($network['expiry_date']) : 0;
$daysLeft = $expTs ? (int) floor(($expTs - time()) / 86400) : null;
?>
<div class="pa-stack" style="margin-bottom:20px">
    <div class="pa-head">
        <div>
            <div class="pa-title-row">
                <h1><?php echo htmlspecialchars($network['name']); ?></h1>
                <?php if ($life === 'expired'): ?><span class="pa-badge warn">宽限期</span>
                <?php elseif ($life === 'deleted'): ?><span class="pa-badge bad">已注销</span>
                <?php else: ?><span class="pa-badge ok">正常</span><?php endif; ?>
                <span class="pa-badge <?php echo $controllerOnline === true ? 'ok' : ''; ?>"><span class="pa-dot<?php echo $controllerOnline === true ? '' : ' off'; ?>"></span><?php
                    echo $controllerOnline === null ? '控制器状态未知' : ($controllerOnline ? '控制器在线' : '控制器离线');
                ?></span>
            </div>
            <p style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">Network ID
                <span class="pa-mono" id="nwid" style="color:var(--admin-text);background:var(--ad-mute-soft);padding:2px 8px;border-radius:6px"><?php echo htmlspecialchars($network['network_id']); ?></span>
                <button type="button" class="btn btn-sm btn-outline" style="height:28px" onclick="navigator.clipboard && navigator.clipboard.writeText(document.getElementById('nwid').textContent); this.textContent='已复制';">复制</button>
            </p>
        </div>
        <div class="pa-head-actions">
            <a href="<?php echo htmlspecialchars($returnUrl); ?>" class="btn btn-outline"><i class="bi bi-arrow-left"></i>返回</a>
            <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>" class="btn btn-outline"><i class="bi bi-arrow-clockwise"></i>刷新</a>
            <a href="/admin/network-notification/<?php echo (int) $network['id']; ?>" class="btn btn-outline"><i class="bi bi-bell"></i>通知</a>
            <a href="/admin/edit-network/<?php echo (int) $network['id']; ?>" class="btn btn-primary"><i class="bi bi-pencil"></i>编辑 / 续期</a>
        </div>
    </div>

    <?php if ($life === 'expired' || $life === 'deleted'): ?>
    <div class="pa-note warn">
        <i class="bi bi-exclamation-triangle"></i>
        <span><?php echo $life === 'expired' ? '网络已到期，成员授权已暂停。' . (!empty($network['grace_until']) ? '宽限期到 ' . htmlspecialchars(substr((string) $network['grace_until'], 0, 16)) . '，' : '') . '续费或在「编辑 / 续期」里把到期日改到将来，成员会自动恢复授权。' : '网络已注销。在「编辑 / 续期」里把到期日改到将来，会按原 Network ID 重建并恢复成员授权。'; ?></span>
    </div>
    <?php endif; ?>

    <section class="pa-card pa-card-body">
        <div class="pa-kv-grid">
            <div class="pa-kv"><span>所属用户</span><span><?php echo $usersText; ?></span></div>
            <div class="pa-kv"><span>服务器</span><span><?php echo isset($serverInfo) ? htmlspecialchars($serverInfo['name']) . ' <span class="pa-sub pa-mono">' . htmlspecialchars($serverInfo['ip']) . ':' . (int) $serverInfo['port'] . '</span>' : '未分配'; ?></span></div>
            <div class="pa-kv"><span>到期</span><span><?php if ($daysLeft === null): ?>长期<?php else: ?><?php echo htmlspecialchars(substr((string) $network['expiry_date'], 0, 10)); ?> <span class="pa-sub"><?php echo $daysLeft >= 0 ? '剩 ' . $daysLeft . ' 天' : '已过期 ' . abs($daysLeft) . ' 天'; ?></span><?php endif; ?></span></div>
            <div class="pa-kv"><span>在线成员</span><span><?php echo $onlineCount; ?> / <?php echo $memberTotal; ?><?php if (!empty($network['seat_limit'])): ?> <span class="pa-sub">授权上限 <?php echo (int) $network['seat_limit']; ?></span><?php endif; ?></span></div>
            <div class="pa-kv"><span>Moon ID</span><span class="pa-mono"><?php echo $network['moon_id'] ? htmlspecialchars($network['moon_id']) : '未设置'; ?></span></div>
            <div class="pa-kv"><span>API</span><span class="pa-mono"><?php echo $network['api_url'] ? htmlspecialchars($network['api_url']) : '未设置'; ?></span></div>
        </div>
    </section>

    <nav class="pa-tabs" aria-label="网络详情">
        <a class="on" href="/admin/network-detail/<?php echo (int) $network['id']; ?>" aria-current="page">成员 <?php echo $memberTotal; ?></a>
        <?php if ($isOnline): ?>
        <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>/routes">路由</a>
        <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>/ip-pools">IP 池</a>
        <?php else: ?>
        <span class="pa-muted" style="height:42px;display:inline-flex;align-items:center" title="网络未分配到服务器">路由</span>
        <span class="pa-muted" style="height:42px;display:inline-flex;align-items:center" title="网络未分配到服务器">IP 池</span>
        <?php endif; ?>
        <a href="/admin/network-detail/<?php echo (int) $network['id']; ?>/relay-events">中转故障时间线</a>
        <a href="/admin/network-notification/<?php echo (int) $network['id']; ?>">通知设置</a>
    </nav>
</div>

<div class="admin-card pa-member-card">
    <div class="admin-member-section-head">
        <h3 class="admin-card-title admin-mb-0">
            成员
            <span class="admin-card-title-meta"><?php echo $onlineCount; ?> / <?php echo $memberTotal; ?> 在线</span>
        </h3>
        <button type="button" class="btn btn-outline btn-sm exit-add-btn" id="exitAddBtn"><i class="bi bi-plus-lg"></i> 添加出口服务器</button>
        <button type="button" class="btn btn-outline btn-sm" id="linuxAddBtn" title="无桌面的 Linux 服务器一条命令装好 XT组网助手，在本页选出口"><i class="bi bi-terminal"></i> 添加 Linux 设备</button>
        <p class="help-text">点「已授权 / 未授权」「桥接」标签切换 · 名称改完 1 秒后自动保存 · 控制器成员不能删除 · 「出口」：服务器或路由器可设为出口，其他成员选择后上网流量从出口出去（需装 XT组网助手）</p>
    </div>

    <?php if (empty($members)): ?>
    <div class="no-data"><i class="bi bi-people"></i> 暂无连接的成员</div>
    <?php else: ?>
    <div class="admin-member-wrap">
        <table class="admin-member-table">
            <thead>
                <tr>
                    <th class="col-name">名称</th>
                    <th class="col-id">成员 ID</th>
                    <th class="col-auth">授权</th>
                    <th class="col-bridge">桥接</th>
                    <th class="col-ip">IP / 连接</th>
                    <th class="col-status">状态</th>
                    <th class="col-exit">出口</th>
                    <th class="col-actions">操作</th>
                </tr>
            </thead>
            <tbody>
                <?php foreach ($members as $member): ?>
                <?php
                    $authorized = !empty($member['authorized']);
                    $activeBridge = !empty($member['activeBridge']);
                    $isController = !empty($member['isController']);
                    $memberOnline = !empty($member['online']);
                    $version = 'v' . (int) ($member['vMajor'] ?? 0) . '.' . (int) ($member['vMinor'] ?? 0) . '.' . (int) ($member['vRev'] ?? 0);
                    $peerDisplay = '';
                    $peerLatency = '';
                    if (!$isController && $memberOnline && !empty($member['peer'])) {
                        $peer = $member['peer'];
                        if (!empty($peer['paths']) && is_array($peer['paths'])) {
                            foreach ($peer['paths'] as $path) {
                                if (!empty($path['preferred']) && !empty($path['address'])) {
                                    $peerDisplay = $path['address'];
                                    break;
                                }
                            }
                            if ($peerDisplay === '') {
                                foreach ($peer['paths'] as $path) {
                                    if (!empty($path['active']) && !empty($path['address'])) {
                                        $peerDisplay = $path['address'];
                                        break;
                                    }
                                }
                            }
                        }
                        if (!empty($peer['latency']) && $peer['latency'] > 0) {
                            $peerLatency = (int) $peer['latency'] . ' ms';
                        }
                    }
                ?>
                <tr>
                    <td class="col-name">
                        <form class="member-name-form admin-member-name-form" action="/user/update-member-name" method="post">
                            <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                            <input type="hidden" name="network_id" value="<?php echo (int) $network['id']; ?>">
                            <input type="hidden" name="member_id" value="<?php echo htmlspecialchars($member['nodeId']); ?>">
                            <input type="text" name="member_name" value="<?php echo htmlspecialchars($member['name'] ?? ''); ?>" class="member-name-input form-control form-control-sm" placeholder="名称" title="<?php echo htmlspecialchars($member['name'] ?? '', ENT_QUOTES); ?>">
                        </form>
                    </td>
                    <td class="col-id font-mono" title="<?php echo htmlspecialchars($member['nodeId']); ?>"><?php echo htmlspecialchars($member['nodeId']); ?></td>
                    <td class="col-auth">
                        <span class="admin-cell-badge <?php echo $authorized ? 'auth-yes' : 'auth-no'; ?>"
                            data-authorized="<?php echo $authorized ? 'true' : 'false'; ?>"
                            data-network-id="<?php echo (int) $network['id']; ?>"
                            data-member-id="<?php echo htmlspecialchars($member['nodeId']); ?>">
                            <?php echo $authorized ? '已授权' : '未授权'; ?>
                        </span>
                    </td>
                    <td class="col-bridge">
                        <span class="admin-cell-badge <?php echo $activeBridge ? 'bridge-yes' : 'bridge-no'; ?>"
                            data-active-bridge="<?php echo $activeBridge ? 'true' : 'false'; ?>"
                            data-network-id="<?php echo (int) $network['id']; ?>"
                            data-member-id="<?php echo htmlspecialchars($member['nodeId']); ?>">
                            <?php echo $activeBridge ? '是' : '否'; ?>
                        </span>
                    </td>
                    <td class="col-ip">
                        <?php
                            $ips = implode(', ', $member['ipAssignments'] ?? []);
                            if ($ips !== ''):
                        ?>
                        <span class="member-ip-main font-mono"><?php echo htmlspecialchars($ips); ?></span>
                        <?php else: ?>
                        <span class="admin-member-empty">—</span>
                        <?php endif; ?>
                        <?php if ($peerDisplay !== ''): ?>
                        <span class="member-peer-sub font-mono"><?php echo htmlspecialchars($peerDisplay); ?><?php if ($peerLatency !== ''): ?><span class="peer-latency"><?php echo htmlspecialchars($peerLatency); ?></span><?php endif; ?></span>
                        <?php endif; ?>
                    </td>
                    <td class="col-status">
                        <span class="admin-member-status-row">
                        <?php if ($isController): ?>
                        <span class="admin-member-status is-ctrl">CTRL</span>
                        <?php elseif ($memberOnline): ?>
                        <span class="admin-member-status is-online">在线</span>
                        <span class="member-version"><?php echo htmlspecialchars($version); ?></span>
                        <?php else: ?>
                        <span class="admin-member-status is-offline">离线</span>
                        <?php endif; ?>
                        </span>
                    </td>
                    <td class="col-exit">
                        <?php
                            $mid = strtolower($member['nodeId']);
                            $myExit = $exitByMember[$mid] ?? null;
                            $myChoice = $exitChoices[$mid] ?? null;
                            $otherExits = array_values(array_filter($exits, function ($e) use ($mid) { return $e['member_id'] !== $mid; }));
                        ?>
                        <div class="exit-cell">
                        <?php if ($myExit): ?>
                            <?php $st = $exitStates[$myExit['state']] ?? $exitStates['pending']; ?>
                            <span class="exit-badge <?php echo $st[1]; ?>" title="<?php echo htmlspecialchars($myExit['subnet'] . ' 经 ' . $myExit['zt_ip'] . ' 出公网'); ?>">出口 · <?php echo $st[0]; ?></span>
                            <button type="button" class="btn btn-ghost-danger btn-sm" data-exit-mark="0" data-member-id="<?php echo htmlspecialchars($mid); ?>">取消</button>
                            <?php if ($myExit['state'] === 'error' && $myExit['message'] !== ''): ?><span class="exit-note is-bad"><?php echo htmlspecialchars($myExit['message']); ?></span><?php endif; ?>
                        <?php else: ?>
                            <?php if ($otherExits): ?>
                            <select data-exit-choose data-member-id="<?php echo htmlspecialchars($mid); ?>" aria-label="成员 <?php echo htmlspecialchars($mid); ?> 的出口">
                                <option value="0">不走出口</option>
                                <?php foreach ($otherExits as $e): ?>
                                <option value="<?php echo (int) $e['id']; ?>"<?php echo $myChoice && (int) $myChoice['exit_id'] === (int) $e['id'] ? ' selected' : ''; ?>><?php echo htmlspecialchars($e['label'] !== '' ? $e['label'] : $e['member_id']); ?></option>
                                <?php endforeach; ?>
                            </select>
                            <?php endif; ?>
                            <?php if (isset($exitCandidates[$mid])): ?>
                            <button type="button" class="btn btn-outline btn-sm" data-exit-mark="1" data-member-id="<?php echo htmlspecialchars($mid); ?>">设为出口</button>
                            <?php elseif (!$otherExits): ?>
                            <span class="admin-member-empty">—</span>
                            <?php endif; ?>
                            <?php if ($myChoice): ?>
                            <?php $myMode = (string) ($myChoice['mode'] ?? ''); $myItems = json_decode((string) ($myChoice['items'] ?? ''), true) ?: []; ?>
                            <select data-exit-mode data-member-id="<?php echo htmlspecialchars($mid); ?>" data-items="<?php echo htmlspecialchars(implode(' ', $myItems)); ?>" aria-label="成员 <?php echo htmlspecialchars($mid); ?> 的分流方式" title="<?php echo $myMode === 'list' ? htmlspecialchars('走出口的网站：' . implode(' ', $myItems)) : '分流方式'; ?>">
                                <?php foreach (['' => '分流：跟随设备', 'global' => '分流：全局', 'smart' => '分流：智能分流', 'list' => '分流：指定网站…'] as $mv => $ml): ?>
                                <option value="<?php echo $mv; ?>"<?php echo $myMode === $mv ? ' selected' : ''; ?>><?php echo $ml; ?></option>
                                <?php endforeach; ?>
                            </select>
                            <?php endif; ?>
                            <?php if ($myChoice): ?><span class="exit-note<?php echo $myChoice['state'] === 'error' ? ' is-bad' : ''; ?>"><?php echo htmlspecialchars($choiceStates[$myChoice['state']] ?? ''); ?><?php echo $myChoice['state'] === 'error' && $myChoice['message'] !== '' ? '：' . htmlspecialchars($myChoice['message']) : ''; ?></span><?php endif; ?>
                            <?php if (!empty($exitTraffic[$mid])): ?><span class="exit-note" title="本月 1 日起经出口的流量">本月 ↑<?php echo $fmtBytes($exitTraffic[$mid]['up']); ?> ↓<?php echo $fmtBytes($exitTraffic[$mid]['down']); ?></span><?php endif; ?>
                        <?php endif; ?>
                        </div>
                    </td>
                    <td class="col-actions">
                        <?php if ($isController): ?>
                        <span class="admin-member-empty" title="控制器成员不可删除">—</span>
                        <?php else: ?>
                        <form action="/user/remove-node" method="post" class="admin-member-delete-form" onsubmit="return confirm('确定删除成员 <?php echo htmlspecialchars($member['nodeId'], ENT_QUOTES); ?>？删除后需重新授权才能入网。');">
                            <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                            <input type="hidden" name="network_id" value="<?php echo (int) $network['id']; ?>">
                            <input type="hidden" name="member_id" value="<?php echo htmlspecialchars($member['nodeId']); ?>">
                            <input type="hidden" name="from" value="network-detail">
                            <button type="submit" class="btn btn-ghost-danger btn-sm" title="删除成员">移除</button>
                        </form>
                        <?php endif; ?>
                    </td>
                </tr>
                <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</div>

<dialog class="exit-dialog" id="exitDialog" aria-labelledby="exitDialogTitle">
    <form method="dialog">
        <h3 id="exitDialogTitle">添加出口服务器</h3>
        <p>在要做出口的 Linux 服务器上用 root 执行下面的命令：和「服务器管理 → 添加服务器」的出口服务器一键添加相同，先装成 ZeroTier 控制器（只放行本面板、回填 API 令牌、装监控），再加入本网络和它的 Moon、自动授权和命名，最后设为本网络的出口。要给多个网络做出口，请到 <a href="/admin/add-server?exit_network=<?php echo (int) $network['id']; ?>">服务器管理添加</a> 勾选。命令 2 小时内有效，只能用一次。</p>
        <div id="exitStep1">
            <label>名称（留空自动命名，如「出口服务器-202610241030」）
                <input type="text" class="form-control" id="exitName" maxlength="80" placeholder="出口服务器-<?php echo date('YmdHi'); ?>">
            </label>
        </div>
        <div id="exitStep2" hidden>
            <div class="exit-cmd"><code id="exitCmd"></code><button type="button" class="btn btn-outline btn-sm" id="exitCopy">复制</button></div>
            <p>支持 Ubuntu、Debian、CentOS / Rocky / Alma、TencentOS、Alibaba Cloud Linux 等带 systemd 的系统。云服务器安全组要放行 <b>TCP 9993</b>（面板管理控制器）和 <b>UDP 9993</b>（否则只能绕 ZeroTier 中转，速度会很慢）。</p>
            <span class="exit-progress" id="exitProgress">等待在服务器上执行命令…</span>
        </div>
        <div class="exit-dialog-acts">
            <button type="submit" class="btn btn-outline btn-sm" value="cancel">关闭</button>
            <button type="button" class="btn btn-primary btn-sm" id="exitGen">生成命令</button>
        </div>
    </form>
</dialog>

<dialog class="exit-dialog" id="linuxDialog" aria-labelledby="linuxDialogTitle">
    <form method="dialog">
        <h3 id="linuxDialogTitle">添加 Linux 设备</h3>
        <p>给无桌面的 Linux 服务器装 XT组网助手：在服务器上用 root 执行下面的命令，没装 ZeroTier 会自动安装，然后加入本网络、自动授权和命名、装好后台服务。之后在本页成员列表里给它选出口和分流方式，约 30 秒生效；服务器上可用 <code>xtmesh status</code> 查看。命令 2 小时内有效，只能用一次。</p>
        <div id="linuxStep1">
            <label>名称（留空自动编号，如「Linux 服务器1」）
                <input type="text" class="form-control" id="linuxName" maxlength="80" placeholder="Linux 服务器1">
            </label>
        </div>
        <div id="linuxStep2" hidden>
            <div class="exit-cmd"><code id="linuxCmd"></code><button type="button" class="btn btn-outline btn-sm" id="linuxCopy">复制</button></div>
            <p>支持 x86_64 和 ARM64、带 systemd 的系统：Ubuntu 18+、Debian 10+、CentOS 7+、Rocky / Alma、openEuler、麒麟 / UOS 服务器版、TencentOS、Alibaba Cloud Linux。走出口时 SSH 等连进来的连接不受影响。</p>
            <span class="exit-progress" id="linuxProgress">等待在服务器上执行命令…</span>
        </div>
        <div class="exit-dialog-acts">
            <button type="submit" class="btn btn-outline btn-sm" value="cancel">关闭</button>
            <button type="button" class="btn btn-primary btn-sm" id="linuxGen">生成命令</button>
        </div>
    </form>
</dialog>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
