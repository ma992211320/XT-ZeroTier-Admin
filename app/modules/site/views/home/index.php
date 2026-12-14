<?php
$homePage = 'home';
$homeTitle = 'ZeroTier 管理平台 · 远程打印、项目文件、网络锁，一张网连起来';
$homeDescription = '一张 ZeroTier 私有网络，把公司、家里、工地的电脑连在一起：在外面点打印办公室出纸，项目资料放自己的专机，加密锁连不上一键体检。';
include APP_DIR . '/modules/site/views/home/layout_start.php';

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
$okCheck = $homeCheck('var(--ok)');

// 网络图两侧：左边是谁在用，右边是能用到什么。top 与 SVG 连线端点对应。
$meshDevices = [
    ['公司电脑', '办公室', 42, '<rect x="3" y="4" width="18" height="12" rx="2"></rect><path d="M8 20h8M12 16v4"></path>'],
    ['家里电脑', '居家办公', 152, '<rect x="3" y="4" width="18" height="12" rx="2"></rect><path d="M8 20h8M12 16v4"></path>'],
    ['工地笔记本', '手机热点', 262, '<rect x="4" y="5" width="16" height="11" rx="1.5"></rect><path d="M2 19h20"></path>'],
    ['出差 / 手机', '酒店、高铁', 372, '<rect x="7" y="2.5" width="10" height="19" rx="2.5"></rect><path d="M11 18h2"></path>'],
];
$meshThings = [
    ['打印机', 'XT远程打印', '/printer', 'teal', 30, '<path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path>'],
    ['数据文件', 'XT项目管理', '/projects', 'violet', 118, '<ellipse cx="12" cy="6" rx="8" ry="3"></ellipse><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"></path><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"></path>'],
    ['租用网络锁', 'XT网络锁助手', '/lock', 'lock', 206, '<rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 0 1 8 0v4"></path>'],
    ['网络锁', '远程协助诊断', '/repair', 'amber', 294, '<circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path>'],
    ['还能连更多', 'NAS、监控等', '', 'more', 382, '<circle cx="5" cy="12" r="1.6"></circle><circle cx="12" cy="12" r="1.6"></circle><circle cx="19" cy="12" r="1.6"></circle>'],
];
$meshIco = function ($paths) {
    return '<span class="mk"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' . $paths . '</svg></span>';
};
?>

<section class="sec sec-bb">
    <div class="wrap wrap-row hero">
        <div class="hero-text">
            <span class="pulse mono">私有网络 · 万物互联 · 全球互联</span>
            <h1>不在一个办公室，<br>也像在<span class="hl">同一个局域网</span></h1>
            <p class="lead">一张 ZeroTier 私有网络，把公司、家里、工地的电脑连在一起：在外面点打印，办公室马上出纸；项目资料放自己的专机；加密锁连不上，一键体检。</p>
            <div class="actions">
                <?php if ($homeLoggedIn): ?>
                <a class="btn btn-p" href="<?php echo htmlspecialchars($homeAccountHref); ?>">进入用户中心</a>
                <?php else: ?>
                <a class="btn btn-p" href="/register">免费注册</a>
                <?php endif; ?>
                <a class="btn btn-o" href="/console-guide">看使用说明</a>
            </div>
            <div class="checks">
                <span><?php echo $okCheck; ?>不用公网 IP，不开端口</span>
                <span><?php echo $okCheck; ?>只有你授权的设备进得来</span>
                <span><?php echo $okCheck; ?>同一路由器下自动走局域网</span>
            </div>
        </div>
        <div style="flex: 1 1 560px; min-width: 0">
            <div class="mesh" role="img" aria-label="万物互联：公司、家里、工地、出差的电脑和手机加入同一张 ZeroTier 私有网络，就能用到打印机、数据文件、租用的品茗网络锁和锁诊断，还能连 NAS、监控、远程桌面等更多设备">
                <svg class="mesh-lines" viewBox="0 0 580 470" aria-hidden="true">
                    <?php foreach ($meshDevices as $i => $d): $y = $d[2] + 28; $ey = round(235 + ($y - 235) * 0.08); ?>
                    <path class="ln" d="M172 <?php echo $y; ?>C225 <?php echo $y; ?> 215 <?php echo $ey; ?> 250 <?php echo $ey; ?>"></path>
                    <path class="fl<?php echo $i % 2 ? ' r' : ''; ?>" d="M172 <?php echo $y; ?>C225 <?php echo $y; ?> 215 <?php echo $ey; ?> 250 <?php echo $ey; ?>"></path>
                    <?php endforeach; ?>
                    <?php foreach ($meshThings as $i => $t): $y = $t[4] + 29; $ey = round(235 + ($y - 235) * 0.08); $more = $t[3] === 'more'; ?>
                    <path class="ln<?php echo $more ? ' dash' : ''; ?>" d="M330 <?php echo $ey; ?>C365 <?php echo $ey; ?> 360 <?php echo $y; ?> 408 <?php echo $y; ?>"></path>
                    <?php if (!$more): ?><path class="fl<?php echo $i % 2 ? '' : ' r'; ?>" d="M330 <?php echo $ey; ?>C365 <?php echo $ey; ?> 360 <?php echo $y; ?> 408 <?php echo $y; ?>"></path><?php endif; ?>
                    <?php endforeach; ?>
                </svg>
                <?php foreach ($meshDevices as $d): ?>
                <div class="mesh-node l" style="top: <?php echo $d[2]; ?>px"><?php echo $meshIco($d[3]); ?><span><b><?php echo $d[0]; ?></b><small><?php echo $d[1]; ?></small></span></div>
                <?php endforeach; ?>
                <div class="mesh-hub">
                    <svg width="30" height="30" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><circle cx="12" cy="12" r="9"></circle><path d="M3 12h18M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z"></path></svg>
                    <b>ZeroTier</b><span>私有网络</span>
                </div>
                <?php foreach ($meshThings as $t): ?>
                <?php if ($t[2] !== ''): ?>
                <a class="mesh-node r <?php echo $t[3]; ?>" href="<?php echo $t[2]; ?>" style="top: <?php echo $t[4]; ?>px"><?php echo $meshIco($t[5]); ?><span><b><?php echo $t[0]; ?> →</b><small><?php echo $t[1]; ?></small></span></a>
                <?php else: ?>
                <div class="mesh-node r <?php echo $t[3]; ?>" style="top: <?php echo $t[4]; ?>px"><?php echo $meshIco($t[5]); ?><span><b><?php echo $t[0]; ?></b><small><?php echo $t[1]; ?></small></span></div>
                <?php endif; ?>
                <?php endforeach; ?>
            </div>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bb" id="products">
    <div class="wrap">
        <div class="head">
            <span class="eyebrow">01 / 一张网，五样工具</span>
            <h2 class="h2">按你要解决的问题选工具</h2>
            <p class="lead">都跑在同一张 ZeroTier 网上。只用网页管网络也行，桌面工具按需下载，每个都有图文使用说明。</p>
        </div>
        <div class="bento">
            <article class="card wide c-blue">
                <div class="body">
                    <span class="ico"><svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><circle cx="12" cy="12" r="9"></circle><path d="M3 12h18M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z"></path></svg></span>
                    <div><h3 class="product-title">网页控制台</h3><p class="product-fit">管理员 · 不用装软件，手机也能管</p></div>
                    <ul><li>开通私有网络，给成员一键授权</li><li>看谁在线、IP、到期时间</li><li>不在专机旁也能批准储存端用户</li></ul>
                    <div class="links"><a href="/console">了解 →</a><a href="/console-guide">使用说明 →</a></div>
                </div>
                <div class="mini" aria-hidden="true">
                    <div class="mini-bar"><i></i><i></i><i></i><span>我的网络 / 公司网络 · 成员</span></div>
                    <div class="mini-row"><span class="dot"></span><b>办公室打印机电脑</b><span class="ip mono">10.147.20.11</span><span class="mini-pill">在线</span></div>
                    <div class="mini-row"><span class="dot"></span><b>项目库专机</b><span class="ip mono">10.147.20.5</span><span class="mini-pill">在线</span></div>
                    <div class="mini-row"><span class="dot"></span><b>张三笔记本</b><span class="ip mono">10.147.20.35</span><span class="mini-pill">在线</span></div>
                    <div class="mini-row"><span class="dot is-wait"></span><b>新设备 a07d2b9c41</b><span class="ip mono">—</span><span class="mini-pill is-wait">待授权</span></div>
                </div>
            </article>
            <article class="card c-teal">
                <span class="ico ico-teal"><svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path></svg></span>
                <div><h3 class="product-title">XT远程打印</h3><p class="product-fit">打印机在办公室，人在外面</p></div>
                <ul><li>在外面点打印，办公室马上出纸</li><li>Windows 和 Mac 都能打</li><li>自动装驱动，Win7 也能共享</li></ul>
                <div class="links"><a href="/printer">了解 →</a><a href="/printer-guide">使用说明 →</a></div>
            </article>
            <article class="card wide c-violet">
                <div class="body">
                    <span class="ico ico-violet"><svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><ellipse cx="12" cy="6" rx="8" ry="3"></ellipse><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"></path><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"></path></svg></span>
                    <div><h3 class="product-title">XT项目管理</h3><p class="product-fit">团队共享项目资料 · 储存端 + 用户端</p></div>
                    <ul><li>资料放一台专机，按项目和分类管</li><li>覆盖留历史版本，删除能还原</li><li>每人每个共享单独设下载、上传、删除</li></ul>
                    <div class="links"><a href="/projects">了解 →</a><a href="/projects-guide">使用说明 →</a></div>
                </div>
                <div class="mini" aria-hidden="true">
                    <div class="mini-bar"><i></i><i></i><i></i><span>XT项目管理 · 用户端</span></div>
                    <div class="mini-files">
                        <div class="side"><span style="color: var(--muted); font-size: 11px">共享</span><span class="on">在建项目</span><span>老资料盘</span><span>我的网盘</span></div>
                        <div class="list">
                            <div class="mini-row"><b>滨江花园 / 图纸</b></div>
                            <div class="mini-row"><b>总平面图.dwg</b><span class="ip mono">8.2 MB</span></div>
                            <div class="mini-row"><b>1#楼结构图.pdf</b><span class="ip mono">23 MB</span></div>
                            <div class="mini-row"><b>施工照片</b><span class="ip mono">—</span></div>
                        </div>
                    </div>
                </div>
            </article>
            <article class="card c-amber">
                <span class="ico ico-amber"><svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path></svg></span>
                <div><h3 class="product-title">远程协助诊断</h3><p class="product-fit">加密锁连不上、掉线、找不到锁</p></div>
                <ul><li>一键体检网卡、授权、锁主机</li><li>网卡「公用」一键改专用</li><li>锁里几个授权、哪天到期</li></ul>
                <div class="links"><a href="/repair">了解 →</a><a href="/repair-guide">使用说明 →</a></div>
            </article>
            <article class="card wide c-lock" style="grid-column: 1 / -1">
                <div class="body">
                    <span class="ico ico-lock"><svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 0 1 8 0v4"></path></svg></span>
                    <div><h3 class="product-title">XT网络锁助手</h3><p class="product-fit">不用自己买锁 · 租用品茗网络锁</p></div>
                    <ul><li>登录后自动装 ZeroTier、加入品茗网络锁网络</li><li>激活码或余额开通，剩余时间一目了然</li><li>品茗盒子和品茗软件自动指向锁主机，一键打开</li></ul>
                    <div class="links"><a href="/lock">了解 →</a><a href="/lock-guide">使用说明 →</a><a href="/download#lock">下载 →</a></div>
                </div>
                <div class="mini" aria-hidden="true">
                    <div class="mini-bar"><i></i><i></i><i></i><span>XT网络锁助手</span></div>
                    <div class="mini-row"><span class="dot"></span><b>ZeroTier 网络</b><span class="ip mono">已连通</span><span class="mini-pill">正常</span></div>
                    <div class="mini-row"><span class="dot"></span><b>网络锁租用</b><span class="ip mono">剩余 6 天 23 小时</span><span class="mini-pill">使用中</span></div>
                    <div class="mini-row"><span class="dot"></span><b>品茗盒子</b><span class="ip mono">已指向锁主机</span><span class="mini-pill">已配置</span></div>
                    <div class="mini-row"><span class="dot"></span><b>品茗软件 3 个</b><span class="ip mono">配置正常</span><span class="mini-pill">可打开</span></div>
                </div>
            </article>
        </div>
    </div>
</section>

<section class="sec sec-bb">
    <div class="wrap">
        <div class="head">
            <span class="eyebrow">02 / 四步用起来</span>
            <h2 class="h2">从注册到用上，不用懂网络</h2>
        </div>
        <ol class="steps-grid">
            <li class="card"><span class="num">01</span><h3>注册并开通网络</h3><p>免费注册，卡密充值，在平台商城开通私有网络，拿到网络 ID。</p></li>
            <li class="card"><span class="num">02</span><h3>电脑加入网络</h3><p>装对应的工具，填网络 ID 一键安装 ZeroTier 并加入。</p></li>
            <li class="card"><span class="num">03</span><h3>网站上授权</h3><p>在成员列表按节点地址找到新电脑，写备注、点授权。</p></li>
            <li class="card"><span class="num">04</span><h3>用起来</h3><p>远程打印、传项目文件、修网络锁，按各工具的使用说明走。</p></li>
        </ol>
    </div>
</section>

<?php if ($pricing): ?>
<section class="sec sec-white sec-bb" id="pricing">
    <div class="wrap">
        <div class="head">
            <span class="eyebrow">03 / 价格</span>
            <h2 class="h2">按需购买，用余额付款</h2>
            <p class="lead">注册免费。用户端、远程打印、远程协助诊断都免费下载；网络、节点和储存端使用权按下面价格购买。</p>
        </div>
        <div class="grid3" style="align-items: stretch">
            <?php if (!empty($pricing['network'])): $net = $pricing['network']; $tiers = $net['tiers'] ?? []; ?>
            <article class="card card-featured">
                <div class="price-head"><h3 class="product-title">私有网络</h3><span class="tag">推荐</span></div>
                <div class="price"><strong>¥<?php echo $fmtPrice($net['price']); ?></strong><span>/ <?php echo $fmtPeriod($net['duration_days']); ?><?php echo count($tiers) > 1 ? '起' : ''; ?></span></div>
                <span class="note">自己的网络 ID，自己给成员授权。远程打印、项目管理都用它。</span>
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
                <span class="note">不想自己建网？单台电脑加入平台的品茗网络锁网络。</span>
                <div class="price-perks">
                    <span class="li"><?php echo $homeCheck('var(--accent)'); ?>加入后可设置网络锁</span>
                    <span class="li"><?php echo $homeCheck('var(--accent)'); ?>按期续费，随用随停</span>
                </div>
                <a class="btn btn-o" href="<?php echo $buyHref; ?>"><?php echo $homeLoggedIn ? '去购买' : '注册后购买'; ?></a>
            </article>
            <?php endif; ?>
            <?php if (!empty($pricing['storaged'])): $st = $pricing['storaged']; ?>
            <article class="card">
                <h3 class="product-title">储存端使用权</h3>
                <div class="price"><strong>¥<?php echo $fmtPrice($st['price']); ?></strong><span>/ <?php echo $fmtPeriod($st['duration_days']); ?></span></div>
                <span class="note">XT项目管理的专机端，一台专机。</span>
                <div class="price-perks">
                    <span class="li"><?php echo $homeCheck('var(--accent)'); ?>成员用户端免费、不限人数</span>
                    <span class="li"><?php echo $homeCheck('var(--accent)'); ?>换电脑可解绑重新激活</span>
                </div>
                <a class="btn btn-o" href="<?php echo $buyHref; ?>"><?php echo $homeLoggedIn ? '去购买' : '注册后购买'; ?></a>
            </article>
            <?php endif; ?>
        </div>
    </div>
</section>
<?php endif; ?>

<section class="sec">
    <div class="wrap wrap-row">
        <div class="faq-side">
            <span class="eyebrow">04 / 常见问题</span>
            <h2 class="h2">开始之前</h2>
            <p class="lead">更多问题见各工具的使用说明，以及 <a href="/projects-faq">XT项目管理常见问题</a>。</p>
        </div>
        <div class="faq-list">
            <details class="faq" open><summary>要懂网络才能用吗？</summary><p>不用。网页上开通网络，电脑上装工具填网络 ID，网站上点一下授权就通了。每个工具都有图文使用说明。</p></details>
            <details class="faq"><summary>只想在网页上管网络，要装桌面工具吗？</summary><p>不用。注册登录后就能开通网络、给成员授权。远程打印、项目管理、协助诊断都是可选的桌面程序，需要时再下载。</p></details>
            <details class="faq"><summary>ZeroTier 客户端官网打不开怎么办？</summary><p><a href="/download#zerotier">下载中心</a>提供 Windows 版国内镜像，各工具里也能一键安装并加入网络。</p></details>
            <details class="faq"><summary>人不在存文件的电脑旁，能批准用户端吗？</summary><p>能。登录后打开「储存端 → 授权与成员」，批准申请、按共享勾下载 / 上传 / 删除。专机上的储存端服务要在线。</p></details>
            <details class="faq"><summary>怎么付款？</summary><p>在用户中心充值余额（支持卡密），再用余额购买网络、节点或储存端使用权。</p></details>
        </div>
    </div>
</section>

<section class="sec cta-band">
    <div class="wrap">
        <div>
            <?php if ($homeLoggedIn): ?>
            <h2>回到控制台继续管理</h2>
            <p>网络、成员、订单和储存端授权都在用户中心。</p>
            <?php else: ?>
            <h2>把分散的电脑，<span class="hl">连成一张网</span></h2>
            <p>注册免费，需要时再充值开通。</p>
            <?php endif; ?>
        </div>
        <div class="actions">
            <?php if ($homeLoggedIn): ?>
            <a class="btn btn-p" href="<?php echo htmlspecialchars($homeAccountHref); ?>">进入用户中心</a>
            <?php else: ?>
            <a class="btn btn-p" href="/register">免费注册</a>
            <?php endif; ?>
            <a class="btn btn-o" href="/download">去下载中心</a>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
