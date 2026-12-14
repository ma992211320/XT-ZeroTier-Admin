<?php
$homePage = 'repair-guide';
$homeTitle = '使用说明 · XT远程修复助手';
$homeDescription = 'XT远程修复助手的使用说明：下载安装、锁主机装 Agent、一键加入品茗网络、登记使用人等授权、开始检测、按结果修复网卡和网络锁设置。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';

$guideSteps = [
    'step1' => '登录并下载',
    'step2' => '两台电脑各自安装',
    'step3' => '一键加入网络',
    'step4' => '登记使用人、等授权',
    'step5' => '开始检测',
    'step6' => '按结果修复',
];
$keyIco = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path></svg>';
$assistNav = function ($on) {
    $items = ['overview' => '概览', 'zt' => 'ZeroTier', 'log' => '检测日志', 'auth' => '授权明细', 'pmnet' => '网络锁设置', 'install' => '品茗已安装程序'];
    $out = '';
    foreach ($items as $k => $v) {
        // 值是数字时加红框和编号，否则只高亮当前页
        $here = isset($on[$k]);
        $num = $here && is_int($on[$k]);
        $badge = $num ? '<span class="gd-n">' . $on[$k] . '</span>' : '';
        $out .= '<span class="' . ($here ? ($num ? 'on mk-hi' : 'on') : '') . '">' . $v . $badge . '</span>';
    }
    return $out;
};
$assistSide = function ($on) use ($keyIco, $assistNav) {
    return '<aside class="mk-side"><div class="mk-brand"><span class="mk-logo" style="background: #B7791F">' . $keyIco . '</span><div>远程协助诊断<small>品茗网络锁</small></div></div><div class="mk-nav">' . $assistNav($on) . '</div><div class="mk-foot"><span>设置</span><span>关于与更新</span></div></aside>';
};
?>
<?php include APP_DIR . '/modules/site/views/home/partials/guide_style.php'; ?>

<section class="sec sec-white sec-bb gridbg" style="padding-top: 64px; padding-bottom: 56px">
    <div class="wrap" style="gap: 36px">
        <div class="wrap wrap-row hero">
            <div class="head" style="gap: 14px; flex: 1 1 440px; min-width: 0">
                <span class="eyebrow">XT远程修复助手 · 使用说明</span>
                <h1 style="margin: 0; font-size: 44px; line-height: 1.22; font-weight: 900; letter-spacing: -.5px">六步排查网络锁：<br>先体检，问题一项项列出来</h1>
                <p class="lead">品茗加密锁插在<b>锁主机</b>上，别的电脑通过 <b>ZeroTier 品茗网络</b>远程用锁。万物互联，全球互联，但网卡、防火墙、授权任何一环出错就会「找不到锁」。这个工具帮你一键体检，告诉你卡在哪一步。</p>
            </div>
            <?php echo $productMesh('repair'); ?>
        </div>

        <ol class="gd-toc">
            <?php $i = 0; foreach ($guideSteps as $id => $name): $i++; ?>
            <li><a href="#<?php echo $id; ?>"><span class="step"><?php echo $i; ?></span><?php echo $name; ?></a></li>
            <?php endforeach; ?>
        </ol>
    </div>
</section>

<section class="sec" style="padding-top: 48px; padding-bottom: 48px">
    <div class="wrap" style="gap: 20px">
        <h2 class="h2" style="font-size: 24px; line-height: 32px">开始前准备</h2>
        <div class="gd-req">
            <article class="card"><h3>本站账号</h3><p>安装包要登录后下载。没有账号先 <a href="/register">免费注册</a>。</p></article>
            <article class="card"><h3>协助端电脑</h3><p>技术支持或要用锁的 Windows 电脑，装协助诊断。平时不用管理员身份运行。</p></article>
            <article class="card"><h3>锁主机</h3><p>插着品茗加密锁的那台 Windows 电脑，装一次锁主机 Agent，之后所有协助端都能远程看它。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap" style="gap: 48px">

        <div class="gd-step" id="step1">
            <div class="gd-text">
                <h2><span class="step">1</span>登录本站并下载</h2>
                <ol class="gd-list">
                    <li><a href="/login">登录</a>本站，打开 <a href="/download#assist">下载中心</a>。</li>
                    <li>下载<b>远程协助诊断安装版</b>，可勾选锁主机 Agent，支持自动更新。</li>
                </ol>
                <div class="gd-tip">已使用绿色版的电脑，请从下载中心下载安装版升级。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 下载中心</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>XT远程修复助手 · 技术支持的电脑</h4>
                                <div class="mk-row">
                                    <div class="mk-host mk-hi" style="flex: 1 1 150px; align-items: center; text-align: center"><span class="gd-n">1</span><span class="mk-logo" style="background: #B7791F; width: 34px; height: 34px"><?php echo $keyIco; ?></span><b>远程协助诊断</b><span class="mk-hint">安装版 · 推荐</span></div>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：下载中心（登录后才能下载）</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step2">
            <div class="gd-text">
                <h2><span class="step">2</span>两台电脑各自安装</h2>
                <ol class="gd-list">
                    <li><b>协助端电脑</b>：运行安装包，在「选择组件」页的类型里选<b>「协助端（在协助方电脑上装这个）」</b>，一路下一步。</li>
                    <li><b>锁主机</b>：运行同一个安装包，类型选<b>「锁主机 Agent（在插锁的机器上装这个）」</b><span class="gd-n">1</span>；锁主机自己也要检测的话选「全部安装」，两个组件都勾上<span class="gd-n">2</span>。</li>
                    <li>Agent 以服务方式常驻，开机自动运行，自动放行防火墙 <b>TCP 7810</b>，也会自己从本站更新。</li>
                </ol>
                <div class="gd-tip">锁主机使用同一个安装包安装 Agent，确认防火墙放行 TCP 7810。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk" style="max-width: 460px; margin: 0 auto">
                        <div class="mk-bar"><span class="t">安装 - XT远程修复助手</span><span class="wc">✕</span></div>
                        <div class="mk-dialog">
                            <b>选择组件</b>
                            <span class="mk-hint">选择要安装的组件，然后点「下一步」。</span>
                            <span class="mk-select mk-hi">锁主机 Agent（在插锁的机器上装这个）<span>▾</span><span class="gd-n">1</span></span>
                            <div class="mk-card mk-hi" style="gap: 8px">
                                <span class="gd-n">2</span>
                                <div><span class="mk-box"></span> 协助端诊断工具（需要 WebView2 运行时，缺失会自动安装）</div>
                                <div><span class="mk-box on"></span> 锁主机只读 Agent（注册为开机自动运行的后台服务，只读不改品茗配置）</div>
                            </div>
                            <div class="mk-row" style="justify-content: flex-end; gap: 8px"><span class="mk-btn ghost">上一步</span><span class="mk-btn">下一步</span></div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：锁主机上安装时选「锁主机 Agent」</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step3">
            <div class="gd-text">
                <h2><span class="step">3</span>一键安装并加入网络</h2>
                <p>每台要用锁的电脑和锁主机都要在<b>品茗 ZeroTier 网络</b>里。</p>
                <ol class="gd-list">
                    <li>打开远程协助诊断，点左侧<b>「ZeroTier」</b><span class="gd-n">1</span>。</li>
                    <li>点<b>「一键安装并加入网络」</b><span class="gd-n">2</span>。从本站缓存下载 ZeroTier（校验哈希，不走国外源），自动安装并加入，只弹一次 Windows 的管理员确认框，点「是」。</li>
                    <li>完成后「接入状态」里前几项变成正常<span class="gd-n">3</span>，「管理员授权」还要等下一步。</li>
                </ol>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程修复助手</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <?php echo $assistSide(['zt' => 1]); ?>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <div class="mk-row" style="justify-content: space-between"><h4>接入状态</h4><span class="mk-btn ghost sm">刷新状态</span></div>
                                    <table class="mk-tbl mk-hi">
                                        <tbody>
                                            <tr><td>安装 ZeroTier</td><td><span class="mk-pill ok" style="margin: 0">已安装</span></td></tr>
                                            <tr><td>ZeroTier 服务</td><td><span class="mk-pill ok" style="margin: 0">运行中</span></td></tr>
                                            <tr><td>加入品茗网络</td><td><span class="mk-pill ok" style="margin: 0">已加入</span></td></tr>
                                            <tr><td>管理员授权</td><td><span class="mk-pill warn" style="margin: 0">等待授权</span></td></tr>
                                            <tr><td>网卡网络类别</td><td><span class="mk-pill" style="margin: 0">—</span></td></tr>
                                        </tbody>
                                    </table>
                                    <span class="gd-n" style="align-self: flex-end; margin-top: -4px">3</span>
                                    <div class="mk-row"><span class="mk-btn mk-hi">一键安装并加入网络<span class="gd-n">2</span></span><span class="mk-btn ghost">一键改为专用</span></div>
                                    <span class="mk-hint">安装、加网、改网络类别都需要管理员权限，操作时会弹一次 Windows 的 UAC 确认框。</span>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：ZeroTier 页一键安装并加入</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step4">
            <div class="gd-text">
                <h2><span class="step">4</span>登记使用人，等管理员授权</h2>
                <ol class="gd-list">
                    <li>还在「ZeroTier」页，往下找到<b>「登记使用人」</b>，填<b>使用人姓名</b><span class="gd-n">1</span>，比如「张三电脑」。</li>
                    <li>点<b>「登记到面板」</b><span class="gd-n">2</span>。管理员在网站成员页就能看到「姓名 + 节点 ID」。</li>
                    <li>联系管理员点一下授权。授权后「管理员授权」变成正常，这台电脑分到 IP。</li>
                </ol>
                <div class="gd-tip">工具本身不能放人进网，登记只是报上姓名，放行一定由管理员在本站点一下。自己有账号的，也可以在平台商城买一个「节点」，填本机节点地址，自动授权进网（见 <a href="/console-guide#step6">网页控制台使用说明</a>）。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程修复助手</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <?php echo $assistSide(['zt' => true]); ?>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>登记使用人</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">使用人姓名</span><span class="mk-in val mk-hi">张三电脑<span class="gd-n">1</span></span><span class="mk-btn mk-hi">登记到面板<span class="gd-n">2</span></span></div>
                                    <span class="mk-hint">登记后管理员在面板就能看到「姓名 + 节点 ID」，点一下授权即可分配 IP。工具本身不做授权。</span>
                                    <span class="mk-msg">已登记：张三电脑 · 节点 3f9c1e7a52</span>
                                </div>
                                <div class="mk-card">
                                    <h4>本机信息</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">节点 ID</span><b class="mono">3f9c1e7a52</b></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">ZeroTier IP</span><span class="mk-hint">授权后分配</span></div>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：登记使用人姓名</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step5">
            <div class="gd-text">
                <h2><span class="step">5</span>开始检测</h2>
                <ol class="gd-list">
                    <li>点左侧<b>「概览」</b>，点<b>「开始检测」</b><span class="gd-n">1</span>。</li>
                    <li>结果按项列出<span class="gd-n">2</span>：ZeroTier 网络、网络锁服务、远程读锁、品茗盒子 / 读锁工具、本机网络锁设置。绿色正常，黄色红色就是问题所在。</li>
                    <li>要发给技术支持看，点<b>「复制报告」</b><span class="gd-n">3</span>，粘贴到微信或 QQ。详细过程在「检测日志」里。</li>
                    <li>勾上「自动检测（30 秒）」可以一直盯着，适合排查时好时坏的掉线。</li>
                </ol>
                <div class="gd-tip">检测只做连通和只读查询，不会改任何设置。改设置的操作都要你确认，并且先备份。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程修复助手</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <?php echo $assistSide(['overview' => true]); ?>
                            <div class="mk-main">
                                <div class="mk-row"><b style="flex: 1">概览</b><span class="mk-hint"><span class="mk-box on"></span> 自动检测(30秒)</span><span class="mk-btn ghost sm mk-hi">复制报告<span class="gd-n">3</span></span><span class="mk-btn sm mk-hi">开始检测<span class="gd-n">1</span></span></div>
                                <div class="mk-card mk-hi" style="gap: 0; padding: 4px 10px">
                                    <span class="gd-n">2</span>
                                    <table class="mk-tbl">
                                        <tbody>
                                            <tr><td><b>ZeroTier 网络</b><div class="mk-hint">已授权 · 10.147.17.23</div></td><td style="text-align: right"><span class="mk-pill ok">正常</span></td></tr>
                                            <tr><td><b>网络锁服务</b><div class="mk-hint">锁主机的网络锁服务没响应</div></td><td style="text-align: right"><span class="mk-pill" style="background: #fdecea; color: #c0392b">异常</span></td></tr>
                                            <tr><td><b>远程读锁</b><div class="mk-hint">读到 1 把锁</div></td><td style="text-align: right"><span class="mk-pill ok">正常</span></td></tr>
                                            <tr><td><b>品茗盒子 / 读锁工具</b><div class="mk-hint">已安装</div></td><td style="text-align: right"><span class="mk-pill ok">正常</span></td></tr>
                                            <tr><td style="border: 0"><b>本机网络锁设置</b><div class="mk-hint">jencli.ini 地址不对</div></td><td style="text-align: right; border: 0"><span class="mk-pill warn">待修复</span></td></tr>
                                        </tbody>
                                    </table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：概览页检测结果（图中结果为示例）</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step6">
            <div class="gd-text">
                <h2><span class="step">6</span>按结果修复</h2>
                <ul class="gd-list">
                    <li><b>ping 得通、软件连不上锁</b>：多半是网卡落在「公用」。到「ZeroTier」页点<b>「一键改为专用」</b><span class="gd-n">1</span>，再检测。</li>
                    <li><b>本机网络锁设置不对</b>：到<b>「网络锁设置」</b>点<b>「备份后一键修复」</b><span class="gd-n">2</span>。修复前请先关掉正在运行的品茗软件。</li>
                    <li><b>某个业务软件单独连不上</b>：到<b>「品茗已安装程序」</b>点「重新检测」，看每个软件的「锁配置 / 锁状态」，在那一行修复。</li>
                    <li><b>想看锁里有几个授权、哪天到期</b>：到<b>「授权明细」</b>点「重新读取网络锁」。没装品茗盒子就先点「一键安装品茗盒子」。</li>
                    <li><b>管理员授权一直没过</b>：回第 4 步，确认登记的姓名，联系管理员。</li>
                </ul>
                <div class="gd-warn">修复只改品茗网络锁的连接配置（jencli.ini），改之前自动备份。修好后重新「开始检测」确认全部正常。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程修复助手</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <?php echo $assistSide(['pmnet' => 2]); ?>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <div class="mk-row" style="justify-content: space-between"><h4>网络锁设置</h4><span><span class="mk-btn ghost sm">刷新</span> <span class="mk-btn sm mk-hi">备份后一键修复<span class="gd-n">2</span></span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 120px">本机 PmNet / jencli.ini</span><span class="mk-pill warn" style="margin: 0">地址不对</span></div>
                                    <span class="mk-hint">只改 PmNet.exe 同目录的 jencli.ini，不改 Tools\LockTool 和 Tools\RockTool。业务软件自己的独立配置请到「品茗已安装程序」检测和修复。</span>
                                </div>
                                <div class="mk-card">
                                    <h4>ZeroTier · 网卡网络类别</h4>
                                    <div class="mk-row"><span class="mk-pill warn" style="margin: 0">公用</span><span class="mk-btn ghost sm mk-hi">一键改为专用<span class="gd-n">1</span></span></div>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：网卡改专用、网络锁设置一键修复</div>
                </div>
            </div>
        </div>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">遇到问题</h2><a class="back-link" href="/repair#faq">更多常见问题 →</a></div>
        <div class="faq-list">
            <details class="faq" open><summary>远程读锁失败</summary><p>锁主机要开机、装了锁主机 Agent，并放行 TCP 7810。锁主机也要在品茗网络里并已授权。在锁主机上也打开协助诊断检测一次，看它自己的 ZeroTier 是否正常。</p></details>
            <details class="faq"><summary>一键安装时没反应</summary><p>Windows 会弹一次管理员确认框，可能被别的窗口挡住，看看任务栏。点「否」就装不上，重新点一次按钮即可。</p></details>
            <details class="faq"><summary>工具会不会自己把电脑放进网？</summary><p>不会。登记使用人只写姓名，放行仍由管理员在本站点一下。</p></details>
            <details class="faq"><summary>修复会不会改坏我的品茗软件？</summary><p>只改网络锁连接配置，改之前先备份。运行中的品茗软件请先关闭再修。</p></details>
            <details class="faq"><summary>测试版里的「激活与连接」是什么？</summary><p>测试版新增的快速连接页：登录本站账号、粘贴卖家给的激活码，自动完成「准备网络 → 验证授权 → 配置网络锁」。正式版按本说明操作即可。</p></details>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt" style="padding-top: 56px; padding-bottom: 56px">
    <div class="wrap" style="gap: 16px; align-items: center; text-align: center">
        <h2 class="h2">准备好了就开始</h2>
        <p class="lead">登录后下载，协助端和锁主机各装一次。</p>
        <div class="actions" style="justify-content: center">
            <a class="btn btn-p" href="/download#assist">下载远程协助诊断</a>
            <a class="btn btn-o" href="/repair">返回工具介绍</a>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
