<?php
$adminTitle = '储存端用户授权';
$adminPageHeading = '储存端用户';
$groups = $groups ?? [];
$csrfToken = $csrfToken ?? '';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$deviceTotal = 0;
$pendingTotal = 0;
foreach ($groups as $g) {
    $deviceTotal += count($g['devices'] ?? []);
    $pendingTotal += (int) ($g['pending_count'] ?? 0);
}
// 默认选中：网址里指定的，否则第一台有待批准的，否则第一台
$selId = (int) ($_GET['lic'] ?? 0);
$sel = null;
foreach ($groups as $g) {
    if ((int) $g['license']['id'] === $selId) {
        $sel = $g;
    }
}
// 网址里点选了某台储存端时，顶部数字只算这一台；没选时算全部
$picked = $sel !== null;
if (!$sel) {
    foreach ($groups as $g) {
        if ((int) ($g['pending_count'] ?? 0) > 0) {
            $sel = $g;
            break;
        }
    }
}
if (!$sel && $groups) {
    $sel = $groups[0];
}
?>
<link rel="stylesheet" href="/design-system/storaged-members.css?v=20261029a">
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>储存端用户授权</h1>
            <p>按机主绑定的储存端管理用户端、共享与项目。和机主在用户中心看到的是同一份数据；储存端在线时，这里的操作几秒内就在储存端生效。</p>
        </div>
        <div class="pa-head-actions">
            <?php if ($picked): $pc = (int) ($sel['pending_count'] ?? 0); ?>
            <span class="pa-badge"><?php echo count($sel['devices'] ?? []); ?> 台设备</span>
            <span class="pa-badge"><?php echo count($sel['shares'] ?? []); ?> 个共享</span>
            <span class="pa-badge <?php echo $pc > 0 ? 'warn' : 'ok'; ?>"><?php echo $pc; ?> 待批准</span>
            <?php else: ?>
            <span class="pa-badge"><?php echo count($groups); ?> 台储存端</span>
            <span class="pa-badge">共 <?php echo $deviceTotal; ?> 台设备</span>
            <span class="pa-badge <?php echo $pendingTotal > 0 ? 'warn' : 'ok'; ?>">共 <?php echo $pendingTotal; ?> 待批准</span>
            <?php endif; ?>
        </div>
    </div>

    <?php if (empty($groups)): ?>
        <div class="pa-card"><div class="pa-empty"><b>暂无已绑定的储存端</b>用户购买储存端使用权并在专机上登录激活后，会出现在这里。</div></div>
    <?php else: ?>
    <div class="sd-root sd-split">
        <nav class="sd-card sd-list" aria-label="储存端">
            <input type="search" class="sd-in" placeholder="找储存端（机主、电脑名）" oninput="var q=this.value.trim().toLowerCase();this.parentNode.querySelectorAll('.sd-li').forEach(function(a){a.hidden=q&&a.dataset.q.indexOf(q)<0;})">
            <?php foreach ($groups as $g):
                $lic = $g['license'];
                $owner = trim((string) ($lic['username'] ?? '')) ?: (string) ($lic['email'] ?? '未知机主');
                $pc = (int) ($g['pending_count'] ?? 0);
                $state = empty($g['synced']) ? '请升级储存端' : (!empty($g['offline']) ? '专机离线' : '在线');
            ?>
            <a class="sd-li<?php echo $sel && (int) $sel['license']['id'] === (int) $lic['id'] ? ' is-on' : ''; ?>" href="?lic=<?php echo (int) $lic['id']; ?>" data-q="<?php echo $h(mb_strtolower($owner . ' ' . ($lic['email'] ?? '') . ' ' . ($lic['machine_name'] ?? ''))); ?>">
                <b><?php echo $h($owner); ?> 的储存端<?php if ($pc): ?> <span class="sd-badge warn">待批 <?php echo $pc; ?></span><?php endif; ?></b>
                <span><?php echo $h($state); ?> · <?php echo count($g['devices'] ?? []); ?> 台设备 · <?php echo count($g['shares'] ?? []); ?> 个共享</span>
            </a>
            <?php endforeach; ?>
        </nav>
        <div>
            <?php
            $sd = $sel;
            $sdBase = '/admin/storaged-members';
            $sdRole = 'admin';
            $owner = trim((string) ($sel['license']['username'] ?? '')) ?: '未知机主';
            $sdTitle = $owner . ' 的储存端';
            $sdExtra = [];
            include APP_DIR . '/modules/projects/views/user/partials/storaged_detail.php';
            ?>
        </div>
    </div>
    <?php endif; ?>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
