<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';

use App\Helpers\DesktopApiException as CloudFault;

/**
 * XT项目管理云端流量：储存端在线时用户在云端页主动上传，才计流量。
 *
 * - 上传流量：储存端在线时传到云端的文件大小（离线兜底上传、用户端连不上储存端时的自动转云端不算）。
 * - 下载流量：储存端把这些计费上传收回本地时的大小（用户端在云端页下载不算）。
 * - 按储存端（机主）、自然月记，每月 1 号清零。每月赠送量按机主的会员等级（membership_tiers.cloud_up_gb / cloud_down_gb，
 *   后台「会员」里设；管理员按 Ultra）。
 * - 用完后要买流量包：按月买，当月有效、可叠加；勾自动续费的下月 1 号从余额扣，余额不够就停。
 * - 上传流量不够：在线上传被拒。下载流量不够：计费文件先留在云端不下发，买了流量包或下月再收回。
 * 用量直接从 pm_cloud_files 按 metered=1 统计，不另记计数器：取消的上传不算，拒收的不算下载。
 */
class ProjectCloudTraffic {
    const GB = 1073741824;
    const DEFAULTS = [
        'online_enabled' => false,
        'plans' => [['key' => 't50', 'up_gb' => 50, 'down_gb' => 50, 'price' => '10.00', 'active' => true]],
    ];

    private $db;
    private static $ensured = false;

    public function __construct($db) {
        $this->db = $db;
        self::ensureTables($db);
    }

    public static function ensureTables($db) {
        if (self::$ensured) { return; }
        \App\Helpers\Schema::once($db, 'pm_cloud_traffic', [__FILE__], function () use ($db) { self::createTables($db); });
        self::$ensured = true;
    }

    private static function createTables($db) {
        $db->execute("CREATE TABLE IF NOT EXISTS `pm_cloud_traffic_subs` (
            `id` INT(11) NOT NULL AUTO_INCREMENT,
            `license_id` INT(11) NOT NULL,
            `user_id` INT(11) NOT NULL,
            `plan` VARCHAR(16) NOT NULL,
            `up_gb` INT(11) NOT NULL,
            `down_gb` INT(11) NOT NULL,
            `price` DECIMAL(10,2) NOT NULL,
            `month` CHAR(7) NOT NULL COMMENT '哪个自然月有效，如 2026-11',
            `auto_renew` TINYINT(1) NOT NULL DEFAULT 0,
            `renewed` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '已处理过下月续费（成功或失败）',
            `note` VARCHAR(200) NOT NULL DEFAULT '',
            `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            PRIMARY KEY (`id`),
            KEY `idx_license_month` (`license_id`, `month`),
            KEY `idx_month_renew` (`month`, `auto_renew`, `renewed`)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    // ------------------------------------------------------------------ 设置

    public function setting() {
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $s = (new ProjectCloudService($this->db))->stored();
        $t = is_array($s['traffic'] ?? null) ? $s['traffic'] : [];
        $t = array_merge(self::DEFAULTS, $t);
        if (!is_array($t['plans']) || !$t['plans']) { $t['plans'] = self::DEFAULTS['plans']; }
        return $t;
    }

    /** 套餐；$all=false 只要开放购买的。 */
    public function plans($all = false) {
        $out = [];
        foreach ($this->setting()['plans'] as $p) {
            $active = !isset($p['active']) || !empty($p['active']);
            if (!$all && !$active) { continue; }
            $out[$p['key']] = ['key' => $p['key'], 'up_gb' => (int) $p['up_gb'], 'down_gb' => (int) $p['down_gb'],
                'price' => number_format((float) $p['price'], 2, '.', ''), 'active' => $active,
                'name' => '上传 ' . (int) $p['up_gb'] . ' GB + 下载 ' . (int) $p['down_gb'] . ' GB'];
        }
        return $out;
    }

    /** 后台保存：开关、流量包。已有流量包只能停售不能删。每月赠送量在后台「会员」里按等级设。 */
    public function saveSetting(array $in) {
        $gb = function ($v, $label) {
            $v = trim((string) $v);
            if (!preg_match('/^\d{1,6}$/', $v)) { throw new CloudFault('INVALID_INPUT', $label . '须为 0～999999 的整数 GB', 400); }
            return (int) $v;
        };
        $old = $this->plans(true);
        $plans = [];
        foreach ((array) ($in['plans'] ?? []) as $r) {
            if (!is_array($r)) { continue; }
            $key = trim((string) ($r['key'] ?? ''));
            if ($key === '' && trim((string) ($r['up_gb'] ?? '')) === '' && trim((string) ($r['down_gb'] ?? '')) === '') { continue; }
            $up = $gb($r['up_gb'] ?? '', '上传流量');
            $down = $gb($r['down_gb'] ?? '', '下载流量');
            if ($up + $down < 1) { throw new CloudFault('INVALID_INPUT', '流量包的上传、下载不能都是 0', 400); }
            $price = trim((string) ($r['price'] ?? ''));
            if (!preg_match('/^\d{1,6}(\.\d{1,2})?$/', $price) || (float) $price <= 0) {
                throw new CloudFault('INVALID_INPUT', '流量包价格须为大于 0、最多两位小数的金额', 400);
            }
            if ($key !== '' && !isset($old[$key])) { throw new CloudFault('INVALID_INPUT', '流量包不存在，请刷新后重试', 400); }
            if ($key === '') {
                $key = 't' . $up . '_' . $down;
                if (isset($old[$key]) || isset($plans[$key])) { throw new CloudFault('INVALID_INPUT', '已经有同样流量的套餐了', 400); }
            }
            $plans[$key] = ['key' => $key, 'up_gb' => $up, 'down_gb' => $down, 'price' => number_format((float) $price, 2, '.', ''), 'active' => !empty($r['active'])];
        }
        foreach ($old as $k => $p) {
            if (!isset($plans[$k])) { throw new CloudFault('INVALID_INPUT', '已有流量包不能删除，不卖了请取消「开放」', 400); }
        }
        if (!array_filter($plans, function ($p) { return $p['active']; })) { throw new CloudFault('INVALID_INPUT', '至少开放一个流量包', 400); }
        uasort($plans, function ($a, $b) { return [$a['up_gb'], $a['down_gb']] <=> [$b['up_gb'], $b['down_gb']]; });
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        (new ProjectCloudService($this->db))->saveTrafficSetting([
            'online_enabled' => !empty($in['online_enabled']),
            'plans' => array_values($plans),
        ]);
    }

    public function onlineEnabled() {
        return !empty($this->setting()['online_enabled']);
    }

    // ------------------------------------------------------------------ 额度与用量

    public static function month($ts = null) {
        return date('Y-m', $ts === null ? time() : $ts);
    }

    private static function range($month) {
        $start = $month . '-01 00:00:00';
        return [$start, date('Y-m-d H:i:s', strtotime('+1 month', strtotime($start)))];
    }

    /** 机主会员等级每月送的流量（GB）：['tier','name','up','down']。没开会员是 0。 */
    public function memberFree($userId) {
        $ms = new MembershipService($this->db);
        $tier = $ms->tierOf((int) $userId);
        $conf = $tier === 'free' ? null : $ms->tier($tier);
        return ['tier' => $tier, 'name' => $ms->tierName($tier),
            'up' => $conf ? (int) ($conf['cloud_up_gb'] ?? 0) : 0, 'down' => $conf ? (int) ($conf['cloud_down_gb'] ?? 0) : 0];
    }

    /** 本月额度（字节）：会员赠送 + 本月买的流量包。 */
    public function allowance(array $license, $month = null) {
        $month = $month ?: self::month();
        $free = $this->memberFree((int) $license['user_id']);
        $up = $free['up'] * self::GB;
        $down = $free['down'] * self::GB;
        $r = $this->db->fetchOne('SELECT COALESCE(SUM(up_gb),0) AS u, COALESCE(SUM(down_gb),0) AS d FROM pm_cloud_traffic_subs WHERE license_id = ? AND month = ?', [(int) $license['id'], $month]);
        $up += (int) ($r['u'] ?? 0) * self::GB;
        $down += (int) ($r['d'] ?? 0) * self::GB;
        return ['up' => $up, 'down' => $down];
    }

    /** 本月已用（字节）。 */
    public function used($licenseId, $month = null) {
        [$columns, $params] = self::usageAggregate($month);
        // 计费文件占少数，先过滤再计算上传与下载。
        $row = $this->db->fetchOne("SELECT $columns FROM pm_cloud_files f WHERE f.license_id = ? AND f.metered = 1", [...$params, (int) $licenseId]);
        return ['up' => (int) ($row['up_used'] ?? 0), 'down' => (int) ($row['down_used'] ?? 0)];
    }

    /** 汇总列可与管理端的容量聚合共享一次文件表扫描。 */
    public static function usageAggregate($month = null): array {
        [$a, $b] = self::range($month ?: self::month());
        return [
            "COALESCE(SUM(CASE WHEN f.metered = 1 AND f.created_at >= ? AND f.created_at < ? AND (f.ready_at IS NOT NULL OR f.state = 'uploading') THEN f.size ELSE 0 END), 0) AS up_used,
             COALESCE(SUM(CASE WHEN f.metered = 1 AND f.landed_at >= ? AND f.landed_at < ? AND f.state <> 'rejected' THEN f.size ELSE 0 END), 0) AS down_used",
            [$a, $b, $a, $b],
        ];
    }

    public function left(array $license) {
        $a = $this->allowance($license);
        $u = $this->used((int) $license['id']);
        return ['up' => max(0, $a['up'] - $u['up']), 'down' => max(0, $a['down'] - $u['down'])];
    }

    /** 储存端在线时的云端上传：开关、上传流量够不够。不够抛 TRAFFIC_EXCEEDED。 */
    public function checkUpload(array $license, $size) {
        if (!$this->onlineEnabled()) {
            throw new CloudFault('ONLINE_CLOUD_OFF', '储存端在线，请直接上传到储存端（在线时云端上传没有开放）', 403);
        }
        $left = $this->left($license)['up'];
        if ($size > $left) {
            throw new CloudFault('TRAFFIC_EXCEEDED', '本月云端上传流量不够（还剩 ' . ProjectCloudService::human($left) . '），请机主在网站「储存端 · 项目云端」购买流量包', 409);
        }
    }

    /** 用户端、储存端、网站页面展示。 */
    public function view(array $license) {
        $a = $this->allowance($license);
        $u = $this->used((int) $license['id']);
        $month = self::month();
        $subs = $this->db->fetchAll('SELECT plan, up_gb, down_gb, price, auto_renew FROM pm_cloud_traffic_subs WHERE license_id = ? AND month = ? ORDER BY id', [(int) $license['id'], $month]) ?: [];
        $user = $this->db->fetchOne('SELECT balance FROM users WHERE id = ?', [(int) $license['user_id']]);
        $t = $this->setting();
        $free = $this->memberFree((int) $license['user_id']);
        return [
            'online_enabled' => !empty($t['online_enabled']),
            'month' => $month,
            'up_total' => $a['up'], 'up_used' => $u['up'], 'up_left' => max(0, $a['up'] - $u['up']),
            'down_total' => $a['down'], 'down_used' => $u['down'], 'down_left' => max(0, $a['down'] - $u['down']),
            'free_up_gb' => $free['up'], 'free_down_gb' => $free['down'], 'tier' => $free['tier'], 'tier_name' => $free['name'],
            'plans' => array_values($this->plans()),
            'subs' => array_map(function ($s) {
                return ['plan' => $s['plan'], 'up_gb' => (int) $s['up_gb'], 'down_gb' => (int) $s['down_gb'], 'price' => $s['price'], 'auto_renew' => (bool) $s['auto_renew']];
            }, $subs),
            'auto_renew' => (bool) array_filter($subs, function ($s) { return (int) $s['auto_renew'] === 1; }),
            'balance' => $user ? number_format((float) $user['balance'], 2, '.', '') : '0.00',
        ];
    }

    // ------------------------------------------------------------------ 购买

    /** 买一个流量包（当月有效，可叠加）。$autoRenew：下月起每月 1 号自动再买一个。 */
    public function buy(array $license, $userId, $planKey, $autoRenew) {
        if ((int) $license['user_id'] !== (int) $userId) { throw new CloudFault('FORBIDDEN', '只有储存端机主能购买流量包', 403); }
        $plans = $this->plans();
        if (!isset($plans[$planKey])) { throw new CloudFault('INVALID_INPUT', '没有这个流量包', 400); }
        $p = $plans[$planKey];
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $acc = (new ProjectCloudService($this->db))->access($license);
        if (!$acc['upload']) { throw new CloudFault('CLOUD_READONLY', $acc['notice'] !== '' ? $acc['notice'] : '这台储存端还没开通云端', 403); }
        $month = self::month();
        $this->db->beginTransaction();
        try {
            $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [(int) $userId]);
            $price = (float) $p['price'];
            if (!$u || (float) $u['balance'] + 0.00001 < $price) {
                throw new CloudFault('BALANCE_INSUFFICIENT', '余额不足，需要 ¥' . $p['price'] . '，请先充值', 409);
            }
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$price, (int) $userId]);
            $this->db->execute('INSERT INTO transactions (user_id, type, amount, description, created_at) VALUES (?, ?, ?, ?, NOW())',
                [(int) $userId, 'consume', $price, 'XT项目管理云端流量包 ' . $p['name'] . '（' . $month . '）']);
            if ($autoRenew) {
                // 一台储存端只留一个自动续费的流量包
                $this->db->execute('UPDATE pm_cloud_traffic_subs SET auto_renew = 0 WHERE license_id = ? AND month = ?', [(int) $license['id'], $month]);
            }
            $this->db->execute('INSERT INTO pm_cloud_traffic_subs (license_id, user_id, plan, up_gb, down_gb, price, month, auto_renew) VALUES (?, ?, ?, ?, ?, ?, ?, ?)',
                [(int) $license['id'], (int) $userId, $p['key'], $p['up_gb'], $p['down_gb'], $p['price'], $month, $autoRenew ? 1 : 0]);
            $msg = '已购买云端流量包 ' . $p['name'] . '，' . $month . ' 月内有效' . ($autoRenew ? '，每月 1 号自动续费 ¥' . $p['price'] : '');
            $this->notify((int) $userId, 'purchase', $msg . '，扣费 ¥' . $p['price'] . '。');
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        return ['message' => $msg, 'charged' => $p['price']];
    }

    public function cancel(array $license, $userId) {
        if ((int) $license['user_id'] !== (int) $userId) { throw new CloudFault('FORBIDDEN', '只有储存端机主能操作', 403); }
        $this->db->execute('UPDATE pm_cloud_traffic_subs SET auto_renew = 0 WHERE license_id = ? AND month = ?', [(int) $license['id'], self::month()]);
        return ['message' => '已取消流量包自动续费，本月已买的照常用到月底'];
    }

    /** 定时任务：每月 1 号起，把上月勾了自动续费的流量包按现价再买一个；余额不够或云端不能用了就停。 */
    public function renewAll() {
        $cur = self::month();
        $prev = self::month(strtotime('-1 month', strtotime($cur . '-01')));
        $plans = $this->plans(true);
        $out = ['renewed' => 0, 'stopped' => 0];
        require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
        $cloud = new ProjectCloudService($this->db);
        foreach ($this->db->fetchAll('SELECT * FROM pm_cloud_traffic_subs WHERE month = ? AND auto_renew = 1 AND renewed = 0', [$prev]) ?: [] as $s) {
            $this->db->execute('UPDATE pm_cloud_traffic_subs SET renewed = 1 WHERE id = ?', [(int) $s['id']]);
            $lic = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [(int) $s['license_id']]);
            $p = $plans[$s['plan']] ?? null;
            $stop = function ($why) use ($s, &$out) {
                $this->notify((int) $s['user_id'], 'system', 'XT项目管理云端流量包没有自动续费：' . $why . '。需要时可在网站「储存端 · 项目云端」重新购买。');
                $out['stopped']++;
            };
            if (!$lic || (int) $lic['user_id'] !== (int) $s['user_id'] || !$p) { $stop('储存端或流量包已不存在'); continue; }
            if (!$cloud->access($lic)['upload']) { $stop('云端已不能使用'); continue; }
            try {
                $this->buy($lic, (int) $s['user_id'], $p['key'], true);
                $out['renewed']++;
            } catch (CloudFault $e) {
                $stop($e->getMessage());
            }
        }
        return $out;
    }

    private function notify($userId, $type, $msg) {
        $this->db->execute('INSERT INTO notifications (user_id, type, message, is_read) VALUES (?, ?, ?, 0)', [(int) $userId, $type, $msg]);
    }
}
