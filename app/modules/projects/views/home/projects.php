<?php
$homePage = 'projects';
$homeTitle = 'XT项目管理 · 储存端、用户端与个人网盘';
$homeDescription = '资料集中在储存端专机，每个人对每个共享单独设下载、上传、删除。覆盖留历史版本，删除能还原，上传先隔离扫描再入库。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include_once APP_DIR . '/modules/mesh/views/home/partials/mesh.php';
include APP_DIR . '/modules/projects/views/home/partials/projects_subnav.php';
?>

<section class="sec sec-white sec-bb" style="padding-top: 64px">
    <div class="wrap wrap-row hero hero-sub">
        <div class="hero-text" style="gap: 20px">
            <span class="eyebrow">XT项目管理 · Windows · 储存端 + 用户端</span>
            <h1>文件放在一台专机上，<br>成员用用户端来取</h1>
            <p class="lead">资料集中在储存端，每个人对每个共享单独设下载、上传、删除。覆盖留历史版本，删除能还原，上传先隔离扫描再入库。</p>
            <div class="actions">
                <a class="btn btn-p" href="/download#storaged">下载软件</a>
                <a class="btn btn-o" href="/#pricing">查看储存端价格</a>
            </div>
            <span class="note">用户端免费、不限人数；储存端需登录并购买使用权后下载。仅 Windows。</span>
        </div>
        <?php echo $productMesh('projects'); ?>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">按你的身份看</span>
            <h2 class="h2">两个程序，各装各的电脑</h2>
        </div>
        <div class="grid2">
            <article class="card" style="gap: 16px">
                <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap"><span class="tag tag-violet">管理员</span><h3>储存端 · 装在存文件的专机</h3></div>
                <p>登录本站并激活本机后，按向导选项目库目录、加入 ZeroTier、建共享、批设备。人不在专机旁，也能在网页「储存端用户授权」里批准和改权限，Windows 服务在跑即可。</p>
                <?php echo $homeShot('projects-storaged.png', '储存端侧栏：概览、本机、网络、共享、权限、网盘、记录', 'shot-inline'); ?>
                <ul>
                    <li>使用权自动对码，换电脑可解绑重新激活</li>
                    <li>权限表按列全选，共享可上移 / 下移排序</li>
                    <li>网盘可开关、配额可改，上传上限可设</li>
                </ul>
            </article>
            <article class="card" style="gap: 16px">
                <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap"><span class="tag">团队成员</span><h3>用户端 · 装在干活的电脑</h3></div>
                <p>登录本站账号后自动绑定本机 ZeroTier，自动发现储存端；有多台时在顶栏按名字切换，同一路由器下自动走局域网直连。</p>
                <?php echo $homeShot('projects-client.png', '用户端顶栏的储存端切换和传输队列', 'shot-inline'); ?>
                <ul>
                    <li>上传文件夹保留目录结构，最多五个文件同时传</li>
                    <li>共享可挂到「此电脑 → 网络位置」</li>
                    <li>个人网盘按账号隔离</li>
                </ul>
            </article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">两种共享，外加个人网盘</span>
            <h2 class="h2">按资料的来源选共享方式</h2>
        </div>
        <div class="grid3">
            <article class="card"><h3>项目共享</h3><p>目录建在项目库根下，按「项目 / 分类 / 子文件夹 / 文件」管理。删除进回收站（保留约 30 天），覆盖留历史版本。</p></article>
            <article class="card"><h3>扫描共享</h3><p>只登记本机已有目录，不搬、不复制原资料，按文件夹树浏览。适合已有的老资料盘。删除默认关闭。</p></article>
            <article class="card"><h3>个人网盘</h3><p>按本站账号隔离，只自己看得见。可上传文件或文件夹、新建文件夹，默认 10 GB，管理员可改配额。</p></article>
        </div>
    </div>
</section>

<section class="sec">
    <div class="wrap">
        <div class="head" style="gap: 10px">
            <span class="eyebrow">放心交给它</span>
            <h2 class="h2">安全和日常细节</h2>
        </div>
        <div class="grid3">
            <article class="card"><h3>权限矩阵</h3><p>每台设备对每个共享单独开下载、上传、删除。新设备连上先待批准，可在专机批，也可在网站批。</p></article>
            <article class="card"><h3>回收站与版本</h3><p>删除可还原；覆盖产生的历史版本单独存放，不占项目目录。历史版本只给管理员和副管理员看。</p></article>
            <article class="card"><h3>防勒索与内网</h3><p>系统目录可加固；上传先隔离扫描再入库；服务只在私有网和本地子网里通信，不对外网开放。</p></article>
            <article class="card"><h3>大文件</h3><p>分块上传，边合并边清理，传之前先检查专机磁盘空间。</p></article>
            <article class="card"><h3>自动更新</h3><p>储存端和用户端统一提供安装版，从本站更新并校验下载文件；储存端在凌晨空闲时升级，可关闭。</p></article>
            <article class="card"><h3>打开网站免密码</h3><p>用户端「打开网站」领取一次性登录票，浏览器不必再输密码。</p></article>
        </div>
    </div>
</section>

<section class="sec sec-white sec-bt sec-bb">
    <div class="wrap">
        <h2 class="h2">上手顺序</h2>
        <ol class="grid4" style="grid-template-columns: repeat(auto-fit, minmax(240px, 1fr))">
            <li class="card"><span class="step">1</span><h3>专机装储存端</h3><p>登录并激活本机，按向导加入 ZeroTier、选项目库目录。建议用安装版。</p></li>
            <li class="card"><span class="step">2</span><h3>建共享、批设备</h3><p>在专机建共享。成员连上后，在专机「权限」或网页授权表里批准。</p></li>
            <li class="card"><span class="step">3</span><h3>成员装用户端</h3><p>注册或登录本站，自动绑定本机节点并找到储存端。</p></li>
            <li class="card"><span class="step">4</span><h3>传文件</h3><p>进分类上传文件或文件夹；需要时把共享挂到「此电脑」。</p></li>
        </ol>
        <a class="back-link" href="/projects-guide">每一步怎么点，看图文使用说明 →</a>
        <a class="back-link" href="/projects-guide#course">给员工做培训，看 49 页培训课件 →</a>
    </div>
</section>

<section class="sec" id="faq">
    <div class="wrap wrap-row">
        <div class="faq-side">
            <h2 class="h2">常见问题</h2>
            <a href="/projects-faq" style="font-size: 15px">查看全部问题 →</a>
        </div>
        <div class="faq-list">
            <details class="faq" open><summary>储存端和用户端要在同一个网络吗？</summary><p>要在同一张 ZeroTier 网里，或者在同一个路由器下（会自动走局域网直连，更快）。</p></details>
            <details class="faq"><summary>储存端能装在普通办公电脑上吗？</summary><p>可以，但建议用一台常开的电脑。关机时成员就取不到文件。</p></details>
            <details class="faq"><summary>换了专机怎么办？</summary><p>在用户中心解绑旧机器，新机器装好储存端后重新激活即可，使用权不用重新买。</p></details>
            <details class="faq"><summary>以前下载的绿色版怎么办？</summary><p>储存端和用户端已统一使用安装版。请从下载中心下载安装包升级，储存端继续使用原来的项目库目录。</p></details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
