<?php
// 后台顶栏全局搜索：用户、网络、成员、服务器、协助端令牌、卡密批次。
// 只按名称/ID/备注找，不搜卡密和令牌明文。
require_once DB_DIR . '/Connection.php';

class AdminSearchController {
    const PER_GROUP = 10;

    private $db;

    public function __construct() {
        $this->db = Connection::getInstance();
    }

    public function index() {
        $q = trim((string) ($_GET['q'] ?? ''));
        if (function_exists('mb_substr')) {
            $q = mb_substr($q, 0, 60);
        }
        $groups = [];
        $total = 0;
        if ($q !== '') {
            $like = '%' . str_replace(['\\', '%', '_'], ['\\\\', '\\%', '\\_'], $q) . '%';
            $groups = [
                'users' => $this->safe(
                    'SELECT id, username, name, role, zerotier_id FROM users
                     WHERE username LIKE ? OR name LIKE ? OR zerotier_id LIKE ? ORDER BY id DESC LIMIT ' . self::PER_GROUP,
                    [$like, $like, $like]
                ),
                'networks' => $this->safe(
                    'SELECT n.id, n.name, n.network_id, n.lifecycle_status, u.username FROM networks n
                     LEFT JOIN users u ON u.id = n.user_id
                     WHERE n.name LIKE ? OR n.network_id LIKE ? ORDER BY n.id DESC LIMIT ' . self::PER_GROUP,
                    [$like, $like]
                ),
                'members' => $this->safe(
                    'SELECT m.member_id, m.member_name, m.authorization_status, n.id AS network_db_id, n.name AS network_name
                     FROM network_members m JOIN networks n ON n.network_id = m.network_id
                     WHERE m.member_id LIKE ? OR m.member_name LIKE ? ORDER BY m.id DESC LIMIT ' . self::PER_GROUP,
                    [$like, $like]
                ),
                'servers' => $this->safe(
                    'SELECT id, name, ip, port, status FROM servers
                     WHERE name LIKE ? OR ip LIKE ? ORDER BY id DESC LIMIT ' . self::PER_GROUP,
                    [$like, $like]
                ),
                'tokens' => $this->safe(
                    'SELECT t.id, t.name, t.status, t.network_id, n.name AS network_name FROM assist_tokens t
                     LEFT JOIN networks n ON n.network_id = t.network_id
                     WHERE t.name LIKE ? ORDER BY t.id DESC LIMIT ' . self::PER_GROUP,
                    [$like]
                ),
                'codes' => $this->safe(
                    'SELECT batch_id, note, amount, COUNT(*) AS cnt, SUM(status = \'unused\') AS unused FROM recharge_codes
                     WHERE note LIKE ? OR batch_id LIKE ? GROUP BY batch_id, note, amount ORDER BY MAX(id) DESC LIMIT ' . self::PER_GROUP,
                    [$like, $like]
                ),
            ];
            foreach ($groups as $rows) {
                $total += count($rows);
            }
        }
        $adminSearchQ = $q;
        include APP_DIR . '/modules/admin/views/admin/search.php';
    }

    /** 某张表或字段不存在时这一组按空处理，不让整页报错。 */
    private function safe($sql, array $params) {
        try {
            return $this->db->fetchAll($sql, $params) ?: [];
        } catch (\Throwable $e) {
            return [];
        }
    }
}
