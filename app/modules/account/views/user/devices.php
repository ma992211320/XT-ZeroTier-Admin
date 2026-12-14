<?php
$userTitle = '我的设备';
$userPageHeading = '我的设备';
$activePage = 'devices';
$h = static function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$onlineCount = count(array_filter($devices, function ($d) { return $d['online']; }));
$ago = static function ($time) {
    if (!$time) {
        return '暂无记录';
    }
    $sec = time() - strtotime($time);
    if ($sec < 120) {
        return '刚刚';
    }
    if ($sec < 3600) {
        return floor($sec / 60) . ' 分钟前';
    }
    if ($sec < 86400) {
        return floor($sec / 3600) . ' 小时前';
    }
    return substr($time, 0, 16);
};
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>
<header class="u-head">
    <div>
        <div class="u-title-row"><h1>我的设备</h1><span class="u-badge<?php echo $onlineCount ? ' ok' : ''; ?>"><?php echo $onlineCount; ?> / <?php echo count($devices); ?> 在线</span></div>
        <p>本账号绑定的 ZeroTier 设备。用 XT组网助手或客户端登录本账号的电脑会自动绑定，也可以在下面手动添加。在线状态每分钟更新一次。</p>
    </div>
</header>

<section class="u-card clip">
    <div class="u-card-head"><h2>设备列表 <span class="mono muted" style="font-weight:400"><?php echo count($devices); ?></span></h2></div>
    <?php if (!$devices): ?>
        <div class="u-empty"><i class="bi bi-laptop"></i><b>还没有绑定的设备</b><span>在电脑上用 XT组网助手登录本账号，设备会自动出现在这里。</span></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table">
            <thead><tr><th>设备</th><th>ZeroTier ID</th><th style="min-width:240px">所在网络</th><th>最后在线</th><th>状态</th><th><span class="sr-only">操作</span></th></tr></thead>
            <tbody>
            <?php foreach ($devices as $i => $d): ?>
                <tr>
                    <td>
                        <?php echo $d['name'] !== '' ? $h($d['name']) : '<span class="muted">未命名</span>'; ?>
                        <span class="sub"><?php echo $h(trim($d['kind'] . ($d['auto'] ? ' · 自动绑定' : ''), ' ·')); ?></span>
                    </td>
                    <td class="mono"><?php echo $h($d['address']); ?></td>
                    <td>
                        <?php if (!$d['networks']): ?>
                            <span class="muted">没有加入本站的网络</span>
                        <?php else: foreach ($d['networks'] as $n): ?>
                            <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;margin:2px 0">
                                <span class="u-dot<?php echo $n['online'] ? '' : ' off'; ?>" title="<?php echo $n['online'] ? '在线' : '离线'; ?>"></span>
                                <span><?php echo $n['name'] !== '' ? $h($n['name']) : '<span class="mono">' . $h($n['nwid']) . '</span>'; ?></span>
                                <?php if ($n['ip'] !== ''): ?><span class="mono muted" style="font-size:12px"><?php echo $h($n['ip']); ?></span><?php endif; ?>
                                <?php if (!$n['authorized']): ?><span class="u-badge warn">未授权</span><?php endif; ?>
                            </div>
                        <?php endforeach; endif; ?>
                    </td>
                    <td><span title="<?php echo $h($d['last_online'] ?? ''); ?>"><?php echo $d['online'] ? '现在' : $h($ago($d['last_online'])); ?></span></td>
                    <td><?php echo $d['online'] ? '<span class="u-badge ok"><span class="u-dot"></span>在线</span>' : '<span class="u-badge"><span class="u-dot off"></span>离线</span>'; ?></td>
                    <td class="acts">
                        <form method="post" action="/user/devices/post" style="display:inline-flex;gap:6px" onsubmit="var v=prompt('设备名称', this.dataset.name); if(v===null) return false; this.device_name.value=v;" data-name="<?php echo $h($d['name']); ?>">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="action" value="rename">
                            <input type="hidden" name="address" value="<?php echo $h($d['address']); ?>">
                            <input type="hidden" name="device_name" value="">
                            <button type="submit" class="u-btn sm ghost">改名</button>
                        </form>
                        <form method="post" action="/user/devices/post" style="display:inline-flex" onsubmit="return confirm('解绑后这台设备不再算在本账号下（不会退出网络）。确定解绑？');">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="action" value="unbind">
                            <input type="hidden" name="address" value="<?php echo $h($d['address']); ?>">
                            <button type="submit" class="u-btn sm ghost danger">解绑</button>
                        </form>
                    </td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</section>

<section class="u-card pad-lg u-stack">
    <h2 style="margin:0">手动添加设备</h2>
    <form method="post" action="/user/devices/post" class="u-row" style="gap:12px;flex-wrap:wrap;align-items:flex-end">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <input type="hidden" name="action" value="add">
        <div class="u-stack tight" style="flex:1 1 180px">
            <label class="u-label" for="dev-address">ZeroTier ID</label>
            <input class="u-input mono" id="dev-address" name="address" maxlength="10" pattern="[0-9a-fA-F]{10}" placeholder="10 位，例如 a1b2c3d4e5" required autocomplete="off" spellcheck="false">
        </div>
        <div class="u-stack tight" style="flex:1 1 180px">
            <label class="u-label" for="dev-name">设备名称（选填）</label>
            <input class="u-input" id="dev-name" name="device_name" maxlength="60" placeholder="例如 办公室电脑">
        </div>
        <button type="submit" class="u-btn primary"><i class="bi bi-plus-lg" aria-hidden="true"></i>添加</button>
    </form>
    <p class="muted" style="margin:0;font-size:12px">ZeroTier ID 在电脑上运行 <span class="mono">zerotier-cli info</span> 可以看到，200 info 后面那 10 位就是。一个 ZeroTier ID 只能绑定一个账号。</p>
</section>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
