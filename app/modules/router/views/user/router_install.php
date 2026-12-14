<?php
// Shared installation content; each router page supplies its own layout and theme.
$installAdmin = $isAdmin ?? false;
$installButton = $installAdmin ? 'btn btn-outline' : 'u-btn';
$installSmallButton = $installAdmin ? 'btn btn-sm btn-outline' : 'u-btn sm';
$installPrimaryButton = $installAdmin ? 'btn btn-primary' : 'u-btn primary';
$installCard = $installAdmin ? 'pa-card' : 'u-card';
$installBadge = $installAdmin ? 'pa-badge ok' : 'u-badge ok';
$installAlert = $installAdmin ? 'ri-alert' : 'u-alert tip';
$installBase = $base ?? ($installAdmin ? '/admin/routers' : '/user/routers');
$packageHash = $latest['sha256'] ?? '';
$verifyPackage = is_string($packageHash) && preg_match('/^[a-f0-9]{64}$/D', $packageHash)
    ? "echo '".$packageHash."  /tmp/luci-app-kjrouter.ipk' | sha256sum -c - &&\n" : '';
$sshInstall = "opkg update &&\n".
    "wget -O /tmp/luci-app-kjrouter.ipk https://zero.kj1001.top".$pluginUrl." &&\n".
    $verifyPackage.
    "opkg install /tmp/luci-app-kjrouter.ipk";
$feedLine = 'src/gz kjrouter_stable https://zero.kj1001.top/downloads/router';
$feedInstall = "wget -O /tmp/kjrouter-feed.pub https://zero.kj1001.top/downloads/router/kjrouter-feed.pub &&\n".
    "opkg-key add /tmp/kjrouter-feed.pub &&\n".
    "{ grep -qxF '".$feedLine."' /etc/opkg/customfeeds.conf 2>/dev/null ||\n".
    "  printf '%s\\n' '".$feedLine."' >> /etc/opkg/customfeeds.conf; } &&\n".
    "opkg update &&\n".
    "opkg install luci-app-kjrouter";
?>
<style>
.ri-head{display:flex;justify-content:space-between;align-items:flex-start;gap:20px;flex-wrap:wrap;margin-bottom:24px}.ri-title-row{display:flex;align-items:center;gap:12px;flex-wrap:wrap}.ri-head h1{font-size:24px;margin:0}.ri-head p{margin:8px 0 0;color:var(--admin-text-muted,var(--u-muted));line-height:1.7}.ri-alert{display:flex;gap:10px;padding:12px 16px;border-radius:12px;background:var(--admin-primary-soft);color:var(--admin-info);font-size:13px}
.ri-layout{display:grid;grid-template-columns:minmax(0,1fr) 290px;gap:20px;align-items:start}
.ri-main,.ri-side{display:grid;gap:20px;min-width:0}.ri-section{padding:24px}.ri-section h2{font-size:18px;margin:0 0 10px}.ri-section p{margin:0 0 14px;line-height:1.8}.ri-section p:last-child{margin-bottom:0}
.ri-code{position:relative;margin:12px 0 18px;border:1px solid var(--admin-border,var(--u-line-soft));border-radius:10px;background:var(--ad-head-bg,var(--u-subtle));overflow:hidden}.ri-code-head{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:8px 12px;border-bottom:1px solid var(--admin-border,var(--u-line-soft));font-size:12px;color:var(--admin-text-muted,var(--u-muted))}.ri-code pre{margin:0;padding:16px;overflow:auto;color:var(--admin-text,var(--u-ink));font-size:13px;line-height:1.8;white-space:pre;max-width:100%}.ri-code code{font-family:var(--ad-mono,var(--u-mono)),monospace;color:inherit}.ri-list{margin:12px 0;padding-left:22px;line-height:1.9}.ri-list li{margin-bottom:8px}.ri-meta{display:flex;gap:8px;flex-wrap:wrap;margin:12px 0 18px}.ri-links{display:flex;gap:10px;flex-wrap:wrap}.ri-side h3{font-size:15px;margin:0 0 12px}.ri-side a{display:block;margin:10px 0}.ri-section details{margin-top:14px}.ri-section summary{cursor:pointer;font-weight:500}.ri-copy-status{min-height:20px;font-size:12px;color:var(--admin-text-muted,var(--u-muted));margin:0}
@media(max-width:900px){.ri-layout{grid-template-columns:minmax(0,1fr)}.ri-side{grid-row:1}.ri-side nav{display:flex;gap:16px;flex-wrap:wrap}.ri-side nav a{margin:0}.ri-section{padding:18px}}
</style>
<header class="ri-head">
    <div><div class="ri-title-row"><h1>添加路由器</h1><span class="<?php echo $installBadge; ?>">正式版 <?php echo $h($releaseVersion); ?></span></div><p>选择一种方式安装 XT网络管理，再登录本站账号，路由器就会自动出现在设备列表中。</p></div>
    <div><a class="<?php echo $installButton; ?>" href="<?php echo $h($installBase); ?>"><i class="bi bi-arrow-left" aria-hidden="true"></i>返回路由器管理</a></div>
</header>
<div class="ri-layout">
<div class="ri-main">
    <section class="<?php echo $installCard; ?> ri-section" aria-labelledby="ri-start">
        <h2 id="ri-start">安装前准备</h2>
        <p>适配目标为京东云 AX1800 Pro / QWRT R24.5.1。电脑连接路由器的 LAN 或 Wi-Fi，确认路由器可以访问互联网，且固件软件源可用。</p>
        <p class="<?php echo $installAlert; ?>"><i class="bi bi-info-circle" aria-hidden="true"></i><span>以下三种安装方式任选一种即可。已有旧插件可直接安装正式版，无需先卸载。</span></p>
    </section>
    <section class="<?php echo $installCard; ?> ri-section" id="ri-ssh" aria-labelledby="ri-ssh-title">
        <h2 id="ri-ssh-title">方式一：TTYD 或 SSH 在线安装</h2>
        <p>打开 QWRT 后台的「TTYD 终端」，用路由器 root 账号登录。看到 <code>root@QWRT</code> 提示符后，复制以下命令到路由器终端执行。</p>
        <div class="ri-code"><div class="ri-code-head"><span>在路由器终端执行</span><button type="button" class="<?php echo $installSmallButton; ?>" data-ri-copy="ri-ssh-install">复制命令</button></div><pre><code id="ri-ssh-install"><?php echo $h($sshInstall); ?></code></pre></div>
        <details><summary>通过 SSH 打开路由器终端</summary><p>在电脑打开 PowerShell 或终端，把示例地址换成路由器的管理地址。</p><div class="ri-code"><div class="ri-code-head"><span>在电脑上执行</span><button type="button" class="<?php echo $installSmallButton; ?>" data-ri-copy="ri-ssh-command">复制命令</button></div><pre><code id="ri-ssh-command">ssh root@192.168.8.1</code></pre></div></details>
        <details><summary>SSH 连接不上？</summary><p>如果提示 Connection refused，在路由器后台「系统 → 启动项」启用并启动 dropbear；也可以使用本地后台的「系统 → TTYD 终端」执行安装命令。</p><p>如果提示不支持 ssh-rsa 主机密钥算法，可改用：</p><div class="ri-code"><div class="ri-code-head"><span>旧固件 SSH 兼容命令</span><button type="button" class="<?php echo $installSmallButton; ?>" data-ri-copy="ri-ssh-legacy">复制命令</button></div><pre><code id="ri-ssh-legacy">ssh -o HostKeyAlgorithms=+ssh-rsa root@192.168.8.1</code></pre></div></details>
    </section>
    <section class="<?php echo $installCard; ?> ri-section" id="ri-feed" aria-labelledby="ri-feed-title">
        <h2 id="ri-feed-title">方式二：添加软件源安装</h2>
        <p>适合希望从软件包管理器安装或更新插件的用户。先通过 SSH 或本地 TTYD 登录路由器，再执行以下命令，导入签名公钥、添加正式源并安装插件。</p>
        <div class="ri-code"><div class="ri-code-head"><span>在路由器终端执行 · 重复执行不会重复添加同一源</span><button type="button" class="<?php echo $installSmallButton; ?>" data-ri-copy="ri-feed-install">复制命令</button></div><pre><code id="ri-feed-install"><?php echo $h($feedInstall); ?></code></pre></div>
        <p>以后可以在「系统 → 软件包」更新列表，搜索 <code>luci-app-kjrouter</code>；也可以在本网站设备管理页检查插件升级。</p>
        <div class="ri-links"><a class="<?php echo $installSmallButton; ?>" href="/downloads/router/kjrouter-feed.conf" download>下载源配置</a><a class="<?php echo $installSmallButton; ?>" href="/downloads/router/kjrouter-feed.pub" download>下载签名公钥</a></div>
    </section>
    <section class="<?php echo $installCard; ?> ri-section" id="ri-download" aria-labelledby="ri-download-title">
        <h2 id="ri-download-title">方式三：下载插件，后台上传安装</h2>
        <p>不使用 SSH 时，可以直接下载安装包，通过路由器网页后台完成安装。</p>
        <div class="ri-links"><a class="<?php echo $installPrimaryButton; ?>" href="<?php echo $h($pluginUrl); ?>" download><i class="bi bi-download" aria-hidden="true"></i>下载正式版 <?php echo $h($releaseVersion); ?> · IPK</a></div>
        <ol class="ri-list"><li>打开路由器本地管理后台，使用 root 账号登录。</li><li>进入「系统 → 软件包」，更新软件列表。</li><li>点击「上传软件包」，选择刚下载的 IPK 文件并安装。</li><li>安装完成后刷新后台页面，打开「VPN → XT网络管理」。</li></ol>
        <p class="muted">插件依赖 Python 3、ZeroTier、ip-full 等，由路由器原有固件源安装。若提示缺少依赖，请先检查软件源和剩余空间，不要勾选强制忽略依赖。</p>
    </section>
    <section class="<?php echo $installCard; ?> ri-section" id="ri-bind" aria-labelledby="ri-bind-title">
        <h2 id="ri-bind-title">安装后：登录账号并绑定设备</h2>
        <ol class="ri-list"><li>打开路由器后台「VPN → XT网络管理」。</li><li>输入<strong>本站账号邮箱和密码</strong>，填写设备名称，点击「登录并绑定」。这里使用网站账号，不是路由器 root 密码。</li><li>选择主路由或旁路由，勾选需要连接的网络，点击「保存并连接」。旁路由需配置上游静态路由或终端网关。</li><li>回到路由器管理页刷新，即可看到新绑定的路由器及连接状态。</li></ol>
        <p>绑定后可在路由器管理页点「检查并升级插件」。路由器上线同步后会校验签名并安装兼容的新版本。</p>
        <a class="<?php echo $installPrimaryButton; ?>" href="<?php echo $h($installBase); ?>"><i class="bi bi-arrow-clockwise" aria-hidden="true"></i>已完成安装，查看设备</a>
    </section>
</div>
<aside class="ri-side">
    <section class="<?php echo $installCard; ?> ri-section"><h3>选择安装方式</h3><nav aria-label="安装教程目录"><a href="#ri-ssh">TTYD 或 SSH 在线安装</a><a href="#ri-feed">添加软件源安装</a><a href="#ri-download">下载 IPK 安装</a><a href="#ri-bind">登录并绑定</a></nav></section>
    <section class="<?php echo $installCard; ?> ri-section"><h3>安装完成后</h3><p>路由器登录本站账号后自动绑定，无需手动填写 ZeroTier ID。</p><p class="ri-copy-status" id="ri-copy-status" role="status" aria-live="polite"></p></section>
</aside>
</div>
<script>
(function(){
    'use strict';
    var status=document.getElementById('ri-copy-status');
    document.querySelectorAll('[data-ri-copy]').forEach(function(button){
        button.addEventListener('click',function(){
            var code=document.getElementById(button.getAttribute('data-ri-copy'));
            if(!code)return;
            function select(){var range=document.createRange();range.selectNodeContents(code);var selection=window.getSelection();selection.removeAllRanges();selection.addRange(range);status.textContent='命令已选中，请按 Ctrl+C 或长按复制。';}
            if(navigator.clipboard&&navigator.clipboard.writeText){
                navigator.clipboard.writeText(code.textContent).then(function(){status.textContent='命令已复制。';button.textContent='已复制';setTimeout(function(){button.textContent='复制命令';},1600);}).catch(select);
            }else select();
        });
    });
})();
</script>
