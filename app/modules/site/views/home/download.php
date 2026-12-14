<?php
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';

use App\Helpers\HomeDownloads;

$homePage = 'download';
$homeTitle = '下载中心 · ZeroTier 管理平台';
$downloadLoggedIn = is_array($_SESSION['user'] ?? null) && !empty($_SESSION['user']['id']);
$homeDescription = $downloadLoggedIn
    ? '下载 ZeroTier 客户端国内镜像、XT项目管理储存端与用户端、XT远程打印（含 Mac 版）、XT网络锁助手、XT组网助手（含 Mac 测试版）、XT远程修复助手。'
    : '下载 ZeroTier 客户端国内镜像、XT项目管理储存端与用户端、XT远程打印（含 Mac 版）、XT网络锁助手、XT远程修复助手。';
$dl = HomeDownloads::packages();
$changelogNotes = require APP_DIR . '/modules/projects/views/home/partials/projects_changelog_data.php';
$changelogLatest = isset($changelogNotes[0]) ? $changelogNotes[0] : null;
include APP_DIR . '/modules/site/views/home/layout_start.php';

$canDownloadStoraged = !empty($canDownloadStoraged);
$canDownloadAssist = !empty($canDownloadAssist);
$storagedLock = [
    'locked' => true,
    'href' => $homeLoggedIn ? '/membership?need=ultra&app=storaged' : '/login',
    'lock_label' => $homeLoggedIn ? 'Ultra 会员或购买使用权后下载' : '登录后下载',
];
$downloadGate = isset($downloadGate) && is_array($downloadGate) ? $downloadGate : [];
$gate = function ($key) use ($downloadGate) { return isset($downloadGate[$key]) ? $downloadGate[$key] : []; };
// 受限安装包：取第一个存在的包对应的门槛参数（有权限走 /download-pkg，没权限锁住）
$pkgGate = isset($pkgGate) && is_array($pkgGate) ? $pkgGate : [];
$pg = function () use ($pkgGate, $dl) {
    foreach (func_get_args() as $k) {
        if (!empty($dl[$k])) {
            return isset($pkgGate[$k]) ? $pkgGate[$k] : ['href' => '/download-pkg?p=' . $k];
        }
    }
    return [];
};
$assistLock = ['locked' => true, 'href' => '/login', 'lock_label' => '登录后下载'];
$hasProjectsBeta = $dl['storageBetaSetup'] || $dl['clientBetaSetup'];
$hasPrinterStable = $dl['printerSetup'];
$hasPaidStable = $dl['printerPaidSetup'] || $dl['printerPaidClientSetup'];
$hasPaidBeta = $dl['printerPaidBetaSetup'] || $dl['printerPaidClientBetaSetup'];
// 有正式版时测试版挪到下面的测试版区
$hasPrinterBeta = ($hasPrinterStable && $dl['printerBetaSetup'])
    || ($hasPaidStable && $hasPaidBeta);
$hasBeta = $hasProjectsBeta || $dl['xtBoxBeta'] || $dl['assistBeta'] || $hasPrinterBeta;
?>

<section class="sec gridbg sec-bb" style="padding-top: 64px; padding-bottom: 48px">
    <div class="wrap" style="gap: 12px">
        <span class="eyebrow">DOWNLOADS · 下载中心</span>
        <h1 style="font-size: 46px; line-height: 1.2; font-weight: 900; letter-spacing: -.5px">下载中心</h1>
        <p class="lead">按你要装的那台电脑找对应软件。XT远程打印另有 Mac 版<?php echo $homeLoggedIn ? '，XT组网助手另有 Mac 测试版' : ''; ?>，其余仅 Windows；ZeroTier 客户端提供国内镜像。</p>
    </div>
</section>

<section class="sec" style="padding-top: 0; padding-bottom: 48px">
    <div class="wrap" style="gap: 28px">
        <p class="small-note" style="margin: 0">鼠标放在图标上看说明，点击图标直接下载。</p>

        <?php if (!empty($dl['xtBox'])): ?>
        <div class="dl-group" id="box">
            <h2>XT盒子 · 本站所有软件一处装好</h2>
            <div class="tiles">
                <?php
                HomeDownloads::renderTile('XT盒子', '一键安装、更新、打开、卸载本站软件。Windows 组网出口、分流和防护已在盒子的「组网」里，不必再单独安装组网助手', $dl['xtBox'], ['icon' => 'xtbox', 'kind' => '安装版', 'tag' => '推荐']);
                ?>
            </div>
            <span class="small-note">装了盒子就不用再逐个下载；需要购买的软件（如储存端）在盒子里登录后才能装。仅 Win10/11 64 位。</span>
            <?php if ($dl['xtBoxBeta']): ?>
            <a class="back-link" href="#beta">试用 XT盒子 v<?php echo htmlspecialchars($dl['xtBoxBeta']['version']); ?> 测试版 →</a>
            <?php endif; ?>
        </div>

        <?php endif; ?>
        <div class="dl-group" id="zerotier">
            <h2>每台电脑都要装 · ZeroTier 客户端</h2>
            <div class="tiles">
                <?php
                HomeDownloads::renderTile('ZeroTier', '加入私有网络用，Win10 及以上 64 位，国内镜像，免登录下载', $dl['zerotier'], ['icon' => 'zerotier', 'kind' => 'Win10 及以上']);
                if (!empty($dl['zerotier7'])) {
                    HomeDownloads::renderTile('ZeroTier', 'Win7 / Win8 用的旧版，新版装不上时用这个', $dl['zerotier7'], ['icon' => 'zerotier', 'kind' => 'Win7 版']);
                }
                ?>
            </div>
            <span class="small-note">macOS、Linux 和手机请到 <a href="https://www.zerotier.com/download/" target="_blank" rel="noopener">ZeroTier 官网</a> 下载。</span>
        </div>

        <div class="dl-group" id="storaged">
            <h2>XT项目管理 · 储存端装在存文件的专机，用户端装在成员的电脑</h2>
            <div class="tiles">
                <?php
                HomeDownloads::renderTile('储存端', '注册为 Windows 服务，支持自动更新。专机建议装这个', $dl['storageSetup'], $pg('storageSetup') + ['icon' => 'storaged', 'kind' => '安装版', 'tag' => '推荐']);
                ?>
                <span id="client" class="tiles-anchor"></span>
                <?php
                HomeDownloads::renderTile('用户端', '免费、不限人数，支持自动更新', $dl['clientSetup'], ['icon' => 'client', 'kind' => '安装版', 'tag' => '推荐']);
                ?>
            </div>
            <?php if (!$canDownloadStoraged): ?>
            <span class="small-note"><?php echo $homeLoggedIn ? '储存端须先购买使用权，价格见 <a href="/#pricing">价格</a>。' : '储存端须登录并购买使用权后下载。'; ?>用户端免费。</span>
            <?php endif; ?>
        </div>

        <div class="dl-group" id="printer">
            <h2>XT远程打印 · 接打印机的电脑和要打印的电脑都装</h2>
            <div class="tiles">
                <?php
                if ($dl['printerSetup']) {
                    HomeDownloads::renderTile('XT远程打印', '共享端和使用端都用这个，自动识别 Win7 / Win10，支持自动更新', $dl['printerSetup'], ['icon' => 'printer', 'kind' => '安装版', 'tag' => '推荐']);
                } else {
                    HomeDownloads::renderTile('XT远程打印', '测试版，共享端和使用端都用这个，自动识别 Win7 / Win10；不会自动更新', $dl['printerBetaSetup'], ['icon' => 'printer', 'kind' => '安装版', 'tag' => '测试版']);
                }
                if ($hasPaidStable) {
                    if ($dl['printerPaidSetup']) {
                        HomeDownloads::renderTile('收费版服务端', '接打印机的电脑装：共享打印机、设每页单价收款，查看哪些用户打印了什么；仅 Win10/11 64 位', $dl['printerPaidSetup'], $pg('printerPaidSetup') + ['icon' => 'printer', 'kind' => '安装版', 'tag' => '收费版']);
                    }
                    if ($dl['printerPaidClientSetup']) {
                        HomeDownloads::renderTile('收费版用户端', '要打印的电脑装：添加服务端的打印机，登录后按页付款，双面算两页；仅 Win10/11 64 位', $dl['printerPaidClientSetup'], ['icon' => 'printer', 'kind' => '安装版', 'tag' => '收费版']);
                    }
                } elseif ($hasPaidBeta) {
                    if ($dl['printerPaidBetaSetup']) {
                        HomeDownloads::renderTile('收费版服务端', '接打印机的电脑装；仅 Win10/11 64 位', $dl['printerPaidBetaSetup'], $pg('printerPaidBetaSetup') + ['icon' => 'printer', 'kind' => '测试版安装包', 'tag' => '收费测试版']);
                    }
                    if ($dl['printerPaidClientBetaSetup']) {
                        HomeDownloads::renderTile('收费版用户端', '要打印的电脑装；仅 Win10/11 64 位', $dl['printerPaidClientBetaSetup'], ['icon' => 'printer', 'kind' => '测试版安装包', 'tag' => '收费测试版']);
                    }
                }
                $printerMac = $dl['printerMac'] ?: $dl['printerMacBeta'];
                if ($printerMac) {
                    HomeDownloads::renderTile('XT远程打印', '要打印的 Mac 装这个，不用装打印机驱动；macOS 11 及以上，Apple 芯片和 Intel 通用；不会自动更新', $printerMac, ['icon' => 'mac', 'kind' => 'Mac 版']);
                }
                ?>
            </div>
            <span class="small-note">第一次用请看 <a href="/printer-guide">使用说明</a>。<?php if ($hasPaidStable): ?>收费版也可以在 XT盒子 里安装和更新。<?php endif; ?><?php echo $dl['printerSetup'] ? '' : '正式版还在准备中，现在提供的是测试版。'; ?><?php if ($dl['printerMac'] || $dl['printerMacBeta']): ?>Mac 只能当使用端，接打印机的 Windows 电脑要装最新版；Mac 提示「无法验证开发者」时，到「系统设置 → 隐私与安全性」点「仍要打开」。<?php endif; ?></span>
        </div>

        <div class="dl-group" id="lock">
            <h2>XT网络锁助手 · 租用品茗网络锁的电脑</h2>
            <div class="tiles">
                <?php
                HomeDownloads::renderTile('XT网络锁助手', '登录后自动装 ZeroTier、购买网络锁使用权、把品茗盒子和品茗软件指向锁主机；仅 Win10/11 64 位', $dl['lockHelper'], $pg('lockHelper') + ['icon' => 'lockhelper', 'kind' => '安装版', 'tag' => '推荐']);
                ?>
            </div>
            <span class="small-note">需要本站账号，可用品茗激活码或余额开通；第一次用请看 <a href="/lock-guide">使用说明</a>，价格见 <a href="/#pricing">价格</a>。</span>
        </div>

        <?php if ($homeLoggedIn): ?>
        <div class="dl-group" id="mesh">
            <h2>XT组网助手 · 指定设备出口上网的电脑</h2>
            <div class="tiles">
                <?php
                if (!empty($dl['xtBox'])) {
                    HomeDownloads::renderTile('Windows 组网', '已包含在 XT盒子里。安装盒子后打开左侧「组网」，选择出口、分流和防护；仅 Win10/11 64 位', $dl['xtBox'], ['icon' => 'xtbox', 'kind' => '随 XT盒子', 'tag' => '推荐']);
                }
                if ($dl['meshHelperMac']) {
                    HomeDownloads::renderTile('XT组网助手', 'Apple 芯片 Mac 版，适用于 macOS 12 及以上；已完成 Developer ID 签名和 Apple 公证，解压后双击应用安装', $dl['meshHelperMac'], ['icon' => 'mac', 'kind' => 'Mac 版', 'tag' => '已公证']);
                }
                ?>
            </div>
            <span class="small-note">需要本站账号；出口由网络管理员在网站「网络详情 → 出口」里设置（服务器或路由器）。Windows 在 XT盒子的「组网」里选出口。<?php if ($dl['meshHelperMac']): ?>Mac 版只支持 Apple 芯片；旧版用户请下载本安装包，解压后双击应用升级，并按 macOS 提示授权安装。<?php endif; ?><b>Linux 服务器（无桌面，x86_64 / ARM64）</b>：在网站网络详情点「添加 Linux 设备」生成一键安装命令，装好后在网站上选出口和分流方式。以前单独安装的 Windows 组网助手可以卸载，避免和盒子同时改路由。</span>
        </div>
        <?php endif; ?>

        <div class="dl-group" id="assist">
            <h2>XT远程修复助手 · 技术支持的电脑</h2>
            <div class="tiles">
                <?php
                HomeDownloads::renderTile('远程协助诊断', '可勾选锁主机 Agent，支持自动更新', $dl['assistSetup'], ($canDownloadAssist ? ['href' => '/download-assist-setup'] : $assistLock) + ['icon' => 'assist', 'kind' => '安装版', 'tag' => '推荐']);
                ?>
            </div>
        </div>

        <?php if ($hasBeta): ?>
        <details class="card beta-box" id="beta">
            <summary>测试版 · 新功能抢先试用</summary>
            <p style="margin: 6px 0 0; font-size: 14px; line-height: 23px">尚未全面验证，正式使用请装上面的正式版。<?php if ($dl['xtBoxBeta']): ?>XT盒子旧版本可能提示更新到测试版，安装前请确认版本类型。<?php endif; ?></p>
            <div class="tiles" style="margin-top: 8px">
                <?php
                if ($dl['xtBoxBeta']) {
                    HomeDownloads::renderTile('XT盒子', '适用于 Windows 10/11 64 位', $dl['xtBoxBeta'], ['icon' => 'xtbox', 'kind' => '测试版安装包', 'tag' => '测试版']);
                }
                if ($dl['assistBeta']) {
                    HomeDownloads::renderTile('远程协助诊断', '独立测试版，含网络锁激活与远程桌面协助；首次远程协助需准备组件', $dl['assistBeta'], ['href' => '/download-assist-beta', 'icon' => 'assist', 'kind' => '测试版']);
                }
                if ($dl['printerSetup']) {
                    if ($dl['printerBetaSetup']) {
                        HomeDownloads::renderTile('XT远程打印', '接打印机的电脑和要打印的电脑都装；安装时自动识别 Win7 / Win10', $dl['printerBetaSetup'], ['icon' => 'printer', 'kind' => '测试版安装包']);
                    }
                }
                if ($hasPaidStable) {
                    if ($dl['printerPaidBetaSetup']) {
                        HomeDownloads::renderTile('收费版服务端', '接打印机的电脑装；仅 Win10/11 64 位', $dl['printerPaidBetaSetup'], $pg('printerPaidBetaSetup') + ['icon' => 'printer', 'kind' => '收费测试版']);
                    }
                    if ($dl['printerPaidClientBetaSetup']) {
                        HomeDownloads::renderTile('收费版用户端', '要打印的电脑装；仅 Win10/11 64 位', $dl['printerPaidClientBetaSetup'], ['icon' => 'printer', 'kind' => '收费测试版']);
                    }
                }
                ?>
            </div>
            <?php if ($hasProjectsBeta): ?>
            <a class="back-link" href="/projects-download-beta" style="margin-top: 6px">XT项目管理测试版（储存端 / 用户端） →</a>
            <?php endif; ?>
        </details>
        <?php endif; ?>

        <div class="card" style="gap: 10px">
            <h3>安装前看一眼</h3>
            <ul class="tips">
                <li>储存端和用户端要在同一张 ZeroTier 网，或在同一个路由器下（会自动走局域网直连）。</li>
                <li>本站软件统一提供安装版。已使用绿色版的电脑，请下载安装版升级。</li>
                <li>远程排查锁主机：安装协助诊断时勾选锁主机 Agent，或运行 PinmingLockAgent.exe，并放行 TCP 7810。</li>
            </ul>
        </div>
    </div>
</section>

<?php if ($changelogLatest): ?>
<section class="sec sec-white sec-bt" id="changelog" style="padding-top: 48px">
    <div class="wrap wrap-row">
        <div class="faq-side" style="gap: 10px"><h2 class="h2">更新说明</h2><a href="/projects-changelog" style="font-size: 15px">查看全部版本 →</a></div>
        <div class="faq-list log-entry" style="gap: 14px">
            <div class="log-title"><b><?php echo htmlspecialchars($changelogLatest['title']); ?></b><span><?php echo htmlspecialchars($changelogLatest['date']); ?></span></div>
            <ul>
                <?php foreach ($changelogLatest['items'] as $item): ?>
                <li><?php echo htmlspecialchars($item); ?></li>
                <?php endforeach; ?>
            </ul>
        </div>
    </div>
</section>
<?php endif; ?>

<script>
// #beta 打开时展开测试版
(function () {
    var beta = document.getElementById('beta');
    function openBeta() {
        if (beta && location.hash === '#beta') {
            beta.open = true;
            beta.scrollIntoView();
        }
    }
    openBeta();
    window.addEventListener('hashchange', openBeta);
})();
// 弹窗靠近屏幕边缘时往里挪，不超出窗口
(function () {
    function fit(tile) {
        var tip = tile.querySelector('.tip');
        if (!tip) return;
        tip.style.setProperty('--shift', '0px');
        var r = tip.getBoundingClientRect();
        var pad = 12, shift = 0;
        if (r.left < pad) shift = pad - r.left;
        else if (r.right > window.innerWidth - pad) shift = window.innerWidth - pad - r.right;
        tip.style.setProperty('--shift', shift + 'px');
    }
    var tiles = document.querySelectorAll('.tile');
    for (var i = 0; i < tiles.length; i++) {
        tiles[i].addEventListener('mouseenter', function () { fit(this); });
        tiles[i].addEventListener('focus', function () { fit(this); });
    }
})();
</script>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
