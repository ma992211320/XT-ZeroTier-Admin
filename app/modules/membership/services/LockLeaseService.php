<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
require_once APP_DIR . '/modules/assist/services/AssistAccessService.php';
require_once APP_DIR . '/modules/membership/services/MembershipService.php';

use App\Helpers\ZeroTierApi;
use App\Helpers\NetworkLifecycle;
use App\Helpers\DesktopApiException;
use App\Helpers\Security;

/**
 * XT网络锁助手的账号租期：使用时间记在账号上，同一时间只授权账号绑定的一台电脑。
 *
 * - 电脑按助手生成的设备身份（device_secret 的哈希）识别，不按 ZeroTier 地址：
 *   一键恢复会卸载 ZeroTier，重装后地址会变，同一台电脑不能因此被当成换电脑。
 * - 第一次使用（账号还没绑定电脑）直接绑定，不扣时间；租期已用完时换电脑也不扣。
 * - 换到另一台电脑扣 3 天：取消旧电脑在网络锁网络里的授权，授权新电脑。剩余不足 3 天不允许换。
 * - 被授权节点的 network_members.expiry_at 跟账号到期时间一致，到期由每小时的到期任务撤权。
 * - 会员（Pro/Ultra）另算，和购买的租期互不影响：自己买的时长没到期时按租期走；否则是会员就按会员规则——
 *   每月第一次用时自动放行，持续等级配置的天数；最多记 3 台电脑，同一时间只授权其中一台，在这几台之间切换不扣时间，
 *   第 4 台要先解绑一台。
 * - 只管 XT网络锁助手：XT远程修复助手的激活码设备（assist_devices）不迁移、不改、不撤权；
 *   员工/管理员节点、手工永久授权的节点也从不改动。
 */
class LockLeaseService
{
    const NETWORK = '1111111111000001';
    const SWITCH_DAYS = 3;

    private $db;

    public function __construct($db)
    {
        $this->db = $db;
        $this->ensureSchema();
    }

    private function ensureSchema()
    {
        \App\Helpers\Schema::once($this->db, 'lock_lease', [__FILE__], function () { $this->createTables(); });
    }

    private function createTables()
    {
        $this->db->execute("CREATE TABLE IF NOT EXISTS lock_leases (
            user_id INT NOT NULL PRIMARY KEY,
            expires_at DATETIME DEFAULT NULL,
            device_hash CHAR(64) DEFAULT NULL,
            node_id CHAR(10) DEFAULT NULL,
            device_name VARCHAR(100) NOT NULL DEFAULT '',
            bound_at DATETIME DEFAULT NULL,
            created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
            KEY idx_device (device_hash)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        $this->db->execute("CREATE TABLE IF NOT EXISTS lock_lease_events (
            id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
            user_id INT NOT NULL,
            action VARCHAR(16) NOT NULL,
            from_node CHAR(10) DEFAULT NULL,
            to_node CHAR(10) DEFAULT NULL,
            device_name VARCHAR(100) NOT NULL DEFAULT '',
            deduct_seconds INT NOT NULL DEFAULT 0,
            expires_at DATETIME DEFAULT NULL,
            created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            KEY idx_user (user_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    // ------------------------------------------------------------------
    // 对外接口
    // ------------------------------------------------------------------

    /**
     * 本机视角的租用状态。账号还没绑定电脑、或租期已用完时，顺手绑定到本机（不扣时间）；
     * 本机重装 ZeroTier 换了地址时，把授权跟到新地址上。
     * $bind=false 只查不改（后台检查用，免得没在用的电脑把已到期的账号抢绑过去）。
     *
     * @return array
     */
    public function view($userId, array $dev, $bind = true)
    {
        $direct = $this->directAccess($userId, $dev);
        if ($direct && $direct['permanent']) {
            return $direct;
        }
        $view = $this->locked($userId, function () use ($userId, $dev, $bind) {
            $lease = $this->lease($userId);
            if ($this->secondsLeft($lease) <= 0 && $this->members()->status($userId)['active']) {
                return $this->memberView($userId, $dev, $bind, false);
            }
            $here = $this->isThisDevice($lease, $dev);
            if (!$bind) {
                return $this->describe($lease, $here);
            }
            if (!$here && $this->canTakeFree($lease, $dev)) {
                $lease = $this->bind($userId, $lease, $dev, 0, 'bind');
                $here = true;
            } elseif ($here) {
                $lease = $this->followNode($userId, $lease, $dev);
            }
            return $this->describe($lease, $here);
        });
        return $this->preferDirect($view, $direct);
    }

    /**
     * 确认后换到本机：扣 3 天，旧电脑撤权，本机授权。
     *
     * @return array
     */
    public function switchHere($userId, array $dev)
    {
        $direct = $this->directAccess($userId, $dev);
        if ($direct && $direct['permanent']) {
            return $direct;
        }
        return $this->locked($userId, function () use ($userId, $dev) {
            $lease = $this->lease($userId);
            if ($this->secondsLeft($lease) <= 0 && $this->members()->status($userId)['active']) {
                return $this->memberView($userId, $dev, true, true);
            }
            if ($this->isThisDevice($lease, $dev)) {
                return $this->describe($this->followNode($userId, $lease, $dev), true);
            }
            if ($this->canTakeFree($lease, $dev)) {
                return $this->describe($this->bind($userId, $lease, $dev, 0, 'bind'), true);
            }
            if ($this->secondsLeft($lease) < self::SWITCH_DAYS * 86400) {
                throw new DesktopApiException('SWITCH_NOT_ENOUGH', '剩余时间不足 ' . self::SWITCH_DAYS . ' 天，不能换电脑，请先续费', 409);
            }
            return $this->describe($this->bind($userId, $lease, $dev, self::SWITCH_DAYS * 86400, 'switch'), true);
        });
    }

    /**
     * 会员解绑一台电脑（网站「我的会员」或助手里操作）。是正在用的那台就撤权。
     */
    public function memberUnbind($userId, $deviceId)
    {
        return $this->locked($userId, function () use ($userId, $deviceId) {
            $node = $this->members()->forgetLockDevice($userId, $deviceId);
            if ($node) {
                $this->revoke($node);
                $this->event($userId, 'm-unbind', $node, null, '', 0, null);
            }
            return true;
        });
    }

    /**
     * 会员开通、续费、到期、取消后调用：正在用的电脑授权到本月时段结束；不再是会员或时段已过就撤权。
     * 自己买的租期还有效时不动（那台电脑按租期授权）。
     */
    public function refreshMembership($userId)
    {
        return $this->locked($userId, function () use ($userId) {
            $ms = $this->members();
            $active = $ms->lockActive($userId);
            $node = $active['lock_active_node'] ?? null;
            if (!$node || $this->secondsLeft($this->lease($userId)) > 0) {
                return;
            }
            $w = $ms->lockWindow($userId, false);
            if ($w && $w['ends_at'] && strtotime($w['ends_at']) > time()) {
                $this->grant($userId, $node, $w['ends_at']);
                return;
            }
            $this->revoke($node);
            $ms->setLockActive($userId, null, null);
        });
    }

    private function members()
    {
        return new MembershipService($this->db);
    }

    /**
     * 会员视角：本月时段（第一次用时开始）、最多 N 台电脑、同一时间一台授权。
     * $switch 为 true 时把授权换到本机（不扣时间）。
     */
    private function memberView($userId, array $dev, $bind, $switch)
    {
        $ms = $this->members();
        $window = $ms->lockWindow($userId, $bind);
        $active = $ms->lockActive($userId);
        $here = $active['lock_active_hash'] !== null && hash_equals((string) $active['lock_active_hash'], $dev['hash']);
        $state = 'ok';
        if ($bind && !$ms->rememberLockDevice($userId, $dev)) {
            $state = 'device_limit';
        } elseif ($bind && $window && $window['ends_at'] && strtotime($window['ends_at']) > time()) {
            if ($here || $active['lock_active_hash'] === null || $switch) {
                $old = $active['lock_active_node'];
                $node = $dev['node'] !== '' ? $dev['node'] : null;
                $ms->setLockActive($userId, $dev['hash'], $node);
                if ($old && $old !== $node) {
                    $this->revoke($old);
                }
                if ($node) {
                    $this->grant($userId, $node, $window['ends_at']);
                }
                if (!$here) {
                    $this->event($userId, $switch ? 'm-switch' : 'm-bind', $old, $node, $dev['name'], 0, $window['ends_at']);
                }
                $here = true;
            }
        } elseif ($window && $window['ends_at'] && strtotime($window['ends_at']) <= time()) {
            $state = 'month_used';
            if ($active['lock_active_node']) {
                $this->revoke($active['lock_active_node']);
                $ms->setLockActive($userId, null, null);
                $here = false;
            }
        }
        return $this->describeMember($userId, $dev, $window, $here, $state);
    }

    private function describeMember($userId, array $dev, $window, $here, $state)
    {
        $ms = $this->members();
        $st = $ms->status($userId);
        $active = $ms->lockActive($userId);
        $devices = [];
        $activeName = '';
        foreach ($ms->lockDevices($userId) as $d) {
            $isActive = $active['lock_active_hash'] !== null && $d['device_hash'] === $active['lock_active_hash'];
            if ($isActive) {
                $activeName = $d['device_name'];
            }
            $devices[] = ['id' => (int) $d['id'], 'name' => $d['device_name'], 'this' => hash_equals($d['device_hash'], $dev['hash']),
                'active' => $isActive, 'last_seen_at' => $d['last_seen_at']];
        }
        $ends = $window['ends_at'] ?? null;
        $left = $this->secondsLeftAt($ends);
        return [
            'bound' => $here ? 'this' : ($active['lock_active_hash'] ? 'other' : 'none'),
            'bound_device_name' => $here ? '' : $activeName,
            'expiry_at' => $ends,
            'seconds_left' => $left,
            'active' => $here && $left > 0 && $state === 'ok',
            'can_switch' => !$here && $left > 0 && $state === 'ok',
            'switch_days' => 0,
            'permanent' => false,
            'source' => 'membership',
            'member' => [
                'tier' => $st['tier'], 'name' => $st['name'], 'expires_at' => $st['expires_at'], 'state' => $state,
                'month_days' => (int) ($window['days'] ?? 0), 'month_started_at' => $window['starts_at'] ?? null,
                'device_limit' => $ms->lockDeviceLimit($userId), 'devices' => $devices,
            ],
        ];
    }

    /**
     * 给账号加时间（余额购买、激活码）。授权跟着账号当前绑定的电脑走。
     *
     * @return array 新的租期行
     */
    public function extend($userId, $seconds, $action)
    {
        return $this->locked($userId, function () use ($userId, $seconds, $action) {
            $lease = $this->lease($userId);
            $base = max(time(), strtotime((string) $lease['expires_at']) ?: 0);
            $expires = date('Y-m-d H:i:s', $base + (int) $seconds);
            $this->db->execute('UPDATE lock_leases SET expires_at = ? WHERE user_id = ?', [$expires, $userId]);
            $lease['expires_at'] = $expires;
            $this->event($userId, $action, null, $lease['node_id'], $lease['device_name'], 0, $expires);
            if (!empty($lease['node_id'])) {
                $this->grant($userId, $lease['node_id'], $expires);
            }
            return $lease;
        });
    }

    /**
     * 账号当前绑定的节点（购买时作为下单节点）。
     */
    public function boundNode($userId)
    {
        $lease = $this->lease($userId);
        return $lease['node_id'] ?: null;
    }

    /**
     * 设备参数校验。node_id 可为空（还没装 ZeroTier），device_secret 必填。
     *
     * @return array{hash:string,node:string,name:string}
     */
    public static function device(array $body)
    {
        $secret = (string) ($body['device_secret'] ?? '');
        if (!preg_match('/^[a-f0-9]{64}$/D', $secret)) {
            throw new DesktopApiException('UPGRADE_REQUIRED', '请把 XT网络锁助手更新到最新版本后再试', 426);
        }
        $node = strtolower(trim((string) ($body['node_id'] ?? $body['member_address'] ?? '')));
        if ($node !== '' && !preg_match('/^[a-f0-9]{10}$/D', $node)) {
            throw new DesktopApiException('INVALID_INPUT', 'ZeroTier 地址必须是 10 位十六进制', 400);
        }
        if ($node !== '' && ZeroTierApi::isControllerNode($node, self::NETWORK)) {
            throw new DesktopApiException('INVALID_DEVICE', '不能绑定控制器节点', 403);
        }
        return [
            'hash' => hash('sha256', $secret),
            'node' => $node,
            'name' => mb_substr(trim((string) ($body['device_name'] ?? '')), 0, 100),
        ];
    }

    // ------------------------------------------------------------------
    // 绑定与授权
    // ------------------------------------------------------------------

    private function isThisDevice(array $lease, array $dev)
    {
        if (!empty($lease['device_hash'])) {
            return hash_equals($lease['device_hash'], $dev['hash']);
        }
        // 旧数据只有节点：同一节点来认领，算同一台电脑
        return !empty($lease['node_id']) && $dev['node'] !== '' && $lease['node_id'] === $dev['node'];
    }

    /** 没绑过电脑，或租期已用完：换到本机不扣时间。 */
    private function canTakeFree(array $lease, array $dev)
    {
        if (empty($lease['device_hash']) && empty($lease['node_id'])) {
            return true;
        }
        return $this->secondsLeft($lease) <= 0;
    }

    private function bind($userId, array $lease, array $dev, $deduct, $action)
    {
        $from = $lease['node_id'] ?: null;
        $expires = $lease['expires_at'];
        if ($deduct > 0) {
            $expires = date('Y-m-d H:i:s', strtotime($expires) - $deduct);
        }
        $node = $dev['node'] !== '' ? $dev['node'] : null;
        $this->db->execute(
            'UPDATE lock_leases SET device_hash = ?, node_id = ?, device_name = ?, bound_at = NOW(), expires_at = ? WHERE user_id = ?',
            [$dev['hash'], $node, $dev['name'], $expires, $userId]
        );
        if ($from && $from !== $node) {
            $this->revoke($from);
        }
        if ($node && $this->secondsLeftAt($expires) > 0) {
            $this->grant($userId, $node, $expires);
        }
        $this->event($userId, $action, $from, $node, $dev['name'], (int) $deduct, $expires);
        Security::log('网络锁换绑: user_id=' . $userId . ' action=' . $action . ' from=' . ($from ?: '-') . ' to=' . ($node ?: '-') . ' deduct=' . $deduct);
        return $this->lease($userId);
    }

    /** 同一台电脑换了 ZeroTier 地址（重装过）：授权跟过去，不扣时间。 */
    private function followNode($userId, array $lease, array $dev)
    {
        $changed = [];
        if (empty($lease['device_hash'])) {
            $changed['device_hash'] = $dev['hash'];
        }
        if ($dev['name'] !== '' && $dev['name'] !== $lease['device_name']) {
            $changed['device_name'] = $dev['name'];
        }
        $old = $lease['node_id'] ?: null;
        $moved = $dev['node'] !== '' && $dev['node'] !== $old;
        if ($moved) {
            $changed['node_id'] = $dev['node'];
        }
        if (!$changed) {
            return $lease;
        }
        $sets = [];
        $args = [];
        foreach ($changed as $k => $v) {
            $sets[] = $k . ' = ?';
            $args[] = $v;
        }
        $args[] = $userId;
        $this->db->execute('UPDATE lock_leases SET ' . implode(', ', $sets) . ' WHERE user_id = ?', $args);
        if ($moved) {
            if ($old) {
                $this->revoke($old);
            }
            if ($this->secondsLeft($lease) > 0) {
                $this->grant($userId, $dev['node'], $lease['expires_at']);
            }
            $this->event($userId, 'node', $old, $dev['node'], $dev['name'], 0, $lease['expires_at']);
        }
        return $this->lease($userId);
    }

    /** 节点授权到账号到期时间；没入网时由定时补授权接着做。 */
    private function grant($userId, $node, $expires)
    {
        if ($this->untouchable($node)) {
            return;
        }
        $row = $this->db->fetchOne('SELECT id, member_name FROM network_members WHERE network_id = ? AND member_id = ?', [self::NETWORK, $node]);
        if ($row) {
            $this->db->execute(
                'UPDATE network_members SET expiry_at = ?, authorization_status = 0, updated_at = NOW() WHERE id = ?',
                [$expires, $row['id']]
            );
        } else {
            $this->db->execute(
                'INSERT INTO network_members (network_id, member_id, member_name, expiry_at, authorization_status, created_at, updated_at)
                 VALUES (?, ?, ?, ?, 0, NOW(), NOW())',
                [self::NETWORK, $node, '网络锁租用-' . $userId, $expires]
            );
        }
        $this->authorizeNow($node, $expires);
    }

    protected function authorizeNow($node, $expires)
    {
        (new PlatformMallService($this->db))->authorizeNodeNow(self::NETWORK, $node, $expires);
    }

    /** 撤销旧电脑的授权。 */
    private function revoke($node)
    {
        if ($this->untouchable($node)) {
            return;
        }
        $this->db->execute(
            'UPDATE network_members SET expiry_at = NOW(), authorization_status = 0, updated_at = NOW() WHERE network_id = ? AND member_id = ?',
            [self::NETWORK, $node]
        );
        try {
            $this->deauthorizeNow($node);
        } catch (\Exception $e) {
            // 控制器暂时不可用：expiry_at 已到，每小时的到期任务会再撤一次
            Security::log('网络锁换绑撤权失败 node=' . $node . ': ' . $e->getMessage(), 'error');
        }
    }

    /**
     * 不归租期管的节点：员工/管理员节点、XT远程修复助手激活码还有效的设备、
     * 手工永久授权的节点（expiry_at 为空、已授权、不是本服务绑定过的）。
     */
    private function untouchable($node)
    {
        if (in_array((new AssistAccessService($this->db))->nodeType($node), ['employee', 'admin'], true)) {
            return true;
        }
        $assist = $this->db->fetchOne(
            "SELECT id FROM assist_devices WHERE network_id = ? AND node_id = ? AND access_type = 'customer' AND state = 'active' AND expires_at > NOW()",
            [self::NETWORK, $node]
        );
        if ($assist) {
            return true;
        }
        $m = $this->db->fetchOne('SELECT expiry_at, authorization_status FROM network_members WHERE network_id = ? AND member_id = ?', [self::NETWORK, $node]);
        if (!$m || $m['expiry_at'] !== null || (int) $m['authorization_status'] !== 1) {
            return false;
        }
        return !$this->db->fetchOne('SELECT user_id FROM lock_leases WHERE node_id = ?', [$node]);
    }

    protected function deauthorizeNow($node)
    {
        $this->api()->deauthorizeMember(self::NETWORK, $node);
    }

    private function api()
    {
        $n = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [self::NETWORK]);
        $c = $n ? NetworkLifecycle::resolveApiCredentials($this->db, $n) : null;
        if (!$c) {
            throw new \RuntimeException('网络锁网络控制器未配置');
        }
        return new ZeroTierApi($c['api_url'], $c['api_key']);
    }

    // ------------------------------------------------------------------
    // 数据
    // ------------------------------------------------------------------

    /**
     * 账号租期行；第一次用到时从旧数据迁移：网络锁助手余额购买过的节点里取最晚到期的那台。
     * 激活码设备（assist_devices）属于 XT远程修复助手，不迁移。
     */
    private function lease($userId)
    {
        $row = $this->db->fetchOne('SELECT * FROM lock_leases WHERE user_id = ?', [$userId]);
        if ($row) {
            return $row;
        }
        $best = null;
        $bought = $this->db->fetchAll(
            "SELECT nm.member_id AS node, nm.expiry_at AS exp
             FROM platform_orders o
             JOIN networks n ON n.id = o.result_network_id AND n.network_id = ?
             JOIN network_members nm ON nm.network_id = n.network_id AND nm.member_id = o.member_address
             WHERE o.user_id = ? AND o.member_address IS NOT NULL AND o.member_address <> '' AND nm.expiry_at IS NOT NULL",
            [self::NETWORK, $userId]
        ) ?: [];
        foreach ($bought as $r) {
            if (!$best || strtotime($r['exp']) > strtotime($best['exp'])) {
                $best = $r;
            }
        }
        $exp = $best && strtotime($best['exp']) > time() ? $best['exp'] : null;
        $node = $exp ? $best['node'] : null;
        $this->db->execute(
            'INSERT IGNORE INTO lock_leases (user_id, expires_at, node_id) VALUES (?, ?, ?)',
            [$userId, $exp, $node]
        );
        if ($exp) {
            $this->event($userId, 'migrate', null, $node, '', 0, $exp);
        }
        return $this->db->fetchOne('SELECT * FROM lock_leases WHERE user_id = ?', [$userId]);
    }

    /**
     * 不走账号租期的使用权，以网络管理里的设置为准：
     * - 账号是网络锁网络的所属用户（管理员）：永久使用；
     * - 本机节点在网络里已授权：到期时间为空即永久，否则用到那个时间。
     * 这类电脑不绑定、不扣时间。
     *
     * @return array|null describe() 同样的结构，另带 permanent / source
     */
    private function directAccess($userId, array $dev)
    {
        $net = $this->db->fetchOne('SELECT id, user_id FROM networks WHERE network_id = ?', [self::NETWORK]);
        if ($net) {
            $owners = array_map('intval', array_column($this->db->fetchAll('SELECT user_id FROM network_users WHERE network_id = ?', [(int) $net['id']]) ?: [], 'user_id'));
            if (!$owners && !empty($net['user_id'])) {
                $owners = [(int) $net['user_id']];
            }
            if (in_array((int) $userId, $owners, true)) {
                return $this->describeDirect(null, 'owner');
            }
        }
        if ($dev['node'] === '') {
            return null;
        }
        $m = $this->db->fetchOne(
            'SELECT expiry_at, authorization_status FROM network_members WHERE network_id = ? AND member_id = ?',
            [self::NETWORK, $dev['node']]
        );
        if (!$m || (int) $m['authorization_status'] !== 1) {
            return null;
        }
        if ($m['expiry_at'] === null) {
            return $this->describeDirect(null, 'member');
        }
        return $this->secondsLeftAt($m['expiry_at']) > 0 ? $this->describeDirect($m['expiry_at'], 'member') : null;
    }

    private function describeDirect($expires, $source)
    {
        return [
            'bound' => 'this',
            'bound_device_name' => '',
            'expiry_at' => $expires,
            'seconds_left' => $this->secondsLeftAt($expires),
            'active' => true,
            'can_switch' => false,
            'switch_days' => self::SWITCH_DAYS,
            'permanent' => $expires === null,
            'source' => $source,
        ];
    }

    /** 网络管理里给本机的授权比账号租期更晚到期时，以它为准。 */
    private function preferDirect(array $view, $direct)
    {
        if (!$direct) {
            return $view;
        }
        $mine = $view['active'] ? (strtotime((string) $view['expiry_at']) ?: 0) : 0;
        return strtotime($direct['expiry_at']) > $mine ? $direct : $view;
    }

    private function describe(array $lease, $here)
    {
        $left = $this->secondsLeft($lease);
        return [
            'bound' => $here ? 'this' : ((empty($lease['device_hash']) && empty($lease['node_id'])) ? 'none' : 'other'),
            'bound_device_name' => $here ? '' : (string) $lease['device_name'],
            'expiry_at' => $lease['expires_at'],
            'seconds_left' => $left,
            'active' => $here && $left > 0,
            'can_switch' => !$here && $left >= self::SWITCH_DAYS * 86400,
            'switch_days' => self::SWITCH_DAYS,
            'permanent' => false,
            'source' => 'lease',
        ];
    }

    private function secondsLeft(array $lease)
    {
        return $this->secondsLeftAt($lease['expires_at'] ?? null);
    }

    private function secondsLeftAt($expires)
    {
        $t = $expires ? strtotime($expires) : 0;
        return max(0, $t - time());
    }

    private function event($userId, $action, $from, $to, $name, $deduct, $expires)
    {
        $this->db->execute(
            'INSERT INTO lock_lease_events (user_id, action, from_node, to_node, device_name, deduct_seconds, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)',
            [$userId, $action, $from, $to, (string) $name, (int) $deduct, $expires]
        );
    }

    private function locked($userId, callable $fn)
    {
        $key = 'lock-lease:' . (int) $userId;
        $r = $this->db->fetchOne('SELECT GET_LOCK(?, 10) AS acquired', [$key]);
        if ((int) ($r['acquired'] ?? 0) !== 1) {
            throw new DesktopApiException('BUSY', '正在处理，请稍后重试', 409);
        }
        try {
            return $fn();
        } finally {
            $this->db->fetchOne('SELECT RELEASE_LOCK(?)', [$key]);
        }
    }
}
