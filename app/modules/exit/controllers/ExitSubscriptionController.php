<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/server/helpers/ServerMetrics.php';
require_once APP_DIR . '/modules/exit/services/ExitSubscriptionService.php';

use App\Helpers\Security;
use App\Helpers\ServerEnroll;
use App\Helpers\ServerMetrics;
use App\Helpers\DesktopApiException as SubscriptionFault;
use App\Services\ExitSubscriptionService;

class ExitSubscriptionController {
    private $db;
    private $service;

    public function __construct() {
        $this->db = Connection::getInstance();
        $this->service = new ExitSubscriptionService($this->db);
    }

    public function page() {
        header('Cache-Control: no-store');
        header('Referrer-Policy: no-referrer');
        $state = $this->service->status((int) $_SESSION['user']['id'], ServerEnroll::panelBase());
        $csrfToken = Security::generateCsrfToken();
        $feedback = $_SESSION['exit_subscription_feedback'] ?? '';
        unset($_SESSION['exit_subscription_feedback']);
        include APP_DIR . '/modules/exit/views/user/exit_subscription.php';
    }

    public function change() {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) { throw new SubscriptionFault('CSRF', '页面已过期，请刷新后重试', 400); }
            $action = (string) ($_POST['action'] ?? '');
            $uid = (int) $_SESSION['user']['id'];
            $this->service->change($uid, $action);
            $_SESSION['exit_subscription_feedback'] = ['generate' => '订阅链接已生成', 'reset' => '订阅链接已重置，请在客户端导入新链接', 'disable' => '订阅已停用'][$action];
            Security::log('出口订阅操作 user_id=' . $uid . ' action=' . $action);
        } catch (SubscriptionFault $e) {
            $_SESSION['exit_subscription_feedback'] = $e->getMessage();
        } catch (Throwable $e) {
            Security::log('出口订阅操作失败 ' . get_class($e), 'error');
            $_SESSION['exit_subscription_feedback'] = '操作失败，请稍后重试';
        }
        header('Location: /user/exit-subscription', true, 303);
        exit;
    }

    public function download($userId, $token) {
        header('Cache-Control: no-store, private');
        header('Referrer-Policy: no-referrer');
        header('X-Content-Type-Options: nosniff');
        if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        try {
            $result = $this->service->download((int) $userId, $token, yaml: true);
            $a = $result['allowance'];
            header('Content-Type: application/yaml; charset=utf-8');
            header('Content-Disposition: attachment; filename="XT-Clash.yaml"');
            header('profile-update-interval: 1');
            header('profile-web-page-url: ' . ServerEnroll::panelBase() . '/user/exit-subscription');
            $total = $a['unlimited'] ? 0 : (int) $a['quota'];
            $expiry = $a['unlimited'] ? 0 : (int) strtotime($a['expires_at']);
            header('subscription-userinfo: upload=0; download=' . (int) $a['used'] . '; total=' . $total . '; expire=' . $expiry);
            echo $result['body'];
        } catch (SubscriptionFault $e) {
            http_response_code($e->httpStatus);
            header('Content-Type: text/plain; charset=utf-8');
            echo $e->getMessage();
        } catch (Throwable $e) {
            Security::log('出口订阅下载失败 ' . get_class($e), 'error');
            http_response_code(503);
            header('Content-Type: text/plain; charset=utf-8');
            echo '订阅暂时不可用，请稍后重试';
        }
        exit;
    }

    public function agentConfig() { $this->agent(false); }
    public function agentSync() { $this->agent(true); }

    private function agent($sync) {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
        try {
            $sid = (int) ($_GET['server_id'] ?? 0);
            if (!ServerMetrics::authenticate($this->db, $sid, $_SERVER['HTTP_X_AGENT_KEY'] ?? '')) { throw new SubscriptionFault('AUTH', '认证失败', 403); }
            if ($sync) {
                $raw = file_get_contents('php://input', false, null, 0, 400001);
                $data = json_decode($raw, true);
                if (strlen($raw) > 400000 || !is_array($data)) { throw new SubscriptionFault('INVALID_INPUT', '请求无效', 422); }
                $result = $this->service->sync($sid, $data);
            } else {
                $result = $this->service->agentConfig($sid);
                $result['agent_version'] = ServerMetrics::desiredVersion($this->db, $sid);
            }
            echo json_encode($result, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);
        } catch (SubscriptionFault $e) {
            http_response_code($e->httpStatus);
            echo json_encode(['error' => $e->getMessage()]);
        } catch (Throwable $e) {
            Security::log('出口订阅同步失败 ' . get_class($e), 'error');
            http_response_code(503);
            echo '{"error":"temporarily unavailable"}';
        }
        exit;
    }

    public function installer() {
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo strtr(file_get_contents(APP_DIR . '/modules/exit/agents/exit_subscription_install.sh'), [
            '__PANEL_BASE__' => ServerEnroll::bashQuote(ServerEnroll::panelBase()),
            '__SUBSCRIPTION_PROXY__' => file_get_contents(APP_DIR . '/modules/exit/agents/exit_subscription_proxy.py'),
        ]);
        exit;
    }
}
