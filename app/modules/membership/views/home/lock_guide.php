<?php
$homePage = 'lock-guide';
$homeTitle = '使用说明 · XT网络锁助手';
$homeDescription = 'XT网络锁助手使用说明：注册账号、安装、登录、自动加入品茗网络锁网络、用激活码或余额开通使用权、品茗盒子与品茗软件改锁主机、打开品茗软件。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/membership/views/home/partials/lock_subnav.php';

$guideSteps = [
    'step1' => '注册账号',
    'step2' => '下载并安装',
    'step3' => '登录助手',
    'step4' => '自动加入网络',
    'step5' => '开通使用权',
    'step6' => '品茗盒子改锁主机',
    'step7' => '检查并打开品茗软件',
];
// 示意图里助手窗口的标题栏
$lockBar = '<div class="mk-bar"><span class="t">XT网络锁助手</span><span class="wc">— ▢ ✕</span></div>';
?>
<?php include APP_DIR . '/modules/site/views/home/partials/guide_style.php'; ?>

<section class="sec sec-white sec-bb gridbg" style="padding-top: 64px; padding-bottom: 56px">
    <div class="wrap" style="gap: 36px">
        <div class="wrap wrap-row hero">
            <div class="head" style="gap: 14px; flex: 1 1 440px; min-width: 0">
                <span class="eyebrow">XT网络锁助手 · 使用说明</span>
                <h1 style="margin: 0; font-size: 44px; line-height: 1.22; font-weight: 900; letter-spacing: -.5px">七步用上品茗网络锁：<br>登录、开通、打开软件</h1>
                <p class="lead">品茗加密锁插在平台的<b>锁主机</b>上，你的电脑通过 <b>ZeroTier 品茗网络锁网络</b>远程用锁。XT网络锁助手把加网、开通、改配置都做好了，你只要登录、开通使用权，然后打开品茗软件。</p>
            </div>
            <?php echo $productMesh('lock'); ?>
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
            <article class="card"><h3>Windows 10/11 64 位</h3><p>装品茗软件的那台电脑。Windows 7/8 或 32 位系统暂不支持，请联系客服人工配置。</p></article>
            <article class="card"><h3>本站账号</h3><p>用邮箱 <a href="/register">免费注册</a>，助手用同一个账号登录。</p></article>
            <article class="card"><h3>激活码或余额</h3><p>有客服发的品茗激活码直接激活；没有就用余额购买，余额可用充值码充值。</p></article>
            <article class="card"><h3>管理员确认</h3><p>安装 ZeroTier、修改 Program Files 里的配置时，Windows 会弹「是否允许更改」，点「是」。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap" style="gap: 48px">

        <!-- 第 1 步 -->
        <div class="gd-step" id="step1">
            <div class="gd-text">
                <h2><span class="step">1</span>注册本站账号</h2>
                <ol class="gd-list">
                    <li>打开 <a href="/register">注册页</a>，填邮箱、用户名和密码<span class="gd-n">1</span>，按提示收邮箱验证码完成注册。</li>
                    <li>记住<b>邮箱和密码</b>，第 3 步在助手里登录要用。</li>
                </ol>
                <div class="gd-tip">已经有本站账号（比如在用 XT远程打印或 XT项目管理），直接用这个账号，跳到第 2 步。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 免费注册</span></div>
                        <div class="mk-main">
                            <div class="mk-card mk-hi">
                                <h4>注册账号<span class="gd-n">1</span></h4>
                                <div class="mk-row"><span style="width: 52px; color: var(--mmuted)">邮箱</span><span class="mk-in val">zhang@example.com</span></div>
                                <div class="mk-row"><span style="width: 52px; color: var(--mmuted)">用户名</span><span class="mk-in val">张三</span></div>
                                <div class="mk-row"><span style="width: 52px; color: var(--mmuted)">密码</span><span class="mk-in val">••••••••</span></div>
                                <div class="mk-row" style="justify-content: flex-end"><span class="mk-btn">注册</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：在本站注册账号</div>
                </div>
            </div>
        </div>

        <!-- 第 2 步 -->
        <div class="gd-step" id="step2">
            <div class="gd-text">
                <h2><span class="step">2</span>下载并安装</h2>
                <ol class="gd-list">
                    <li>到 <a href="/download#lock">下载中心</a> 下载「XT网络锁助手」安装版，双击打开。</li>
                    <li>安装程序先<b>识别系统</b>：Windows 10/11 64 位才会继续，其他系统会说明原因并退出。</li>
                    <li>选择<b>安装位置</b><span class="gd-n">1</span>，默认装在 C:\Program Files\XTLockHelper，可以点「浏览」改到别的盘；勾选是否创建桌面快捷方式。</li>
                    <li>点<b>「安装」</b>，等进度条走完。缺界面运行环境 WebView2 时会自动安装，约 1 分钟。</li>
                    <li>完成页勾选<b>「立即打开 XT网络锁助手」</b><span class="gd-n">2</span>，点「完成」。</li>
                </ol>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">安装 - XT网络锁助手</span><span class="wc">— ✕</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>选择目标位置</h4>
                                <span class="mk-hint">安装程序将把 XT网络锁助手 安装到下列文件夹中。</span>
                                <div class="mk-row mk-hi"><span class="mk-in val mono">C:\Program Files\XTLockHelper</span><span class="mk-btn ghost sm">浏览…</span><span class="gd-n">1</span></div>
                                <div class="mk-row"><span class="mk-box on"></span><span>创建桌面快捷方式</span></div>
                                <div class="mk-row" style="justify-content: flex-end"><span class="mk-btn ghost sm">取消</span><span class="mk-btn sm">安装</span></div>
                            </div>
                            <div class="mk-card">
                                <h4>XT网络锁助手 安装完成</h4>
                                <div class="mk-row mk-hi"><span class="mk-box on"></span><span>立即打开 XT网络锁助手</span><span class="gd-n">2</span></div>
                                <div class="mk-row" style="justify-content: flex-end"><span class="mk-btn sm">完成</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：选安装位置 → 安装 → 完成后打开</div>
                </div>
            </div>
        </div>

        <!-- 第 3 步 -->
        <div class="gd-step" id="step3">
            <div class="gd-text">
                <h2><span class="step">3</span>登录助手</h2>
                <ol class="gd-list">
                    <li>在助手里填第 1 步注册的<b>邮箱和密码</b><span class="gd-n">1</span>，点<b>「登录」</b>。</li>
                    <li>还没有账号点<b>「在线注册」</b><span class="gd-n">2</span>，会在浏览器打开注册页，注册后回来登录。</li>
                    <li>登录后右上角显示用户名和<b>余额</b>。下次打开助手不用再登录。</li>
                </ol>
                <div class="gd-tip">忘记密码请联系客服重置。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <?php echo $lockBar; ?>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>1 登录账号</h4>
                                <div class="mk-row mk-hi"><span class="mk-in val">zhang@example.com</span><span class="mk-in val">••••••••</span><span class="mk-btn">登录</span><span class="gd-n">1</span></div>
                                <span class="mk-hint">还没有账号？<span class="mk-link mk-hi">在线注册</span><span class="gd-n">2</span>（在浏览器打开网站，注册后回来登录）</span>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：用本站账号登录</div>
                </div>
            </div>
        </div>

        <!-- 第 4 步 -->
        <div class="gd-step" id="step4">
            <div class="gd-text">
                <h2><span class="step">4</span>自动安装 ZeroTier 并加入网络</h2>
                <ol class="gd-list">
                    <li>登录后助手自动检查 ZeroTier：没安装就<b>自动下载安装</b>，然后加入品茗网络锁网络。弹出管理员确认时点「是」。</li>
                    <li>「ZeroTier 网络」卡片显示<b>「等待授权」</b><span class="gd-n">1</span>：已经加入，第 5 步开通后自动授权。</li>
                    <li>显示<b>「已连通」</b>就是好了，后面会显示本机地址和分到的 IP。</li>
                    <li>提示网卡类别是「公用」时，点<b>「修复网卡类别」</b>改成专用，否则可能被防火墙拦住。</li>
                </ol>
                <div class="gd-tip">自动安装没成功，可以点卡片上的<b>「安装并加入网络」</b>再试一次；仍不行重启电脑后再打开助手。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <?php echo $lockBar; ?>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>1 ZeroTier 网络</h4><span class="mk-pill warn mk-hi">等待授权</span><span class="gd-n">1</span></div>
                                <span class="mk-hint">已加入网络（本机地址 a07d2b9c41），购买后自动授权。</span>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：已加入品茗网络锁网络，等开通后授权（地址为示例）</div>
                </div>
            </div>
        </div>

        <!-- 第 5 步 -->
        <div class="gd-step" id="step5">
            <div class="gd-text">
                <h2><span class="step">5</span>开通使用权</h2>
                <p>在「网络锁租用」卡片里，三种方式任选：</p>
                <ol class="gd-list">
                    <li><b>激活码激活</b><span class="gd-n">1</span>：点「激活码激活」，输入客服发的 32 位品茗激活码，点「激活」。不扣余额。</li>
                    <li><b>余额购买</b><span class="gd-n">2</span>：点「购买 ¥… / … 天」，确认后从余额扣款。</li>
                    <li><b>充值码充值</b><span class="gd-n">3</span>：余额不够时，点「充值码充值」输入 RC 开头的充值码，到账后再购买。</li>
                </ol>
                <p>开通后立即授权本机，卡片显示<b>剩余时间、到期时间和开通方式</b>。快到期时点<b>「续费」</b>顺延，配置不用重做。</p>
                <div class="gd-warn">一个激活码只能用一次，用后绑定这台电脑和你的账号。换电脑请联系客服。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <?php echo $lockBar; ?>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>2 网络锁租用</h4><span class="mk-pill warn">未购买</span></div>
                                <div class="mk-kv"><span>价格</span><b>¥30 / 7 天</b></div>
                                <div class="mk-kv"><span>当前余额</span><b>¥50.00</b></div>
                                <div class="mk-row"><span class="mk-btn sm mk-hi">购买 ¥30 / 7 天</span><span class="gd-n">2</span><span class="mk-btn ghost sm mk-hi">激活码激活</span><span class="gd-n">1</span><span class="mk-btn ghost sm mk-hi">充值码充值</span><span class="gd-n">3</span></div>
                            </div>
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>2 网络锁租用</h4><span class="mk-pill ok">使用中</span></div>
                                <div class="mk-kv"><span>剩余时间</span><b style="color: var(--mok)">6 天 23 小时</b></div>
                                <div class="mk-kv"><span>到期时间</span><b>2026-10-30 15:20</b></div>
                                <div class="mk-kv"><span>开通方式</span><b>激活码</b></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：开通前（上）与开通后（下），价格以实际为准</div>
                </div>
            </div>
        </div>

        <!-- 第 6 步 -->
        <div class="gd-step" id="step6">
            <div class="gd-text">
                <h2><span class="step">6</span>品茗盒子改锁主机</h2>
                <ol class="gd-list">
                    <li>开通后助手<b>自动</b>检查品茗盒子，把网络锁地址改成平台的锁主机，改之前先备份原配置。</li>
                    <li>显示<b>「已配置」</b><span class="gd-n">1</span>就是好了。</li>
                    <li>显示「需要修改」且提示品茗盒子正在运行：先退出品茗盒子（右下角托盘图标右键退出），再点<b>「改为锁主机地址」</b>。</li>
                    <li>显示「未安装」：点<b>「安装品茗盒子」</b>自动下载安装，安装包较大，请耐心等。</li>
                </ol>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <?php echo $lockBar; ?>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>3 品茗盒子</h4><span class="mk-pill ok mk-hi">已配置</span><span class="gd-n">1</span></div>
                                <span class="mk-hint">已指向锁主机，连接正常。</span>
                                <div class="mk-row"><span class="mk-btn ghost sm">打开品茗盒子</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：品茗盒子已指向锁主机</div>
                </div>
            </div>
        </div>

        <!-- 第 7 步 -->
        <div class="gd-step" id="step7">
            <div class="gd-text">
                <h2><span class="step">7</span>检查并打开品茗软件</h2>
                <ol class="gd-list">
                    <li>「品茗软件」卡片列出本机装的品茗软件，开通后能修的会<b>自动修复</b>。</li>
                    <li>还显示红字的：有<b>「修复」</b><span class="gd-n">1</span>就点它；有<b>「下载修复」</b><span class="gd-n">2</span>就点它，助手会下载官方「新加密锁客户端配置程序」，在里面选网络锁、填本部署提供的锁主机地址。</li>
                    <li>显示绿字「网络锁配置正常」后，点<b>「打开」</b><span class="gd-n">3</span>启动软件，就能正常用锁。</li>
                    <li>刚装了新的品茗软件，点右上角<b>「重新检测」</b>。</li>
                </ol>
                <div class="gd-tip">以后每次只要打开助手，看一眼剩余时间，在列表里点「打开」品茗软件即可。有新版本时窗口顶部会提示，点「立即更新」。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <?php echo $lockBar; ?>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>4 品茗软件</h4><span class="mk-btn ghost sm">重新检测</span></div>
                                <div class="mk-host"><div style="flex: 1; min-width: 0"><b>品茗胜算造价计控软件</b><div class="mk-hint" style="color: var(--mok)">网络锁配置正常</div></div><span class="mk-btn ghost sm mk-hi">打开</span><span class="gd-n">3</span></div>
                                <div class="mk-host"><div style="flex: 1; min-width: 0"><b>品茗 BIM 土建计量软件</b><div class="mk-hint" style="color: #c42b1c">锁服务器地址未指向锁主机</div></div><span class="mk-btn sm mk-hi">修复</span><span class="gd-n">1</span></div>
                                <div class="mk-host"><div style="flex: 1; min-width: 0"><b>品茗安全计算软件</b><div class="mk-hint" style="color: #c42b1c">缺少网络锁配置</div></div><span class="mk-btn sm mk-hi">下载修复</span><span class="gd-n">2</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：品茗软件列表（软件名称为示例）</div>
                </div>
            </div>
        </div>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">遇到问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>开通了，品茗软件还是找不到锁？</summary><p>先看助手里 ZeroTier 是否「已连通」、品茗盒子是否「已配置」、软件是否「网络锁配置正常」。都正常还不行，关掉品茗软件和品茗盒子重新打开；网卡是「公用」的点「修复网卡类别」。</p></details>
            <details class="faq"><summary>激活码提示「已被使用」或「设备已绑定」？</summary><p>一个激活码只能用一次，并绑定第一次激活的电脑和账号。换电脑或重装系统后需要客服在后台解绑。</p></details>
            <details class="faq"><summary>提示余额不足？</summary><p>点「充值码充值」输入充值码，到账后再点购买。也可以在网站用户中心充值。</p></details>
            <details class="faq"><summary>管理员确认点了「否」怎么办？</summary><p>再点一次对应按钮（安装并加入网络、改为锁主机地址、修复），弹出时点「是」。</p></details>
            <details class="faq"><summary>到期后还能用吗？</summary><p>到期后本机网络授权自动撤销。打开助手续费或输入新的激活码，马上恢复，不用重新配置。</p></details>
            <details class="faq"><summary>怎么卸载？</summary><p>在「设置 → 应用」或控制面板「程序和功能」里卸载 XT网络锁助手。ZeroTier、品茗盒子和品茗软件保持原样，已开通的时间不受影响。</p></details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
