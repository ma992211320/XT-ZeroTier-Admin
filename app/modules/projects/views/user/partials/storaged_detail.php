<?php
/**
 * 一台储存端的详情：头部、用户端、共享、项目（后台和用户中心共用）。
 * @var array  $sd         StoragedAcl::pageData + license
 * @var string $sdBase     /admin/storaged-members 或 /user/storaged-members
 * @var string $sdRole     admin|owner|deputy
 * @var string $sdTitle    标题
 * @var array  $sdExtra    额外标签页 [key => [label, html]]，html 为 null 时按标签加载页面
 * @var string $csrfToken
 */
use App\Helpers\StoragedAcl;

$h = function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES); };
$lic = $sd['license'] ?? [];
$licId = (int) ($lic['id'] ?? 0);
$startupState = (string) ($lic['startup_state'] ?? '');
$hasStartupStatus = in_array($startupState, ['failed', 'running', 'recovered'], true);
$shares = $sd['shares'] ?? [];
$devices = $sd['devices'] ?? [];
$projects = $sd['projects'] ?? [];
$deputies = array_flip($sd['deputies'] ?? []);
$ownerAcc = (int) ($sd['owner_account'] ?? 0);
$webShares = !empty($sd['web_shares']);
$synced = !empty($sd['synced']);
$syncedTs = strtotime((string) ($sd['acl_synced_at'] ?? $lic['acl_synced_at'] ?? '')) ?: 0;
$startupTs = strtotime((string) ($lic['startup_reported_at'] ?? '')) ?: 0;
// 启动失败可能紧跟上一次心跳，不能在两分钟窗口里继续显示在线。
// 更晚的真实同步又能覆盖旧失败，兼容降级后不认识此上报接口的储存端。
$startupFailed = $startupState === 'failed' && ($syncedTs <= 0 || ($startupTs > 0 && $startupTs >= $syncedTs));
$offline = !empty($sd['offline']) || $startupFailed;
$online = $synced && !$offline;
$sdExtra = $sdExtra ?? [];
$sv = (string) ($sd['storage_version'] ?? $lic['storage_version'] ?? '');
$svText = $sv === '' ? '未知' : (preg_match('/^CS/', $sv) ? $sv . '（测试版）' : 'v' . $sv);
$fmtTime = function ($t) {
    $ts = $t ? strtotime((string) $t) : 0;
    if (!$ts) {
        return '从未';
    }
    return date('Y-m-d', $ts) === date('Y-m-d') ? '今天 ' . date('H:i:s', $ts) : date('m-d H:i', $ts);
};
$statusLabels = ['upgrade' => '请升级储存端', 'offline' => '专机离线', 'queued' => '执行中', 'pending' => '待批准', 'approved' => '已生效', 'revoked' => '已取消', 'suspended' => '已冻结'];
$statusClass = ['upgrade' => 'bad', 'offline' => 'bad', 'queued' => 'info', 'pending' => 'warn', 'approved' => 'ok', 'revoked' => '', 'suspended' => 'warn'];
$counts = ['all' => count($devices), 'online' => 0, 'pending' => 0, 'approved' => 0, 'other' => 0];
// 用户端在不在线：储存端在线、且该设备最近 3 分钟访问过储存端
$devOnline = function ($d) use ($online) {
    $ts = !empty($d['last_seen_at']) ? (strtotime((string) $d['last_seen_at']) ?: 0) : 0;
    return $online && $ts > 0 && time() - $ts <= StoragedAcl::DEVICE_ONLINE_SECONDS;
};
foreach ($devices as $d) {
    $o = (string) ($d['status'] ?? '');
    $counts[$o === 'pending' ? 'pending' : ($o === 'approved' ? 'approved' : 'other')]++;
    if ($devOnline($d)) {
        $counts['online']++;
    }
}
$shareName = [];
foreach ($shares as $sh) {
    $shareName[(string) $sh['share_id']] = (string) $sh['name'];
}
$canDeputy = $sdRole !== 'deputy' && $webShares;
$upgradeNote = '储存端升级到 ' . StoragedAcl::WEB_SHARES_VERSION . '（测试版 CS' . StoragedAcl::WEB_SHARES_BETA . '）或更高后，可以在这里改共享和项目，操作也会秒级生效。';
?>
<div class="sd-card sd-root" data-sd data-sd-license="<?php echo $licId; ?>" data-sd-base="<?php echo $h($sdBase); ?>" data-sd-csrf="<?php echo $h($csrfToken); ?>">
    <div class="sd-top">
        <h2>
            <?php echo $h($sdTitle); ?>
            <?php if ($startupFailed): ?><span class="sd-badge bad">启动失败</span>
            <?php elseif (!$synced && $hasStartupStatus): ?><span class="sd-badge">等待首次同步</span>
            <?php elseif (!$synced): ?><span class="sd-badge bad">请升级储存端</span>
            <?php elseif ($offline): ?><span class="sd-badge"><span class="sd-dot"></span>专机离线</span>
            <?php else: ?><span class="sd-badge ok"><span class="sd-dot"></span>在线</span>
                <?php if (!empty($sd['realtime'])): ?><span class="sd-badge info" title="储存端和网站保持着连接，网站上的操作几秒内生效"><i class="bi bi-lightning-charge"></i>实时</span><?php endif; ?>
            <?php endif; ?>
            <?php if ($sdRole === 'deputy'): ?><span class="sd-badge">你是副管理员</span><?php endif; ?>
        </h2>
        <div class="sd-row">
            <span>版本 <b class="sd-mono"><?php echo $h($svText); ?></b></span>
            <?php if ($sdRole !== 'deputy'): ?>
            <form method="post" action="<?php echo $h($sdBase . '/remote-update'); ?>" style="margin:0" onsubmit="return confirm('让储存端立即检查并安装新版本？更新时服务会重启，正在传的文件会中断（有上传进行中时储存端会自动推后）。');">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <input type="hidden" name="license_id" value="<?php echo $licId; ?>">
                <button type="submit" class="sd-btn sm"<?php echo $online ? '' : ' disabled title="储存端在线时才能远程更新"'; ?>>远程更新</button>
            </form>
            <?php endif; ?>
        </div>
    </div>
    <div class="sd-meta">
        <span>绑定电脑 <b class="sd-mono"><?php echo $h(($lic['machine_name'] ?? '') !== '' ? $lic['machine_name'] : '未知'); ?></b></span>
        <span>最近同步 <b><?php echo $h($fmtTime($sd['acl_synced_at'] ?? '')); ?></b></span>
        <?php if (!empty($lic['expires_at'])): ?><span>使用权到 <b><?php echo $h(substr((string) $lic['expires_at'], 0, 10)); ?></b></span><?php endif; ?>
        <?php if (!empty($lic['email'])): ?><span>机主 <b><?php echo $h(trim(($lic['username'] ?? '') . ' ' . $lic['email'])); ?></b></span><?php endif; ?>
        <?php if (!empty($sd['update_pending'])): ?><span>已发出远程更新，等储存端接收</span>
        <?php elseif (($sd['update_note'] ?? '') !== ''): ?><span>远程更新：<?php echo $h($sd['update_note']); ?></span><?php endif; ?>
    </div>

    <?php if ($sdRole !== 'deputy' && $hasStartupStatus):
        $startupLabels = ['failed' => $startupFailed ? '服务启动失败' : '最近启动失败（此后已有同步）', 'running' => '最近启动成功', 'recovered' => '已自动修复并启动'];
        $startupStages = ['bootstrap' => '读取配置', 'database' => '打开项目库', 'license' => '验证授权', 'listen' => '启动服务'];
    ?>
    <div class="sd-panel">
        <p class="sd-note <?php echo $startupFailed ? 'bad' : ''; ?>" style="margin:0;white-space:pre-wrap;overflow-wrap:anywhere"><b><?php echo $h($startupLabels[$startupState]); ?></b><?php if (!empty($lic['startup_reported_at'])): ?> · <?php echo $h($fmtTime($lic['startup_reported_at'])); ?><?php endif; ?><?php if (!empty($lic['startup_stage'])): ?> · <?php echo $h($startupStages[$lic['startup_stage']] ?? $lic['startup_stage']); ?><?php endif; ?><?php if (($lic['startup_reason'] ?? '') !== ''): ?><br><?php echo $h($lic['startup_reason']); ?><?php endif; ?></p>
    </div>
    <?php endif; ?>

    <div class="sd-tabs" role="tablist">
        <button type="button" data-sd-tab="members" class="is-on">用户端<?php if ($counts['pending']): ?> <span class="sd-badge warn"><?php echo $counts['pending']; ?></span><?php endif; ?></button>
        <button type="button" data-sd-tab="shares">共享 <span class="sd-badge"><?php echo count($shares); ?></span></button>
        <button type="button" data-sd-tab="projects">项目 <span class="sd-badge"><?php echo count($projects); ?></span></button>
        <?php foreach ($sdExtra as $key => $tab): ?>
        <button type="button" data-sd-tab="<?php echo $h($key); ?>"<?php echo $tab[1] === null ? ' data-sd-load' : ''; ?>><?php echo $tab[0]; ?></button>
        <?php endforeach; ?>
    </div>

    <?php if (!$synced): ?>
    <div class="sd-panel"><p class="sd-note <?php echo $startupState === 'failed' ? 'bad' : ''; ?>" style="margin:0"><?php if ($startupState === 'failed'): ?>服务尚未完成首次启动，最近失败原因见上方。服务恢复并同步后，用户端、共享和项目会自动显示。<?php elseif ($hasStartupStatus): ?>服务已上报启动结果，正在等待首次用户端、共享和项目同步。<?php else: ?>专机还没把用户端名单报到本站。请把储存端升级到 1.0.51 或更高，并确认 Windows 服务正在运行、能访问本站。<?php endif; ?></p></div>
    <?php else: ?>

    <!-- 用户端 -->
    <div class="sd-panel" data-sd-panel="members">
        <?php if ($startupFailed): ?><p class="sd-note warn">服务启动失败。这里的操作会排队，储存端恢复后执行。</p>
        <?php elseif ($offline): ?><p class="sd-note warn">专机超过约 2 分钟没同步（最近一次 <?php echo $h($sd['acl_synced_at']); ?>）。这里的操作会排队，储存端恢复后执行。</p>
        <?php elseif (!$webShares): ?><p class="sd-note">操作会在储存端下次同步时生效（约 15 秒）。<?php echo $h($upgradeNote); ?></p><?php endif; ?>
        <?php if (!$devices): ?>
            <div class="sd-empty">暂无用户端申请。用户端连上储存端后会出现在这里。</div>
        <?php else: ?>
        <div class="sd-chips" data-sd-filter>
            <button type="button" class="sd-chip is-on" data-f="all">全部 <?php echo $counts['all']; ?></button>
            <button type="button" class="sd-chip" data-f="online">在线 <?php echo $counts['online']; ?></button>
            <button type="button" class="sd-chip" data-f="pending">待批准 <?php echo $counts['pending']; ?></button>
            <button type="button" class="sd-chip" data-f="approved">已生效 <?php echo $counts['approved']; ?></button>
            <button type="button" class="sd-chip" data-f="other">已取消 / 冻结 <?php echo $counts['other']; ?></button>
        </div>
        <div class="sd-scroll">
        <table class="sd-t">
            <thead><tr><th>用户</th><th>电脑 / IP</th><th>用户端</th><th>在线</th><th>状态</th><th></th></tr></thead>
            <tbody>
            <?php foreach ($devices as $d):
                $did = (string) ($d['device_id'] ?? '');
                $ui = (string) ($d['ui_status'] ?? '');
                $obs = (string) ($d['status'] ?? '');
                $grp = $obs === 'pending' ? 'pending' : ($obs === 'approved' ? 'approved' : 'other');
                $perms = is_array($d['perms'] ?? null) ? $d['perms'] : [];
                $acc = (int) ($d['account_id'] ?? 0);
                $isOwner = $acc > 0 && $acc === $ownerAcc;
                $isDeputy = $acc > 0 && isset($deputies[$acc]);
                $cv = (string) ($d['client_version'] ?? '');
                $editable = in_array($obs, ['pending', 'approved'], true) && $shares;
                $open = $obs === 'pending';
                $isOn = $devOnline($d);
            ?>
            <tr data-grp="<?php echo $grp; ?>" data-on="<?php echo $isOn ? '1' : '0'; ?>" class="<?php echo $open ? 'sd-open' : ''; ?>">
                <td>
                    <b><?php echo $h($d['display_name'] ?? ''); ?></b>
                    <?php if ($isOwner): ?> <span class="sd-badge info">机主</span><?php elseif ($isDeputy): ?> <span class="sd-badge info">副管理员</span><?php endif; ?>
                </td>
                <td><?php echo $h($d['machine'] ?? ''); ?> · <?php echo $h($d['os_user'] ?? ''); ?><div class="sd-sub sd-mono"><?php echo $h($d['ip'] ?? ''); ?></div></td>
                <td class="sd-mono"><?php echo $cv !== '' ? $h(preg_match('/^CS/', $cv) ? $cv : 'v' . $cv) : '—'; ?></td>
                <td><?php if ($isOn): ?><span class="sd-badge ok"><span class="sd-dot"></span>在线</span>
                    <?php else: ?><span class="sd-badge"><span class="sd-dot"></span>离线</span><div class="sd-sub" title="最后访问储存端的时间"><?php echo $h(!empty($d['last_seen_at']) ? '最后 ' . $fmtTime($d['last_seen_at']) : '从未连接'); ?></div><?php endif; ?></td>
                <td><span class="sd-badge <?php echo $statusClass[$ui] ?? ''; ?>"><?php echo $h($statusLabels[$ui] ?? $ui); ?></span></td>
                <td class="sd-acts"><?php if ($editable || in_array($obs, ['approved', 'suspended'], true)): ?><button type="button" class="sd-btn sm" data-sd-expand><?php echo $open ? '收起' : '权限'; ?></button><?php endif; ?></td>
            </tr>
            <?php if ($editable || in_array($obs, ['approved', 'suspended'], true)): ?>
            <tr data-grp="<?php echo $grp; ?>" data-on="<?php echo $isOn ? '1' : '0'; ?>" data-sd-sub<?php echo $open ? '' : ' hidden'; ?>>
                <td colspan="6" class="sd-sub-cell" data-device="<?php echo $h($did); ?>">
                    <?php if ($editable): ?>
                    <div class="sd-scroll" style="margin-bottom:10px">
                    <table class="sd-t sd-perm" data-sd-perms>
                        <thead><tr>
                            <th>共享</th>
                            <?php foreach (['download' => '下载', 'upload' => '上传', 'delete' => '删除', 'move' => '移动', 'cloud' => '关闭云端'] as $k => $lab): ?>
                            <th><label<?php echo $k === 'cloud' ? ' title="项目右键「已存档」关闭云端快照，会删掉云端副本"' : ''; ?>><input type="checkbox" data-all="<?php echo $k; ?>"> <?php echo $lab; ?></label></th>
                            <?php endforeach; ?>
                        </tr></thead>
                        <tbody>
                        <?php foreach ($shares as $sh):
                            $sid = (string) $sh['share_id'];
                            $p = $perms[$sid] ?? [];
                            $scan = ($sh['kind'] ?? '') === 'scan';
                        ?>
                            <tr data-share="<?php echo $h($sid); ?>">
                                <td><?php echo $h($sh['name']); ?><?php echo $scan ? ' <span class="sd-badge">扫描</span>' : ''; ?></td>
                                <?php foreach (['download', 'upload', 'delete', 'move', 'cloud'] as $k): ?>
                                <td><?php if ($scan && in_array($k, ['move', 'cloud'], true)): ?><span class="sd-sub">—</span><?php else: ?><input type="checkbox" data-k="<?php echo $k; ?>"<?php echo !empty($p[$k]) ? ' checked' : ''; ?>><?php endif; ?></td>
                                <?php endforeach; ?>
                            </tr>
                        <?php endforeach; ?>
                        </tbody>
                    </table>
                    </div>
                    <?php endif; ?>
                    <div class="sd-row">
                        <?php if ($editable && $obs !== 'approved'): ?><button type="button" class="sd-btn pri" data-sd-op="approve">批准</button><?php endif; ?>
                        <?php if ($editable && $obs === 'approved'): ?><button type="button" class="sd-btn pri" data-sd-op="set_perms">保存权限</button><?php endif; ?>
                        <?php if ($canDeputy && $acc > 0 && !$isOwner && $obs === 'approved'): ?>
                            <button type="button" class="sd-btn" data-sd-deputy="<?php echo $acc; ?>" data-on="<?php echo $isDeputy ? '0' : '1'; ?>"><?php echo $isDeputy ? '取消副管理员' : '设为副管理员'; ?></button>
                        <?php endif; ?>
                        <span class="sd-spacer"></span>
                        <?php if (in_array($obs, ['approved', 'suspended'], true)): ?>
                        <input type="text" class="sd-in" data-sd-note placeholder="取消原因（可留空）" style="width:180px">
                        <button type="button" class="sd-btn danger" data-sd-op="revoke">取消授权</button>
                        <?php endif; ?>
                    </div>
                    <?php if ($editable && !$shares): ?><p class="sd-sub">还没有共享，先建共享再批准。</p><?php endif; ?>
                </td>
            </tr>
            <?php endif; ?>
            <?php endforeach; ?>
            </tbody>
        </table>
        </div>
        <?php endif; ?>
    </div>

    <!-- 共享 -->
    <div class="sd-panel" data-sd-panel="shares" hidden>
        <?php if (!$webShares): ?><p class="sd-note"><?php echo $h($upgradeNote); ?></p><?php endif; ?>
        <?php if ($webShares): ?>
        <details class="sd-new">
            <summary><i class="bi bi-plus-lg"></i> 新建项目共享</summary>
            <div class="sd-form" data-sd-newshare>
                <label>共享名称</label><input type="text" class="sd-in" name="name" maxlength="60" placeholder="A公司">
                <label>保留版本数</label><input type="number" class="sd-in" name="keepVer" value="8" min="2" max="8" style="width:90px">
                <label>项目分类</label><input type="text" class="sd-in" name="categories" value="<?php echo $h(implode('，', StoragedAcl::DEFAULT_CATEGORIES)); ?>">
                <label>业务类型</label><input type="text" class="sd-in" name="types" value="<?php echo $h(implode('，', StoragedAcl::DEFAULT_TYPES)); ?>">
                <span></span><span class="sd-sub">分类和业务类型用逗号隔开；业务类型留空就是不分类型。扫描共享要绑定专机上的文件夹，请在储存端建。</span>
                <span></span><div><button type="button" class="sd-btn pri" data-sd-create>新建共享</button></div>
            </div>
        </details>
        <?php endif; ?>
        <?php if (!$shares): ?>
            <div class="sd-empty">还没有共享。</div>
        <?php else: ?>
        <div class="sd-scroll">
        <table class="sd-t">
            <thead><tr><th>共享</th><th>业务类型 / 项目分类</th><th>保留版本</th><th>新建项目</th><th>项目数</th><?php if ($webShares): ?><th></th><?php endif; ?></tr></thead>
            <tbody>
            <?php foreach ($shares as $i => $sh):
                $sid = (string) $sh['share_id'];
                $dt = $sh['detail'] ?? null;
                $scan = ($sh['kind'] ?? '') === 'scan';
            ?>
            <tr data-share-row="<?php echo $h($sid); ?>">
                <td><b><?php echo $h($sh['name']); ?></b> <?php echo $scan ? '<span class="sd-badge">扫描</span>' : ''; ?>
                    <?php if ($scan && $dt && ($dt['external_path'] ?? '') !== ''): ?><div class="sd-sub sd-mono"><?php echo $h($dt['external_path']); ?></div><?php endif; ?></td>
                <td><?php if ($scan): ?><span class="sd-sub">—</span><?php elseif ($dt): ?>
                    <?php echo $dt['types'] ? $h(implode('、', $dt['types'])) : '<span class="sd-sub">不分业务类型</span>'; ?>
                    <div class="sd-sub"><?php echo $h(implode('、', $dt['categories'])); ?></div>
                <?php else: ?><span class="sd-sub">—</span><?php endif; ?></td>
                <td><?php echo $scan || !$dt ? '—' : (int) $dt['keep_ver']; ?></td>
                <td><?php echo $scan || !$dt ? '—' : (!empty($dt['no_create']) ? '<span class="sd-badge warn">禁止</span>' : '<span class="sd-badge ok">允许</span>'); ?></td>
                <td><?php echo $dt ? (int) $dt['projects'] : '—'; ?></td>
                <?php if ($webShares): ?>
                <td class="sd-acts">
                    <button type="button" class="sd-btn sm" data-sd-move="-1" title="上移"<?php echo $i === 0 ? ' disabled' : ''; ?>><i class="bi bi-arrow-up"></i></button>
                    <button type="button" class="sd-btn sm" data-sd-move="1" title="下移"<?php echo $i === count($shares) - 1 ? ' disabled' : ''; ?>><i class="bi bi-arrow-down"></i></button>
                    <button type="button" class="sd-btn sm" data-sd-expand>编辑</button>
                </td>
                <?php endif; ?>
            </tr>
            <?php if ($webShares): ?>
            <tr data-sd-sub hidden>
                <td colspan="6" class="sd-sub-cell" data-share="<?php echo $h($sid); ?>" data-name="<?php echo $h($sh['name']); ?>">
                    <div class="sd-form">
                        <label>共享名称</label>
                        <div class="sd-row"><input type="text" class="sd-in" name="name" value="<?php echo $h($sh['name']); ?>" maxlength="60" style="width:220px"><button type="button" class="sd-btn sm" data-sd-share="share_rename">改名</button><span class="sd-sub">项目共享会连目录一起改名</span></div>
                        <?php if (!$scan && $dt): ?>
                        <label>项目分类</label>
                        <div class="sd-row"><input type="text" class="sd-in" name="categories" value="<?php echo $h(implode('，', $dt['categories'])); ?>" style="flex:1;min-width:200px"></div>
                        <label>保留版本数</label>
                        <div class="sd-row"><input type="number" class="sd-in" name="keepVer" value="<?php echo (int) $dt['keep_ver']; ?>" min="2" max="8" style="width:90px"><button type="button" class="sd-btn sm" data-sd-share="share_update">保存分类与版本数</button></div>
                        <label>业务类型</label>
                        <div class="sd-row"><input type="text" class="sd-in" name="types" value="<?php echo $h(implode('，', $dt['types'])); ?>" style="flex:1;min-width:200px"><button type="button" class="sd-btn sm" data-sd-share="share_types">保存业务类型</button></div>
                        <?php if ($dt['types']): ?>
                        <label>业务类型改名</label>
                        <div class="sd-row">
                            <select class="sd-in" name="oldName"><?php foreach ($dt['types'] as $t): ?><option value="<?php echo $h($t); ?>"><?php echo $h($t); ?></option><?php endforeach; ?></select>
                            <span>改成</span><input type="text" class="sd-in" name="newName" maxlength="40" style="width:150px">
                            <button type="button" class="sd-btn sm" data-sd-share="share_trename">改名</button>
                            <span class="sd-sub">目录和项目一起改；删掉正在用的类型会被储存端拒绝</span>
                        </div>
                        <?php endif; ?>
                        <label>用户端新建项目</label>
                        <div class="sd-row"><label style="display:inline-flex;gap:6px;align-items:center;margin:0"><input type="checkbox" name="noCreate"<?php echo !empty($dt['no_create']) ? ' checked' : ''; ?>> 禁止新建</label><button type="button" class="sd-btn sm" data-sd-share="share_nocreate">保存</button></div>
                        <?php endif; ?>
                        <label>删除</label>
                        <div class="sd-row"><button type="button" class="sd-btn sm danger" data-sd-share="share_delete">删除共享</button><span class="sd-sub">里面还有项目时储存端会拒绝；扫描共享只解除绑定，不删文件</span></div>
                    </div>
                </td>
            </tr>
            <?php endif; ?>
            <?php endforeach; ?>
            </tbody>
        </table>
        </div>
        <?php endif; ?>
    </div>

    <!-- 项目 -->
    <div class="sd-panel" data-sd-panel="projects" hidden>
        <?php if (!$webShares): ?><p class="sd-note"><?php echo $h($upgradeNote); ?></p>
        <?php elseif (!$projects): ?><div class="sd-empty">还没有项目。成员在用户端选好共享后即可新建。</div>
        <?php else:
            $cloud = $sd['cloud'] ?? ['enabled' => false];
            $cloudOn = !empty($cloud['enabled']);
        ?>
        <div class="sd-chips" data-sd-pfilter>
            <button type="button" class="sd-chip is-on" data-share="">全部 <?php echo count($projects); ?></button>
            <?php foreach ($shares as $sh): if (($sh['kind'] ?? '') === 'scan') { continue; } ?>
            <button type="button" class="sd-chip" data-share="<?php echo $h($sh['share_id']); ?>"><?php echo $h($sh['name']); ?></button>
            <?php endforeach; ?>
            <span class="sd-spacer"></span>
            <input type="search" class="sd-in" data-sd-q placeholder="搜索项目名称" style="width:170px">
        </div>
        <div class="sd-scroll">
        <table class="sd-t" data-sd-projects>
            <thead><tr><th>项目名称</th><th>共享</th><th>业务类型</th><th>创建人</th><th>创建日期</th><th>进度</th><?php if ($cloudOn): ?><th title="开启后云端存一份最新版，储存端不在线时用户端也能下载">云端快照</th><?php endif; ?><th></th></tr></thead>
            <tbody>
            <?php foreach ($projects as $p): ?>
            <tr data-share="<?php echo $h($p['share_id']); ?>" data-name="<?php echo $h(mb_strtolower((string) $p['name'])); ?>">
                <td><b><?php echo $h($p['name']); ?></b></td>
                <td><?php echo $h($shareName[$p['share_id']] ?? ''); ?></td>
                <td><?php echo ($p['type'] ?? '') !== '' ? $h($p['type']) : '<span class="sd-sub">未分类</span>'; ?></td>
                <td><?php echo $h($p['created_by'] ?? ''); ?></td>
                <td class="sd-mono"><?php echo $h(substr((string) ($p['created_at'] ?? ''), 0, 10)); ?></td>
                <td><?php echo (int) ($p['task_total'] ?? 0) > 0 ? (int) $p['task_done'] . '/' . (int) $p['task_total'] . (($p['task_now'] ?? '') !== '' ? ' · ' . $h($p['task_now']) : '') : '<span class="sd-sub">—</span>'; ?></td>
                <?php if ($cloudOn): $pid = (string) $p['id']; $ret = !empty($cloud['retain'][$pid]); ?>
                <td><?php if (empty($cloud['known'][$pid])): ?><span class="sd-sub" title="储存端还没把这个项目报给云端，稍等再刷新">等储存端上报</span>
                    <?php else: ?><span class="sd-badge <?php echo $ret ? 'ok' : ''; ?>"><?php echo $ret ? '已开启' : '未开启'; ?></span><?php endif; ?></td>
                <?php endif; ?>
                <td class="sd-acts">
                    <?php if ($cloudOn && !empty($cloud['known'][$pid])): ?><button type="button" class="sd-btn sm<?php echo $ret ? ' danger' : ''; ?>" data-sd-cloud="<?php echo $h($pid); ?>" data-on="<?php echo $ret ? '0' : '1'; ?>" data-name="<?php echo $h($p['name']); ?>"><?php echo $ret ? '关闭云端' : '开启云端'; ?></button><?php endif; ?>
                    <button type="button" class="sd-btn sm" data-sd-prename="<?php echo $h($p['id']); ?>" data-name="<?php echo $h($p['name']); ?>">改名</button>
                </td>
            </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
        </div>
        <?php endif; ?>
    </div>
    <?php endif; ?>

    <?php foreach ($sdExtra as $key => $tab): ?>
    <?php if ($tab[1] === null) { continue; } ?>
    <div class="sd-panel" data-sd-panel="<?php echo $h($key); ?>" hidden><?php echo $tab[1]; ?></div>
    <?php endforeach; ?>
</div>
<?php if (empty($GLOBALS['sdScriptDone'])): $GLOBALS['sdScriptDone'] = true; ?>
<script>
(function () {
  function toast(msg, kind, keep) {
    var t = document.querySelector('.sd-toast');
    if (!t) { t = document.createElement('div'); document.body.appendChild(t); }
    t.className = 'sd-toast ' + (kind || '');
    t.textContent = msg;
    clearTimeout(t._h);
    if (!keep) t._h = setTimeout(function () { t.remove(); }, 6000);
  }
  function list(v) {
    return String(v || '').split(/[,，、\n]+/).map(function (s) { return s.trim(); }).filter(Boolean);
  }
  function reload(root) {
    var tab = root.querySelector('.sd-tabs .is-on');
    var u = new URL(location.href);
    u.searchParams.set('lic', root.dataset.sdLicense);
    u.hash = tab ? tab.dataset.sdTab : '';
    location.replace(u.toString());
    if (u.pathname + u.search === location.pathname + location.search) location.reload();
  }
  // 发指令后轮询结果：储存端在线时一般 1～3 秒执行完
  function send(root, op, data, btn) {
    var base = root.dataset.sdBase;
    data = Object.assign({ op: op, license_id: +root.dataset.sdLicense }, data);
    if (btn) { btn.disabled = true; btn.classList.add('is-busy'); }
    toast('已发送，等储存端执行…', '', true);
    fetch(base + '/cmd', {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': root.dataset.sdCsrf },
      body: JSON.stringify(data)
    }).then(function (r) { return r.json(); }).then(function (res) {
      if (!res.ok) throw new Error(res.message || '操作失败');
      if (!res.id) { toast('已保存，储存端马上同步', 'ok'); setTimeout(function () { reload(root); }, 500); return; }
      var started = Date.now();
      (function poll() {
        fetch(base + '/cmd-status?license_id=' + root.dataset.sdLicense + '&ids=' + res.id, { credentials: 'same-origin' })
          .then(function (r) { return r.json(); }).then(function (st) {
            var it = (st.items || [])[0] || {};
            if (it.status === 'applied') { toast('储存端已执行（' + ((Date.now() - started) / 1000).toFixed(1) + ' 秒）', 'ok'); setTimeout(function () { reload(root); }, 500); return; }
            if (it.status === 'rejected') { toast('储存端拒绝：' + (it.reason || '未知原因'), 'bad'); if (btn) { btn.disabled = false; btn.classList.remove('is-busy'); } return; }
            if (it.status === 'cancelled') { toast('指令已取消', 'bad'); return; }
            if (Date.now() - started > 30000) { toast('储存端暂时没响应，指令已排队，储存端上线后执行', 'bad'); setTimeout(function () { reload(root); }, 2500); return; }
            setTimeout(poll, 600);
          }).catch(function () { setTimeout(poll, 1500); });
      })();
    }).catch(function (e) {
      toast(e.message, 'bad');
      if (btn) { btn.disabled = false; btn.classList.remove('is-busy'); }
    });
  }
  function syncAll(table) {
    table.querySelectorAll('thead [data-all]').forEach(function (all) {
      var boxes = table.querySelectorAll('tbody [data-k="' + all.dataset.all + '"]');
      var n = 0;
      boxes.forEach(function (b) { if (b.checked) n++; });
      all.checked = boxes.length > 0 && n === boxes.length;
      all.indeterminate = n > 0 && n < boxes.length;
    });
  }
  function projFilter(root) {
    var on = root.querySelector('[data-sd-pfilter] .is-on');
    var share = on ? on.dataset.share : '';
    var q = ((root.querySelector('[data-sd-q]') || {}).value || '').trim().toLowerCase();
    root.querySelectorAll('[data-sd-projects] tbody tr').forEach(function (tr) {
      tr.hidden = (share && tr.dataset.share !== share) || (q && tr.dataset.name.indexOf(q) < 0);
    });
  }

  document.querySelectorAll('[data-sd]').forEach(function (root) {
    function showTab(k, initial) {
      if (!/^[a-z0-9-]+$/.test(k)) return false;
      var btn = root.querySelector('[data-sd-tab="' + k + '"]');
      if (!btn) return false;
      if (btn.hasAttribute('data-sd-load')) {
        var url = new URL(location.href);
        url.searchParams.set('tab', k);
        url.hash = k;
        if (initial) location.replace(url.toString());
        else location.assign(url.toString());
        return false;
      }
      root.querySelectorAll('[data-sd-tab]').forEach(function (b) { b.classList.toggle('is-on', b === btn); });
      root.querySelectorAll('[data-sd-panel]').forEach(function (p) { p.hidden = p.dataset.sdPanel !== k; });
      return true;
    }
    var requested = new URLSearchParams(location.search).get('tab');
    var want = location.hash.slice(1) || requested;
    if (want) showTab(want, true);
    root.querySelectorAll('[data-sd-perms]').forEach(syncAll);

    root.addEventListener('click', function (e) {
      var t = e.target.closest('button');
      if (!t || !root.contains(t)) return;
      if (t.dataset.sdTab) {
        if (showTab(t.dataset.sdTab, false)) {
          var url = new URL(location.href);
          if (t.dataset.sdTab === requested) url.searchParams.set('tab', requested);
          else url.searchParams.delete('tab');
          url.hash = t.dataset.sdTab;
          history.replaceState(null, '', url.toString());
        }
        return;
      }
      if (t.closest('[data-sd-filter]')) {
        var f = t.dataset.f;
        t.parentNode.querySelectorAll('.sd-chip').forEach(function (c) { c.classList.toggle('is-on', c === t); });
        root.querySelectorAll('[data-sd-panel="members"] tbody > tr[data-grp]').forEach(function (tr) {
          var match = f === 'all' || (f === 'online' ? tr.dataset.on === '1' : tr.dataset.grp === f);
          if (tr.hasAttribute('data-sd-sub')) { tr.hidden = !match || !tr.previousElementSibling.classList.contains('sd-open'); }
          else tr.hidden = !match;
        });
        return;
      }
      if (t.closest('[data-sd-pfilter]')) {
        t.parentNode.querySelectorAll('.sd-chip').forEach(function (c) { c.classList.toggle('is-on', c === t); });
        projFilter(root);
        return;
      }
      if (t.hasAttribute('data-sd-expand')) {
        var row = t.closest('tr'), sub = row.nextElementSibling;
        var open = sub.hidden;
        sub.hidden = !open;
        row.classList.toggle('sd-open', open);
        t.textContent = open ? '收起' : (row.dataset.shareRow ? '编辑' : '权限');
        return;
      }
      var cell = t.closest('td[data-device]');
      if (t.dataset.sdOp && cell) {
        var perms = {};
        cell.querySelectorAll('[data-sd-perms] tbody tr').forEach(function (tr) {
          var p = {};
          tr.querySelectorAll('[data-k]').forEach(function (b) { p[b.dataset.k] = b.checked; });
          perms[tr.dataset.share] = p;
        });
        if (t.dataset.sdOp === 'revoke' && !confirm('确定取消这台用户端的授权？')) return;
        var note = cell.querySelector('[data-sd-note]');
        send(root, t.dataset.sdOp, { device_id: cell.dataset.device, perms: perms, note: note ? note.value : '' }, t);
        return;
      }
      if (t.dataset.sdDeputy) {
        var on = t.dataset.on === '1';
        if (!confirm(on ? '设为副管理员后，这个账号在用户端和网站上都能管理这台储存端（批准、权限、共享与项目）。确定吗？' : '确定取消这个账号的副管理员？')) return;
        send(root, 'set_deputy', { account_id: +t.dataset.sdDeputy, on: on }, t);
        return;
      }
      if (t.hasAttribute('data-sd-create')) {
        var box = t.closest('[data-sd-newshare]');
        var v = function (n) { return box.querySelector('[name="' + n + '"]').value; };
        if (!v('name').trim()) { toast('请填共享名称', 'bad'); return; }
        send(root, 'share_create', { name: v('name'), keepVer: +v('keepVer'), categories: list(v('categories')), types: list(v('types')) }, t);
        return;
      }
      var sc = t.closest('td[data-share]');
      if (t.dataset.sdShare && sc) {
        var op = t.dataset.sdShare, q = function (n) { var el = sc.querySelector('[name="' + n + '"]'); return el ? (el.type === 'checkbox' ? el.checked : el.value) : ''; };
        var d = { id: sc.dataset.share };
        if (op === 'share_rename') d.name = q('name');
        if (op === 'share_update') { d.categories = list(q('categories')); d.keepVer = +q('keepVer'); }
        if (op === 'share_types') d.types = list(q('types'));
        if (op === 'share_trename') { d.oldName = q('oldName'); d.newName = q('newName'); }
        if (op === 'share_nocreate') d.noCreate = q('noCreate');
        if (op === 'share_delete' && !confirm('确定删除共享「' + sc.dataset.name + '」？')) return;
        send(root, op, d, t);
        return;
      }
      if (t.dataset.sdMove) {
        var ids = Array.prototype.map.call(root.querySelectorAll('[data-share-row]'), function (r) { return r.dataset.shareRow; });
        var i = ids.indexOf(t.closest('tr').dataset.shareRow), j = i + (+t.dataset.sdMove);
        if (j < 0 || j >= ids.length) return;
        ids.splice(j, 0, ids.splice(i, 1)[0]);
        send(root, 'share_reorder', { ids: ids }, t);
        return;
      }
      if (t.dataset.sdPrename) {
        var nn = prompt('项目新名称（目录会一起改名）', t.dataset.name);
        if (nn === null || !nn.trim() || nn.trim() === t.dataset.name) return;
        send(root, 'proj_rename', { id: t.dataset.sdPrename, name: nn.trim() }, t);
        return;
      }
      if (t.dataset.sdCloud) {
        var on1 = t.dataset.on === '1';
        if (!confirm(on1 ? '开启后云端存一份「' + t.dataset.name + '」的最新版，储存端不在线时用户端也能下载，会占用云端空间。确定吗？' : '关闭后云端这个项目的副本会删掉，储存端离线时就下载不到了。确定吗？')) return;
        send(root, 'cloud_retain', { project_id: t.dataset.sdCloud, on: on1 }, t);
      }
    });
    root.addEventListener('change', function (e) {
      var t = e.target;
      var table = t.closest('[data-sd-perms]');
      if (table) {
        if (t.dataset.all) table.querySelectorAll('tbody [data-k="' + t.dataset.all + '"]').forEach(function (b) { b.checked = t.checked; });
        syncAll(table);
      }
    });
    var q = root.querySelector('[data-sd-q]');
    if (q) q.addEventListener('input', function () { projFilter(root); });
  });
})();
</script>
<?php endif; ?>
