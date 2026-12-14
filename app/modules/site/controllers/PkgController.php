<?php
/**
 * 受限安装包的软件下载：GET /api/pkg/{文件名}
 *
 * 新版 XT网络锁助手、XT组网助手自动更新时带登录令牌（Authorization: Bearer），按 XT盒子 的下载门槛校验；
 * 新版储存端带本机授权（X-Storaged-Install + X-Storaged-Refresh），授权有效即可下载储存端安装包。
 * 直接访问 /downloads/ 下这些文件由 nginx 拒绝，所以这里是软件拿安装包的唯一入口。
 */
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/site/helpers/GatedPackages.php';
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';
require_once APP_DIR . '/modules/box/services/BoxAppService.php';

use App\Helpers\DesktopApiException;
use App\Helpers\DesktopToken;
use App\Helpers\GatedPackages;
use App\Helpers\HomeDownloads;
use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\StoragedLicense;
use App\Services\BoxAppService;

class PkgController
{
    public function download($name = '')
    {
        $name = basename(rawurldecode((string) $name));
        if (HomeDownloads::isRetiredPortable($name)) {
            http_response_code(410);
            header('Content-Type: application/json; charset=utf-8');
            header('Cache-Control: no-store');
            echo json_encode(['ok' => false, 'code' => 'EDITION_RETIRED', 'message' => '绿色版已停止发布，请改用对应软件的安装版'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        $db = Connection::getInstance();
        Schema::ensure($db);
        try {
            $appKey = GatedPackages::appFor($name);
            $path = ROOT_DIR . '/downloads/' . $name;
            if ($appKey === null || $name === '' || $name[0] === '.' || !is_file($path)) {
                throw new DesktopApiException('NOT_FOUND', '没有这个安装包', 404);
            }
            if (!$this->allowed($db, $appKey)) {
                throw new DesktopApiException('PURCHASE_REQUIRED', '没有下载权限：需要会员或单独购买', 403);
            }
        } catch (DesktopApiException $e) {
            http_response_code($e->httpStatus);
            header('Content-Type: application/json; charset=utf-8');
            echo json_encode(['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
            exit;
        }
        header('Content-Type: application/octet-stream');
        header('Content-Disposition: attachment; filename="' . rawurlencode($name) . '"; filename*=UTF-8\'\'' . rawurlencode($name));
        header('Content-Length: ' . (string) filesize($path));
        header('X-Content-Type-Options: nosniff');
        header('Cache-Control: no-store');
        readfile($path);
        exit;
    }

    private function allowed($db, $appKey)
    {
        // 储存端：本机授权（安装 ID + 续票令牌）有效即可
        $install = trim((string) ($_SERVER['HTTP_X_STORAGED_INSTALL'] ?? ''));
        $refresh = trim((string) ($_SERVER['HTTP_X_STORAGED_REFRESH'] ?? ''));
        if ($appKey === 'storaged' && $install !== '' && $refresh !== '') {
            StoragedLicense::findBoundByRefresh($db, $install, $refresh);
            return true;
        }
        $token = DesktopToken::requireValid($db);
        $user = $db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $token['user_id']]);
        if (!$user) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }
        $box = new BoxAppService($db);
        $app = $box->find($appKey);
        if (!$app) {
            return false;
        }
        $ok = $box->blockReason($app, $user) === '';
        if (!$ok) {
            Security::log('受限安装包下载被拒: user_id=' . $user['id'] . ' app=' . $appKey);
        }
        return $ok;
    }
}
