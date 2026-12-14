<?php
$homePage = 'console-guide';
$homeTitle = '使用说明 · 网页控制台';
$homeDescription = '网页控制台从零开始的使用说明：注册、充值、开通 ZeroTier 私有网络、电脑加入网络、授权成员并备注、续费和节点接入。';
include APP_DIR . '/modules/site/views/home/layout_start.php';

$guideSteps = [
    'step1' => '注册账号',
    'step2' => '充值余额',
    'step3' => '开通私有网络',
    'step4' => '电脑加入网络',
    'step5' => '授权并备注',
    'step6' => '日常管理与续费',
];
?>
<?php include APP_DIR . '/modules/site/views/home/partials/guide_style.php'; ?>

<section class="sec sec-white sec-bb gridbg" style="padding-top: 64px; padding-bottom: 56px">
    <div class="wrap" style="gap: 28px">
        <div class="head" style="gap: 14px; max-width: 820px">
            <span class="eyebrow">网页控制台 · 使用说明</span>
            <h1 style="margin: 0; font-size: 44px; line-height: 1.22; font-weight: 900; letter-spacing: -.5px">六步建好自己的私有网络：<br>电脑在哪都像在同一个局域网</h1>
            <p class="lead">网页控制台就是本站的用户中心，不用装软件，电脑和手机浏览器都能打开。在这里开通 <b>ZeroTier 私有网络</b>，把公司、家里、工地的电脑加进来，谁能进网由你点一下授权说了算。远程打印、项目文件、网络锁都靠这张网。万物互联，全球互联。</p>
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
        <h2 class="h2" style="font-size: 24px; line-height: 32px">先分清两种用法</h2>
        <div class="gd-req">
            <article class="card"><h3>私有网络 · 自己建网</h3><p>团队管理员用。在平台商城开通一张自己的网，按档位决定能授权几台电脑。本说明主要讲这个。</p></article>
            <article class="card"><h3>节点接入 · 加入现成的网</h3><p>只有一台电脑、要连品茗网络锁的用。在平台商城买一个节点，填上这台电脑的节点地址，自动授权进网。见第 6 步最后。</p></article>
            <article class="card"><h3>需要准备</h3><p>一个能收信的邮箱（注册验证用）、充值卡密（开通要用余额），要入网的电脑能上网即可，不用公网 IP。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap" style="gap: 48px">

        <div class="gd-step" id="step1">
            <div class="gd-text">
                <h2><span class="step">1</span>注册账号</h2>
                <ol class="gd-list">
                    <li>打开 <a href="/register">免费注册</a>，选<b>账号类型</b><span class="gd-n">1</span>：个人用户或企业用户（企业要填公司名称）。</li>
                    <li>填用户名、邮箱，点<b>「获取验证码」</b><span class="gd-n">2</span>，把邮箱里收到的 6 位验证码填进来。</li>
                    <li>设好密码，点<b>「验证邮箱并注册」</b><span class="gd-n">3</span>。注册不收费。</li>
                </ol>
                <div class="gd-tip">验证码 5 分钟有效。收不到就看看垃圾邮件箱。以后登录用这个邮箱和密码，XT 系列软件也用同一个账号。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 注册账号</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>注册账号</h4>
                                <div class="mk-row"><span style="width: 70px; color: var(--mmuted)">账号类型</span><span class="mk-hi mk-inline" style="gap: 6px"><span class="mk-chip on">个人用户</span><span class="mk-chip">企业用户</span><span class="gd-n">1</span></span></div>
                                <div class="mk-row"><span style="width: 70px; color: var(--mmuted)">用户名</span><span class="mk-in val">zhangsan</span></div>
                                <div class="mk-row"><span style="width: 70px; color: var(--mmuted)">邮箱</span><span class="mk-in val">zhangsan@example.com</span></div>
                                <div class="mk-row"><span style="width: 70px; color: var(--mmuted)">邮箱验证码</span><span class="mk-in">6 位邮箱验证码</span><span class="mk-btn ghost sm mk-hi">获取验证码<span class="gd-n">2</span></span></div>
                                <div class="mk-row"><span style="width: 70px; color: var(--mmuted)">密码</span><span class="mk-in">至少 6 位</span></div>
                                <span class="mk-btn mk-hi" style="justify-content: center">验证邮箱并注册<span class="gd-n">3</span></span>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：注册页</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step2">
            <div class="gd-text">
                <h2><span class="step">2</span>充值余额</h2>
                <p>开通网络、节点和储存端使用权都从余额扣。</p>
                <ol class="gd-list">
                    <li>登录后，在左侧菜单「账户」下点<b>「卡密充值」</b><span class="gd-n">1</span>。</li>
                    <li>把买到的卡密粘贴进去<span class="gd-n">2</span>，点<b>「立即兑换」</b><span class="gd-n">3</span>，马上到账。</li>
                </ol>
                <div class="gd-warn">每张卡密只能用一次。卡密转给别人等于把余额给了对方，请尽快兑换。兑换记录在「订单与流水」里。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 卡密充值</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-nav">
                                    <span class="mk-hint">概览</span><span>仪表盘</span>
                                    <span class="mk-hint">网络</span><span>我的网络</span><span>节点接入</span>
                                    <span class="mk-hint">交易</span><span>平台商城</span><span>订单与流水</span>
                                    <span class="mk-hint">账户</span><span class="on mk-hi">卡密充值<span class="gd-n">1</span></span><span>个人资料</span>
                                </div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>兑换卡密</h4>
                                    <span class="mk-hint">在发卡网买到卡密后，在这里兑换。每张只能用一次，兑换成功立即到账。</span>
                                    <div class="mk-row"><span class="mk-hint">当前余额</span><b>¥0.00</b></div>
                                    <span class="mk-in val mono mk-hi">XXXX-XXXX-XXXX-XXXX<span class="gd-n">2</span></span>
                                    <span class="mk-btn mk-hi" style="align-self: flex-start">立即兑换<span class="gd-n">3</span></span>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：用户中心左侧菜单与卡密充值</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step3">
            <div class="gd-text">
                <h2><span class="step">3</span>开通私有网络</h2>
                <ol class="gd-list">
                    <li>左侧点<b>「平台商城」</b>，在「网络」商品上点<b>「选择档位并开通」</b>。</li>
                    <li>填<b>网络名称</b><span class="gd-n">1</span>（自动检查能不能用），选<b>授权档位</b><span class="gd-n">2</span>，点<b>「确认开通并支付」</b><span class="gd-n">3</span>。</li>
                    <li>开通后到<b>「我的网络」</b>，能看到网络 ID、到期时间和授权席位，点<b>「复制 ID」</b><span class="gd-n">4</span>。</li>
                </ol>
                <div class="gd-tip">档位 = 最多能授权几台电脑。IP 池、路由由平台自动配好，开通即可用，不能自选网段。以后人多了可以开通更大的档位扩容。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 平台商城 / 开通网络</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <h4>开通「私有网络」</h4>
                                <div class="mk-row"><span style="width: 60px; color: var(--mmuted)">网络名称</span><span class="mk-in val mk-hi">公司网络<span class="gd-n">1</span></span></div>
                                <div class="mk-row"><span style="width: 60px; color: var(--mmuted)">授权档位</span><span class="mk-hi mk-inline" style="gap: 6px; flex-wrap: wrap"><span class="mk-chip">5 台</span><span class="mk-chip on">10 台</span><span class="mk-chip">20 台</span><span class="gd-n">2</span></span></div>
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
                                <div class="mk-row" style="justify-content: space-between"><h4>公司网络 <span class="mk-pill ok">正常</span></h4><span class="mk-hint">到期 2027-10-22</span></div>
                                <div class="mk-row"><span class="mk-hint">网络 ID</span><b class="mono" style="font-size: 13px">8bd5124fd6a3c7e1</b><span class="mk-btn ghost sm mk-hi">复制 ID<span class="gd-n">4</span></span></div>
                                <div class="mk-row"><span class="mk-hint">授权席位 3 / 10 台 · 在线 2</span><span class="mk-btn sm" style="margin-left: auto">管理成员</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：开通网络，在「我的网络」拿到网络 ID（图中 ID 为示例）</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step4">
            <div class="gd-text">
                <h2><span class="step">4</span>电脑加入网络</h2>
                <p>在每台要入网的电脑上装 ZeroTier 客户端，加入第 3 步的网络 ID。</p>
                <ol class="gd-list">
                    <li>到 <a href="/download#zerotier">下载中心</a> 下载 ZeroTier（Win10 及以上；Win7/8 用旧版）。Mac、手机到 ZeroTier 官网下载。</li>
                    <li>装好后点任务栏右下角的 ZeroTier 图标<span class="gd-n">1</span>，选<b>「Join New Network…」</b><span class="gd-n">2</span>，粘贴网络 ID，点 Join。</li>
                    <li>记下菜单最上面 <b>My Address</b> 后面的 10 位<b>节点地址</b><span class="gd-n">3</span>，下一步在网站上靠它认出这台电脑。</li>
                </ol>
                <div class="gd-tip">更省事：XT远程打印、XT项目管理、远程协助诊断里都有「一键安装并加入」，填网络 ID 就自动装好 ZeroTier 并加入，不用手动操作。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk" style="max-width: 360px; margin: 0 auto">
                        <div class="mk-bar"><span class="t">任务栏 · ZeroTier 菜单</span></div>
                        <div class="mk-dialog" style="gap: 0; padding: 8px">
                            <div class="mk-hi" style="padding: 6px 8px; margin-bottom: 6px"><span class="gd-n">3</span>My Address: <b class="mono">3f9c1e7a52</b></div>
                            <div style="padding: 6px 8px; color: var(--mmuted)">Network: 8bd5124fd6a3c7e1</div>
                            <div class="mk-hi" style="padding: 6px 8px; margin: 4px 0"><span class="gd-n">2</span>Join New Network…</div>
                            <div style="padding: 6px 8px">Show Networks…</div>
                            <div style="padding: 6px 8px; border-top: 1px solid var(--mline)">Quit ZeroTier One</div>
                        </div>
                        <div class="mk-bar" style="border-top: 1px solid var(--mline); border-bottom: 0; justify-content: flex-end; gap: 10px"><span class="mk-hi mk-inline" style="padding: 0 4px; color: #E5A100">⬢<span class="gd-n">1</span></span><span>中</span><span>12:30</span></div>
                    </div>
                    <div class="gd-cap">示意图：ZeroTier 客户端菜单（英文界面）</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step5">
            <div class="gd-text">
                <h2><span class="step">5</span>在网站上授权，并写好备注</h2>
                <ol class="gd-list">
                    <li>「我的网络」→ 点<b>「管理成员」</b>，进到成员列表。</li>
                    <li>新加入的电脑显示<b>「待授权」</b>，按<b>成员 ID = 节点地址</b>找到它<span class="gd-n">1</span>。</li>
                    <li>在<b>「名称」</b>里写备注<span class="gd-n">2</span>，比如「张三笔记本」，一秒后自动保存。</li>
                    <li>点<b>「解锁编辑」</b><span class="gd-n">3</span>，再点这一行的<b>「授权」</b>开关<span class="gd-n">4</span>，选授权多久<span class="gd-n">5</span>，点<b>「确认授权」</b>。</li>
                </ol>
                <div class="gd-warn">授权到期会自动取消授权，这台电脑就断开了。要一直用的电脑（打印机电脑、储存端专机）建议选「永久」。</div>
                <p>授权后几秒到一分钟，这台电脑分到 IP，状态变成「在线」。也可以在「我的网络」里点<b>「填节点地址，直接授权」</b>，不用等它出现在列表里。</p>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络 / 公司网络</span></div>
                        <div class="mk-main">
                            <div class="mk-card" style="padding: 0; gap: 0; overflow: hidden">
                                <div class="mk-row" style="justify-content: space-between; padding: 8px 10px; border-bottom: 1px solid var(--mline)"><h4>成员 · 1 个待授权</h4><span class="mk-btn ghost sm mk-hi">解锁编辑<span class="gd-n">3</span></span></div>
                                <div style="overflow-x: auto">
                                    <table class="mk-tbl">
                                        <thead><tr><th>名称</th><th>成员 ID</th><th>授权</th><th class="hide-sm">IP</th><th>状态</th></tr></thead>
                                        <tbody>
                                            <tr><td>办公室电脑</td><td class="mono">5d21e08b6c</td><td><span class="mk-sw on"></span></td><td class="hide-sm mono">10.147.20.11</td><td><span class="mk-pill ok" style="margin: 0">● 在线</span></td></tr>
                                            <tr class="warn">
                                                <td><span class="mk-in val mk-hi" style="height: 22px; min-width: 90px">张三笔记本<span class="gd-n">2</span></span></td>
                                                <td class="mono"><span class="mk-hi mk-inline" style="padding: 1px 3px">3f9c1e7a52<span class="gd-n">1</span></span></td>
                                                <td><span class="mk-hi mk-inline" style="padding: 2px"><span class="mk-sw"></span><span class="gd-n">4</span></span></td>
                                                <td class="hide-sm" style="color: var(--mmuted)">—</td>
                                                <td><span class="mk-pill warn" style="margin: 0">待授权</span></td>
                                            </tr>
                                            <tr class="warn">
                                                <td colspan="5">
                                                    <div class="mk-row" style="background: #fff; border: 1px solid #f0d9a8; border-radius: 8px; padding: 8px">
                                                        <b>授权多久？</b>
                                                        <span class="mk-hi mk-inline" style="gap: 4px; flex-wrap: wrap"><span class="mk-chip">30 天</span><span class="mk-chip">90 天</span><span class="mk-chip on">365 天</span><span class="mk-chip">永久</span><span class="gd-n">5</span></span>
                                                        <span class="mk-btn sm" style="background: #2457D6">确认授权</span>
                                                    </div>
                                                </td>
                                            </tr>
                                        </tbody>
                                    </table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：成员列表，按节点地址找到新电脑并授权</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step6">
            <div class="gd-text">
                <h2><span class="step">6</span>日常管理与续费</h2>
                <ul class="gd-list">
                    <li><b>看谁在线</b>：成员列表能按「在线 / 待授权」筛选，搜名称、成员 ID 或 IP。</li>
                    <li><b>停用一台电脑</b>：解锁编辑后关掉它的授权开关，或点「移除」。</li>
                    <li><b>续费</b>：「我的网络」里到期前点续费，余额支付。网络过期后成员授权暂停，续费后自动恢复。</li>
                    <li><b>订单与流水</b>：所有开通、续费、充值都有记录。</li>
                    <li><b>储存端授权与成员</b>：用 XT项目管理的，左侧「储存端 → 授权与成员」里能批准用户端、改共享权限，详见 <a href="/projects-guide">XT项目管理使用说明</a>。</li>
                </ul>
                <div class="gd-tip"><b>只想把一台电脑接入品茗网络锁？</b>不用建网：左侧「平台商城」买一个「节点」商品，填这台电脑的 10 位节点地址，加入网络后自动授权，在「节点接入」里查看和续期。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络</span></div>
                        <div class="mk-main">
                            <div class="mk-card">
                                <div class="mk-row" style="justify-content: space-between"><h4>公司网络 <span class="mk-pill warn">12 天后到期</span></h4><span class="mk-btn sm mk-hi">续费 ¥…<span class="gd-n">1</span></span></div>
                                <div class="mk-row"><span class="mk-hint">授权席位 4 / 10 台 · 在线 3</span><span class="mk-btn ghost sm" style="margin-left: auto">管理成员</span></div>
                            </div>
                            <div class="mk-card">
                                <h4>节点接入 · 我加入的节点</h4>
                                <table class="mk-tbl">
                                    <thead><tr><th>网络</th><th>节点地址</th><th>授权剩余</th><th>连接</th></tr></thead>
                                    <tbody><tr><td>品茗网络锁</td><td class="mono">a07d2b9c41</td><td>365 天</td><td><span class="mk-pill ok" style="margin: 0">在线</span></td></tr></tbody>
                                </table>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：网络续费与节点接入</div>
                </div>
            </div>
        </div>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">遇到问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>电脑加入了，成员列表里看不到</summary><p>点成员列表右上角「刷新」。确认电脑上 ZeroTier 加入的是正确的网络 ID，且这台电脑能上网。还看不到就在「我的网络」里用「填节点地址，直接授权」。</p></details>
            <details class="faq"><summary>授权了，电脑还是连不上别的电脑</summary><p>等一分钟让它分到 IP。再看对方电脑是否在线。Windows 把 ZeroTier 网卡识别成「公用网络」时会拦入站连接，改成「专用」再试（XT 系列软件和远程协助诊断里有一键改专用）。</p></details>
            <details class="faq"><summary>席位不够了</summary><p>不用的电脑在成员列表里移除，席位就空出来。不够用时在平台商城开通更大的档位。</p></details>
            <details class="faq"><summary>网络到期了会怎样</summary><p>成员授权暂停，电脑之间断开，数据不会丢。续费后自动恢复授权。</p></details>
            <details class="faq"><summary>人不在电脑旁，能授权吗</summary><p>能。手机浏览器打开本站登录即可，在成员列表里授权和备注。</p></details>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt" style="padding-top: 56px; padding-bottom: 56px">
    <div class="wrap" style="gap: 16px; align-items: center; text-align: center">
        <h2 class="h2">准备好了就开始</h2>
        <p class="lead">注册免费，需要时再充值开通。</p>
        <div class="actions" style="justify-content: center">
            <a class="btn btn-p" href="<?php echo $homeLoggedIn ? '/user/platform-mall' : '/register'; ?>"><?php echo $homeLoggedIn ? '开通私有网络' : '免费注册'; ?></a>
            <a class="btn btn-o" href="/console">返回网页控制台介绍</a>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
