<?php
$releaseFile=dirname(APP_DIR).'/downloads/router/manifest.json';
$latest=is_file($releaseFile)?(json_decode(file_get_contents($releaseFile),true)?:[]):[];
$releaseVersion=is_string($latest['version']??null)&&preg_match('/^[0-9]+\.[0-9]+\.[0-9]+$/D',$latest['version'])?$latest['version']:'1.0.6';
$h=static function($v){return htmlspecialchars((string)$v,ENT_QUOTES,'UTF-8');};
if($isAdmin){$adminTitle='路由器管理';include APP_DIR . '/modules/admin/views/admin/layout_start.php';}
else{$userTitle='我的路由器';$activePage='routers';include APP_DIR . '/modules/account/views/user/layout_start.php';}
?>
<style>
.kr-wrap{max-width:1160px;margin:0 auto;color:var(--admin-text,#17233b)}.kr-top{display:flex;justify-content:space-between;gap:16px;align-items:center;flex-wrap:wrap;margin-bottom:24px}.kr-wrap h1{font-size:25px;margin:0 0 8px}.kr-muted{color:var(--admin-text-muted,#6b7280);font-size:13px;line-height:1.8}.kr-card{background:var(--admin-card,#fff);border:1px solid var(--admin-border,#e5eaf2);border-radius:14px;padding:24px;margin:0 0 20px}.kr-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:20px}.kr-card h2{font-size:18px;margin:0 0 12px}.kr-badge{display:inline-block;border-radius:20px;background:#edf3ff;color:#2457d6;padding:3px 10px;font-size:12px}.kr-nets{display:grid;gap:10px;margin:16px 0}.kr-net{display:flex;gap:12px;padding:12px;border:1px solid var(--admin-border,#e5eaf2);border-radius:8px;align-items:center}.kr-actions{display:flex;gap:10px;flex-wrap:wrap;margin-top:16px}.kr-wrap code{overflow-wrap:anywhere}.kr-info{padding:12px 14px;background:var(--admin-bg,#f4f7fc);border-radius:8px}.kr-select{padding:9px;border:1px solid #ccd5e3;border-radius:7px;background:var(--admin-card,#fff);color:inherit}.kr-empty{text-align:center;padding:48px 24px}@media(max-width:850px){.kr-grid{grid-template-columns:1fr}.kr-card{padding:18px}}
</style>
<div class="kr-wrap">
<div class="kr-top"><div><h1><?= $isAdmin?'路由器管理':'我的路由器' ?> <span class="kr-badge">QWRT 正式版</span></h1><div class="kr-muted">管理设备连接、网络选择及插件更新；配置将在设备上线后自动应用。</div></div><a class="btn btn-primary" href="<?= $h('/downloads/router/luci-app-kjrouter_'.$releaseVersion.'_all.ipk') ?>">下载正式插件</a></div>
<?php if(!empty($_SESSION['success'])): ?><div class="kr-card" role="status"><?= $h($_SESSION['success']) ?></div><?php unset($_SESSION['success']);endif; ?>
<?php if(!empty($_SESSION['error'])): ?><div class="kr-card" role="alert"><?= $h($_SESSION['error']) ?></div><?php unset($_SESSION['error']);endif; ?>
<div class="kr-card kr-muted">首次使用：在路由器的软件包页面安装插件，在「VPN → XT网络管理」登录本站账号，设备会自动出现在这里。适配目标：京东云 AX1800 Pro / QWRT R24.5.1。插件需要固件源提供 Python 3、ZeroTier 等依赖；请勿强制忽略依赖安装。</div>
<?php if(!$devices): ?><div class="kr-card kr-empty"><h2>还没有绑定的路由器</h2><p class="kr-muted">安装插件并登录后，即可在这里选择网络及远程管理。</p></div><?php endif; ?>
<div class="kr-grid">
<?php foreach($devices as $r): $cfg=json_decode($r['config_json'],true)?:[];$status=json_decode($r['status_json'],true)?:[];$online=empty($r['revoked_at'])&&strtotime($r['last_seen_at']??'')>time()-90; ?>
<section class="kr-card"><h2><?= $h($r['name']) ?> <span class="kr-badge"><?= !empty($r['revoked_at'])?'已解除绑定':($online?'在线':'离线') ?></span></h2>
<div class="kr-muted"><?= $h($status['model']??'等待设备上报') ?><br>ZeroTier ID：<code><?= $h($r['address']) ?></code><?= $isAdmin?' · 账号 #'.(int)$r['user_id']:'' ?><br>最近同步：<?= $h($r['last_seen_at']?:'尚未同步') ?><br>插件版本：<?= $h($status['version']??'未知') ?> · 最新正式版：<?= $h($latest['version']??'暂无') ?><br> <?= (int)$r['applied_rev']===(int)$r['config_rev']?'配置已同步':'配置等待应用' ?></div>
<div class="kr-info" style="margin-top:16px">
<strong style="font-size:13px">ZeroTier IP 地址<?= !$online?'（最近上报）':'' ?></strong>
<?php if(!empty($status['networks'])): ?>
<?php foreach($status['networks'] as $connection):
    $networkName=$connection['id'];foreach($networks[$r['id']] as $available){if($available['network_id']===$connection['id']){$networkName=$available['name'];break;}}
    $connectionLabel=['OK'=>'已连接','ACCESS_DENIED'=>'待授权','REQUESTING_CONFIGURATION'=>'获取配置中','NOT_FOUND'=>'网络不存在','PORT_ERROR'=>'网卡异常'][$connection['status']]??$connection['status'];
?>
<div style="padding-top:12px;overflow-wrap:anywhere"><div class="kr-muted"><?= $h($networkName) ?> · <?= $h($connectionLabel) ?></div><?php if(in_array($connection['forwarding']??'',['paused','error','partial'],true)): ?><div class="kr-muted" style="color:#b45309"><?= ($connection['forwarding']??'')==='partial'?'部分路由已忽略：':'转发已暂停：' ?><?= $h($connection['reason']??'请检查冲突详情') ?></div><?php endif; ?><div style="font-size:17px;font-weight:600;margin-top:3px"><code style="user-select:all"><?= $h(trim((string)($connection['ip']??''))!==''?$connection['ip']:'尚未分配 IP') ?></code></div><div class="kr-muted">网络 ID：<code><?= $h($connection['id']) ?></code></div></div>
<?php endforeach; ?>
<?php else: ?><p class="kr-muted" style="margin-bottom:0">尚未上报 IP，请等待设备同步；加入网络并取得地址后显示。</p><?php endif; ?>
</div>
<?php if(!empty($status['message'])): ?><p class="kr-info kr-muted"><?= $h($status['message']) ?></p><?php endif; ?>
<?php if(!empty($status['update_state'])): ?><p class="kr-muted">升级状态：<?= $h($status['update_state']) ?></p><?php endif; ?>
<form method="post" action="<?= $base ?>/save">
<input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="id" value="<?= (int)$r['id'] ?>">
<div style="margin-top:18px"><label for="mode-<?= (int)$r['id'] ?>">工作模式</label> <select class="kr-select" id="mode-<?= (int)$r['id'] ?>" name="mode"><option value="main" <?= ($cfg['mode']??'main')==='main'?'selected':'' ?>>主路由</option><option value="bypass" <?= ($cfg['mode']??'')==='bypass'?'selected':'' ?>>旁路由</option></select></div>
<p class="kr-muted">主路由：终端经本路由器访问所选网络。旁路由：还需在主路由设置静态路由，或将终端网关指向旁路由。不会修改现有 DHCP、WAN 或 LAN 地址。</p>
<div class="kr-nets">
<?php foreach($networks[$r['id']] as $n): $active=\App\Services\RouterService::active($n); ?>
<label class="kr-net"><input type="checkbox" name="networks[]" value="<?= $h($n['network_id']) ?>" <?= in_array($n['network_id'],$cfg['networks']??[],true)&&$active?'checked':'' ?> <?= !$active?'disabled':'' ?>><span><strong><?= $h($n['name']) ?></strong><span class="kr-muted" style="display:block"><code><?= $h($n['network_id']) ?></code><br><?= $active?'有效期：'. $h($n['expiry_date']?:'长期有效'):'已失效，不可连接' ?></span></span></label>
<?php endforeach; ?>
<?php if(!$networks[$r['id']]): ?><p class="kr-muted">该账号暂无拥有或获分配的网络。</p><?php endif; ?>
</div>

<?php if(str_contains((string)($status['version']??''),'-beta')): ?><p class="kr-muted">当前测试版需下载正式插件，在路由器「系统 → 软件包」上传安装一次；之后支持正式版在线升级。</p><?php endif; ?>
<div class="kr-actions"><button class="btn btn-primary" name="action" value="save" <?= !empty($r['revoked_at'])?'disabled':'' ?>>保存连接设置</button><button class="btn btn-outline-primary" name="action" value="update" <?= !empty($r['revoked_at'])?'disabled':'' ?> onclick="return confirm('检查并升级到兼容的新正式版？升级期间连接可能短暂中断。')">检查并升级插件</button></div>
<div class="kr-actions"><a class="btn btn-outline-primary" href="/router-console/<?= (int)$r['id'] ?>/cgi-bin/luci/" target="_blank" rel="noopener">进入路由器后台</a><button class="btn btn-outline-danger" name="action" value="revoke" onclick="return confirm('解除该设备登录并撤销其连接授权？')">解除设备登录</button></div>
</form></section>
<?php endforeach; ?>
</div></div>
<?php include ($isAdmin ? APP_DIR.'/modules/admin/views/admin/layout_end.php' : APP_DIR.'/modules/account/views/user/layout_end.php'); ?>
