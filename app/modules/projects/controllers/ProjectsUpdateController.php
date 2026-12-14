<?php
// 项目管理双端自动更新清单：扫 downloads/ 按文件名解析版本，
// 储存端、用户端与远程打印统一只提供安装版（setup）。
// 发布新版 = 把带版本号的 exe 传进 downloads/，不需要改任何配置。
//
// 与协助端 /api/assist/latest 分开是有意的：两个产品版本号各走各的，
// 混在一个清单里迟早互相顶掉。
require_once APP_DIR . '/modules/site/helpers/GatedPackages.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
require_once APP_DIR . '/modules/site/helpers/DownloadManifest.php';
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';

use App\Helpers\AssistToken;
use App\Helpers\DownloadManifest;
use App\Helpers\HomeDownloads;

/**
 * 项目管理双端更新清单。
 *
 * 按产品（storage / client / printer）返回安装包地址与 sha256。
 * 模块：公开更新接口。不包含令牌等敏感信息。
 */
class ProjectsUpdateController {
    const BASE_URL = 'https://zero.kj1001.top';

    // 两端开着时每分钟各查一次，同一公网 IP 下多台电脑会计在一起。
    // 默认 120 次/小时会被占满，随后点「立即更新」再查一次就会被拒绝。
    const LATEST_RATE_LIMIT = 7200;

    // 产品名 => 文件名前缀（不含 Setup，由扫描时区分形态）
    const PRODUCTS = array(
        'storage' => 'XT项目管理-储存端-',
        'client'  => 'XT项目管理-用户端-',
        'printer' => 'XT远程打印-',
    );

    // 测试版通道（?channel=beta）：文件名多「测试版-」前缀，版本号带 CS（CS1.0.12）。
    // 装着测试版的机器只查这个通道，正式版用户永远拿不到测试版。
    const BETA_PREFIX = '测试版-';

    /**
     * GET /api/projects/latest
     *
     * 返回嵌套清单；某形态无文件则该键不出现。两端都没有包时 404。
     */
    public function latest() {
        if (!AssistToken::assertRateLimit('projects-update-latest', self::LATEST_RATE_LIMIT)) {
            $this->json(429, array('success' => false, 'message' => '请求过于频繁，请稍后再试'));
        }

        $dir = ROOT_DIR . '/downloads';
        $beta = isset($_GET['channel']) && $_GET['channel'] === 'beta';
        $payload = array('success' => true, 'generated_at' => date('c'), 'channel' => $beta ? 'beta' : 'stable');
        $found = false;

        foreach (self::PRODUCTS as $product => $prefix) {
            if ($beta) {
                $prefix = self::BETA_PREFIX . $prefix;
            }
            $setup = HomeDownloads::latest($dir, $prefix, true);
            $editions = array();
            if ($setup !== null) {
                $editions['setup'] = $this->packInfo($setup);
            }
            if ($editions) {
                $found = true;
                $payload[$product] = $editions;
            }
        }

        if (!$found) {
            $this->json(404, array('success' => false, 'message' => '暂无可用版本'));
        }
        $zt = DownloadManifest::latestZeroTier($dir);
        if ($zt !== null) {
            $payload['zerotier'] = $zt;
        }
        $zt7 = DownloadManifest::latestZeroTierWin7($dir);
        if ($zt7 !== null) {
            $payload['zerotier7'] = $zt7;
        }
        $this->json(200, $payload);
    }

    /**
     * 把扫到的文件收成清单项（地址、sha256、体积、日期）。
     *
     * @param array $info version + file
     * @return array
     */
    private function packInfo($info) {
        $f = $info['file'];
        return array(
            'version'      => $info['version'],
            // 新版储存端带 auth=1：受限安装包给 /api/pkg/ 地址（下载时带本机授权）
            'url'          => \App\Helpers\GatedPackages::url(self::BASE_URL, $f, isset($_GET['auth']) && $_GET['auth'] === '1'),
            'sha256'       => DownloadManifest::sha256Cached($f),
            'size'         => filesize($f),
            'published_at' => date('Y-m-d', filemtime($f)),
        );
    }

    /**
     * @param int   $status
     * @param array $payload
     */
    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
