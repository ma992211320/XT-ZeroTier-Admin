<?php
$homePage = 'projects-changelog';
$homeTitle = '版本更新说明 · XT项目管理';
$homeDescription = 'XT项目管理储存端与用户端的版本更新说明。新版本写在最上面。';
$changelogNotes = require APP_DIR . '/modules/projects/views/home/partials/projects_changelog_data.php';
$changelogLatest = isset($changelogNotes[0]) ? $changelogNotes[0] : null;
$changelogHistory = array_slice($changelogNotes, 1);
include APP_DIR . '/modules/site/views/home/layout_start.php';
include APP_DIR . '/modules/projects/views/home/partials/projects_subnav.php';
?>

<section class="sec sec-white sec-bb gridbg" style="padding-bottom: 48px">
    <div class="wrap" style="gap: 12px">
        <h1 style="font-size: 44px; line-height: 1.2; font-weight: 900; letter-spacing: -.5px">更新说明</h1>
        <p class="lead">XT项目管理储存端与用户端的版本变化，新版本在最上面。最新安装包在 <a href="/download">下载中心</a>。</p>
    </div>
</section>

<section class="sec" style="padding-top: 40px">
    <div class="wrap" style="gap: 24px">
        <?php if ($changelogLatest): ?>
        <article class="card log-entry" style="gap: 14px">
            <div class="log-title"><span class="tag">最新</span><b><?php echo htmlspecialchars($changelogLatest['title']); ?></b><span>发布于 <?php echo htmlspecialchars($changelogLatest['date']); ?></span></div>
            <ul>
                <?php foreach ($changelogLatest['items'] as $item): ?>
                <li><?php echo htmlspecialchars($item); ?></li>
                <?php endforeach; ?>
            </ul>
        </article>
        <?php endif; ?>

        <?php if ($changelogHistory): ?>
        <h2 style="font-size: 18px">历史版本</h2>
        <div class="card" style="gap: 24px">
            <?php foreach ($changelogHistory as $note): ?>
            <article class="log-entry">
                <div class="log-title"><b><?php echo htmlspecialchars($note['title']); ?></b><span><?php echo htmlspecialchars($note['date']); ?></span></div>
                <ul>
                    <?php foreach ($note['items'] as $item): ?>
                    <li><?php echo htmlspecialchars($item); ?></li>
                    <?php endforeach; ?>
                </ul>
            </article>
            <?php endforeach; ?>
        </div>
        <?php endif; ?>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
