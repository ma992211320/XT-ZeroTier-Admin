<?php
$homePage = 'console';
$homeTitle = '网页控制台 · 开通 ZeroTier 网络、给成员授权';
$homeDescription = '不用装软件，在网页上开通自己的 ZeroTier 私有网络，看谁在线、给成员授权、续费，人不在专机旁也能批准储存端用户。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/site/views/home/partials/hero_mocks.php';

$pricing = isset($pricing) && is_array($pricing) ? $pricing : [];
$fmtPrice = function ($p) {
    return rtrim(rtrim(number_format((float) $p, 2, '.', ''), '0'), '.');
};
$fmtPeriod = function ($days) {
    $days = (int) $days;
    if ($days === 365 || $days === 366) {
        return '年';
    }
    return $days . ' 天';
};
$buyHref = $homeLoggedIn ? '/user/platform-mall' : '/register';
?>

<section class="sec sec-white sec-bb" style="padding-top: 64px">
    <div class="wrap wrap-row hero hero-sub">
        <div class="hero-text" style="gap: 20px">
            <span class="eyebrow">网页控制台 · 浏览器打开即用 · 注册免费</span>
            <h1>不用装软件，<br>在网页上管整张网</h1>
            <p class="lead">开通自己的 ZeroTier 私有网络，看谁在线、给成员授权、按期续费。储存端的用户申请也能在这里批，不必跑到专机旁边。</p>
            <div class="actions">
                <?php if ($homeLoggedIn): ?>
                <a class="btn btn-p" href="<?php echo htmlspecialchars($homeAccountHref); ?>">进入用户中心</a>
                <?php else: ?>
                <a class="btn btn-p" href="/register">免费注册</a>
                <?php endif; ?>
                <a class="btn btn-o" href="/console-guide">使用说明</a>
            </div>
            <span class="note">电脑、手机浏览器都能打开。成员电脑上只需装 ZeroTier 客户端。</span>
        </div>
        <?php echo $homeShot('console-hero.png', '网页控制台的网络成员列表') ?: $heroMock('console'); ?>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">两种用法</span>
            <h2 class="h2">自己建网，或者加入现成的网</h2>
        </div>
        <div class="grid2">
            <article class="card">
                <span class="tag" style="align-self: flex-start">私有网络 · 团队管理员</span>
                <p>在平台商城开通，填网络名称、选授权档位，付款后自动建好网络 ID、IP 池和路由，不用自己配。成员装 ZeroTier 加入网络 ID，你在网页上点一下授权。</p>
            </article>
            <article class="card">
                <span class="tag tag-amber" style="align-self: flex-start">加入网络节点 · 单台电脑</span>
                <p>不想自己建网，就买一个节点，把这台电脑加入平台的品茗网络锁网络，加入后可设置网络锁。按期续费，不用了就停。</p>
            </article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap">
        <h2 class="h2">主要能力</h2>
        <div class="grid3">
            <article class="card"><h3>一键开通网络</h3><p>付款后自动创建网络 ID，配好 IP 池、路由和 IPv4 分配，开通即可用。</p></article>
            <article class="card"><h3>成员授权</h3><p>新电脑加入后在成员列表里出现，点一下授权或取消，按档位上限管人数。</p></article>
            <article class="card"><h3>在线与备注</h3><p>看每台电脑在不在线、受管 IP 是多少，给节点写上使用人姓名，一眼认出是谁。</p></article>
            <article class="card"><h3>到期与续费</h3><p>网络和节点的到期时间列在一起，余额付款续期，订单记录随时查。</p></article>
            <article class="card"><h3>储存端用户授权</h3><p>XT项目管理的用户端申请会报到网站，在这里批准，按共享勾下载、上传、删除。</p></article>
            <article class="card"><h3>余额与充值卡</h3><p>先充值余额再开通或续费，也可以用充值卡充值，订单和余额变动都有记录。</p></article>
        </div>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <h2 class="h2">上手顺序</h2>
        <ol class="grid4" style="grid-template-columns: repeat(auto-fit, minmax(240px, 1fr))">
            <li class="card"><span class="step">1</span><h3>注册账号</h3><p>选个人或公司，填用户名、邮箱和密码，不用先填 ZeroTier ID。</p></li>
            <li class="card"><span class="step">2</span><h3>充值并开通</h3><p>充值余额后在平台商城开通私有网络，或购买单个节点。</p></li>
            <li class="card"><span class="step">3</span><h3>电脑加入网络</h3><p>成员装 ZeroTier 加入网络 ID。官网打不开可用 <a href="/download#zerotier">下载中心</a> 的国内镜像。</p></li>
            <li class="card"><span class="step">4</span><h3>网页上授权</h3><p>在成员列表里给新电脑点授权，写上姓名，就连通了。</p></li>
        </ol>
        <a class="back-link" href="/console-guide">每一步怎么点，看图文使用说明 →</a>
    </div>
</section>

<?php if (!empty($pricing['network']) || !empty($pricing['node'])): ?>
<section class="sec sec-white sec-bt sec-bb" id="pricing">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">价格</span>
            <h2 class="h2">注册免费，按需开通</h2>
        </div>
        <div class="grid2" style="align-items: stretch">
            <?php if (!empty($pricing['network'])): $net = $pricing['network']; $tiers = $net['tiers'] ?? []; ?>
            <article class="card card-featured">
                <div class="price-head"><h3 class="product-title">私有网络</h3><span class="tag">团队首选</span></div>
                <div class="price"><strong>¥<?php echo $fmtPrice($net['price']); ?></strong><span>/ <?php echo $fmtPeriod($net['duration_days']); ?><?php echo count($tiers) > 1 ? '起' : ''; ?></span></div>
                <span class="note">自己的 Network ID，自己给成员授权</span>
                <?php if ($tiers): ?>
                <div class="tiers">
                    <?php foreach ($tiers as $t): ?>
                    <div><span><?php echo (int) $t['seats']; ?> 个授权</span><b>¥<?php echo $fmtPrice($t['price']); ?> / <?php echo $fmtPeriod($net['duration_days']); ?></b></div>
                    <?php endforeach; ?>
                </div>
                <?php endif; ?>
                <a class="btn btn-p" href="<?php echo $buyHref; ?>"><?php echo $homeLoggedIn ? '去开通' : '注册并开通'; ?></a>
            </article>
            <?php endif; ?>
            <?php if (!empty($pricing['node'])): $node = $pricing['node']; ?>
            <article class="card">
                <h3 class="product-title">加入网络节点</h3>
                <div class="price"><strong>¥<?php echo $fmtPrice($node['price']); ?></strong><span>/ <?php echo $fmtPeriod($node['duration_days']); ?></span></div>
                <span class="note">单台电脑加入平台的品茗网络锁网络</span>
                <div class="price-perks">
                    <span class="li"><?php echo $homeCheck(); ?>加入后可设置网络锁</span>
                    <span class="li"><?php echo $homeCheck(); ?>按期续费，随用随停</span>
                </div>
                <a class="btn btn-o" href="<?php echo $buyHref; ?>"><?php echo $homeLoggedIn ? '去购买' : '注册后购买'; ?></a>
            </article>
            <?php endif; ?>
        </div>
    </div>
</section>
<?php endif; ?>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">常见问题</h2></div>
        <div class="faq-list">
            <details class="faq" open><summary>用网页控制台要装什么软件吗？</summary><p>管理员不用装，浏览器打开就行。加入网络的每台电脑需要装 ZeroTier 客户端。</p></details>
            <details class="faq"><summary>能自己选 IP 网段吗？</summary><p>不能。开通时自动分配 IP 池和路由，避免和别的网络冲突。</p></details>
            <details class="faq"><summary>授权满了怎么办？</summary><p>每个档位有授权上限，满了不能再授权。可以取消不用的电脑腾出名额，或换更高档位。</p></details>
            <details class="faq"><summary>怎么付款？</summary><p>在用户中心充值余额（支持充值卡），再用余额开通或续费。</p></details>
            <details class="faq"><summary>和其他工具是什么关系？</summary><p>网页控制台管网络本身。修锁用 <a href="/repair">远程协助诊断</a>，存文件用 <a href="/projects">XT项目管理</a>，远程打印用 <a href="/printer">XT远程打印</a>，它们都跑在这张网上。</p></details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
