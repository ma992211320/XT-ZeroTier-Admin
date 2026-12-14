<?php
$homePage = 'register';
$homeTitle = '免费注册 · ZeroTier 管理平台';
$homeDescription = '注册不收费。需要时再用余额开通网络、节点或储存端使用权。';
$registerOld=$_SESSION['register_old']??[];
$registerError = isset($_SESSION['error']) ? (string) $_SESSION['error'] : '';
unset($_SESSION['error']);
include APP_DIR . '/modules/site/views/home/layout_start.php';
?>

<div class="auth-main" style="padding-top: 56px">
    <div class="auth-wrap" style="max-width: 1000px; align-items: flex-start">
        <div class="auth-intro" style="justify-content: flex-start; padding-top: 12px">
            <h1>免费注册</h1>
            <p class="lead">注册不收费。需要时再用余额开通网络、节点或储存端使用权。</p>
            <ol class="auth-steps">
                <li><span class="step">1</span>注册账号</li>
                <li><span class="step step-soft">2</span>充值余额，开通网络</li>
                <li><span class="step step-soft">3</span>电脑加入网络，下载工具</li>
            </ol>
        </div>
        <form class="card auth-form" method="post" action="/register/post" style="flex: 1 1 460px">
            <h2>创建账号</h2>
            <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars((string) $csrfToken); ?>">
            <?php if (!empty($inviteRef) && !empty($inviter)): ?>
            <input type="hidden" name="invite_ref" value="<?php echo htmlspecialchars($inviteRef); ?>">
            <div class="alert alert-ok">你正在通过子管理员「<?php echo htmlspecialchars($inviter['username']); ?>」的邀请链接注册，注册后将自动成为其下属用户。</div>
            <?php endif; ?>
            <div class="field">
                <span class="label" id="account-type-label">账号类型</span>
                <div class="choice-row" role="radiogroup" aria-labelledby="account-type-label">
                    <label class="choice"><input type="radio" name="account_type" value="personal" <?= ($registerOld['account_type']??'personal')!=='company'?'checked':'' ?>>个人用户</label>
                    <label class="choice"><input type="radio" name="account_type" value="company" <?= ($registerOld['account_type']??'')==='company'?'checked':'' ?>>企业用户</label>
                </div>
            </div>
            <div class="field" id="company-name-group" hidden>
                <label for="company_name">公司名称</label>
                <input type="text" id="company_name" name="company_name" value="<?= htmlspecialchars($registerOld['company_name']??'', ENT_QUOTES) ?>" minlength="2" maxlength="80" placeholder="请输入公司名称" autocomplete="organization">
            </div>
            <div class="field"><label for="username">用户名</label><input type="text" id="username" name="username" value="<?= htmlspecialchars($registerOld['username']??'', ENT_QUOTES) ?>" required placeholder="请输入用户名" autocomplete="username"></div>
            <div class="field"><label for="email">邮箱</label><input type="email" id="email" name="email" value="<?= htmlspecialchars($registerOld['email']??'', ENT_QUOTES) ?>" maxlength="100" required placeholder="请输入邮箱地址，登录时用" autocomplete="email"></div>
            <div class="field">
                <label for="email_code">邮箱验证码</label>
                <div class="register-code-row" style="display:flex;gap:10px;align-items:stretch">
                    <input type="text" id="email_code" name="email_code" required inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="6 位邮箱验证码" style="flex:1;min-width:0" aria-describedby="email-code-status">
                    <button class="btn btn-o" type="button" id="send-email-code" style="flex:none;white-space:nowrap;min-width:124px">获取验证码</button>
                </div>
                <span id="email-code-status" role="status" aria-live="polite" style="font-size:12px;line-height:1.7;color:var(--muted)">验证码 5 分钟有效，请先验证注册邮箱。</span>
            </div>
            <div class="field-pair">
                <div class="field"><label for="password">密码</label><input type="password" id="password" name="password" required minlength="6" placeholder="至少 6 位" autocomplete="new-password"></div>
                <div class="field"><label for="confirm_password">确认密码</label><input type="password" id="confirm_password" name="confirm_password" required placeholder="再次输入密码" autocomplete="new-password"></div>
            </div>
            <?php if ($registerError !== ''): ?>
            <div class="alert alert-err" role="alert"><?php echo htmlspecialchars($registerError); ?></div>
            <?php endif; ?>
            <button class="btn btn-p btn-block" id="register-submit" type="submit">验证邮箱并注册</button>
            <span class="form-foot">已有账号？<a href="/login">去登录</a></span>
        </form>
    </div>
</div>
<script>
(function () {
    var radios = document.querySelectorAll('input[name="account_type"]');
    var group = document.getElementById('company-name-group');
    var input = document.getElementById('company_name');
    function sync() {
        var company = document.querySelector('input[name="account_type"]:checked');
        var isCompany = company && company.value === 'company';
        group.hidden = !isCompany;
        input.required = !!isCompany;
    }
    radios.forEach(function (r) { r.addEventListener('change', sync); });
    sync();
    var form=document.querySelector('.auth-form');
    var email=document.getElementById('email');
    var code=document.getElementById('email_code');
    var send=document.getElementById('send-email-code');
    var submit=document.getElementById('register-submit');
    var status=document.getElementById('email-code-status');
    var deadline=0,sending=false,timer=null;
    function tick(){
        var left=Math.max(0,Math.ceil((deadline-Date.now())/1000));
        send.disabled=sending||left>0;
        send.textContent=sending?'发送中…':left>0?left+' 秒后重发':'获取验证码';
        if(!left&&timer){clearInterval(timer);timer=null;}
    }
    send.addEventListener('click',async function(){
        if(sending||Date.now()<deadline)return;
        if(!email.reportValidity())return;
        sending=true;email.readOnly=true;submit.disabled=true;tick();
        status.textContent='正在发送验证码，请稍候…';
        try{
            var body=new URLSearchParams({email:email.value.trim(),csrf_token:form.querySelector('input[name="csrf_token"]').value});
            var response=await fetch('/register/send-code',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:body.toString()});
            var result=await response.json();
            status.textContent=result.message||'请求失败，请稍后重试';
            if(result.retry_after>0){deadline=Date.now()+result.retry_after*1000;clearInterval(timer);timer=setInterval(tick,1000);}
            if(result.ok){code.focus();}
        }catch(e){status.textContent='暂时无法获取验证码，请检查网络后重试。';}
        finally{sending=false;email.readOnly=false;submit.disabled=false;tick();}
    });
    email.addEventListener('input',function(){
        code.value='';deadline=0;tick();status.textContent='邮箱已变更，请为当前邮箱重新获取验证码。';
    });
})();
</script>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
