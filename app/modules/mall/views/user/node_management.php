<?php
$userTitle = '节点接入';
$userPageHeading = '节点接入';
$activePage = 'node-management';
$h = function ($v) { return htmlspecialchars((string) $v); };
$daysOf = function ($network) {
    if (empty($network['expiry_date'])) return null;
    return max(0, (int) ceil((strtotime($network['expiry_date']) - time()) / 86400));
};
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<header class="u-head">
    <div>
        <h1>节点接入</h1>
        <p>把自己的电脑加入已购买节点授权的网络。填好节点地址，网站会在控制器上直接授权。</p>
    </div>
</header>

<div class="u-row">
    <section class="u-card pad-lg main u-stack" style="gap:20px">
        <h2 class="u-h2">加入一个节点</h2>
        <?php if (empty($networks)): ?>
            <div class="u-empty" style="padding:24px 0">
                <i class="bi bi-diagram-3"></i>
                <b>没有可加入的网络</b>
                <span>先在平台商城购买节点授权；已加入过的网络不会重复出现在这里。</span>
                <a href="/user/platform-mall" class="u-btn primary sm">前往平台商城</a>
            </div>
        <?php else: ?>
        <form action="/user/node-management/post" method="post" class="u-stack" style="gap:20px">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <fieldset style="margin:0;padding:0;border:0" class="u-stack tight">
                <legend class="u-label" style="padding:0;margin-bottom:10px">1　选择网络</legend>
                <?php foreach ($networks as $i => $network): $d = $daysOf($network); ?>
                <label class="u-opt">
                    <input type="radio" name="network_id" value="<?php echo (int) $network['id']; ?>" <?php echo $i === 0 ? 'checked' : ''; ?> required>
                    <span class="grow"><b><?php echo $h($network['name']); ?></b><small class="mono"><?php echo $h($network['network_id']); ?></small></span>
                    <?php if ($d === null): ?><span class="u-badge ok">长期</span><?php else: ?><span class="u-badge <?php echo $d <= 7 ? 'warn' : 'ok'; ?>">剩 <?php echo $d; ?> 天</span><?php endif; ?>
                </label>
                <?php endforeach; ?>
            </fieldset>
            <div class="u-field">
                <label class="u-label" for="member_id">2　节点地址（My Address）</label>
                <input type="text" id="member_id" name="member_id" value="<?php echo $h($_SESSION['user']['zerotier_id'] ?? ''); ?>" required maxlength="10" pattern="[a-fA-F0-9]{10}" class="u-input big addr" placeholder="10 位节点地址" autocomplete="off" spellcheck="false">
                <span class="u-help">10 位，由 0–9 和 a–f 组成。<?php echo !empty($_SESSION['user']['zerotier_id']) ? '已自动填入你在「个人资料」里保存的地址。' : ''; ?></span>
            </div>
            <div style="display:flex;justify-content:flex-end"><button type="submit" class="u-btn primary">加入并授权</button></div>
        </form>
        <?php endif; ?>
    </section>

    <aside class="u-card pad-lg side u-stack">
        <h2 class="u-h2">哪里找节点地址</h2>
        <p class="muted" style="margin:0;font-size:13px;line-height:1.6">装好 ZeroTier 后，在要加入的那台电脑上：</p>
        <div class="u-stack tight">
            <b style="font-size:13px;font-weight:500">Windows / macOS</b>
            <p class="muted" style="margin:0;font-size:13px;line-height:1.6">点任务栏或菜单栏的 ZeroTier 图标，最上面一行 My Address 就是。</p>
        </div>
        <div class="u-stack tight">
            <b style="font-size:13px;font-weight:500">Linux</b>
            <pre class="u-pre">sudo zerotier-cli info</pre>
            <p class="muted" style="margin:0;font-size:12px">输出里 200 info 后面那 10 位就是。</p>
        </div>
        <p class="u-alert tip" style="margin:0">用 XT 储存端或用户端登录本账号的电脑，会自动上报节点地址，不用手填。</p>
    </aside>
</div>

<section class="u-card clip">
    <div class="u-card-head"><h2>我加入的节点 <span class="mono muted" style="font-weight:400"><?php echo count($joinedMembers ?? []); ?></span></h2></div>
    <?php if (empty($joinedMembers)): ?>
        <div class="u-empty"><i class="bi bi-hdd-network"></i><b>还没有加入任何网络</b><?php if (empty($_SESSION['user']['zerotier_id'])): ?><span>先到「个人资料」填好自己的节点地址，这里才能找到你的设备。</span><?php endif; ?></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table">
            <thead><tr><th>网络</th><th>节点地址</th><th>授权</th><th>连接</th><th style="min-width:180px">授权剩余</th><th><span class="sr-only">操作</span></th></tr></thead>
            <tbody>
            <?php foreach ($joinedMembers as $member): $rd = (int) $member['remaining_days']; ?>
                <tr>
                    <td><?php echo $h($member['network_name']); ?><span class="sub mono"><?php echo $h($member['ip_assignment'] ?? ''); ?></span></td>
                    <td class="mono"><?php echo $h($member['member_id']); ?></td>
                    <td><?php echo $member['authorized'] ? '<span class="u-badge ok">已授权</span>' : '<span class="u-badge bad">未授权</span>'; ?></td>
                    <td><?php echo $member['peer_status'] === 'ONLINE' ? '<span class="u-badge ok">在线' . (!empty($member['latency']) ? ' · ' . $h($member['latency']) : '') . '</span>' : '<span class="u-badge">离线</span>'; ?></td>
                    <td><span style="display:flex;align-items:center;gap:10px"><span class="u-meter<?php echo $rd <= 7 ? ' warn' : ''; ?>" style="flex:1 1 auto"><i style="width: <?php echo min(100, (int) round($rd * 100 / 365)); ?>%; min-width: <?php echo $rd > 0 ? '4px' : '0'; ?>"></i></span><span class="mono<?php echo $rd <= 7 ? ' u-warn-text' : ''; ?>" style="font-size:13px"><?php echo $rd; ?> 天</span></span></td>
                    <td class="acts">
                        <form action="/user/remove-node" method="post" onsubmit="return confirm('确定让这台设备退出该网络？');">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="network_id" value="<?php echo (int) $member['network_id_db']; ?>">
                            <input type="hidden" name="member_id" value="<?php echo $h($member['member_id']); ?>">
                            <button type="submit" class="u-btn sm ghost danger">退出网络</button>
                        </form>
                    </td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</section>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
