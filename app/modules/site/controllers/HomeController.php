<?php
// 官网公开页：首页、网页控制台、修复工具、项目管理、远程打印。

require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/mall/helpers/ProductTiers.php';

use App\Helpers\HomeDownloads;
use App\Helpers\StoragedLicense;
use App\Helpers\ProductTiers;

/**
 * 未登录可访问的站点介绍与下载页。
 */
class HomeController {

    /**
     * 首页总览。
     */
    public function index() {
        $pricing = $this->officialPricing();
        include APP_DIR . '/modules/site/views/home/index.php';
    }

    /**
     * XT远程修复助手专页。
     */
    public function repair() {
        $canDownloadAssist = $this->userMayDownloadAssist();
        include APP_DIR . '/modules/assist/views/home/repair.php';
    }

    /**
     * XT项目管理产品介绍。
     */
    public function projects() {
        include APP_DIR . '/modules/projects/views/home/projects.php';
    }

    /**
     * 网页控制台介绍：开通网络、授权成员、续费。
     */
    public function console() {
        $pricing = $this->officialPricing();
        include APP_DIR . '/modules/network/views/home/console.php';
    }

    /**
     * XT远程打印产品介绍。
     */
    public function printer() {
        $pkgGate = $this->packageGate();
        include APP_DIR . '/modules/print/views/home/printer.php';
    }

    /** 受下载门槛管的安装包：HomeDownloads::packages() 的键 => XT盒子 软件标识（门槛按 box_apps.access 判断） */
    const GATED_PACKAGES = [
        'lockHelper' => 'lockhelper', 'meshHelper' => 'meshhelper',
        'storageSetup' => 'storaged', 'storageBetaSetup' => 'storaged',
        'printerPaidSetup' => 'printer-paid', 'printerPaidBetaSetup' => 'printer-paid',
    ];

    /**
     * 下载页每个受限安装包的链接参数：有权限走 /download-pkg（服务端校验后发文件，页面上不露文件地址）；
     * 没权限锁住，点了去登录或会员页（弹窗里选开通会员 / 单独购买）。
     *
     * @return array<string,array> 包键 => renderTile/renderRow 的 options
     */
    private function packageGate() {
        $out = [];
        $user = $_SESSION['user'] ?? null;
        $user = is_array($user) && !empty($user['id']) ? $user : null;
        try {
            require_once DB_DIR . '/Connection.php';
            require_once APP_DIR . '/modules/box/services/BoxAppService.php';
            $box = new \App\Services\BoxAppService(Connection::getInstance());
            $apps = [];
            foreach (self::GATED_PACKAGES as $pkgKey => $appKey) {
                if (!array_key_exists($appKey, $apps)) {
                    $app = $box->find($appKey);
                    $apps[$appKey] = $app ? [$app, $box->blockReason($app, $user)] : null;
                }
                $out[$pkgKey] = ['href' => '/download-pkg?p=' . $pkgKey];
                if (!$apps[$appKey]) {
                    continue;
                }
                list($app, $block) = $apps[$appKey];
                if ($block === 'login') {
                    $out[$pkgKey] = ['locked' => true, 'href' => '/login', 'lock_label' => '登录后下载'];
                } elseif ($block !== '') {
                    $need = $app['access'] === 'ultra' ? 'Ultra' : ($app['access'] === 'pro' ? 'Pro' : '');
                    $out[$pkgKey] = ['locked' => true, 'href' => \App\Services\BoxAppService::buyPathFor($app),
                        'lock_label' => $need !== '' ? $need . ' 会员或单独购买后下载' : '购买后下载'];
                }
            }
        } catch (\Throwable $e) {
            // 查不到门槛时一律走 /download-pkg，由它再校验
            foreach (self::GATED_PACKAGES as $pkgKey => $appKey) {
                $out[$pkgKey] = ['href' => '/download-pkg?p=' . $pkgKey];
            }
        }
        return $out;
    }

    /** GET /download-pkg?p=包键：按 XT盒子 的下载门槛校验后发文件。 */
    public function downloadPkg() {
        $key = (string) ($_GET['p'] ?? '');
        if (in_array($key, ['storagePortable', 'storageBetaPortable', 'clientPortable', 'clientBetaPortable',
            'assistPortable', 'printerPortable', 'printerBetaPortable', 'printerPaidZip', 'printerPaidClientZip',
            'printerPaidBeta', 'printerPaidClientBeta'], true)) {
            $this->retiredPortable();
        }
        if (!isset(self::GATED_PACKAGES[$key])) {
            http_response_code(404);
            exit('没有这个安装包');
        }
        $user = $_SESSION['user'] ?? null;
        $user = is_array($user) && !empty($user['id']) ? $user : null;
        require_once DB_DIR . '/Connection.php';
        require_once APP_DIR . '/modules/box/services/BoxAppService.php';
        $box = new \App\Services\BoxAppService(Connection::getInstance());
        $app = $box->find(self::GATED_PACKAGES[$key]);
        $block = $app ? $box->blockReason($app, $user) : 'denied';
        if ($block === 'login') {
            $_SESSION['error'] = '请先登录后再下载';
            header('Location: /login');
            exit;
        }
        if ($block !== '') {
            header('Location: ' . ($app ? \App\Services\BoxAppService::buyPathFor($app) : '/membership'));
            exit;
        }
        $this->sendPackageFile($key);
    }

    /**
     * XT项目管理使用说明：储存端激活、建共享、用户端连接、批准设备。
     */
    public function projectsGuide() {
        include APP_DIR . '/modules/projects/views/home/projects_guide.php';
    }

    /**
     * 远程协助诊断使用说明：安装、加入网络、检测、修复。
     */
    public function repairGuide() {
        include APP_DIR . '/modules/assist/views/home/repair_guide.php';
    }

    /**
     * 网页控制台使用说明：注册、充值、开通网络、授权成员。
     */
    public function consoleGuide() {
        include APP_DIR . '/modules/network/views/home/console_guide.php';
    }

    /**
     * XT远程打印使用说明：从开通私有网络到打印。
     */
    public function printerGuide() {
        include APP_DIR . '/modules/print/views/home/printer_guide.php';
    }

    /**
     * XT网络锁助手产品介绍：租用品茗网络锁的一站式客户端。
     */
    public function lock() {
        $pkgGate = $this->packageGate();
        include APP_DIR . '/modules/membership/views/home/lock.php';
    }

    /**
     * XT网络锁助手使用说明：注册、安装、登录、开通使用权、改锁主机、打开品茗软件。
     */
    public function lockGuide() {
        include APP_DIR . '/modules/membership/views/home/lock_guide.php';
    }

    /**
     * 下载中心：ZeroTier 镜像、储存端、用户端、协助诊断。
     */
    public function download() {
        $canDownloadStoraged = $this->userMayDownloadStoraged();
        $canDownloadAssist = $this->userMayDownloadAssist();
        $downloadGate = $this->downloadGate();
        $pkgGate = $this->packageGate();
        include APP_DIR . '/modules/site/views/home/download.php';
    }

    /**
     * 旧地址 /projects-download，桌面端和老链接仍会打开，内容同下载中心。
     */
    public function projectsDownload() {
        $this->download();
    }

    /**
     * XT项目管理测试版下载。不进主导航，只从正式下载页进入。
     */
    public function projectsDownloadBeta() {
        $canDownloadStoraged = $this->userMayDownloadStoraged();
        include APP_DIR . '/modules/projects/views/home/projects_download_beta.php';
    }

    /**
     * XT项目管理常见问题。
     */
    public function projectsFaq() {
        include APP_DIR . '/modules/projects/views/home/projects_faq.php';
    }

    /**
     * XT项目管理版本更新说明。
     */
    public function projectsChangelog() {
        include APP_DIR . '/modules/projects/views/home/projects_changelog.php';
    }

    /**
     * 储存端安装版：须登录且使用权有效。管理员可下。
     *
     * @return void
     */
    public function downloadStoragedSetup() {
        $this->requireStoragedDownload('安装版');
        $this->sendPackageFile('storageSetup');
    }

    /**
     * 已停发的储存端绿色版旧入口。
     *
     * @return void
     */
    public function downloadStoragedPortable() {
        $this->retiredPortable();
    }

    /**
     * 储存端测试版安装包：门槛同正式版，不进自动更新。
     *
     * @return void
     */
    public function downloadStoragedBetaSetup() {
        $this->requireStoragedDownload('测试版');
        $this->sendPackageFile('storageBetaSetup');
    }

    /**
     * 已停发的储存端测试版绿色版旧入口。
     *
     * @return void
     */
    public function downloadStoragedBetaPortable() {
        $this->retiredPortable();
    }

    /** 保留旧入口并明确提示改用安装版，不再提供绿色版文件。 */
    private function retiredPortable() {
        http_response_code(410);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo '绿色版已停止发布，请到下载中心下载对应软件的安装版：https://zero.kj1001.top/download';
        exit;
    }

    /**
     * 协助端安装版：须登录。
     *
     * @return void
     */
    public function downloadAssistSetup() {
        $this->requireAssistDownload();
        $this->sendPackageFile('assistSetup');
    }

    /**
     * 已停发的协助端绿色版旧入口。
     *
     * @return void
     */
    public function downloadAssistPortable() {
        $this->retiredPortable();
    }

    /**
     * 协助端测试版安装包：公开下载，账号验证在工具内完成，测试更新独立。
     *
     * @return void
     */
    public function downloadAssistBeta() {
        $this->sendPackageFile('assistBeta');
    }

    /**
     * 储存端安装包下载门槛：登录且使用权有效。
     *
     * @param string $kind 安装版或测试版，写入未登录提示
     * @return void
     */
    private function requireStoragedDownload($kind) {
        if ($this->userMayDownloadStoraged()) {
            return;
        }
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录后再下载储存端' . $kind;
            header('Location: /login');
            exit;
        }
        $_SESSION['error'] = '请先购买有效的储存端使用权';
        header('Location: /user/platform-mall');
        exit;
    }

    /**
     * @return void
     */
    private function requireAssistDownload() {
        if ($this->userMayDownloadAssist()) {
            return;
        }
        $_SESSION['error'] = '请先登录后再下载XT远程修复助手';
        header('Location: /login');
        exit;
    }

    /**
     * 按 HomeDownloads 包键输出 exe。
     *
     * @param string $key
     * @return void
     */
    private function sendPackageFile($key) {
        $pkg = HomeDownloads::packages()[$key] ?? null;
        $path = is_array($pkg) ? (string) ($pkg['file'] ?? '') : '';
        if ($path === '' || !is_file($path) || !is_readable($path)) {
            http_response_code(404);
            header('Content-Type: text/plain; charset=utf-8');
            echo '暂无可用版本';
            exit;
        }

        $name = basename($path);
        header('Content-Type: application/octet-stream');
        header('Content-Disposition: attachment; filename="' . rawurlencode($name) . '"; filename*=UTF-8\'\'' . rawurlencode($name));
        header('Content-Length: ' . (string) filesize($path));
        header('X-Content-Type-Options: nosniff');
        header('Cache-Control: no-store');
        readfile($path);
        exit;
    }

    /**
     * 首页价格区：平台官方在售的网络、节点、储存端使用权，各取排序第一个。
     * 查询失败或没有在售商品时返回空数组，页面不显示对应价格卡。
     *
     * @return array{network?:array,node?:array,storaged?:array}
     */
    private function officialPricing() {
        try {
            require_once DB_DIR . '/Connection.php';
            $db = Connection::getInstance();
            $rows = $db->fetchAll(
                "SELECT id, product_type, name, price, duration_days FROM platform_products
                 WHERE owner_user_id IS NULL AND is_active = 1 AND product_type IN ('network', 'node', 'storaged', 'exit_traffic')
                 ORDER BY sort_order ASC, id ASC"
            ) ?: [];
            $rows = ProductTiers::attachToProducts($db, $rows);
        } catch (\Throwable $e) {
            return [];
        }
        $out = [];
        foreach ($rows as $row) {
            $type = (string) $row['product_type'];
            if (!isset($out[$type])) {
                $out[$type] = $row;
            }
        }
        return $out;
    }

    /**
     * 当前会话是否可下载储存端安装包。
     *
     * @return bool
     */
    private function userMayDownloadStoraged() {
        $user = $_SESSION['user'] ?? null;
        if (!is_array($user) || empty($user['id'])) {
            return false;
        }
        if (($user['role'] ?? '') === 'admin') {
            return true;
        }
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $status = StoragedLicense::publicStatus($db, StoragedLicense::findByUser($db, (int) $user['id']));
        if (!empty($status['purchased']) && !empty($status['usable'])) {
            return true;
        }
        // Ultra 会员含储存端
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        $m = new \App\Services\MembershipService($db);
        return \App\Services\MembershipService::atLeast($m->tierOf($user), 'ultra');
    }

    /**
     * 下载中心按 XT盒子 后台的下载门槛给网络锁助手、组网助手上锁：
     * 返回 app_key => renderTile 的锁定参数（可以下载时为空数组）。点锁住的卡片去会员页弹窗选「开通会员 / 单独购买」。
     *
     * @return array<string,array>
     */
    private function downloadGate() {
        $out = ['lockhelper' => [], 'meshhelper' => []];
        try {
            require_once DB_DIR . '/Connection.php';
            require_once APP_DIR . '/modules/box/services/BoxAppService.php';
            $box = new \App\Services\BoxAppService(Connection::getInstance());
            $user = $_SESSION['user'] ?? null;
            $user = is_array($user) && !empty($user['id']) ? $user : null;
            foreach (array_keys($out) as $key) {
                $app = $box->find($key);
                if (!$app) {
                    continue;
                }
                $block = $box->blockReason($app, $user);
                if ($block === 'login') {
                    $out[$key] = ['locked' => true, 'href' => '/login', 'lock_label' => '登录后下载'];
                } elseif ($block !== '') {
                    $need = $app['access'] === 'ultra' ? 'Ultra' : 'Pro';
                    $out[$key] = ['locked' => true, 'href' => \App\Services\BoxAppService::buyPathFor($app), 'lock_label' => $need . ' 会员或单独购买后下载'];
                }
            }
        } catch (\Throwable $e) {
            // 门槛查询失败时不挡下载
        }
        return $out;
    }

    /**
     * 协助端：已登录即可下载，不要求加入指定网络。
     *
     * @return bool
     */
    private function userMayDownloadAssist() {
        $user = $_SESSION['user'] ?? null;
        return is_array($user) && !empty($user['id']);
    }
}
