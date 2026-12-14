<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
require_once APP_DIR . '/modules/mesh/services/MeshEnrollService.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\ServerEnroll;
use App\Services\NetworkExitService;
use App\Services\MeshEnrollService;
use App\Helpers\DesktopApiException;

class EnrollServerController {
    private $db;

    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    public function installScript() {
        if (!ServerEnroll::assertRateLimit('install-script')) {
            $this->plain(429, "echo '请求过于频繁，请稍后再试'\nexit 1\n");
        }

        $k = trim((string) ($_GET['k'] ?? ''));
        $token = ServerEnroll::findUsableToken($this->db, $k);
        if (!$token) {
            Security::log('一键安装脚本拒绝：密钥无效或已过期');
            $this->plain(403, "echo '接入密钥无效、已使用或已过期，请回面板重新生成命令'\nexit 1\n");
        }

        $token['plain_k'] = $k;
        $script = ServerEnroll::buildInstallScript($this->db, $token);
        Security::log('下发一键安装脚本 enroll_id=' . (int) $token['id']);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo $script;
        exit;
    }

    public function enroll() {
        if (!ServerEnroll::assertRateLimit('enroll-server')) {
            $this->json(429, ['ok' => false, 'error' => '请求过于频繁，请稍后再试']);
        }

        $result = ServerEnroll::enroll($this->db, [
            'k' => $_POST['k'] ?? '',
            'name' => $_POST['name'] ?? '',
            'ip' => $_POST['ip'] ?? '',
            'port' => $_POST['port'] ?? 9993,
            'api_token' => $_POST['api_token'] ?? '',
            'hostname' => $_POST['hostname'] ?? '',
            'node_id' => $_POST['node_id'] ?? '',
        ]);

        $this->json((int) ($result['http'] ?? 400), $result);
    }

    /** GET /install-exit.sh?k=… 出口服务器一键添加脚本（网络详情里生成的命令拉取）。 */
    public function installExitScript() {
        if (!ServerEnroll::assertRateLimit('install-exit')) {
            $this->plain(429, "echo '请求过于频繁，请稍后再试'\nexit 1\n");
        }
        $k = trim((string) ($_GET['k'] ?? ''));
        $token = (new NetworkExitService($this->db))->enrollToken($k);
        if (!$token) {
            $this->plain(403, "echo '命令无效、已使用或已过期，请回网站网络详情重新生成'\nexit 1\n");
        }
        Security::log('下发出口服务器安装脚本 enroll_id=' . (int) $token['id']);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo ServerEnroll::buildExitInstallScript($this->db, $k, $token['zt_network'], $token['name'], (string) ($token['zt_moon'] ?? ''));
        exit;
    }

    /** POST /api/exit-enroll {k, node_id, ip, hostname} 出口服务器回填：授权、命名、发监控密钥。 */
    public function enrollExit() {
        if (!ServerEnroll::assertRateLimit('enroll-exit')) {
            $this->json(429, ['ok' => false, 'error' => '请求过于频繁，请稍后再试']);
        }
        try {
            $r = (new NetworkExitService($this->db))->enrollServer(
                $_POST['k'] ?? '', $_POST['node_id'] ?? '', $_POST['ip'] ?? '', trim((string) ($_POST['hostname'] ?? ''))
            );
            Security::log('出口服务器一键添加完成 server_id=' . $r['server_id'] . ' 名称=' . $r['name']);
            $this->json(200, ['ok' => true] + $r);
        } catch (DesktopApiException $e) {
            $this->json($e->httpStatus, ['ok' => false, 'error' => $e->getMessage()]);
        } catch (\Throwable $e) {
            Security::log('出口服务器一键添加失败: ' . $e->getMessage(), 'error');
            $this->json(503, ['ok' => false, 'error' => '面板处理失败：' . $e->getMessage()]);
        }
    }

    /** GET /install-xtmesh.sh?k=… XT组网助手 Linux 版一键安装脚本（网络详情「添加 Linux 设备」生成）。 */
    public function installMeshScript() {
        if (!ServerEnroll::assertRateLimit('install-xtmesh')) {
            $this->plain(429, "echo '请求过于频繁，请稍后再试'\nexit 1\n");
        }
        $k = trim((string) ($_GET['k'] ?? ''));
        $service = new MeshEnrollService($this->db);
        $token = $service->token($k);
        if (!$token) {
            $this->plain(403, "echo '命令无效、已使用或已过期，请回网站网络详情重新生成'\nexit 1\n");
        }
        Security::log('下发 XT组网助手 Linux 安装脚本 enroll_id=' . (int) $token['id']);
        header('Content-Type: text/plain; charset=utf-8');
        header('Cache-Control: no-store');
        echo $service->installScript($k, $token);
        exit;
    }

    /** POST /api/mesh-enroll {k, node_id, hostname}：xtmesh enroll 回填，返回桌面令牌（桌面接口格式 ok/data）。 */
    public function enrollMesh() {
        if (!ServerEnroll::assertRateLimit('enroll-xtmesh')) {
            $this->json(429, ['ok' => false, 'code' => 'RATE_LIMIT', 'message' => '请求过于频繁，请稍后再试']);
        }
        $body = json_decode((string) file_get_contents('php://input'), true);
        $body = is_array($body) ? $body : $_POST;
        try {
            $r = (new MeshEnrollService($this->db))->enroll((string) ($body['k'] ?? ''), (string) ($body['node_id'] ?? ''), trim((string) ($body['hostname'] ?? '')));
            Security::log('XT组网助手 Linux 登记完成：' . $r['name'] . ' 网络=' . $r['network_id']);
            $this->json(200, ['ok' => true, 'data' => $r]);
        } catch (DesktopApiException $e) {
            $this->json($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (\Throwable $e) {
            Security::log('XT组网助手 Linux 登记失败: ' . $e->getMessage(), 'error');
            $this->json(503, ['ok' => false, 'code' => 'FAILED', 'message' => '登记失败：' . $e->getMessage()]);
        }
    }

    private function plain($status, $body) {
        http_response_code((int) $status);
        header('Content-Type: text/plain; charset=utf-8');
        echo $body;
        exit;
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
