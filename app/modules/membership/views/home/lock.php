<?php
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';

use App\Helpers\HomeDownloads;

$homePage = 'lock';
$homeTitle = 'XT网络锁助手 · 租用品茗网络锁，登录就能用';
$homeDescription = '不用自己买加密锁：登录 XT网络锁助手，自动安装 ZeroTier 并加入品茗网络锁网络，用激活码或余额开通使用权，品茗盒子和品茗软件自动指向锁主机，打开就能用。';
$dl = HomeDownloads::packages();
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/membership/views/home/partials/lock_subnav.php';
?>

<section class="sec sec-white sec-bb" style="padding-top: 64px">
    <div class="wrap wrap-row hero hero-sub">
        <div class="hero-text" style="gap: 20px">
            <span class="eyebrow">XT网络锁助手 · Windows 10/11 · 免费下载</span>
            <h1>不用自己买锁，<br>租用品茗网络锁就能用</h1>
            <p class="lead">登录账号后，助手自动安装 ZeroTier、加入品茗网络锁网络；用激活码或余额开通使用权，再把品茗盒子和品茗软件的锁主机改成平台的锁主机。打开品茗软件，就像本机插着锁一样。</p>
            <div class="actions">
                <a class="btn btn-p" href="#download">下载软件</a>
                <a class="btn btn-o" href="/lock-guide">使用说明</a>
            </div>
            <span class="note">按周期开通，到期前在助手里一键续费；价格见 <a href="/#pricing">价格</a>。</span>
        </div>
        <?php echo $productMesh('lock'); ?>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">一个窗口，四步走完</span>
            <h2 class="h2">原来要折腾半天的配置，助手替你做</h2>
        </div>
        <div class="grid3">
            <article class="card"><h3>自动装 ZeroTier</h3><p>没装就自动下载安装，并加入品茗网络锁网络。网卡被识别成「公用网络」时，一键改成专用。</p></article>
            <article class="card"><h3>激活码或余额开通</h3><p>有品茗激活码直接激活，不扣余额；没有就用余额购买。余额不够，在助手里输充值码就能充。</p></article>
            <article class="card"><h3>剩余时间一目了然</h3><p>开通后显示剩余几天几小时、到期时间和开通方式，到期前点「续费」顺延，不用重新配置。</p></article>
            <article class="card"><h3>品茗盒子自动改锁主机</h3><p>自动找到品茗盒子，把网络锁地址改成平台的锁主机，改之前先备份原配置。没装盒子可以一键安装。</p></article>
            <article class="card"><h3>品茗软件逐个检查</h3><p>列出本机装的品茗软件，网络锁配置不对的一键修复；修不了的自动下载官方配置程序。每个软件都能直接「打开」。</p></article>
            <article class="card"><h3>标准安装与自动更新</h3><p>安装时识别系统、可选安装位置；有新版本时窗口顶部提示，点一下自动更新，装完重新打开。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap">
        <h2 class="h2">上手顺序</h2>
        <ol class="grid4" style="grid-template-columns: repeat(auto-fit, minmax(240px, 1fr))">
            <li class="card"><span class="step">1</span><h3>注册账号</h3><p>在本站 <a href="/register">免费注册</a>，用邮箱登录。</p></li>
            <li class="card"><span class="step">2</span><h3>安装并登录</h3><p>下载安装 XT网络锁助手，用本站账号登录，助手自动装好 ZeroTier 并加入网络。</p></li>
            <li class="card"><span class="step">3</span><h3>开通使用权</h3><p>输入品茗激活码，或用余额购买；开通后本机立即获得授权。</p></li>
            <li class="card"><span class="step">4</span><h3>打开品茗软件</h3><p>助手自动改好品茗盒子和软件的锁主机，在列表里点「打开」就能用。</p></li>
        </ol>
        <a class="back-link" href="/lock-guide">每一步怎么点，看图文使用说明 →</a>
    </div>
</section>

<section class="sec" id="download">
    <div class="wrap" style="gap: 20px">
        <h2 class="h2">下载</h2>
        <?php if ($dl['lockHelper']): ?>
        <div class="card dl-card">
            <?php HomeDownloads::renderRow('安装版', 'Windows 10/11 64 位；安装时自动识别系统，支持自动更新', $dl['lockHelper'], '下载安装版', (isset($pkgGate['lockHelper']) ? $pkgGate['lockHelper'] : ['href' => '/download-pkg?p=lockHelper']) + ['tag' => '推荐']); ?>
        </div>
        <span class="small-note">Windows 7/8 或 32 位系统暂不支持，请联系客服人工配置。SmartScreen 拦住时点「更多信息 → 仍要运行」。</span>
        <?php else: ?>
        <p class="lead">安装包还在准备中，请稍后再来。</p>
        <?php endif; ?>
    </div>
</section>

<section class="sec sec-white sec-bt" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">常见问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>需要自己买加密锁吗？</summary><p>不需要。加密锁插在平台的锁主机上，你的电脑开通使用权后通过 ZeroTier 网络连过去用。</p></details>
            <details class="faq"><summary>激活码和余额购买有什么区别？</summary><p>激活码由客服发放，输入后直接开通，不扣余额；余额购买按价格从账户余额扣款。两种都会显示剩余时间，按到期较晚的算。</p></details>
            <details class="faq"><summary>余额不够怎么办？</summary><p>在助手「网络锁租用」里点「充值码充值」，输入 RC 开头的充值码即可到账。没有充值码请联系客服。</p></details>
            <details class="faq"><summary>会改坏我原来的品茗配置吗？</summary><p>不会乱改。助手只修改网络锁地址相关的几项，改之前先把原配置文件备份在同一目录。品茗盒子正在运行时不会改，会提示先退出它。</p></details>
            <details class="faq"><summary>到期了会怎样？</summary><p>到期后本机的网络授权自动撤销，品茗软件连不上锁。在助手里续费或输入新的激活码，马上恢复。</p></details>
            <details class="faq"><summary>Windows 7 能用吗？</summary><p>目前只支持 Windows 10/11 64 位。Windows 7/8 或 32 位系统请联系客服人工配置。</p></details>
            <details class="faq"><summary>和 XT远程修复助手有什么区别？</summary><p>XT网络锁助手给租用网络锁的客户自己用，重点是开通和配置；<a href="/repair">XT远程修复助手</a> 给技术支持排查锁连不上的问题，功能更全。</p></details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
