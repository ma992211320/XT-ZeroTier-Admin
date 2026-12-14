<?php
$adminTitle = '搜索';
$adminPageHeading = '搜索';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$roleNames = ['admin' => '管理员', 'subadmin' => '子管理员', 'user' => '普通用户'];
$h = function ($v) { return htmlspecialchars((string) $v); };
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>搜索</h1>
            <p><?php if ($q === ''): ?>在顶栏输入用户名、网络名称或 Network ID、成员 ID、服务器名称或地址、令牌备注、卡密批次。<?php else: ?>「<?php echo $h($q); ?>」共找到 <?php echo (int) $total; ?> 条<?php endif; ?></p>
        </div>
    </div>

    <?php if ($q !== '' && $total === 0): ?>
        <div class="pa-card"><div class="pa-empty"><b>没有找到匹配的内容</b>换个关键词试试，比如 Network ID 的前几位。</div></div>
    <?php endif; ?>

    <?php if (!empty($groups['users'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>用户 <span class="pa-muted"><?php echo count($groups['users']); ?></span></h2></div>
        <div class="pa-scroll"><table class="pa-table">
            <thead><tr><th>用户</th><th>角色</th><th>ZeroTier ID</th><th class="act">操作</th></tr></thead>
            <tbody>
            <?php foreach ($groups['users'] as $u): ?>
                <tr>
                    <td><div class="pa-name"><b><?php echo $h($u['username']); ?></b><?php if (!empty($u['name'])): ?><span class="pa-sub"><?php echo $h($u['name']); ?></span><?php endif; ?></div></td>
                    <td><span class="pa-badge"><?php echo $h($roleNames[$u['role']] ?? $u['role']); ?></span></td>
                    <td class="pa-mono"><?php echo $h($u['zerotier_id'] ?: '—'); ?></td>
                    <td class="act"><a class="btn btn-sm btn-outline" href="/admin/edit-user/<?php echo (int) $u['id']; ?>">编辑</a></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table></div>
    </section>
    <?php endif; ?>

    <?php if (!empty($groups['networks'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>网络 <span class="pa-muted"><?php echo count($groups['networks']); ?></span></h2></div>
        <div class="pa-scroll"><table class="pa-table">
            <thead><tr><th>网络</th><th>所属用户</th><th>状态</th><th class="act">操作</th></tr></thead>
            <tbody>
            <?php foreach ($groups['networks'] as $n): ?>
                <tr>
                    <td><div class="pa-name"><a href="/admin/network-detail/<?php echo (int) $n['id']; ?>"><?php echo $h($n['name']); ?></a><span class="pa-mono"><?php echo $h($n['network_id']); ?></span></div></td>
                    <td><?php echo $h($n['username'] ?: '—'); ?></td>
                    <td><?php $ls = $n['lifecycle_status'] ?: 'active'; ?><span class="pa-badge <?php echo $ls === 'active' ? 'ok' : ($ls === 'expired' ? 'warn' : 'bad'); ?>"><?php echo $ls === 'active' ? '正常' : ($ls === 'expired' ? '宽限期' : '已注销'); ?></span></td>
                    <td class="act"><a class="btn btn-sm btn-outline" href="/admin/network-detail/<?php echo (int) $n['id']; ?>">详情</a></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table></div>
    </section>
    <?php endif; ?>

    <?php if (!empty($groups['members'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>网络成员 <span class="pa-muted"><?php echo count($groups['members']); ?></span></h2></div>
        <div class="pa-scroll"><table class="pa-table">
            <thead><tr><th>成员</th><th>所在网络</th><th>授权</th><th class="act">操作</th></tr></thead>
            <tbody>
            <?php foreach ($groups['members'] as $m): ?>
                <tr>
                    <td><div class="pa-name"><b><?php echo $h($m['member_name'] ?: '未命名'); ?></b><span class="pa-mono"><?php echo $h($m['member_id']); ?></span></div></td>
                    <td><?php echo $h($m['network_name']); ?></td>
                    <td><span class="pa-badge <?php echo (int) $m['authorization_status'] === 1 ? 'ok' : ''; ?>"><?php echo (int) $m['authorization_status'] === 1 ? '已授权' : '未授权'; ?></span></td>
                    <td class="act"><a class="btn btn-sm btn-outline" href="/admin/network-detail/<?php echo (int) $m['network_db_id']; ?>">去网络详情</a></td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table></div>
    </section>
    <?php endif; ?>

    <?php if (!empty($groups['servers'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>服务器 <span class="pa-muted"><?php echo count($groups['servers']); ?></span></h2></div>
        <div class="pa-list">
            <?php foreach ($groups['servers'] as $s): ?>
                <a class="pa-list-item" href="/admin/edit-server/<?php echo (int) $s['id']; ?>">
                    <span class="pa-dot<?php echo $s['status'] === 'active' ? '' : ' off'; ?>" aria-hidden="true"></span>
                    <span class="grow"><b><?php echo $h($s['name']); ?></b><span class="pa-mono pa-muted"><?php echo $h($s['ip'] . ':' . $s['port']); ?></span></span>
                </a>
            <?php endforeach; ?>
        </div>
    </section>
    <?php endif; ?>

    <?php if (!empty($groups['tokens'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>协助端令牌 <span class="pa-muted"><?php echo count($groups['tokens']); ?></span></h2><a href="/admin/assist-tokens">全部令牌</a></div>
        <div class="pa-list">
            <?php foreach ($groups['tokens'] as $t): ?>
                <a class="pa-list-item" href="/admin/assist-tokens">
                    <span class="pa-badge <?php echo (int) $t['status'] === 1 ? 'ok' : ''; ?>"><?php echo (int) $t['status'] === 1 ? '有效' : '已吊销'; ?></span>
                    <span class="grow"><b><?php echo $h($t['name']); ?></b><span class="pa-muted"><?php echo $h($t['network_name'] ?: $t['network_id']); ?></span></span>
                </a>
            <?php endforeach; ?>
        </div>
    </section>
    <?php endif; ?>

    <?php if (!empty($groups['codes'])): ?>
    <section class="pa-card pa-clip">
        <div class="pa-card-head"><h2>卡密批次 <span class="pa-muted"><?php echo count($groups['codes']); ?></span></h2><a href="/admin/recharge-codes">全部卡密</a></div>
        <div class="pa-list">
            <?php foreach ($groups['codes'] as $c): ?>
                <a class="pa-list-item" href="/admin/recharge-codes">
                    <span class="pa-mono pa-muted"><?php echo $h(substr((string) $c['batch_id'], 0, 8)); ?></span>
                    <span class="grow"><b><?php echo $h($c['note'] ?: '无备注'); ?></b><span class="pa-muted">面额 ¥<?php echo $h(rtrim(rtrim((string) $c['amount'], '0'), '.')); ?> · 共 <?php echo (int) $c['cnt']; ?> 张，未使用 <?php echo (int) $c['unused']; ?> 张</span></span>
                </a>
            <?php endforeach; ?>
        </div>
    </section>
    <?php endif; ?>
</div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
