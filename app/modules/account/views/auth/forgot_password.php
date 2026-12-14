<?php
$homePage = 'login';
$homeTitle = '忘记密码 · ZeroTier 管理平台';
$homeDescription = '通过注册邮箱验证后重新设置登录密码。';
$forgotEmail = (string) ($_SESSION['forgot_old_email'] ?? '');
$forgotError = isset($_SESSION['error']) ? (string) $_SESSION['error'] : '';
unset($_SESSION['error'], $_SESSION['forgot_old_email']);
include APP_DIR . '/modules/site/views/home/layout_start.php';
?>

<div class="auth-main">
    <div class="auth-wrap">
        <div class="auth-intro">
            <h1>忘记密码</h1>
            <p class="lead">输入注册时的邮箱，收到验证码后即可设置新密码。</p>
            <div class="auth-points">
                <span>· 验证码 5 分钟内有效，请留意垃圾邮件</span>
                <span>· 重置后已登录的桌面软件需要重新登录</span>
            </div>
        </div>
        <form class="card auth-form" method="post" action="/forgot-password/post" id="forgot-form">
            <h2>重置密码</h2>
            <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars((string) $csrfToken); ?>">
            <div class="field"><label for="email">邮箱</label><input type="email" id="email" name="email" value="<?php echo htmlspecialchars($forgotEmail, ENT_QUOTES); ?>" maxlength="100" required placeholder="请输入注册时的邮箱" autocomplete="username"></div>
            <div class="field">
                <label for="email_code">邮箱验证码</label>
                <div style="display:flex;gap:10px;align-items:stretch">
                    <input type="text" id="email_code" name="email_code" required inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="6 位邮箱验证码" style="flex:1;min-width:0" aria-describedby="email-code-status">
                    <button class="btn btn-o" type="button" id="send-email-code" style="flex:none;white-space:nowrap;min-width:124px">获取验证码</button>
                </div>
                <span id="email-code-status" role="status" aria-live="polite" style="font-size:12px;line-height:1.7;color:var(--muted)">验证码将发送到该邮箱，5 分钟有效。</span>
            </div>
            <div class="field-pair">
                <div class="field"><label for="new_password">新密码</label><input type="password" id="new_password" name="new_password" required minlength="8" maxlength="72" placeholder="至少 8 位" autocomplete="new-password"></div>
                <div class="field"><label for="confirm_password">确认新密码</label><input type="password" id="confirm_password" name="confirm_password" required minlength="8" maxlength="72" placeholder="再次输入新密码" autocomplete="new-password"></div>
            </div>
            <?php if ($forgotError !== ''): ?>
            <div class="alert alert-err" role="alert"><?php echo htmlspecialchars($forgotError); ?></div>
            <?php endif; ?>
            <button class="btn btn-p btn-block" id="forgot-submit" type="submit">验证邮箱并重置密码</button>
            <span class="form-foot">想起密码了？<a href="/login">返回登录</a></span>
        </form>
    </div>
</div>
<script>
(function () {
    var form=document.getElementById('forgot-form');
    var email=document.getElementById('email');
    var code=document.getElementById('email_code');
    var send=document.getElementById('send-email-code');
    var submit=document.getElementById('forgot-submit');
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
            var response=await fetch('/forgot-password/send-code',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:body.toString()});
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
    form.addEventListener('submit',function(e){
        var p=document.getElementById('confirm_password');
        p.setCustomValidity(p.value!==document.getElementById('new_password').value?'两次新密码输入不一致':'');
        if(!p.reportValidity())e.preventDefault();
    });
    document.getElementById('confirm_password').addEventListener('input',function(){this.setCustomValidity('');});
})();
</script>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
