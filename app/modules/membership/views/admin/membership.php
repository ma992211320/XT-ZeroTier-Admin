<?php
$adminTitle = $adminPageHeading = '会员管理';
$h = function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$money = function ($p) { return rtrim(rtrim(number_format((float) $p, 2, '.', ''), '0'), '.'); };
$actionNames = ['new' => '开通', 'renew' => '续费', 'upgrade' => '升级', 'downgrade' => '调整', 'revoke' => '取消'];
$periodNames = ['month' => '个月', 'year' => '年', 'admin' => '天（后台）'];
$serverName = [];
foreach ($servers as $s) { $serverName[(int) $s['id']] = $s['name']; }
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
?>
<style>
.ms-tiers { display: grid; grid-template-columns: repeat(auto-fit, minmax(420px, 1fr)); gap: 16px; align-items: start; }
.ms-tier > summary { list-style: none; cursor: pointer; padding: 16px 20px; display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.ms-tier > summary::-webkit-details-marker { display: none; }
.ms-tier > summary h2 { margin: 0; font-size: 18px; font-weight: 600; color: var(--admin-text); }
.ms-tier .ms-sum { flex: 1 1 260px; min-width: 0; font-size: 13px; color: var(--admin-text-muted); }
.ms-tier .ms-toggle { font-size: 13px; color: var(--admin-primary); white-space: nowrap; }
.ms-tier[open] .ms-toggle .closed, .ms-tier:not([open]) .ms-toggle .opened { display: none; }
.ms-tier[open] > summary { border-bottom: 1px solid var(--admin-border); }
.ms-badge { font-size: 12px; padding: 2px 8px; border-radius: 999px; white-space: nowrap; }
.ms-badge.on { background: var(--admin-success-soft); color: #047857; }
.ms-badge.off { background: var(--admin-warning-soft); color: #b45309; }
.ms-form { padding: 18px 20px 20px; display: flex; flex-direction: column; gap: 16px; }
.ms-group { display: flex; flex-direction: column; gap: 10px; }
.ms-group > span { font-size: 12px; font-weight: 600; color: var(--admin-text-muted); }
.ms-grid2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.ms-grid3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.ms-form label.pa-field { margin: 0; }
.ms-foot { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.ms-seg { display: inline-flex; gap: 4px; background: var(--admin-bg); padding: 4px; border-radius: 8px; }
.ms-seg a { padding: 6px 14px; border-radius: 6px; text-decoration: none; color: var(--admin-text-muted); font-size: 14px; }
.ms-seg a.on { background: var(--admin-card); color: var(--admin-text); font-weight: 600; box-shadow: 0 1px 2px rgba(15, 23, 42, .08); }
.ms-tag { font-size: 12px; padding: 2px 8px; border-radius: 999px; }
.ms-tag.pro { background: #dbeafe; color: #1e40af; }
.ms-tag.ultra { background: #ede9fe; color: #5b21b6; }
@media (max-width: 640px) { .ms-grid3 { grid-template-columns: repeat(2, minmax(0, 1fr)); } .ms-tiers { grid-template-columns: 1fr; } }
</style>
<div class="pa-stack">
    <div class="pa-head">
        <div><h1>会员管理</h1><p>Pro / Ultra 的价格与权益。会员到期自动回到免费；会员权益与单独购买分开计算。</p></div>
        <div style="display:flex;gap:8px;flex-wrap:wrap">
            <a class="btn btn-outline" href="/membership" target="_blank" rel="noopener">查看前台会员页</a>
            <button class="btn btn-primary" type="button" onclick="var g=document.getElementById('ms-grant');g.open=true;g.scrollIntoView({behavior:'smooth',block:'start'});">手动开通会员</button>
        </div>
    </div>
    <?php if ($feedback !== ''): ?><div class="pa-note" role="status"><?= $h($feedback) ?></div><?php endif; ?>

    <div class="pa-stats">
        <div class="pa-stat"><span class="pa-stat-label">有效 Pro 会员</span><span class="pa-stat-value"><?= (int) $stats['pro'] ?><small> 人</small></span></div>
        <div class="pa-stat"><span class="pa-stat-label">有效 Ultra 会员</span><span class="pa-stat-value"><?= (int) $stats['ultra'] ?><small> 人</small></span></div>
        <div class="pa-stat"><span class="pa-stat-label">本月会员收入</span><span class="pa-stat-value"><small>¥</small><?= $h($stats['month_income']) ?></span></div>
        <div class="pa-stat"><span class="pa-stat-label">7 天内到期</span><span class="pa-stat-value"><?= (int) $stats['expiring'] ?><small> 人</small></span></div>
    </div>

    <div class="ms-tiers">
    <?php foreach ($tiers as $key => $t):
        $priced = (float) $t['month_price'] > 0 || (float) $t['year_price'] > 0;
        $open = $openTier === $key || !$priced || !(int) $t['network_server_id'];
        $summary = ($priced ? '¥' . $money($t['month_price']) . '/月 · ¥' . $money($t['year_price']) . '/年' : '未设价格')
            . ' · 网络 ' . (int) $t['network_seats'] . ' 人 · 网络锁 ' . (int) $t['lock_days'] . ' 天/月 · ' . (int) $t['lock_devices'] . ' 台'
            . ' · 出口 ' . (int) $t['exit_gb'] . ' GB/月 · 在线 ' . (int) $t['exit_devices'] . ' 台'
            . ((int) ($t['cloud_gb'] ?? 0) > 0 ? ' · 项目云端 ' . (int) $t['cloud_gb'] . ' GB' : '')
            . ((int) ($t['cloud_up_gb'] ?? 0) + (int) ($t['cloud_down_gb'] ?? 0) > 0 ? ' · 云端在线流量 上传 ' . (int) $t['cloud_up_gb'] . ' / 下载 ' . (int) $t['cloud_down_gb'] . ' GB/月' : '')
            . ' · ' . ((int) $t['network_server_id'] ? '服务器 ' . ($serverName[(int) $t['network_server_id']] ?? '#' . (int) $t['network_server_id']) : '未选网络服务器'); ?>
    <details class="pa-card ms-tier"<?= $open ? ' open' : '' ?>>
        <summary>
            <h2><?= $h($t['name']) ?></h2>
            <span class="ms-badge <?= (int) $t['is_active'] ? 'on' : 'off' ?>"><?= (int) $t['is_active'] ? '开放购买' : '未开放' ?></span>
            <span class="ms-sum"><?= $h($summary) ?></span>
            <span class="ms-toggle"><span class="closed">编辑</span><span class="opened">收起</span></span>
        </summary>
        <form class="ms-form" action="/admin/membership/tier" method="post">
            <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
            <input type="hidden" name="tier" value="<?= $h($key) ?>">
            <div class="ms-group">
                <span>价格</span>
                <div class="ms-grid2">
                    <label class="pa-field">月费（元）<input class="form-control" name="month_price" inputmode="decimal" required value="<?= $h($t['month_price']) ?>"></label>
                    <label class="pa-field">年费（元）<input class="form-control" name="year_price" inputmode="decimal" required value="<?= $h($t['year_price']) ?>"></label>
                </div>
            </div>
            <div class="ms-group">
                <span>权益</span>
                <div class="ms-grid3">
                    <label class="pa-field">网络人数<input class="form-control" type="number" min="1" name="network_seats" required value="<?= (int) $t['network_seats'] ?>"></label>
                    <label class="pa-field">网络锁 天/月<input class="form-control" type="number" min="0" max="31" name="lock_days" required value="<?= (int) $t['lock_days'] ?>"></label>
                    <label class="pa-field">网络锁电脑数<input class="form-control" type="number" min="1" max="20" name="lock_devices" required value="<?= (int) $t['lock_devices'] ?>"></label>
                    <label class="pa-field">出口流量 GB/月<input class="form-control" type="number" min="0" name="exit_gb" required value="<?= (int) $t['exit_gb'] ?>"></label>
                    <label class="pa-field">出口在线设备<input class="form-control" type="number" min="1" max="100" name="exit_devices" required value="<?= (int) $t['exit_devices'] ?>"></label>
                    <label class="pa-field" title="XT项目管理云端（储存端离线兜底）的容量；0 = 不含。过期后不能再上传，30 天内免费取回，30～90 天付费解锁取回，满 90 天删除">项目云端 GB<input class="form-control" type="number" min="0" name="cloud_gb" required value="<?= (int) ($t['cloud_gb'] ?? 0) ?>"></label>
                    <label class="pa-field" title="储存端在线时在用户端「云端」页上传的流量，每月 1 号清零；0 = 不送，要买流量包">云端在线上传 GB/月<input class="form-control" type="number" min="0" name="cloud_up_gb" required value="<?= (int) ($t['cloud_up_gb'] ?? 0) ?>"></label>
                    <label class="pa-field" title="储存端收回这些在线上传文件用的流量，每月 1 号清零；0 = 不送，要买流量包">云端在线下载 GB/月<input class="form-control" type="number" min="0" name="cloud_down_gb" required value="<?= (int) ($t['cloud_down_gb'] ?? 0) ?>"></label>
                </div>
                <label class="pa-field">赠送网络所在服务器<select class="form-select" name="network_server_id"><option value="0">未设置（会员无法领取网络）</option>
                    <?php foreach ($servers as $s): ?><option value="<?= (int) $s['id'] ?>"<?= (int) $t['network_server_id'] === (int) $s['id'] ? ' selected' : '' ?>><?= $h($s['name'] . ' · ' . $s['ip']) ?></option><?php endforeach; ?></select></label>
            </div>
            <div class="ms-foot">
                <label class="form-check" style="margin:0"><input class="form-check-input" type="checkbox" name="is_active" value="1"<?= (int) $t['is_active'] ? ' checked' : '' ?>>开放购买</label>
                <button class="btn btn-primary" type="submit">保存 <?= $h($t['name']) ?></button>
            </div>
        </form>
    </details>
    <?php endforeach; ?>
    </div>
    <p class="help-text" style="margin:0">保存后卡片自动收起，点「编辑」展开。下载门槛在「XT盒子」里设：XT组网助手、XT网络锁助手设为「Pro 会员或单独购买」，储存端、收费版服务端设为「Ultra 会员或单独购买」。</p>

    <details class="pa-card" id="ms-grant">
        <summary style="cursor:pointer;padding:16px 20px;font-weight:600">手动开通 / 延长</summary>
        <div class="pa-card-body" style="padding-top:0">
            <form action="/admin/membership/grant" method="post" class="pa-form-row">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
                <label class="pa-field" style="flex:1 1 200px">用户（用户名、邮箱或 ID）<input class="form-control" name="user" required></label>
                <label class="pa-field" style="flex:0 1 120px">等级<select class="form-select" name="tier"><option value="pro">Pro</option><option value="ultra">Ultra</option></select></label>
                <label class="pa-field" style="flex:0 1 120px">天数<input class="form-control" type="number" min="1" max="3650" name="days" value="30" required></label>
                <label class="pa-field" style="flex:1 1 200px">备注<input class="form-control" name="note" maxlength="200"></label>
                <button class="btn btn-primary" type="submit" style="align-self:end">开通</button>
            </form>
            <p class="help-text">不扣余额。同等级顺延；不同等级时剩余天数按月费比例折算。</p>
        </div>
    </details>

    <section class="pa-card pa-card-body" style="display:flex;flex-direction:column;gap:14px">
        <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap">
            <nav class="ms-seg" aria-label="会员列表与开通记录">
                <a href="/admin/membership" class="<?= $view === 'members' ? 'on' : '' ?>">会员列表</a>
                <a href="/admin/membership?view=records" class="<?= $view === 'records' ? 'on' : '' ?>">开通记录</a>
            </nav>
            <?php if ($view === 'members'): ?>
            <form method="get" style="display:flex;gap:8px"><label class="visually-hidden" for="ms-q">搜索会员</label><input id="ms-q" class="form-control" style="width:220px" name="q" value="<?= $h($search) ?>" placeholder="用户名或邮箱"><button class="btn btn-outline" type="submit">搜索</button></form>
            <?php endif; ?>
        </div>
        <?php if ($view === 'members'): ?>
        <div style="overflow:auto"><table class="pa-table"><thead><tr><th>用户</th><th>等级</th><th>开始</th><th>到期</th><th>赠送网络</th><th>状态</th><th class="act"></th></tr></thead><tbody>
        <?php foreach ($members as $mb): ?><tr>
            <td><?= $h($mb['username']) ?><span class="pa-sub"><?= $h($mb['email']) ?></span></td>
            <td><span class="ms-tag <?= $mb['tier'] === 'ultra' ? 'ultra' : 'pro' ?>"><?= $mb['tier'] === 'ultra' ? 'Ultra' : 'Pro' ?></span></td>
            <td><?= $h($mb['started_at']) ?></td><td><?= $h($mb['expires_at']) ?></td>
            <td><?= $mb['network_db_id'] ? '已领取 #' . (int) $mb['network_db_id'] : '未领取' ?></td>
            <td><?= (int) $mb['is_active'] ? '<span style="color:#047857">有效</span>' : '<span class="pa-muted">已到期</span>' ?></td>
            <td class="act"><?php if ((int) $mb['is_active']): ?><form action="/admin/membership/revoke" method="post" onsubmit="return confirm('立即取消该用户的会员？不退款。');">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="user_id" value="<?= (int) $mb['user_id'] ?>">
                <button class="btn btn-outline btn-sm" type="submit">取消会员</button></form><?php endif; ?></td>
        </tr><?php endforeach; ?>
        <?php if (!$members): ?><tr><td colspan="7">暂无会员</td></tr><?php endif; ?>
        </tbody></table></div>
        <?php else: ?>
        <div style="overflow:auto"><table class="pa-table"><thead><tr><th>时间</th><th>用户</th><th>操作</th><th>等级</th><th>时长</th><th class="num">金额</th><th>到期</th><th>备注</th></tr></thead><tbody>
        <?php foreach ($orders as $o): ?><tr>
            <td><?= $h($o['created_at']) ?></td><td><?= $h($o['username']) ?></td><td><?= $h($actionNames[$o['action']] ?? $o['action']) ?><?= $o['created_by'] ? '（后台）' : '' ?></td>
            <td><span class="ms-tag <?= $o['tier'] === 'ultra' ? 'ultra' : 'pro' ?>"><?= $o['tier'] === 'ultra' ? 'Ultra' : 'Pro' ?></span></td><td><?= $o['action'] === 'revoke' ? '—' : (int) $o['quantity'] . ' ' . $h($periodNames[$o['period']] ?? '') ?></td>
            <td class="num">¥<?= $h($o['amount']) ?></td><td><?= $h($o['expires_at']) ?></td><td><?= $h($o['note']) ?></td>
        </tr><?php endforeach; ?>
        <?php if (!$orders): ?><tr><td colspan="8">暂无记录</td></tr><?php endif; ?>
        </tbody></table></div>
        <?php endif; ?>
    </section>
</div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
