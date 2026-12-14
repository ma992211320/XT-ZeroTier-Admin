<?php

declare(strict_types=1);

require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
require_once APP_DIR . '/modules/remote/helpers/RemoteRequestLimit.php';

use App\Helpers\Security;
use App\Helpers\DesktopApiException as CloudFault;

/**
 * 用户中心「云端文件」：登录账号在权限内浏览、预览、下载有云端副本的文件。
 * 只读，没有写接口；权限规则见 ProjectCloudService::webContext()。
 * 下载和预览都交给 nginx 从 COS 内网读取，不产生 COS 外网下行流量。
 * 文件夹打包下载：先从 COS 内网取文件在服务器上拼成 zip（ProjectCloudService::webFolderZip），再交给 nginx 发送。
 */
class ProjectCloudWebController
{
    private function db() {
        require_once DB_DIR . '/Connection.php';
        return \Connection::getInstance();
    }

    private function service() {
        return new \App\Services\ProjectCloudService($this->db());
    }

    private function requireLogin() {
        if (!isset($_SESSION['user'])) {
            $_SESSION['error'] = '请先登录';
            header('Location: /login');
            exit;
        }
    }

    /** 左栏「储存端」下拉：id、显示名、角色、是否已激活。 */
    private function licenseList(\App\Services\ProjectCloudService $svc, array $user) {
        $out = [];
        foreach ($svc->webLicenses($user) as $item) {
            $l = $item['license'];
            $name = trim((string) ($l['machine_name'] ?? ''));
            $out[] = [
                'id' => (int) $l['id'],
                'name' => $name !== '' ? $name : '储存端 #' . (int) $l['id'],
                'role' => (string) $item['role'],
                'bound' => trim((string) ($l['install_id'] ?? '')) !== '',
            ];
        }
        return $out;
    }

    public function index() {
        $this->requireLogin();
        $licenses = $this->licenseList($this->service(), $_SESSION['user']);
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/projects/views/user/cloud_files.php';
    }

    /** 页面数据接口（AJAX）：op = licenses | status | list | metrics | zip。 */
    public function api() {
        $this->requireLogin();
        $in = json_decode((string) file_get_contents('php://input'), true);
        $in = is_array($in) ? $in : $_POST;
        if (!Security::verifyCsrfToken((string) ($_SERVER['HTTP_X_CSRF_TOKEN'] ?? ($in['csrf_token'] ?? '')))) {
            $this->json(419, ['ok' => false, 'code' => 'CSRF', 'message' => '页面已过期，请刷新']);
        }
        $user = $_SESSION['user'];
        $uid = 'u' . (int) $user['id'];
        if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR . '/logs/cloud-files-rate', $uid, 120, 60, time())) {
            $this->json(429, ['ok' => false, 'code' => 'RATE_LIMITED', 'message' => '操作太频繁，请稍后再试']);
        }
        $op = (string) ($in['op'] ?? '');
        // 浏览和统计不需要写会话，让同一浏览器可以同时切换到其他页面。
        if ($op !== 'zip' && session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        try {
            $svc = $this->service();
            if ($op === 'licenses') {
                $data = ['licenses' => $this->licenseList($svc, $user)];
            } elseif (in_array($op, ['status', 'list', 'metrics'], true)) {
                $ctx = $svc->webContext($user, $in['license_id'] ?? 0);
                if ($op === 'status') {
                    $data = $svc->webStatus($ctx, ($in['include_metrics'] ?? true) !== false);
                } elseif ($op === 'metrics') {
                    $data = $svc->webMetrics($ctx);
                } else {
                    $data = $svc->webList($ctx, $in);
                }
            } elseif ($op === 'zip') {
                // 打包要逐个从 COS 取文件，比列目录贵得多，单独限频
                if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR . '/logs/cloud-files-zip-rate', $uid, 6, 300, time())) {
                    $this->json(429, ['ok' => false, 'code' => 'RATE_LIMITED', 'message' => '打包太频繁，请过几分钟再试']);
                }
                $ctx = $svc->webContext($user, $in['license_id'] ?? 0);
                $data = $svc->webFolderZip($ctx, (string) ($in['kind'] ?? ''), $in);
                // 领取用的令牌记在会话里：15 分钟内有效，领取时再核一次权限
                foreach (($_SESSION['cf_zip'] ?? []) as $k => $v) { if ((int) $v['exp'] < time()) { unset($_SESSION['cf_zip'][$k]); } }
                $_SESSION['cf_zip'][$data['token']] = ['folder' => $data['folder'], 'license_id' => (int) $ctx['license']['id'], 'share_id' => (string) ($in['share_id'] ?? ''), 'exp' => time() + \App\Services\ProjectCloudService::ZIP_TTL];
                $data['url'] = '/user/cloud-files/zip?token=' . $data['token'];
            } else {
                throw new CloudFault('INVALID_INPUT', '未知操作', 400);
            }
        } catch (CloudFault $e) {
            $this->json($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (\Throwable $e) {
            Security::log('云端文件页面接口失败: ' . $e->getMessage(), 'error');
            $this->json(502, ['ok' => false, 'code' => 'CLOUD_ERROR', 'message' => '云端暂时不可用，请稍后再试']);
        }
        $this->json(200, ['ok' => true, 'data' => $data]);
    }

    public function download() { $this->send(false); }

    public function inline() { $this->send(true); }

    /** 领取打好的 zip：会话里有这个令牌、没过期、权限还在，才交给 nginx 发送。 */
    public function zip() {
        $this->requireLogin();
        $token = (string) ($_GET['token'] ?? '');
        $item = $_SESSION['cf_zip'][$token] ?? null;
        try {
            if (!$item || (int) $item['exp'] < time()) { throw new CloudFault('NOT_FOUND', '这个压缩包已经过期，请重新打包', 409); }
            $svc = $this->service();
            $ctx = $svc->webContext($_SESSION['user'], (int) $item['license_id']);
            $svc->zipDownloadPath($ctx, $item['share_id'], $token);
        } catch (\Throwable $e) {
            http_response_code($e instanceof CloudFault ? $e->httpStatus : 502);
            header('Content-Type: text/plain; charset=utf-8');
            header('Cache-Control: no-store');
            header('X-Content-Type-Options: nosniff');
            echo $e instanceof CloudFault ? $e->getMessage() : '云端暂时不可用，请稍后再试';
            exit;
        }
        // 文件名放在 ?n= 里，由 nginx 写成 Content-Disposition（PHP 的响应头穿过 X-Accel 不一定保留）；
        // 类型要在这里写明：PHP 默认的 text/html 会原样穿过 X-Accel，盖住 nginx 按扩展名给的类型；会话的 nocache 头去掉
        foreach (['Expires', 'Cache-Control', 'Pragma'] as $h) { header_remove($h); }
        header('Content-Type: application/zip');
        header('X-Accel-Redirect: ' . \App\Services\ProjectCloudService::ZIP_NGINX_PREFIX . $token . '.zip?n=' . rawurlencode((string) $item['folder']));
        exit;
    }

    /** 每次请求都重新核权限；核不过时返回说明文字，不给任何文件内容。 */
    private function send($inline) {
        $this->requireLogin();
        try {
            $svc = $this->service();
            $ctx = $svc->webContext($_SESSION['user'], $_GET['license_id'] ?? 0);
            $row = $svc->webFileRow($ctx, (string) ($_GET['kind'] ?? 'project'), $_GET['file_id'] ?? 0);
        } catch (\Throwable $e) {
            http_response_code($e instanceof CloudFault ? $e->httpStatus : 502);
            header('Content-Type: text/plain; charset=utf-8');
            header('Cache-Control: no-store');
            header('X-Content-Type-Options: nosniff');
            echo $e instanceof CloudFault ? $e->getMessage() : '云端暂时不可用，请稍后再试';
            exit;
        }
        // 会话启动时排队的 nocache 头和 PHP 默认的 text/html; charset=UTF-8 会穿过 nginx 的 X-Accel 内部跳转，
        // 和 COS 返回的同类头重复（Content-Type 还会被拼上 charset）。真正的类型 / 文件名 / 不缓存都在预签名参数里，由 COS 返回
        foreach (['Expires', 'Cache-Control', 'Pragma', 'Content-Type'] as $h) { header_remove($h); }
        header('Content-Type: application/octet-stream');
        $svc->sendToBrowser($row, $inline);
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
