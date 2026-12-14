<?php
// 协助端令牌管理：按网发放、吊销、看使用记录。
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\AssistToken;

class AssistTokenAdminController {
    private $db;

    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    public function index() {
        $this->render();
    }

    public function issue() {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
        }

        $networkId = strtolower(trim((string) ($_POST['network_id'] ?? '')));
        $name = trim((string) ($_POST['name'] ?? ''));

        if (!preg_match('/^[0-9a-f]{16}$/', $networkId)) {
            $this->render(['flashError' => '请选择网络']);
        }
        $network = $this->db->fetchOne('SELECT id, name FROM networks WHERE network_id = ?', [$networkId]);
        if (!$network) {
            $this->render(['flashError' => '该网络不在系统中']);
        }
        if ($name === '') {
            $this->render(['flashError' => '请填写备注（发给谁 / 哪台协助端）']);
        }

        $issued = AssistToken::issue($this->db, $networkId, $name, (int) ($_SESSION['user']['id'] ?? 0));
        Security::log('发放协助端令牌 id=' . $issued['id'] . ' nwid=' . $networkId . ' 备注=' . $name);

        $this->render([
            'issuedPlain' => $issued['plain'],
            'issuedNetworkId' => $networkId,
            'issuedName' => $name,
        ]);
    }

    public function revoke() {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
        }
        $id = (int) ($_POST['id'] ?? 0);
        $row = $this->db->fetchOne('SELECT id, network_id, name FROM assist_tokens WHERE id = ?', [$id]);
        if (!$row) {
            $this->render(['flashError' => '令牌不存在']);
        }
        AssistToken::revoke($this->db, $id);
        Security::log('吊销协助端令牌 id=' . $id . ' nwid=' . $row['network_id']);
        header('Location: /admin/assist-tokens');
        exit;
    }

    private function render(array $extra = []) {
        $tokens = $this->db->fetchAll(
            'SELECT t.*, n.name AS network_name
             FROM assist_tokens t
             LEFT JOIN networks n ON n.network_id = t.network_id
             ORDER BY t.id DESC'
        );
        $networks = $this->db->fetchAll(
            "SELECT network_id, name FROM networks
             WHERE lifecycle_status IS NULL OR lifecycle_status <> 'deleted'
             ORDER BY name"
        );
        $csrfToken = Security::generateCsrfToken();
        extract($extra);
        include APP_DIR . '/modules/assist/views/admin/assist_tokens.php';
        exit;
    }
}
