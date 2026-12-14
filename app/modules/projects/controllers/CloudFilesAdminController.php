<?php

declare(strict_types=1);

require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
require_once APP_DIR . '/modules/remote/helpers/RemoteRequestLimit.php';

use App\Helpers\Security;
use App\Helpers\DesktopApiException as CloudFault;

/**
 * 后台「项目云端 › 云端文件」：管理员按客户的目录结构浏览、查看、下载 COS 上的全部文件，并对账、清理孤儿对象。
 * 目录、下载、打包都复用网页端的接口（ProjectCloudService 的 CloudAdminActions），换成管理员身份（adminContext）：
 * 不受会员过期锁定的影响。只读——没有逐个删除、改名、移动；能删的只有对账列出来的孤儿对象。
 * 管理员查看、下载、打包、对账、删孤儿都写进日志（logs/<日期>.log）。
 */
class CloudFilesAdminController
{
    private function db() {
        require_once DB_DIR . '/Connection.php';
        return \Connection::getInstance();
    }

    private function service() {
        return new \App\Services\ProjectCloudService($this->db());
    }

    /** 日志里的「谁」：管理员编号和用户名。 */
    private function who() {
        return '管理员 #' . (int) $_SESSION['user']['id'] . '（' . ($_SESSION['user']['username'] ?? '') . '）';
    }

    /** 页面数据接口（AJAX）：op = summary | progress | tree | list | refresh | zip | reconcile | orphans。 */
    public function api() {
        $in = json_decode((string) file_get_contents('php://input'), true);
        $in = is_array($in) ? $in : $_POST;
        if (!Security::verifyCsrfToken((string) ($_SERVER['HTTP_X_CSRF_TOKEN'] ?? ($in['csrf_token'] ?? '')))) {
            $this->json(419, ['ok' => false, 'code' => 'CSRF', 'message' => '页面已过期，请刷新']);
        }
        $uid = 'a' . (int) $_SESSION['user']['id'];
        if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR . '/logs/cloud-files-rate', $uid, 120, 60, time())) {
            $this->json(429, ['ok' => false, 'code' => 'RATE_LIMITED', 'message' => '操作太频繁，请稍后再试']);
        }
        $svc = $this->service();
        try {
            $op = (string) ($in['op'] ?? '');
            $ctx = $svc->adminContext($in['license_id'] ?? 0);
            $lid = (int) $ctx['license']['id'];
            $where = $this->who() . '，储存端 #' . $lid . '（' . $ctx['license']['machine_name'] . '）';
            if ($op === 'summary') {
                $data = $svc->adminSummary($ctx, false, ['cache_only' => true, 'include_usage' => ($in['include_usage'] ?? true) !== false]);
            } elseif ($op === 'progress') {
                if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
                $data = $svc->adminProgress($ctx);
            } elseif ($op === 'tree' || $op === 'list') {
                $data = $op === 'tree' ? $svc->adminTree($ctx, $in) : $svc->adminList($ctx, $in);
            } elseif ($op === 'refresh') {
                $data = $svc->adminRefresh($ctx);
                Security::log('云端文件：' . $where . ' 刷新目录统计');
            } elseif ($op === 'zip') {
                // 打包要逐个从 COS 取文件，比列目录贵得多，单独限频
                if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR . '/logs/cloud-files-zip-rate', $uid, 6, 300, time())) {
                    $this->json(429, ['ok' => false, 'code' => 'RATE_LIMITED', 'message' => '打包太频繁，请过几分钟再试']);
                }
                $data = $svc->webFolderZip($ctx, (string) ($in['kind'] ?? ''), $in);
                // 领取用的令牌记在会话里：15 分钟内有效，领取时再核一次
                foreach (($_SESSION['acf_zip'] ?? []) as $k => $v) { if ((int) $v['exp'] < time()) { unset($_SESSION['acf_zip'][$k]); } }
                $_SESSION['acf_zip'][$data['token']] = ['folder' => $data['folder'], 'license_id' => $lid, 'share_id' => (string) ($in['share_id'] ?? ''), 'exp' => time() + \App\Services\ProjectCloudService::ZIP_TTL];
                $data['url'] = '/admin/project-cloud/zip?token=' . $data['token'];
                Security::log('云端文件：' . $where . ' 打包共享 ' . (string) ($in['share_id'] ?? '') . ' 的「' . $this->folderOf($in) . '」，' . (int) $data['count'] . ' 个文件 ' . \App\Services\ProjectCloudService::human((int) $data['size']));
            } elseif ($op === 'reconcile') {
                $run = !empty($in['run']);
                $data = $svc->adminReconcile($ctx, $run);
                if ($run) {
                    Security::log('云端文件：' . $where . ' 对账：桶里 ' . (int) $data['objects'] . ' 个对象，对得上 ' . (int) $data['live'] . '，等待删除 ' . (int) $data['pending']
                        . '，孤儿 ' . (int) $data['extra'] . '，缺失 ' . (int) $data['missing'] . '，用时 ' . (int) $data['seconds'] . ' 秒' . ($data['truncated'] ? '（没列完）' : ''));
                }
            } elseif ($op === 'orphans') {
                $keys = $in['keys'] ?? [];
                if (!is_array($keys)) { throw new CloudFault('INVALID_INPUT', '没有选要删的对象', 400); }
                if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR . '/logs/cloud-files-orphan-rate', $uid, 6, 300, time())) {
                    $this->json(429, ['ok' => false, 'code' => 'RATE_LIMITED', 'message' => '删除太频繁，请过几分钟再试']);
                }
                $data = $svc->adminDeleteOrphans($ctx, $keys);
                foreach ($data['deleted'] as $key) {
                    Security::log('云端文件：' . $where . ' 删除孤儿对象 ' . $key, 'warning');
                }
                if ($data['failed']) {
                    Security::log('云端文件：' . $where . ' 删除孤儿对象失败 ' . count($data['failed']) . ' 个：' . $data['failed'][0]['error'], 'error');
                }
            } else {
                throw new CloudFault('INVALID_INPUT', '未知操作', 400);
            }
        } catch (CloudFault $e) {
            $this->json($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (\Throwable $e) {
            Security::log('云端文件后台接口失败: ' . $e->getMessage(), 'error');
            $this->json(502, ['ok' => false, 'code' => 'CLOUD_ERROR', 'message' => '云端暂时不可用，请稍后再试']);
        }
        $this->json(200, ['ok' => true, 'data' => $data]);
    }

    /** 日志里打包的文件夹：扫描共享是共享里的路径，项目共享是 项目 › 分类 › 子目录。 */
    private function folderOf(array $in) {
        if (($in['kind'] ?? '') === 'scan') { return (string) ($in['path'] ?? ''); }
        return implode(' › ', array_filter([(string) ($in['project_id'] ?? ''), (string) ($in['category'] ?? ''), (string) ($in['rel_dir'] ?? '')], 'strlen'));
    }

    public function download() { $this->send(false); }

    public function inline() { $this->send(true); }

    /** 每次请求都重新取文件行、核一遍；核不过时返回说明文字，不给任何文件内容。 */
    private function send($inline) {
        try {
            $svc = $this->service();
            $ctx = $svc->adminContext($_GET['license_id'] ?? 0);
            $row = $svc->webFileRow($ctx, (string) ($_GET['kind'] ?? ''), $_GET['file_id'] ?? 0);
        } catch (\Throwable $e) {
            http_response_code($e instanceof CloudFault ? $e->httpStatus : 502);
            header('Content-Type: text/plain; charset=utf-8');
            header('Cache-Control: no-store');
            header('X-Content-Type-Options: nosniff');
            echo $e instanceof CloudFault ? $e->getMessage() : '云端暂时不可用，请稍后再试';
            exit;
        }
        $where = '储存端 #' . (int) $ctx['license']['id'] . '（' . $ctx['license']['machine_name'] . '）';
        $at = '共享 ' . (string) $row['share_id'];
        if (($row['role'] ?? '') !== 'scan') { $at .= ' 的 ' . implode(' › ', array_filter([(string) $row['project_id'], (string) $row['category'], (string) $row['rel_dir']], 'strlen')); }
        Security::log('云端文件：' . $this->who() . '，' . $where . ($inline ? ' 查看' : ' 下载') . ' 文件 #' . (int) $row['id'] . '「' . (string) $row['name'] . '」（' . $at . '，' . \App\Services\ProjectCloudService::human((int) $row['size']) . '）');
        // 会话启动时排队的 nocache 头和 PHP 默认的 text/html 会穿过 nginx 的 X-Accel 内部跳转，和 COS 返回的同类头重复；
        // 真正的类型 / 文件名 / 不缓存都在预签名参数里，由 COS 返回
        foreach (['Expires', 'Cache-Control', 'Pragma', 'Content-Type'] as $h) { header_remove($h); }
        header('Content-Type: application/octet-stream');
        $svc->sendToBrowser($row, $inline);
    }

    /** 领取打好的 zip：会话里有这个令牌、没过期，才交给 nginx 发送。 */
    public function zip() {
        $token = (string) ($_GET['token'] ?? '');
        $item = $_SESSION['acf_zip'][$token] ?? null;
        try {
            if (!$item || (int) $item['exp'] < time()) { throw new CloudFault('NOT_FOUND', '这个压缩包已经过期，请重新打包', 409); }
            $svc = $this->service();
            $ctx = $svc->adminContext((int) $item['license_id']);
            $svc->zipDownloadPath($ctx, $item['share_id'], $token);
        } catch (\Throwable $e) {
            http_response_code($e instanceof CloudFault ? $e->httpStatus : 502);
            header('Content-Type: text/plain; charset=utf-8');
            header('Cache-Control: no-store');
            header('X-Content-Type-Options: nosniff');
            echo $e instanceof CloudFault ? $e->getMessage() : '云端暂时不可用，请稍后再试';
            exit;
        }
        Security::log('云端文件：' . $this->who() . '，储存端 #' . (int) $item['license_id'] . ' 领取压缩包「' . (string) $item['folder'] . '」（共享 ' . (string) $item['share_id'] . '）');
        // 文件名放在 ?n= 里，由 nginx 写成 Content-Disposition；类型要在这里写明（PHP 默认的 text/html 会原样穿过 X-Accel）
        foreach (['Expires', 'Cache-Control', 'Pragma'] as $h) { header_remove($h); }
        header('Content-Type: application/zip');
        header('X-Accel-Redirect: ' . \App\Services\ProjectCloudService::ZIP_NGINX_PREFIX . $token . '.zip?n=' . rawurlencode((string) $item['folder']));
        exit;
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
