<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';
use App\Helpers\DesktopApiException as Fault;

/** 金额使用整数：1 元 = 1,000,000 units；主余额以分入账，尾数累计而不舍弃。 */
class PrintBillingService
{
    private $db;
    private static $ensured = false;
    public function __construct($db) { $this->db = $db; }
    public function ensure() {
        if (self::$ensured) return;
        $migrations = [DB_DIR . '/migrations/20261027_paid_print.sql', DB_DIR . '/migrations/20261027_paid_print_users.sql'];
        \App\Helpers\Schema::once($this->db, 'paid_print', array_merge([__FILE__], $migrations), function () { $this->createTables(); });
        // 会员表的建表语句会让 MySQL 隐式提交，必须在打开事务前跑完（authorize 事务里要查会员）
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        (new MembershipService($this->db))->ensure();
        self::$ensured = true;
    }
    private function createTables() {
        foreach (explode(";\n", file_get_contents(DB_DIR . '/migrations/20261027_paid_print.sql')) as $sql) {
            if (trim($sql) !== '') $this->db->execute($sql);
        }
        // 服务端用户列表：哪些用户添加过哪台打印机；份数单独记（pages 已含份数）
        if (!$this->db->fetchOne("SHOW TABLES LIKE 'print_printer_users'")) {
            foreach (explode(";\n", file_get_contents(DB_DIR . '/migrations/20261027_paid_print_users.sql')) as $sql) {
                if (trim($sql) !== '') $this->db->execute($sql);
            }
        }
        if (!$this->db->fetchOne("SHOW COLUMNS FROM print_jobs LIKE 'copies'")) {
            $this->db->execute('ALTER TABLE print_jobs ADD COLUMN copies INT DEFAULT NULL AFTER pages');
        }
    }
    /** 收费打印共享端（收款方）需要 Ultra 会员；管理员不限。测试可注入 $memberCheck。 */
    public $memberCheck = null;
    private function ownerIsMember($owner) {
        if ($this->memberCheck) return (bool)call_user_func($this->memberCheck, $owner);
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        return (new MembershipService($this->db))->shareAccess((int)$owner)['allowed'];
    }
    private function requireOwnerMember($owner) {
        if (!$this->ownerIsMember($owner)) throw new Fault('MEMBERSHIP_REQUIRED', '收费打印共享端（收款）需要购买共享端使用权或开通 Ultra 会员，请在网站购买后再开启共享', 403);
    }
    public static function cents($value) {
        if (!is_scalar($value) || !preg_match('/^([0-9]{1,8})(?:\.([0-9]{1,2}))?$/D', (string)$value, $m)) {
            throw new Fault('INVALID_INPUT', '金额须为最多两位小数的非负金额');
        }
        return (int)$m[1] * 100 + (int)str_pad($m[2] ?? '', 2, '0');
    }
    public static function money($cents) { return intdiv($cents, 100) . '.' . str_pad((string)($cents % 100), 2, '0', STR_PAD_LEFT); }
    public static function exact($units) { return intdiv($units, 1000000) . '.' . str_pad((string)($units % 1000000), 6, '0', STR_PAD_LEFT); }
    public function settings() {
        $this->ensure();
        $row = $this->db->fetchOne('SELECT `value` FROM settings WHERE `key` = ?', ['print_fee']);
        $cfg = $row ? json_decode($row['value'], true) : [];
        $bps = (int)($cfg['bps'] ?? 0);
        if ($bps < 0 || $bps > 10000) throw new Fault('CONFIG_INVALID', '打印手续费配置无效', 503);
        return ['enabled' => !empty($cfg['enabled']), 'bps' => $bps, 'percent' => self::money($bps)];
    }
    public function saveSettings(array $input) {
        $bps = self::cents($input['percent'] ?? '0');
        if ($bps > 10000) throw new Fault('INVALID_INPUT', '手续费须为 0%～100%');
        $value = json_encode(['enabled' => !empty($input['enabled']), 'bps' => $bps]);
        $this->db->execute('INSERT INTO settings (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = ?', ['print_fee', $value, $value]);
    }
    private function id($value, $length = 32) {
        if (!is_string($value) || !preg_match('/^[a-f0-9]{' . $length . '}$/D', $value)) throw new Fault('INVALID_INPUT', '任务或打印机编号无效');
        return $value;
    }
    private function text($v, $max = 200) {
        if (!is_string($v) || trim($v) === '' || mb_strlen($v) > $max || preg_match('/[\x00-\x1f]/', $v)) throw new Fault('INVALID_INPUT', '打印机或文档名称无效');
        return trim($v);
    }
    private function transaction($fn) {
        $this->db->beginTransaction();
        try { $out = $fn(); $this->db->commit(); return $out; }
        catch (\Throwable $e) { $this->db->rollBack(); throw $e; }
    }
    public function register($owner, array $b) {
        $this->ensure();
        $install = $this->id($b['install_id'] ?? '');
        $name = $this->text($b['printer_name'] ?? '');
        $price = self::cents($b['unit_price'] ?? '');
        if ($price < 1 || $price > 1000000) throw new Fault('INVALID_INPUT', '每页单价须为 0.01～10000 元');
        if (!empty($b['active'])) $this->requireOwnerMember($owner);
        return $this->transaction(function () use ($owner, $install, $name, $price, $b) {
            // 同一账户的注册串行化，首次并发注册不会生成两个 ID。
            if (!$this->db->fetchOne('SELECT id FROM users WHERE id = ? FOR UPDATE', [$owner])) throw new Fault('TOKEN_INVALID', '账户不存在', 401);
            $row = $this->db->fetchOne('SELECT * FROM print_printers WHERE owner_id = ? AND install_id = ? AND printer_name = ?', [$owner, $install, $name]);
            $active = empty($b['active']) ? 0 : 1;
            if ($row) {
                $this->db->execute('UPDATE print_printers SET unit_cents = ?, active = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?', [$price, $active, $row['id']]);
                $id = $row['id'];
            } else {
                $id = bin2hex(random_bytes(16));
                $this->db->execute('INSERT INTO print_printers (id, owner_id, install_id, printer_name, unit_cents, active) VALUES (?, ?, ?, ?, ?, ?)', [$id, $owner, $install, $name, $price, $active]);
            }
            return ['id' => $id, 'owner_id' => $owner, 'unit_price' => self::money($price)];
        });
    }
    public function printer($id) {
        $this->ensure();
        $row = $this->db->fetchOne('SELECT * FROM print_printers WHERE id = ? AND active = 1', [$this->id($id)]);
        if (!$row) throw new Fault('PRINTER_UNAVAILABLE', '收费打印机已关闭或不存在', 409);
        if (!$this->ownerIsMember((int)$row['owner_id'])) throw new Fault('OWNER_NOT_MEMBER', '共享方的共享端使用权或 Ultra 会员已到期，这台收费打印机暂停接单', 409);
        return $row;
    }
    public function access($payer, $id) {
        $p = $this->printer($id);
        $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ?', [$payer]);
        if (!$u || self::cents($u['balance']) < (int)$p['unit_cents']) throw new Fault('BALANCE_INSUFFICIENT', '余额不足一页打印费，请先充值', 402);
        // 用户端添加或修复这台打印机：记进服务端的用户列表（收款人自己不算）
        if ((int)$p['owner_id'] !== (int)$payer) $this->seen($p, $payer);
        return ['id' => $p['id'], 'owner_id' => (int)$p['owner_id'], 'unit_price' => self::money((int)$p['unit_cents']), 'balance' => $u['balance']];
    }
    /** 使用端用本站登录令牌授权确切文档、页数和价格。授权票只能由该打印机的共享方核销。 */
    public function authorize($payer, $tokenId, array $b) {
        $this->ensure();
        $printerId = $this->id($b['printer_id'] ?? '');
        $request = $this->id($b['request_id'] ?? '', 64);
        $digest = $this->id($b['digest'] ?? '', 64);
        $pages = filter_var($b['pages'] ?? null, FILTER_VALIDATE_INT);
        if (!$pages || $pages < 1 || $pages > 10000) throw new Fault('INVALID_INPUT', '单份打印须为 1～10000 页');
        $price = self::cents($b['unit_price'] ?? '');
        $doc = $this->text($b['document_name'] ?? '远程打印');
        // 份数只用于展示（pages 已含份数）；旧版用户端不传
        $copies = null;
        if (isset($b['copies'])) {
            $copies = filter_var($b['copies'], FILTER_VALIDATE_INT);
            if (!$copies || $copies < 1 || $copies > 999 || $pages % $copies !== 0) throw new Fault('INVALID_INPUT', '打印份数无效');
        }
        return $this->transaction(function () use ($payer, $tokenId, $printerId, $request, $digest, $pages, $price, $doc, $copies) {
            // 所有扣款按任务 → 打印机 → 账户顺序加锁。
            $row = $this->db->fetchOne('SELECT * FROM print_jobs WHERE payer_id = ? AND request_id = ? FOR UPDATE', [$payer, $request]);
            if ($row) {
                if ($row['printer_id'] !== $printerId || $row['digest'] !== $digest || (int)$row['pages'] !== $pages || (int)$row['unit_cents'] !== $price) throw new Fault('JOB_CONFLICT', '同一打印任务的内容或价格发生变化', 409);
                if ($row['status'] !== 'authorized') return $this->publicJob($row);
            }
            $p = $this->db->fetchOne('SELECT * FROM print_printers WHERE id = ? FOR UPDATE', [$printerId]);
            if (!$p || !$p['active']) throw new Fault('PRINTER_UNAVAILABLE', '收费打印机已关闭', 409);
            if (!$this->ownerIsMember((int)$p['owner_id'])) throw new Fault('OWNER_NOT_MEMBER', '共享方的共享端使用权或 Ultra 会员已到期，这台收费打印机暂停接单', 409);
            if ((int)$p['owner_id'] === $payer) throw new Fault('SELF_PRINT', '收费版不允许用收款账户向自己付费，请使用另一个账户');
            if ((int)$p['unit_cents'] !== $price) throw new Fault('PRICE_CHANGED', '每页价格已变更，请在客户端重新添加这台打印机确认价格', 409);
            $gross = $price * $pages;
            if ($gross > 9999999999) throw new Fault('INVALID_INPUT', '单份打印金额超过上限');
            $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [$payer]);
            if (!$u || self::cents($u['balance']) < $gross) throw new Fault('BALANCE_INSUFFICIENT', '余额不足整份打印费用，请先充值', 402);
            $cfg = $this->settings();
            $bps = $row ? (int)$row['fee_bps'] : ($cfg['enabled'] ? $cfg['bps'] : 0);
            $fee = $gross * $bps; // 分 × 万分率，恰好等于百万分之一元。
            $grant = bin2hex(random_bytes(32));
            $expires = date('Y-m-d H:i:s', time() + 600);
            $id = $row ? $row['id'] : bin2hex(random_bytes(16));
            if ($row) {
                $this->db->execute('UPDATE print_jobs SET grant_hash = ?, expires_at = ?, payer_token_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?', [hash('sha256', $grant), $expires, $tokenId, $id]);
            } else {
                $this->db->execute('INSERT INTO print_jobs (id, payer_id, payer_token_id, owner_id, printer_id, printer_name, request_id, digest, pages, copies, unit_cents, gross_cents, fee_bps, fee_units, income_units, grant_hash, expires_at, document_name) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)', [$id, $payer, $tokenId, (int)$p['owner_id'], $printerId, $p['printer_name'], $request, $digest, $pages, $copies, $price, $gross, $bps, $fee, $gross * 10000 - $fee, hash('sha256', $grant), $expires, $doc]);
            }
            $this->seen($p, $payer);
            $row = $this->db->fetchOne('SELECT * FROM print_jobs WHERE id = ?', [$id]);
            return $this->publicJob($row) + ['grant' => $grant];
        });
    }
    private function publicJob(array $j) {
        return ['id' => $j['id'], 'printer_id' => $j['printer_id'], 'status' => $j['status'], 'pages' => (int)$j['pages'], 'gross' => self::money((int)$j['gross_cents']), 'fee' => self::exact((int)$j['fee_units']), 'income' => self::exact((int)$j['income_units'])];
    }
    private function ownedJob($owner, $id) {
        $j = $this->db->fetchOne('SELECT * FROM print_jobs WHERE id = ? FOR UPDATE', [$this->id($id)]);
        if (!$j || (int)$j['owner_id'] !== $owner) throw new Fault('FORBIDDEN', '此打印任务不属于当前共享账户', 403);
        return $j;
    }
    public function reserve($owner, array $b) {
        $this->ensure();
        return $this->transaction(function () use ($owner, $b) {
            $j = $this->ownedJob($owner, $b['id'] ?? '');
            $grant = $this->id($b['grant'] ?? '', 64);
            if (!hash_equals($j['grant_hash'], hash('sha256', $grant)) || $j['digest'] !== ($b['digest'] ?? '') || (int)$j['pages'] !== ($b['pages'] ?? null) || $j['printer_id'] !== ($b['printer_id'] ?? '')) throw new Fault('GRANT_INVALID', '打印授权与文档、页数或打印机不符', 403);
            if ($j['status'] !== 'authorized') return $this->publicJob($j);
            if (strtotime($j['expires_at']) < time()) throw new Fault('GRANT_EXPIRED', '打印授权已过期，请重新提交', 409);
            $p = $this->db->fetchOne('SELECT * FROM print_printers WHERE id = ? FOR UPDATE', [$j['printer_id']]);
            if (!$p || !$p['active'] || (int)$p['owner_id'] !== $owner || (int)$p['unit_cents'] !== (int)$j['unit_cents']) throw new Fault('PRICE_CHANGED', '打印机价格或共享状态已变化', 409);
            $t = $this->db->fetchOne('SELECT * FROM desktop_tokens WHERE id = ? FOR UPDATE', [$j['payer_token_id']]);
            if (!$t || (int)$t['user_id'] !== (int)$j['payer_id'] || !empty($t['revoked_at']) || strtotime($t['expires_at']) < time() || strtotime($t['created_at']) + 90 * 86400 < time()) throw new Fault('TOKEN_INVALID', '打印用户已退出登录或登录过期', 401);
            $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [$j['payer_id']]);
            $amount = self::money((int)$j['gross_cents']);
            if (!$u || self::cents($u['balance']) < (int)$j['gross_cents']) throw new Fault('BALANCE_INSUFFICIENT', '打印用户余额不足', 402);
            $this->db->execute('UPDATE users SET balance = balance - ? WHERE id = ?', [$amount, $j['payer_id']]);
            $this->ledger((int)$j['payer_id'], 'consume', $amount, '打印消费 #' . $j['id'] . ' ' . $j['pages'] . '页');
            $this->db->execute("UPDATE print_jobs SET status = 'reserved', updated_at = CURRENT_TIMESTAMP WHERE id = ?", [$j['id']]);
            $j['status'] = 'reserved';
            return $this->publicJob($j);
        });
    }
    /** 此接口只有一次请求可取得提交许可；HTTP 丢响应也不再次发放许可。 */
    public function start($owner, $id) {
        $this->ensure();
        return $this->transaction(function () use ($owner, $id) {
            $j = $this->ownedJob($owner, $id);
            $permit = $j['status'] === 'reserved';
            if ($permit) {
                $this->db->execute("UPDATE print_jobs SET status = 'submitting', updated_at = CURRENT_TIMESTAMP WHERE id = ?", [$id]);
                $j['status'] = 'submitting';
            }
            return $this->publicJob($j) + ['permit' => $permit];
        });
    }
    public function finish($owner, $id, $success) {
        $this->ensure();
        return $this->transaction(function () use ($owner, $id, $success) {
            $j = $this->ownedJob($owner, $id);
            if (in_array($j['status'], ['succeeded', 'refunded'], true)) return $this->publicJob($j);
            if ($j['status'] !== 'submitting') throw new Fault('JOB_STATE', '任务状态不允许结算', 409);
            if ($success) $this->settle($j);
            else $this->db->execute("UPDATE print_jobs SET status = 'review', updated_at = CURRENT_TIMESTAMP WHERE id = ?", [$id]);
            $j['status'] = $success ? 'succeeded' : 'review';
            return $this->publicJob($j);
        });
    }
    private function ledger($user, $type, $amount, $desc) {
        $this->db->execute('INSERT INTO transactions (user_id, type, amount, description) VALUES (?, ?, ?, ?)', [$user, $type, $amount, $desc]);
    }
    private function settle(array $j) {
        // 锁主账户后更新尾数；其他余额业务始终只处理分，不会覆盖打印尾数。
        $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [$j['owner_id']]);
        if (!$u) throw new Fault('OWNER_MISSING', '收款账户不存在', 409);
        $r = $this->db->fetchOne('SELECT units FROM print_income_remainders WHERE user_id = ?', [$j['owner_id']]);
        $units = (int)($r['units'] ?? 0) + (int)$j['income_units'];
        $cents = intdiv($units, 10000);
        if (self::cents($u['balance']) + $cents > 9999999999) throw new Fault('BALANCE_LIMIT', '收款余额超过上限，请管理员核对', 409);
        if ($r) $this->db->execute('UPDATE print_income_remainders SET units = ? WHERE user_id = ?', [$units % 10000, $j['owner_id']]);
        else $this->db->execute('INSERT INTO print_income_remainders (user_id, units) VALUES (?, ?)', [$j['owner_id'], $units % 10000]);
        if ($cents > 0) {
            $this->db->execute('UPDATE users SET balance = balance + ? WHERE id = ?', [self::money($cents), $j['owner_id']]);
            $this->ledger((int)$j['owner_id'], 'recharge', self::money($cents), '打印收入 #' . $j['id'] . '（含累计尾数结转）');
        }
        $this->db->execute("UPDATE print_jobs SET status = 'succeeded', updated_at = CURRENT_TIMESTAMP WHERE id = ?", [$j['id']]);
    }
    public function resolve($admin, $id, $action, $note) {
        $this->ensure();
        $note = $this->text($note);
        if (!in_array($action, ['refund', 'settle'], true)) throw new Fault('INVALID_INPUT', '处理方式无效');
        return $this->transaction(function () use ($admin, $id, $action, $note) {
            $j = $this->db->fetchOne('SELECT * FROM print_jobs WHERE id = ? FOR UPDATE', [$this->id($id)]);
            if (!$j || !in_array($j['status'], ['reserved', 'submitting', 'review'], true)) throw new Fault('JOB_STATE', '仅能处理尚未结算的扣款任务', 409);
            if ($j['status'] === 'submitting' && $this->db->fetchOne('SELECT id FROM print_jobs WHERE id = ? AND updated_at > (CURRENT_TIMESTAMP - INTERVAL 15 MINUTE)', [$id])) throw new Fault('JOB_BUSY', '此任务可能仍在提交打印，请至少等待 15 分钟后再人工核对', 409);
            if ($action === 'settle') $this->settle($j);
            else {
                $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ? FOR UPDATE', [$j['payer_id']]);
                if (!$u || self::cents($u['balance']) + (int)$j['gross_cents'] > 9999999999) throw new Fault('BALANCE_LIMIT', '退款账户不存在或余额超限', 409);
                $amount = self::money((int)$j['gross_cents']);
                $this->db->execute('UPDATE users SET balance = balance + ? WHERE id = ?', [$amount, $j['payer_id']]);
                $this->ledger((int)$j['payer_id'], 'recharge', $amount, '打印退款 #' . $id);
                $this->db->execute("UPDATE print_jobs SET status = 'refunded', updated_at = CURRENT_TIMESTAMP WHERE id = ?", [$id]);
            }
            $this->db->execute('UPDATE print_jobs SET resolved_by = ?, resolution_note = ? WHERE id = ?', [$admin, $note, $id]);
        });
    }
    public function account($user) {
        $this->ensure();
        $u = $this->db->fetchOne('SELECT balance FROM users WHERE id = ?', [$user]);
        $r = $this->db->fetchOne('SELECT units FROM print_income_remainders WHERE user_id = ?', [$user]);
        return ['balance' => $u['balance'] ?? '0.00', 'remainder' => self::exact((int)($r['units'] ?? 0)), 'total' => self::exact(self::cents($u['balance'] ?? '0') * 10000 + (int)($r['units'] ?? 0))];
    }
    public function jobs($user = null, $page = 1, $status = '', $payer = 0) {
        $this->ensure();
        $clauses = []; $params = [];
        if ($user !== null && (int)$payer > 0) { $clauses[] = 'j.owner_id = ? AND j.payer_id = ?'; $params = [$user, (int)$payer]; }
        elseif ($user !== null) { $clauses[] = '(j.payer_id = ? OR j.owner_id = ?)'; $params = [$user, $user]; }
        if (in_array($status, ['authorized','reserved','submitting','review','succeeded','refunded'], true)) { $clauses[] = 'j.status = ?'; $params[] = $status; }
        $offset = (max(1, min(100000, (int)$page)) - 1) * 200;
        return $this->db->fetchAll('SELECT j.*, p.username AS payer_name, o.username AS owner_name FROM print_jobs j LEFT JOIN users p ON p.id = j.payer_id LEFT JOIN users o ON o.id = j.owner_id ' . ($clauses ? 'WHERE ' . implode(' AND ', $clauses) . ' ' : '') . 'ORDER BY j.created_at DESC, j.id DESC LIMIT 200 OFFSET ' . $offset, $params);
    }
    private function seen(array $p, $user) {
        $this->db->execute('INSERT INTO print_printer_users (printer_id, user_id, owner_id) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE last_seen_at = CURRENT_TIMESTAMP',
            [$p['id'], (int)$user, (int)$p['owner_id']]);
    }
    /** 邮箱只给共享方看个大概，能认出是谁即可。 */
    public static function maskEmail($email) {
        $email = (string)$email;
        $at = strpos($email, '@');
        if ($at === false) return '';
        $name = substr($email, 0, $at);
        return mb_substr($name, 0, 2) . '***' . substr($email, $at);
    }
    /** 服务端用户列表：添加过本账户收费打印机的用户，带已结算的打印汇总。 */
    public function ownerUsers($owner) {
        $this->ensure();
        $rows = $this->db->fetchAll(
            "SELECT u.id, u.username, u.email, MIN(pu.added_at) AS added_at, MAX(pu.last_seen_at) AS last_seen_at,
                GROUP_CONCAT(DISTINCT pp.printer_name ORDER BY pp.printer_name SEPARATOR '、') AS printers,
                (SELECT COUNT(*) FROM print_jobs j WHERE j.owner_id = ? AND j.payer_id = u.id AND j.status = 'succeeded') AS jobs,
                (SELECT COALESCE(SUM(j.pages), 0) FROM print_jobs j WHERE j.owner_id = ? AND j.payer_id = u.id AND j.status = 'succeeded') AS pages,
                (SELECT COALESCE(SUM(j.gross_cents), 0) FROM print_jobs j WHERE j.owner_id = ? AND j.payer_id = u.id AND j.status = 'succeeded') AS gross_cents,
                (SELECT COALESCE(SUM(j.income_units), 0) FROM print_jobs j WHERE j.owner_id = ? AND j.payer_id = u.id AND j.status = 'succeeded') AS income_units,
                (SELECT MAX(j.created_at) FROM print_jobs j WHERE j.owner_id = ? AND j.payer_id = u.id) AS last_print_at
             FROM print_printer_users pu JOIN users u ON u.id = pu.user_id LEFT JOIN print_printers pp ON pp.id = pu.printer_id
             WHERE pu.owner_id = ? GROUP BY u.id, u.username, u.email ORDER BY last_seen_at DESC LIMIT 500",
            [$owner, $owner, $owner, $owner, $owner, $owner]);
        return array_map(function ($r) {
            return ['user_id' => (int)$r['id'], 'username' => $r['username'], 'email' => self::maskEmail($r['email']), 'printers' => (string)$r['printers'],
                'added_at' => $r['added_at'], 'last_seen_at' => $r['last_seen_at'], 'last_print_at' => $r['last_print_at'],
                'jobs' => (int)$r['jobs'], 'pages' => (int)$r['pages'], 'gross' => self::money((int)$r['gross_cents']), 'income' => self::exact((int)$r['income_units'])];
        }, $rows);
    }
    /** 服务端打印明细：本账户打印机上的任务，可按用户筛选。 */
    public function ownerJobs($owner, $payer = 0, $page = 1) {
        $this->ensure();
        $params = [$owner];
        $where = 'j.owner_id = ?';
        if ((int)$payer > 0) { $where .= ' AND j.payer_id = ?'; $params[] = (int)$payer; }
        $offset = (max(1, min(100000, (int)$page)) - 1) * 200;
        $rows = $this->db->fetchAll("SELECT j.*, u.username AS payer_name FROM print_jobs j LEFT JOIN users u ON u.id = j.payer_id WHERE $where ORDER BY j.created_at DESC, j.id DESC LIMIT 200 OFFSET $offset", $params);
        return array_map(function ($j) {
            $copies = $j['copies'] === null ? null : (int)$j['copies'];
            return ['id' => $j['id'], 'created_at' => $j['created_at'], 'user_id' => (int)$j['payer_id'], 'username' => (string)$j['payer_name'],
                'printer' => $j['printer_name'], 'document' => $j['document_name'], 'pages' => (int)$j['pages'], 'copies' => $copies,
                'pages_per_copy' => $copies ? intdiv((int)$j['pages'], $copies) : null, 'unit_price' => self::money((int)$j['unit_cents']),
                'gross' => self::money((int)$j['gross_cents']), 'income' => self::exact((int)$j['income_units']), 'status' => $j['status'], 'status_text' => self::statusText($j['status'])];
        }, $rows);
    }
    public static function statusText($status) {
        return ['authorized' => '等待提交', 'reserved' => '已扣款', 'submitting' => '提交中', 'review' => '待核对', 'succeeded' => '已完成', 'refunded' => '已退款'][$status] ?? $status;
    }
    public function summary() {
        $this->ensure();
        return $this->db->fetchOne("SELECT COUNT(*) AS count, COALESCE(SUM(gross_cents),0) AS gross_cents, COALESCE(SUM(fee_units),0) AS fee_units, COALESCE(SUM(income_units),0) AS income_units FROM print_jobs WHERE status = 'succeeded'");
    }
}
