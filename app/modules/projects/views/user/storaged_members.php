<?php
$userTitle = '储存端';
$userPageHeading = '储存端';
$activePage = 'storaged-members';
$status = $status ?? [];
$page = $page ?? ['bound' => false, 'synced' => false, 'offline' => false, 'shares' => [], 'devices' => [], 'pending_count' => 0, 'acl_synced_at' => ''];
$h = function ($v) { return htmlspecialchars((string) $v); };
$purchased = !empty($status['purchased']);
$bound = !empty($status['bound']);
$expired = !empty($status['expired']);
$disabled = !empty($status['disabled']);
$deputyOf = (string) ($status['deputy_of'] ?? '');
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>
<link rel="stylesheet" href="/design-system/storaged-members.css?v=20261029a">

<header class="u-head">
    <div>
        <h1>储存端</h1>
        <p>管理 XT 储存端的使用权。人不在专机旁也能批准用户端、改权限、管共享和项目，储存端在线时几秒内生效。给员工培训可以用 <a href="/projects-guide#course">49 页培训课件</a>。</p>
    </div>
</header>

<?php if ($deputyOf !== ''): ?>
<div class="u-alert ok"><i class="bi bi-person-gear"></i><span>你是 <?php echo $h($deputyOf); ?> 储存端的副管理员，可以在这里批准用户端、改权限、管共享和项目。使用权、远程更新和云端由机主管理。</span></div>
<?php else: ?>
<section class="u-card pad-lg u-stack" aria-label="使用权" style="gap:20px">
    <div style="display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:12px">
        <div class="u-title-row">
            <h2 class="u-h2">使用权</h2>
            <?php if (!$purchased): ?><span class="u-badge">未购买</span>
            <?php elseif ($disabled): ?><span class="u-badge bad">已停用</span>
            <?php elseif ($expired): ?><span class="u-badge bad">已过期</span>
            <?php elseif (!$bound): ?><span class="u-badge warn">未激活</span>
            <?php else: ?><span class="u-badge ok">有效</span><?php endif; ?>
        </div>
        <div style="display:flex;flex-wrap:wrap;gap:10px">
            <?php if ($bound): ?>
            <form action="/user/storaged-license/unbind" method="post" onsubmit="return confirm('解绑后这台储存端将无法续票，需要在新电脑重新激活。确定吗？');">
                <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                <button type="submit" class="u-btn sm">解绑换机</button>
            </form>
            <?php endif; ?>
            <a href="/user/platform-mall?t=storaged" class="u-btn sm primary"><?php echo $purchased ? '续费' : '前往购买'; ?></a>
        </div>
    </div>
    <?php if (!$purchased): ?>
        <p class="muted" style="margin:0">还没有储存端使用权。在商城买好后，打开储存端用本账号登录并激活本机。</p>
    <?php else: ?>
    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:20px">
        <div class="u-stack tight"><span class="u-help">绑定电脑</span><span style="font-size:16px"><?php echo $bound ? $h($status['machine_name']) : '未激活'; ?></span></div>
        <div class="u-stack tight"><span class="u-help">有效期至</span><span class="mono" style="font-size:16px"><?php echo $h(substr((string) ($status['expires_at'] ?? ''), 0, 10)); ?></span></div>
        <div class="u-stack tight"><span class="u-help">今日对码</span><span class="u-code" style="font-size:22px"><?php echo ($status['daily_code'] ?? '') !== '' ? $h($status['daily_code']) : '<span class="muted" style="font-size:14px;letter-spacing:0">激活后自动同步</span>'; ?></span></div>
        <div class="u-stack tight"><span class="u-help">对码方式</span><span style="font-size:14px;line-height:1.5">自动：服务每小时向本站续票，不用手抄</span></div>
    </div>
    <?php if ($expired || $disabled): ?><p class="u-alert bad" style="margin:0">过期或停用后专机会停止服务。续费走平台商城的同一个商品，或联系管理员。</p><?php endif; ?>
    <?php endif; ?>
</section>
<?php endif; ?>

<?php if ($purchased && !$bound): ?>
    <div class="u-alert warn"><i class="bi bi-info-circle"></i><span>使用权已开通。打开储存端用本账号登录并激活本机后，这里就能管理用户端。</span></div>
<?php elseif ($purchased): ?>
    <?php
    $sdExtra = [];
    if (!empty($cloud)) {
        ob_start();
        ?>
<section class="u-stack" id="cloud" aria-label="项目云端" style="gap:16px">
    <?php $acc = $cloud['access'] ?? ['mode' => 'member']; ?>
    <?php if ($acc['mode'] === 'grace' || $acc['mode'] === 'paid'): ?>
    <div class="u-alert <?php echo $acc['download'] ? 'warn' : 'bad'; ?>"><i class="bi bi-exclamation-circle"></i><span><?php echo $h($acc['notice']); ?></span></div>
    <?php if ($acc['mode'] === 'paid' && !$acc['download']): ?>
    <form method="post" action="/user/storaged-members/cloud-unlock" style="margin:0" onsubmit="return confirm('从余额扣 ¥<?php echo $h($cloud['unlock_fee']); ?>，解锁 <?php echo (int) $cloud['unlock_days']; ?> 天取回云端文件。确定吗？');">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <button type="submit" class="u-btn primary">付费解锁取回（¥<?php echo $h($cloud['unlock_fee']); ?> · <?php echo (int) $cloud['unlock_days']; ?> 天）</button>
        <a href="/user/membership" class="u-btn">续费 Ultra 会员</a>
    </form>
    <?php endif; ?>
    <?php elseif ($acc['mode'] === 'member'): ?>
    <p class="muted" style="margin:0">Ultra 会员含 <?php echo $h(\App\Services\ProjectCloudService::human($cloud['quota'])); ?> 云端空间。会员过期后不能再上传，<?php echo \App\Services\ProjectCloudService::FREE_GRACE_DAYS; ?> 天内可免费取回；之后需付费解锁取回，满 <?php echo \App\Services\ProjectCloudService::TOTAL_GRACE_DAYS; ?> 天彻底删除。</p>
    <?php endif; ?>
    <p class="muted" style="margin:0">储存端关机或连不上时，用户端会先把文件传到云端，储存端恢复后自动收回本地，然后删掉云端这份。开了「云端保留」的项目会在云端多存一份最新版，储存端离线时也能下载；历史版本仍只在储存端本地。</p>
    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:16px">
        <div class="u-stack tight"><span class="u-help">云端已用</span><span style="font-size:16px"><?php echo $h(\App\Services\ProjectCloudService::human($cloud['used'])); ?><?php if ($cloud['quota'] > 0): ?> / <?php echo $h(\App\Services\ProjectCloudService::human($cloud['quota'])); ?><?php endif; ?></span></div>
        <div class="u-stack tight"><span class="u-help">等储存端接收</span><span style="font-size:16px"><?php echo (int) $cloud['waiting']; ?> 个文件</span></div>
        <div class="u-stack tight"><span class="u-help">云端保留的文件</span><span style="font-size:16px"><?php echo (int) $cloud['mirrored']; ?> 个</span></div>
    </div>
    <p style="margin:0;display:flex;align-items:center;gap:10px;flex-wrap:wrap"><a class="u-btn sm" href="/user/cloud-files"><i class="bi bi-cloud-arrow-down" aria-hidden="true"></i>打开云端文件</a><span class="muted">在网页上按文件夹浏览、在线查看和下载云端里的文件（只读）。</span></p>
    <?php $pv = $cloud['plans'] ?? null; if ($pv): $sub = $pv['sub']; ?>
    <div class="u-stack tight">
        <h3 style="margin:0;font-size:16px">云端扩容</h3>
        <?php if ($sub): ?>
        <p style="margin:0">当前：扩容 <?php echo (int) $sub['gb']; ?> GB ·
            <?php if ($sub['status'] === 'grace'): ?><span class="bad">续费扣款失败，容量保留到 <?php echo $h($sub['grace_until']); ?>，请充值</span>
            <?php elseif ($sub['auto_renew']): ?>连续订阅，<?php echo $h($sub['period_end']); ?> 自动扣 ¥<?php echo $h($sub['renew_price']); ?><?php echo $sub['next_gb'] ? '（届时换成 ' . (int) $sub['next_gb'] . ' GB）' : ''; ?>
            <?php else: ?>单月，<?php echo $h($sub['period_end']); ?> 到期<?php endif; ?></p>
        <?php endif; ?>
        <p class="muted" style="margin:0"><?php echo $h($pv['notice']); ?>当前余额 ¥<?php echo $h($pv['balance']); ?>。<?php echo $pv['can_buy'] ? '' : '扩容只对 Ultra 会员开放。'; ?></p>
        <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:12px">
        <?php foreach ($pv['plans'] as $p): $cur = $sub && $sub['plan'] === $p['key']; ?>
            <div class="u-card pad u-stack tight" style="<?php echo $cur ? 'border-color:var(--u-accent)' : ''; ?>">
                <b style="font-size:16px"><?php echo (int) $p['gb']; ?> GB<?php echo $cur ? ' <span class="u-badge ok">当前</span>' : ''; ?></b>
                <span style="font-size:18px;font-weight:700">¥<?php echo $h($p['sub_price']); ?><small class="muted" style="font-weight:400">/月 连续订阅</small> <s class="muted" style="font-size:12px;font-weight:400">原价 ¥<?php echo $h($p['month_price']); ?></s></span>
                <div style="display:flex;gap:8px;flex-wrap:wrap">
                <?php if ($cur && $sub['auto_renew']): ?>
                    <form method="post" action="/user/storaged-members/cloud-plan" style="margin:0" onsubmit="return confirm('取消后扩容用到 <?php echo $h($sub['period_end']); ?>，到期不再扣费。确定吗？');">
                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="act" value="cancel">
                        <button type="submit" class="u-btn sm">取消自动续费</button></form>
                <?php else: ?>
                    <form method="post" action="/user/storaged-members/cloud-plan" style="margin:0" onsubmit="return confirm('连续订阅 <?php echo (int) $p['gb']; ?> GB：现在扣 ¥<?php echo $h($p['sub_price']); ?>，以后每月自动从余额扣，随时可取消。开通时余额须不少于 ¥<?php echo $h($p['min_balance']); ?>（3 个月）。确定吗？');">
                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="plan" value="<?php echo $h($p['key']); ?>"><input type="hidden" name="auto" value="1">
                        <button type="submit" class="u-btn sm primary"<?php echo $pv['can_buy'] ? '' : ' disabled'; ?>>连续订阅 ¥<?php echo $h($p['sub_price']); ?>/月</button></form>
                <?php endif; ?>
                    <form method="post" action="/user/storaged-members/cloud-plan" style="margin:0" onsubmit="return confirm('购买 <?php echo (int) $p['gb']; ?> GB 一个月，扣 ¥<?php echo $h($p['month_price']); ?>，不自动续费。确定吗？');">
                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="plan" value="<?php echo $h($p['key']); ?>"><input type="hidden" name="auto" value="0">
                        <button type="submit" class="u-btn sm"<?php echo $pv['can_buy'] ? '' : ' disabled'; ?>>单月 ¥<?php echo $h($p['month_price']); ?></button></form>
                </div>
            </div>
        <?php endforeach; ?>
        </div>
    </div>
    <?php endif; ?>
    <?php $tv = $cloud['traffic'] ?? null; if ($tv): $hu = function ($b) { return \App\Services\ProjectCloudService::human($b); }; ?>
    <div class="u-stack tight">
        <h3 style="margin:0;font-size:16px">云端流量（<?php echo $h($tv['month']); ?>）</h3>
        <?php if (!$tv['online_enabled']): ?>
        <p class="muted" style="margin:0">储存端在线时的云端上传还没开放；储存端离线时传到云端照常免费。</p>
        <?php else: ?>
        <p class="muted" style="margin:0">储存端在线时在用户端「云端」页上传才计流量：上传计上传流量，储存端收回这些文件计下载流量。储存端离线时的上传和收回免费。每月 1 号清零<?php echo $tv['free_up_gb'] + $tv['free_down_gb'] > 0 ? '，' . $h($tv['tier_name']) . ' 会员每月送上传 ' . (int) $tv['free_up_gb'] . ' GB、下载 ' . (int) $tv['free_down_gb'] . ' GB' : ''; ?>。</p>
        <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px">
            <div class="u-stack tight"><span class="u-help">上传流量</span><span style="font-size:16px">剩 <?php echo $h($hu($tv['up_left'])); ?> <small class="muted">/ 本月 <?php echo $h($hu($tv['up_total'])); ?></small></span></div>
            <div class="u-stack tight"><span class="u-help">下载流量</span><span style="font-size:16px">剩 <?php echo $h($hu($tv['down_left'])); ?> <small class="muted">/ 本月 <?php echo $h($hu($tv['down_total'])); ?></small></span></div>
        </div>
        <?php if ($tv['subs']): ?>
        <p style="margin:0">本月已买：<?php echo $h(implode('、', array_map(function ($s) { return '上传 ' . $s['up_gb'] . ' GB + 下载 ' . $s['down_gb'] . ' GB' . ($s['auto_renew'] ? '（每月自动续费）' : ''); }, $tv['subs']))); ?></p>
        <?php endif; ?>
        <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:12px">
        <?php foreach ($tv['plans'] as $p): ?>
            <div class="u-card pad u-stack tight">
                <b style="font-size:15px">上传 <?php echo (int) $p['up_gb']; ?> GB + 下载 <?php echo (int) $p['down_gb']; ?> GB</b>
                <span style="font-size:18px;font-weight:700">¥<?php echo $h($p['price']); ?><small class="muted" style="font-weight:400">/月</small></span>
                <div style="display:flex;gap:8px;flex-wrap:wrap">
                    <form method="post" action="/user/storaged-members/cloud-traffic" style="margin:0" onsubmit="return confirm('购买流量包，扣 ¥<?php echo $h($p['price']); ?>，<?php echo $h($tv['month']); ?> 月底前有效，以后每月 1 号自动续费，随时可取消。确定吗？');">
                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="plan" value="<?php echo $h($p['key']); ?>"><input type="hidden" name="auto" value="1">
                        <button type="submit" class="u-btn sm primary">包月 ¥<?php echo $h($p['price']); ?>（自动续费）</button></form>
                    <form method="post" action="/user/storaged-members/cloud-traffic" style="margin:0" onsubmit="return confirm('购买流量包，扣 ¥<?php echo $h($p['price']); ?>，<?php echo $h($tv['month']); ?> 月底前有效，不自动续费。确定吗？');">
                        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="plan" value="<?php echo $h($p['key']); ?>"><input type="hidden" name="auto" value="0">
                        <button type="submit" class="u-btn sm">只买本月</button></form>
                </div>
            </div>
        <?php endforeach; ?>
        </div>
        <?php if ($tv['auto_renew']): ?>
        <form method="post" action="/user/storaged-members/cloud-traffic" style="margin:0" onsubmit="return confirm('取消后本月已买的照常用到月底，下月不再自动扣费。确定吗？');">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>"><input type="hidden" name="act" value="cancel">
            <button type="submit" class="u-btn sm">取消流量包自动续费</button></form>
        <?php endif; ?>
        <p class="muted" style="margin:0">当前余额 ¥<?php echo $h($tv['balance']); ?>。流量包当月有效、可以叠加，月底没用完的作废。</p>
        <?php endif; ?>
    </div>
    <?php endif; ?>
    <?php if (!$cloud['projects']): ?>
        <p class="muted" style="margin:0">储存端还没上报项目列表。请把储存端升级到支持云端的测试版。</p>
    <?php else: ?>
    <div class="user-table-wrap">
        <table class="user-table">
            <thead><tr><th>项目</th><th>共享</th><th>云端占用</th><th>云端保留最新版</th></tr></thead>
            <tbody>
            <?php foreach ($cloud['projects'] as $cp): ?>
                <tr>
                    <td><?php echo $h($cp['name']); ?><?php if ((int) $cp['retain'] === 1): ?><div class="muted" style="font-size:12px">已同步 <?php echo (int) $cp['mirror_count']; ?> 个文件</div><?php endif; ?></td>
                    <td><?php echo $h($cp['share_name'] ?? ''); ?></td>
                    <td><?php echo $h(\App\Services\ProjectCloudService::human($cp['cloud_bytes'])); ?></td>
                    <td>
                        <form method="post" action="/user/storaged-members/cloud-retain" style="margin:0"<?php echo (int) $cp['retain'] === 1 ? ' onsubmit="return confirm(\'关闭后云端这个项目的副本会删掉，储存端离线时就下载不到了。确定吗？\');"' : ''; ?>>
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="project_id" value="<?php echo $h($cp['project_id']); ?>">
                            <input type="hidden" name="on" value="<?php echo (int) $cp['retain'] === 1 ? '0' : '1'; ?>">
                            <button type="submit" class="u-btn sm<?php echo (int) $cp['retain'] === 1 ? '' : ' primary'; ?>"><?php echo (int) $cp['retain'] === 1 ? '已开启 · 关闭' : '开启'; ?></button>
                        </form>
                    </td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</section>
        <?php
        $sdExtra['cloud'] = ['项目云端 <span class="sd-badge">测试</span>', ob_get_clean()];
    } elseif (!empty($cloudAvailable) && empty($cloudRequested)) {
        $sdExtra['cloud'] = ['项目云端 <span class="sd-badge">测试</span>', null];
    }
    $sd = $page;
    $sd['license'] = $license ?? [];
    $sdBase = '/user/storaged-members';
    $sdRole = $deputyOf !== '' ? 'deputy' : 'owner';
    $sdTitle = $deputyOf !== '' ? $deputyOf . ' 的储存端' : '我的储存端';
    include APP_DIR . '/modules/projects/views/user/partials/storaged_detail.php';
    ?>
<?php endif; ?>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
