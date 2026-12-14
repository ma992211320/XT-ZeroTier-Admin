<?php
$adminTitle = '系统设置';
$adminPageHeading = '系统设置';
$adminExtraScripts = '<script>
document.querySelectorAll(".js-copy-url").forEach(function (btn) {
    btn.addEventListener("click", function () {
        var input = document.getElementById(btn.getAttribute("data-target"));
        if (!input) return;
        var done = function () { btn.textContent = "已复制"; setTimeout(function () { btn.textContent = "复制"; }, 1500); };
        if (navigator.clipboard) { navigator.clipboard.writeText(input.value).then(done); }
        else { input.select(); document.execCommand("copy"); done(); }
    });
});
</script>';
$mailFeedback=$_SESSION['mail_feedback']??null;
unset($_SESSION['mail_feedback']);
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$panelSettings = $panelSettings ?? ['panel_public_ip' => '', 'panel_extra_ips' => '', 'zt_download_base' => ''];
$mailSettings = $mailSettings ?? ['enabled'=>false,'host'=>'','port'=>465,'security'=>'ssl','username'=>'','from_email'=>'','from_name'=>'ZeroTier 管理平台','password_configured'=>false];
$resolvedPanelIps = $resolvedPanelIps ?? [];
$cronUrls = $cronUrls ?? ['frequent' => '', 'hourly' => ''];
$h = function ($v) { return htmlspecialchars((string) $v); };
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>系统设置</h1>
            <p>管理面板接入、邮件发送、计划任务和网络到期规则。</p>
        </div>
    </div>

    <div class="pa-row">
        <nav class="pa-set-nav" aria-label="设置分区">
            <a href="#access">面板接入</a>
            <a href="#mail">邮件发送</a>
            <a href="#router-ai">路由器 AI 自检</a>
            <a href="#cron">计划任务</a>
            <a href="#lifecycle">网络生命周期</a>
        </nav>

        <div style="flex:999 1 520px;min-width:0" class="pa-stack">
            <section id="access" class="pa-card pa-card-body">
                <h2 class="admin-card-title">面板接入</h2>
                <p class="help-text" style="margin:-6px 0 8px">一键添加服务器时，控制器只放行这些 IP。留空则使用当前访问地址解析出的 IP。</p>
                <form action="/admin/settings/post" method="POST">
                    <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
                    <div class="pa-set-row">
                        <div class="pa-set-lab"><b><label for="panel_public_ip">面板公网 IP</label></b><span>本系统访问各 ZeroTier 控制器 API 时用的公网 IP，不要填 0.0.0.0</span></div>
                        <div class="pa-set-val"><input type="text" class="form-control pa-mono" id="panel_public_ip" name="panel_public_ip" value="<?php echo $h($panelSettings['panel_public_ip']); ?>" placeholder="例如：203.0.113.10" autocomplete="off"></div>
                    </div>
                    <div class="pa-set-row">
                        <div class="pa-set-lab"><b><label for="panel_extra_ips">附加放行 IP</label></b><span>选填。办公室或其他出口 IP，逗号分隔</span></div>
                        <div class="pa-set-val"><input type="text" class="form-control pa-mono" id="panel_extra_ips" name="panel_extra_ips" value="<?php echo $h($panelSettings['panel_extra_ips']); ?>" placeholder="例如 1.2.3.4, 5.6.7.8" autocomplete="off"></div>
                    </div>
                    <div class="pa-set-row">
                        <div class="pa-set-lab"><b><label for="zt_download_base">ZeroTier 下载镜像</label></b><span>选填。官方源失败时，安装脚本用这个前缀拉仓库；留空用官方地址</span></div>
                        <div class="pa-set-val"><input type="text" class="form-control pa-mono" id="zt_download_base" name="zt_download_base" value="<?php echo $h($panelSettings['zt_download_base']); ?>" placeholder="https://download.zerotier.com" autocomplete="off"></div>
                    </div>
                    <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap;padding-top:16px;border-top:1px solid var(--ad-line-soft)">
                        <span class="help-text">
                            <?php if ($resolvedPanelIps): ?>当前写入脚本的放行 IP：<span class="pa-mono"><?php echo $h(implode(', ', $resolvedPanelIps)); ?></span>
                            <?php else: ?>还没解析出有效的面板 IP，生成一键命令前请先填公网 IP。<?php endif; ?>
                        </span>
                        <button type="submit" class="btn btn-primary">保存接入设置</button>
                    </div>
                </form>
            </section>

            <section id="mail" class="pa-card pa-card-body">
                <h2 class="admin-card-title">邮件发送服务</h2>
                <?php if($mailFeedback): ?><div class="pa-note <?= ($mailFeedback['type']??'')==='error'?'warn':'ok' ?>" role="status" style="margin-bottom:16px"><span><?= $h($mailFeedback['message']) ?></span></div><?php endif; ?>
                <p class="help-text" style="margin:-6px 0 12px">配置 SMTP 发件服务，供邮箱验证码等功能使用。请先保存配置，再发送测试邮件。</p>
                <form action="/admin/settings/mail/save" method="post">
                    <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>">
                    <div class="pa-set-row"><div class="pa-set-lab"><b>发送开关</b><span>关闭后保留配置，暂停系统邮件发送</span></div><div class="pa-set-val"><label class="form-check"><input class="form-check-input" type="checkbox" name="enabled" value="1" <?= $mailSettings['enabled']?'checked':'' ?>><span class="form-check-label">启用邮件发送</span></label></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-host">SMTP 服务器</label></b><span>填写邮件服务商提供的域名，不含协议和端口</span></div><div class="pa-set-val"><input class="form-control pa-mono" id="smtp-host" name="host" value="<?= $h($mailSettings['host']) ?>" placeholder="例如 smtp.example.com" maxlength="253" autocomplete="off"></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-security">加密方式</label></b><span>按邮件服务商说明选择加密方式与端口</span></div><div class="pa-set-val"><select class="form-select" id="smtp-security" name="security"><option value="ssl" <?= $mailSettings['security']==='ssl'?'selected':'' ?>>SSL/TLS（通常使用 465）</option><option value="tls" <?= $mailSettings['security']==='tls'?'selected':'' ?>>STARTTLS（通常使用 587）</option></select></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-port">SMTP 端口</label></b><span>由邮件服务商提供</span></div><div class="pa-set-val"><input class="form-control pa-mono" id="smtp-port" name="port" type="number" min="1" max="65535" required value="<?= (int)$mailSettings['port'] ?>"></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-username">SMTP 账号</label></b><span>通常为完整邮箱地址</span></div><div class="pa-set-val"><input class="form-control" id="smtp-username" name="username" value="<?= $h($mailSettings['username']) ?>" maxlength="254" autocomplete="off" placeholder="sender@example.com"></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-password">密码 / SMTP 授权码</label></b><span>QQ / 163 邮箱需先开启 SMTP，填写其生成的授权码；复制时勿带空格。留空会保留上次保存的值</span></div><div class="pa-set-val"><input class="form-control" id="smtp-password" name="password" type="password" autocomplete="new-password" maxlength="1024" placeholder="<?= $mailSettings['password_configured']?'已保存，留空保留原授权码':'填写 SMTP 密码或授权码' ?>"><label class="form-check" style="margin-top:10px"><input class="form-check-input" type="checkbox" name="clear_password" value="1"><span class="form-check-label">清除已保存的授权码（请同时关闭发送）</span></label></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-from">发件邮箱</label></b><span>填写服务商允许此账号使用的发件地址</span></div><div class="pa-set-val"><input class="form-control" id="smtp-from" name="from_email" type="email" value="<?= $h($mailSettings['from_email']) ?>" maxlength="254" placeholder="sender@example.com"></div></div>
                    <div class="pa-set-row"><div class="pa-set-lab"><b><label for="smtp-name">发件人名称</label></b><span>收件人在邮件中看到的发送者名称</span></div><div class="pa-set-val"><input class="form-control" id="smtp-name" name="from_name" value="<?= $h($mailSettings['from_name']) ?>" maxlength="60" placeholder="ZeroTier 管理平台"></div></div>
                    <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap;padding-top:16px;border-top:1px solid var(--ad-line-soft)"><span class="help-text"><?= $mailSettings['enabled']?'已启用':'未启用' ?> · <?= $mailSettings['password_configured']?'授权码已保存':'尚未保存授权码' ?></span><button class="btn btn-primary" type="submit">保存邮件配置</button></div>
                </form>
                <div style="margin-top:24px;padding-top:20px;border-top:1px solid var(--admin-border)"><h3 class="admin-card-title" style="font-size:14px">发送测试邮件</h3><form action="/admin/settings/mail/test" method="post" class="pa-form-row"><input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><label class="pa-field" style="flex:1 1 240px" for="smtp-test-email">收件邮箱<input class="form-control" type="email" id="smtp-test-email" name="test_email" value="<?= $h($_SESSION['user']['email']??'') ?>" required placeholder="填写用于接收测试邮件的邮箱"></label><button class="btn btn-outline" type="submit">发送测试邮件</button></form><p class="help-text" style="margin:10px 0 0">使用已保存并启用的配置，每 60 秒可测试一次。发送成功后请检查收件箱和垃圾邮件。</p></div>
            </section>

            <section id="cron" class="pa-card pa-card-body">
                <h2 class="admin-card-title">计划任务</h2>
                <p class="help-text" style="margin:-6px 0 8px">在宝塔「计划任务」里选「访问 URL」，按下面的频率调用。地址带密钥，不要外传。不要再用 <code>/app/scripts/*.php</code>，站点已拦截该目录（会 404）。</p>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><b>每 5 分钟</b><span>补授权 + 节点到期 + 通知。用户买节点后加入网络即补授权；单节点到期后取消授权；没配企业微信时通知段会跳过</span></div>
                    <div class="pa-set-val" style="display:flex;gap:8px"><input type="text" id="cron_frequent" class="form-control pa-mono" value="<?php echo $h($cronUrls['frequent']); ?>" readonly onclick="this.select()" aria-label="每 5 分钟任务地址"><button type="button" class="btn btn-outline js-copy-url" data-target="cron_frequent">复制</button></div>
                </div>
                <div class="pa-set-row">
                    <div class="pa-set-lab"><b>每小时</b><span>网络生命周期：整网到期先停权、宽限 7 天后注销</span></div>
                    <div class="pa-set-val" style="display:flex;gap:8px"><input type="text" id="cron_hourly" class="form-control pa-mono" value="<?php echo $h($cronUrls['hourly']); ?>" readonly onclick="this.select()" aria-label="每小时任务地址"><button type="button" class="btn btn-outline js-copy-url" data-target="cron_hourly">复制</button></div>
                </div>
            </section>

            <?php include APP_DIR . "/modules/router/views/admin/partials/router_ai_settings.php"; ?>

            <section id="lifecycle" class="pa-card pa-card-body">
                <h2 class="admin-card-title">网络生命周期</h2>
                <div class="pa-cards" style="grid-template-columns:repeat(auto-fit,minmax(200px,1fr))">
                    <div class="pa-tile" style="padding:14px;gap:8px"><span class="pa-badge ok" style="align-self:flex-start">正常</span><span style="font-size:13px;line-height:20px">到期前 7、3、1 天提醒用户续费</span></div>
                    <div class="pa-tile" style="padding:14px;gap:8px"><span class="pa-badge warn" style="align-self:flex-start">宽限期 7 天</span><span style="font-size:13px;line-height:20px">到期即暂停全部成员授权；续费后自动恢复</span></div>
                    <div class="pa-tile" style="padding:14px;gap:8px"><span class="pa-badge bad" style="align-self:flex-start">已注销</span><span style="font-size:13px;line-height:20px">宽限期后从控制器删除；后台把到期日改到将来，可按原 Network ID 重建</span></div>
                </div>
            </section>
        </div>
    </div>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
