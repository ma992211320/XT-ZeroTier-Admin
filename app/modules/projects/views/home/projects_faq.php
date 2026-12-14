<?php
$homePage = 'projects-faq';
$homeTitle = '常见问题 · XT项目管理';
$homeDescription = 'XT项目管理储存端与用户端的常见问题。';
include APP_DIR . '/modules/site/views/home/layout_start.php';
include APP_DIR . '/modules/projects/views/home/partials/projects_subnav.php';
?>

<section class="sec sec-white sec-bb gridbg" style="padding-bottom: 48px">
    <div class="wrap" style="gap: 12px">
        <h1 style="font-size: 44px; line-height: 1.2; font-weight: 900; letter-spacing: -.5px">常见问题</h1>
        <p class="lead">XT项目管理储存端、用户端和个人网盘。修锁相关见 <a href="/repair#faq">远程协助诊断</a>。</p>
    </div>
</section>

<section class="sec" style="padding-top: 24px">
    <div class="wrap">
        <div class="faq-list" style="max-width: 860px">
        <details class="faq" open>
            <summary>更新会不会把项目库清掉？</summary>
            <p>不会。更新只换程序。审计日志、回收站、网盘和项目文件都在你选的项目库目录里，不随 exe 走。</p>
        </details>
        <details class="faq">
            <summary>上传文件夹会不会摊平到分类根？</summary>
            <p>不会。会在当前这一层先建所选目录的同名夹，文件按相对路径放进去。例如当前在「项目资料」，选本地「结算资料」文件夹，得到「项目资料 / 结算资料 / …」。点「上传文件」选零散文件，仍落在当前层。</p>
        </details>
        <details class="faq">
            <summary>旧用户端还能用吗？</summary>
            <p>能连、能传分类根下的旧文件。但看不到项目分类里的子文件夹，也进不了网盘的分层目录。请用下载中心的最新用户端，并让储存端升到同一版。</p>
        </details>
        <details class="faq">
            <summary>为什么回收站里看到的是人名？</summary>
            <p>用户端登录后会绑定 ZeroTier 并上报姓名。新删除的来源优先用账号姓名。更早写入的条目仍保留当时的名字。</p>
        </details>
        <details class="faq">
            <summary>个人网盘和项目共享有什么区别？</summary>
            <p>项目共享按团队项目管，有分类、子文件夹、权限和项目回收站，可以挂到「此电脑」。个人网盘按本站账号隔离，只在用户端「我的网盘」里按层浏览，不进项目列，也不挂到「此电脑」。默认配额 10 GB，只计当前文件，储存端可改。储存端可关闭个人网盘；关闭后用户端没有入口，已有文件不删。</p>
        </details>
        <details class="faq">
            <summary>网盘同步会不会把本机或远端文件误删？</summary>
            <p>换目录、清除同步目录或换账号后按首次同步，只传或下载，不按旧记录删。本机读不到不当删除。一次删很多会暂停，要在设置里点「确认执行删除」。本机删除进同步目录下的 <code>.xt-trash</code>（约 30 天），远端删除进网盘回收站。两边都改过的文件不会自动选边。</p>
        </details>
        <details class="faq">
            <summary>扫描共享能不能当网盘随便删？</summary>
            <p>不要。扫描共享对着的是本机原目录，没有版本库。删除默认关闭；打开后也只允许删文件和空文件夹，并且不进回收站。个人文件请用个人网盘，不要塞进扫描共享。</p>
        </details>
        <details class="faq">
            <summary>和修复工具是不是同一套安装包？</summary>
            <p>不是。修锁请到 <a href="/repair">远程协助诊断专页</a>。项目管理只有储存端和用户端；个人网盘在用户端里，没有单独安装包。</p>
        </details>
        <details class="faq">
            <summary>文件夹旁边的数字为什么和里面看到的条数不一样？</summary>
            <p>那个数字是可见<strong>文件</strong>个数，含子文件夹里的文件，不算文件夹本身。空夹显示「空」。请用下载中心的最新储存端，否则可能只计当前这一层。</p>
        </details>
        <details class="faq">
            <summary>同名文件再传为什么失败，提示已达上限？</summary>
            <p>项目夹里除最新原名外，最多再留九份带编号的旁路（与版本库份数无关）。满了须管理员在储存端「上传上限」打开所在目录，删掉部分旁路后再传。</p>
        </details>
        <details class="faq">
            <summary>更新完成后窗口为什么没回来？</summary>
            <p>请用下载中心的最新安装包。升到该版之后，再点「立即更新」会自动打开设置界面。若当前窗口已经关掉，可双击桌面快捷方式。</p>
        </details>
        <details class="faq">
            <summary>网站批了为什么还没进去？</summary>
            <p>专机服务没开、还不是下载中心上的最新储存端，或还没有共享。网页不能代替专机建共享。服务恢复后会拉取排队指令，用户端大约 5 秒内进入。</p>
        </details>
        <details class="faq">
            <summary>专机和网站同时改会怎样？</summary>
            <p>以专机落盘为准，同步后网页名单跟着变。</p>
        </details>
        </div>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
