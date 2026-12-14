<?php
$adminTitle = ($_GET['add'] ?? '') === '1' ? '添加路由器' : '路由器管理';
$adminPageHeading = $adminTitle;
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = static function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$releaseFile = dirname(APP_DIR) . '/downloads/router/manifest.json';
$latest = is_file($releaseFile) ? (json_decode(file_get_contents($releaseFile), true) ?: []) : [];
$releaseVersion = is_string($latest['version'] ?? null) && preg_match('/^[0-9]+\.[0-9]+\.[0-9]+$/D', $latest['version']) ? $latest['version'] : '1.0.4';
$pluginUrl = '/downloads/router/luci-app-kjrouter_' . $releaseVersion . '_all.ipk';
if (($_GET['add'] ?? '') === '1') {
    $isAdmin = true;
    $base = '/admin/routers';
    include APP_DIR . '/modules/admin/views/admin/partials/flash.php';
    include APP_DIR . '/modules/router/views/user/router_install.php';
    include APP_DIR . '/modules/admin/views/admin/layout_end.php';
    return;
}
$connLabels = ['OK' => ['已连接', 'ok'], 'ACCESS_DENIED' => ['待授权', 'warn'], 'REQUESTING_CONFIGURATION' => ['获取配置中', 'warn'], 'NOT_FOUND' => ['网络不存在', 'bad'], 'PORT_ERROR' => ['网卡异常', 'bad']];
$roleLabels = ['subadmin' => ['子管理员', 'violet'], 'user' => ['普通用户', ''], 'admin' => ['管理员', 'info']];
$fmtTime = function ($t) {
    $ts = $t ? strtotime((string) $t) : 0;
    if (!$ts) {
        return '';
    }
    return date('Y-m-d', $ts) === date('Y-m-d') ? '今天 ' . date('H:i', $ts) : date('Y-m-d H:i', $ts);
};

// 先算好每台设备的状态，统计和表格共用
$rows = [];
$count = ['all' => 0, 'online' => 0, 'offline' => 0, 'revoked' => 0, 'upgrade' => 0, 'pending' => 0, 'serving' => 0, 'using' => 0];
$upgradeNames = [];
foreach ($devices as $r) {
    $status = json_decode($r['status_json'], true) ?: [];
    $revoked = !empty($r['revoked_at']);
    $online = !$revoked && strtotime($r['last_seen_at'] ?? '') > time() - 90;
    $version = (string) ($status['version'] ?? '');
    $state = $revoked ? 'revoked' : ($online ? 'online' : 'offline');
    $row = [
        'r' => $r,
        'cfg' => json_decode($r['config_json'], true) ?: [],
        'status' => $status,
        'revoked' => $revoked,
        'online' => $online,
        'state' => $state,
        'version' => $version,
        'beta' => str_contains($version, '-beta'),
        'upgrade' => !$revoked && $version !== '' && !empty($latest['version']) && version_compare($latest['version'], $version, '>'),
        'synced' => (int) $r['applied_rev'] === (int) $r['config_rev'],
    ];
    $count['all']++;
    $count[$state]++;
    $count['upgrade'] += $row['upgrade'] ? 1 : 0;
    $count['pending'] += !$revoked && !$row['synced'] ? 1 : 0;
    $count['serving'] += !$revoked && !empty($routerExits[(int) $r['id']]) ? 1 : 0;
    $count['using'] += !$revoked && str_contains((string) ($status['exit_text'] ?? ''), '走出口「') ? 1 : 0;
    if ($row['upgrade'] && !$row['beta']) { $upgradeNames[] = $r['name'] . '（' . $version . '）'; }
    $rows[] = $row;
}
?>
<style>
.kr-page { display: flex; flex-direction: column; gap: 18px; }
.kr-page [hidden] { display: none !important; }
.kr-hero { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 20px 32px; padding: 22px 26px; border-radius: 16px; background: var(--admin-sidebar); color: #fff; }
.kr-hero-title { display: flex; flex-direction: column; gap: 6px; flex: 1 1 320px; min-width: 0; }
.kr-hero h1 { margin: 0; font-size: 22px; font-weight: 700; color: #fff; }
.kr-hero p { margin: 0; font-size: 13px; line-height: 1.7; color: #aeb8c8; }
.kr-stats { display: flex; flex-wrap: wrap; gap: 14px 34px; }
.kr-stat { display: flex; flex-direction: column; gap: 4px; }
.kr-stat span { font-size: 12px; color: #aeb8c8; white-space: nowrap; }
.kr-stat b { font-size: 26px; font-weight: 650; line-height: 1.2; color: #fff; font-variant-numeric: tabular-nums; }
.kr-hero-acts { display: flex; flex-wrap: wrap; gap: 8px; }
.kr-hero-acts .btn-outline { background: transparent; border-color: #2d3d5c; color: #dbe3ef; }
.kr-hero-acts .btn-outline:hover { background: var(--admin-sidebar-hover); color: #fff; }
.kr-banner { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; padding: 12px 16px; border-radius: 12px; background: var(--admin-warning-soft); color: var(--admin-warning); font-size: 13px; }
.kr-toolbar { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px; }
.kr-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(380px, 1fr)); gap: 16px; align-items: stretch; }
.kr-card { display: flex; flex-direction: column; min-width: 0; border: 1px solid var(--admin-border); border-radius: 14px; background: var(--admin-card); overflow: hidden; }
.kr-card[data-state="revoked"] { opacity: .75; }
.kr-card-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; padding: 16px 18px 10px; }
.kr-card-name { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.kr-card-name b { font-size: 16px; font-weight: 650; color: var(--admin-text); overflow-wrap: anywhere; }
.kr-sub { font-size: 12px; color: var(--admin-text-muted); overflow-wrap: anywhere; }
.kr-tags { display: flex; flex-wrap: wrap; gap: 6px; padding: 0 18px 12px; }
.kr-rows { display: flex; flex-direction: column; }
.kr-line { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 10px 18px; border-top: 1px solid var(--ad-line-soft); font-size: 13px; }
.kr-line > span:first-child { color: var(--admin-text-muted); flex: none; }
.kr-line > :last-child { text-align: right; min-width: 0; overflow-wrap: anywhere; }
.kr-ips { display: flex; flex-direction: column; align-items: flex-end; gap: 2px; font-family: var(--ad-mono); font-size: 12px; }
.kr-card-foot { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 8px; padding: 10px 18px; border-top: 1px solid var(--ad-line-soft); background: var(--ad-head-bg); margin-top: auto; }
.kr-card-foot > div { display: flex; flex-wrap: wrap; gap: 6px; }
.kr-dialog { width: min(1040px, calc(100vw - 32px)); max-height: calc(100dvh - 40px); padding: 0; border: 1px solid var(--admin-border); border-radius: 16px; background: var(--admin-card); color: var(--admin-text); }
.kr-dialog::backdrop { background: rgba(15, 23, 42, .5); }
.kr-dialog-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 18px 22px; border-bottom: 1px solid var(--admin-border); position: sticky; top: 0; background: var(--admin-card); z-index: 1; }
.kr-dialog-head h2 { margin: 0; font-size: 18px; }
.kr-close { width: 34px; height: 34px; flex: none; border: 1px solid var(--admin-border); border-radius: 8px; background: transparent; color: var(--admin-text-muted); cursor: pointer; }
.kr-detail-body { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); }
.kr-detail-body > div { padding: 20px 22px; min-width: 0; display: flex; flex-direction: column; gap: 18px; }
.kr-detail-body > div + div { border-left: 1px solid var(--admin-border); background: var(--ad-head-bg); }
.kr-sec { font-size: 13px; font-weight: 600; color: var(--ad-ink-2); margin: 0 0 8px; }
.kr-opts { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 8px; }
.kr-opt { display: flex; align-items: center; gap: 12px; margin: 0; padding: 10px 12px; border: 1px solid var(--admin-border); border-radius: 10px; background: var(--admin-card); cursor: pointer; font-weight: 400; }
.kr-opt:has(input:checked) { border-color: var(--admin-primary); box-shadow: 0 0 0 1px var(--admin-primary) inset; background: var(--admin-primary-soft); }
.kr-opt:has(input:disabled) { opacity: .55; cursor: not-allowed; }
.kr-opt input { width: 16px; height: 16px; flex: none; accent-color: var(--admin-primary); }
.kr-opt .grow { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.kr-opt .grow b { font-size: 14px; font-weight: 600; color: var(--admin-text); }
.kr-opt .grow small { font-size: 12px; color: var(--admin-text-muted); overflow-wrap: anywhere; }
.kr-conn { display: flex; flex-direction: column; gap: 2px; padding: 10px 0; border-bottom: 1px solid var(--ad-line-soft); }
.kr-conn:first-child { padding-top: 0; }
.kr-conn:last-child { border-bottom: 0; padding-bottom: 0; }
.kr-conn .ip { font-family: var(--ad-mono); font-size: 16px; font-weight: 600; color: var(--admin-text); user-select: all; }
.kr-acts { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 8px; padding: 14px 22px; border-top: 1px solid var(--admin-border); background: var(--admin-card); position: sticky; bottom: 0; }
.kr-acts > div { display: flex; flex-wrap: wrap; gap: 8px; }
.kr-device-update { padding: 14px 22px; border-top: 1px solid var(--admin-border); background: var(--admin-card); }
.kr-device-update .pa-form-row { align-items: center; }
.kr-device-update select { max-width: 100%; }
.kr-exit-item { border: 1px solid var(--admin-border); border-radius: 10px; padding: 12px; display: flex; flex-direction: column; gap: 8px; }
.kr-exit-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.kr-exit-track { display: inline-block; width: 30px; height: 18px; border-radius: 10px; background: var(--admin-text-muted); vertical-align: middle; margin-right: 6px; }
.kr-exit-track::after { content: ''; display: block; width: 14px; height: 14px; margin: 2px; border-radius: 50%; background: #fff; transition: transform .15s; }
.kr-exit-switch[aria-checked="true"] .kr-exit-track { background: var(--admin-primary); }
.kr-exit-switch[aria-checked="true"] .kr-exit-track::after { transform: translateX(12px); }
@media (max-width: 860px) {
  .kr-grid { grid-template-columns: minmax(0, 1fr); }
  .kr-detail-body { grid-template-columns: minmax(0, 1fr); }
  .kr-detail-body > div { padding: 16px; }
  .kr-detail-body > div + div { border-left: 0; border-top: 1px solid var(--admin-border); }
  .kr-acts, .kr-device-update { padding: 12px 16px; }
  .kr-hero { padding: 18px; }
}
</style>

<div class="kr-page">
    <section class="kr-hero" aria-label="路由器概况">
        <div class="kr-hero-title">
            <h1>路由器管理</h1>
            <p>QWRT 正式插件 <?php echo $h($releaseVersion); ?> · 全部账号绑定的路由器。替用户调整网络、模式和出口，配置在设备上线后自动应用。</p>
        </div>
        <div class="kr-stats">
            <div class="kr-stat"><span>路由器</span><b><?php echo $count['all'] - $count['revoked']; ?></b></div>
            <div class="kr-stat"><span>在线</span><b><?php echo $count['online']; ?></b></div>
            <div class="kr-stat"><span>做出口</span><b><?php echo $count['serving']; ?></b></div>
            <div class="kr-stat"><span>走出口</span><b><?php echo $count['using']; ?></b></div>
            <div class="kr-stat"><span>配置待应用</span><b><?php echo $count['pending']; ?></b></div>
        </div>
        <div class="kr-hero-acts">
            <a class="btn btn-outline" href="<?php echo $h($pluginUrl); ?>"><i class="bi bi-download"></i> 下载插件</a>
            <a class="btn btn-primary" href="/admin/routers?add=1"><i class="bi bi-plus-lg"></i> 添加路由器</a>
        </div>
    </section>

    <?php include APP_DIR . '/modules/admin/views/admin/partials/flash.php'; ?>

    <?php if ($upgradeNames): ?>
    <div class="kr-banner" role="status"><i class="bi bi-arrow-up-circle"></i><span><?php echo count($upgradeNames); ?> 台路由器插件可以升级到 <?php echo $h($latest['version'] ?? ''); ?>：<?php echo $h(implode('、', $upgradeNames)); ?>。在卡片上点「升级插件」，设备上线后执行。</span></div>
    <?php endif; ?>

    <div class="kr-toolbar">
        <div class="pa-seg" role="group" aria-label="按状态筛选" id="krSeg">
            <button type="button" class="on" data-f="all" aria-pressed="true">全部 <?php echo $count['all']; ?></button>
            <button type="button" data-f="online" aria-pressed="false">在线 <?php echo $count['online']; ?></button>
            <button type="button" data-f="offline" aria-pressed="false">离线 <?php echo $count['offline']; ?></button>
            <button type="button" data-f="revoked" aria-pressed="false">已解除 <?php echo $count['revoked']; ?></button>
        </div>
        <label class="pa-find"><i class="bi bi-search"></i><input type="search" id="krFind" placeholder="设备名、ZeroTier ID、账号或 IP" aria-label="搜索路由器"></label>
    </div>

    <?php if (!$rows): ?>
        <div class="pa-card"><div class="pa-empty"><b>还没有绑定的路由器</b>用户在路由器安装插件，并在「VPN → XT网络管理」登录本站账号后，设备会出现在这里。</div></div>
    <?php else: ?>
    <div class="kr-grid">
    <?php foreach ($rows as $row):
        $r = $row['r'];
        $status = $row['status'];
        $rid = (int) $r['id'];
        $available = $networks[$r['id']];
        $deviceExits = $routerExits[$rid] ?? [];
        $exitNetworks = array_column($available, null, 'network_id');
        foreach ($deviceExits as $networkId => $exit) {
            if (!isset($exitNetworks[$networkId])) {
                $exitNetworks[$networkId] = ['id' => $exit['network_db_id'], 'network_id' => $networkId, 'name' => $exit['network_name'] ?: $networkId, 'lifecycle_status' => 'deleted'];
            }
        }
        $netNames = array_column($available, 'name', 'network_id');
        $ips = [];
        foreach ($status['networks'] ?? [] as $c) {
            if (trim((string) ($c['ip'] ?? '')) !== '') {
                $ips[] = trim((string) $c['ip']);
            }
        }
        $connected = array_values(array_filter(array_map(static function ($id) use ($netNames) { return $netNames[$id] ?? null; }, $row['cfg']['networks'] ?? [])));
        $role = $roleLabels[$r['owner_role'] ?? ''] ?? null;
        $search = mb_strtolower(implode(' ', [$r['name'], $r['address'], $r['owner_name'] ?? '', $r['owner_email'] ?? '', $status['model'] ?? '', implode(' ', $ips)]));
        $exitText = (string) ($status['exit_text'] ?? '');
        $assignment = $deviceUpdates[$rid] ?? null;
        $targetVersion = $assignment['version'] ?? '';
        $updateReport = $status['device_update'] ?? [];
        $reportedState = isset($assignment['id']) && ($updateReport['id'] ?? '') === $assignment['id'] ? ($updateReport['state'] ?? '') : '';
        $testInstalled = $targetVersion !== '' && version_compare($row['version'], $targetVersion, '>=');
        $testInstalling = !$testInstalled && $row['online'] && $reportedState === 'installing';
        $supportsDeviceUpdates = ($status['device_updates'] ?? false) === true;
        $testUpdateState = match (true) {
            $testInstalled => '已安装',
            $testInstalling => '正在安装',
            $reportedState === 'failed' => '安装失败',
            !$supportsDeviceUpdates => '等待首次安装支持定向更新的插件',
            !$row['online'] => '等待设备上线',
            default => '等待设备同步',
        };
        $testReleases = preg_match('/^[0-9]+\.[0-9]+\.[0-9]+$/D', $row['version'])
            ? array_filter($deviceUpdateReleases ?? [], static fn($release) => version_compare($release['version'], $row['version'], '>'))
            : [];
        // 插件 1.1.4 起上报；低于 48MB 插件会暂停在线升级
        $memTotal = (int) ($status['memory']['total_kb'] ?? 0);
        $memFree = (int) ($status['memory']['available_kb'] ?? 0);
        $memLow = $memTotal > 0 && $memFree < 49152;
        $memText = $memTotal > 0 ? round($memFree / 1024) . ' MB / ' . round($memTotal / 1024) . ' MB（' . round($memFree * 100 / $memTotal) . '%）' : '';
    ?>
        <article class="kr-card kr-row" id="router-<?php echo $rid; ?>" data-state="<?php echo $row['state']; ?>" data-q="<?php echo $h($search); ?>" aria-labelledby="kr-name-<?php echo $rid; ?>">
            <div class="kr-card-head">
                <div class="kr-card-name">
                    <b id="kr-name-<?php echo $rid; ?>"><?php echo $h($r['name']); ?></b>
                    <span class="kr-sub"><span class="pa-mono"><?php echo $h($r['address']); ?></span> · <?php echo $h($status['model'] ?? '等待设备上报'); ?></span>
                    <span class="kr-sub">
                        <?php if (!empty($r['owner_name'])): ?><a href="/admin/edit-user/<?php echo (int) $r['user_id']; ?>"><?php echo $h($r['owner_name']); ?></a><?php if ($role && $role[1]): ?> <span class="pa-badge <?php echo $role[1]; ?>"><?php echo $role[0]; ?></span><?php endif; ?>
                        <?php else: ?>账号 #<?php echo (int) $r['user_id']; ?> 已删除<?php endif; ?>
                    </span>
                </div>
                <?php if ($row['revoked']): ?><span class="pa-badge bad">已解除绑定</span>
                <?php elseif ($row['online']): ?><span class="pa-badge ok"><span class="pa-dot"></span> 在线</span>
                <?php else: ?><span class="pa-badge"><span class="pa-dot off"></span> 离线</span><?php endif; ?>
            </div>
            <div class="kr-tags">
                <?php if ($exitText !== ''): ?><span class="pa-badge <?php echo str_contains($exitText, '走出口「') ? 'info' : 'warn'; ?>"><?php echo $h($exitText); ?></span><?php endif; ?>
                <?php foreach ($connected as $name): ?><span class="pa-badge"><?php echo $h($name); ?></span><?php endforeach; ?>
                <?php if (!$row['revoked'] && !$row['synced']): ?><span class="pa-badge warn">配置等待应用</span><?php endif; ?>
                <?php if ($row['beta']): ?><span class="pa-badge warn">测试版，需手动安装</span><?php elseif ($row['upgrade']): ?><span class="pa-badge warn">可升级</span><?php endif; ?>
            </div>
            <div class="kr-rows">
                <div class="kr-line"><span>工作模式</span><span><?php echo ($row['cfg']['mode'] ?? 'main') === 'bypass' ? '旁路由' : '主路由'; ?></span></div>
                <div class="kr-line"><span>走别的出口时</span><span><?php echo ($row['cfg']['exit_mode'] ?? 'smart') === 'all' ? '全部走出口' : '智能分流'; ?></span></div>
                <div class="kr-line"><span>作为出口</span><span id="kr-exit-summary-<?php echo $rid; ?>" class="pa-badge<?php echo $deviceExits ? ' info' : ''; ?>"><?php echo $deviceExits ? '已开启 ' . count($deviceExits) . ' 个网络' : '未开启'; ?></span></div>
                <div class="kr-line"><span>ZeroTier IP</span><?php if ($ips): ?><span class="kr-ips"><?php foreach ($ips as $ip): ?><span><?php echo $h($ip); ?></span><?php endforeach; ?></span><?php else: ?><span class="no-data">—</span><?php endif; ?></div>
                <div class="kr-line"><span>剩余内存</span><?php if ($memText !== ''): ?><span class="pa-mono"<?php echo $memLow ? ' style="color:var(--admin-warning)" title="低于 48MB，插件会暂停在线升级"' : ''; ?>><?php echo $h($memText); ?></span><?php else: ?><span class="no-data" title="插件 1.1.4 起上报">—</span><?php endif; ?></div>
                <div class="kr-line"><span>插件 · 最近同步</span><span><span class="pa-mono"><?php echo $h($row['version'] ?: '未知'); ?></span> · <?php echo $r['last_seen_at'] ? $h($fmtTime($r['last_seen_at'])) : '尚未同步'; ?></span></div>
            </div>
            <div class="kr-card-foot">
                <div>
                    <?php if (!$row['revoked']): ?><a class="btn btn-sm btn-outline" href="/router-console/<?php echo $rid; ?>/cgi-bin/luci/" target="_blank" rel="noopener" title="<?php echo $row['online'] ? '打开路由器 LuCI 后台' : '设备离线时无法打开后台'; ?>">后台</a><?php endif; ?>
                    <?php if ($row['upgrade'] && !$row['beta']): ?><button class="btn btn-sm btn-outline" form="kr-form-<?php echo $rid; ?>" name="action" value="update" onclick="return confirm('升级到 <?php echo $h($latest['version'] ?? ''); ?>？升级期间连接可能短暂中断。')"><i class="bi bi-arrow-up-circle"></i> 升级插件</button><?php endif; ?>
                </div>
                <button type="button" class="btn btn-sm btn-primary kr-toggle" aria-expanded="false" aria-controls="kr-detail-<?php echo $rid; ?>"><i class="bi bi-sliders"></i> 设置</button>
            </div>
        </article>
        <dialog class="kr-dialog kr-detail" id="kr-detail-<?php echo $rid; ?>" aria-labelledby="kr-dlg-title-<?php echo $rid; ?>">
            <form method="post" action="/admin/routers/save" id="kr-form-<?php echo $rid; ?>">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="id" value="<?php echo $rid; ?>">
                <div class="kr-dialog-head">
                    <div><h2 id="kr-dlg-title-<?php echo $rid; ?>"><?php echo $h($r['name']); ?> · 设置</h2><span class="kr-sub"><span class="pa-mono"><?php echo $h($r['address']); ?></span> · 账号 <?php echo $h($r['owner_name'] ?? ('#' . (int) $r['user_id'])); ?></span></div>
                    <button type="button" class="kr-close" data-close aria-label="关闭"><i class="bi bi-x-lg"></i></button>
                </div>
                <div class="kr-detail-body">
                    <div>
                        <fieldset style="margin:0;padding:0;border:0"<?php echo $row['revoked'] ? ' disabled' : ''; ?>>
                            <legend class="kr-sec" style="float:none;width:auto;padding:0">连接的网络 <span class="pa-muted" style="font-weight:400">（该账号拥有或获分配的网络）</span></legend>
                            <?php if ($available): ?>
                            <div class="kr-opts">
                                <?php foreach ($available as $n): $active = \App\Services\RouterService::active($n); ?>
                                <label class="kr-opt">
                                    <input type="checkbox" name="networks[]" value="<?php echo $h($n['network_id']); ?>" <?php echo in_array($n['network_id'], $row['cfg']['networks'] ?? [], true) && $active ? 'checked' : ''; ?> <?php echo $active ? '' : 'disabled'; ?>>
                                    <span class="grow"><b><?php echo $h($n['name']); ?></b><small class="pa-mono"><?php echo $h($n['network_id']); ?></small></span>
                                    <?php if (!$active): ?><span class="pa-badge bad">已失效</span>
                                    <?php elseif (empty($n['expiry_date'])): ?><span class="pa-badge ok">长期</span>
                                    <?php else: ?><span class="pa-badge">至 <?php echo $h(substr($n['expiry_date'], 0, 10)); ?></span><?php endif; ?>
                                </label>
                                <?php endforeach; ?>
                            </div>
                            <?php else: ?>
                            <div class="pa-note warn">该账号暂无拥有或获分配的网络。</div>
                            <?php endif; ?>
                        </fieldset>
                        <fieldset style="margin:0;padding:0;border:0"<?php echo $row['revoked'] ? ' disabled' : ''; ?>>
                            <legend class="kr-sec" style="float:none;width:auto;padding:0">工作模式</legend>
                            <div class="kr-opts">
                                <label class="kr-opt"><input type="radio" name="mode" value="main" <?php echo ($row['cfg']['mode'] ?? 'main') !== 'bypass' ? 'checked' : ''; ?>><span class="grow"><b>主路由</b><small>终端经本路由器访问所选网络</small></span></label>
                                <label class="kr-opt"><input type="radio" name="mode" value="bypass" <?php echo ($row['cfg']['mode'] ?? '') === 'bypass' ? 'checked' : ''; ?>><span class="grow"><b>旁路由</b><small>需在主路由加静态路由或改终端网关</small></span></label>
                            </div>
                            <p class="help-text" style="margin:6px 0 0">两种模式都不会修改现有 DHCP、WAN 或 LAN 地址。</p>
                        </fieldset>
                        <fieldset style="margin:0;padding:0;border:0"<?php echo $row['revoked'] ? ' disabled' : ''; ?>>
                            <legend class="kr-sec" style="float:none;width:auto;padding:0">通过其他出口上网时</legend>
                            <div class="kr-opts">
                                <label class="kr-opt"><input type="radio" name="exit_mode" value="smart" <?php echo ($row['cfg']['exit_mode'] ?? 'smart') !== 'all' ? 'checked' : ''; ?>><span class="grow"><b>智能分流</b><small>国内直连，国外经出口；国外域名由出口解析</small></span></label>
                                <label class="kr-opt"><input type="radio" name="exit_mode" value="all" <?php echo ($row['cfg']['exit_mode'] ?? '') === 'all' ? 'checked' : ''; ?>><span class="grow"><b>全部走出口</b><small>局域网所有上网流量都从出口出去</small></span></label>
                            </div>
                            <p class="help-text" style="margin:6px 0 0">在组网助手或网络详情的「出口」列给这台路由器选出口（如首尔）后，插件按这里的方式自动设置；出口连不上会自动恢复直连。<?php if ($exitText !== ''): ?> 当前：<b><?php echo $h($exitText); ?></b><?php endif; ?></p>
                        </fieldset>
                        <div>
                            <p class="kr-sec">作为出口</p>
                            <p class="help-text" style="margin:0 0 8px">开启后，同一网络的组网助手可选择这台路由器作为上网出口。开关立即保存；关闭后，使用该出口的设备恢复直连。</p>
                            <div class="kr-opts">
                            <?php foreach ($exitNetworks as $n):
                                $exit = $deviceExits[$n['network_id']] ?? null;
                                $connectedNet = in_array($n['network_id'], $row['cfg']['networks'] ?? [], true);
                                $supported = preg_match('/^\d+\.\d+\.\d+$/D', $row['version']) && version_compare($row['version'], '1.0.7', '>=');
                                $enableReason = '';
                                if (!\App\Services\RouterService::active($n)) { $enableReason = '网络已失效'; }
                                elseif (!$connectedNet) { $enableReason = '请先勾选该网络并保存连接设置'; }
                                elseif (!$supported) { $enableReason = '请先升级路由器插件至 1.0.7 或更新版本'; }
                                $reason = $exit ? '' : $enableReason;
                                $disabled = $row['revoked'] || empty($n['id']) || $reason !== '';
                                $exitState = $exit ? (['active' => '已生效', 'error' => '异常'][$exit['state']] ?? '等待路由器生效') : '未开启';
                            ?>
                                <div class="kr-exit-item">
                                    <div class="kr-exit-head">
                                        <b style="font-size:14px"><?php echo $h($n['name']); ?></b>
                                        <button type="button" class="btn btn-sm btn-outline kr-exit-switch" role="switch" aria-checked="<?php echo $exit ? 'true' : 'false'; ?>" aria-label="<?php echo $h($n['name'] . '：路由器作为出口'); ?>" data-router-id="<?php echo $rid; ?>" data-network-id="<?php echo (int) $n['id']; ?>" data-member-id="<?php echo $h($r['address']); ?>" data-enable-reason="<?php echo $h($enableReason); ?>"<?php echo $disabled ? ' disabled' : ''; ?>><span class="kr-exit-track" aria-hidden="true"></span><span class="kr-exit-label"><?php echo $exit ? '已开启' : '开启出口'; ?></span></button>
                                    </div>
                                    <span class="pa-sub pa-mono"><?php echo $h($n['network_id']); ?></span>
                                    <span class="pa-sub kr-exit-status" role="status" aria-live="polite"><?php echo $h($reason !== '' ? $reason : $exitState . (!empty($exit['message']) ? '：' . $exit['message'] : '')); ?></span>
                                </div>
                            <?php endforeach; ?>
                            </div>
                            <?php if (!$exitNetworks): ?><p class="pa-note warn" style="margin:0">请先为该账号分配网络，并让路由器连接网络后再开启出口。</p><?php endif; ?>
                        </div>
                    </div>
                    <div>
                        <div>
                            <p class="kr-sec">ZeroTier 连接<?php echo $row['online'] ? '' : '<span class="pa-muted" style="font-weight:400">（最近上报）</span>'; ?></p>
                            <?php if (!empty($status['networks'])): ?>
                            <?php foreach ($status['networks'] as $c):
                                $label = $connLabels[$c['status']] ?? [$c['status'], ''];
                                $fwd = $c['forwarding'] ?? '';
                                $ip = trim((string) ($c['ip'] ?? ''));
                            ?>
                            <div class="kr-conn">
                                <div style="display:flex;justify-content:space-between;gap:8px;font-size:13px"><b style="font-weight:600"><?php echo $h($netNames[$c['id']] ?? $c['id']); ?></b><span class="pa-badge <?php echo $label[1]; ?>"><?php echo $h($label[0]); ?></span></div>
                                <span class="ip"<?php echo $ip === '' ? ' style="font-size:13px;font-weight:400;color:var(--admin-text-muted)"' : ''; ?>><?php echo $h($ip !== '' ? $ip : '尚未分配 IP'); ?></span>
                                <span class="pa-sub pa-mono"><?php echo $h($c['id']); ?></span>
                                <?php if (in_array($fwd, ['paused', 'error', 'partial'], true)): ?>
                                <span class="pa-sub" style="color:var(--admin-warning)"><?php echo $fwd === 'partial' ? '部分路由已忽略：' : '转发已暂停：'; ?><?php echo $h($c['reason'] ?? '请检查冲突详情'); ?></span>
                                <?php endif; ?>
                            </div>
                            <?php endforeach; ?>
                            <?php else: ?>
                            <p class="pa-muted" style="margin:0;font-size:13px">尚未上报 IP。设备加入网络并取得地址后显示。</p>
                            <?php endif; ?>
                        </div>
                        <div class="pa-kvs">
                            <div><span>账号 ID</span><span class="pa-mono">#<?php echo (int) $r['user_id']; ?></span></div>
                            <div><span>最近同步</span><span class="pa-mono"><?php echo $h($r['last_seen_at'] ?: '尚未同步'); ?></span></div>
                            <div><span>配置版本</span><span class="pa-mono"><?php echo (int) $r['applied_rev']; ?> / <?php echo (int) $r['config_rev']; ?></span></div>
                            <?php if ($memText !== ''): ?><div><span>剩余内存</span><span class="pa-mono"<?php echo $memLow ? ' style="color:var(--admin-warning)"' : ''; ?>><?php echo $h($memText); ?><?php echo $memLow ? ' 偏低，暂不能升级' : ''; ?></span></div><?php endif; ?>
                            <?php if (!empty($status['ai_health']['summary'])): ?><div><span>AI 自检</span><span><?php echo $h($status['ai_health']['summary']); ?></span></div><?php endif; ?>
                            <?php if (!empty($status['update_state'])): ?><div><span>升级状态</span><span><?php echo $h($status['update_state']); ?></span></div><?php endif; ?>
                            <?php if ($targetVersion !== '' && !$row['revoked']): ?>
                            <div><span>定向测试更新</span><span><?php echo $h($targetVersion . ' · ' . $testUpdateState); ?><?php if (!empty($assignment['queued_at'])): ?><small class="pa-sub"> · <?php echo $h($fmtTime($assignment['queued_at'])); ?></small><?php endif; ?></span></div>
                            <?php if (!$testInstalled && $reportedState === 'failed' && !empty($updateReport['message'])): ?><div><span>失败原因</span><span><?php echo $h($updateReport['message']); ?></span></div><?php endif; ?>
                            <?php endif; ?>
                            <?php if ($row['revoked']): ?><div><span>解除时间</span><span class="pa-mono"><?php echo $h($r['revoked_at']); ?></span></div><?php endif; ?>
                        </div>
                        <?php if (!empty($status['message'])): ?><div class="pa-note"><?php echo $h($status['message']); ?></div><?php endif; ?>
                        <?php if ($row['beta']): ?><div class="pa-note warn">当前测试版需下载正式插件，在路由器「系统 → 软件包」上传安装一次；之后支持正式版在线升级。</div><?php endif; ?>
                    </div>
                </div>
                <div class="kr-acts">
                    <div>
                        <?php if(version_compare($row['version'],'1.1.12','>=')): ?><button class="btn btn-sm btn-outline" name="action" value="ai_check" <?php echo !$row['online']||$row['revoked']?'disabled':''; ?>>AI 自检与修复</button><?php endif; ?>
                        <button class="btn btn-sm btn-primary" name="action" value="save" <?php echo $row['revoked'] ? 'disabled' : ''; ?>>保存连接设置</button>
                        <button class="btn btn-sm btn-outline" name="action" value="update" <?php echo $row['revoked'] ? 'disabled' : ''; ?> onclick="return confirm('检查并升级到兼容的新正式版？升级期间连接可能短暂中断。')"><i class="bi bi-arrow-up-circle"></i> 检查并升级插件</button>
                    </div>
                    <div>
                        <button class="btn btn-sm btn-ghost-danger" name="action" value="revoke" onclick="return confirm('解除该设备登录并撤销其连接授权？')"><i class="bi bi-x-circle"></i> 解除设备登录</button>
                    </div>
                </div>
            </form>
            <?php if (!$row['revoked'] && !$testInstalling && ($testReleases || ($targetVersion !== '' && !$testInstalled))): ?>
            <form class="kr-device-update" method="post" action="/admin/routers/save" aria-label="为这台路由器下发测试更新">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="id" value="<?php echo $rid; ?>">
                <div class="pa-form-row">
                    <?php if ($testReleases): ?>
                    <label for="kr-test-version-<?php echo $rid; ?>">测试版本</label>
                    <select class="form-select" id="kr-test-version-<?php echo $rid; ?>" name="version">
                        <?php foreach ($testReleases as $release): ?>
                        <option value="<?php echo $h($release['version']); ?>"<?php echo $release['version'] === $targetVersion ? ' selected' : ''; ?>><?php echo $h($release['version'] . (!empty($release['notes']) ? ' · ' . $release['notes'] : '')); ?></option>
                        <?php endforeach; ?>
                    </select>
                    <button class="btn btn-sm btn-outline" name="action" value="device_update" onclick="return confirm('为这台路由器下发测试更新？安装时连接可能短暂中断。')">下发测试更新</button>
                    <?php endif; ?>
                    <?php if ($targetVersion !== '' && !$testInstalled): ?><button class="btn btn-sm btn-outline" name="action" value="device_update_cancel">取消测试更新</button><?php endif; ?>
                </div>
                <?php if (!$supportsDeviceUpdates && $testReleases && $targetVersion === ''): ?><p class="pa-sub">首次需要手动安装支持定向更新的插件，之后设备会自动领取分配的测试版。</p><?php endif; ?>
            </form>
            <?php endif; ?>
        </dialog>
    <?php endforeach; ?>
    </div>
    <div class="pa-card" id="krNone" hidden><div class="pa-empty"><b>没有符合条件的设备</b>换个筛选条件或搜索词试试。</div></div>
    <?php endif; ?>

    <p class="help-text" style="margin:0">添加设备：用户在路由器安装正式插件，在「VPN → XT网络管理」登录本站账号即可。适配京东云 AX1800 Pro / QWRT R24.5.1，固件源需提供 Python 3、ZeroTier 等依赖，请勿强制忽略依赖安装。</p>
</div>

<script>
(function () {
    var filter = 'all';
    var find = document.getElementById('krFind');
    var none = document.getElementById('krNone');
    var rows = document.querySelectorAll('.kr-row');
    function apply() {
        var q = (find ? find.value : '').trim().toLowerCase();
        var shown = 0;
        rows.forEach(function (row) {
            var ok = (filter === 'all' || row.dataset.state === filter) && (!q || row.dataset.q.indexOf(q) !== -1);
            row.hidden = !ok;
            shown += ok ? 1 : 0;
        });
        if (none) none.hidden = shown > 0 || rows.length === 0;
    }
    document.querySelectorAll('#krSeg button').forEach(function (b) {
        b.addEventListener('click', function () {
            filter = b.dataset.f;
            document.querySelectorAll('#krSeg button').forEach(function (x) {
                x.classList.toggle('on', x === b);
                x.setAttribute('aria-pressed', x === b ? 'true' : 'false');
            });
            apply();
        });
    });
    if (find) find.addEventListener('input', apply);
    // 设置在弹窗里：打开时标记按钮展开，关闭后焦点回到按钮
    function open(btn) {
        var dlg = document.getElementById(btn.getAttribute('aria-controls'));
        if (!dlg || dlg.open) return;
        btn.setAttribute('aria-expanded', 'true');
        dlg.showModal();
        dlg.addEventListener('close', function () { btn.setAttribute('aria-expanded', 'false'); btn.focus(); }, { once: true });
    }
    document.querySelectorAll('.kr-toggle').forEach(function (btn) {
        btn.addEventListener('click', function () { open(btn); });
    });
    document.querySelectorAll('.kr-dialog [data-close]').forEach(function (btn) {
        btn.addEventListener('click', function () { btn.closest('dialog').close(); });
    });
    document.querySelectorAll('.kr-exit-switch').forEach(function (btn) {
        btn.addEventListener('click', function () {
            if (btn.disabled) return;
            var enabled = btn.getAttribute('aria-checked') !== 'true';
            var form = btn.closest('form');
            var status = btn.closest('.kr-exit-item').querySelector('.kr-exit-status');
            var body = new URLSearchParams({
                csrf_token: form.querySelector('[name="csrf_token"]').value,
                network_id: btn.dataset.networkId,
                member_id: btn.dataset.memberId,
                enabled: enabled ? '1' : '0'
            });
            btn.disabled = true;
            status.textContent = '正在保存…';
            fetch('/admin/network-exit/mark', { method: 'POST', credentials: 'same-origin', body: body })
                .then(function (response) { return response.json(); })
                .then(function (result) {
                    if (!result.ok) throw new Error(result.message || '保存失败，请重试');
                    btn.setAttribute('aria-checked', enabled ? 'true' : 'false');
                    btn.querySelector('.kr-exit-label').textContent = enabled ? '已开启' : '开启出口';
                    status.textContent = enabled ? '等待路由器生效；同网络的组网助手刷新后可选择此出口' : '已关闭' + (btn.dataset.enableReason ? '；' + btn.dataset.enableReason : '');
                    var count = form.querySelectorAll('.kr-exit-switch[aria-checked="true"]').length;
                    var summary = document.getElementById('kr-exit-summary-' + btn.dataset.routerId);
                    summary.textContent = count ? '已开启 ' + count + ' 个网络' : '未开启';
                    summary.classList.toggle('info', count > 0);
                })
                .catch(function (error) { status.textContent = error.message || '保存失败，请刷新页面确认后重试'; })
                .finally(function () { btn.disabled = btn.getAttribute('aria-checked') !== 'true' && !!btn.dataset.enableReason; });
        });
    });
    // 保存后跳回来时定位到刚操作的设备
    var target = /^#router-\d+$/.test(location.hash) ? document.getElementById(location.hash.slice(1)) : null;
    if (target) {
        target.scrollIntoView({ block: 'center' });
    }
})();
</script>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
