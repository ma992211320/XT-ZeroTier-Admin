<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
require_once APP_DIR . '/modules/mesh/services/MeshEnrollService.php';
use App\Services\NetworkExitService;
use App\Services\MeshEnrollService;
use App\Helpers\DesktopApiException as ExitFault;
use App\Helpers\Security;

/** 网络详情成员列表里的「设为出口」「走出口」操作，返回 JSON。 */
class NetworkExitController {
    private $db;
    private $service;

    public function __construct() {
        $this->db = Connection::getInstance();
        $this->service = new NetworkExitService($this->db);
    }

    private function json($data, $status = 200) {
        http_response_code($status);
        header('Content-Type: application/json; charset=UTF-8');
        header('Cache-Control: no-store');
        echo json_encode($data, JSON_UNESCAPED_UNICODE);
        exit;
    }

    private function run(callable $fn) {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new ExitFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            $this->json(['ok' => true, 'data' => $fn()]);
        } catch (ExitFault $e) {
            $this->json(['ok' => false, 'message' => $e->getMessage()], $e->httpStatus);
        } catch (\Throwable $e) {
            Security::log('出口转发操作失败: ' . $e->getMessage(), 'error');
            $this->json(['ok' => false, 'message' => '操作失败，请稍后重试'], 503);
        }
    }

    private function isAdmin() {
        return ($_SESSION['user']['role'] ?? '') === 'admin';
    }

    /** 管理员可看所有网络；其他人只能操作自己创建或被加入的网络。 */
    private function network() {
        $id = (int) ($_POST['network_id'] ?? 0);
        $uid = (int) ($_SESSION['user']['id'] ?? 0);
        $network = $this->isAdmin()
            ? $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$id])
            : $this->db->fetchOne('SELECT n.* FROM networks n LEFT JOIN network_users nu ON n.id = nu.network_id
                WHERE n.id = ? AND (n.user_id = ? OR nu.user_id = ?) GROUP BY n.id', [$id, $uid, $uid]);
        if (!$network) { throw new ExitFault('NOT_FOUND', '网络不存在或无权限', 403); }
        if ((empty($network['api_key']) || empty($network['api_url'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [$network['server_id']]);
            if ($server) {
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        return $network;
    }

    public function mark() {
        $this->run(function () {
            if (!$this->isAdmin()) { throw new ExitFault('FORBIDDEN', '只有管理员可以设置出口', 403); }
            $network = $this->network();
            $member = $_POST['member_id'] ?? '';
            if (($_POST['enabled'] ?? '') === '1') {
                $id = $this->service->markExit($network, $member);
                Security::log('设为出口: 网络=' . $network['network_id'] . ', 成员=' . $member, 'info');
                return ['exit_id' => $id];
            }
            $this->service->unmarkExit($network, $member);
            Security::log('取消出口: 网络=' . $network['network_id'] . ', 成员=' . $member, 'info');
            return ['exit_id' => null];
        });
    }

    public function choose() {
        $this->run(function () {
            $network = $this->network();
            $raw = (string) ($_POST['exit_id'] ?? '');
            $exitId = $raw === '' || $raw === '0' ? null : (int) $raw;
            $member = $_POST['member_id'] ?? '';
            $id = $this->service->choose($network, $member, $exitId);
            Security::log('选择出口: 网络=' . $network['network_id'] . ', 成员=' . $member . ', 出口=' . ($id ?? '直连'), 'info');
            return ['exit_id' => $id];
        });
    }

    /** 网络详情「添加出口服务器」：生成一键命令。 */
    public function enroll() {
        $this->run(function () {
            if (!$this->isAdmin()) { throw new ExitFault('FORBIDDEN', '只有管理员可以添加出口服务器', 403); }
            $network = $this->network();
            $r = $this->service->createEnroll($network, $_POST['name'] ?? '', (int) ($_SESSION['user']['id'] ?? 0));
            Security::log('生成出口服务器添加命令: 网络=' . $network['network_id'] . ', 名称=' . $r['name'], 'info');
            return $r;
        });
    }

    /** 弹窗轮询命令执行进度。 */
    public function enrollStatus() {
        $this->run(function () {
            if (!$this->isAdmin()) { throw new ExitFault('FORBIDDEN', '只有管理员可以添加出口服务器', 403); }
            $network = $this->network();
            return $this->service->enrollStatus((int) ($_POST['enroll_id'] ?? 0), (int) $network['id']);
        });
    }

    /** 网络详情「添加 Linux 设备」：生成 XT组网助手 Linux 版一键安装命令。 */
    public function linuxEnroll() {
        $this->run(function () {
            if (!$this->isAdmin()) { throw new ExitFault('FORBIDDEN', '只有管理员可以添加 Linux 设备', 403); }
            $network = $this->network();
            $r = (new MeshEnrollService($this->db))->create($network, $_POST['name'] ?? '', (int) ($_SESSION['user']['id'] ?? 0));
            Security::log('生成 Linux 设备添加命令: 网络=' . $network['network_id'] . ', 名称=' . $r['name'], 'info');
            return $r;
        });
    }

    public function linuxEnrollStatus() {
        $this->run(function () {
            if (!$this->isAdmin()) { throw new ExitFault('FORBIDDEN', '只有管理员可以添加 Linux 设备', 403); }
            $network = $this->network();
            return (new MeshEnrollService($this->db))->status((int) ($_POST['enroll_id'] ?? 0), (int) $network['id']);
        });
    }

    /** 给已选出口的设备设分流方式（'' 跟随设备 / global / smart / list）。 */
    public function mode() {
        $this->run(function () {
            $network = $this->network();
            $items = preg_split('/[\s,，;；]+/u', (string) ($_POST['items'] ?? ''), -1, PREG_SPLIT_NO_EMPTY) ?: [];
            $this->service->setMode($network, $_POST['member_id'] ?? '', (string) ($_POST['mode'] ?? ''), $items);
            Security::log('设分流方式: 网络=' . $network['network_id'] . ', 成员=' . ($_POST['member_id'] ?? '') . ', 方式=' . ($_POST['mode'] ?? ''), 'info');
            return ['mode' => (string) ($_POST['mode'] ?? '')];
        });
    }
}
