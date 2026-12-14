<?php
$userTitle = $userPageHeading = '我的会员';
$activePage = 'membership';
$h = function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$gb = function ($b) { return round($b / 1073741824, 1); };
$actionNames = ['new' => '开通', 'renew' => '续费', 'upgrade' => '升级', 'downgrade' => '调整', 'revoke' => '取消'];
$periodNames = ['month' => '个月', 'year' => '年', 'admin' => '天（后台）'];
$conf = $status['conf'];
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>
<div class="user-page-header">
    <h2>我的会员</h2>
    <p>会员权益和单独购买的网络锁时长、出口流量套餐、储存端使用权互不影响。<a href="/membership">查看会员权益与价格</a></p>
</div>
<?php if ($feedback !== ''): ?><div class="user-card" role="status" style="margin-bottom:16px"><?= $h($feedback) ?></div><?php endif; ?>

<div class="user-card" style="margin-bottom:16px">
    <dl class="user-dl">
        <div class="user-dl-row"><dt>当前等级</dt><dd><b><?= $h($status['name']) ?></b></dd></div>
        <?php if ($status['active']): ?>
        <div class="user-dl-row"><dt>有效期至</dt><dd><?= $h($status['expires_at']) ?></dd></div>
        <?php elseif ($status['expires_at']): ?>
        <div class="user-dl-row"><dt>上次会员到期</dt><dd><?= $h($status['expires_at']) ?></dd></div>
        <?php endif; ?>
        <div class="user-dl-row"><dt>账户余额</dt><dd>¥<?= $h($userBalance) ?></dd></div>
    </dl>
    <a href="/membership" class="user-btn user-btn-primary"><?= $status['active'] ? '续费 / 升级' : '开通会员' ?></a>
</div>

<?php if ($status['active']): ?>
<div class="user-card" style="margin-bottom:16px">
    <h3 style="margin-top:0">赠送网络（<?= (int) $conf['network_seats'] ?> 人）</h3>
    <?php if ($network): ?>
        <p>网络「<?= $h($network['name']) ?>」 · Network ID <code><?= $h($network['network_id']) ?></code> · 有效期跟随会员（至 <?= $h($network['expiry_date']) ?>）</p>
        <a class="user-btn" href="/user/network-detail/<?= (int) $network['id'] ?>">管理网络</a>
    <?php else: ?>
        <form method="post" action="/user/membership/network" style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">
            <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
            <label for="ms-net">网络名称</label>
            <input id="ms-net" class="u-input" name="name" maxlength="50" required placeholder="例如：公司网络">
            <button class="user-btn user-btn-primary" type="submit">领取网络</button>
        </form>
    <?php endif; ?>
</div>

<div class="user-card" style="margin-bottom:16px">
    <h3 style="margin-top:0">品茗网络锁（每月 <?= (int) $conf['lock_days'] ?> 天）</h3>
    <p class="user-text-muted">在 XT网络锁助手登录本账号即自动开通。每月第一次使用时开始计时；最多登记 <?= (int) $conf['lock_devices'] ?> 台电脑，同一时间只有 1 台在用，换电脑不扣时间。</p>
    <p>本月：<?php if ($lockWindow && $lockWindow['starts_at']): ?><?= $h($lockWindow['starts_at']) ?> 开始，到 <?= $h($lockWindow['ends_at']) ?><?= strtotime($lockWindow['ends_at']) <= time() ? '（本月已用完，下月 1 号起可再用）' : '' ?><?php else: ?>还没开始使用<?php endif; ?></p>
    <table class="user-table"><thead><tr><th>电脑</th><th>登记时间</th><th>最近使用</th><th>状态</th><th></th></tr></thead><tbody>
    <?php foreach ($lockDevices as $d): ?>
        <tr><td><?= $h($d['device_name'] ?: '未命名电脑') ?></td><td><?= $h($d['bound_at']) ?></td><td><?= $h($d['last_seen_at']) ?></td>
            <td><?= $lockActive['lock_active_hash'] === $d['device_hash'] ? '正在使用' : '已登记' ?></td>
            <td><form method="post" action="/user/membership/lock-unbind" onsubmit="return confirm('解绑这台电脑？正在使用时会立即断开网络锁。');">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="device_id" value="<?= (int) $d['id'] ?>">
                <button class="user-btn" type="submit">解绑</button></form></td></tr>
    <?php endforeach; ?>
    <?php if (!$lockDevices): ?><tr><td colspan="5">还没有电脑登记</td></tr><?php endif; ?>
    </tbody></table>
</div>

<div class="user-card" style="margin-bottom:16px">
    <h3 style="margin-top:0">出口流量（每月 <?= (int) $conf['exit_gb'] ?> GB）</h3>
    <p>本月已用 <?= $gb($allowance['used']) ?> / <?= $gb($allowance['quota']) ?> GB<?= $allowance['plan_quota'] > 0 ? '（含单独购买的套餐 ' . $gb($allowance['plan_quota']) . ' GB）' : '' ?></p>
    <?php if ($allowance['device_limit'] > 0): ?>
    <p class="user-text-muted">最多 <?= (int) $allowance['device_limit'] ?> 台设备同时在线使用服务器出口。被挤占的设备会自动直连，有设备下线或被移出后自动接上。</p>
    <table class="user-table"><thead><tr><th>设备</th><th>开始使用</th><th>最近在线</th><th>状态</th><th></th></tr></thead><tbody>
    <?php foreach ($exitDevices as $d): ?>
        <tr><td><?= $h($d['hostname'] ?: $d['member_id']) ?><span class="sub" style="display:block;font-size:12px"><?= $h($d['member_id']) ?></span></td>
            <td><?= $h($d['since']) ?></td><td><?= $h($d['last_seen']) ?></td><td><?= $d['allowed'] ? '使用中' : '排队中' ?></td>
            <td><form method="post" action="/user/membership/exit-kick"><input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
                <input type="hidden" name="member_id" value="<?= $h($d['member_id']) ?>"><button class="user-btn" type="submit">移出</button></form></td></tr>
    <?php endforeach; ?>
    <?php if (!$exitDevices): ?><tr><td colspan="5">现在没有设备在用出口</td></tr><?php endif; ?>
    </tbody></table>
    <?php else: ?>
    <p class="user-text-muted">有单独购买的流量套餐时，设备数不受会员限制。</p>
    <?php endif; ?>
</div>

<?php if ($status['tier'] === 'ultra'): ?>
<div class="user-card" style="margin-bottom:16px">
    <h3 style="margin-top:0">Ultra 专属</h3>
    <p>储存端使用权已随会员延长，见 <a href="/user/storaged-license">储存端授权</a>。XT远程打印收费版可以开启「共享本机打印机」收款。</p>
    <?php if ((int) ($conf['cloud_gb'] ?? 0) > 0): ?><p>XT项目管理云端 <?= (int) $conf['cloud_gb'] ?> GB：储存端离线时用户端可以先传到云端，开了「云端保留」的项目离线也能下载，见 <a href="/user/storaged-members?tab=cloud">储存端 · 项目云端</a>。会员过期后不能再上传，30 天内可免费取回，30～90 天需付费解锁取回，满 90 天删除。</p><?php endif; ?>
    <?php if ((int) ($conf['cloud_up_gb'] ?? 0) + (int) ($conf['cloud_down_gb'] ?? 0) > 0): ?><p>XT项目管理云端在线流量：每月上传 <?= (int) $conf['cloud_up_gb'] ?> GB、下载 <?= (int) $conf['cloud_down_gb'] ?> GB。储存端在线时在用户端「云端」页上传计上传流量，储存端收回这些文件计下载流量，每月 1 号清零；用完可在 <a href="/user/storaged-members?tab=cloud">储存端 · 项目云端</a> 买流量包。储存端离线时的云端上传和收回不计流量。</p><?php endif; ?>
</div>
<?php endif; ?>
<?php endif; ?>

<div class="user-card">
    <h3 style="margin-top:0">会员记录</h3>
    <table class="user-table"><thead><tr><th>时间</th><th>操作</th><th>等级</th><th>时长</th><th>金额</th><th>到期</th></tr></thead><tbody>
    <?php foreach ($orders as $o): ?>
        <tr><td><?= $h($o['created_at']) ?></td><td><?= $h($actionNames[$o['action']] ?? $o['action']) ?></td><td><?= $h($o['tier'] === 'ultra' ? 'Ultra' : 'Pro') ?></td>
            <td><?= $o['action'] === 'revoke' ? '—' : (int) $o['quantity'] . ' ' . $h($periodNames[$o['period']] ?? '') ?></td><td>¥<?= $h($o['amount']) ?></td><td><?= $h($o['expires_at']) ?></td></tr>
    <?php endforeach; ?>
    <?php if (!$orders): ?><tr><td colspan="6">暂无记录</td></tr><?php endif; ?>
    </tbody></table>
</div>
<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
