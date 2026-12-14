<?php
// 协助端只读接口：IP → 人员名称。带令牌，公开路由（无会话）。
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/modules/assist/services/MemberIpNameService.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\AssistToken;
use App\Helpers\ZeroTierApi;
use App\Services\MemberIpNameService;

class AssistApiController {
    private $db;

    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    public function ipNames($nwid) {
        if (!AssistToken::assertRateLimit()) {
            $this->json(429, ['success' => false, 'message' => '请求过于频繁，请稍后再试']);
        }

        $nwid = strtolower(trim((string) $nwid));
        if (!preg_match('/^[0-9a-f]{16}$/', $nwid)) {
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        $token = AssistToken::findUsable($this->db, $this->readToken(), $nwid);
        if (!$token) {
            Security::log('协助端接口拒绝：令牌无效或网络不匹配 nwid=' . $nwid);
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        $includeDevices = ($_GET['device_names'] ?? '') === '1';
        try {
            $service = new MemberIpNameService($this->db);
            $maps = $service->nameMaps($nwid, $includeDevices);
            $map = $maps['ip_names'];
        } catch (Exception $e) {
            Security::log('协助端接口失败: ' . $e->getMessage(), 'error');
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        AssistToken::touch($this->db, (int) $token['id']);
        $response = [
            'success' => true,
            'network_id' => $nwid,
            'generated_at' => date('c'),
            'count' => count($map),
            'ip_names' => $map ?: new stdClass(),
        ];
        if ($includeDevices) {
            $response['device_names'] = (object) $maps['device_names'];
        }
        $this->json(200, $response);
    }

    /**
     * 协助端一键加入网络后的成员登记：只写人员名称，不做授权。
     * 管理员在成员页看到带名字的待授权成员，点一下即可放行。
     */
    public function enroll($nwid) {
        if (!AssistToken::assertRateLimit('enroll')) {
            $this->json(429, ['success' => false, 'message' => '请求过于频繁，请稍后再试']);
        }

        $nwid = strtolower(trim((string) $nwid));
        if (!preg_match('/^[0-9a-f]{16}$/', $nwid)) {
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        $token = AssistToken::findUsable($this->db, $this->readToken(), $nwid);
        if (!$token) {
            Security::log('协助端登记拒绝：令牌无效或网络不匹配 nwid=' . $nwid);
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        $body = json_decode((string) file_get_contents('php://input'), true);
        if (!is_array($body)) {
            $body = $_POST;
        }
        $nodeId = strtolower(trim((string) ($body['node_id'] ?? '')));
        if (!preg_match('/^[0-9a-f]{10}$/', $nodeId)) {
            $this->json(400, ['success' => false, 'message' => '节点 ID 格式不正确']);
        }
        $name = preg_replace('/[\x00-\x1f\x7f]+/u', '', (string) ($body['name'] ?? ''));
        $name = mb_substr(trim($name), 0, 50);
        if ($name === '') {
            $this->json(400, ['success' => false, 'message' => '请填写使用人名称']);
        }

        $network = $this->db->fetchOne(
            'SELECT api_url, api_key FROM networks WHERE network_id = ?',
            [$nwid]
        );
        if (!$network) {
            $this->json(403, ['success' => false, 'message' => '拒绝访问']);
        }

        // 只允许登记真正加入过该网络的节点，避免拿令牌批量写脏数据
        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
        if (!$api->validateNodeId($nwid, $nodeId)) {
            $this->json(409, [
                'success' => false,
                'code' => 'not_joined',
                'message' => '控制器还没看到该节点，请稍等几秒后重试',
            ]);
        }

        $authorized = false;
        foreach ((array) $api->getMembers($nwid) as $member) {
            if (is_array($member) && strtolower((string) ($member['nodeId'] ?? '')) === $nodeId) {
                $authorized = !empty($member['authorized']);
                break;
            }
        }

        try {
            $existing = $this->db->fetchOne(
                'SELECT id, member_name FROM network_members WHERE network_id = ? AND member_id = ?',
                [$nwid, $nodeId]
            );
            if (!$existing) {
                $this->db->execute(
                    'INSERT INTO network_members (network_id, member_id, member_name) VALUES (?, ?, ?)',
                    [$nwid, $nodeId, $name]
                );
                $saved = true;
            } elseif (trim((string) $existing['member_name']) === '') {
                $this->db->execute(
                    'UPDATE network_members SET member_name = ? WHERE id = ?',
                    [$name, (int) $existing['id']]
                );
                $saved = true;
            } else {
                // 已有名称就不覆盖，防止协助端误改管理员登记好的信息
                $name = trim((string) $existing['member_name']);
                $saved = false;
            }
        } catch (Exception $e) {
            Security::log('协助端登记写库失败: ' . $e->getMessage(), 'error');
            $this->json(500, ['success' => false, 'message' => '登记失败，请稍后重试']);
        }

        Security::log(sprintf(
            '协助端登记成员 nwid=%s node=%s name=%s 写入=%s',
            $nwid,
            $nodeId,
            $name,
            $saved ? '是' : '否（已有名称）'
        ));
        AssistToken::touch($this->db, (int) $token['id']);
        $this->json(200, [
            'success' => true,
            'network_id' => $nwid,
            'node_id' => $nodeId,
            'name' => $name,
            'name_saved' => $saved,
            'authorized' => $authorized,
            'message' => $authorized ? '该节点已获授权' : '已登记，等待管理员授权',
        ]);
    }

    private function readToken() {
        $header = (string) ($_SERVER['HTTP_AUTHORIZATION'] ?? '');
        if ($header === '' && function_exists('apache_request_headers')) {
            $headers = array_change_key_case((array) apache_request_headers(), CASE_LOWER);
            $header = (string) ($headers['authorization'] ?? '');
        }
        if (preg_match('/^\s*Bearer\s+(\S+)\s*$/i', $header, $m)) {
            return $m[1];
        }
        return (string) ($_GET['k'] ?? '');
    }

    private function json($status, array $payload) {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
