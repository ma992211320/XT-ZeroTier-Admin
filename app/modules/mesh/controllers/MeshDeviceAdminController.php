<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/modules/mesh/services/MeshDeviceService.php';
require_once APP_DIR . '/modules/mesh/services/MeshLatencyService.php';
use App\Services\MeshDeviceService;
use App\Helpers\DesktopApiException as MeshFault;
use App\Helpers\Security;

/** 后台「组网助手」：所有装了 XT组网助手的 Windows 电脑和 Linux 服务器，一键远程操作。 */
class MeshDeviceAdminController {
    private $db;
    private $service;

    public function __construct() {
        $this->db = Connection::getInstance();
        $this->service = new MeshDeviceService($this->db);
    }

    public function index() {
        $meshUserView = ($_SESSION['user']['role'] ?? '') !== 'admin';
        $devices = $this->service->listDevices($_SESSION['user'] ?? []);
        $latest = self::latestVersions();
        $commandNames = MeshDeviceService::COMMANDS;
        $linuxCommandNames = MeshDeviceService::LINUX_COMMANDS;
        $linuxProxyVersion = MeshDeviceService::PROXY_REPAIR_VERSION;
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/mesh/views/admin/mesh_devices.php';
    }

    /** 下载中心里的最新版本：Windows 看安装包文件名，Linux 看 xtmesh 清单。 */
    public static function latestVersions() {
        $dir = dirname(APP_DIR) . '/downloads';
        $win = '';
        foreach ((array) glob($dir . '/XT组网助手-Setup-*.exe') as $f) {
            if (preg_match('/-Setup-(\d+\.\d+\.\d+)\.exe$/u', basename($f), $m) && version_compare($m[1], $win ?: '0', '>')) {
                $win = $m[1];
            }
        }
        $m = json_decode((string) @file_get_contents($dir . '/xtmesh/manifest.json'), true);
        return ['windows' => $win, 'linux' => is_array($m) ? (string) ($m['version'] ?? '') : ''];
    }

    private function json(callable $fn) {
        header('Content-Type: application/json; charset=UTF-8');
        header('Cache-Control: no-store');
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new MeshFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            echo json_encode(['ok' => true, 'data' => $fn()], JSON_UNESCAPED_UNICODE);
        } catch (MeshFault $e) {
            http_response_code($e->httpStatus);
            echo json_encode(['ok' => false, 'message' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        } catch (\Throwable $e) {
            Security::log('组网助手后台操作失败: ' . $e->getMessage(), 'error');
            http_response_code(503);
            echo json_encode(['ok' => false, 'message' => '操作失败，请稍后重试'], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }

    /** POST node_id, type：给设备发指令，返回指令编号（页面轮询结果）。 */
    public function command() {
        $this->json(function () {
            $node = (string) ($_POST['node_id'] ?? '');
            $type = (string) ($_POST['type'] ?? '');
            $id = $this->service->queue($node, $type, (int) ($_SESSION['user']['id'] ?? 0), $_SESSION['user'] ?? []);
            Security::log('组网助手远程操作: 设备=' . $node . ', 操作=' . $type, 'info');
            return ['id' => $id];
        });
    }

    /** POST node_id, deauth=1：删除离线设备，可同时在它的网络里取消授权。 */
    public function delete() {
        $this->json(function () {
            $node = (string) ($_POST['node_id'] ?? '');
            $results = $this->service->deleteDevice($node, $_SESSION['user'] ?? [], ($_POST['deauth'] ?? '') === '1');
            Security::log('组网助手删除离线设备: 设备=' . $node . ($results ? '，' . implode('；', $results) : ''), 'info');
            return ['results' => $results];
        });
    }

    public function commandStatus() {
        $this->json(function () {
            return $this->service->command((int) ($_POST['id'] ?? 0), $_SESSION['user'] ?? []);
        });
    }

    public function liveStatus() {
        $this->json(function () {
            // 实时轮询先释放会话锁，让同页的远程操作正常进行。
            if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
            return (new \App\Services\MeshLatencyService($this->db))->liveStatus($_SESSION['user'] ?? []);
        });
    }
}
