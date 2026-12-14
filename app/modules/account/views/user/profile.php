<?php
$userTitle = '个人资料';
$userPageHeading = '我的';
$activePage = 'profile';
$role = $_SESSION['user']['role'] ?? 'user';
$roleText = ['user' => '普通用户', 'subadmin' => '子管理员', 'admin' => '管理员'];
$h = function ($v) { return htmlspecialchars((string) $v); };
$parentSubadmin = $parentSubadmin ?? null;
$desktopSessions = $desktopSessions ?? [];
$lastLogin = $_SESSION['user']['last_login_at'] ?? null;
include APP_DIR . '/modules/account/views/user/layout_start.php';
include APP_DIR . '/modules/account/views/user/partials/flash.php';
?>

<style>
.pf-id { display: flex; flex-wrap: wrap; align-items: center; gap: 24px; }
.pf-who { display: flex; align-items: center; gap: 16px; flex: 1 1 300px; min-width: 0; }
.pf-who .u-avatar { width: 64px; height: 64px; font-size: 26px; background: var(--u-accent-soft); color: var(--u-accent-ink); }
.pf-name { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; font-size: 20px; }
.pf-email { color: var(--u-muted); word-break: break-all; }
.pf-stats { margin: 0; flex: 2 1 460px; display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); border-left: 1px solid var(--u-line-soft); }
.pf-stats > div { padding: 4px 20px; display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.pf-stats > div + div { border-left: 1px solid var(--u-line-soft); }
.pf-stats dt { font-size: 12px; color: var(--u-muted); }
.pf-stats dd { margin: 0; font-size: 15px; overflow-wrap: anywhere; }
.pf-row { align-items: stretch; }
@media (max-width: 760px) {
  .pf-stats { border-left: 0; border-top: 1px solid var(--u-line-soft); padding-top: 16px; grid-template-columns: repeat(2, minmax(0, 1fr)); row-gap: 14px; }
  .pf-stats > div { padding: 0 12px 0 0; }
  .pf-stats > div + div { border-left: 0; }
}
</style>

<header class="u-head hide-m">
    <div>
        <h1>个人资料</h1>
        <p>管理账号信息、登录密码和登录过本账号的桌面软件。</p>
    </div>
</header>

<section class="u-card pad-lg pf-id" aria-label="账号概览">
    <div class="pf-who">
        <span class="u-avatar" aria-hidden="true"><?php echo $h(function_exists('mb_substr') ? mb_substr($_SESSION['user']['username'] ?? '', 0, 1) : ''); ?></span>
        <div class="u-stack tight" style="min-width:0">
            <div class="pf-name"><b><?php echo $h($_SESSION['user']['username'] ?? ''); ?></b><span class="u-badge ok"><?php echo $roleText[$role] ?? '普通用户'; ?></span></div>
            <span class="pf-email"><?php echo $h($_SESSION['user']['email'] ?? ''); ?></span>
        </div>
    </div>
    <dl class="pf-stats">
        <?php if ($role === 'subadmin' && !empty($navInviteCode)): ?>
        <div><dt>邀请码</dt><dd class="mono"><?php echo $h($navInviteCode); ?></dd></div>
        <?php elseif ($role === 'user'): ?>
        <div><dt>所属子管理员</dt><dd><?php echo $parentSubadmin ? $h($parentSubadmin['username']) : '<span class="muted" style="font-size:13px">未绑定</span>'; ?></dd></div>
        <?php endif; ?>
        <div><dt>注册时间</dt><dd class="mono"><?php echo $h(date('Y-m-d', strtotime($_SESSION['user']['created_at'] ?? 'now'))); ?></dd></div>
        <div><dt>最后登录</dt><dd class="mono"><?php echo ($lastLogin && $lastLogin !== '0000-00-00 00:00:00') ? $h(date('m-d H:i', strtotime($lastLogin))) : '首次登录'; ?></dd></div>
    </dl>
</section>

<div class="u-row pf-row">
    <form class="u-card pad-lg half u-stack" action="/user/profile/post" method="post" style="gap:16px" aria-labelledby="pfTitle">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <h2 class="u-h2" id="pfTitle">基本资料</h2>
        <div class="u-field"><label class="u-label" for="username">用户名</label><input type="text" id="username" name="username" class="u-input" value="<?php echo $h($_SESSION['user']['username'] ?? ''); ?>"></div>
        <div class="u-field"><label class="u-label" for="email">登录邮箱</label><input type="email" id="email" class="u-input" value="<?php echo $h($_SESSION['user']['email'] ?? ''); ?>" disabled><span class="u-help">邮箱不能修改</span></div>
        <div class="u-field"><label class="u-label" for="zerotier_id">我的节点地址</label><input type="text" id="zerotier_id" name="zerotier_id" class="u-input addr mono" maxlength="10" value="<?php echo $h($_SESSION['user']['zerotier_id'] ?? ''); ?>" placeholder="10 位节点地址" autocomplete="off" spellcheck="false"><span class="u-help">节点接入和商城购买时会自动填这个地址</span></div>
        <div style="display:flex;justify-content:flex-end;margin-top:auto"><button type="submit" class="u-btn primary">保存资料</button></div>
    </form>

    <form class="u-card pad-lg half u-stack" action="/user/profile/password" method="post" id="pwForm" style="gap:16px" aria-labelledby="pwTitle">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <div class="u-stack tight" style="gap:4px">
            <h2 class="u-h2" id="pwTitle">修改密码</h2>
            <span class="u-help">验证码发送到 <b><?php echo $h($_SESSION['user']['email'] ?? ''); ?></b>，改完后其他浏览器和桌面软件需重新登录。</span>
        </div>
        <div class="u-field">
            <label class="u-label" for="pw_email_code">邮箱验证码</label>
            <div style="display:flex;gap:8px">
                <input type="text" id="pw_email_code" name="email_code" class="u-input mono" required inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="6 位验证码" style="flex:1;min-width:0" aria-describedby="pwCodeStatus">
                <button type="button" class="u-btn ghost" id="pwSendCode" style="flex:none;white-space:nowrap;min-width:112px;height:44px">获取验证码</button>
            </div>
            <span class="u-help" id="pwCodeStatus" role="status" aria-live="polite">验证码 5 分钟内有效</span>
        </div>
        <div class="u-field"><label class="u-label" for="new_password">新密码</label><input type="password" id="new_password" name="new_password" class="u-input" required minlength="8" maxlength="72" placeholder="至少 8 位" autocomplete="new-password"></div>
        <div class="u-field"><label class="u-label" for="confirm_password">确认新密码</label><input type="password" id="confirm_password" name="confirm_password" class="u-input" required minlength="8" maxlength="72" placeholder="再次输入新密码" autocomplete="new-password"></div>
        <div style="display:flex;justify-content:flex-end"><button type="submit" class="u-btn primary" id="pwSubmit">验证并修改密码</button></div>
    </form>
</div>
<script>
(function () {
    var form=document.getElementById('pwForm'),send=document.getElementById('pwSendCode'),status=document.getElementById('pwCodeStatus'),code=document.getElementById('pw_email_code');
    var deadline=0,sending=false,timer=null;
    function tick(){
        var left=Math.max(0,Math.ceil((deadline-Date.now())/1000));
        send.disabled=sending||left>0;
        send.textContent=sending?'发送中…':left>0?left+' 秒后重发':'获取验证码';
        if(!left&&timer){clearInterval(timer);timer=null;}
    }
    send.addEventListener('click',async function(){
        if(sending||Date.now()<deadline)return;
        sending=true;tick();status.textContent='正在发送验证码，请稍候…';
        try{
            var body=new URLSearchParams({csrf_token:form.querySelector('input[name="csrf_token"]').value});
            var response=await fetch('/user/profile/password-code',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:body.toString()});
            var result=await response.json();
            status.textContent=result.message||'请求失败，请稍后重试';
            if(result.retry_after>0){deadline=Date.now()+result.retry_after*1000;clearInterval(timer);timer=setInterval(tick,1000);}
            if(result.ok){code.focus();}
        }catch(e){status.textContent='暂时无法获取验证码，请检查网络后重试。';}
        finally{sending=false;tick();}
    });
    form.addEventListener('submit',function(e){
        var p=document.getElementById('confirm_password');
        p.setCustomValidity(p.value!==document.getElementById('new_password').value?'两次新密码输入不一致':'');
        if(!p.reportValidity())e.preventDefault();
    });
    document.getElementById('confirm_password').addEventListener('input',function(){this.setCustomValidity('');});
})();
</script>

<section class="u-card clip">
    <div class="u-card-head" style="flex-direction:column;align-items:flex-start;gap:4px">
        <h2>登录过的桌面软件</h2>
        <span class="muted" style="font-size:13px">储存端和用户端登录后会自动上报节点地址和网络。不认识的设备直接注销。<?php if ($desktopSessions): ?>共 <?php echo count($desktopSessions); ?> 台。<?php endif; ?></span>
    </div>
    <?php if (!$desktopSessions): ?>
        <div class="u-empty"><i class="bi bi-laptop"></i><b>还没有设备登录过</b></div>
    <?php else: ?>
    <div class="u-scroll">
        <table class="u-table">
            <thead><tr><th>设备</th><th>软件</th><th>节点地址</th><th>网络 ID</th><th>最近使用</th><th><span class="sr-only">操作</span></th></tr></thead>
            <tbody>
            <?php foreach ($desktopSessions as $sess): ?>
                <tr>
                    <td><?php echo $h($sess['device_name'] ?: '未命名'); ?></td>
                    <td><span class="u-badge <?php echo $sess['product'] === 'client' ? '' : 'ok'; ?>"><?php echo $sess['product'] === 'client' ? '用户端' : '储存端'; ?></span></td>
                    <td class="<?php echo !empty($sess['zerotier_address']) ? 'mono' : 'muted'; ?>"><?php echo !empty($sess['zerotier_address']) ? $h($sess['zerotier_address']) : '—'; ?></td>
                    <td class="<?php echo !empty($sess['zerotier_nwids']) ? 'mono' : 'muted'; ?>"><?php echo !empty($sess['zerotier_nwids']) ? $h($sess['zerotier_nwids']) : '—'; ?></td>
                    <td class="muted"><?php echo !empty($sess['last_used_at']) ? $h($sess['last_used_at']) : '—'; ?></td>
                    <td class="acts">
                        <form action="/user/profile/revoke-desktop" method="post" onsubmit="return confirm('注销后该设备需要重新登录');">
                            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                            <input type="hidden" name="token_id" value="<?php echo (int) $sess['id']; ?>">
                            <button type="submit" class="u-btn sm ghost danger">注销</button>
                        </form>
                    </td>
                </tr>
            <?php endforeach; ?>
            </tbody>
        </table>
    </div>
    <?php endif; ?>
</section>

<nav class="u-card clip u-menu only-m" aria-label="更多功能">
    <?php if ($role !== 'admin'): ?>
    <a href="/user/storaged-members"><span class="ic"><i class="bi bi-pc-display"></i></span><span class="grow"><span>储存端授权与成员</span></span><?php if (($navPendingStoraged ?? 0) > 0): ?><span class="u-count"><?php echo (int) $navPendingStoraged; ?> 待批准</span><?php else: ?><i class="bi bi-chevron-right"></i><?php endif; ?></a>
    <?php endif; ?>
    <a href="/user/orders"><span class="ic"><i class="bi bi-receipt"></i></span><span class="grow">订单与流水</span><i class="bi bi-chevron-right"></i></a>
    <a href="/user/node-management"><span class="ic"><i class="bi bi-hdd-network"></i></span><span class="grow">节点接入</span><i class="bi bi-chevron-right"></i></a>
    <?php if ($role === 'subadmin'): ?>
    <a href="/user/routers"><span class="ic"><i class="bi bi-router"></i></span><span class="grow">路由器管理</span><i class="bi bi-chevron-right"></i></a>
    <a href="/user/mesh-devices"><span class="ic"><i class="bi bi-pc-display"></i></span><span class="grow">组网助手</span><i class="bi bi-chevron-right"></i></a>
    <a href="/user/node-pricing"><span class="ic"><i class="bi bi-tag"></i></span><span class="grow">节点定价</span><i class="bi bi-chevron-right"></i></a>
    <?php endif; ?>
    <a href="/projects"><span class="ic"><i class="bi bi-download"></i></span><span class="grow">下载 XT 软件</span><i class="bi bi-chevron-right"></i></a>
    <?php if ($role === 'admin'): ?>
    <a href="/admin/dashboard"><span class="ic"><i class="bi bi-shield-check"></i></span><span class="grow">管理员控制台</span><i class="bi bi-chevron-right"></i></a>
    <?php endif; ?>
</nav>

<a href="/logout" class="u-card only-m" style="display:flex;align-items:center;justify-content:center;min-height:52px;color:var(--u-bad-ink);font-size:15px">退出登录</a>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
