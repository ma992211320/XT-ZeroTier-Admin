<?php
$userTitle = '路由器管理';
$userPageHeading = '路由器管理';
$activePage = 'routers';
$userExtraHead = ($userExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/user-routers.css?v=20261027a">';
$h = static function ($v) { return htmlspecialchars((string) $v, ENT_QUOTES, 'UTF-8'); };
$releaseFile = dirname(APP_DIR) . '/downloads/router/manifest.json';
$latest = is_file($releaseFile) ? (json_decode(file_get_contents($releaseFile), true) ?: []) : [];
$releaseVersion = is_string($latest['version'] ?? null) && preg_match('/^[0-9]+\.[0-9]+\.[0-9]+$/D', $latest['version']) ? $latest['version'] : '1.0.6';
$pluginUrl = '/downloads/router/luci-app-kjrouter_'.$releaseVersion.'_all.ipk';
$connLabels = ['OK' => ['已连接', 'ok'], 'ACCESS_DENIED' => ['待授权', 'warn'], 'REQUESTING_CONFIGURATION' => ['获取配置中', 'warn'], 'NOT_FOUND' => ['网络不存在', 'bad'], 'PORT_ERROR' => ['网卡异常', 'bad']];
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
if (($_GET['add'] ?? '') === '1') {
    include APP_DIR . '/modules/router/views/user/router_install.php';
    include APP_DIR . '/modules/account/views/user/layout_end.php';
    return;
}
?>
<?php
// 每台路由器一行，点「设置」展开配置
$rows = [];
$stat = ['online' => 0, 'exit' => 0, 'upgrade' => 0];
foreach ($devices as $r) {
    $status = json_decode($r['status_json'], true) ?: [];
    $revoked = !empty($r['revoked_at']);
    $online = !$revoked && strtotime($r['last_seen_at'] ?? '') > time() - 90;
    $version = $status['version'] ?? '';
    $canUpgrade = $version !== '' && !empty($latest['version']) && version_compare($latest['version'], $version, '>');
    $fwdIssue = false;
    foreach ($status['networks'] ?? [] as $c) {
        if (in_array($c['forwarding'] ?? '', ['paused', 'error', 'partial'], true) || ($c['status'] ?? '') !== 'OK') {
            $fwdIssue = true;
        }
    }
    $stat['online'] += $online ? 1 : 0;
    $stat['exit'] += !empty($status['exit_text']) ? 1 : 0;
    $stat['upgrade'] += $canUpgrade ? 1 : 0;
    $rows[] = compact('r', 'status', 'revoked', 'online', 'version', 'canUpgrade', 'fwdIssue');
}
$ago = static function ($time) {
    if (!$time) {
        return '尚未同步';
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
    return floor($sec / 86400) . ' 天前';
};
?>
<header class="u-head">
    <div>
        <div class="u-title-row"><h1>路由器管理</h1><span class="u-badge warn">QWRT 正式版</span></div>
        <p>选择要连接的网络、切换工作模式、升级插件。配置在设备上线后自动应用。</p>
    </div>
    <div class="u-head-acts"><a class="u-btn primary" href="/user/routers?add=1"><i class="bi bi-plus-lg" aria-hidden="true"></i>添加路由器</a><a class="u-btn" href="<?php echo $pluginUrl; ?>"><i class="bi bi-download" aria-hidden="true"></i>下载正式插件 <?php echo $h($releaseVersion); ?></a></div>
</header>

<?php if (!$devices): ?>
<section class="u-card pad-lg u-stack" style="gap:24px">
    <div class="u-empty" style="padding:16px 0 0"><i class="bi bi-router"></i><b>还没有绑定的路由器</b><span>按下面三步操作，设备会自动出现在这里。</span></div>
    <div class="u-steps">
        <div class="u-step"><span class="n">1</span><div><b>安装插件</b><small>通过「添加路由器」获取 TTYD 在线安装命令，或使用「系统 → 软件包」安装。</small></div></div>
        <div class="u-step"><span class="n">2</span><div><b>登录本站账号</b><small>打开「VPN → XT网络管理」，用本站邮箱和密码登录。</small></div></div>
        <div class="u-step"><span class="n">3</span><div><b>选择网络</b><small>回到本页刷新，勾选要连接的网络并保存。</small></div></div>
    </div>
    <p class="u-alert tip" style="margin:0"><i class="bi bi-info-circle" aria-hidden="true"></i><span>适配京东云 AX1800 Pro / QWRT R24.5.1。固件源需提供 Python 3、ZeroTier 等依赖，请勿强制忽略依赖安装。</span></p>
</section>
<?php else: ?>
<div class="kr-stats">
    <div class="u-card"><span>路由器</span><b><?php echo count($rows); ?> 台</b></div>
    <div class="u-card"><span>在线</span><b class="<?php echo $stat['online'] ? 'is-ok' : ''; ?>"><?php echo $stat['online']; ?> 台</b></div>
    <div class="u-card"><span>走出口</span><b><?php echo $stat['exit']; ?> 台</b></div>
    <div class="u-card"><span>可升级</span><b class="<?php echo $stat['upgrade'] ? 'u-warn-text' : ''; ?>"><?php echo $stat['upgrade']; ?> 台</b></div>
</div>

<section class="u-card clip kr-list" aria-label="路由器列表">
    <div class="kr-line kr-line-head" aria-hidden="true"><span>路由器</span><span>ZeroTier ID</span><span>网络与 IP</span><span>模式</span><span>最近同步</span><span class="kr-right">操作</span></div>
<?php foreach ($rows as $row):
    extract($row);
    $cfg = json_decode($r['config_json'], true) ?: [];
    $synced = (int) $r['applied_rev'] === (int) $r['config_rev'];
    $mode = $cfg['mode'] ?? 'main';
    $rid = (int) $r['id'];
    $available = $networks[$r['id']];
    $netNames = array_column($available, 'name', 'network_id');
    $assignment = $deviceUpdates[$rid] ?? null;
    $targetVersion = $assignment['version'] ?? '';
    $updateReport = $status['device_update'] ?? [];
    $reportedState = isset($assignment['id']) && ($updateReport['id'] ?? '') === $assignment['id'] ? ($updateReport['state'] ?? '') : '';
    $testInstalled = $targetVersion !== '' && version_compare($version, $targetVersion, '>=');
    $testUpdateState = match (true) {
        $testInstalled => '已安装',
        $online && $reportedState === 'installing' => '正在安装',
        $reportedState === 'failed' => '安装失败',
        ($status['device_updates'] ?? false) !== true => '等待首次安装支持定向更新的插件',
        !$online => '等待设备上线',
        default => '等待设备同步',
    };
?>
    <details class="kr-row" id="router-<?php echo $rid; ?>">
        <summary class="kr-line">
            <span class="kr-name">
                <span class="u-dot<?php echo $online ? '' : ' off'; ?>" title="<?php echo $revoked ? '已解除绑定' : ($online ? '在线' : '离线'); ?>"></span>
                <span class="kr-name-text">
                    <b><?php echo $h($r['name']); ?></b>
                    <small><?php echo $h($status['model'] ?? '等待设备上报'); ?><?php echo $version !== '' ? ' · v' . $h($version) : ''; ?>
                        <?php if ($revoked): ?><span class="u-badge bad">已解除绑定</span><?php elseif (!$online): ?><span class="u-badge">离线</span><?php endif; ?>
                        <?php if ($canUpgrade): ?><span class="u-badge warn">可升级</span><?php endif; ?>
                        <?php if (!$synced && !$revoked): ?><span class="u-badge warn">等待应用</span><?php endif; ?>
                    </small>
                </span>
            </span>
            <span class="mono kr-addr"><?php echo $h($r['address']); ?></span>
            <span class="kr-nets">
                <?php foreach ($status['networks'] ?? [] as $c): $ip = trim(preg_replace('#/\d+$#', '', (string) ($c['ip'] ?? ''))); ?>
                <span class="kr-chip<?php echo ($c['status'] ?? '') === 'OK' ? '' : ' warn'; ?>" title="<?php echo $h(($netNames[$c['id']] ?? $c['id']) . ' · ' . ($c['ip'] ?? '')); ?>"><span><?php echo $h($netNames[$c['id']] ?? $c['id']); ?></span><b class="mono"><?php echo $h($ip !== '' ? $ip : ($connLabels[$c['status']][0] ?? $c['status'])); ?></b></span>
                <?php endforeach; ?>
                <?php if (empty($status['networks'])): ?><span class="muted kr-small">尚未上报 IP</span><?php endif; ?>
                <?php if ($fwdIssue): ?><span class="u-badge warn">连接异常</span><?php endif; ?>
            </span>
            <span class="kr-mode"><?php echo $mode === 'bypass' ? '旁路由' : '主路由'; ?><small class="<?php echo !empty($status['exit_text']) ? 'is-ok' : ''; ?>"><?php echo $h(!empty($status['exit_text']) ? $status['exit_text'] : (($cfg['exit_mode'] ?? 'smart') === 'all' ? '全部走出口 · 未选出口' : '智能分流 · 未选出口')); ?></small></span>
            <span class="kr-small<?php echo $online || $revoked ? '' : ' u-warn-text'; ?>" title="<?php echo $h($r['last_seen_at'] ?? ''); ?>"><?php echo $h($ago($r['last_seen_at'] ?? '')); ?></span>
            <span class="kr-right kr-line-acts">
                <?php if (!$revoked): ?>
                <a class="u-btn sm" href="/router-console/<?php echo $rid; ?>/cgi-bin/luci/" target="_blank" rel="noopener"<?php echo $online ? '' : ' aria-disabled="true" title="设备离线时无法打开后台"'; ?>><i class="bi bi-box-arrow-up-right" aria-hidden="true"></i>后台</a>
                <?php endif; ?>
                <span class="u-btn sm kr-toggle">设置<i class="bi bi-chevron-down" aria-hidden="true"></i></span>
            </span>
        </summary>

        <form class="kr-panel" method="post" action="/user/routers/save">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <input type="hidden" name="id" value="<?php echo $rid; ?>">
            <input type="hidden" name="revoke_unlocked" value="">
            <div class="kr-cols">
                <div class="u-stack" style="gap:16px">
                    <div class="u-stack tight">
                        <label class="u-label" for="router-name-<?php echo $rid; ?>">路由器名称</label>
                        <div class="kr-rename"><input class="u-input" id="router-name-<?php echo $rid; ?>" name="device_name" value="<?php echo $h($r['name']); ?>" maxlength="100"<?php echo $revoked ? ' disabled' : ''; ?>><button class="u-btn" name="action" value="rename"<?php echo $revoked ? ' disabled' : ''; ?>>改名</button></div>
                    </div>
                    <fieldset class="u-stack tight"<?php echo $revoked ? ' disabled' : ''; ?>>
                        <legend class="u-label">工作模式</legend>
                        <div class="kr-seg">
                            <label><input type="radio" name="mode" value="main" <?php echo $mode !== 'bypass' ? 'checked' : ''; ?>><span>主路由</span></label>
                            <label><input type="radio" name="mode" value="bypass" <?php echo $mode === 'bypass' ? 'checked' : ''; ?>><span>旁路由</span></label>
                        </div>
                        <span class="u-help">主路由：终端经本路由器访问网络；旁路由：需在主路由加静态路由或改终端网关。都不会改 DHCP、WAN、LAN 地址。</span>
                    </fieldset>
                </div>
                <fieldset class="u-stack tight"<?php echo $revoked ? ' disabled' : ''; ?>>
                    <legend class="u-label">走出口时</legend>
                    <div class="kr-seg">
                        <label><input type="radio" name="exit_mode" value="smart" <?php echo ($cfg['exit_mode'] ?? 'smart') !== 'all' ? 'checked' : ''; ?>><span>智能分流</span></label>
                        <label><input type="radio" name="exit_mode" value="all" <?php echo ($cfg['exit_mode'] ?? '') === 'all' ? 'checked' : ''; ?>><span>全部走出口</span></label>
                    </div>
                    <span class="u-help">智能分流：国内直连，国外经出口；全部走出口：局域网所有上网流量都从出口出去。出口在网络详情的「出口」列里选，连不上会自动恢复直连。</span>
                    <?php if (!empty($status['exit_text'])): ?><span class="u-badge ok" style="align-self:flex-start">当前：<?php echo $h($status['exit_text']); ?></span><?php endif; ?>
                </fieldset>
                <fieldset class="u-stack tight"<?php echo $revoked ? ' disabled' : ''; ?>>
                    <legend class="u-label">连接的网络</legend>
                    <?php foreach ($available as $n): $active = \App\Services\RouterService::active($n); ?>
                    <label class="u-opt kr-net">
                        <input type="checkbox" name="networks[]" value="<?php echo $h($n['network_id']); ?>" <?php echo in_array($n['network_id'], $cfg['networks'] ?? [], true) && $active ? 'checked' : ''; ?> <?php echo $active ? '' : 'disabled'; ?>>
                        <span class="grow"><b><?php echo $h($n['name']); ?></b></span>
                        <?php if (!$active): ?><span class="u-badge bad">已失效</span>
                        <?php elseif (empty($n['expiry_date'])): ?><span class="u-badge ok">长期</span>
                        <?php else: ?><span class="muted kr-small">至 <?php echo $h(substr($n['expiry_date'], 0, 10)); ?></span><?php endif; ?>
                    </label>
                    <?php endforeach; ?>
                    <?php if (!$available): ?><p class="u-alert warn" style="margin:0"><i class="bi bi-exclamation-triangle" aria-hidden="true"></i><span>该账号暂无拥有或获分配的网络，先到「我的网络」创建或购买。</span></p><?php endif; ?>
                </fieldset>
            </div>

            <?php
            $notes = [];
            foreach ($status['networks'] ?? [] as $c) {
                $fwd = $c['forwarding'] ?? '';
                $label = $connLabels[$c['status']] ?? [$c['status'], ''];
                if (($c['status'] ?? '') !== 'OK') {
                    $notes[] = ($netNames[$c['id']] ?? $c['id']) . '：' . $label[0];
                }
                if (in_array($fwd, ['paused', 'error', 'partial'], true)) {
                    $notes[] = ($netNames[$c['id']] ?? $c['id']) . '：' . ($fwd === 'partial' ? '部分路由已忽略，' : '转发已暂停，') . ($c['reason'] ?? '请检查冲突详情');
                }
            }
            ?>
            <?php foreach ($notes as $note): ?><p class="u-alert warn" style="margin:0"><i class="bi bi-exclamation-triangle" aria-hidden="true"></i><span><?php echo $h($note); ?></span></p><?php endforeach; ?>
            <?php if (!empty($status['message'])): ?><p class="u-alert tip" style="margin:0"><i class="bi bi-info-circle" aria-hidden="true"></i><span><?php echo $h($status['message']); ?></span></p><?php endif; ?>
            <?php if (!empty($status['ai_health']['summary'])): ?><p class="muted kr-small">AI 自检：<?php echo $h($status['ai_health']['summary']); ?></p><?php endif; ?>
            <?php if (!empty($status['update_state'])): ?><p class="muted kr-small" style="margin:0">升级状态：<?php echo $h($status['update_state']); ?></p><?php endif; ?>
            <?php if ($targetVersion !== '' && !$revoked): ?>
            <p class="muted kr-small" style="margin:0">定向测试更新 <?php echo $h($targetVersion . ' · ' . $testUpdateState); ?><?php if (!$testInstalled && $reportedState === 'failed' && !empty($updateReport['message'])): ?> · <?php echo $h($updateReport['message']); ?><?php endif; ?></p>
            <?php endif; ?>
            <?php if (str_contains($version, '-beta')): ?><p class="u-alert tip" style="margin:0">当前测试版需下载正式插件，在路由器「系统 → 软件包」上传安装一次；之后支持正式版在线升级。</p><?php endif; ?>

            <div class="kr-acts">
                <?php if(version_compare($version,'1.1.12','>=')): ?><button class="u-btn" name="action" value="ai_check" <?php echo !$online||$revoked?'disabled':''; ?>>AI 自检与修复</button><?php endif; ?>
                <button class="u-btn primary" name="action" value="save" <?php echo $revoked ? 'disabled' : ''; ?>>保存连接设置</button>
                <button class="u-btn" name="action" value="update" <?php echo $revoked ? 'disabled' : ''; ?> onclick="return confirm('检查并升级到兼容的新正式版？升级期间连接可能短暂中断。')"><i class="bi bi-arrow-up-circle" aria-hidden="true"></i>检查并升级插件</button>
                <span class="kr-sep" aria-hidden="true"></span>
                <input class="u-input kr-target" name="target_ip" inputmode="decimal" placeholder="目标 IP（可选）" maxlength="45" aria-label="检测目标 IP（可选）"<?php echo !$online ? ' disabled' : ''; ?>>
                <button type="button" class="u-btn kr-diagnose"<?php echo !$online ? ' disabled' : ''; ?>><i class="bi bi-activity" aria-hidden="true"></i>检测连接</button>
                <span class="kr-grow" aria-hidden="true"></span>
                <span class="kr-danger">
                    <span class="kr-danger-hint" aria-live="polite">危险操作已锁定</span>
                    <button type="button" class="u-btn sm kr-unlock" aria-pressed="false"><i class="bi bi-lock" aria-hidden="true"></i><span>解锁</span></button>
                    <button class="u-btn sm kr-revoke" name="action" value="revoke" disabled>解除设备登录</button>
                </span>
            </div>
            <div class="kr-diagnostic u-alert tip" role="status" aria-live="polite" hidden></div>
        </form>
    </details>
<?php endforeach; ?>
</section>

<p class="u-alert tip" style="margin:0"><i class="bi bi-info-circle" aria-hidden="true"></i><span>添加新设备：<a href="/user/routers?add=1">查看安装教程</a>，安装正式插件后，在「VPN → XT网络管理」登录本账号即可。</span></p>
<?php endif; ?>

<script>
(function(){
  // 保存后跳回 #router-ID 时展开那一行
  var hashId=location.hash.slice(1);
  if(/^router-\d+$/.test(hashId)){var hit=document.getElementById(hashId);if(hit){hit.open=true;}}

  // 解除设备登录：先解锁，10 秒内不点就自动锁回，点了还要再确认一次
  document.querySelectorAll('.kr-row form').forEach(function(form){
    var unlock=form.querySelector('.kr-unlock'),revoke=form.querySelector('.kr-revoke'),hint=form.querySelector('.kr-danger-hint'),flag=form.querySelector('[name="revoke_unlocked"]'),zone=form.querySelector('.kr-danger'),timer=null,left=0;
    function lock(){clearInterval(timer);timer=null;revoke.disabled=true;flag.value='';zone.classList.remove('is-open');unlock.setAttribute('aria-pressed','false');unlock.querySelector('span').textContent='解锁';unlock.querySelector('i').className='bi bi-lock';hint.textContent='危险操作已锁定';}
    unlock.addEventListener('click',function(){
      if(timer){lock();return;}
      left=10;revoke.disabled=false;flag.value='1';zone.classList.add('is-open');unlock.setAttribute('aria-pressed','true');unlock.querySelector('span').textContent='锁回';unlock.querySelector('i').className='bi bi-unlock';hint.textContent=left+' 秒后自动锁回';
      timer=setInterval(function(){left--;if(left<=0){lock();}else{hint.textContent=left+' 秒后自动锁回';}},1000);
    });
    revoke.addEventListener('click',function(event){
      if(revoke.disabled||!confirm('确定解除这台路由器的登录？\n解除后会撤销它在所有网络的连接授权，需要在路由器上重新登录才能恢复。')){event.preventDefault();lock();}
    });
    form.addEventListener('submit',function(event){var s=event.submitter;if(!s||s.value!=='revoke'){flag.value='';}});
  });

  function render(report){
    var lines=['检测时间：'+(report.checked_at||'刚刚'),'ZeroTier：'+(report.node_online?'在线':'离线')];
    var expected=report.expected_moons||[],joined=report.joined_moons||[],missing=expected.filter(function(id){return joined.indexOf(id)<0;});
    lines.push('Moon：'+(expected.length?(missing.length?'缺少 '+missing.join('、'):'已加入 '+expected.join('、')):'未选择网络'));
    (report.networks||[]).forEach(function(n){lines.push('网络 '+n.id+'：'+(n.status||'未知')+' · '+(n.ip||'未分配 IP')+' · 转发 '+(n.forwarding||'待确认'));});
    var fw=report.firewall||{};
    lines.push('防火墙：网卡 '+(fw.devices_match?'正常':'异常')+'；LAN→ZeroTier '+(fw.lan_to_zt?'正常':'异常')+'；ZeroTier→LAN '+(fw.zt_to_lan?'正常':'异常')+'；路由器 ping '+(fw.router_ping?'允许':'未允许')+'；LuCI 网页访问 '+(fw.router_web===undefined?'需升级插件':fw.router_web?'允许':'未允许'));
    if(report.target){lines.push('目标 '+report.target.ip+'：'+(report.target.ping_ok?'ping 通':'未响应 ICMP（也可能是目标禁止 ping）'));lines.push('路由：'+report.target.route);}
    return lines.join('\n');
  }
  document.querySelectorAll('.kr-diagnose').forEach(function(button){
    var form=button.closest('form'),targetInput=form.querySelector('[name="target_ip"]');
    targetInput.addEventListener('keydown',function(event){if(event.key==='Enter'){event.preventDefault();button.click();}});
    button.addEventListener('click',async function(){
    var box=form.querySelector('.kr-diagnostic'),data=new FormData();
    data.set('csrf_token',form.querySelector('[name="csrf_token"]').value);
    data.set('id',form.querySelector('[name="id"]').value);
    data.set('target_ip',targetInput.value.trim());
    button.disabled=true;box.hidden=false;box.textContent='正在检测，请稍候…';
    try{
      var response=await fetch('/user/routers/diagnose',{method:'POST',body:data,credentials:'same-origin'}),result=await response.json();
      box.textContent=result.ok?render(result.data):(result.message||'检测失败，请稍后重试');
    }catch(error){box.textContent='检测请求失败，请稍后重试';}
    finally{button.disabled=false;}
  });});
})();
</script>
<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
