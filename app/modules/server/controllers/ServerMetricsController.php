<?php
/**
 * 服务器监控对外入口：下发采集脚本、接收上报。不走管理员登录，靠每台服务器自己的密钥。
 */
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/server/helpers/ServerMetrics.php';
require_once APP_DIR . '/modules/server/helpers/ServerRelay.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';

use App\Helpers\Schema;
use App\Helpers\ServerMetrics;
use App\Helpers\ServerRelay;
use App\Services\NetworkExitService;

class ServerMetricsController {
    private $db;

    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    public function agentScript() {
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo ServerMetrics::buildAgentScript();
        exit;
    }

    public function report() {
        $result = ServerMetrics::record(
            $this->db,
            $_POST['server_id'] ?? 0,
            $_SERVER['HTTP_X_AGENT_KEY'] ?? '',
            $_POST
        );
        http_response_code((int) $result['http']);
        header('Content-Type: application/json; charset=utf-8');
        unset($result['http']);
        echo json_encode($result, JSON_UNESCAPED_UNICODE);
        exit;
    }

    /**
     * 出口转发任务：GET 返回本机要做 NAT 的网络（纯文本，便于 bash 解析），
     * POST 回报每个出口的执行结果（results 每行「出口编号 ok|error 说明」），
     * 以及按成员的流量增量（traffic 每行「出口编号 成员IP 上传字节 下载字节」）。
     */
    public function exits() {
        $serverId = (int) ($_GET['server_id'] ?? $_POST['server_id'] ?? 0);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        if (!ServerMetrics::authenticate($this->db, $serverId, $_SERVER['HTTP_X_AGENT_KEY'] ?? '')) {
            http_response_code(403);
            echo "denied\n";
            exit;
        }
        $service = new NetworkExitService($this->db);
        if ($_SERVER['REQUEST_METHOD'] === 'POST') {
            $pilot = (string) ($_POST['regional_dns_pilot'] ?? '');
            if (\App\Helpers\RegionalExitDNS::isDeploymentTarget($serverId) && in_array($pilot, ['started', 'failed'], true)) {
                \App\Helpers\Security::log('地区递归 DNS 代理部署 server_id=' . $serverId . '：' . $pilot);
                echo "ok\n";
                exit;
            }
            $results = [];
            foreach (preg_split('/\r?\n/', (string) ($_POST['results'] ?? '')) as $line) {
                if (preg_match('/^(\d+) (ok|error)(?: (.*))?$/u', trim($line), $m)) {
                    $results[(int) $m[1]] = ['ok' => $m[2] === 'ok', 'message' => $m[3] ?? ''];
                }
            }
            if ($results) { $service->reportExits('server', $serverId, $results); }
            $traffic = [];
            foreach (array_slice(preg_split('/\r?\n/', (string) ($_POST['traffic'] ?? '')), 0, 2000) as $line) {
                if (preg_match('/^(\d+) ([0-9.]+) (\d+) (\d+)$/', trim($line), $m)) { $traffic[] = [$m[1], $m[2], $m[3], $m[4]]; }
            }
            if ($traffic) { $service->recordTraffic('server', $serverId, $traffic); }
            echo "ok\n";
            exit;
        }
        if (($_GET['revision'] ?? '') === '1') {
            echo $service->choiceRevisionForServer($serverId), "\n";
            exit;
        }
        echo "ok\n";
        $moons = [];
        foreach ($service->tasksFor('server', $serverId) as $t) {
            // 第 4 列：允许经出口上网的成员 IP，逗号分隔；没人选时为 -
            echo $t['exit_id'], ' ', $t['network_id'], ' ', $t['subnet'], ' ', $t['sources'] ? implode(',', $t['sources']) : '-', "\n";
            $moon = strtolower((string) ($this->db->fetchOne('SELECT moon_id FROM networks WHERE network_id = ?', [$t['network_id']])['moon_id'] ?? ''));
            if (preg_match('/^[a-f0-9]{10}$/D', $moon)) { $moons[$moon] = true; }
        }
        // 出口所在网络的 Moon（v7 起代理自动加入；旧代理按格式过滤，会忽略这些行）
        foreach (array_keys($moons) as $moon) { echo 'moon ', $moon, "\n"; }
        exit;
    }

    /**
     * 服务器互为中转：GET 返回本机要做的转发和本机 Moon 应写的入口（纯文本），
     * POST moon=<base64> 上传按入口重签后的 Moon。
     */
    public function relays() {
        $serverId = (int) ($_GET['server_id'] ?? $_POST['server_id'] ?? 0);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        if (!ServerMetrics::authenticate($this->db, $serverId, $_SERVER['HTTP_X_AGENT_KEY'] ?? '')) {
            http_response_code(403);
            echo "denied\n";
            exit;
        }
        if ($_SERVER['REQUEST_METHOD'] === 'POST') {
            if (!ServerRelay::storeMoon($this->db, $serverId, $_POST['moon'] ?? '')) {
                http_response_code(422);
                echo "invalid moon\n";
                exit;
            }
            echo "ok\n";
            exit;
        }
        echo implode("\n", ServerRelay::tasksFor($this->db, $serverId)), "\n";
        exit;
    }

    /** POST /api/server-agent/exit-ready 一键添加的出口服务器拿到 ZeroTier IP 后，设为出口。 */
    public function exitReady() {
        $serverId = (int) ($_POST['server_id'] ?? 0);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        if (!ServerMetrics::authenticate($this->db, $serverId, $_SERVER['HTTP_X_AGENT_KEY'] ?? '')) {
            http_response_code(403);
            echo json_encode(['ok' => false, 'error' => '密钥无效'], JSON_UNESCAPED_UNICODE);
            exit;
        }
        try {
            $exits = (new NetworkExitService($this->db))->exitServerReady($serverId);
            echo json_encode(['ok' => true, 'exits' => $exits], JSON_UNESCAPED_UNICODE);
        } catch (\App\Helpers\DesktopApiException $e) {
            http_response_code($e->httpStatus);
            echo json_encode(['ok' => false, 'error' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        } catch (\Throwable $e) {
            http_response_code(503);
            echo json_encode(['ok' => false, 'error' => $e->getMessage()], JSON_UNESCAPED_UNICODE);
        }
        exit;
    }
}
