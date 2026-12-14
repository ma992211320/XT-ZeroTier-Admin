<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/server/helpers/ServerMetrics.php';
require_once APP_DIR . '/modules/exit/services/ServerClashctlService.php';
use App\Helpers\Security;
use App\Helpers\ServerMetrics;
use App\Helpers\DesktopApiException as ClashFault;
use App\Services\ServerClashctlService;

class ServerClashctlController {
    private $db;
    private $service;
    public function __construct() { $this->db = Connection::getInstance(); $this->service = new ServerClashctlService($this->db); }
    public function page($id) {
        $server = $this->db->fetchOne('SELECT id, name FROM servers WHERE id = ?', [(int) $id]);
        if (!$server) { http_response_code(404); echo '服务器不存在'; return; }
        $csrfToken = Security::generateCsrfToken();
        header('Cache-Control: no-store');
        include APP_DIR . '/modules/exit/views/admin/server_clashctl.php';
    }
    private function json(callable $fn) {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        try { echo json_encode(['ok' => true, 'data' => $fn()], JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE); }
        catch (ClashFault $e) { http_response_code($e->httpStatus); echo json_encode(['ok'=>false,'message'=>$e->getMessage()], JSON_UNESCAPED_UNICODE); }
        catch (\Throwable $e) { Security::log('服务器代理管理失败: ' . get_class($e), 'error'); http_response_code(503); echo json_encode(['ok'=>false,'message'=>'暂时无法处理，请稍后重试'], JSON_UNESCAPED_UNICODE); }
        exit;
    }
    public function status($id) {
        $this->json(function () use ($id) {
            if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
            return $this->service->status((int) $id);
        });
    }
    public function command($id) {
        $this->json(function () use ($id) {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) { throw new ClashFault('CSRF', '页面已过期，请刷新', 400); }
            $action = (string) ($_POST['action'] ?? '');
            $result = $this->service->queue((int) $id, $action, $_POST, (int) ($_SESSION['user']['id'] ?? 0));
            Security::log('服务器 clashctl 操作: server=' . (int) $id . ', action=' . $action, 'info');
            return $result;
        });
    }
    public function sync() {
        $this->json(function () {
            $serverId = (int) ($_GET['server_id'] ?? 0);
            if (!ServerMetrics::authenticate($this->db, $serverId, $_SERVER['HTTP_X_AGENT_KEY'] ?? '', false)) { throw new ClashFault('AUTH', '密钥无效', 403); }
            // Independent server requests must not hold a browser session lock.
            if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
            $body = file_get_contents('php://input', false, null, 0, 600001);
            $data = json_decode($body, true);
            if (strlen($body) > 600000 || !is_array($data)) { throw new ClashFault('INVALID_INPUT', '状态格式无效', 422); }
            return $this->service->sync($serverId, $data);
        });
    }
}
