<?php
// 协助端自动更新清单：扫 downloads/ 目录按文件名解析版本，返回最新版下载地址与校验值。
// 公开接口（清单本身不含敏感信息），发布新版 = 把带版本号的 exe 传进 downloads/。
require_once APP_DIR . '/modules/site/helpers/GatedPackages.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
require_once APP_DIR . '/modules/site/helpers/DownloadManifest.php';

use App\Helpers\AssistToken;
use App\Helpers\DownloadManifest;

class AssistUpdateController {
    // 发布文件的公网基址；客户端下载与 sha256 校验都以清单为准
    const BASE_URL = 'https://zero.kj1001.top';

    // 只认协助端自己的包。downloads/ 里还有别的产品（项目管理双端），
    // 不限定前缀的话，那些包的版本号一旦超过协助端，协助端就会把别人的
    // 安装包当成自己的新版下载下来。
    // 3.2.8 起正式版改名 XT远程修复助手；旧版 2.6.x 客户端也查这个清单，会原地升级过来。
    const NAME_PREFIX = 'XT远程修复助手-';

    public function latest() {
        if (!AssistToken::assertRateLimit('update-latest')) {
            $this->json(429, ['success' => false, 'message' => '请求过于频繁，请稍后再试']);
        }

        $dir = ROOT_DIR . '/downloads';
        $setup = null;    // 安装版 ...-Setup-x.y.z.exe
        $beta = ($_GET['channel'] ?? '') === 'beta';
        $prefix = $beta ? '测试版-XT远程修复助手-' : self::NAME_PREFIX;
        // XT网络锁助手共用这份清单，只是换成它自己的安装包前缀
        if (($_GET['app'] ?? '') === 'lockhelper') {
            $prefix = 'XT网络锁助手-';
        } elseif (($_GET['app'] ?? '') === 'meshhelper') {
            $prefix = $beta ? '测试版-XT组网助手-' : 'XT组网助手-';
        } elseif (($_GET['app'] ?? '') === 'xtbox') {
            // 旧正式版和旧测试版发送相同的请求。无通道时默认正式版，避免给正式版推送测试安装包。
            $prefix = $beta ? '测试版-XT盒子-' : 'XT盒子-';
        }
        foreach ((array) glob($dir . '/' . $prefix . '*.exe') as $f) {
            $name = basename($f);
            if (preg_match('/-Setup-((?:CS)?\d+\.\d+\.\d+)\.exe$/u', $name, $m)) {
                if ($setup === null || version_compare(ltrim($m[1], 'CS'), ltrim($setup['version'], 'CS'), '>')) {
                    $setup = ['version' => $m[1], 'file' => $f];
                }
            }
        }

        if ($setup === null) {
            $this->json(404, ['success' => false, 'message' => '暂无可用版本']);
        }

        $payload = ['success' => true, 'generated_at' => date('c')];
        if (($_GET['app'] ?? '') === 'xtbox') {
            $payload['channel'] = strpos($prefix, '测试版-') === 0 ? 'beta' : 'stable';
        }
        $versions = [];
        foreach (['setup' => $setup] as $kind => $info) {
            if ($info === null) {
                continue;
            }
            $f = $info['file'];
            $payload[$kind] = [
                'version' => $info['version'],
                // 新版软件带 auth=1：受限安装包给 /api/pkg/ 地址（下载时带登录令牌）
                'url' => \App\Helpers\GatedPackages::url(self::BASE_URL, $f, ($_GET['auth'] ?? '') === '1'),
                'sha256' => DownloadManifest::sha256Cached($f),
                'size' => filesize($f),
                'published_at' => date('Y-m-d', filemtime($f)),
            ];
            $versions[] = $info['version'];
        }
        usort($versions, static function($a,$b){return version_compare(ltrim($a,'CS'),ltrim($b,'CS'));});
        $payload['version'] = end($versions);

        $zt = DownloadManifest::latestZeroTier($dir);
        if ($zt !== null) {
            $payload['zerotier'] = $zt;
        }
        $box = $this->latestBox($dir);
        if ($box !== null) {
            $payload['box'] = $box;
        }
        $lockTool = $this->lockConfigTool($dir);
        if ($lockTool !== null) {
            $payload['lockConfigTool'] = $lockTool;
        }
        $this->json(200, $payload);
    }

    /**
     * 业务软件独立锁配置程序：downloads/新加密锁客户端配置程序.exe（不改名、无版本号）。
     * 协助端按需下载后原名复制到各软件目录再启动；前缀避开协助端自己的包名。
     */
    private function lockConfigTool($dir) {
        $name = '新加密锁客户端配置程序.exe';
        $f = $dir . '/' . $name;
        if (!is_file($f)) {
            return null;
        }
        return [
            'version' => '1.0.0',
            'url' => self::BASE_URL . '/downloads/' . rawurlencode($name),
            'sha256' => DownloadManifest::sha256Cached($f),
            'size' => filesize($f),
            'published_at' => date('Y-m-d', filemtime($f)),
        ];
    }

    /**
     * 协助端一键安装用的品茗盒子安装包：downloads/PinmingBox-x.y.z[.w].exe 里取最高版本。
     */
    private function latestBox($dir) {
        return DownloadManifest::latestByPattern($dir, 'PinmingBox-*.exe', '/^PinmingBox-(\d+(?:\.\d+){2,3})\.exe$/');
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
