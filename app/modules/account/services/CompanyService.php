<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
require_once APP_DIR . '/modules/network/helpers/NetworkSeatLimit.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\NetworkLifecycle;
use App\Helpers\NetworkSeatLimit;
use App\Helpers\Security;
use App\Helpers\UserHierarchy;
use App\Helpers\ZeroTierApi;

/**
 * 企业账号与员工：
 * - 注册时选「企业账号」的用户有邀请链接，员工经链接注册后 parent_id 指向企业。
 * - 企业指定一个「打印网络」（自己名下的 ZeroTier 网络）。员工在 XT远程打印收费版用户端登录后，
 *   用户端检查本机是否在这个网络里，不在就装 ZeroTier、加入，平台按员工填的姓名授权；
 *   每个员工只保留最新一台电脑的授权，换电脑后旧电脑自动取消授权。
 * - 员工能直接看到并添加企业服务端共享的收费打印机（服务端开共享时把地址、端口、口令报给平台）。打印费仍从员工余额扣。
 */
class CompanyService
{
    private $db;
    private static $ensured = false;

    public function __construct($db)
    {
        $this->db = $db;
    }

    public function ensure()
    {
        if (self::$ensured) {
            return;
        }
        \App\Helpers\Schema::once($this->db, 'company', [__FILE__], function () {
            $this->createTables();
        });
        self::$ensured = true;
    }

    private function createTables()
    {
        $this->db->execute("CREATE TABLE IF NOT EXISTS company_settings (
            user_id INT PRIMARY KEY,
            print_network_id INT DEFAULT NULL,
            updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        $this->db->execute("CREATE TABLE IF NOT EXISTS company_print_members (
            company_id INT NOT NULL,
            user_id INT NOT NULL,
            node_id VARCHAR(10) NOT NULL,
            member_name VARCHAR(60) NOT NULL DEFAULT '',
            network_id VARCHAR(16) NOT NULL,
            updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            PRIMARY KEY (company_id, user_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    public static function isCompany($user)
    {
        return is_array($user) && ($user['role'] ?? '') === 'user' && ($user['account_type'] ?? '') === 'company';
    }

    /** 用户所属企业：自己是企业就是自己，员工是上级企业；都不是返回 null。 */
    public function companyOf($userId)
    {
        $u = $this->db->fetchOne('SELECT id, username, email, role, account_type, company_name, parent_id FROM users WHERE id = ?', [(int) $userId]);
        if (!$u) {
            return null;
        }
        if (self::isCompany($u)) {
            return $u;
        }
        if (!empty($u['parent_id'])) {
            $p = $this->db->fetchOne('SELECT id, username, email, role, account_type, company_name, parent_id FROM users WHERE id = ?', [(int) $u['parent_id']]);
            if ($p && self::isCompany($p)) {
                return $p;
            }
        }
        return null;
    }

    public static function companyName(array $company)
    {
        return trim((string) ($company['company_name'] ?? '')) !== '' ? $company['company_name'] : $company['username'];
    }

    /** 企业邀请码（没有就生成）。 */
    public function inviteCode($companyId)
    {
        UserHierarchy::ensureSchema($this->db);
        $u = $this->db->fetchOne('SELECT invite_code FROM users WHERE id = ?', [(int) $companyId]);
        if (!empty($u['invite_code'])) {
            return $u['invite_code'];
        }
        $code = UserHierarchy::generateInviteCode($this->db);
        $this->db->execute('UPDATE users SET invite_code = ?, updated_at = NOW() WHERE id = ?', [$code, (int) $companyId]);
        return $code;
    }

    /** 企业名下（自己开的或分配给它的）未注销的网络。 */
    public function networks($companyId)
    {
        return $this->db->fetchAll(
            "SELECT DISTINCT n.* FROM networks n LEFT JOIN network_users nu ON nu.network_id = n.id
             WHERE (n.user_id = ? OR nu.user_id = ?) AND (n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted')
             ORDER BY n.id",
            [(int) $companyId, (int) $companyId]
        ) ?: [];
    }

    /** 打印网络：企业指定的；没指定且名下只有一个网络时用那个。 */
    public function printNetwork($companyId)
    {
        $this->ensure();
        $nets = $this->networks($companyId);
        $s = $this->db->fetchOne('SELECT print_network_id FROM company_settings WHERE user_id = ?', [(int) $companyId]);
        foreach ($nets as $n) {
            if ($s && (int) $s['print_network_id'] === (int) $n['id']) {
                return $n;
            }
        }
        return count($nets) === 1 ? $nets[0] : null;
    }

    public function setPrintNetwork($companyId, $networkDbId)
    {
        $this->ensure();
        $networkDbId = (int) $networkDbId;
        if ($networkDbId > 0 && !in_array($networkDbId, array_map('intval', array_column($this->networks($companyId), 'id')), true)) {
            throw new Fault('INVALID_INPUT', '只能选自己名下的网络');
        }
        $this->db->execute('INSERT INTO company_settings (user_id, print_network_id) VALUES (?, ?) ON DUPLICATE KEY UPDATE print_network_id = VALUES(print_network_id), updated_at = NOW()',
            [(int) $companyId, $networkDbId > 0 ? $networkDbId : null]);
    }

    /** 企业员工列表，带打印网络里登记的电脑。 */
    public function members($companyId)
    {
        $this->ensure();
        return $this->db->fetchAll(
            "SELECT u.id, u.username, u.email, u.name, u.created_at, u.last_login_at, m.node_id, m.member_name, m.updated_at AS joined_at
             FROM users u LEFT JOIN company_print_members m ON m.company_id = ? AND m.user_id = u.id
             WHERE u.parent_id = ? AND u.role = 'user' ORDER BY u.id",
            [(int) $companyId, (int) $companyId]
        ) ?: [];
    }

    /**
     * 用户端的企业视图：企业、打印网络、本账号在网络里登记的电脑、企业服务端共享的打印机。
     */
    public function clientView($userId)
    {
        $this->ensure();
        $c = $this->companyOf($userId);
        if (!$c) {
            return ['company' => null];
        }
        $net = $this->printNetwork((int) $c['id']);
        $m = $this->db->fetchOne('SELECT node_id, member_name, network_id FROM company_print_members WHERE company_id = ? AND user_id = ?', [(int) $c['id'], (int) $userId]);
        $user = $this->db->fetchOne('SELECT username, name FROM users WHERE id = ?', [(int) $userId]);
        $authorized = false;
        if ($net && $m && $m['network_id'] === $net['network_id']) {
            $row = $this->db->fetchOne('SELECT authorization_status FROM network_members WHERE network_id = ? AND member_id = ?', [$net['network_id'], $m['node_id']]);
            $authorized = $row && (int) $row['authorization_status'] === 1;
        }
        return [
            'company' => ['id' => (int) $c['id'], 'name' => self::companyName($c), 'self' => (int) $c['id'] === (int) $userId],
            'network' => $net ? ['network_id' => $net['network_id'], 'name' => $net['name']] : null,
            'member' => $m && $net && $m['network_id'] === $net['network_id'] ? ['node_id' => $m['node_id'], 'name' => $m['member_name'], 'authorized' => $authorized] : null,
            'suggest_name' => trim((string) ($m['member_name'] ?? '')) !== '' ? $m['member_name'] : (trim((string) ($user['name'] ?? '')) !== '' ? $user['name'] : ($user['username'] ?? '')),
            'printers' => $this->printers((int) $c['id']),
        ];
    }

    /** 企业服务端共享中的收费打印机（服务端新版开共享时报了地址的才有）。 */
    public function printers($companyId)
    {
        try {
            $rows = $this->db->fetchAll('SELECT id, printer_name, unit_cents, host_name, host_addrs, host_port, host_key FROM print_printers WHERE owner_id = ? AND active = 1 ORDER BY printer_name', [(int) $companyId]) ?: [];
        } catch (\Throwable $e) {
            return [];
        }
        $out = [];
        foreach ($rows as $r) {
            $addrs = json_decode((string) $r['host_addrs'], true);
            if (!is_array($addrs) || !$addrs) {
                continue;
            }
            $out[] = ['id' => $r['id'], 'printer_name' => $r['printer_name'], 'unit_price' => number_format($r['unit_cents'] / 100, 2, '.', ''),
                'host_name' => (string) $r['host_name'], 'addrs' => array_values($addrs), 'port' => (int) $r['host_port'], 'key' => (string) $r['host_key']];
        }
        return $out;
    }

    /**
     * 用户端把本机加入打印网络后登记：按姓名授权本机，取消本账号旧电脑的授权（每人只留最新一台）。
     * 本机刚加入、控制器还没看到时返回 authorized=false，用户端过几秒再调一次（或由定时补授权完成）。
     */
    public function join($userId, $nodeId, $name)
    {
        $this->ensure();
        $c = $this->companyOf($userId);
        if (!$c) {
            throw new Fault('NOT_COMPANY_MEMBER', '本账号不属于任何企业，请用企业发的邀请链接注册');
        }
        $net = $this->printNetwork((int) $c['id']);
        if (!$net) {
            throw new Fault('NO_PRINT_NETWORK', '企业还没有指定打印网络，请联系企业管理员在网站「企业成员」里设置');
        }
        $nodeId = strtolower(trim((string) $nodeId));
        if (!preg_match('/^[0-9a-f]{10}$/', $nodeId)) {
            throw new Fault('INVALID_INPUT', '本机 ZeroTier 地址无效');
        }
        $name = mb_substr(trim(preg_replace('/\s+/u', ' ', (string) $name)), 0, 30);
        if ($name === '') {
            throw new Fault('INVALID_INPUT', '请填写姓名');
        }
        $nwid = $net['network_id'];
        $prev = $this->db->fetchOne('SELECT node_id, network_id FROM company_print_members WHERE company_id = ? AND user_id = ?', [(int) $c['id'], (int) $userId]);
        // 换了网络或换了电脑：旧电脑取消授权
        if ($prev && ($prev['node_id'] !== $nodeId || $prev['network_id'] !== $nwid)) {
            $this->revoke($prev['network_id'], $prev['node_id']);
        }
        NetworkSeatLimit::assertCanAuthorize($this->db, $net, $nodeId);
        $expiry = !empty($net['expiry_date']) ? $net['expiry_date'] : date('Y-m-d H:i:s', time() + 10 * 365 * 86400);
        $member = mb_substr($name . '（' . self::companyName($c) . '员工）', 0, 60);
        $row = $this->db->fetchOne('SELECT id FROM network_members WHERE network_id = ? AND member_id = ?', [$nwid, $nodeId]);
        if ($row) {
            $this->db->execute('UPDATE network_members SET member_name = ?, expiry_at = ?, updated_at = NOW() WHERE id = ?', [$member, $expiry, (int) $row['id']]);
        } else {
            $this->db->execute('INSERT INTO network_members (network_id, member_id, member_name, expiry_at, authorization_status, created_at, updated_at) VALUES (?, ?, ?, ?, 0, NOW(), NOW())',
                [$nwid, $nodeId, $member, $expiry]);
        }
        $this->db->execute('INSERT INTO company_print_members (company_id, user_id, node_id, member_name, network_id) VALUES (?, ?, ?, ?, ?)
            ON DUPLICATE KEY UPDATE node_id = VALUES(node_id), member_name = VALUES(member_name), network_id = VALUES(network_id), updated_at = NOW()',
            [(int) $c['id'], (int) $userId, $nodeId, $name, $nwid]);
        $ok = $this->authorizeNow($net, $nodeId, $expiry, $member);
        if (!$prev || $prev['node_id'] !== $nodeId) {
            Security::log('企业员工加入打印网络: company=' . $c['id'] . ' user=' . $userId . ' node=' . $nodeId . ' net=' . $nwid . ($prev ? ' 旧电脑=' . $prev['node_id'] : ''));
        }
        return ['authorized' => $ok, 'network_id' => $nwid, 'node_id' => $nodeId, 'name' => $name];
    }

    /** 企业在网站上移除员工的电脑（取消授权）。 */
    public function removeMember($companyId, $userId)
    {
        $this->ensure();
        $m = $this->db->fetchOne('SELECT node_id, network_id FROM company_print_members WHERE company_id = ? AND user_id = ?', [(int) $companyId, (int) $userId]);
        if (!$m) {
            throw new Fault('NOT_FOUND', '这位员工还没有登记电脑');
        }
        $this->revoke($m['network_id'], $m['node_id']);
        $this->db->execute('DELETE FROM company_print_members WHERE company_id = ? AND user_id = ?', [(int) $companyId, (int) $userId]);
    }

    protected function authorizeNow(array $net, $nodeId, $expiry, $memberName)
    {
        try {
            $api = $this->api($net);
            if (!$api) {
                return false;
            }
            $m = $api->getMemberFresh($net['network_id'], $nodeId);
            if (!is_array($m) || empty($m['id'] ?? $m['nodeId'] ?? $m['address'] ?? null)) {
                return false;
            }
            $api->authorizeMember($net['network_id'], $nodeId, true, date('c', strtotime($expiry)));
            try {
                $api->setMemberName($net['network_id'], $nodeId, $memberName);
            } catch (\Throwable $e) {
            }
            $this->db->execute('UPDATE network_members SET authorization_status = 1, authorized_at = NOW(), updated_at = NOW() WHERE network_id = ? AND member_id = ?', [$net['network_id'], $nodeId]);
            return true;
        } catch (\Throwable $e) {
            // 还没入网或控制器暂时不可用：定时补授权会接着做
            return false;
        }
    }

    protected function revoke($nwid, $nodeId)
    {
        $this->db->execute('UPDATE network_members SET authorization_status = 0, expiry_at = NOW(), updated_at = NOW() WHERE network_id = ? AND member_id = ?', [$nwid, $nodeId]);
        try {
            $net = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$nwid]);
            $api = $net ? $this->api($net) : null;
            if ($api) {
                $api->deauthorizeMember($nwid, $nodeId);
            }
        } catch (\Throwable $e) {
            Security::log('企业员工旧电脑撤权失败 node=' . $nodeId . ': ' . $e->getMessage(), 'error');
        }
    }

    protected function api(array $net)
    {
        $c = NetworkLifecycle::resolveApiCredentials($this->db, $net);
        return $c ? new ZeroTierApi($c['api_url'], $c['api_key']) : null;
    }
}
