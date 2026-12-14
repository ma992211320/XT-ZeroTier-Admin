<?php
use App\Services\MembershipService;

$homePage = 'membership';
$homeTitle = '会员 · 免费 / Pro / Ultra';
$homeDescription = '免费版下载常用软件；Pro 送 10 人网络、网络锁时长和出口流量；Ultra 再加储存端和收费打印共享端。';
include APP_DIR . '/modules/site/views/home/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$money = function ($p) { return rtrim(rtrim(number_format((float) $p, 2, '.', ''), '0'), '.'); };
$cur = $status ? $status['tier'] : 'free';
$pro = $tiers['pro'] ?? null;
$ultra = $tiers['ultra'] ?? null;
$check = $homeCheck('var(--ok)');
$dash = '<span style="color:var(--muted)">—</span>';

// 三档对比：每行 [说明, 免费, Pro, Ultra]
$rows = [
    ['ZeroTier、XT远程打印、XT项目管理 用户端、XT远程打印收费版（使用端）、XT远程修复助手', $check, $check, $check],
    ['XT组网助手、XT网络锁助手', $dash, $check, $check],
    ['XT项目管理 储存端（含使用权）、XT远程打印收费版共享端（收款）', $dash, $dash, $check],
    ['XT项目管理云端（储存端离线时上传下载）', $dash, $pro && (int) ($pro['cloud_gb'] ?? 0) > 0 ? (int) $pro['cloud_gb'] . ' GB' : $dash, $ultra && (int) ($ultra['cloud_gb'] ?? 0) > 0 ? (int) $ultra['cloud_gb'] . ' GB' : $dash],
    ['XT项目管理云端在线上传流量（每月，储存端在线时传到云端）', $dash, $pro && (int) ($pro['cloud_up_gb'] ?? 0) > 0 ? (int) $pro['cloud_up_gb'] . ' GB' : $dash, $ultra && (int) ($ultra['cloud_up_gb'] ?? 0) > 0 ? (int) $ultra['cloud_up_gb'] . ' GB' : $dash],
    ['XT项目管理云端在线下载流量（每月，储存端收回在线上传的文件）', $dash, $pro && (int) ($pro['cloud_down_gb'] ?? 0) > 0 ? (int) $pro['cloud_down_gb'] . ' GB' : $dash, $ultra && (int) ($ultra['cloud_down_gb'] ?? 0) > 0 ? (int) $ultra['cloud_down_gb'] . ' GB' : $dash],
    ['赠送 ZeroTier 网络', $dash, $pro ? (int) $pro['network_seats'] . ' 人' : '', $ultra ? (int) $ultra['network_seats'] . ' 人' : ''],
    ['品茗网络锁（每月）', $dash, $pro ? (int) $pro['lock_days'] . ' 天' : '', $ultra ? (int) $ultra['lock_days'] . ' 天' : ''],
    ['网络锁可登记电脑（同一时间 1 台在用）', $dash, $pro ? (int) $pro['lock_devices'] . ' 台' : '', $ultra ? (int) $ultra['lock_devices'] . ' 台' : ''],
    ['XT组网助手出口流量（每月，所有设备合计）', $dash, $pro ? (int) $pro['exit_gb'] . ' GB' : '', $ultra ? (int) $ultra['exit_gb'] . ' GB' : ''],
    ['出口同时在线设备', $dash, $pro ? (int) $pro['exit_devices'] . ' 台' : '', $ultra ? (int) $ultra['exit_devices'] . ' 台' : ''],
];
?>
<style>
.ms-table { width: 100%; border-collapse: collapse; background: var(--card); color: var(--ink); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.ms-table th, .ms-table td { padding: 12px 14px; border-bottom: 1px solid var(--line); text-align: center; font-size: 14px; }
.ms-table td { color: var(--text); }
.ms-table th:first-child, .ms-table td:first-child { text-align: left; }
.ms-table thead th { background: var(--bg-2); color: var(--ink); font-weight: 600; }
.ms-table tbody tr:last-child td { border-bottom: 0; }
.ms-scroll { overflow-x: auto; }
.ms-buy { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ms-buy select { padding: 8px 10px; border: 1px solid var(--field); border-radius: 8px; background: var(--card); color: var(--ink); font: inherit; }
.ms-cur { display: inline-block; padding: 2px 8px; border-radius: 999px; background: var(--blue-soft); color: var(--blue-ink); font-size: 12px; }
.ms-modal { position: fixed; inset: 0; background: rgba(0, 0, 0, .55); display: flex; align-items: center; justify-content: center; padding: 16px; z-index: 50; }
.ms-modal[hidden] { display: none; }
.ms-box { background: var(--card); color: var(--ink); border: 1px solid var(--line); border-radius: 14px; max-width: 460px; width: 100%; padding: 24px; display: grid; gap: 14px; box-shadow: var(--shadow); }
.ms-box h3 { margin: 0; font-size: 18px; color: var(--ink); }
.ms-box p { margin: 0; color: var(--muted); font-size: 14px; }
.ms-box p a { color: var(--blue-ink); }
.ms-opts { display: grid; gap: 10px; }
.ms-opts a { display: block; padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; text-decoration: none; color: var(--ink); background: var(--bg-2); }
.ms-opts a b { display: block; }
.ms-opts a span { font-size: 13px; color: var(--muted); }
.ms-opts a:hover { border-color: var(--blue); }
</style>

<section class="sec sec-white sec-bb" style="padding-top: 64px">
    <div class="wrap">
        <div class="head">
            <span class="eyebrow">会员</span>
            <h1 class="h2">免费够用，Pro / Ultra 更省心</h1>
            <p class="lead">会员按月或按年用余额购买，到期自动回到免费。会员权益和单独购买（网络锁时长、出口流量、储存端使用权）互不影响，可以同时拥有。</p>
            <?php if ($status): ?>
            <p class="note">当前：<span class="ms-cur"><?php echo $h($status['name']); ?></span>
                <?php if ($status['active']): ?>，有效期至 <?php echo $h($status['expires_at']); ?> · <a href="/user/membership">我的会员</a><?php endif; ?></p>
            <?php endif; ?>
            <?php if ($feedback !== ''): ?><p class="alert alert-err" role="status"><?php echo $h($feedback); ?></p><?php endif; ?>
        </div>
        <div class="grid3" style="align-items: stretch">
            <article class="card">
                <h3 class="product-title">免费</h3>
                <div class="price"><strong>¥0</strong></div>
                <span class="note">注册即可。常用软件免费下载使用。</span>
                <?php if (!$status): ?><a class="btn btn-o" href="/register">免费注册</a><?php endif; ?>
            </article>
            <?php foreach (['pro' => $pro, 'ultra' => $ultra] as $key => $t): if (!$t) { continue; } $open = (int) $t['is_active'] && ((float) $t['month_price'] > 0 || (float) $t['year_price'] > 0); ?>
            <article class="card<?php echo $key === 'pro' ? ' card-featured' : ''; ?>">
                <div class="price-head"><h3 class="product-title"><?php echo $h($t['name']); ?></h3><?php if ($cur === $key): ?><span class="tag">当前</span><?php endif; ?></div>
                <?php if ($open): ?>
                <div class="price"><strong>¥<?php echo $money($t['month_price']); ?></strong><span>/ 月</span></div>
                <span class="note">按年 ¥<?php echo $money($t['year_price']); ?> / 年</span>
                <?php else: ?>
                <div class="price"><strong>即将开放</strong></div>
                <?php endif; ?>
                <span class="note"><?php echo $key === 'pro'
                    ? '送 ' . (int) $t['network_seats'] . ' 人网络、每月 ' . (int) $t['lock_days'] . ' 天网络锁、每月 ' . (int) $t['exit_gb'] . ' GB 出口流量；可下载组网助手、网络锁助手。'
                    : 'Pro 的全部权益 × 6：' . (int) $t['network_seats'] . ' 人网络、每月 ' . (int) $t['lock_days'] . ' 天网络锁、' . (int) $t['exit_gb'] . ' GB 出口流量；另含储存端和收费打印共享端。'; ?></span>
                <?php if ($open && $status): ?>
                <form class="ms-buy" method="post" action="/membership/buy" onsubmit="return confirm('确认用余额购买 <?php echo $h($t['name']); ?> 会员？');">
                    <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                    <input type="hidden" name="tier" value="<?php echo $h($key); ?>">
                    <select name="period" aria-label="购买时长">
                        <?php if ((float) $t['month_price'] > 0): ?><option value="month">1 个月 · ¥<?php echo $money($t['month_price']); ?></option><?php endif; ?>
                        <?php if ((float) $t['year_price'] > 0): ?><option value="year">1 年 · ¥<?php echo $money($t['year_price']); ?></option><?php endif; ?>
                    </select>
                    <button class="btn btn-p" type="submit"><?php echo $cur === $key ? '续费' : (($cur === 'pro' && $key === 'ultra') ? '升级' : '开通'); ?></button>
                </form>
                <?php if ($cur === 'pro' && $key === 'ultra'): ?><span class="note">升级时 Pro 剩余天数按月费比例折算成 Ultra 天数。</span><?php endif; ?>
                <?php elseif ($open): ?>
                <a class="btn btn-p" href="/login">登录后开通</a>
                <?php endif; ?>
            </article>
            <?php endforeach; ?>
        </div>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head"><h2 class="h2">权益对比</h2></div>
        <div class="ms-scroll">
            <table class="ms-table">
                <thead><tr><th>权益</th><th>免费</th><th>Pro</th><th>Ultra</th></tr></thead>
                <tbody>
                <?php foreach ($rows as $r): ?>
                    <tr><td><?php echo $h($r[0]); ?></td><td><?php echo $r[1]; ?></td><td><?php echo $r[2] === $check || $r[2] === $dash ? $r[2] : $h($r[2]); ?></td><td><?php echo $r[3] === $check || $r[3] === $dash ? $r[3] : $h($r[3]); ?></td></tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <p class="note" style="margin-top: 12px">网络锁：每月第一次使用时开始计时；最多登记 3 台电脑，同一时间只有 1 台能用，在登记的电脑之间切换不扣时间，第 4 台需先解绑一台。出口流量：所有设备共用每月额度，最多 5 台同时在线使用。赠送网络在「我的会员」里领取，有效期跟随会员。</p>
    </div>
</section>

<?php if ($popupApp): $need = $tiers[$needTier] ?? null; ?>
<div class="ms-modal" id="ms-modal" role="dialog" aria-modal="true" aria-labelledby="ms-modal-title">
    <div class="ms-box">
        <h3 id="ms-modal-title">下载 <?php echo $h($popupApp[0]); ?></h3>
        <p>需要 <?php echo $h($need['name'] ?? 'Pro'); ?> 会员，或者单独购买对应的服务。</p>
        <div class="ms-opts">
            <a href="#" onclick="document.getElementById('ms-modal').hidden=true;return false;"><b>开通 <?php echo $h($need['name'] ?? 'Pro'); ?> 会员</b><span>开通后即可下载，并享受会员全部权益</span></a>
            <?php if ($appKey === 'lockhelper' && $lockDirect !== ''): ?>
            <a href="<?php echo $h($lockDirect); ?>"><b>单独购买</b><span><?php echo $h($popupApp[1]); ?></span></a>
            <?php elseif ($buyPath !== ''): ?>
            <a href="<?php echo $h($status ? $buyPath : '/login'); ?>"><b>单独购买</b><span><?php echo $h($popupApp[1]); ?></span></a>
            <?php endif; ?>
        </div>
        <p><a href="#" onclick="document.getElementById('ms-modal').hidden=true;return false;">关闭</a></p>
    </div>
</div>
<?php endif; ?>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
