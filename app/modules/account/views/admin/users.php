<?php
$adminTitle = '用户管理';
$adminPageHeading = '用户管理';
$adminExtraScripts = '<script>
function confirmDelete(userId, username) {
    if (confirm("确定要删除用户 " + username + " 吗？")) {
        document.getElementById("delete-form-" + userId).submit();
    }
}
(function () {
    var rows = document.querySelectorAll("#userRows tr[data-role]");
    var role = "all";
    var box = document.getElementById("userFind");
    var empty = document.getElementById("userEmpty");
    function apply() {
        var q = (box && box.value || "").trim().toLowerCase();
        var shown = 0;
        rows.forEach(function (r) {
            var ok = (role === "all" || r.getAttribute("data-role") === role) && (!q || r.getAttribute("data-find").indexOf(q) >= 0);
            r.hidden = !ok;
            if (ok) shown++;
        });
        if (empty) empty.hidden = shown > 0;
    }
    document.querySelectorAll("#roleSeg button").forEach(function (b) {
        b.addEventListener("click", function () {
            role = b.getAttribute("data-role");
            document.querySelectorAll("#roleSeg button").forEach(function (x) {
                x.classList.toggle("on", x === b);
                x.setAttribute("aria-pressed", x === b ? "true" : "false");
            });
            apply();
        });
    });
    if (box) box.addEventListener("input", apply);
})();
</script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$roleNames = ['admin' => '管理员', 'subadmin' => '子管理员', 'user' => '普通用户'];
$roleBadge = ['admin' => 'info', 'subadmin' => 'violet', 'user' => ''];
$roleCount = ['admin' => 0, 'subadmin' => 0, 'user' => 0];
$balanceSum = 0.0;
foreach ($users as $u) {
    $r = isset($roleCount[$u['role']]) ? $u['role'] : 'user';
    $roleCount[$r]++;
    $balanceSum += (float) ($u['balance'] ?? 0);
}
$fmtTime = function ($t) {
    if (empty($t)) {
        return '从未登录';
    }
    $ts = strtotime($t);
    if (!$ts) {
        return $t;
    }
    if (date('Y-m-d', $ts) === date('Y-m-d')) {
        return '今天 ' . date('H:i', $ts);
    }
    return date('Y') === date('Y', $ts) ? date('m-d H:i', $ts) : date('Y-m-d', $ts);
};
$initial = function ($s) { return function_exists('mb_substr') ? mb_strtoupper(mb_substr((string) $s, 0, 1)) : strtoupper(substr((string) $s, 0, 1)); };
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>用户管理</h1>
            <p>共 <?php echo count($users); ?> 个账户，账户余额合计 ¥<?php echo number_format($balanceSum, 2); ?></p>
        </div>
        <div class="pa-head-actions">
            <a href="/admin/add-user" class="btn btn-primary"><i class="bi bi-person-plus"></i>新增用户</a>
        </div>
    </div>

    <section class="pa-card pa-clip">
        <div class="pa-toolbar">
            <div class="pa-seg" id="roleSeg" role="group" aria-label="按角色筛选">
                <button type="button" class="on" aria-pressed="true" data-role="all">全部 <?php echo count($users); ?></button>
                <button type="button" aria-pressed="false" data-role="admin">管理员 <?php echo $roleCount['admin']; ?></button>
                <button type="button" aria-pressed="false" data-role="subadmin">子管理员 <?php echo $roleCount['subadmin']; ?></button>
                <button type="button" aria-pressed="false" data-role="user">普通用户 <?php echo $roleCount['user']; ?></button>
            </div>
            <label class="pa-find">
                <i class="bi bi-search"></i>
                <input id="userFind" type="search" aria-label="搜索用户" placeholder="用户名 / 姓名 / 邮箱 / ZeroTier ID">
            </label>
        </div>

        <?php if (empty($users)): ?>
        <div class="pa-empty"><b>暂无用户</b></div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead>
                    <tr><th>用户</th><th>角色</th><th>联系方式</th><th>ZeroTier ID</th><th class="num">余额</th><th>最近登录</th><th class="act">操作</th></tr>
                </thead>
                <tbody id="userRows">
                <?php foreach ($users as $user):
                    $role = isset($roleNames[$user['role']]) ? $user['role'] : 'user';
                    $find = strtolower(implode(' ', [$user['username'], $user['name'] ?? '', $user['email'] ?? '', $user['zerotier_id'] ?? '', $user['phone'] ?? '']));
                    $sub = [];
                    if (!empty($user['name'])) { $sub[] = $user['name']; }
                    if (!empty($user['created_at'])) { $sub[] = '注册于 ' . substr((string) $user['created_at'], 0, 10); }
                    if (!empty($user['invite_code'])) { $sub[] = '邀请码 ' . $user['invite_code']; }
                ?>
                    <tr data-role="<?php echo $h($role); ?>" data-find="<?php echo $h($find); ?>">
                        <td>
                            <div class="pa-user">
                                <span class="pa-av <?php echo $h($roleBadge[$role]); ?>"><?php echo $h($initial($user['username'])); ?></span>
                                <div class="pa-name"><b><?php echo $h($user['username']); ?></b><span class="pa-sub"><?php echo $h(implode(' · ', $sub)); ?></span></div>
                            </div>
                        </td>
                        <td><span class="pa-badge <?php echo $h($roleBadge[$role]); ?>"><?php echo $h($roleNames[$role]); ?></span></td>
                        <td><div class="pa-name"><span><?php echo $h($user['email'] ?: '—'); ?></span><?php if (!empty($user['phone'])): ?><span class="pa-sub"><?php echo $h($user['phone']); ?></span><?php endif; ?></div></td>
                        <td class="pa-mono"><?php echo !empty($user['zerotier_id']) ? $h($user['zerotier_id']) : '<span class="pa-muted">未绑定</span>'; ?></td>
                        <td class="num nowrap">¥<?php echo number_format((float) ($user['balance'] ?? 0), 2); ?></td>
                        <td class="nowrap"><?php echo $h($fmtTime($user['last_login_at'] ?? '')); ?></td>
                        <td class="act">
                            <div class="pa-acts">
                                <a href="/admin/recharge-user/<?php echo (int) $user['id']; ?>" class="btn btn-sm btn-outline">充值</a>
                                <a href="/admin/user-exit-traffic/<?php echo (int) $user['id']; ?>" class="btn btn-sm btn-outline">出口流量</a>
                                <a href="/admin/edit-user/<?php echo (int) $user['id']; ?>" class="btn btn-sm btn-outline">编辑</a>
                                <?php if (!\App\Helpers\UserHierarchy::accountDeletionProtected($user['email'])): ?>
                                <form action="/admin/delete-user/<?php echo (int) $user['id']; ?>" method="POST" class="inline-form" id="delete-form-<?php echo (int) $user['id']; ?>">
                                    <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                                    <button type="button" class="btn btn-sm btn-ghost-danger" onclick="confirmDelete(<?php echo (int) $user['id']; ?>, '<?php echo htmlspecialchars($user['username'], ENT_QUOTES); ?>');">删除</button>
                                </form>
                                <?php endif; ?>
                            </div>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <div class="pa-empty" id="userEmpty" hidden>没有符合条件的用户</div>
        <?php endif; ?>
    </section>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
