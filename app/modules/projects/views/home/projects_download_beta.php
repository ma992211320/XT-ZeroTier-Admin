<?php
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';

use App\Helpers\HomeDownloads;

$homePage = 'download';
$homeTitle = '测试版下载 · XT项目管理';
$homeDescription = 'XT项目管理测试版下载。新功能抢先试用，不会自动更新。';
$dl = HomeDownloads::packages();
include APP_DIR . '/modules/site/views/home/layout_start.php';

$canDownloadStoraged = !empty($canDownloadStoraged);
$storagedLock = [
    'locked' => true,
    'href' => $homeLoggedIn ? '/user/platform-mall' : '/login',
    'lock_label' => $homeLoggedIn ? '购买使用权后下载' : '登录后下载',
];
$hasStorage = $dl['storageBetaSetup'];
$hasClient = $dl['clientBetaSetup'];
$betaDesc = '新功能抢先体验，尚未全面验证，不会自动推送';
?>

<section class="sec gridbg" style="padding-top: 64px">
    <div class="wrap" style="gap: 28px">
        <div style="display: flex; flex-direction: column; gap: 12px">
            <a class="back-link" href="/download">← 返回下载中心</a>
            <h1 style="font-size: 44px; line-height: 1.2; font-weight: 900; letter-spacing: -.5px">XT项目管理测试版</h1>
            <p class="lead">尚未全面验证，不会推送到已安装的正式版。请不要用在正在进行的项目上。</p>
        </div>

        <?php if ($hasStorage): ?>
        <div class="dl-group">
            <h2>储存端</h2>
            <div class="card dl-card">
                <?php
                if ($dl['storageBetaSetup']) {
                    HomeDownloads::renderRow('储存端测试版安装包', $betaDesc, $dl['storageBetaSetup'], '下载测试版', $canDownloadStoraged ? ['href' => '/download-storaged-beta-setup'] : $storagedLock);
                }
                ?>
            </div>
        </div>
        <?php endif; ?>

        <?php if ($hasClient): ?>
        <div class="dl-group">
            <h2>用户端</h2>
            <div class="card dl-card">
                <?php
                if ($dl['clientBetaSetup']) {
                    HomeDownloads::renderRow('用户端测试版安装包', $betaDesc, $dl['clientBetaSetup'], '下载测试版');
                }
                ?>
            </div>
        </div>
        <?php endif; ?>

        <?php if (!$hasStorage && !$hasClient): ?>
        <div class="card"><p>当前没有测试版。</p></div>
        <?php endif; ?>
    </div>
</section>

<?php include APP_DIR . '/modules/site/views/home/layout_end.php'; ?>
