<?php
$homePage = 'printer-guide';
$homeTitle = '使用说明 · XT远程打印';
$homeDescription = 'XT远程打印从零开始的使用说明：开通 ZeroTier 私有网络、打印机电脑加入网络并共享、网站授权备注、自己的电脑添加打印机，然后在任何软件里直接打印。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/print/views/home/partials/printer_subnav.php';

$guideSteps = [
    'step1' => '开通私有网络',
    'step2' => '打印机电脑加入网络',
    'step3' => '网站授权并备注',
    'step4' => '共享打印机',
    'step5' => '你的电脑加入网络',
    'step6' => '添加远程打印机',
    'step7' => '开始打印',
];
?>
<?php include APP_DIR . '/modules/site/views/home/partials/guide_style.php'; ?>

<section class="sec sec-white sec-bb gridbg" style="padding-top: 64px; padding-bottom: 56px">
    <div class="wrap" style="gap: 36px">
        <div class="wrap wrap-row hero">
            <div class="head" style="gap: 14px; flex: 1 1 440px; min-width: 0">
                <span class="eyebrow">XT远程打印 · 使用说明</span>
                <h1 style="margin: 0; font-size: 44px; line-height: 1.22; font-weight: 900; letter-spacing: -.5px">七步用上远程打印：<br>在哪都能用办公室的打印机</h1>
                <p class="lead">XT远程打印靠 <b>ZeroTier 私有网络</b>把两台电脑连起来：办公室接打印机的电脑和你手上的电脑加入同一张私有网络后，不管隔多远，都像插在同一个路由器上一样。万物互联，全球互联。所以第一件事是先有一张属于你自己的私有网络。</p>
            </div>
            <?php echo $productMesh('printer'); ?>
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
            <article class="card"><h3>接打印机的电脑</h3><p>Windows 7 及以上。打印机用 USB 接着，在这台电脑上能正常打印。它是「共享端」，要一直开机，别让它睡眠。</p></article>
            <article class="card"><h3>要打印的电脑</h3><p>Windows 10 及以上，或 Mac（macOS 11 及以上）。它是「使用端」，台数不限。Win7 只能当共享端。</p></article>
            <article class="card"><h3>本站账号和余额</h3><p>用来开通私有网络。还没有账号先 <a href="/register">免费注册</a>；余额可以用充值卡充值。</p></article>
            <article class="card"><h3>两边都能上网</h3><p>不用公网 IP，不用在路由器上做端口映射。两台电脑都能正常上网就行。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap" style="gap: 48px">

        <!-- 第 1 步 -->
        <div class="gd-step" id="step1">
            <div class="gd-text">
                <h2><span class="step">1</span>开通你的私有网络</h2>
                <p>私有网络是你自己的一张「虚拟局域网」，有一个 16 位的<b>网络 ID</b>，后面每台电脑都要加入它。</p>
                <ol class="gd-list">
                    <li><a href="/login">登录</a>本站（没有账号先 <a href="/register">注册</a>），在用户中心充值余额。</li>
                    <li>打开「平台商城」，在私有网络商品上点<b>「选择档位并开通」</b>。</li>
                    <li>填<b>网络名称</b><span class="gd-n">1</span>，比如「公司打印」；选<b>授权档位</b><span class="gd-n">2</span>，然后点<b>「确认开通并支付」</b><span class="gd-n">3</span>。</li>
                    <li>开通后在<b>「我的网络」</b>里能看到网络 ID，点<b>「复制 ID」</b><span class="gd-n">4</span>，下面要用。</li>
                </ol>
                <div class="gd-tip">档位就是能授权几台电脑：打印机电脑算 1 台，每台要打印的电脑各算 1 台。比如 1 台打印机电脑 + 3 个人的电脑，至少要 4 台的档位。</div>
                <p class="small-note" style="margin: 0">已经有私有网络（比如在用 XT项目管理），直接用那张网，跳到第 2 步。</p>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 平台商城 / 开通网络</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>开通「私有网络」</h4>
                                <span class="mk-hint">起个名字、选好授权档位就能开通。IP 池、路由和 IPv4 分配由平台自动配置。</span>
                                <div class="mk-row"><span style="width: 60px; color: var(--mmuted)">网络名称</span><span class="mk-in val mk-hi">公司打印<span class="gd-n">1</span></span></div>
                                <div class="mk-row"><span style="width: 60px; color: var(--mmuted)">授权档位</span><span class="mk-hi mk-inline" style="gap: 6px; display: inline-flex; flex-wrap: wrap"><span class="mk-chip">2 台</span><span class="mk-chip on">5 台</span><span class="mk-chip">10 台</span><span class="gd-n">2</span></span></div>
                                <div class="mk-row" style="justify-content: space-between; border-top: 1px solid var(--mline); padding-top: 8px"><span class="mk-hint">本次支付 · 支付后余额</span><span class="mk-btn mk-hi">确认开通并支付<span class="gd-n">3</span></span></div>
                            </div>
                        </div>
                    </div>
                </div>
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>公司打印 <span class="mk-pill ok">正常</span></h4><span class="mk-hint">到期时间 2027-10-22</span></div>
                                <div class="mk-row"><span class="mk-hint">网络 ID</span><b class="mono" style="font-size: 13px">8bd5124fd6a3c7e1</b><span class="mk-btn ghost sm mk-hi">复制 ID<span class="gd-n">4</span></span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：开通私有网络，拿到网络 ID（图中 ID 为示例）</div>
                </div>
            </div>
        </div>

        <!-- 第 2 步 -->
        <div class="gd-step" id="step2">
            <div class="gd-text">
                <h2><span class="step">2</span>打印机电脑：安装并加入网络</h2>
                <p>在<b>接着打印机的那台电脑</b>上操作。</p>
                <ol class="gd-list">
                    <li>到 <a href="/download#printer">下载中心</a> 下载 XT远程打印<b>安装版</b>并安装。安装版会自动识别 Win7 / Win10，装对应的程序。</li>
                    <li>打开 XT远程打印，看<b>左下角</b><span class="gd-n">1</span>：ZeroTier 显示「未连接」时，右边会自动出现「ZeroTier 网络」卡片；没出现就点左下角<b>「ZeroTier 设置」</b>。</li>
                    <li>把第 1 步复制的<b>网络 ID</b> 粘贴进去<span class="gd-n">2</span>，点<b>「安装并加入」</b><span class="gd-n">3</span>。没装 ZeroTier 会自动下载安装（Win7 自动装 1.6 版），装好自动加入。</li>
                    <li>加入后提示「正在等管理员授权本机（节点地址 ……）」<span class="gd-n">4</span>。<b>记下这 10 位节点地址</b>，第 3 步在网站上靠它认出这台电脑。</li>
                </ol>
                <div class="gd-tip">Win7 电脑上 XT远程打印的设置界面在浏览器里打开（地址 127.0.0.1:9641），内容和下图一样。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程打印</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path></svg></span><div>XT远程打印<small>v1.0</small></div></div>
                                <div class="mk-nav"><span class="on">远程打印机</span><span>共享本机打印机</span><span>打印记录</span></div>
                                <div class="mk-foot mk-hi">
                                    <span class="gd-n">1</span>
                                    <div class="mk-kv"><span>本机</span><b>OFFICE-PC</b></div>
                                    <div class="mk-kv"><span>ZeroTier</span><b style="color: var(--mwarn)">未连接</b></div>
                                    <span class="mk-link">ZeroTier 设置</span>
                                    <div class="mk-kv"><span>后台服务</span><b style="color: var(--mok)">运行中</b></div>
                                </div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card" style="border-color: #9FB4E6">
                                    <h4>ZeroTier 网络</h4>
                                    <span class="mk-hint">本机还没装 ZeroTier。填上网络 ID 点「安装并加入」，会自动下载安装。</span>
                                    <div class="mk-row">
                                        <span class="mk-in val mono mk-hi">8bd5124fd6a3c7e1<span class="gd-n">2</span></span>
                                        <span class="mk-btn mk-hi">安装并加入<span class="gd-n">3</span></span>
                                    </div>
                                    <span class="mk-msg busy mk-hi" style="padding: 4px 6px">已加入网络，正在等管理员在 ZeroTier 网络里授权本机（节点地址 <b class="mono">3f9c1e7a52</b>）。授权后会自动分到 IP。<span class="gd-n">4</span></span>
                                </div>
                                <div class="mk-card"><h4>已添加的远程打印机</h4><span class="mk-hint">还没有添加远程打印机，在下面搜索并添加。</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：在 XT远程打印 里一键安装 ZeroTier 并加入网络</div>
                </div>
            </div>
        </div>

        <!-- 第 3 步 -->
        <div class="gd-step" id="step3">
            <div class="gd-text">
                <h2><span class="step">3</span>在网站上授权，并写好备注</h2>
                <p>新电脑加入网络后不能马上通，要你在网站上<b>同意（授权）</b>。顺手写个备注，以后一眼认出是哪台。</p>
                <ol class="gd-list">
                    <li>登录本站 → 「我的网络」→ 点进这张网络，看到成员列表。</li>
                    <li>找到状态是<b>「待授权」</b>、<b>成员 ID 和第 2 步节点地址一样</b>的那一行<span class="gd-n">1</span>。</li>
                    <li>在这一行的<b>「名称」</b>里写备注<span class="gd-n">2</span>，比如「办公室打印机电脑」。写完一秒自动保存。</li>
                    <li>点右上角<b>「解锁编辑」</b><span class="gd-n">3</span>，再点这一行的<b>「授权」</b>开关<span class="gd-n">4</span>。</li>
                    <li>选<b>授权多久</b><span class="gd-n">5</span>，点<b>「确认授权」</b>。</li>
                </ol>
                <div class="gd-warn">授权时长到了会自动取消授权，这台电脑就连不上了。打印机电脑建议选<b>「永久」</b>，网络续费时别忘了它。</div>
                <p>授权后几秒到一分钟，XT远程打印左下角的 ZeroTier 会从「未连接」变成一个 IP（比如 10.147.20.11），说明连上了。</p>
                <p class="small-note" style="margin: 0">为防误触，授权、桥接和移除默认锁定，操作一次后自动重新锁定。手机浏览器也能打开网站授权，不用在电脑旁边。</p>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络 / 公司打印</span></div>
                        <div class="mk-main">
                            <div class="mk-card" style="padding: 0; gap: 0; overflow: hidden">
                                <div class="mk-row" style="justify-content: space-between; padding: 8px 10px; border-bottom: 1px solid var(--mline)"><h4>成员 · 1 个待授权</h4><span class="mk-btn ghost sm mk-hi">解锁编辑<span class="gd-n">3</span></span></div>
                                <div style="overflow-x: auto">
                                    <table class="mk-tbl">
                                        <thead><tr><th>名称</th><th>成员 ID</th><th>授权</th><th class="hide-sm">IP</th><th>状态</th></tr></thead>
                                        <tbody>
                                            <tr class="warn">
                                                <td><span class="mk-in val mk-hi" style="height: 22px; min-width: 104px">办公室打印机电脑<span class="gd-n">2</span></span></td>
                                                <td class="mono"><span class="mk-hi mk-inline" style="padding: 1px 3px">3f9c1e7a52<span class="gd-n">1</span></span></td>
                                                <td><span class="mk-hi mk-inline" style="padding: 2px"><span class="mk-sw"></span><span class="gd-n">4</span></span></td>
                                                <td class="hide-sm" style="color: var(--mmuted)">—</td>
                                                <td><span class="mk-pill warn" style="margin: 0">待授权</span></td>
                                            </tr>
                                            <tr class="warn">
                                                <td colspan="5">
                                                    <div class="mk-row" style="background: #fff; border: 1px solid #f0d9a8; border-radius: 8px; padding: 8px">
                                                        <b>授权多久？</b>
                                                        <span class="mk-hi mk-inline" style="gap: 4px; flex-wrap: wrap"><span class="mk-chip">30 天</span><span class="mk-chip">90 天</span><span class="mk-chip">365 天</span><span class="mk-chip on">永久</span><span class="gd-n">5</span></span>
                                                        <span class="mk-btn sm" style="background: #2457D6">确认授权</span>
                                                        <span class="mk-hint">取消</span>
                                                    </div>
                                                </td>
                                            </tr>
                                        </tbody>
                                    </table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：网站「我的网络」成员列表，按节点地址找到这台电脑并授权</div>
                </div>
            </div>
        </div>

        <!-- 第 4 步 -->
        <div class="gd-step" id="step4">
            <div class="gd-text">
                <h2><span class="step">4</span>打印机电脑：开启共享</h2>
                <p>还是在<b>接着打印机的那台电脑</b>上，打开 XT远程打印。</p>
                <ol class="gd-list">
                    <li>点左侧<b>「共享本机打印机」</b><span class="gd-n">1</span>。</li>
                    <li>勾上<b>「开启共享」</b><span class="gd-n">2</span>，在下面的列表里<b>勾选要共享的打印机</b><span class="gd-n">3</span>。</li>
                    <li>想防止别人乱用，可以填<b>访问口令</b>（不填也行），点<b>「保存」</b><span class="gd-n">4</span>。</li>
                    <li>页面上会显示<b>本机 ZeroTier IP</b>，记下来。别的电脑搜不到时，手动填这个 IP 就行。</li>
                </ol>
                <div class="gd-tip">这台电脑要保持开机：Windows「设置 → 系统 → 电源」里把「睡眠」改成「从不」。XT远程打印装好后开机自动在后台运行，窗口可以关掉。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程打印</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path></svg></span><div>XT远程打印<small>v1.0</small></div></div>
                                <div class="mk-nav"><span>远程打印机</span><span class="on mk-hi">共享本机打印机<span class="gd-n">1</span></span><span>打印记录</span></div>
                                <div class="mk-foot">
                                    <div class="mk-kv"><span>本机</span><b>OFFICE-PC</b></div>
                                    <div class="mk-kv"><span>ZeroTier</span><b class="mono">10.147.20.11</b></div>
                                    <span class="mk-link">ZeroTier 设置</span>
                                    <div class="mk-kv"><span>后台服务</span><b style="color: var(--mok)">运行中</b></div>
                                </div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>共享本机打印机</h4>
                                    <span class="mk-hint">在接着打印机的那台电脑上开启。电脑要保持开机。</span>
                                    <span class="mk-hi mk-inline" style="align-self: flex-start; align-items: center; gap: 6px; padding: 2px 4px"><span class="mk-box on"></span><b>开启共享</b><span class="gd-n">2</span></span>
                                    <span class="mk-hint" style="color: var(--mtext)">本机 ZeroTier IP：<b class="mono">10.147.20.11</b>　局域网 IP：192.168.1.20</span>
                                    <div style="overflow-x: auto">
                                        <table class="mk-tbl">
                                            <thead><tr><th>共享</th><th>打印机</th><th class="hide-sm">驱动</th><th>状态</th></tr></thead>
                                            <tbody>
                                                <tr><td><span class="mk-hi mk-inline" style="padding: 1px"><span class="mk-box on"></span><span class="gd-n">3</span></span></td><td>HP LaserJet Pro M404</td><td class="hide-sm" style="color: var(--mmuted)">HP LaserJet Pro M404-M405 PCL 6</td><td><span class="mk-pill ok" style="margin: 0">就绪</span></td></tr>
                                                <tr><td><span class="mk-box"></span></td><td>Microsoft Print to PDF</td><td class="hide-sm" style="color: var(--mmuted)">Microsoft Print To PDF</td><td><span class="mk-pill ok" style="margin: 0">就绪</span></td></tr>
                                            </tbody>
                                        </table>
                                    </div>
                                    <div class="mk-row"><span class="mk-in">访问口令（可不填；填了对方添加时要输入）</span><span class="mk-btn mk-hi">保存<span class="gd-n">4</span></span></div>
                                    <span class="mk-msg">已开启共享（1 台打印机）。</span>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：勾选要共享的打印机并保存</div>
                </div>
            </div>
        </div>

        <!-- 第 5 步 -->
        <div class="gd-step" id="step5">
            <div class="gd-text">
                <h2><span class="step">5</span>你的电脑：安装并加入同一张网</h2>
                <p>换到<b>要打印的电脑</b>（你的笔记本、家里的电脑）上，做法和第 2、3 步一样：</p>
                <ol class="gd-list">
                    <li><b>Windows</b>：下载安装 XT远程打印，在「ZeroTier 网络」里填<b>同一个网络 ID</b>，点「安装并加入」，记下节点地址。</li>
                    <li><b>Mac</b>：在 <a href="/download#printer">下载中心</a> 下载 XT远程打印 Mac 版安装；ZeroTier 到 <a href="https://www.zerotier.com/download/" target="_blank" rel="noopener">ZeroTier 官网</a> 下载 Mac 版，装好后加入同一个网络 ID。</li>
                    <li>回到网站成员列表，给这台新电脑<b>写备注并授权</b>，比如「张三笔记本」<span class="gd-n">1</span>。</li>
                    <li>授权后两台都显示<b>「在线」</b>并分到 IP<span class="gd-n">2</span>，就连通了。</li>
                </ol>
                <div class="gd-tip">要给同事也用？每多一个人，就让他在自己电脑上做这一步和第 6 步，你在网站上授权一下就行。打印机电脑不用再动。</div>
                <p class="small-note" style="margin: 0">Mac 第一次打开安装包提示「无法验证开发者」时，到「系统设置 → 隐私与安全性」点「仍要打开」。</p>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络 / 公司打印</span></div>
                        <div class="mk-main">
                            <div class="mk-card" style="padding: 0; gap: 0; overflow: hidden">
                                <div class="mk-row" style="justify-content: space-between; padding: 8px 10px; border-bottom: 1px solid var(--mline)"><h4>成员 · 2 台在线</h4><span class="mk-btn ghost sm">解锁编辑</span></div>
                                <div style="overflow-x: auto">
                                    <table class="mk-tbl">
                                        <thead><tr><th>名称</th><th>成员 ID</th><th>授权</th><th class="hide-sm">授权到期</th><th>IP</th><th>状态</th></tr></thead>
                                        <tbody>
                                            <tr><td>办公室打印机电脑</td><td class="mono">3f9c1e7a52</td><td><span class="mk-sw on"></span></td><td class="hide-sm">永久</td><td class="mono">10.147.20.11</td><td><span class="mk-pill ok" style="margin: 0">● 在线</span></td></tr>
                                            <tr><td><span class="mk-hi mk-inline" style="padding: 1px 3px">张三笔记本<span class="gd-n">1</span></span></td><td class="mono">a07d2b9c41</td><td><span class="mk-sw on"></span></td><td class="hide-sm mono">2027-10-22</td><td class="mono">10.147.20.35</td><td><span class="mk-hi mk-inline" style="padding: 1px"><span class="mk-pill ok" style="margin: 0">● 在线</span><span class="gd-n">2</span></span></td></tr>
                                        </tbody>
                                    </table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：两台电脑都已授权、在线</div>
                </div>
            </div>
        </div>

        <!-- 第 6 步 -->
        <div class="gd-step" id="step6">
            <div class="gd-text">
                <h2><span class="step">6</span>你的电脑：搜索并添加打印机</h2>
                <p>在<b>要打印的电脑</b>上打开 XT远程打印，停在左侧<b>「远程打印机」</b>页。</p>
                <ol class="gd-list">
                    <li>在「添加远程打印机」里点<b>「搜索」</b><span class="gd-n">1</span>，大约 5～10 秒。对方设了访问口令的，先在旁边填上口令。</li>
                    <li>搜到办公室那台电脑和它共享的打印机<span class="gd-n">2</span>。右边的名字是本机打印机列表里显示的名字，可以改。</li>
                    <li>点<b>「添加」</b><span class="gd-n">3</span>。第一次要从办公室电脑拷驱动并自动安装，<b>要等一两分钟</b>，别关窗口。</li>
                    <li>添加好后出现在「已添加的远程打印机」里，点<b>「打印测试页」</b><span class="gd-n">4</span>，办公室出纸就成功了。</li>
                </ol>
                <div class="gd-tip">搜不到？在左边输入框里直接填办公室电脑的 ZeroTier IP（第 4 步记下的），再点「搜索」。</div>
                <p class="small-note" style="margin: 0">Mac 版不用拷驱动，点开「应用程序」里的 XT远程打印，在浏览器页面里同样「搜索 → 添加」。</p>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT远程打印</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path></svg></span><div>XT远程打印<small>v1.0</small></div></div>
                                <div class="mk-nav"><span class="on">远程打印机</span><span>共享本机打印机</span><span>打印记录</span></div>
                                <div class="mk-foot">
                                    <div class="mk-kv"><span>本机</span><b>ZHANGSAN-NB</b></div>
                                    <div class="mk-kv"><span>ZeroTier</span><b class="mono">10.147.20.35</b></div>
                                    <span class="mk-link">ZeroTier 设置</span>
                                    <div class="mk-kv"><span>后台服务</span><b style="color: var(--mok)">运行中</b></div>
                                </div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>已添加的远程打印机</h4>
                                    <div class="mk-remote">
                                        <span class="ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path></svg></span>
                                        <div class="body"><b>HP LaserJet Pro M404（OFFICE-PC）</b><span class="mk-pill ok">在线 · 就绪</span><div class="sub">OFFICE-PC 上的「HP LaserJet Pro M404」 · 经 ZeroTier，延迟 38 毫秒</div></div>
                                        <span class="mk-btn ghost sm mk-hi">打印测试页<span class="gd-n">4</span></span>
                                    </div>
                                </div>
                                <div class="mk-card">
                                    <h4>添加远程打印机</h4>
                                    <div class="mk-row">
                                        <span class="mk-in">对方 IP（可不填）</span>
                                        <span class="mk-in">访问口令（对方设置了才需要）</span>
                                        <span class="mk-btn mk-hi">搜索<span class="gd-n">1</span></span>
                                    </div>
                                    <span class="mk-msg">找到 1 台电脑</span>
                                    <div class="mk-host mk-hi">
                                        <span class="gd-n">2</span>
                                        <div><span class="hn">OFFICE-PC</span><span class="ha mono">10.147.20.11</span></div>
                                        <div class="mk-prn">
                                            <div class="pn">HP LaserJet Pro M404<span class="mk-pill ok">就绪</span><small>HP LaserJet Pro M404-M405 PCL 6</small></div>
                                            <span class="mk-in val" style="flex: 0 1 190px">HP LaserJet Pro M404（OFFICE-PC）</span>
                                            <span class="mk-btn sm mk-hi">添加<span class="gd-n">3</span></span>
                                        </div>
                                    </div>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：搜索办公室电脑，添加打印机，打印测试页</div>
                </div>
            </div>
        </div>

        <!-- 第 7 步 -->
        <div class="gd-step" id="step7">
            <div class="gd-text">
                <h2><span class="step">7</span>开始打印</h2>
                <p>以后就和用本地打印机一样，不用上传文件，也不用打开 XT远程打印。</p>
                <ol class="gd-list">
                    <li>在 Word、WPS、Excel、PDF 阅读器、CAD 等任何软件里点<b>「打印」</b>（或按 Ctrl+P）。</li>
                    <li>打印机选刚才添加的那台<span class="gd-n">1</span>，比如「HP LaserJet Pro M404（OFFICE-PC）」。</li>
                    <li>份数、单双面、纸张、纸盒照常设置，点<b>「打印」</b><span class="gd-n">2</span>，办公室的打印机马上出纸。</li>
                </ol>
                <div class="gd-tip">在办公室时自动走局域网，在外面时自动走 ZeroTier，不用切换。每份打印都在「打印记录」里能查到。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">打印</span><span class="wc">✕</span></div>
                        <div class="mk-dialog">
                            <div class="mk-field" style="align-items: start"><span style="padding-top: 5px">打印机</span>
                                <div style="display: flex; flex-direction: column; gap: 4px; min-width: 0">
                                    <span class="mk-select mk-hi"><span style="overflow: hidden; text-overflow: ellipsis">HP LaserJet Pro M404（OFFICE-PC）</span><span>▾</span><span class="gd-n">1</span></span>
                                    <div class="mk-drop">
                                        <div class="on">HP LaserJet Pro M404（OFFICE-PC）</div>
                                        <div>Microsoft Print to PDF</div>
                                        <div>导出为 WPS PDF</div>
                                    </div>
                                </div>
                            </div>
                            <div class="mk-field"><span>份数</span><span class="mk-select" style="width: 80px">1<span>▾</span></span></div>
                            <div class="mk-field"><span>双面</span><span class="mk-select">双面打印，长边翻转<span>▾</span></span></div>
                            <div class="mk-field"><span>纸张</span><span class="mk-select">A4<span>▾</span></span></div>
                            <div class="mk-row" style="justify-content: flex-end; gap: 8px"><span class="mk-btn ghost">取消</span><span class="mk-btn mk-hi">打印<span class="gd-n">2</span></span></div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：在任何软件的打印窗口里选远程打印机</div>
                </div>
            </div>
        </div>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">遇到问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>左下角 ZeroTier 一直是「未连接」</summary><p>多半是还没在网站上授权，或者授权到期被自动取消了。到网站「我的网络」里找这台电脑的节点地址，看授权开关是不是开着、授权到期时间过没过。网络本身到期了也会连不上，需要续费。</p></details>
            <details class="faq"><summary>搜不到办公室的电脑</summary><p>按顺序检查：办公室电脑开着机；它的 XT远程打印 开了「共享本机打印机」并勾了打印机；两台电脑左下角 ZeroTier 都显示了 IP；两台在同一张网络里。还不行就在搜索框直接填办公室电脑的 ZeroTier IP。</p></details>
            <details class="faq"><summary>搜到了，但提示「设置了访问口令」</summary><p>办公室电脑设了访问口令。问管理员要口令，填在「访问口令」框里重新搜索。</p></details>
            <details class="faq"><summary>点了「添加」很久没反应</summary><p>第一次添加要从办公室电脑拷驱动，驱动大的要一两分钟，网速慢时更久，请不要关窗口。失败了再点一次「添加」即可。</p></details>
            <details class="faq"><summary>点了打印，办公室没出纸</summary><p>先在 XT远程打印 的「打印记录」里看这份打印的结果。显示连不上，说明办公室电脑关机或断网；显示已发送但没出纸，到办公室电脑上看打印机是不是缺纸、卡纸或脱机。</p></details>
            <details class="faq"><summary>左下角「后台服务」不是「运行中」</summary><p>点左下角「重新启动服务」。还不行就重启电脑，或重新安装 XT远程打印。后台服务没运行时不能打印。</p></details>
            <details class="faq"><summary>授权的电脑数量不够了</summary><p>每台加入网络的电脑都占一个授权名额。不用的电脑可以在网站成员列表里「移除」；不够用时到平台商城换更高的档位。</p></details>
            <details class="faq"><summary>要停用某个人的打印权限</summary><p>在网站成员列表里把这台电脑的「授权」关掉或移除，它就连不上了。也可以在办公室电脑上设访问口令，改口令后旧的电脑要重新输入才能用。</p></details>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt" style="padding-top: 56px; padding-bottom: 56px">
    <div class="wrap" style="gap: 16px; align-items: center; text-align: center">
        <h2 class="h2">准备好了就开始</h2>
        <p class="lead">先开通私有网络，再给两台电脑装上 XT远程打印。</p>
        <div class="actions" style="justify-content: center">
            <a class="btn btn-p" href="<?php echo $homeLoggedIn ? '/user/platform-mall' : '/register'; ?>"><?php echo $homeLoggedIn ? '开通私有网络' : '免费注册'; ?></a>
            <a class="btn btn-o" href="/download#printer">下载 XT远程打印</a>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
