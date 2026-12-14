<?php
$tabs=['profile'=>'个人资料','password'=>'修改密码','devices'=>'登录设备'];
$adminTitle=$tabs[$tab];$adminPageHeading=$adminTitle;
if ($tab === 'profile') {
    $adminExtraHead = '<style>
    .account-profile-grid{display:grid;grid-template-columns:minmax(0,1.7fr) minmax(280px,1fr);gap:20px;align-items:start}
    .account-profile-grid>*{min-width:0}.account-profile-side{display:flex;flex-direction:column;gap:20px}
    .account-profile-fields{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:20px}
    .account-profile-fields .pa-field{min-width:0}.account-profile-fields .form-control{min-height:42px}
    .account-profile-fields .form-control[readonly]{background:var(--admin-bg);color:var(--admin-text-muted)}
    .account-profile-identity{display:flex;gap:14px;align-items:center}.account-profile-avatar{width:52px;height:52px;border-radius:14px;background:var(--admin-primary-soft);color:var(--admin-primary);display:flex;align-items:center;justify-content:center;font-size:23px;font-weight:700;flex:none}
    .account-profile-identity strong{display:block;font-size:17px;color:var(--admin-text);overflow-wrap:anywhere}.account-profile-identity p{margin:4px 0 0;color:var(--admin-text-muted);font-size:13px;overflow-wrap:anywhere}
    .account-profile-save{justify-content:flex-end;padding:16px 20px}.account-profile-help{font-size:12px;color:var(--admin-text-muted);font-weight:400;line-height:1.7;margin:0}
    .account-profile-meta{display:flex;flex-direction:column;gap:18px}.account-profile-meta .pa-kv+ .pa-kv{padding-top:16px;border-top:1px solid var(--admin-border)}
    @media(max-width:1100px){.account-profile-grid{grid-template-columns:1fr}.account-profile-side{display:grid;grid-template-columns:repeat(2,minmax(0,1fr))}}
    @media(max-width:640px){.account-profile-fields,.account-profile-side{grid-template-columns:1fr}.account-profile-save .btn{width:100%}}
    </style>';
}
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h=static function($s){return htmlspecialchars((string)$s,ENT_QUOTES,'UTF-8');};
?>
<div class="pa-stack">
    <div class="pa-head"><div><h1><?= $h($adminTitle) ?></h1><p>管理当前管理员账号的个人资料与登录安全。</p></div><span class="pa-badge">网站管理员</span></div>
    <nav class="pa-seg" aria-label="账号设置"><?php foreach($tabs as $key=>$text): ?><a href="/admin/account/<?= $key ?>" class="<?= $tab===$key?'on':'' ?>" <?= $tab===$key?'aria-current="page"':'' ?>><?= $h($text) ?></a><?php endforeach; ?></nav>
    <?php if($tab==='profile'): ?>
    <div class="account-profile-grid">
        <section class="pa-card pa-clip">
            <div class="pa-card-head"><div><h2>基本资料</h2><span class="pa-sub">查看账号信息，更新后台显示名称。</span></div><i class="bi bi-person-vcard pa-muted" aria-hidden="true"></i></div>
            <form action="/admin/account/profile/post" method="post">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
                <div class="pa-card-body account-profile-fields">
                    <label class="pa-field" for="account-name">显示名称<input class="form-control" id="account-name" name="name" value="<?= $h(($user['name']??'')?:$user['username']) ?>" required maxlength="50" autocomplete="name"><span class="account-profile-help">用于后台头像旁和账号菜单。</span></label>
                    <label class="pa-field" for="account-username">用户名<input class="form-control" id="account-username" value="<?= $h($user['username']) ?>" readonly><span class="account-profile-help">账号创建时设置的用户名。</span></label>
                    <label class="pa-field" for="account-email">登录邮箱<input class="form-control" id="account-email" type="email" value="<?= $h($user['email']) ?>" readonly><button type="button" id="toggle-change-email" aria-expanded="false" aria-controls="change-email" style="align-self:flex-start;border:0;padding:0;background:none;color:var(--admin-primary);cursor:pointer;font:inherit;">修改邮箱 <i class="bi bi-chevron-down" aria-hidden="true"></i></button></label>
                    <label class="pa-field" for="account-zerotier">ZeroTier 用户 ID（My address）<input class="form-control pa-mono" id="account-zerotier" name="zerotier_id" value="<?= $h($user['zerotier_id']??'') ?>" placeholder="输入 10 位 ZeroTier ID" maxlength="10" pattern="[0-9a-fA-F]{10}" spellcheck="false" autocomplete="off" <?= trim((string)($user['zerotier_id']??''))!==''?'readonly':'' ?> aria-describedby="account-binding-help"><span class="account-profile-help"><?= trim((string)($user['zerotier_id']??''))!==''?'已绑定，个人资料中不可更换。':'尚未绑定，可填写后点击“保存资料”完成绑定。' ?></span></label>
                    <?php if(($user['account_type']??'')==='company'): ?><label class="pa-field" for="account-company">公司名称<input class="form-control" id="account-company" value="<?= $h($user['company_name']??'') ?>" readonly></label><?php endif; ?>
                </div>
                <div class="pa-card-foot account-profile-save"><button class="btn btn-primary" type="submit"><i class="bi bi-check2"></i> 保存资料</button></div>
            </form>
            <div id="change-email" hidden>
            <div class="pa-card-head"><div><h2>修改邮箱</h2><span class="pa-sub">验证新邮箱后生效，修改后请使用新邮箱登录。</span></div><i class="bi bi-envelope-check pa-muted" aria-hidden="true"></i></div>
            <form action="/admin/account/email/post" method="post" id="change-email-form">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
                <div class="pa-card-body pa-stack" style="gap:16px">
                    <label class="pa-field" for="new-email">新邮箱<input class="form-control" id="new-email" name="new_email" type="email" required maxlength="100" autocomplete="email" placeholder="输入要绑定的新邮箱"></label>
                    <div style="display:flex;gap:12px;align-items:flex-end;flex-wrap:wrap">
                        <label class="pa-field" for="email-code" style="flex:1;min-width:140px">邮箱验证码<input class="form-control pa-mono" id="email-code" name="email_code" required pattern="[0-9]{6}" maxlength="6" inputmode="numeric" autocomplete="one-time-code" placeholder="6 位验证码"></label>
                        <button class="btn btn-outline-primary" type="button" id="send-email-code">获取验证码</button>
                    </div>
                    <p id="email-code-status" role="status" aria-live="polite" class="account-profile-help">验证码发送至新邮箱，5 分钟内有效。</p>
                </div>
                <div class="pa-card-foot account-profile-save"><button class="btn btn-primary" type="submit">验证并修改邮箱</button></div>
            </form>
            </div>
            <script>
            (function(){
                const form=document.getElementById('change-email-form'),email=document.getElementById('new-email'),button=document.getElementById('send-email-code'),status=document.getElementById('email-code-status');
                const toggle=document.getElementById('toggle-change-email'),panel=document.getElementById('change-email');
                toggle.addEventListener('click',function(event){
                    event.preventDefault();
                    panel.hidden=!panel.hidden;
                    toggle.setAttribute('aria-expanded',String(!panel.hidden));
                    toggle.innerHTML=panel.hidden?'修改邮箱 <i class="bi bi-chevron-down" aria-hidden="true"></i>':'收起修改 <i class="bi bi-chevron-up" aria-hidden="true"></i>';
                    if(!panel.hidden)email.focus();
                });
                let timer=null;
                function countdown(seconds){
                    clearInterval(timer);let remaining=Math.min(3600,Math.max(1,Math.ceil(Number(seconds)||60)));
                    button.disabled=true;button.textContent=remaining+' 秒后重发';
                    timer=setInterval(function(){remaining--;button.textContent=remaining>0?remaining+' 秒后重发':'获取验证码';if(remaining<=0){clearInterval(timer);button.disabled=false;}},1000);
                }
                email.addEventListener('input',function(){document.getElementById('email-code').value='';});
                button.addEventListener('click',async function(){
                    if(!email.reportValidity())return;
                    button.disabled=true;button.textContent='发送中…';status.textContent='正在发送验证码，请稍候…';
                    try{
                        const response=await fetch('/admin/account/email/code',{method:'POST',credentials:'same-origin',body:new FormData(form),headers:{'Accept':'application/json'}});
                        const result=await response.json();status.textContent=result.message||'发送失败，请稍后重试';
                        if(result.ok||result.retry_after){countdown(result.retry_after||60);}else{button.disabled=false;button.textContent='获取验证码';}
                    }catch(e){status.textContent='网络异常，请稍后重试';button.disabled=false;button.textContent='获取验证码';}
                });
            })();
            </script>
        </section>
        <aside class="account-profile-side" aria-label="账号概况">
            <section class="pa-card"><div class="pa-card-head"><h2>账号与权限</h2></div><div class="pa-card-body">
                <div class="account-profile-identity"><span class="account-profile-avatar" aria-hidden="true"><?= $h(mb_substr(($user['name']??'')?:$user['username'],0,1)) ?></span><div><strong><?= $h(($user['name']??'')?:$user['username']) ?></strong><p><?= $h($user['email']) ?></p></div></div>
                <div class="account-profile-meta" style="margin-top:24px">
                    <div class="pa-kv" id="account-role"><span>网站角色</span><span><span class="pa-badge"><?= $h(['admin'=>'管理员','subadmin'=>'子管理员','user'=>'普通用户'][$user['role']]??$user['role']) ?></span></span></div>
                    <div class="pa-kv" id="account-type"><span>账号类型</span><span><?= ($user['account_type']??'personal')==='company'?'公司账号':'个人账号' ?></span></div>
                </div>
                <p class="account-profile-help" id="account-binding-help" style="margin-top:20px">My address 为账号绑定的主地址。网站角色与 ZeroTier 节点的员工 / 客户身份分别管理。</p>
            </div></section>
            <section class="pa-card"><div class="pa-card-head"><h2>登录记录</h2><a href="/admin/account/devices">查看设备 <i class="bi bi-arrow-right" aria-hidden="true"></i></a></div><div class="pa-card-body account-profile-meta">
                <div class="pa-kv"><span>注册时间</span><span><?= $h($user['created_at']??'未记录') ?></span></div>
                <div class="pa-kv"><span>最近登录</span><span><?= $h($user['last_login_at']??'未记录') ?></span></div>
            </div></section>
        </aside>
    </div>
    <?php elseif($tab==='password'): ?>
    <section class="pa-card pa-card-body" style="max-width:640px"><h2 class="admin-card-title">修改登录密码</h2>
        <form action="/admin/account/password/post" method="post" class="pa-stack" style="gap:16px">
            <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
            <label class="pa-field" for="old-password">原密码<input class="form-control" id="old-password" name="old_password" type="password" autocomplete="current-password" required maxlength="255"></label>
            <label class="pa-field" for="new-password">新密码<input class="form-control" id="new-password" name="new_password" type="password" autocomplete="new-password" required minlength="8" maxlength="72" aria-describedby="password-help"></label>
            <label class="pa-field" for="confirm-password">确认新密码<input class="form-control" id="confirm-password" name="confirm_password" type="password" autocomplete="new-password" required minlength="8" maxlength="72"></label>
            <p class="help-text" id="password-help">使用 8 至 72 字节密码，建议组合字母、数字和符号。保存后保留当前浏览器登录，其他网页登录、XT 桌面端和品茗协助端需重新登录。</p>
            <div><button class="btn btn-primary">确认修改密码</button></div>
        </form>
    </section>
    <?php else: ?>
    <section class="pa-card pa-clip"><div class="pa-card-head"><div><h2>登录设备与记录</h2><span class="pa-sub">网页、XT 桌面端与品茗协助端的当前账号登录。</span></div><span class="pa-badge"><?= count($devices) ?> 条</span></div>
        <?php if(!$devices): ?><div class="pa-empty"><b>暂无登录记录</b>新网页登录会自动登记到此处。</div><?php else: ?>
        <div class="pa-scroll"><table class="pa-table"><thead><tr><th>设备 / 应用</th><th>来源</th><th>登录时间</th><th>最近访问 / 有效期</th><th class="act">操作</th></tr></thead><tbody>
        <?php foreach($devices as $d): ?><tr><td><?= $h($d['name']) ?><?php if($d['current']): ?><span class="pa-badge ok">当前浏览器</span><?php endif; ?></td><td><?= $h($d['detail']?:'—') ?><span class="pa-sub"><?= ['web'=>'网页登录','desktop'=>'桌面登录','assist'=>'协助端登录'][$d['kind']] ?></span></td><td class="nowrap"><?= $h($d['created']) ?></td><td class="nowrap"><?= $h($d['seen']?:'未记录访问时间') ?><?php if($d['expires']): ?><span class="pa-sub">有效至 <?= $h($d['expires']) ?></span><?php endif; ?></td><td class="act">
            <form method="post" action="/admin/account/devices/revoke" onsubmit="return confirm('退出该设备登录？<?= $d['current']?'当前浏览器将返回登录页。':'设备下次请求时需重新登录。' ?>');">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="kind" value="<?= $h($d['kind']) ?>"><input type="hidden" name="key" value="<?= $h($d['key']) ?>"><button class="btn btn-sm btn-ghost-danger">退出登录</button>
            </form></td></tr><?php endforeach; ?></tbody></table></div><?php endif; ?>
        <div class="pa-card-body"><p class="help-text">最近访问表示该登录最后一次请求网站的时间，不代表实时在线。旧浏览器会在下次访问后台时补登记。退出桌面登录不会取消已购买的网络使用期限。</p></div>
    </section>
    <?php endif; ?>
</div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
