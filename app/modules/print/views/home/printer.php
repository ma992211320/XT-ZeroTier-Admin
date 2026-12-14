<?php
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';

use App\Helpers\HomeDownloads;

$homePage = 'printer';
$homeTitle = 'XT远程打印 · 在外面也能用办公室的打印机';
$homeDescription = '打印机接在办公室电脑上，人在外面点打印，办公室马上出纸。Word、WPS、PDF、CAD 照常打印，自动装驱动，支持 Win7 共享，Mac 也能打。';
$dl = HomeDownloads::packages();
$pkgGate = isset($pkgGate) && is_array($pkgGate) ? $pkgGate : [];
$pg = function ($k) use ($pkgGate) { return isset($pkgGate[$k]) ? $pkgGate[$k] : ['href' => '/download-pkg?p=' . $k]; };
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/print/views/home/partials/printer_subnav.php';

$hasPrinter = $dl['printerSetup'];
$printerMac = $dl['printerMac'] ?: $dl['printerMacBeta'];
$macNote = $printerMac ? 'Mac 第一次打开提示「无法验证开发者」时，到「系统设置 → 隐私与安全性」点「仍要打开」。' : '';
?>

<section class="sec sec-white sec-bb" style="padding-top: 64px">
    <div class="wrap wrap-row hero hero-sub">
        <div class="hero-text" style="gap: 20px">
            <span class="eyebrow">XT远程打印 · Windows / Mac · 免费下载</span>
            <h1>人在外面点打印，<br>办公室的打印机马上出纸</h1>
            <p class="lead">打印机用 USB 接在办公室电脑上，开一下「共享本机打印机」。在外面的电脑添加它之后，在 Word、WPS、PDF、CAD 里选它打印，和本地打印机一样用。</p>
            <div class="actions">
                <a class="btn btn-p" href="#download">下载软件</a>
                <a class="btn btn-o" href="/printer-guide">使用说明</a>
            </div>
            <span class="note">两台电脑都装 XT远程打印（要打印的电脑可以是 Mac），并在同一张 ZeroTier 网或同一个局域网里。</span>
        </div>
        <?php echo $productMesh('printer'); ?>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">一个程序，两台电脑</span>
            <h2 class="h2">共享的一端，使用的一端</h2>
        </div>
        <div class="grid2">
            <article class="card">
                <span class="tag tag-teal" style="align-self: flex-start">共享端 · 接着打印机的电脑</span>
                <p>打开「共享本机打印机」，勾选要共享的打印机，可以设访问口令。这台电脑要保持开机。Win7 电脑也能当共享端，设置在浏览器里打开。</p>
            </article>
            <article class="card">
                <span class="tag" style="align-self: flex-start">使用端 · 要打印的电脑</span>
                <p>在「添加远程打印机」里搜索，找到办公室那台后点添加。第一次会从对方电脑拷驱动并自动安装，之后就能直接选它打印。Mac 装 Mac 版，不用装驱动，设置在浏览器里打开。</p>
            </article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap">
        <h2 class="h2">主要能力</h2>
        <div class="grid3">
            <article class="card"><h3>比 Windows 共享快</h3><p>不走 Windows 文件共享，在 ZeroTier 上打印不用再等好几分钟。</p></article>
            <article class="card"><h3>原样转发</h3><p>打印数据原样送到打印机，装订、纸盒、双面这些打印机自己的设置都保留。</p></article>
            <article class="card"><h3>自动装驱动</h3><p>使用端第一次添加时，自动从共享端拷同型号驱动安装，不用自己找驱动。Mac 不用装驱动。</p></article>
            <article class="card"><h3>自动找打印机</h3><p>在 ZeroTier 网络和局域网里搜索开了共享的电脑；搜不到时直接填对方的 ZeroTier IP。</p></article>
            <article class="card"><h3>就近走局域网</h3><p>在办公室时走局域网，在外面时走 ZeroTier，自动选择，不用切换。</p></article>
            <article class="card"><h3>打印记录与自动更新</h3><p>每份打印都有记录，能看传输大小；软件从本站自动更新。</p></article>
        </div>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <h2 class="h2">上手顺序</h2>
        <ol class="grid4" style="grid-template-columns: repeat(auto-fit, minmax(240px, 1fr))">
            <li class="card"><span class="step">1</span><h3>两台都加入网络</h3><p>两台电脑加入同一张 ZeroTier 网。软件里可以一键安装并加入。</p></li>
            <li class="card"><span class="step">2</span><h3>办公室开共享</h3><p>接打印机的电脑装 XT远程打印，打开「共享本机打印机」并勾选打印机。</p></li>
            <li class="card"><span class="step">3</span><h3>外面的电脑添加</h3><p>装 XT远程打印，搜索并添加远程打印机，第一次要等一两分钟拷驱动。</p></li>
            <li class="card"><span class="step">4</span><h3>打印测试页</h3><p>先点「打印测试页」试一下，之后在任何软件里选这台打印就行。</p></li>
        </ol>
        <a class="back-link" href="/printer-guide">每一步怎么点，看图文使用说明 →</a>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb" id="download">
    <div class="wrap" style="gap: 20px">
        <h2 class="h2">下载</h2>
        <?php if ($dl['printerPaidSetup'] || $dl['printerPaidClientSetup']): ?>
        <div class="card dl-card">
            <h3>收费版 · Windows 10/11 64 位</h3>
            <p>接打印机的电脑装服务端，设置每页单价并登录收款账户；要打印的电脑装用户端，登录并充值后，仍可在 Word、WPS、CAD 中选择打印机打印。双面按两页收费，收入扣除平台手续费后记入共享方账户。服务端能看到哪些用户添加了打印机、打印了哪些文件和金额；开启收费共享后，这台打印机的 Windows 共享会自动关闭。</p>
            <?php
            if ($dl['printerPaidSetup']) {
                HomeDownloads::renderRow('服务端安装版', '接打印机的电脑装；在 XT盒子 里可一键安装和更新', $dl['printerPaidSetup'], '下载服务端', $pg('printerPaidSetup') + ['tag' => '推荐']);
            }
            if ($dl['printerPaidClientSetup']) {
                HomeDownloads::renderRow('用户端安装版', '要打印的电脑装；在 XT盒子 里可一键安装和更新', $dl['printerPaidClientSetup'], '下载用户端', ['tag' => '推荐']);
            }
            ?>
        </div>
        <?php elseif ($dl['printerPaidBetaSetup'] || $dl['printerPaidClientBetaSetup']): ?>
        <div class="card dl-card">
            <h3>收费版 · Windows 10/11 64 位测试包</h3>
            <p>共享打印机时设置每页单价，使用方登录并充值后，仍可在 Word、WPS、CAD 中选择打印机打印。双面按两页收费，收入扣除平台手续费后记入共享方账户。</p>
            <?php
            if ($dl['printerPaidBetaSetup']) {
                HomeDownloads::renderRow('服务端测试版安装包', '接打印机的电脑装；请先验证打印效果和扣费', $dl['printerPaidBetaSetup'], '下载服务端测试版', $pg('printerPaidBetaSetup') + ['tag' => '测试版']);
            }
            if ($dl['printerPaidClientBetaSetup']) {
                HomeDownloads::renderRow('用户端测试版安装包', '要打印的电脑装；请先验证打印效果和扣费', $dl['printerPaidClientBetaSetup'], '下载用户端测试版', ['tag' => '测试版']);
            }
            ?>
        </div>
        <?php endif; ?>
        <?php if ($hasPrinter): ?>
        <div class="card dl-card">
            <?php
            if ($dl['printerSetup']) {
                HomeDownloads::renderRow('安装版', '共享端和使用端都用这个，自动识别 Win7 / Win10，自动更新', $dl['printerSetup'], '下载安装版', ['tag' => '推荐']);
            }
            if ($printerMac) {
                HomeDownloads::renderRow('Mac 版', '只做使用端，不用装驱动；macOS 11 及以上，Apple 芯片和 Intel 通用', $printerMac, '下载 Mac 版');
            }
            ?>
        </div>
        <span class="small-note"><?php echo $macNote; ?>测试版在 <a href="/download#beta">下载中心</a>。</span>
        <?php elseif ($dl['printerBetaSetup']): ?>
        <div class="card dl-card">
            <?php
            if ($dl['printerBetaSetup']) {
                HomeDownloads::renderRow('测试版安装包', '共享端和使用端都用这个，自动识别 Win7 / Win10', $dl['printerBetaSetup'], '下载测试版', ['tag' => '推荐']);
            }
            if ($printerMac) {
                HomeDownloads::renderRow('Mac 版', '只做使用端，不用装驱动；macOS 11 及以上，Apple 芯片和 Intel 通用', $printerMac, '下载 Mac 版');
            }
            ?>
        </div>
        <span class="small-note">正式版还在准备中，现在提供的是测试版，不会自动更新，新版本请回本页下载。<?php echo $macNote; ?></span>
        <?php else: ?>
        <p class="lead">安装包还在准备中，请稍后再来。</p>
        <?php endif; ?>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">常见问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>要先把文件传到办公室电脑吗？</summary><p>不用。在自己电脑上打开文件直接点打印，选远程打印机即可，打印数据会送到办公室那台。</p></details>
            <details class="faq"><summary>搜不到办公室的电脑怎么办？</summary><p>确认对方电脑开着机、装了 XT远程打印并开了「共享本机打印机」，两边 ZeroTier 都已连上。还不行就在搜索框里直接填对方的 ZeroTier IP。</p></details>
            <details class="faq"><summary>打印机接在 Win7 电脑上能用吗？</summary><p>能。安装版会自动识别 Win7，装成共享端，设置界面在浏览器里打开。Win7 不能当使用端。</p></details>
            <details class="faq"><summary>Mac 能用吗？</summary><p>能，Mac 装 Mac 版当使用端，不用装打印机驱动。打印机要接在 Windows 电脑上，那台电脑要装最新版 XT远程打印，旧版添加时会提示升级。Mac 不能当共享端。</p></details>
            <details class="faq"><summary>别人会不会乱用我的打印机？</summary><p>只有同一张 ZeroTier 网或同一局域网里的电脑能搜到。还可以设访问口令，对方添加时要输入。</p></details>
            <details class="faq"><summary>删掉远程打印机会影响办公室电脑吗？</summary><p>不会。只删除本机打印机列表里的这一台，对方电脑不受影响。</p></details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
