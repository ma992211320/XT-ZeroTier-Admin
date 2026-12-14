<?php
$homePage = 'projects-guide';
$homeTitle = '使用说明 · XT项目管理';
$homeDescription = 'XT项目管理从零开始的使用说明：购买储存端使用权、专机激活并选项目库、加入私有网络、建共享、成员装用户端连上、批准设备设权限、日常传文件。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/projects/views/home/partials/projects_subnav.php';

$guideSteps = [
    'step1' => '购买使用权',
    'step2' => '专机装储存端并激活',
    'step3' => '项目库与服务',
    'step4' => '专机加入网络',
    'step5' => '建共享',
    'step6' => '成员装用户端',
    'step7' => '批准设备、设权限',
    'step8' => '日常传文件',
];
$pcIco = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><ellipse cx="12" cy="6" rx="8" ry="3"></ellipse><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"></path><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"></path></svg>';
$storagedNav = function ($on) {
    $items = ['overview' => '概览', 'machine' => '本机', 'net' => '网络', 'shares' => '共享', 'perms' => '权限', 'drive' => '网盘', 'caps' => '上传上限', 'records' => '记录'];
    $out = '';
    foreach ($items as $k => $v) {
        // 值是数字时加红框和编号，否则只高亮当前页
        $here = isset($on[$k]);
        $num = $here && is_int($on[$k]);
        $badge = $num ? '<span class="gd-n">' . $on[$k] . '</span>' : '';
        $cls = $here ? ($num ? 'on mk-hi' : 'on') : '';
        $out .= '<span class="' . $cls . '">' . $v . $badge . '</span>';
    }
    return $out;
};
?>
<?php include APP_DIR . '/modules/site/views/home/partials/guide_style.php'; ?>

<section class="sec sec-white sec-bb gridbg" style="padding-top: 64px; padding-bottom: 56px">
    <div class="wrap" style="gap: 36px">
        <div class="wrap wrap-row hero">
            <div class="head" style="gap: 14px; flex: 1 1 440px; min-width: 0">
                <span class="eyebrow">XT项目管理 · 使用说明</span>
                <h1 style="margin: 0; font-size: 44px; line-height: 1.22; font-weight: 900; letter-spacing: -.5px">八步用起来：<br>资料放一台专机，大家在哪都能取</h1>
                <p class="lead">XT项目管理有两个程序：<b>储存端</b>装在存文件的专机上，<b>用户端</b>装在每个成员的电脑上。两边靠 <b>ZeroTier 私有网络</b>连在一起，在公司、在家、在工地都像在同一个局域网里。万物互联，全球互联。</p>
            </div>
            <?php echo $productMesh('projects'); ?>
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
        <article class="card gd-course" id="course">
            <div class="gd-course-text">
                <span class="eyebrow">完整培训课件 · 49 页 PDF</span>
                <h2 class="h2" style="font-size: 22px; line-height: 30px; margin: 0">储存端与用户端使用培训</h2>
                <p>下面八步是最快上手的路线。想系统学一遍，或者给员工做培训，看这份课件：安装配置、成员与权限、用户端操作、派工与进度、网盘与云端、升级与排障，每页配实际界面截图。适用于正式版 1.0.71 / 测试版 CS1.0.17 及以上。</p>
            </div>
            <div class="gd-course-btns">
                <a class="btn btn-o" href="/downloads/<?php echo rawurlencode('XT项目管理-使用培训课件.pdf'); ?>" download>下载 PDF（1.9 MB）</a>
            </div>
            <div class="gd-viewer" id="courseViewer" tabindex="0" aria-label="培训课件阅读器，可用左右方向键翻页"
                 data-pdf="/downloads/<?php echo rawurlencode('XT项目管理-使用培训课件.pdf'); ?>">
                <div class="gd-viewer-stage">
                    <canvas aria-hidden="true"></canvas>
                    <div class="gd-viewer-msg">滚动到这里时开始加载课件…</div>
                </div>
                <div class="gd-viewer-bar">
                    <button type="button" class="btn btn-o" data-go="-1" aria-label="上一页">‹ 上一页</button>
                    <span class="gd-viewer-num"><input type="number" min="1" value="1" aria-label="页码"> / <span class="gd-viewer-total">49</span></span>
                    <button type="button" class="btn btn-o" data-go="1" aria-label="下一页">下一页 ›</button>
                    <button type="button" class="btn btn-o gd-viewer-full" aria-label="全屏">全屏</button>
                </div>
            </div>
        </article>
<script>
(function () {
  var box = document.getElementById('courseViewer');
  if (!box) return;
  var canvas = box.querySelector('canvas'), msg = box.querySelector('.gd-viewer-msg');
  var input = box.querySelector('input'), totalEl = box.querySelector('.gd-viewer-total');
  var pdf = null, page = 1, rendering = false, queued = 0, started = false;
  var base = '/public/js/pdfjs-3.11.174/';

  function show(text) { msg.textContent = text; msg.hidden = !text; }
  function render(n) {
    if (!pdf) return;
    n = Math.max(1, Math.min(pdf.numPages, n));
    page = n; input.value = n;
    if (rendering) { queued = n; return; }
    rendering = true;
    pdf.getPage(n).then(function (p) {
      var stage = canvas.parentNode, w = stage.clientWidth;
      var v1 = p.getViewport({ scale: 1 });
      var ratio = window.devicePixelRatio || 1;
      var vp = p.getViewport({ scale: w / v1.width * ratio });
      canvas.width = vp.width; canvas.height = vp.height;
      canvas.style.width = '100%'; canvas.style.height = 'auto';
      return p.render({ canvasContext: canvas.getContext('2d'), viewport: vp }).promise;
    }).then(function () {
      rendering = false; show('');
      if (queued) { var q = queued; queued = 0; render(q); }
    }, function () { rendering = false; show('这一页没显示出来，请重试或下载 PDF 查看'); });
  }
  function start() {
    if (started) return;
    started = true;
    show('正在加载课件…');
    var s = document.createElement('script');
    s.src = base + 'pdf.min.js';
    s.onload = function () {
      var lib = window.pdfjsLib;
      lib.GlobalWorkerOptions.workerSrc = base + 'pdf.worker.min.js';
      lib.getDocument({ url: box.getAttribute('data-pdf'), cMapUrl: base + 'cmaps/', cMapPacked: true }).promise.then(function (d) {
        pdf = d; totalEl.textContent = d.numPages; input.max = d.numPages; render(1);
      }, function () { show('课件加载失败，请点上方「下载 PDF」查看'); });
    };
    s.onerror = function () { show('阅读器加载失败，请点上方「下载 PDF」查看'); };
    document.head.appendChild(s);
  }
  if ('IntersectionObserver' in window) {
    var io = new IntersectionObserver(function (es) { if (es[0].isIntersecting) { io.disconnect(); start(); } }, { rootMargin: '300px' });
    io.observe(box);
  } else { start(); }

  box.querySelectorAll('[data-go]').forEach(function (b) {
    b.onclick = function () { render(page + Number(b.getAttribute('data-go'))); };
  });
  input.onchange = function () { render(parseInt(input.value, 10) || 1); };
  box.addEventListener('keydown', function (e) {
    if (e.target === input) return;
    if (e.key === 'ArrowRight' || e.key === 'PageDown') { e.preventDefault(); render(page + 1); }
    if (e.key === 'ArrowLeft' || e.key === 'PageUp') { e.preventDefault(); render(page - 1); }
  });
  // 手机左右滑动翻页
  var x0 = null;
  canvas.addEventListener('touchstart', function (e) { x0 = e.touches[0].clientX; }, { passive: true });
  canvas.addEventListener('touchend', function (e) {
    if (x0 === null) return;
    var dx = e.changedTouches[0].clientX - x0; x0 = null;
    if (Math.abs(dx) > 40) render(page + (dx < 0 ? 1 : -1));
  });
  // 点画面左半边上一页、右半边下一页
  canvas.addEventListener('click', function (e) {
    var r = canvas.getBoundingClientRect();
    render(page + (e.clientX - r.left < r.width / 2 ? -1 : 1));
  });
  var full = box.querySelector('.gd-viewer-full');
  full.onclick = function () {
    if (document.fullscreenElement) { document.exitFullscreen(); return; }
    if (box.requestFullscreen) box.requestFullscreen(); else if (box.webkitRequestFullscreen) box.webkitRequestFullscreen();
  };
  document.addEventListener('fullscreenchange', function () {
    full.textContent = document.fullscreenElement ? '退出全屏' : '全屏';
    box.focus(); setTimeout(function () { render(page); }, 150);
  });
  var t = null;
  window.addEventListener('resize', function () { clearTimeout(t); t = setTimeout(function () { render(page); }, 200); });
})();
</script>
        <h2 class="h2" style="font-size: 24px; line-height: 32px">开始前准备</h2>
        <div class="gd-req">
            <article class="card"><h3>一台专机</h3><p>常开的 Windows 电脑，硬盘够放项目资料。它关机时成员就取不到文件。第 1～5 步都在这台上做。</p></article>
            <article class="card"><h3>成员的电脑</h3><p>Windows 电脑，装用户端。用户端免费、不限人数。</p></article>
            <article class="card"><h3>本站账号和余额</h3><p>管理员要买储存端使用权，还要一张私有网络（可在储存端软件里直接开通）。成员各自注册账号即可。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap" style="gap: 48px">

        <div class="gd-step" id="step1">
            <div class="gd-text">
                <h2><span class="step">1</span>购买储存端使用权</h2>
                <ol class="gd-list">
                    <li><a href="/login">登录</a>本站（没有账号先 <a href="/register">注册</a>），用「卡密充值」充值余额。</li>
                    <li>打开<b>「平台商城」</b>，找到<b>「储存端 · 官方」</b>商品<span class="gd-n">1</span>，点<b>「立即购买」</b><span class="gd-n">2</span>。</li>
                    <li>买好后到 <a href="/download#storaged">下载中心</a> 下载<b>储存端安装版</b>（买了使用权才能下）。</li>
                </ol>
                <div class="gd-tip">使用权跟账号走。换专机时在「储存端 → 授权与成员」里「解绑换机」，新机器重新激活即可，不用重新买。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk mk-web">
                        <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 平台商城</span></div>
                        <div class="mk-main">
                            <div class="mk-card mk-hi">
                                <span class="gd-n">1</span>
                                <div class="mk-row" style="justify-content: space-between"><h4>储存端 · 官方</h4><span class="mk-pill" style="background: #EFEAFD; color: #5B32B4">使用权</span></div>
                                <span class="mk-hint">专机安装 XT项目管理储存端，登录本账号激活本机后使用。</span>
                                <div class="mk-row" style="justify-content: space-between"><span class="mk-hint">有效期 365 天</span><span class="mk-btn mk-hi">立即购买<span class="gd-n">2</span></span></div>
                            </div>
                            <div class="mk-card" style="opacity: .6"><h4>网络 · 私有网络</h4><span class="mk-hint">选择档位并开通</span></div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：平台商城里的储存端使用权</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step2">
            <div class="gd-text">
                <h2><span class="step">2</span>专机装储存端，登录并激活</h2>
                <ol class="gd-list">
                    <li>在专机上安装储存端，打开后左侧有<b>「设置向导」</b>，列出还差哪几步，做完自动收起。</li>
                    <li>点右上角<b>「未登录」</b><span class="gd-n">1</span>，用买了使用权的本站账号登录。</li>
                    <li>到<b>「本机」</b>页<span class="gd-n">2</span>，在「储存端授权」里点<b>「激活本机」</b><span class="gd-n">3</span>。</li>
                </ol>
                <div class="gd-tip">激活后「今日对码」由网站算好、软件自动同步，不用手抄，也不用每天操作。激活所用的账号就是这台储存端的管理员。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 储存端</span><span class="mk-hi mk-inline" style="padding: 0 6px; color: var(--mtext)">未登录<span class="gd-n">1</span></span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo" style="background: #5B32B4"><?php echo $pcIco; ?></span><div>储存端<small>XT项目管理</small></div></div>
                                <div class="mk-nav"><span style="color: var(--mwarn)">设置向导</span><?php echo $storagedNav(['machine' => 2]); ?></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>储存端授权</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">状态</span><span class="mk-pill warn" style="margin: 0">未激活</span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">今日对码</span><span class="mono">—</span><span class="mk-hint">网站自动算出，软件自动同步</span></div>
                                    <div class="mk-row"><span class="mk-btn mk-hi">激活本机<span class="gd-n">3</span></span><span class="mk-btn ghost">打开网站购买/查看</span></div>
                                </div>
                                <div class="mk-card">
                                    <h4>设置向导 · 还差这些</h4>
                                    <span class="mk-hint">☐ 授权：登录本站并激活本机<br>☐ 本机：设置项目库目录<br>☐ 本机：安装并启动服务<br>☐ 网络：加入 ZeroTier<br>☐ 共享：建一个共享<br>☐ 权限：批准成员设备</span>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：储存端「本机」页，登录并激活</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step3">
            <div class="gd-text">
                <h2><span class="step">3</span>选项目库目录，装服务</h2>
                <ol class="gd-list">
                    <li>还在<b>「本机」</b>页，「项目库目录」点<b>「浏览…」</b><span class="gd-n">1</span>，选一个空间大的盘上的文件夹（比如 D:\项目库），点<b>「保存」</b><span class="gd-n">2</span>。</li>
                    <li>点<b>「安装并启动服务」</b><span class="gd-n">3</span>。储存端注册成 Windows 服务，开机自动运行，窗口关掉也不影响成员使用。</li>
                    <li>「对外连通」里可以点<b>「立即自检」</b>，有问题点「一键修复」。</li>
                </ol>
                <div class="gd-tip">「防护」里建议点一下「立即加固」，加固系统目录，防勒索。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 储存端</span><span style="color: var(--mtext)">admin</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo" style="background: #5B32B4"><?php echo $pcIco; ?></span><div>储存端<small>XT项目管理</small></div></div>
                                <div class="mk-nav"><?php echo $storagedNav(['machine' => true]); ?></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>项目库目录与服务</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">项目库目录</span><span class="mk-in val">D:\项目库</span><span class="mk-btn ghost sm mk-hi">浏览…<span class="gd-n">1</span></span><span class="mk-btn ghost sm mk-hi">保存<span class="gd-n">2</span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">服务状态</span><span class="mk-pill" style="margin: 0">未安装</span></div>
                                    <div class="mk-row"><span class="mk-btn mk-hi">安装并启动服务<span class="gd-n">3</span></span><span class="mk-btn ghost">重启服务</span></div>
                                </div>
                                <div class="mk-card"><h4>对外连通</h4><div class="mk-row"><span class="mk-btn ghost sm">立即自检</span><span class="mk-btn ghost sm">一键修复</span></div></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：设置项目库目录并安装服务</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step4">
            <div class="gd-text">
                <h2><span class="step">4</span>专机加入私有网络</h2>
                <ol class="gd-list">
                    <li>点左侧<b>「网络」</b><span class="gd-n">1</span>。</li>
                    <li>在<b>「我的网络」</b>下拉框里选已开通的网络<span class="gd-n">2</span>，点<b>「加入网络」</b><span class="gd-n">3</span>。软件自动装 ZeroTier、绑定账号并授权、加入网络，下面能看到进度。</li>
                    <li>还没有网络？本页下面的<b>「可购商品」</b>可以用余额直接开通，开通后再选。</li>
                    <li>「网络类别」显示公用时，点<b>「设为专用网络」</b><span class="gd-n">4</span>，否则成员可能连不进来。</li>
                </ol>
                <div class="gd-tip">在储存端里加入自己账号的网络会自动授权专机，不用再去网站批。网站上可以给它写个备注，比如「项目库专机」，授权建议选「永久」。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 储存端</span><span style="color: var(--mtext)">admin</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo" style="background: #5B32B4"><?php echo $pcIco; ?></span><div>储存端<small>XT项目管理</small></div></div>
                                <div class="mk-nav"><?php echo $storagedNav(['net' => 1]); ?></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>加入本机</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">我的网络</span><span class="mk-select mk-hi" style="flex: 1">公司网络 · 8bd5124fd6a3c7e1<span>▾</span><span class="gd-n">2</span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">网络 ID</span><span class="mk-in val mono">8bd5124fd6a3c7e1</span><span class="mk-btn mk-hi">加入网络<span class="gd-n">3</span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">本机地址</span><b class="mono">10.147.20.5</b></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">网络类别</span><span class="mk-pill warn" style="margin: 0">公用</span><span class="mk-btn ghost sm mk-hi">设为专用网络<span class="gd-n">4</span></span></div>
                                </div>
                                <div class="mk-card"><h4>一键加入进度</h4><span class="mk-msg">✓ 检测本机　✓ 安装 ZeroTier　✓ 读取本机地址　✓ 绑定账号并授权　✓ 加入网络　✓ 重启服务</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：储存端「网络」页一键加入</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step5">
            <div class="gd-text">
                <h2><span class="step">5</span>建共享</h2>
                <p>共享就是成员在用户端左边看到的「资料库」。</p>
                <ol class="gd-list">
                    <li>点左侧<b>「共享」</b>，在「新建共享」里选<b>共享类型</b><span class="gd-n">1</span>：
                        <br><b>项目共享</b>：在项目库里新建，按「项目 / 分类 / 文件」管理，删除进回收站，覆盖留历史版本。
                        <br><b>扫描共享</b>：绑定专机上已有的老资料目录，不搬不复制，按文件夹浏览。</li>
                    <li>填<b>共享名称</b><span class="gd-n">2</span>，项目共享再加上<b>项目分类</b>（比如 图纸、合同、照片）<span class="gd-n">3</span>。</li>
                    <li>点<b>「新建共享」</b><span class="gd-n">4</span>。可以建多个，用上移 / 下移调整用户端里的顺序。</li>
                </ol>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 储存端</span><span style="color: var(--mtext)">admin</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo" style="background: #5B32B4"><?php echo $pcIco; ?></span><div>储存端<small>XT项目管理</small></div></div>
                                <div class="mk-nav"><?php echo $storagedNav(['shares' => true]); ?></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <h4>新建共享</h4>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">共享类型</span><span class="mk-hi mk-inline" style="gap: 10px; padding: 2px 6px"><span><span class="mk-box on" style="border-radius: 99px"></span> 项目共享</span><span><span class="mk-box" style="border-radius: 99px"></span> 扫描共享</span><span class="gd-n">1</span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">共享名称</span><span class="mk-in val mk-hi">2026 在建项目<span class="gd-n">2</span></span></div>
                                    <div class="mk-row"><span class="mk-hint" style="width: 60px">项目分类</span><span class="mk-hi mk-inline" style="gap: 4px; flex-wrap: wrap"><span class="mk-chip on">图纸</span><span class="mk-chip on">合同</span><span class="mk-chip on">照片</span><span class="mk-chip">＋ 添加分类</span><span class="gd-n">3</span></span></div>
                                    <span class="mk-btn mk-hi" style="align-self: flex-start">新建共享<span class="gd-n">4</span></span>
                                </div>
                                <div class="mk-card">
                                    <table class="mk-tbl"><thead><tr><th>共享</th><th>类型</th><th class="hide-sm">项目分类</th><th>项目数</th></tr></thead>
                                    <tbody><tr><td>2026 在建项目</td><td>项目</td><td class="hide-sm">图纸 / 合同 / 照片</td><td>0</td></tr><tr><td>老资料盘</td><td>扫描</td><td class="hide-sm">E:\资料</td><td>—</td></tr></tbody></table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：新建项目共享</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step6">
            <div class="gd-text">
                <h2><span class="step">6</span>成员装用户端并连上</h2>
                <p>在<b>每个成员的电脑</b>上操作。</p>
                <ol class="gd-list">
                    <li>到 <a href="/download#client">下载中心</a> 下载用户端安装版（免费）并安装。</li>
                    <li>点右上角<b>「注册/登录」</b><span class="gd-n">1</span>，用自己的本站账号登录（注册请填真实姓名，管理员好认人）。登录后自动绑定本机 ZeroTier。</li>
                    <li>点<b>「连接设置」</b>，填管理员给的<b>网络 ID</b><span class="gd-n">2</span>，点「安装 ZeroTier」/「加入网络」<span class="gd-n">3</span>。</li>
                    <li>加入后要等管理员授权：点<b>「复制」</b><span class="gd-n">4</span>，把「我的ZeroTier ID为：……，请麻烦授权。」发给管理员。</li>
                    <li>管理员在网站「我的网络」里授权这台电脑并写上姓名（做法见 <a href="/console-guide#step5">网页控制台使用说明</a>）。授权后用户端自动查找储存端并申请使用。</li>
                </ol>
                <div class="gd-tip">查不到储存端时，点「自动查找」，或者直接填储存端 IP（专机「网络」页的本机地址）点「连接」。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 用户端　<span style="color: var(--mwarn)">未连接</span></span><span class="mk-hi mk-inline" style="padding: 0 6px; color: var(--mb)">注册/登录<span class="gd-n">1</span></span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-main" style="background: #fff">
                            <div class="mk-row" style="gap: 6px"><span class="mk-btn ghost sm">← 返回文件</span><b>设置</b><span class="mk-chip on" style="margin-left: 10px">连接</span><span class="mk-chip">窗口</span><span class="mk-chip">我的网盘</span><span class="mk-chip">此电脑</span></div>
                            <div class="mk-card">
                                <h4>连接储存端</h4>
                                <span class="mk-hint">储存端是存放项目文件的那台机器。两台机器要在同一个 ZeroTier 网络里。</span>
                                <div class="mk-row"><span class="mk-hint" style="width: 50px">网络 ID</span><span class="mk-in val mono mk-hi">8bd5124fd6a3c7e1<span class="gd-n">2</span></span><span class="mk-btn mk-hi">加入网络<span class="gd-n">3</span></span></div>
                                <div class="mk-row" style="background: var(--mwarns); border-radius: 6px; padding: 6px 8px"><span style="flex: 1; min-width: 0; color: var(--mwarn)">已加入，等管理员授权。我的ZeroTier ID为：a07d2b9c41，请麻烦授权。</span><span class="mk-btn sm mk-hi">复制<span class="gd-n">4</span></span></div>
                                <div class="mk-row"><span class="mk-btn ghost sm">自动查找</span><span class="mk-hint">储存端 IP</span><span class="mk-in" style="flex: 0 1 110px">10.147.20.5</span><span class="mk-btn ghost sm">连接</span></div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：用户端「设置 → 连接」</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step7">
            <div class="gd-text">
                <h2><span class="step">7</span>管理员批准设备、设权限</h2>
                <p>用户端连上储存端后先显示「等待批准」，管理员同意后才能看到共享。两个地方都能批：</p>
                <ol class="gd-list">
                    <li><b>在专机上</b>：储存端左侧<b>「权限」</b><span class="gd-n">1</span>，找到「等待批准」的设备<span class="gd-n">2</span>，点<b>「批准并设置权限」</b><span class="gd-n">3</span>。</li>
                    <li>按共享勾选<b>可下载 / 可上传 / 可删除</b><span class="gd-n">4</span>，确定即批准。</li>
                    <li><b>人不在专机旁</b>：登录本站，左侧<b>「储存端 → 授权与成员」</b>里一样能批准、改权限，一般 1 分钟内生效。</li>
                </ol>
                <div class="gd-tip">每台设备对每个共享单独设权限。扫描共享的「删除」默认不勾，勾上后只能删文件和空文件夹。点「从面板拉人名」能把设备显示成成员姓名。</div>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 储存端</span><span style="color: var(--mtext)">admin</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-brand"><span class="mk-logo" style="background: #5B32B4"><?php echo $pcIco; ?></span><div>储存端<small>XT项目管理</small></div></div>
                                <div class="mk-nav"><?php echo $storagedNav(['perms' => 1]); ?></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-card">
                                    <div class="mk-row" style="justify-content: space-between"><h4>权限</h4><span><span class="mk-btn ghost sm">刷新</span> <span class="mk-btn ghost sm">从面板拉人名</span></span></div>
                                    <div style="overflow-x: auto">
                                    <table class="mk-tbl">
                                        <thead><tr><th>设备</th><th>状态</th><th>各共享权限</th><th>操作</th></tr></thead>
                                        <tbody>
                                            <tr><td>李四 · 公司电脑</td><td><span class="mk-pill ok" style="margin: 0">已批准</span></td><td class="mk-hint">在建项目：下载 上传 删除</td><td><span class="mk-btn ghost sm">设权限</span></td></tr>
                                            <tr class="warn"><td><span class="mk-hi mk-inline" style="padding: 1px 3px">张三电脑<span class="gd-n">2</span></span></td><td><span class="mk-pill warn" style="margin: 0">等待批准</span></td><td>—</td><td><span class="mk-btn sm mk-hi">批准并设置权限<span class="gd-n">3</span></span></td></tr>
                                        </tbody>
                                    </table>
                                    </div>
                                </div>
                                <div class="mk-card">
                                    <h4>批准设备 · 张三</h4>
                                    <table class="mk-tbl mk-hi">
                                        <thead><tr><th>共享</th><th>可下载</th><th>可上传</th><th>可删除</th></tr></thead>
                                        <tbody><tr><td>2026 在建项目</td><td><span class="mk-box on"></span></td><td><span class="mk-box on"></span></td><td><span class="mk-box"></span></td></tr><tr><td>老资料盘</td><td><span class="mk-box on"></span></td><td><span class="mk-box"></span></td><td><span class="mk-box"></span></td></tr></tbody>
                                    </table>
                                    <span class="gd-n" style="align-self: flex-end">4</span>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：储存端「权限」页批准新设备</div>
                </div>
            </div>
        </div>

        <div class="gd-step" id="step8">
            <div class="gd-text">
                <h2><span class="step">8</span>日常传文件</h2>
                <ul class="gd-list">
                    <li><b>新建项目</b>：左边选共享<span class="gd-n">1</span>，点「新建」<span class="gd-n">2</span>，填项目名称、勾要的分类。</li>
                    <li><b>上传</b>：进分类后点「上传 ▾」<span class="gd-n">3</span>，选上传文件或上传文件夹（保留目录结构），也可以直接拖进窗口。</li>
                    <li><b>下载</b>：勾选后点「下载所选」，多个文件可以「打包下载」。</li>
                    <li><b>同名覆盖</b>会让你选替换或重命名，替换的旧文件自动进历史版本，能还原。</li>
                    <li><b>删错了</b>：左边「回收站」里还原，保留约 30 天。</li>
                    <li><b>我的网盘</b>：只有自己看得见的个人空间。「设置 → 此电脑」能把共享挂到「此电脑 → 网络位置」。</li>
                </ul>
            </div>
            <div class="gd-figs">
                <div>
                    <div class="mk">
                        <div class="mk-bar"><span class="t">XT项目管理 · 用户端　<span style="color: var(--mok)">● 公司项目库</span></span><span style="color: var(--mtext)">张三</span><span class="wc">— ▢ ✕</span></div>
                        <div class="mk-app">
                            <aside class="mk-side">
                                <div class="mk-nav">
                                    <span class="mk-hint">共享</span>
                                    <span class="on mk-hi">2026 在建项目<span class="gd-n">1</span></span>
                                    <span>老资料盘</span>
                                </div>
                                <div class="mk-foot"><span class="mk-link">我的网盘</span><span class="mk-link">我的任务</span><span class="mk-link">回收站</span></div>
                            </aside>
                            <div class="mk-main">
                                <div class="mk-row"><b style="flex: 1">滨江花园 / 图纸</b><span class="mk-btn sm mk-hi">新建<span class="gd-n">2</span></span></div>
                                <div class="mk-row"><span class="mk-btn sm mk-hi">上传 ▾<span class="gd-n">3</span></span><span class="mk-btn ghost sm">下载所选</span><span class="mk-btn ghost sm">打包下载</span><span class="mk-btn ghost sm hide-sm">移动所选</span></div>
                                <div class="mk-card" style="padding: 6px 8px">
                                    <table class="mk-tbl">
                                        <thead><tr><th></th><th>名称</th><th class="hide-sm">修改时间</th><th>大小</th></tr></thead>
                                        <tbody>
                                            <tr><td><span class="mk-box on"></span></td><td>总平面图.dwg</td><td class="hide-sm">2026-10-20</td><td>8.2 MB</td></tr>
                                            <tr><td><span class="mk-box"></span></td><td>1#楼结构图.pdf</td><td class="hide-sm">2026-10-18</td><td>23 MB</td></tr>
                                            <tr><td><span class="mk-box"></span></td><td>施工照片</td><td class="hide-sm">2026-10-16</td><td>—</td></tr>
                                        </tbody>
                                    </table>
                                </div>
                            </div>
                        </div>
                    </div>
                    <div class="gd-cap">示意图：用户端文件页</div>
                </div>
            </div>
        </div>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side"><h2 class="h2">遇到问题</h2><a class="back-link" href="/projects-faq">查看全部常见问题 →</a></div>
        <div class="faq-list">
            <details class="faq" open><summary>用户端一直「未连接」</summary><p>先看 ZeroTier 是否已被管理员授权（网站「我的网络」里这台电脑是不是「在线」）。再确认专机开着、储存端服务在运行。都正常就在「连接设置」里填储存端 IP 点「连接」。</p></details>
            <details class="faq"><summary>连上了，但看不到任何共享</summary><p>设备还在「等待批准」，或者批准时没勾任何共享的权限。请管理员在储存端「权限」或网站「授权与成员」里批准并勾选权限。</p></details>
            <details class="faq"><summary>能看到文件，但不能上传或删除</summary><p>权限是按共享分开设的。请管理员给你这个共享勾上「可上传」或「可删除」。</p></details>
            <details class="faq"><summary>换专机怎么办</summary><p>在网站「储存端 → 授权与成员」里「解绑换机」，新机器装好储存端、登录、激活即可，使用权不用重新买。</p></details>
            <details class="faq"><summary>储存端授权过期了</summary><p>过期或停用后专机会停止服务。到平台商城同一个商品续费，软件自动对码恢复。</p></details>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt" style="padding-top: 56px; padding-bottom: 56px">
    <div class="wrap" style="gap: 16px; align-items: center; text-align: center">
        <h2 class="h2">准备好了就开始</h2>
        <p class="lead">管理员先买储存端使用权，成员下载免费的用户端。</p>
        <div class="actions" style="justify-content: center">
            <a class="btn btn-p" href="<?php echo $homeLoggedIn ? '/user/platform-mall' : '/register'; ?>"><?php echo $homeLoggedIn ? '购买储存端使用权' : '免费注册'; ?></a>
            <a class="btn btn-o" href="/download#storaged">下载储存端 / 用户端</a>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
