<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';

use App\Helpers\DesktopApiException as CloudFault;

/**
 * XT项目管理云端扩容（只有 Ultra 能买，和 Ultra 送的额度叠加）。
 *
 * - 单月：按原价买一个月，不自动续费；同套餐再买一次就顺延一个月。
 * - 连续订阅：按订阅价每月从余额自动扣；开通时余额须不少于 3 个月订阅费。随时取消，取消后用到本期结束。
 * - 每台储存端同一时间一个套餐。换大的立即生效，按本期剩余时间补差价；换小的等下次续费时生效（仅连续订阅）。
 * - 续费：到期前 3 天余额不够就提醒；到期扣不成功保留容量 3 天、每次定时任务重试，仍失败则结束。
 *   会员不是 Ultra 了也不再续扣。结束后容量回到 Ultra 的额度，超出的只读不删。
 */
class ProjectCloudPlans {
    const MIN_BALANCE_MONTHS = 3;
    const GRACE_DAYS = 3;
    const REMIND_DAYS = 3;

    /** 默认套餐；价格单位元。 */
    const DEFAULT_PLANS = [
        ['key' => 'p100', 'gb' => 100, 'month_price' => '30.00', 'sub_price' => '21.00'],
        ['key' => 'p700', 'gb' => 700, 'month_price' => '168.00', 'sub_price' => '100.00'],
    ];

    private $db;
    private static $ensured = false;

    public function __construct($db) {
        $this->db = $db;
        self::ensureTables($db);
    }

    public static function ensureTables($db) {
        if (self::$ensured) { return; }
        \App\Helpers\Schema::once($db, 'pm_cloud_plans', [__FILE__], function () use ($db) { self::createTables($db); });
        self::$ensured = true;
    }

    private static function createTables($db) {
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_subs` (
            `id` INT(11) NOT NULL AUTO_INCREMENT,
            `license_id` INT(11) NOT NULL,
            `user_id` INT(11) NOT NULL,
            `plan` VARCHAR(16) NOT NULL,
            `gb` INT(11) NOT NULL,
            `price` DECIMAL(10,2) NOT NULL COMMENT '本期按什么价买的（升级补差价用）',
            `auto_renew` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '1 连续订阅 / 0 单月',
            `next_plan` VARCHAR(16) DEFAULT NULL COMMENT '换小套餐，下次续费时生效',
            `status` VARCHAR(10) NOT NULL DEFAULT 'active' COMMENT 'active / grace 续费没扣成 / ended',
            `period_start` DATETIME NOT NULL,
            `period_end` DATETIME NOT NULL,
            `grace_until` DATETIME DEFAULT NULL,
            `reminded_for` DATETIME DEFAULT NULL COMMENT '已为哪一期到期发过余额提醒',
            `note` VARCHAR(200) NOT NULL DEFAULT '',
            `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
            PRIMARY KEY (`id`),
            KEY `idx_license_status` (`license_id`, `status`),
            KEY `idx_status_end` (`status`, `period_end`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    /** 套餐；$all=false 只要开放购买的（停售的照常续费，只是不能新买）。 */
    public function plans($all = false) {
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $s = (new ProjectCloudService($this->db))->stored();
        $plans = is_array($s['plans'] ?? null) && $s['plans'] ? $s['plans'] : self::DEFAULT_PLANS;
        $out = [];
        foreach ($plans as $p) {
            $active = !isset($p['active']) || !empty($p['active']);
            if (!$all && !$active) { continue; }
            $out[$p['key']] = ['active' => $active,
                'key' => $p['key'], 'gb' => (int) $p['gb'], 'name' => (int) $p['gb'] . ' GB',
                'month_price' => number_format((float) $p['month_price'], 2, '.', ''),
                'sub_price' => number_format((float) $p['sub_price'], 2, '.', ''),
                'min_balance' => number_format((float) $p['sub_price'] * self::MIN_BALANCE_MONTHS, 2, '.', ''),
            ];
        }
        return $out;
    }

    /**
     * 后台保存套餐。$rows 每行 key（新行留空）、gb、month_price、sub_price、active。
     * 已有套餐只能停售不能删（有人订着）；改价从下次续费起生效。
     */
    public function savePlans(array $rows) {
        $old = $this->plans(true);
        $out = [];
        $seenGb = [];
        foreach ($rows as $r) {
            $key = trim((string) ($r['key'] ?? ''));
            $gbRaw = trim((string) ($r['gb'] ?? ''));
            if ($key === '' && $gbRaw === '') { continue; } // 空的新增行
            if (!preg_match('/^\d{1,6}$/', $gbRaw) || (int) $gbRaw < 1) { throw new CloudFault('INVALID_INPUT', '容量须为 1～999999 的整数 GB', 400); }
            $gb = (int) $gbRaw;
            $money = function ($v, $label) use ($gb) {
                $v = trim((string) $v);
                if (!preg_match('/^\d{1,6}(\.\d{1,2})?$/', $v) || (float) $v <= 0) {
                    throw new CloudFault('INVALID_INPUT', $gb . ' GB 的' . $label . '须为大于 0、最多两位小数的金额', 400);
                }
                return number_format((float) $v, 2, '.', '');
            };
            if ($key !== '' && !isset($old[$key])) { throw new CloudFault('INVALID_INPUT', '套餐不存在，请刷新后重试', 400); }
            if ($key === '') {
                $key = 'p' . $gb;
                if (isset($old[$key])) { throw new CloudFault('INVALID_INPUT', '已经有 ' . $gb . ' GB 的套餐了', 400); }
            }
            $active = !empty($r['active']);
            if ($active && isset($seenGb[$gb])) { throw new CloudFault('INVALID_INPUT', '同时开放的套餐容量不能重复（' . $gb . ' GB）', 400); }
            if ($active) { $seenGb[$gb] = true; }
            $out[$key] = ['key' => $key, 'gb' => $gb, 'month_price' => $money($r['month_price'] ?? '', '单月原价'),
                          'sub_price' => $money($r['sub_price'] ?? '', '连续订阅价'), 'active' => $active];
        }
        foreach ($old as $k => $p) {
            if (!isset($out[$k])) { throw new CloudFault('INVALID_INPUT', '已有套餐不能删除，不卖了请取消「开放」', 400); }
        }
        if (!array_filter($out, function ($p) { return $p['active']; })) { throw new CloudFault('INVALID_INPUT', '至少开放一个套餐', 400); }
        uasort($out, function ($a, $b) { return $a['gb'] <=> $b['gb']; });
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        (new ProjectCloudService($this->db))->savePlansSetting(array_values($out));
    }

    /** 这台储存端当前的套餐（含续费宽限中的）；没有返回 null。 */
    public function current($licenseId) {
        return $this->db->fetchOne("SELECT * FROM pm_cloud_subs WHERE license_id = ? AND status IN ('active','grace') ORDER BY id DESC LIMIT 1", [(int) $licenseId]) ?: null;
    }

    /** 套餐现在给的额外容量（GB）。到期没续上、宽限也过了的不算。 */
    public function extraGb($licenseId) {
        $s = $this->current($licenseId);
        if (!$s) { return 0; }
        $now = time();
        if (strtotime($s['period_end']) > $now) { return (int) $s['gb']; }
        if ($s['status'] === 'grace' && strtotime((string) $s['grace_until']) > $now) { return (int) $s['gb']; }
        return 0;
    }

    private function isUltra(array $user) {
        if (($user['role'] ?? '') === 'admin') { return true; }
        $st = (new MembershipService($this->db))->status((int) $user['id']);
        return $st['active'] && $st['tier'] === 'ultra';
    }

    /** 储存端概览、网站页面展示用。 */
    public function view(array $license) {
        $user = $this->db->fetchOne('SELECT id, role, balance FROM users WHERE id = ?', [(int) $license['user_id']]);
        $sub = $this->current((int) $license['id']);
        $plans = $this->plans(true); // 当前订阅的套餐停售了也要能显示续费价
        $open = array_filter($plans, function ($p) { return $p['active']; });
        return [
            'plans' => array_values($open),
            'can_buy' => $user ? $this->isUltra($user) : false,
            'balance' => $user ? number_format((float) $user['balance'], 2, '.', '') : '0.00',
            'sub' => $sub ? [
                'plan' => $sub['plan'], 'gb' => (int) $sub['gb'], 'price' => $sub['price'],
                'auto_renew' => (bool) $sub['auto_renew'], 'status' => $sub['status'],
                'period_end' => substr($sub['period_end'], 0, 16),
                'grace_until' => $sub['grace_until'] ? substr($sub['grace_until'], 0, 16) : null,
                'next_plan' => $sub['next_plan'], 'next_gb' => $sub['next_plan'] && isset($plans[$sub['next_plan']]) ? $plans[$sub['next_plan']]['gb'] : null,
                'renew_price' => $sub['auto_renew'] ? $plans[$sub['next_plan'] ?: $sub['plan']]['sub_price'] ?? $sub['price'] : null,
            ] : null,
            'notice' => '连续订阅每月自动从账户余额扣费，请保持余额充足；开通连续订阅时余额须不少于 ' . self::MIN_BALANCE_MONTHS . ' 个月的订阅费。',
        ];
    }

    private static function addMonth($ts) {
        return strtotime('+1 month', $ts);
    }

    /**
     * 买套餐 / 改成连续订阅 / 升级 / 预约降级。$autoRenew=true 连续订阅，false 单月。
     * @return array ['message'=>..., 'charged'=>'0.00']
     */
    public function buy(array $license, $userId, $planKey, $autoRenew) {
        if ((int) $license['user_id'] !== (int) $userId) { throw new CloudFault('FORBIDDEN', '只有储存端机主能购买云端容量', 403); }
        $plans = $this->plans();
        if (!isset($plans[$planKey])) { throw new CloudFault('INVALID_INPUT', '没有这个套餐', 400); }
        $plan = $plans[$planKey];
        $lid = (int) $license['id'];
        $this->db->beginTransaction();
        try {
            $user = $this->db->fetchOne('SELECT id, role, balance FROM users WHERE id = ? FOR UPDATE', [(int) $userId]);
            if (!$user) { throw new CloudFault('NOT_FOUND', '用户不存在', 404); }
            if (!$this->isUltra($user)) { throw new CloudFault('MEMBERSHIP_REQUIRED', '云端扩容只对 Ultra 会员开放，请先开通 Ultra', 403); }
            $balance = (float) $user['balance'];
            if ($autoRenew && $balance + 0.00001 < (float) $plan['min_balance']) {
                throw new CloudFault('BALANCE_INSUFFICIENT', '开通连续订阅需账户余额不少于 ' . self::MIN_BALANCE_MONTHS . ' 个月订阅费 ¥' . $plan['min_balance'] . '，当前 ¥' . number_format($balance, 2) . '，请先充值', 409);
            }
            $cur = $this->db->fetchOne("SELECT * FROM pm_cloud_subs WHERE license_id = ? AND status IN ('active','grace') ORDER BY id DESC LIMIT 1 FOR UPDATE", [$lid]) ?: null;
            $now = time();
            $price = (float) ($autoRenew ? $plan['sub_price'] : $plan['month_price']);
            $charge = 0.0;
            $kind = $autoRenew ? '连续订阅' : '单月';
            if (!$cur || strtotime($cur['period_end']) <= $now && $cur['status'] !== 'grace') {
                if ($cur) { $this->db->execute("UPDATE pm_cloud_subs SET status = 'ended' WHERE id = ?", [(int) $cur['id']]); }
                $charge = $price;
                $this->db->execute(
                    'INSERT INTO pm_cloud_subs (license_id, user_id, plan, gb, price, auto_renew, status, period_start, period_end) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)',
                    [$lid, (int) $userId, $planKey, $plan['gb'], $price, $autoRenew ? 1 : 0, 'active', date('Y-m-d H:i:s', $now), date('Y-m-d H:i:s', self::addMonth($now))]
                );
                $msg = '已开通云端 ' . $plan['name'] . '（' . $kind . '）';
            } elseif ($cur['status'] === 'grace') {
                throw new CloudFault('INVALID_INPUT', '上期续费还没扣成功，请先充值，系统会自动重试扣费', 409);
            } elseif ($cur['plan'] === $planKey) {
                if ($autoRenew && (int) $cur['auto_renew'] === 1) { throw new CloudFault('INVALID_INPUT', '已经是连续订阅了', 409); }
                if ($autoRenew) {
                    // 单月改连续订阅：本期不收钱，到期起按订阅价扣
                    $this->db->execute('UPDATE pm_cloud_subs SET auto_renew = 1, next_plan = NULL WHERE id = ?', [(int) $cur['id']]);
                    $msg = '已改为连续订阅，' . substr($cur['period_end'], 0, 16) . ' 起每月自动扣 ¥' . $plan['sub_price'];
                } elseif ((int) $cur['auto_renew'] === 1) {
                    throw new CloudFault('INVALID_INPUT', '当前是连续订阅，到期会自动续费；要改成单月请先取消自动续费', 409);
                } else {
                    $charge = $price;
                    $end = self::addMonth(strtotime($cur['period_end']));
                    $this->db->execute('UPDATE pm_cloud_subs SET period_end = ?, price = ?, reminded_for = NULL WHERE id = ?', [date('Y-m-d H:i:s', $end), $price, (int) $cur['id']]);
                    $msg = '云端 ' . $plan['name'] . ' 已顺延到 ' . date('Y-m-d H:i', $end);
                }
            } elseif ($plan['gb'] > (int) $cur['gb']) {
                // 升级：立即生效，本期剩余时间按差价补
                $start = strtotime($cur['period_start']);
                $end = strtotime($cur['period_end']);
                $left = $end > $start ? max(0, $end - $now) / ($end - $start) : 0;
                $charge = max(0, round(($price - (float) $cur['price']) * $left, 2));
                $this->db->execute('UPDATE pm_cloud_subs SET plan = ?, gb = ?, price = ?, auto_renew = ?, next_plan = NULL WHERE id = ?',
                    [$planKey, $plan['gb'], $price, $autoRenew ? 1 : (int) $cur['auto_renew'], (int) $cur['id']]);
                $msg = '已升级到云端 ' . $plan['name'] . '，立即生效';
            } else {
                if ((int) $cur['auto_renew'] !== 1 || !$autoRenew) {
                    throw new CloudFault('INVALID_INPUT', '当前套餐更大，到期后再买小的；连续订阅可以预约下次续费时换成小的', 409);
                }
                $this->db->execute('UPDATE pm_cloud_subs SET next_plan = ? WHERE id = ?', [$planKey, (int) $cur['id']]);
                $msg = '已预约：' . substr($cur['period_end'], 0, 16) . ' 续费时换成 ' . $plan['name'] . '，每月 ¥' . $plan['sub_price'];
            }
            if ($charge > 0) {
                if ($balance + 0.00001 < $charge) {
                    throw new CloudFault('BALANCE_INSUFFICIENT', '余额不足，需要 ¥' . number_format($charge, 2) . '，请先充值', 409);
                }
                $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$charge, (int) $userId]);
                $this->db->execute('INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                    [(int) $userId, 'consume', $charge, 'XT项目管理云端 ' . $plan['name'] . '（' . $kind . '）']);
            }
            $this->notify((int) $userId, 'purchase', $msg . ($charge > 0 ? '，扣费 ¥' . number_format($charge, 2) : '') . '。');
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        return ['message' => $msg, 'charged' => number_format($charge, 2, '.', '')];
    }

    /** 取消自动续费：用到本期结束。 */
    public function cancel(array $license, $userId) {
        if ((int) $license['user_id'] !== (int) $userId) { throw new CloudFault('FORBIDDEN', '只有储存端机主能操作', 403); }
        $cur = $this->current((int) $license['id']);
        if (!$cur || (int) $cur['auto_renew'] !== 1) { throw new CloudFault('INVALID_INPUT', '没有连续订阅', 409); }
        if ($cur['status'] === 'grace') {
            $this->db->execute("UPDATE pm_cloud_subs SET status = 'ended', auto_renew = 0, note = '用户取消' WHERE id = ?", [(int) $cur['id']]);
            return ['message' => '已取消订阅'];
        }
        $this->db->execute('UPDATE pm_cloud_subs SET auto_renew = 0, next_plan = NULL WHERE id = ?', [(int) $cur['id']]);
        return ['message' => '已取消自动续费，云端扩容用到 ' . substr($cur['period_end'], 0, 16)];
    }

    /** 定时任务：到期续扣、宽限到期结束、余额不足提前提醒。 */
    public function renewAll() {
        $now = time();
        $plans = $this->plans(true);
        $out = ['renewed' => 0, 'failed' => 0, 'ended' => 0, 'reminded' => 0];
        // 到期前 3 天余额不够的提醒一次
        foreach ($this->db->fetchAll(
            "SELECT s.*, u.balance FROM pm_cloud_subs s JOIN users u ON u.id = s.user_id
             WHERE s.status = 'active' AND s.auto_renew = 1 AND s.period_end > ? AND s.period_end <= ?
               AND (s.reminded_for IS NULL OR s.reminded_for <> s.period_end)",
            [date('Y-m-d H:i:s', $now), date('Y-m-d H:i:s', $now + self::REMIND_DAYS * 86400)]
        ) ?: [] as $s) {
            $p = $plans[$s['next_plan'] ?: $s['plan']] ?? null;
            if ($p && (float) $s['balance'] + 0.00001 < (float) $p['sub_price']) {
                $this->notify((int) $s['user_id'], 'system', 'XT项目管理云端 ' . $p['name'] . ' 将在 ' . substr($s['period_end'], 0, 16) . ' 自动续费 ¥' . $p['sub_price'] . '，当前余额 ¥' . number_format((float) $s['balance'], 2) . ' 不够，请及时充值。');
                $out['reminded']++;
            }
            $this->db->execute('UPDATE pm_cloud_subs SET reminded_for = period_end WHERE id = ?', [(int) $s['id']]);
        }
        foreach ($this->db->fetchAll("SELECT * FROM pm_cloud_subs WHERE status IN ('active','grace') AND period_end <= ?", [date('Y-m-d H:i:s', $now)]) ?: [] as $s) {
            $r = $this->renewOne($s, $plans, $now);
            $out[$r]++;
        }
        return $out;
    }

    private function renewOne(array $s, array $plans, $now) {
        $end = function ($note, $msg) use ($s) {
            $this->db->execute("UPDATE pm_cloud_subs SET status = 'ended', note = ? WHERE id = ?", [$note, (int) $s['id']]);
            if ($msg !== '') { $this->notify((int) $s['user_id'], 'system', $msg); }
            return 'ended';
        };
        $label = 'XT项目管理云端 ' . (int) $s['gb'] . ' GB';
        if ((int) $s['auto_renew'] !== 1) {
            return $end('到期', $label . ' 已到期。超出 Ultra 额度的文件可以下载，不能再上传；需要可重新购买。');
        }
        $p = $plans[$s['next_plan'] ?: $s['plan']] ?? null;
        $user = $this->db->fetchOne('SELECT id, role, balance FROM users WHERE id = ?', [(int) $s['user_id']]);
        if (!$p || !$user || !$this->isUltra($user)) {
            return $end('不是 Ultra 会员，停止续费', $label . ' 未续费：云端扩容只对 Ultra 会员开放，续费 Ultra 后可重新订阅。');
        }
        $this->db->beginTransaction();
        try {
            $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [(int) $s['user_id']]);
            $price = (float) $p['sub_price'];
            if ((float) $u['balance'] + 0.00001 < $price) {
                $this->db->commit();
                if ($s['status'] === 'grace' && strtotime((string) $s['grace_until']) <= $now) {
                    return $end('续费扣款失败', $label . ' 连续 ' . self::GRACE_DAYS . ' 天余额不足，订阅已结束。超出 Ultra 额度的文件可以下载，不能再上传；充值后可重新订阅。');
                }
                if ($s['status'] !== 'grace') {
                    $grace = strtotime($s['period_end']) + self::GRACE_DAYS * 86400;
                    $this->db->execute("UPDATE pm_cloud_subs SET status = 'grace', grace_until = ? WHERE id = ?", [date('Y-m-d H:i:s', $grace), (int) $s['id']]);
                    $this->notify((int) $s['user_id'], 'system', $label . ' 自动续费 ¥' . $p['sub_price'] . ' 扣款失败（余额不足）。容量保留到 ' . date('Y-m-d H:i', $grace) . '，期间充值后会自动重试扣费。');
                }
                return 'failed';
            }
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, (int) $s['user_id']]);
            $this->db->execute('INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [(int) $s['user_id'], 'consume', $price, 'XT项目管理云端 ' . $p['name'] . '（连续订阅续费）']);
            $start = strtotime($s['period_end']);
            $this->db->execute("UPDATE pm_cloud_subs SET status = 'active', grace_until = NULL, plan = ?, gb = ?, price = ?, next_plan = NULL, period_start = ?, period_end = ? WHERE id = ?",
                [$p['key'], $p['gb'], $price, date('Y-m-d H:i:s', $start), date('Y-m-d H:i:s', self::addMonth($start)), (int) $s['id']]);
            $this->notify((int) $s['user_id'], 'purchase', 'XT项目管理云端 ' . $p['name'] . ' 已自动续费，扣费 ¥' . $p['sub_price'] . '，有效期至 ' . date('Y-m-d H:i', self::addMonth($start)) . '。');
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        return 'renewed';
    }

    private function notify($userId, $type, $msg) {
        $this->db->execute('INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)', [(int) $userId, $type, $msg]);
    }
}
