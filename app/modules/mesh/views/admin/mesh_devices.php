<?php
$meshUserView = $meshUserView ?? false;
$meshBase = $meshUserView ? '/user/mesh-devices' : '/admin/mesh-devices';
$meshCanManageTraffic = !$meshUserView;
$linuxCommandNames = $linuxCommandNames ?? ['diagnose' => '连接诊断', 'repair-proxy' => '自动修复', 'proxy-off' => '关闭兼容代理'];
$linuxProxyVersion = $linuxProxyVersion ?? '1.1.4';
$meshStyles = '<link rel="stylesheet" href="/design-system/mesh-devices.css?v=20261031b">';
if ($meshUserView) {
    $userTitle = $userPageHeading = '组网助手';
    $activePage = 'mesh-devices';
    $userExtraHead = ($userExtraHead ?? '') . $meshStyles . '<link rel="stylesheet" href="/design-system/user-mesh.css?v=20261026a">';
    include APP_DIR . '/modules/account/views/user/layout_start.php';
} else {
    $adminTitle = $adminPageHeading = '组网助手';
    $adminExtraHead = ($adminExtraHead ?? '') . $meshStyles;
    include APP_DIR . '/modules/admin/views/admin/layout_start.php';
}

$h = static function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$modeNames = ['global' => '全局', 'smart' => '智能分流', 'list' => '指定网站'];
$osNames = ['windows' => 'Windows', 'linux' => 'Linux', 'macos' => 'macOS', 'router' => '路由器'];
$osIcons = ['windows' => 'windows', 'linux' => 'terminal', 'macos' => 'apple', 'router' => 'router'];
$online = 0;
$onExit = 0;
$upgrades = 0;
$accountGroups = [];
foreach ($devices as $d) {
    $online += $d['online'] ? 1 : 0;
    $onExit += $d['online'] && !empty($d['status']['active']) ? 1 : 0;
    $upgrades += !empty($latest[$d['os']]) && \App\Services\MeshDeviceService::compareVersions($d['version'], $latest[$d['os']]) < 0 ? 1 : 0;
    $accountId = (int) ($d['user_id'] ?? 0);
    if (!isset($accountGroups[$accountId])) {
        $accountGroups[$accountId] = ['id' => $accountId, 'account' => $d['account'], 'email' => $d['email'], 'devices' => [], 'online' => 0];
    }
    $accountGroups[$accountId]['devices'][] = $d;
    $accountGroups[$accountId]['online'] += $d['online'] ? 1 : 0;
}
uasort($accountGroups, static function ($a, $b) {
    return strnatcasecmp($a['account'], $b['account']) ?: $a['id'] <=> $b['id'];
});
// 顶部出口概况：同一出口在多台设备的下拉里出现，按编号去重并数正在选它的设备。
$exitSummary = [];
foreach ($devices as $d) {
    foreach ($d['networks'] as $n) {
        foreach ($n['exits'] as $e) {
            $id = (int) $e['id'];
            $exitSummary[$id] = $exitSummary[$id] ?? ['label' => $e['label'], 'ready' => $e['ready'], 'nets' => [], 'users' => 0];
            $exitSummary[$id]['nets'][$n['name']] = true;
            if ((int) $n['chosen'] === $id) { $exitSummary[$id]['users']++; }
        }
    }
}
$fmtSeen = static function ($t) {
    $ts = strtotime((string) $t);
    if (!$ts) { return '—'; }
    $d = time() - $ts;
    if ($d < 90) { return '刚刚'; }
    if ($d < 3600) { return floor($d / 60) . ' 分钟前'; }
    if ($d < 86400) { return floor($d / 3600) . ' 小时前'; }
    return date('Y-m-d H:i', $ts);
};
$fmtTrafficBytes = static function ($bytes) {
    $n = max(0, (float) $bytes);
    if ($n === 0.0) { return '0 GB'; }
    $units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
    $i = 0;
    while ($n >= 1024 && $i < count($units) - 1) { $n /= 1024; $i++; }
    return rtrim(rtrim(number_format($n, 2, '.', ''), '0'), '.') . ' ' . $units[$i];
};
?>
<div class="md-shell" id="meshDevices">
    <section class="md-hero" aria-label="设备概况">
        <div class="md-hero-title">
            <h1>组网助手</h1>
            <p><?php echo $meshUserView ? '本人及下属账号的电脑、服务器和路由器。可查看在线状态、检测延迟，并管理有权限的网络出口。' : '装了 XT组网助手的电脑、服务器，以及绑定的路由器。按所属账号分组，可筛选设备状态和类型。'; ?></p>
            <?php if ($devices): ?>
            <div class="md-hero-live">
                <span class="md-auto"><i aria-hidden="true"></i>每 5 秒自动刷新</span>
                <span class="md-live-state" id="mdLiveState" role="status" aria-live="polite">正在同步设备状态…</span>
                <button type="button" class="md-hero-btn" id="mdRefresh"><i class="bi bi-arrow-clockwise" aria-hidden="true"></i> 刷新</button>
            </div>
            <?php endif; ?>
        </div>
        <div class="md-stats">
            <div class="md-stat"><span>全部设备</span><b><?php echo count($devices); ?></b></div>
            <div class="md-stat"><span>在线</span><b id="mdOnlineCount"><?php echo $online; ?></b></div>
            <div class="md-stat"><span>正在走出口</span><b id="mdExitCount"><?php echo $onExit; ?></b></div>
            <div class="md-stat"><span>待更新</span><b><?php echo $upgrades; ?></b></div>
        </div>
        <?php if ($exitSummary): ?>
        <details class="md-exit-overview"><summary>出口概况 · <?php echo count($exitSummary); ?> 个出口</summary><div class="md-exits" aria-label="出口概况">
            <?php foreach ($exitSummary as $e): ?>
            <div class="md-exit">
                <span class="md-exit-label">出口 · <?php echo $h(implode('、', array_keys($e['nets']))); ?></span>
                <b><?php echo $h($e['label']); ?> · <?php echo (int) $e['users']; ?> 台在用</b>
                <span class="md-exit-state<?php echo $e['ready'] ? ' is-ready' : ''; ?>"><?php echo $e['ready'] ? '就绪' : '未就绪'; ?></span>
            </div>
            <?php endforeach; ?>
        </div></details>
        <?php endif; ?>
    </section>

    <?php if (!$devices): ?>
    <div class="md-empty"><i class="bi bi-pc-display" aria-hidden="true"></i><h3>还没有设备</h3><p><?php if ($meshUserView): ?>设备安装 XT组网助手并登录本人或下属账号后，会自动出现在这里。<?php else: ?>Windows 电脑安装 XT组网助手并登录后，会自动出现在这里。<br>Linux 服务器可在网络详情中选择「添加 Linux 设备」。<?php endif; ?></p></div>
    <?php else: ?>
    <div class="md-toolbar">
        <div class="md-filters" role="group" aria-label="按设备状态筛选">
            <button type="button" class="md-filter" data-filter="all" aria-pressed="true">全部<span><?php echo count($devices); ?></span></button>
            <button type="button" class="md-filter" data-filter="online" aria-pressed="false">在线<span id="mdFilterOnline"><?php echo $online; ?></span></button>
            <button type="button" class="md-filter" data-filter="offline" aria-pressed="false">离线<span id="mdFilterOffline"><?php echo count($devices) - $online; ?></span></button>
            <button type="button" class="md-filter" data-filter="upgrade" aria-pressed="false">待更新<span><?php echo $upgrades; ?></span></button>
        </div>
        <div class="md-find">
            <span class="md-count" id="mdVisibleCount"><?php echo count($devices); ?> 台设备</span>
            <select class="md-os-filter" id="mdOsFilter" aria-label="按设备类型筛选"><option value="">全部类型</option><option value="windows">Windows</option><option value="linux">Linux</option><option value="macos">macOS</option><option value="router">路由器</option></select>
            <label class="md-search"><i class="bi bi-search" aria-hidden="true"></i><input type="search" id="mdSearch" placeholder="搜索设备、账号或网络" aria-label="搜索设备名称、节点、账号或网络" autocomplete="off"></label>
        </div>
    </div>

    <div class="md-account-groups" id="mdDeviceList">
        <?php foreach ($accountGroups as $group): ?>
        <section class="md-owner" data-account-group="<?php echo $group['id']; ?>" aria-labelledby="mdAccount-<?php echo $group['id']; ?>">
            <header class="md-owner-head">
                <div class="md-owner-identity">
                    <h2 id="mdAccount-<?php echo $group['id']; ?>"><i class="bi bi-person" aria-hidden="true"></i>
                        <?php if ($group['id'] > 0 && $group['account'] !== ''): ?><a href="<?php echo $meshUserView ? ($group['id'] === (int) ($_SESSION['user']['id'] ?? 0) ? '/user/profile' : '/user/team') : '/admin/edit-user/' . $group['id']; ?>"><?php echo $h($group['account']); ?></a>
                        <?php else: ?><?php echo $group['id'] > 0 ? '账号 #' . $group['id'] . '（已删除）' : '未关联账号'; ?><?php endif; ?>
                    </h2>
                    <div class="md-owner-meta"><?php if ($group['id'] > 0): ?><span>账号 #<?php echo $group['id']; ?></span><?php endif; ?><?php if ($group['email'] !== ''): ?><span><?php echo $h($group['email']); ?></span><?php endif; ?></div>
                </div>
                <div class="md-owner-counts"><span data-account-count><?php echo count($group['devices']); ?> 台设备</span><span>在线 <b data-account-online><?php echo $group['online']; ?></b> 台</span></div>
            </header>
            <div class="md-owner-cards">
            <?php foreach ($group['devices'] as $d): ?>
            <?php
                $st = $d['status'];
                $old = !empty($latest[$d['os']]) && \App\Services\MeshDeviceService::compareVersions($d['version'], $latest[$d['os']]) < 0;
                $searchText = implode(' ', [$d['name'], $d['hostname'], $d['node_id'], $d['account'], $d['email'], implode(' ', array_column($d['networks'], 'name'))]);
                $commandIcons = ['apply' => 'arrow-repeat', 'test' => 'shield-check', 'log' => 'file-earmark-text', 'update' => 'arrow-up-circle'];
            ?>
            <article class="md-device" data-device="<?php echo $h($d['node_id']); ?>" data-online="<?php echo $d['online'] ? '1' : '0'; ?>" data-os="<?php echo $h($d['os']); ?>" data-upgrade="<?php echo $old ? '1' : '0'; ?>" data-active="<?php echo !empty($st['active']) ? '1' : '0'; ?>" data-problem="<?php echo !empty($st['error']) ? '1' : '0'; ?>" data-search="<?php echo $h($searchText); ?>" aria-labelledby="mdName-<?php echo $h($d['node_id']); ?>">
                <header class="md-device-head">
                    <span class="md-os-icon <?php echo $h($d['os']); ?>"><i class="bi bi-<?php echo $h($osIcons[$d['os']] ?? 'terminal'); ?>" aria-hidden="true"></i></span>
                    <div class="md-identity">
                        <div class="md-device-name"><h3 class="md-name" id="mdName-<?php echo $h($d['node_id']); ?>"><?php echo $h($d['name']); ?></h3><?php if ($old): ?><span class="pa-badge warn">可更新到 <?php echo $h($latest[$d['os']]); ?></span><?php endif; ?></div>
                        <div class="md-meta">
                            <span class="md-mono" title="ZeroTier 节点地址"><?php echo $h($d['node_id']); ?></span>
                            <span><?php echo $h($osNames[$d['os']] ?? $d['os']); ?><?php echo $d['os'] === 'router' ? ' 插件' : ''; ?> · <?php echo $h(preg_match('/^cs/i', $d['version']) ? $d['version'] : 'v' . $d['version']); ?></span>
                            <?php if ($d['hostname'] !== '' && $d['hostname'] !== $d['name']): ?><span title="主机名"><?php echo $h($d['hostname']); ?></span><?php endif; ?>
                        </div>
                    </div>
                    <span class="md-presence<?php echo $d['online'] ? ' is-online' : ''; ?>" data-presence><span class="md-dot<?php echo $d['online'] ? ' on' : ''; ?>" data-online-dot></span><span data-online-label><?php echo $d['online'] ? '在线' : '离线'; ?></span></span>
                </header>

                <div class="md-status-row">
                    <section class="md-conn" aria-label="当前连接">
                        <?php if ($st === null): ?>
                            <div class="md-route-label">状态待同步</div><span class="md-sub">旧版本不回报状态，更新组网助手后可查看。</span>
                        <?php elseif (!empty($st['active'])): ?>
                            <div class="md-route-label"><i class="bi bi-box-arrow-up-right" aria-hidden="true"></i><?php echo $h(($st['label'] ?? '') ?: '已连接出口'); ?><span class="md-route-mode"><?php echo $h($modeNames[$st['mode'] ?? ''] ?? '出口连接'); ?></span></div>
                            <?php if (!empty($st['since'])): ?><span class="md-sub">启用于 <?php echo $h($st['since']); ?></span><?php endif; ?>
                            <span class="md-sub" data-connection-stale<?php echo $d['online'] ? ' hidden' : ''; ?>>设备离线，以上为最后上报状态</span>
                        <?php elseif (!empty($d['exit_networks'])): ?>
                            <div class="md-route-label"><i class="bi bi-hdd-network" aria-hidden="true"></i>本机是出口<span class="md-route-mode"><?php echo $h(implode('、', $d['exit_networks'])); ?></span></div>
                            <?php if (($d['router_message'] ?? '') !== ''): ?><span class="md-sub"><?php echo $h($d['router_message']); ?></span><?php endif; ?>
                        <?php else: ?>
                            <div class="md-route-label is-direct">直连</div><span class="md-sub">当前未使用出口</span>
                        <?php endif; ?>
                        <?php if (!empty($st['error'])): ?><span class="md-sub is-bad"><?php echo $h($st['error']); ?></span><?php endif; ?>
                    </section>

                </div>

                <?php
                    // 一台设备只走一个出口：同一台出口机器在几个网络里都有时合成一个选项，其余网络作为备用线路
                    $exitOpts = [];
                    $primary = null;
                    $activeLine = null;
                    $standby = [];
                    $selfExit = [];
                    foreach ($d['networks'] as $n) {
                        if ($n['is_exit']) { $selfExit[] = $n['name']; continue; }
                        foreach ($n['exits'] as $e) {
                            $key = $e['member'] ?? ('id' . $e['id']);
                            $exitOpts[$key] = $exitOpts[$key] ?? ['label' => $e['label'], 'ready' => false, 'value' => $n['db_id'] . ':' . $e['id'], 'nets' => []];
                            $exitOpts[$key]['ready'] = $exitOpts[$key]['ready'] || $e['ready'];
                            $exitOpts[$key]['nets'][] = $n['name'];
                            if ($n['chosen'] === $e['id']) { $exitOpts[$key]['chosen'] = true; }
                        }
                        if ($n['chosen']) {
                            if (!$n['fallback'] && !$primary) { $primary = $n; }
                            if ($n['state'] === 'active') { $activeLine = $n; } else { $standby[] = $n; }
                        }
                    }
                    if (!$primary) { foreach ($d['networks'] as $n) { if ($n['chosen']) { $primary = $n; break; } } }
                    $chosenKey = '';
                    foreach ($exitOpts as $k => $o) {
                        if (!empty($o['chosen'])) { $chosenKey = $k; }
                    }
                    if ($primary && $chosenKey !== '') { $exitOpts[$chosenKey]['value'] = $primary['db_id'] . ':' . $primary['chosen']; }
                    $anyNet = $primary ?: ($d['networks'][0] ?? null);
                    $modeOpts = $d['os'] === 'router' ? ['' => '跟随路由器设置', 'global' => '全局', 'smart' => '智能分流'] : ['' => '跟随设备', 'global' => '全局', 'smart' => '智能分流', 'list' => '指定网站…'];
                ?>
                <div class="md-card-summary">
                    <span class="md-network-summary" title="<?php echo $h(implode('、', array_column($d['networks'], 'name'))); ?>"><?php echo $h(implode(' · ', array_column($d['networks'], 'name')) ?: '尚未加入网络'); ?></span>
                    <span class="md-seen"><i class="bi bi-clock-history" aria-hidden="true"></i><span data-last-seen><?php echo $h($fmtSeen($d['last_seen'])); ?></span></span>
                </div>
                <details class="md-device-settings">
                    <summary><span>出口设置与设备管理</span><span class="md-expand-hint">展开</span></summary>
                    <section class="md-lat" aria-label="出口实测延迟">
                        <div class="md-latency" data-latency><span class="md-sub"><?php echo $d['online'] ? '读取延迟…' : '设备离线'; ?></span></div>
                    </section>
                <section class="md-nets" aria-label="出口与分流设置">
                    <b class="md-network-name">出口与分流</b>
                    <?php if (!$d['networks']): ?><span class="md-sub"><?php echo $meshUserView ? '这台设备暂无你有权管理的网络。' : '设备尚未加入本平台的网络。'; ?></span>
                    <?php elseif ($selfExit && !$exitOpts): ?><span class="pa-badge ok">本机是出口</span><span class="md-sub"><?php echo $h(implode('、', $selfExit)); ?></span>
                    <?php elseif (!$exitOpts): ?><span class="md-sub">所在网络（<?php echo $h(implode('、', array_column($d['networks'], 'name'))); ?>）还没有出口</span>
                    <?php else: ?>
                    <div class="md-network-fields">
                        <select data-choose data-net="<?php echo (int) ($anyNet['db_id'] ?? 0); ?>" data-node="<?php echo $h($d['node_id']); ?>" aria-label="<?php echo $h($d['name'] . ' 的出口'); ?>">
                            <option value="0">不走出口</option>
                            <?php foreach ($exitOpts as $k => $o): ?><option value="<?php echo $h($o['value']); ?>"<?php echo $k === $chosenKey ? ' selected' : ''; ?>><?php echo $h($o['label'] . ($o['ready'] ? '' : '（未就绪）')); ?></option><?php endforeach; ?>
                        </select>
                        <?php if ($primary): ?>
                        <select data-mode data-net="<?php echo (int) $primary['db_id']; ?>" data-node="<?php echo $h($d['node_id']); ?>" data-items="<?php echo $h(implode(' ', $primary['items'])); ?>" aria-label="分流方式">
                            <?php foreach ($modeOpts as $mv => $ml): ?><option value="<?php echo $mv; ?>"<?php echo $primary['mode'] === $mv ? ' selected' : ''; ?>><?php echo $ml; ?></option><?php endforeach; ?>
                        </select>
                        <?php endif; ?>
                    </div>
                    <?php if ($primary): ?>
                    <div class="md-lines">
                        <?php if ($activeLine): ?><span class="md-net-state is-ok">已生效 · 经「<?php echo $h($activeLine['name']); ?>」</span>
                        <?php elseif ($primary['state'] === 'error'): ?><span class="md-net-state is-bad">出错<?php echo $primary['message'] !== '' ? '：' . $h($primary['message']) : ''; ?></span>
                        <?php else: ?><span class="md-net-state">等待生效 · 经「<?php echo $h($primary['name']); ?>」</span><?php endif; ?>
                        <?php $backups = array_values(array_filter($standby, static function ($n) use ($activeLine, $primary) { return !$activeLine || $n['db_id'] !== $activeLine['db_id']; })); ?>
                        <?php if ($activeLine && $activeLine['db_id'] !== $primary['db_id']): ?><span class="md-sub">主线路「<?php echo $h($primary['name']); ?>」连不上，正在走备用线路</span><?php endif; ?>
                        <?php $backupNames = array_values(array_diff(array_column($backups, 'name'), [$primary['name']])); ?>
                        <?php if ($backupNames): ?><span class="md-sub">备用线路：<?php echo $h(implode('、', $backupNames)); ?>（主线路断了自动切换）</span><?php endif; ?>
                    </div>
                    <?php endif; ?>
                    <?php if ($selfExit): ?><span class="md-sub">本机在「<?php echo $h(implode('、', $selfExit)); ?>」是出口</span><?php endif; ?>
                    <?php endif; ?>
                </section>

                <?php include APP_DIR . '/modules/mesh/views/admin/mesh_device_traffic.php'; ?>

                <?php if ($d['os'] === 'linux'): ?>
                <?php $canRepair = $d['can_cmd'] && \App\Services\MeshDeviceService::compareVersions($d['version'], $linuxProxyVersion) >= 0; ?>
                <section class="md-nets" aria-label="Claude 连接修复">
                    <b class="md-network-name">Claude 连接修复</b>
                    <span class="md-sub">诊断出口、Claude 代理环境和 Anthropic 连通性。自动修复为本机 127.0.0.1:7890 提供兼容代理，保留 Claude 会话；使用该端口的程序均经当前组网出口。</span>
                    <?php if (!$canRepair): ?><span class="md-sub">需要 XTMesh <?php echo $h($linuxProxyVersion); ?> 或以上，请先点击「检查更新」，待设备更新后刷新本页。</span><?php endif; ?>
                    <div class="md-acts" role="group" aria-label="应用连接诊断与修复">
                        <?php foreach ($linuxCommandNames as $type => $label): ?>
                        <button type="button" class="btn btn-outline btn-sm" data-cmd="<?php echo $h($type); ?>" data-node="<?php echo $h($d['node_id']); ?>" data-name="<?php echo $h($d['name']); ?>"<?php echo $canRepair ? ' title="由设备执行并回报结果；不会重启 Claude"' : ' disabled title="请先检查更新并刷新页面"'; ?>><?php echo $h($label); ?></button>
                        <?php endforeach; ?>
                    </div>
                    <span class="md-sub">仅修复本机旧代理连接；端口被其他程序占用时会报告冲突。修复不验证 Claude 账号或模型调用。</span>
                </section>
                <?php endif; ?>

                <footer class="md-device-foot">
                    <div class="md-acts" role="group" aria-label="<?php echo $h($d['name'] . ' 的远程操作'); ?>">
                        <?php if ($d['os'] === 'router'): ?>
                        <?php if (!$meshUserView || $group['id'] === (int) ($_SESSION['user']['id'] ?? 0)): ?>
                        <a class="btn btn-outline btn-sm" href="<?php echo $meshUserView ? '/user/routers' : '/admin/routers'; ?>" title="路由器的后台、升级、解除登录在「路由器管理」里操作"><i class="bi bi-router" aria-hidden="true"></i> 路由器设置</a>
                        <?php else: ?><span class="md-sub">路由器设置由所属账号管理</span><?php endif; ?>
                        <?php else: ?>
                        <?php foreach ($commandNames as $type => $label): ?><button type="button" class="btn btn-outline btn-sm" data-cmd="<?php echo $h($type); ?>" data-node="<?php echo $h($d['node_id']); ?>" data-name="<?php echo $h($d['name']); ?>"<?php echo $d['can_cmd'] ? ' title="设备约 30 秒内领取操作"' : ' disabled title="这台的组网助手版本太旧，不支持远程操作，请先在设备上更新"'; ?>><i class="bi bi-<?php echo $h($commandIcons[$type] ?? 'terminal'); ?>" aria-hidden="true"></i> <?php echo $h($label); ?></button><?php endforeach; ?>
                        <?php $uninstallNeed = \App\Services\MeshDeviceService::UNINSTALL_VERSION[$d['os']] ?? ''; $canUninstall = $d['can_cmd'] && $uninstallNeed !== '' && \App\Services\MeshDeviceService::compareVersions($d['version'], $uninstallNeed) >= 0; ?>
                        <button type="button" class="btn btn-outline btn-sm md-danger" data-cmd="uninstall" data-node="<?php echo $h($d['node_id']); ?>" data-name="<?php echo $h($d['name']); ?>" data-confirm="1"<?php echo $canUninstall ? ' title="设备卸载 XT组网助手、恢复直连，ZeroTier 保留"' : ' disabled title="' . $h($uninstallNeed !== '' ? $uninstallNeed . ' 起支持远程卸载，请先检查更新，或到设备上手动卸载' : '这台设备不支持远程卸载') . '"'; ?>><i class="bi bi-box-arrow-right" aria-hidden="true"></i> 卸载</button>
                        <button type="button" class="btn btn-outline btn-sm md-danger" data-del="<?php echo $h($d['node_id']); ?>" data-name="<?php echo $h($d['name']); ?>" title="从清单里删除这台离线设备"><i class="bi bi-trash" aria-hidden="true"></i> 删除</button>
                        <?php endif; ?>
                    </div>
                </footer>
                </details>
            </article>
            <?php endforeach; ?>
            </div>
        </section>
        <?php endforeach; ?>
    </div>
    <div class="md-empty" id="mdNoResults" hidden><i class="bi bi-search" aria-hidden="true"></i><h3>没有找到匹配设备</h3><p>试试其他关键词，或清除筛选条件。</p><button type="button" class="btn btn-outline btn-sm" id="mdResetFilters">清除筛选</button></div>
    <div class="md-help"><i class="bi bi-info-circle" aria-hidden="true"></i><p>延迟由设备测量到各出口的组网 IP，电脑和服务器每 5 秒更新、路由器约 20 秒更新；首次测量约需 30 秒。远程操作通常在 30 秒内被设备领取。</p></div>
    <?php endif; ?>
    <div class="md-releases"><span><i class="bi bi-box-seam" aria-hidden="true"></i>最新版本：Windows <?php echo $h($latest['windows'] ?: '—'); ?> · Linux <?php echo $h($latest['linux'] ?: '—'); ?></span><span>XT组网助手 · 设备与出口管理</span></div>
</div>

<dialog class="md-dialog" id="mdDialog" aria-labelledby="mdTitle">
    <form method="dialog">
        <h3 id="mdTitle">远程操作</h3>
        <span class="md-state" id="mdState">等待设备领取（最多 30 秒）…</span>
        <pre class="md-out" id="mdOut" hidden></pre>
        <div style="display:flex;justify-content:flex-end"><button type="submit" class="btn btn-outline btn-sm">关闭</button></div>
    </form>
</dialog>

<dialog class="md-dialog" id="mdDelDialog" aria-labelledby="mdDelTitle">
    <form method="dialog" style="display:flex;flex-direction:column;gap:14px">
        <h3 id="mdDelTitle">删除离线设备</h3>
        <span class="md-sub" id="mdDelText">从清单里删除这台设备和它选的出口。设备以后再上线会重新出现。</span>
        <label class="md-del-opt"><input type="checkbox" id="mdDelDeauth" checked> <span>同时在它加入的网络里取消授权（它是出口的网络会跳过）。不勾的话它重新上线还能直接连网络。</span></label>
        <span class="md-state" id="mdDelState" hidden></span>
        <div style="display:flex;justify-content:flex-end;gap:8px">
            <button type="submit" class="btn btn-outline btn-sm" id="mdDelCancel">取消</button>
            <button type="button" class="btn btn-sm btn-danger" id="mdDelGo">删除</button>
        </div>
    </form>
</dialog>

<script>
(function () {
    var csrf = <?php echo json_encode($csrfToken); ?>;
    var liveStatusUrl = <?php echo json_encode($meshBase . '/live-status', JSON_UNESCAPED_SLASHES); ?>;
    var commandUrl = <?php echo json_encode($meshBase . '/command', JSON_UNESCAPED_SLASHES); ?>;
    var commandStatusUrl = <?php echo json_encode($meshBase . '/command-status', JSON_UNESCAPED_SLASHES); ?>;
    var canManageTraffic = <?php echo $meshCanManageTraffic ? 'true' : 'false'; ?>;
    function post(url, data) {
        data.csrf_token = csrf;
        return fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams(data).toString() })
            .then(function (r) { return r.json(); });
    }

    // 实时快照只更新延迟和在线状态，保留正在操作的出口选择框。
    var liveEl = document.getElementById('mdLiveState'), refreshBtn = document.getElementById('mdRefresh');
    var liveTimer = null, liveBusy = false;
    var deviceRows = new Map();
    document.querySelectorAll('[data-device]').forEach(function (row) { deviceRows.set(row.dataset.device, row); });
    var searchEl = document.getElementById('mdSearch'), osEl = document.getElementById('mdOsFilter'), activeFilter = 'all';
    var filterBtns = document.querySelectorAll('[data-filter]');
    function applyFilters() {
        if (!searchEl) { return; }
        var query = searchEl.value.trim().toLocaleLowerCase(), visible = 0;
        deviceRows.forEach(function (row) {
            var matches = (!query || row.dataset.search.toLocaleLowerCase().includes(query)) && (!osEl.value || row.dataset.os === osEl.value);
            if (activeFilter === 'online') { matches = matches && row.dataset.online === '1'; }
            if (activeFilter === 'offline') { matches = matches && row.dataset.online !== '1'; }
            if (activeFilter === 'upgrade') { matches = matches && row.dataset.upgrade === '1'; }
            row.hidden = !matches;
            if (matches) { visible++; }
        });
        filterBtns.forEach(function (btn) { btn.setAttribute('aria-pressed', String(btn.dataset.filter === activeFilter)); });
        document.getElementById('mdVisibleCount').textContent = visible === deviceRows.size ? visible + ' 台设备' : '显示 ' + visible + ' / ' + deviceRows.size + ' 台';
        document.getElementById('mdNoResults').hidden = visible > 0;
        document.querySelectorAll('[data-account-group]').forEach(function (group) {
            var rows = Array.from(group.querySelectorAll('[data-device]'));
            var shown = rows.filter(function (row) { return !row.hidden; });
            group.hidden = shown.length === 0;
            group.querySelector('[data-account-count]').textContent = shown.length === rows.length ? rows.length + ' 台设备' : '显示 ' + shown.length + ' / ' + rows.length + ' 台';
            group.querySelector('[data-account-online]').textContent = shown.filter(function (row) { return row.dataset.online === '1'; }).length;
        });
    }
    if (searchEl) {
        searchEl.addEventListener('input', applyFilters);
        osEl.addEventListener('change', applyFilters);
        filterBtns.forEach(function (btn) { btn.addEventListener('click', function () { activeFilter = btn.dataset.filter; applyFilters(); }); });
        document.getElementById('mdResetFilters').addEventListener('click', function () { searchEl.value = ''; osEl.value = ''; activeFilter = 'all'; applyFilters(); searchEl.focus(); });
        applyFilters();
    }
    function addText(parent, cls, text) {
        var el = document.createElement('span');
        el.className = cls;
        el.textContent = text;
        parent.appendChild(el);
    }
    function trafficBytes(bytes) {
        var n = Math.max(0, Number(bytes) || 0), units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'], i = 0;
        if (!n) { return '0 GB'; }
        while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
        return parseFloat(n.toFixed(2)) + ' ' + units[i];
    }
    function updateTraffic(row, t) {
        var box = row.querySelector('[data-traffic]');
        if (!box) { return; }
        var state = t ? t.state : 'unknown';
        var labels = { unlimited: '不限流量', available: '套餐生效中', exhausted: '本月流量已用完', expired: '套餐已到期', pending: '套餐尚未生效', none: '未开通套餐', unknown: '账号信息不可用' };
        function date(text) { return (text || '').slice(0, 16); }
        var expiry = '—', expiryLabel = '套餐到期', note = '账号未关联或已删除';
        if (t) {
            note = '每月 1 号重置用量';
            if (t.unlimited) { expiry = '长期有效'; note = '管理员账号不限流量'; }
            else if (t.active_plans > 0) {
                expiry = date(t.next_expires_at || t.expires_at);
                if (t.active_plans > 1) { expiryLabel = '最近一笔到期'; note += ' · ' + t.active_plans + ' 份有效套餐，最晚结束于 ' + date(t.expires_at); }
            } else if (state === 'pending') { expiry = '尚未生效'; note = '将于 ' + date(t.starts_at) + ' 开始生效'; }
            else if (state === 'expired') { expiryLabel = '最近到期'; expiry = date(t.expired_at); note = '套餐已到期，可在套餐管理中续增额度'; }
            else { expiry = '未开通'; note = '暂无有效的服务器出口流量套餐'; }
        }
        var fields = { quota: t ? (t.unlimited ? '不限量' : trafficBytes(t.quota)) : '—', used: t ? trafficBytes(t.used) : '—', remaining: t ? (t.unlimited ? '不限量' : trafficBytes(t.remaining)) : '—', expiry: expiry, 'expiry-label': expiryLabel, note: note, month: t ? t.month + ' · 同账号设备共享' : '同账号设备共享', status: labels[state] || labels.unknown };
        Object.keys(fields).forEach(function (key) { box.querySelector('[data-traffic-field="' + key + '"]').textContent = fields[key]; });
        box.dataset.state = state;
        box.querySelector('[data-traffic-status]').className = 'pa-badge ' + (state === 'unlimited' || state === 'available' ? 'ok' : state === 'exhausted' || state === 'expired' ? 'bad' : 'warn');
        var progress = box.querySelector('[data-traffic-progress]');
        progress.hidden = !t || t.unlimited || t.quota <= 0;
        var percent = t ? Math.max(0, Math.min(100, Number(t.used_percent) || 0)) : 0;
        progress.setAttribute('aria-valuenow', percent);
        progress.setAttribute('aria-valuetext', '本月已用 ' + percent + '%');
        progress.querySelector('span').style.width = percent + '%';
        var link = box.querySelector('[data-traffic-link]');
        link.hidden = !canManageTraffic || !t || !t.user_id;
        if (canManageTraffic && t && t.user_id) { link.href = '/admin/user-exit-traffic/' + Number(t.user_id); }
        box.querySelector('[data-traffic-stale]').hidden = true;
    }
    function liveFailed() {
        liveEl.textContent = '更新失败，5 秒后重试';
        deviceRows.forEach(function (row) {
            var cell = row.querySelector('[data-latency]');
            cell.replaceChildren();
            addText(cell, 'md-sub is-bad', '暂时无法读取');
            var trafficStale = row.querySelector('[data-traffic-stale]');
            if (trafficStale) { trafficStale.hidden = false; }
        });
    }
    function refreshLive() {
        clearTimeout(liveTimer);
        if (!liveEl || liveBusy || document.hidden) { return; }
        liveBusy = true;
        refreshBtn.disabled = true;
        var abort = new AbortController();
        var timeout = setTimeout(function () { abort.abort(); }, 15000);
        fetch(liveStatusUrl, {
            method: 'POST', cache: 'no-store', signal: abort.signal,
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: new URLSearchParams({ csrf_token: csrf }).toString()
        }).then(function (r) { if (!r.ok) { throw new Error('读取失败'); } return r.json(); }).then(function (r) {
            if (!r.ok || !r.data || !Array.isArray(r.data.devices)) { throw new Error('读取失败'); }
            var online = 0, exits = 0, errors = false, seen = new Set();
            r.data.devices.forEach(function (d) {
                var row = deviceRows.get(d.node_id);
                if (!row) { return; }
                if (Object.prototype.hasOwnProperty.call(d, 'traffic')) { updateTraffic(row, d.traffic); }
                if (d.online) { online++; if (row.dataset.active === '1') { exits++; } }
                seen.add(d.node_id);
                row.dataset.online = d.online ? '1' : '0';
                row.querySelector('[data-presence]').classList.toggle('is-online', d.online);
                row.querySelector('[data-online-dot]').classList.toggle('on', d.online);
                row.querySelector('[data-online-label]').textContent = d.online ? '在线' : '离线';
                var staleNote = row.querySelector('[data-connection-stale]');
                if (staleNote) { staleNote.hidden = d.online; }
                var age = d.idle_seconds;
                row.querySelector('[data-last-seen]').textContent = age < 90 ? '刚刚' : age < 3600 ? Math.floor(age / 60) + ' 分钟前' : age < 86400 ? Math.floor(age / 3600) + ' 小时前' : d.last_seen;
                var cell = row.querySelector('[data-latency]');
                cell.replaceChildren();
                if (!d.links.length) { addText(cell, 'md-sub', d.note || (d.online ? '暂无可测出口' : '设备离线')); }
                d.links.forEach(function (link) {
                    var item = document.createElement('div');
                    item.className = 'md-latency-item';
                    var labels = { offline: '设备离线', upgrade: '请更新组网助手后测速', not_ready: '出口未就绪', pending: '等待设备测速…', stale: '测量已过期，等待上报', timeout: '超时 / 不通' };
                    if (link.state === 'stale') { errors = true; }
                    addText(item, 'md-target-name', link.name);
                    if (link.state === 'measured') {
                        var value = document.createElement('span'), unit = document.createElement('small');
                        value.className = 'md-latency-value';
                        value.textContent = link.latency_ms + ' ';
                        unit.textContent = 'ms';
                        value.appendChild(unit);
                        item.appendChild(value);
                    } else { addText(item, 'md-sub' + (link.state === 'timeout' ? ' is-bad' : ''), (link.state === 'upgrade' && d.note) || labels[link.state] || '暂无测量'); }
                    item.title = link.gateway + (link.sampled_at ? ' · 测于 ' + new Date(link.sampled_at).toLocaleTimeString('zh-CN', { hour12: false }) : '');
                    cell.appendChild(item);
                });
                if (d.upgrade_url && d.links.some(function (link) { return link.state === 'upgrade'; })) {
                    var upgrade = document.createElement('a');
                    upgrade.className = 'md-sub';
                    upgrade.href = d.upgrade_url;
                    upgrade.textContent = '下载测速更新包（1.2.1）';
                    cell.appendChild(upgrade);
                }
            });
            deviceRows.forEach(function (row, node) {
                if (!seen.has(node)) {
                    row.querySelector('[data-latency]').replaceChildren();
                    addText(row.querySelector('[data-latency]'), 'md-sub', '设备已移除，请刷新页面');
                }
            });
            document.getElementById('mdOnlineCount').textContent = online;
            document.getElementById('mdExitCount').textContent = exits;
            document.getElementById('mdFilterOnline').textContent = online;
            document.getElementById('mdFilterOffline').textContent = deviceRows.size - online;
            applyFilters();
            liveEl.textContent = (errors ? '部分设备等待新测量 · ' : '') + '更新于 ' + new Date(r.data.fetched_at).toLocaleTimeString('zh-CN', { hour12: false });
        }).catch(liveFailed).finally(function () {
            clearTimeout(timeout);
            liveBusy = false;
            refreshBtn.disabled = false;
            if (!document.hidden) { liveTimer = setTimeout(refreshLive, 5000); }
        });
    }
    if (liveEl) {
        refreshBtn.addEventListener('click', refreshLive);
        document.addEventListener('visibilitychange', function () {
            clearTimeout(liveTimer);
            if (document.hidden) { liveEl.textContent = '页面已暂停，返回后自动刷新'; }
            else { refreshLive(); }
        });
        refreshLive();
    }

    // 出口和分流方式：和网络详情页是同一份设置
    document.querySelectorAll('[data-choose]').forEach(function (sel) {
        var last = sel.value;
        sel.addEventListener('change', function () {
            sel.disabled = true;
            // 选项值是「网络:出口」，同一台出口在别的网络里的线路由网站自动设为备用
            var pick = sel.value.split(':');
            post('/user/network-exit/choose', { network_id: pick.length === 2 ? pick[0] : sel.dataset.net, member_id: sel.dataset.node, exit_id: pick.length === 2 ? pick[1] : '0' }).then(function (d) {
                if (d.ok) { location.reload(); } else { alert(d.message || '操作失败'); sel.value = last; sel.disabled = false; }
            }).catch(function () { alert('操作失败，请重试'); sel.value = last; sel.disabled = false; });
        });
    });
    document.querySelectorAll('[data-mode]').forEach(function (sel) {
        var last = sel.value;
        sel.addEventListener('change', function () {
            var items = '';
            if (sel.value === 'list') {
                items = prompt('走出口的网站或 IP 段，用空格分隔（如 chatgpt.com github.com 8.8.8.0/24）', sel.dataset.items || '');
                if (items === null) { sel.value = last; return; }
            }
            sel.disabled = true;
            post('/user/network-exit/mode', { network_id: sel.dataset.net, member_id: sel.dataset.node, mode: sel.value, items: items }).then(function (d) {
                if (d.ok) { location.reload(); } else { alert(d.message || '操作失败'); sel.value = last; sel.disabled = false; }
            }).catch(function () { alert('操作失败，请重试'); sel.value = last; sel.disabled = false; });
        });
    });

    // 远程操作：发指令后每 3 秒查一次结果
    var dlg = document.getElementById('mdDialog'), stateEl = document.getElementById('mdState'), outEl = document.getElementById('mdOut');
    var timer = null, commandGeneration = 0, reloadOnClose = false;
    dlg.addEventListener('close', function () { commandGeneration++; clearInterval(timer); if (reloadOnClose) { location.reload(); } });
    function show(text, cls, out) {
        stateEl.textContent = text;
        stateEl.className = 'md-state' + (cls ? ' ' + cls : '');
        outEl.hidden = !out;
        outEl.textContent = out || '';
    }
    document.querySelectorAll('[data-cmd]').forEach(function (btn) {
        btn.addEventListener('click', function () {
            if (btn.dataset.confirm && !confirm('确定卸载「' + btn.dataset.name + '」上的 XT组网助手？\n设备会恢复直连并退出登录，ZeroTier 保留。卸载后要用的话需要重新安装。')) { return; }
            var generation = ++commandGeneration;
            clearInterval(timer);
            document.getElementById('mdTitle').textContent = btn.textContent.trim() + ' · ' + btn.dataset.name;
            show('正在发送…', '', '');
            if (!dlg.open) { dlg.showModal(); }
            post(commandUrl, { node_id: btn.dataset.node, type: btn.dataset.cmd }).then(function (d) {
                if (generation !== commandGeneration) { return; }
                if (!d.ok) { show(d.message || '发送失败', 'is-bad', ''); return; }
                show('等待设备领取（最多 30 秒）…', '', '');
                var id = d.data.id, polling = false;
                clearInterval(timer);
                timer = setInterval(function () {
                    if (polling || generation !== commandGeneration) { return; }
                    polling = true;
                    post(commandStatusUrl, { id: id }).then(function (r) {
                        if (generation !== commandGeneration) { return; }
                        if (!r.ok) { show(r.message || '读取结果失败，稍后重试…', 'is-bad', ''); return; }
                        var c = r.data;
                        if (c.state === 'sent') { show('设备已领取，正在执行…', '', ''); }
                        if (c.state === 'done') {
                            clearInterval(timer);
                            show(c.ok ? '完成' : '失败', c.ok ? 'is-ok' : 'is-bad', c.output || '');
                            if (c.ok && btn.dataset.cmd === 'uninstall') { reloadOnClose = true; }
                        }
                    }).catch(function () {
                        if (generation === commandGeneration) { show('暂时无法读取结果，正在重试…', 'is-bad', ''); }
                    }).finally(function () { polling = false; });
                }, 3000);
            }).catch(function () { if (generation === commandGeneration) { show('发送失败，请重试', 'is-bad', ''); } });
        });
    });

    // 删除离线设备
    var delDlg = document.getElementById('mdDelDialog'), delState = document.getElementById('mdDelState'), delGo = document.getElementById('mdDelGo'), delNode = '';
    document.querySelectorAll('[data-del]').forEach(function (btn) {
        btn.addEventListener('click', function () {
            delNode = btn.dataset.del;
            document.getElementById('mdDelTitle').textContent = '删除离线设备 · ' + btn.dataset.name;
            delState.hidden = true;
            delGo.disabled = false;
            delDlg.showModal();
        });
    });
    delGo.addEventListener('click', function () {
        delGo.disabled = true;
        delState.hidden = false;
        delState.className = 'md-state';
        delState.textContent = '正在删除…';
        post(<?php echo json_encode($meshBase . '/delete', JSON_UNESCAPED_SLASHES); ?>, { node_id: delNode, deauth: document.getElementById('mdDelDeauth').checked ? '1' : '0' }).then(function (d) {
            if (!d.ok) { delState.className = 'md-state is-bad'; delState.textContent = d.message || '删除失败'; delGo.disabled = false; return; }
            var res = d.data.results || [];
            if (res.length) { alert('已删除。\n' + res.join('\n')); }
            location.reload();
        }).catch(function () { delState.className = 'md-state is-bad'; delState.textContent = '删除失败，请重试'; delGo.disabled = false; });
    });
})();
</script>

<?php include APP_DIR . ($meshUserView ? '/modules/account/views/user/layout_end.php' : '/modules/admin/views/admin/layout_end.php'); ?>
