<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\Security;

/**
 * 平台会员：免费 / Pro / Ultra。
 *
 * - 每个账号一行 memberships，等级只看 expires_at 是否未到，到期自动回到免费，不靠定时任务。
 * - 会员和单独购买（网络锁时长、出口流量套餐、储存端使用权）是两套，互不影响：
 *   会员的网络锁时长、出口额度单独计算，不写进 lock_leases / exit_traffic_plans。
 * - 权益数量、价格在 membership_tiers，后台可改。Ultra 含储存端使用权（开通/续费时同步延长 storaged_licenses）。
 */
class MembershipService
{
    const TIERS = ['pro' => 1, 'ultra' => 2];
    const PERIOD_DAYS = ['month' => 30, 'year' => 365];
    /** 出口设备多久没来拉配置算离线（XT组网助手 30 秒一次，路由器插件更慢） */
    const EXIT_ONLINE_SECONDS = 180;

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
        $migration = DB_DIR . '/migrations/20261027_membership.sql';
        \App\Helpers\Schema::once($this->db, 'membership', [__FILE__, $migration], function () use ($migration) {
            foreach (explode(";\n", file_get_contents($migration)) as $sql) {
                if (trim($sql) !== '') {
                    $this->db->execute($sql);
                }
            }
            // 2026-10-28：XT项目管理云端额度（GB），Ultra 默认 20
            if (!$this->db->fetchOne("SHOW COLUMNS FROM membership_tiers LIKE 'cloud_gb'")) {
                $this->db->execute('ALTER TABLE membership_tiers ADD COLUMN cloud_gb INT NOT NULL DEFAULT 0 AFTER exit_devices');
                $this->db->execute("UPDATE membership_tiers SET cloud_gb = 20 WHERE tier = 'ultra'");
            }
            // 2026-10-30：储存端在线时云端上传/收回的每月赠送流量（GB），Ultra 默认各 10
            if (!$this->db->fetchOne("SHOW COLUMNS FROM membership_tiers LIKE 'cloud_up_gb'")) {
                $this->db->execute('ALTER TABLE membership_tiers ADD COLUMN cloud_up_gb INT NOT NULL DEFAULT 0 AFTER cloud_gb, ADD COLUMN cloud_down_gb INT NOT NULL DEFAULT 0 AFTER cloud_up_gb');
                $this->db->execute("UPDATE membership_tiers SET cloud_up_gb = 10, cloud_down_gb = 10 WHERE tier = 'ultra'");
            }
        });
        self::$ensured = true;
    }

    // ------------------------------------------------------------------ 等级与配置

    /** @return array<string,array> tier => 配置行 */
    public function tiers()
    {
        $this->ensure();
        $out = [];
        foreach ($this->db->fetchAll('SELECT * FROM membership_tiers') ?: [] as $r) {
            $out[$r['tier']] = $r;
        }
        uksort($out, function ($a, $b) { return (self::TIERS[$a] ?? 9) <=> (self::TIERS[$b] ?? 9); });
        return $out;
    }

    public function tier($tier)
    {
        $all = $this->tiers();
        return $all[$tier] ?? null;
    }

    public function saveTier($tier, array $in)
    {
        if (!isset(self::TIERS[$tier])) {
            throw new Fault('INVALID_INPUT', '会员等级无效');
        }
        $money = function ($v, $label) {
            $v = trim((string) $v);
            if (!preg_match('/^\d{1,7}(\.\d{1,2})?$/', $v)) {
                throw new Fault('INVALID_INPUT', $label . '须为最多两位小数的金额');
            }
            return $v;
        };
        $int = function ($v, $label, $min, $max) {
            if (!preg_match('/^\d+$/', trim((string) $v)) || (int) $v < $min || (int) $v > $max) {
                throw new Fault('INVALID_INPUT', $label . '须为 ' . $min . '～' . $max . ' 的整数');
            }
            return (int) $v;
        };
        $server = (int) ($in['network_server_id'] ?? 0);
        $this->ensure();
        $this->db->execute(
            'UPDATE membership_tiers SET month_price = ?, year_price = ?, network_seats = ?, lock_days = ?, lock_devices = ?, exit_gb = ?, exit_devices = ?,
             cloud_gb = ?, cloud_up_gb = ?, cloud_down_gb = ?, network_server_id = ?, is_active = ?, updated_at = NOW() WHERE tier = ?',
            [$money($in['month_price'] ?? '', '月费'), $money($in['year_price'] ?? '', '年费'),
             $int($in['network_seats'] ?? '', '网络人数', 1, 10000), $int($in['lock_days'] ?? '', '网络锁天数', 0, 31),
             $int($in['lock_devices'] ?? '', '网络锁电脑数', 1, 20), $int($in['exit_gb'] ?? '', '出口流量', 0, 100000),
             $int($in['exit_devices'] ?? '', '出口设备数', 1, 100), $int($in['cloud_gb'] ?? 0, '项目云端额度', 0, 100000),
             $int($in['cloud_up_gb'] ?? 0, '云端在线上传流量', 0, 100000), $int($in['cloud_down_gb'] ?? 0, '云端在线下载流量', 0, 100000), $server > 0 ? $server : null,
             empty($in['is_active']) ? 0 : 1, $tier]
        );
    }

    /** 当前会员：['tier'=>'free'|'pro'|'ultra','active'=>bool,'expires_at'=>..., 'row'=>memberships 行或 null, 'conf'=>等级配置] */
    public function status($userId)
    {
        $this->ensure();
        $row = $this->db->fetchOne('SELECT * FROM memberships WHERE user_id = ?', [(int) $userId]) ?: null;
        $active = $row && strtotime($row['expires_at']) > time() && isset(self::TIERS[$row['tier']]);
        $tier = $active ? $row['tier'] : 'free';
        return [
            'tier' => $tier,
            'name' => $active ? $this->tierName($tier) : '免费',
            'active' => $active,
            'expires_at' => $row['expires_at'] ?? null,
            'row' => $row,
            'conf' => $active ? $this->tier($tier) : null,
        ];
    }

    public function tierName($tier)
    {
        return ['free' => '免费', 'pro' => 'Pro', 'ultra' => 'Ultra'][$tier] ?? $tier;
    }

    /** 用户等级：管理员按 Ultra 算。 */
    public function tierOf($user)
    {
        if (!$user) {
            return 'free';
        }
        if (is_array($user) && ($user['role'] ?? '') === 'admin') {
            return 'ultra';
        }
        $id = is_array($user) ? (int) ($user['id'] ?? 0) : (int) $user;
        if (!is_array($user)) {
            $role = $this->db->fetchOne('SELECT role FROM users WHERE id = ?', [$id]);
            if (($role['role'] ?? '') === 'admin') {
                return 'ultra';
            }
        }
        return $this->status($id)['tier'];
    }

    public static function atLeast($have, $need)
    {
        return (self::TIERS[$have] ?? 0) >= (self::TIERS[$need] ?? 0);
    }

    // ------------------------------------------------------------------ 购买 / 续费 / 升级

    /**
     * 余额购买。同等级顺延；Pro 有效期内买 Ultra 时剩余天数按月费比例折成 Ultra 天数；Ultra 有效期内不能买 Pro。
     *
     * @return array 订单信息
     */
    public function purchase($userId, $tier, $period, $quantity = 1)
    {
        $conf = $this->tier($tier);
        if (!$conf || !(int) $conf['is_active']) {
            throw new Fault('INVALID_INPUT', '此会员暂未开放购买');
        }
        if (!isset(self::PERIOD_DAYS[$period])) {
            throw new Fault('INVALID_INPUT', '请选择按月或按年');
        }
        $quantity = max(1, min($period === 'month' ? 12 : 5, (int) $quantity));
        $unit = (float) ($period === 'month' ? $conf['month_price'] : $conf['year_price']);
        if ($unit <= 0) {
            throw new Fault('INVALID_INPUT', '此会员暂未设置价格');
        }
        $amount = round($unit * $quantity, 2);
        return $this->apply($userId, $tier, $period, $quantity, self::PERIOD_DAYS[$period] * $quantity * 86400, $amount, null, '');
    }

    /** 后台开通 / 延长（不扣余额）。 */
    public function adminGrant($adminId, $userId, $tier, $days, $note)
    {
        if (!isset(self::TIERS[$tier])) {
            throw new Fault('INVALID_INPUT', '会员等级无效');
        }
        $days = (int) $days;
        if ($days < 1 || $days > 3650) {
            throw new Fault('INVALID_INPUT', '天数须为 1～3650');
        }
        if (!$this->db->fetchOne('SELECT id FROM users WHERE id = ?', [(int) $userId])) {
            throw new Fault('NOT_FOUND', '用户不存在');
        }
        return $this->apply($userId, $tier, 'admin', $days, $days * 86400, 0, (int) $adminId, mb_substr(trim((string) $note), 0, 200));
    }

    /** 后台取消会员：立即到期，赠送网络按网络到期流程处理。 */
    public function adminRevoke($adminId, $userId, $note)
    {
        $st = $this->status($userId);
        if (!$st['active']) {
            throw new Fault('INVALID_INPUT', '该用户当前不是会员');
        }
        $now = date('Y-m-d H:i:s');
        $this->db->execute('UPDATE memberships SET expires_at = ?, updated_at = NOW() WHERE user_id = ?', [$now, (int) $userId]);
        $this->db->execute(
            'INSERT INTO membership_orders (user_id, tier, period, quantity, amount, action, expires_at, created_by, note) VALUES (?, ?, ?, 0, 0, ?, ?, ?, ?)',
            [(int) $userId, $st['tier'], 'admin', 'revoke', $now, (int) $adminId, mb_substr(trim((string) $note), 0, 200)]
        );
        $this->revokeLock((int) $userId);
        $this->syncNetwork((int) $userId);
    }

    private function apply($userId, $tier, $period, $quantity, $seconds, $amount, $adminId, $note)
    {
        $this->ensure();
        $userId = (int) $userId;
        $now = time();
        $this->db->beginTransaction();
        try {
            $user = $this->db->fetchOne('SELECT id, balance FROM users WHERE id = ? FOR UPDATE', [$userId]);
            if (!$user) {
                throw new Fault('NOT_FOUND', '用户不存在');
            }
            if ($amount > 0 && (float) $user['balance'] + 0.00001 < $amount) {
                throw new Fault('BALANCE_INSUFFICIENT', '余额不足，需要 ¥' . number_format($amount, 2) . '，请先充值');
            }
            $row = $this->db->fetchOne('SELECT * FROM memberships WHERE user_id = ? FOR UPDATE', [$userId]) ?: null;
            $left = $row ? max(0, strtotime($row['expires_at']) - $now) : 0;
            $cur = $left > 0 ? $row['tier'] : 'free';
            $action = $cur === 'free' ? 'new' : ($cur === $tier ? 'renew' : 'upgrade');
            if ($left > 0 && self::TIERS[$cur] > self::TIERS[$tier]) {
                if ($adminId === null) {
                    throw new Fault('INVALID_INPUT', '当前是 ' . $this->tierName($cur) . ' 会员，到期后才能购买 ' . $this->tierName($tier));
                }
                $action = 'downgrade';
            }
            $carry = $left;
            if ($action === 'upgrade' || $action === 'downgrade') {
                // 剩余时长按月费比例折算成新等级的时长
                $from = (float) ($this->tier($cur)['month_price'] ?? 0);
                $to = (float) ($this->tier($tier)['month_price'] ?? 0);
                $carry = ($from > 0 && $to > 0) ? (int) floor($left * $from / $to) : $left;
            }
            $expires = date('Y-m-d H:i:s', $now + $carry + $seconds);
            if ($row) {
                $this->db->execute('UPDATE memberships SET tier = ?, started_at = ?, expires_at = ?, updated_at = NOW() WHERE user_id = ?',
                    [$tier, $left > 0 ? $row['started_at'] : date('Y-m-d H:i:s', $now), $expires, $userId]);
            } else {
                $this->db->execute('INSERT INTO memberships (user_id, tier, started_at, expires_at) VALUES (?, ?, ?, ?)',
                    [$userId, $tier, date('Y-m-d H:i:s', $now), $expires]);
            }
            $this->db->execute(
                'INSERT INTO membership_orders (user_id, tier, period, quantity, amount, action, expires_at, created_by, note) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)',
                [$userId, $tier, $period, (int) $quantity, $amount, $action, $expires, $adminId, $note]
            );
            $orderId = (int) $this->db->lastInsertId();
            $label = $this->tierName($tier) . ' 会员';
            if ($amount > 0) {
                $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$amount, $userId]);
                $what = $period === 'month' ? $quantity . ' 个月' : $quantity . ' 年';
                $this->db->execute('INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                    [$userId, 'consume', $amount, ['new' => '开通', 'renew' => '续费', 'upgrade' => '升级'][$action] . $label . ' ' . $what]);
            }
            $this->db->execute('INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
                [$userId, 'purchase', $label . '已' . (['new' => '开通', 'renew' => '续费', 'upgrade' => '升级', 'downgrade' => '调整'][$action]) . '，有效期至 ' . $expires . '。']);
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        $this->afterChange($userId, $tier, $orderId, $carry + $seconds, $left, $action);
        return ['order_id' => $orderId, 'tier' => $tier, 'action' => $action, 'expires_at' => $expires, 'amount' => number_format($amount, 2, '.', '')];
    }

    /** 开通后同步：Ultra 的储存端使用权、赠送网络的到期与人数、会员网络锁到期。失败只记日志，不影响会员本身。 */
    private function afterChange($userId, $tier, $orderId, $seconds, $left, $action)
    {
        if ($tier === 'ultra') {
            try {
                require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
                // 升级时原来的剩余天数也折算进来了，储存端按新增的 Ultra 时长整体延长
                $days = (int) ceil(($action === 'renew' ? $seconds - $left : $seconds) / 86400);
                if ($days > 0) {
                    \App\Helpers\StoragedLicense::grantOrExtend($this->db, $userId, $orderId, $days);
                }
            } catch (\Throwable $e) {
                Security::log('会员同步储存端授权失败 user=' . $userId . ': ' . $e->getMessage(), 'error');
            }
        }
        try {
            $this->syncNetwork($userId);
        } catch (\Throwable $e) {
            Security::log('会员同步赠送网络失败 user=' . $userId . ': ' . $e->getMessage(), 'error');
        }
        try {
            $this->refreshLock($userId);
        } catch (\Throwable $e) {
            Security::log('会员同步网络锁失败 user=' . $userId . ': ' . $e->getMessage(), 'error');
        }
    }

    public function orders($userId = null, $limit = 200)
    {
        $this->ensure();
        $limit = max(1, min(500, (int) $limit));
        if ($userId === null) {
            return $this->db->fetchAll("SELECT o.*, u.username, u.email FROM membership_orders o LEFT JOIN users u ON u.id = o.user_id ORDER BY o.id DESC LIMIT $limit") ?: [];
        }
        return $this->db->fetchAll("SELECT * FROM membership_orders WHERE user_id = ? ORDER BY id DESC LIMIT $limit", [(int) $userId]) ?: [];
    }

    /** 后台统计：有效 Pro / Ultra 人数、本月会员收入（余额购买）、7 天内到期人数。 */
    public function stats()
    {
        $this->ensure();
        $now = date('Y-m-d H:i:s');
        $out = ['pro' => 0, 'ultra' => 0, 'month_income' => '0.00', 'expiring' => 0];
        foreach ($this->db->fetchAll('SELECT tier, COUNT(*) AS c FROM memberships WHERE expires_at > ? GROUP BY tier', [$now]) ?: [] as $r) {
            if (isset($out[$r['tier']])) {
                $out[$r['tier']] = (int) $r['c'];
            }
        }
        $income = $this->db->fetchOne('SELECT COALESCE(SUM(amount), 0) AS s FROM membership_orders WHERE created_at >= ?', [date('Y-m-01 00:00:00')]);
        $out['month_income'] = number_format((float) ($income['s'] ?? 0), 2, '.', '');
        $soon = $this->db->fetchOne('SELECT COUNT(*) AS c FROM memberships WHERE expires_at > ? AND expires_at <= ?', [$now, date('Y-m-d H:i:s', time() + 7 * 86400)]);
        $out['expiring'] = (int) ($soon['c'] ?? 0);
        return $out;
    }

    /** 后台会员列表：当前有效的在前。 */
    public function members($search = '')
    {
        $this->ensure();
        $args = [];
        $where = '';
        if (trim($search) !== '') {
            $where = 'WHERE u.username LIKE ? OR u.email LIKE ?';
            $args = ['%' . trim($search) . '%', '%' . trim($search) . '%'];
        }
        return $this->db->fetchAll("SELECT m.*, u.username, u.email, (m.expires_at > NOW()) AS is_active FROM memberships m JOIN users u ON u.id = m.user_id $where
            ORDER BY is_active DESC, m.expires_at DESC LIMIT 500", $args) ?: [];
    }

    // ------------------------------------------------------------------ 赠送网络

    /** 领取赠送网络：每位会员一个，人数按等级，到期跟会员走。 */
    public function claimNetwork($userId, $name)
    {
        $st = $this->status($userId);
        if (!$st['active']) {
            throw new Fault('MEMBERSHIP_REQUIRED', '开通 Pro 或 Ultra 会员后才能领取网络');
        }
        $name = trim((string) $name);
        if ($name === '' || mb_strlen($name) > 50) {
            throw new Fault('INVALID_INPUT', '请填写网络名称（50 字以内）');
        }
        if ($this->memberNetwork($userId)) {
            throw new Fault('INVALID_INPUT', '已领取过会员网络');
        }
        $server = (int) ($st['conf']['network_server_id'] ?? 0);
        if ($server <= 0) {
            throw new Fault('INVALID_INPUT', '管理员还没设置会员网络所在的服务器，请联系管理员');
        }
        require_once APP_DIR . '/modules/network/services/NetworkProvisionService.php';
        $p = (new NetworkProvisionService($this->db))->provision([
            'server_id' => $server, 'name' => $name, 'owner_user_id' => (int) $userId,
            'seat_limit' => (int) $st['conf']['network_seats'], 'expiry_at' => $st['expires_at'],
        ]);
        $this->db->execute('UPDATE memberships SET network_db_id = ?, updated_at = NOW() WHERE user_id = ?', [(int) $p['network_db_id'], (int) $userId]);
        $this->db->execute('INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)',
            [(int) $userId, 'purchase', '会员网络「' . $name . '」已开通，Network ID: ' . $p['network_id'] . '，人数上限 ' . (int) $st['conf']['network_seats'] . '，有效期跟随会员。']);
        return $p;
    }

    public function memberNetwork($userId)
    {
        $this->ensure();
        $m = $this->db->fetchOne('SELECT network_db_id FROM memberships WHERE user_id = ?', [(int) $userId]);
        if (empty($m['network_db_id'])) {
            return null;
        }
        $n = $this->db->fetchOne("SELECT * FROM networks WHERE id = ? AND (lifecycle_status IS NULL OR lifecycle_status <> 'deleted')", [(int) $m['network_db_id']]);
        return $n ?: null;
    }

    /** 会员续费/升级后把赠送网络的到期、人数跟上；会员已到期就不动，交给网络到期流程。 */
    public function syncNetwork($userId)
    {
        $net = $this->memberNetwork($userId);
        $st = $this->status($userId);
        if (!$net || !$st['active']) {
            if ($net && $st['row'] && strtotime((string) $net['expiry_date']) > strtotime($st['row']['expires_at'])) {
                // 取消会员：网络到期时间收回到会员到期
                $this->db->execute('UPDATE networks SET expiry_date = ?, updated_at = NOW() WHERE id = ?', [$st['row']['expires_at'], (int) $net['id']]);
            }
            return;
        }
        $this->db->execute('UPDATE networks SET expiry_date = ?, seat_limit = ?, status = ?, lifecycle_status = ?, expired_at = NULL, grace_until = NULL, updated_at = NOW() WHERE id = ?',
            [$st['expires_at'], (int) $st['conf']['network_seats'], 'active', 'active', (int) $net['id']]);
        require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
        if (($net['lifecycle_status'] ?? 'active') !== 'active' && ($net['lifecycle_status'] ?? '') !== null) {
            require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
            \App\Helpers\NetworkLifecycle::restore($this->db, $net);
        } else {
            (new PlatformMallService($this->db))->reauthorizeValidMembers($net, $st['expires_at']);
        }
    }

    // ------------------------------------------------------------------ 会员网络锁

    /**
     * 本月的会员网络锁时段：当月第一次用时开始，持续等级配置的天数（不超过会员到期）。
     * 会员当月没用过、或不是会员返回 null；$start 为 true 时当月没开始就从现在开始。
     */
    public function lockWindow($userId, $start)
    {
        $st = $this->status($userId);
        if (!$st['active'] || (int) $st['conf']['lock_days'] <= 0) {
            return null;
        }
        $month = date('Y-m');
        $w = $this->db->fetchOne('SELECT * FROM membership_lock_months WHERE user_id = ? AND month = ?', [(int) $userId, $month]) ?: null;
        if (!$w && $start) {
            $now = time();
            $ends = min($now + (int) $st['conf']['lock_days'] * 86400, strtotime($st['expires_at']));
            $this->db->execute('INSERT INTO membership_lock_months (user_id, month, starts_at, ends_at) VALUES (?, ?, ?, ?)',
                [(int) $userId, $month, date('Y-m-d H:i:s', $now), date('Y-m-d H:i:s', $ends)]);
            $w = $this->db->fetchOne('SELECT * FROM membership_lock_months WHERE user_id = ? AND month = ?', [(int) $userId, $month]);
        }
        if (!$w) {
            return ['month' => $month, 'starts_at' => null, 'ends_at' => null, 'days' => (int) $st['conf']['lock_days']];
        }
        // 会员提前到期（后台取消）时时段一起结束
        $ends = min(strtotime($w['ends_at']), strtotime($st['expires_at']));
        return ['month' => $month, 'starts_at' => $w['starts_at'], 'ends_at' => date('Y-m-d H:i:s', $ends), 'days' => (int) $st['conf']['lock_days']];
    }

    public function lockDevices($userId)
    {
        $this->ensure();
        return $this->db->fetchAll('SELECT * FROM membership_lock_devices WHERE user_id = ? ORDER BY bound_at', [(int) $userId]) ?: [];
    }

    public function lockDeviceLimit($userId)
    {
        $st = $this->status($userId);
        return $st['active'] ? max(1, (int) $st['conf']['lock_devices']) : 0;
    }

    /** 记下这台电脑（已满返回 false）。 */
    public function rememberLockDevice($userId, array $dev)
    {
        $row = $this->db->fetchOne('SELECT id FROM membership_lock_devices WHERE user_id = ? AND device_hash = ?', [(int) $userId, $dev['hash']]);
        if ($row) {
            $this->db->execute('UPDATE membership_lock_devices SET node_id = COALESCE(?, node_id), device_name = ?, last_seen_at = NOW() WHERE id = ?',
                [$dev['node'] !== '' ? $dev['node'] : null, $dev['name'], (int) $row['id']]);
            return true;
        }
        if (count($this->lockDevices($userId)) >= $this->lockDeviceLimit($userId)) {
            return false;
        }
        $this->db->execute('INSERT INTO membership_lock_devices (user_id, device_hash, node_id, device_name) VALUES (?, ?, ?, ?)',
            [(int) $userId, $dev['hash'], $dev['node'] !== '' ? $dev['node'] : null, $dev['name']]);
        return true;
    }

    /** 解绑一台电脑；是正在用的那台时返回它的节点，调用方负责撤权。 */
    public function forgetLockDevice($userId, $deviceId)
    {
        $d = $this->db->fetchOne('SELECT * FROM membership_lock_devices WHERE id = ? AND user_id = ?', [(int) $deviceId, (int) $userId]);
        if (!$d) {
            throw new Fault('NOT_FOUND', '这台电脑不在会员网络锁列表里');
        }
        $this->db->execute('DELETE FROM membership_lock_devices WHERE id = ?', [(int) $d['id']]);
        $m = $this->db->fetchOne('SELECT lock_active_hash, lock_active_node FROM memberships WHERE user_id = ?', [(int) $userId]);
        if ($m && $m['lock_active_hash'] === $d['device_hash']) {
            $this->db->execute('UPDATE memberships SET lock_active_hash = NULL, lock_active_node = NULL WHERE user_id = ?', [(int) $userId]);
            return $m['lock_active_node'] ?: $d['node_id'];
        }
        return null;
    }

    public function lockActive($userId)
    {
        $this->ensure();
        $m = $this->db->fetchOne('SELECT lock_active_hash, lock_active_node FROM memberships WHERE user_id = ?', [(int) $userId]);
        return $m ?: ['lock_active_hash' => null, 'lock_active_node' => null];
    }

    public function setLockActive($userId, $hash, $node)
    {
        $this->db->execute('UPDATE memberships SET lock_active_hash = ?, lock_active_node = ? WHERE user_id = ?', [$hash, $node, (int) $userId]);
    }

    /** 会员变化后，正在用的电脑授权到新的时段结束；时段已过则撤权。 */
    private function refreshLock($userId)
    {
        require_once APP_DIR . '/modules/membership/services/LockLeaseService.php';
        (new LockLeaseService($this->db))->refreshMembership($userId);
    }

    private function revokeLock($userId)
    {
        $this->refreshLock($userId);
    }

    // ------------------------------------------------------------------ 会员出口流量

    /** 会员本月出口额度：['bytes'=>..., 'devices'=>..., 'expires_at'=>...]，不是会员返回 null。 */
    public function exitPlan($userId)
    {
        $st = $this->status($userId);
        if (!$st['active'] || (int) $st['conf']['exit_gb'] <= 0) {
            return null;
        }
        return ['bytes' => (int) $st['conf']['exit_gb'] * 1073741824, 'devices' => (int) $st['conf']['exit_devices'], 'expires_at' => $st['expires_at']];
    }

    /** 批量：user_id => exitPlan（一次查询，后台设备列表用） */
    public function exitPlans(array $userIds)
    {
        $ids = array_values(array_filter(array_unique(array_map('intval', $userIds))));
        if (!$ids) {
            return [];
        }
        $this->ensure();
        $tiers = $this->tiers();
        $rows = $this->db->fetchAll('SELECT user_id, tier, expires_at FROM memberships WHERE expires_at > ? AND user_id IN (' . implode(',', array_fill(0, count($ids), '?')) . ')',
            array_merge([date('Y-m-d H:i:s')], $ids)) ?: [];
        $out = [];
        foreach ($rows as $r) {
            $c = $tiers[$r['tier']] ?? null;
            if ($c && (int) $c['exit_gb'] > 0) {
                $out[(int) $r['user_id']] = ['bytes' => (int) $c['exit_gb'] * 1073741824, 'devices' => (int) $c['exit_devices'], 'expires_at' => $r['expires_at']];
            }
        }
        return $out;
    }

    /** 设备拉配置时记一次在线（只记选了服务器出口的设备）。离线太久的重新排队。 */
    public function touchExit($memberId, $userId)
    {
        $this->ensure();
        $now = date('Y-m-d H:i:s');
        $stale = date('Y-m-d H:i:s', time() - self::EXIT_ONLINE_SECONDS);
        $row = $this->db->fetchOne('SELECT * FROM membership_exit_slots WHERE member_id = ?', [$memberId]);
        if (!$row) {
            $this->db->execute('INSERT INTO membership_exit_slots (member_id, user_id, since, last_seen) VALUES (?, ?, ?, ?)', [$memberId, (int) $userId, $now, $now]);
            return;
        }
        $since = ((int) $row['user_id'] !== (int) $userId || $row['last_seen'] < $stale) ? $now : $row['since'];
        $this->db->execute('UPDATE membership_exit_slots SET user_id = ?, since = ?, last_seen = ? WHERE member_id = ?', [(int) $userId, $since, $now, $memberId]);
    }

    /** 账号当前在用出口的设备，按开始时间排；前 N 台 allowed。 */
    public function exitSlots($userId, $limit)
    {
        $this->ensure();
        $stale = date('Y-m-d H:i:s', time() - self::EXIT_ONLINE_SECONDS);
        $rows = $this->db->fetchAll('SELECT s.*, d.hostname, d.os AS platform FROM membership_exit_slots s LEFT JOIN mesh_devices d ON d.node_id = s.member_id
            WHERE s.user_id = ? AND s.last_seen >= ? AND s.kicked_at IS NULL ORDER BY s.since, s.member_id', [(int) $userId, $stale]) ?: [];
        foreach ($rows as $i => &$r) {
            $r['allowed'] = $i < $limit;
        }
        return $rows;
    }

    /** 这台设备能不能用会员出口：'' 可以，否则是原因。 */
    public function exitSlotBlock($memberId, $userId, $limit)
    {
        $row = $this->db->fetchOne('SELECT kicked_at FROM membership_exit_slots WHERE member_id = ?', [$memberId]);
        if ($row && $row['kicked_at']) {
            return '本机已被移出出口（会员最多 ' . $limit . ' 台同时使用），在本机重新选择出口即可恢复';
        }
        $slots = $this->exitSlots($userId, $limit);
        $names = [];
        foreach ($slots as $s) {
            if ($s['member_id'] === $memberId) {
                if ($s['allowed']) {
                    return '';
                }
                break;
            }
            $names[] = $s['hostname'] ?: $s['member_id'];
        }
        if (count($slots) < $limit && !in_array($memberId, array_column($slots, 'member_id'), true)) {
            return '';
        }
        return '会员出口最多 ' . $limit . ' 台设备同时使用，已在用：' . implode('、', array_slice($names, 0, $limit))
            . '。关掉其中一台的出口或在「我的会员」里移出一台，本机会自动接上';
    }

    /** 把某台设备移出出口，直到它重新选出口。 */
    public function kickExit($userId, $memberId)
    {
        $this->ensure();
        $n = $this->db->execute('UPDATE membership_exit_slots SET kicked_at = NOW() WHERE member_id = ? AND user_id = ?', [(string) $memberId, (int) $userId]);
        if (!$n) {
            throw new Fault('NOT_FOUND', '这台设备没有在用出口');
        }
    }

    /** 设备重新选出口时清掉移出标记。 */
    public function unkickExit($memberId)
    {
        $this->ensure();
        $this->db->execute('UPDATE membership_exit_slots SET kicked_at = NULL, since = NOW() WHERE member_id = ?', [(string) $memberId]);
    }

    // ------------------------------------------------------------------ 收费打印共享端使用权

    /**
     * 收费打印共享端（收款）：管理员、Ultra 会员、或在平台商城买了「收费打印共享端使用权」且未到期，才能开共享。
     */
    public function printShareLicense($userId)
    {
        $this->ensure();
        $row = $this->db->fetchOne('SELECT * FROM print_share_licenses WHERE user_id = ?', [(int) $userId]);
        return $row ?: null;
    }

    /** 商城购买后延长（续费从到期日往后顺延）。 */
    public function grantPrintShare($userId, $orderId, $days)
    {
        $this->ensure();
        $row = $this->printShareLicense($userId);
        $base = $row ? max(time(), strtotime($row['expires_at'])) : time();
        $expires = date('Y-m-d H:i:s', $base + max(1, (int) $days) * 86400);
        if ($row) {
            $this->db->execute('UPDATE print_share_licenses SET order_id = ?, expires_at = ?, updated_at = NOW() WHERE user_id = ?', [$orderId, $expires, (int) $userId]);
        } else {
            $this->db->execute('INSERT INTO print_share_licenses (user_id, order_id, expires_at) VALUES (?, ?, ?)', [(int) $userId, $orderId, $expires]);
        }
        return $this->printShareLicense($userId);
    }

    /**
     * 共享端权限：['allowed', 'source' => admin|ultra|license|'', 'expires_at', 'message', 'buy_url']
     */
    public function shareAccess($user)
    {
        $id = is_array($user) ? (int) ($user['id'] ?? 0) : (int) $user;
        $role = is_array($user) && isset($user['role']) ? $user['role'] : ($this->db->fetchOne('SELECT role FROM users WHERE id = ?', [$id])['role'] ?? '');
        $out = ['allowed' => false, 'source' => '', 'expires_at' => null, 'message' => '', 'buy_url' => '/membership?need=ultra&app=printer-paid'];
        if ($role === 'admin') {
            return ['allowed' => true, 'source' => 'admin'] + $out;
        }
        $st = $this->status($id);
        if ($st['tier'] === 'ultra') {
            return ['allowed' => true, 'source' => 'ultra', 'expires_at' => $st['expires_at']] + $out;
        }
        $lic = $this->printShareLicense($id);
        if ($lic && strtotime($lic['expires_at']) > time()) {
            return ['allowed' => true, 'source' => 'license', 'expires_at' => $lic['expires_at']] + $out;
        }
        $out['message'] = $lic ? '收费打印共享端使用权已于 ' . $lic['expires_at'] . ' 到期，请在平台商城续费或开通 Ultra 会员'
            : '收费打印共享端（收款）需要在平台商城购买共享端使用权，或开通 Ultra 会员';
        return $out;
    }

    // ------------------------------------------------------------------ 下载门槛

    /**
     * 单独购买过的人照样能下载对应软件：网络锁助手（买过网络锁时长）、组网助手（买过出口流量）、储存端（有效使用权）。
     */
    public function purchasedAccess($appKey, $userId)
    {
        $userId = (int) $userId;
        try {
            switch ($appKey) {
                case 'lockhelper':
                    return (bool) $this->db->fetchOne("SELECT user_id FROM lock_lease_events WHERE user_id = ? AND action IN ('purchase','activate','code','admin') LIMIT 1", [$userId])
                        || (bool) $this->db->fetchOne('SELECT user_id FROM lock_leases WHERE user_id = ? AND expires_at > NOW()', [$userId]);
                case 'meshhelper':
                    return (bool) $this->db->fetchOne('SELECT id FROM exit_traffic_plans WHERE user_id = ? AND voided_at IS NULL LIMIT 1', [$userId]);
                case 'printer-paid':
                    return (bool) $this->printShareLicense($userId);
                case 'storaged':
                    require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
                    $st = \App\Helpers\StoragedLicense::publicStatus($this->db, \App\Helpers\StoragedLicense::findByUser($this->db, $userId));
                    return !empty($st['purchased']) && !empty($st['usable']);
            }
        } catch (\Throwable $e) {
            return false;
        }
        return false;
    }

    /** 单独购买的入口（下载弹窗里的「单独购买」）。 */
    public static function buyPath($appKey)
    {
        return ['lockhelper' => '/user/platform-mall', 'meshhelper' => '/user/platform-mall?t=exit_traffic', 'storaged' => '/user/platform-mall?t=storaged', 'printer-paid' => '/user/platform-mall?t=print_share'][$appKey] ?? '';
    }
}
