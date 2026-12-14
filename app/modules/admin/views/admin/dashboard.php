<?php
$adminTitle = '管理员仪表盘';
$adminPageHeading = '仪表盘';
$adminExtraHead = ($adminExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/admin-dashboard.css?v=20261203a">';
$adminExtraScripts = ($adminExtraScripts ?? '') . <<<'HTML'
<script>
(function () {
    var group = document.getElementById('dbNodeOverview');
    if (!group) return;
    var rows = document.querySelectorAll('[data-db-network]');
    var pending = document.getElementById('dbNetworkTodo');
    var todoCount = document.getElementById('dbTodoCount');
    var todoList = document.getElementById('dbTodoList');
    var todoEmpty = document.getElementById('dbTodoEmpty');
    function render(data) {
        group.querySelector('[data-node-online]').textContent = Number.isInteger(data.online) ? data.online : '—';
        group.querySelector('[data-node-total]').textContent = Number.isInteger(data.total) ? data.total : group.getAttribute('data-local-total');
        var note = group.querySelector('[data-node-note]');
        if (Number.isInteger(data.authorized)) {
            var count = Math.max(0, data.total - data.authorized);
            note.textContent = (count ? count + ' 台未授权' : '全部已授权') + (data.complete ? '' : '（部分为本地统计）');
            note.classList.toggle('warn', count > 0);
            pending.hidden = count === 0;
            pending.querySelector('b').textContent = '未授权设备 ' + count + ' 台';
            var num = Number(todoCount.getAttribute('data-base-count')) + (count > 0 ? 1 : 0);
            todoCount.textContent = num;
            todoCount.hidden = todoList.hidden = num === 0;
            todoEmpty.hidden = num > 0;
        } else {
            note.textContent = '控制器状态未知';
        }
        rows.forEach(function (row) {
            var stat = (data.networks || {})[row.getAttribute('data-db-network')];
            var bar = row.querySelector('.db-bar'), totals = row.querySelector('[data-db-totals]'), unknown = row.querySelector('[data-db-unknown]');
            var available = stat && Number.isInteger(stat.online) && Number.isInteger(stat.total);
            bar.hidden = totals.hidden = !available;
            unknown.hidden = available;
            if (available) {
                totals.querySelector('b').textContent = stat.online;
                totals.querySelector('[data-db-total]').textContent = stat.total;
                bar.querySelector('i').style.width = (stat.total ? Math.round(stat.online * 100 / stat.total) : 0) + '%';
            } else {
                unknown.textContent = '控制器状态未知';
            }
        });
    }
    fetch('/admin/dashboard/network-stats', {credentials: 'same-origin'}).then(function (response) {
        if (!response.ok) throw new Error('状态暂不可用');
        return response.json();
    }).then(render).catch(function () { render({}); });
})();
</script>
HTML;

include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$money = function ($v) { $s = number_format((float) $v, 2); return '¥' . (substr($s, -3) === '.00' ? substr($s, 0, -3) : $s); };
$daysLeft = function ($date) {
    if (empty($date)) {
        return null;
    }
    $ts = strtotime($date);
    return $ts ? (int) floor(($ts - time()) / 86400) : null;
};
// 资源条颜色：80% 以上提醒，90% 以上告警
$level = function ($pct) { return $pct === null ? '' : ($pct >= 90 ? ' bad' : ($pct >= 80 ? ' warn' : '')); };
$roleCounts = $roleCounts ?? ['admin' => 0, 'subadmin' => 0, 'user' => 0];
$memberTotal = (int) ($memberStats['total'] ?? 0);
$memberAuthed = (int) ($memberStats['authed'] ?? 0);
$localUnauthed = max(0, $memberTotal - $memberAuthed);
$orderTotal = (int) ($platformOrders['c'] ?? 0);
$orderAmount = (float) ($platformOrders['amount'] ?? 0);
$unusedCount = (int) ($unusedCodes['c'] ?? 0);
$routerTotal = (int) ($routerStats['c'] ?? 0);
$routerUp = (int) ($routerStats['online'] ?? 0);
$meshTotal = (int) ($meshStats['c'] ?? 0);
$meshUp = (int) ($meshStats['online'] ?? 0);
$serverMetrics = $serverMetrics ?? [];
$todos = $todos ?? [];
$roleNames = ['controller' => '', 'exit' => '出口'];
$actionNames = ['create' => '新开', 'renew' => '续费'];
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>仪表盘</h1>
            <p><?php echo date('Y 年 n 月 j 日'); ?> · 服务器和设备状态每分钟更新</p>
        </div>
        <div class="pa-head-actions">
            <a class="btn btn-outline" href="/admin/recharge-codes">生成卡密</a>
            <a class="btn btn-primary" href="/admin/create-network"><i class="bi bi-plus-lg"></i>开通网络</a>
        </div>
    </div>

    <div class="db-layout">
        <div class="db-main">
            <section class="pa-card pa-clip">
                <div class="pa-card-head">
                    <h2>服务器</h2>
                    <span class="pa-badge <?php echo $activeServerCount === count($serverOverview) ? 'ok' : 'bad'; ?>"><span class="pa-dot<?php echo $activeServerCount === count($serverOverview) ? '' : ' bad'; ?>" aria-hidden="true"></span><?php echo (int) $activeServerCount; ?> / <?php echo count($serverOverview); ?> 在线</span>
                </div>
                <?php if (empty($serverOverview)): ?>
                    <div class="pa-empty">还没有服务器</div>
                <?php else: ?>
                <div class="db-servers">
                    <?php foreach ($serverOverview as $s):
                        $m = $serverMetrics[(int) $s['id']] ?? null;
                        $up = $m ? empty($m['stale']) : $s['status'] === 'active';
                        $mem = $m['mem']['pct'] ?? null;
                        $disk = $m['disk']['pct'] ?? null;
                        $role = (int) $s['networks'] > 0 ? (int) $s['networks'] . ' 个网络' : (($s['role'] ?? '') === 'exit' ? '出口' : '空闲');
                    ?>
                    <a class="db-server<?php echo $up ? '' : ' is-off'; ?>" href="/admin/servers/<?php echo (int) $s['id']; ?>/networks">
                        <span class="db-server-top">
                            <span class="pa-dot<?php echo $up ? '' : ' bad'; ?>" aria-hidden="true"></span>
                            <b><?php echo $h($s['name']); ?></b>
                            <span class="pa-muted"><?php echo $h($role); ?></span>
                        </span>
                        <span class="pa-mono pa-muted db-ip"><?php echo $h($s['ip']); ?></span>
                        <?php if ($m && $mem !== null): ?>
                        <span class="db-meter"><span>内存</span><span class="db-bar<?php echo $level($mem); ?>"><i style="width:<?php echo min(100, (float) $mem); ?>%"></i></span><span class="pa-mono"><?php echo (int) round($mem); ?>%</span></span>
                        <span class="db-meter"><span>硬盘</span><span class="db-bar<?php echo $level($disk); ?>"><i style="width:<?php echo min(100, (float) $disk); ?>%"></i></span><span class="pa-mono"><?php echo $disk === null ? '—' : (int) round($disk) . '%'; ?></span></span>
                        <?php if (!$up): ?><span class="db-off-note">已 <?php echo (int) round(($m['age'] ?? 0) / 60); ?> 分钟没上报</span><?php endif; ?>
                        <?php else: ?>
                        <span class="pa-muted db-off-note">没装监控，状态以「检查」结果为准</span>
                        <?php endif; ?>
                    </a>
                    <?php endforeach; ?>
                </div>
                <?php endif; ?>
            </section>

            <section class="pa-card pa-clip">
                <div class="pa-card-head"><h2>网络与设备</h2><a href="/admin/networks">全部网络</a></div>
                <div class="db-devices">
                    <div id="dbNodeOverview" data-local-total="<?php echo $memberTotal; ?>">
                        <span>在线节点</span>
                        <b><span data-node-online>—</span><small> / <span data-node-total><?php echo $memberTotal; ?></span> 在线</small></b>
                        <em data-node-note>正在读取控制器状态</em>
                    </div>
                    <a href="/admin/routers">
                        <span>路由器</span>
                        <b><?php echo $routerUp; ?><small> / <?php echo $routerTotal; ?> 在线</small></b>
                        <em class="<?php echo $routerUp < $routerTotal ? 'warn' : 'ok'; ?>"><?php echo $routerTotal === 0 ? '还没有路由器' : ($routerUp < $routerTotal ? ($routerTotal - $routerUp) . ' 台离线' : '全部在线'); ?></em>
                    </a>
                    <a href="/admin/mesh-devices">
                        <span>XT组网助手</span>
                        <b><?php echo $meshUp; ?><small> / <?php echo $meshTotal; ?> 在线</small></b>
                        <em class="<?php echo $meshUp < $meshTotal ? 'warn' : 'ok'; ?>"><?php echo $meshTotal === 0 ? '还没有设备' : ($meshUp < $meshTotal ? ($meshTotal - $meshUp) . ' 台离线' : '全部在线'); ?></em>
                    </a>
                </div>
                <?php if (empty($networkOverview)): ?>
                    <div class="pa-empty"><b>还没有网络</b>点右上角「开通网络」创建第一个。</div>
                <?php else: foreach ($networkOverview as $n):
                    $left = $daysLeft($n['expiry_date']);
                ?>
                <div class="db-net" data-db-network="<?php echo (int) $n['id']; ?>">
                    <span class="db-net-name">
                        <a href="/admin/network-detail/<?php echo (int) $n['id']; ?>"><?php echo $h($n['name']); ?></a>
                        <span class="pa-muted"><?php echo $h($n['username'] ?: '—'); ?> · <?php if ($left === null): ?>长期<?php elseif ($left >= 0): ?>剩 <?php echo $left; ?> 天<?php else: ?><span class="db-bad-text">已过期 <?php echo abs($left); ?> 天</span><?php endif; ?>
                        <?php if (($n['lifecycle_status'] ?? '') === 'expired'): ?> · <span class="db-warn-text">宽限期</span><?php endif; ?></span>
                    </span>
                    <span class="db-net-bar">
                        <span class="pa-muted" data-db-unknown>正在读取控制器状态</span>
                        <span class="db-bar" hidden><i style="width:0%"></i></span>
                        <span data-db-totals hidden><b></b> / <span data-db-total></span> 在线<?php echo !empty($n['seat_limit']) ? '<span class="pa-muted">（上限 ' . (int) $n['seat_limit'] . '）</span>' : ''; ?></span>
                    </span>
                </div>
                <?php endforeach; endif; ?>
            </section>
        </div>

        <aside class="db-side">
            <section class="pa-card pa-clip" id="todo">
                <?php $todoCount = count($todos) + (int) ($localUnauthed > 0); ?>
                <div class="pa-card-head"><h2>待处理</h2><span class="pa-badge warn" id="dbTodoCount" data-base-count="<?php echo count($todos); ?>"<?php echo $todoCount ? '' : ' hidden'; ?>><?php echo $todoCount; ?></span></div>
                <div class="db-todo-empty" id="dbTodoEmpty"<?php echo $todoCount ? ' hidden' : ''; ?>><span class="pa-dot" aria-hidden="true"></span>暂无待处理事项</div>
                <div class="pa-list" id="dbTodoList"<?php echo $todoCount ? '' : ' hidden'; ?>>
                    <?php foreach ($todos as [$title, $note, $href, $lv]): ?>
                    <a class="pa-list-item" href="<?php echo $h($href); ?>">
                        <span class="pa-dot <?php echo $lv === 'bad' ? 'bad' : 'warn'; ?>" aria-hidden="true"></span>
                        <span class="grow"><b><?php echo $h($title); ?></b><span class="pa-sub"><?php echo $h($note); ?></span></span>
                        <i class="bi bi-chevron-right pa-muted"></i>
                    </a>
                    <?php endforeach; ?>
                    <a class="pa-list-item" id="dbNetworkTodo" href="/admin/networks"<?php echo $localUnauthed ? '' : ' hidden'; ?>>
                        <span class="pa-dot warn" aria-hidden="true"></span>
                        <span class="grow"><b>未授权设备 <?php echo $localUnauthed; ?> 台</b><span class="pa-sub">申请加入网络，等待授权</span></span>
                        <i class="bi bi-chevron-right pa-muted"></i>
                    </a>
                </div>
            </section>

            <section class="pa-card pa-clip">
                <div class="pa-card-head"><h2>业务</h2></div>
                <div class="db-biz">
                    <a href="/admin/platform-mall"><span>本月成交</span><b><?php echo $money($monthAmount); ?></b><em><?php echo $monthOrders; ?> 单 · 累计 <?php echo $money($orderAmount); ?></em></a>
                    <a href="/admin/users"><span>用户</span><b><?php echo (int) $userCount; ?></b><em>子管理员 <?php echo (int) $roleCounts['subadmin']; ?> · 普通 <?php echo (int) $roleCounts['user']; ?></em></a>
                    <a href="/admin/networks"><span>网络</span><b><?php echo (int) $networkCount; ?></b><em class="<?php echo ($graceNetworks + $expiringSoon) > 0 ? 'warn' : 'ok'; ?>"><?php echo $graceNetworks > 0 ? $graceNetworks . ' 个在宽限期' : ($expiringSoon > 0 ? $expiringSoon . ' 个 30 天内到期' : '全部正常'); ?></em></a>
                    <a href="/admin/recharge-codes"><span>未使用卡密</span><b><?php echo $unusedCount; ?> 张</b><em>合计 <?php echo $money($unusedCodes['amount'] ?? 0); ?></em></a>
                </div>
            </section>

            <section class="pa-card pa-clip">
                <div class="pa-card-head"><h2>最近订单</h2><a href="/admin/platform-mall">全部</a></div>
                <?php if (empty($recentOrders)): ?>
                    <div class="pa-empty">还没有订单</div>
                <?php else: foreach ($recentOrders as $o):
                    $item = $o['product_name'] ?: '已删除的商品';
                    if (!empty($o['network_name'])) {
                        $item = ($actionNames[$o['order_action']] ?? '') . '网络「' . $o['network_name'] . '」' . (!empty($o['seat_count']) ? ' · ' . (int) $o['seat_count'] . ' 席' : '');
                    }
                ?>
                <div class="db-order">
                    <span><span class="db-order-item"><?php echo $h($item); ?></span><span class="pa-muted"><?php echo $h($o['username'] ?: '—'); ?> · <?php echo $h(substr((string) $o['created_at'], 5, 11)); ?></span></span>
                    <b><?php echo $money($o['amount']); ?></b>
                </div>
                <?php endforeach; endif; ?>
            </section>
        </aside>
    </div>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
