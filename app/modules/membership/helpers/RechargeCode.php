<?php

declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/RechargeCodeException.php';
require_once __DIR__ . '/RedeemAttempts.php';

/**
 * 充值卡密：批量生成、哈希入库、登录后一次性核销、作废未用码。
 * 未使用时保留明文供后台再复制；兑换或作废后清空明文。日志不写明文。无有效期。
 * 模块：充值卡密。
 */
class RechargeCode
{
    public const STATUS_UNUSED = 'unused';
    public const STATUS_USED = 'used';
    public const STATUS_REVOKED = 'revoked';
    public const MAX_AMOUNT = 10000.0;
    public const MAX_COUNT = 50;
    public const INVALID_MESSAGE = '无效或已使用';
    public const LOCKED_MESSAGE = '尝试次数过多，请稍后再试';

    /**
     * 规范化用户输入：去空白与横线，转大写。
     */
    public static function normalize(string $plain): string
    {
        $plain = strtoupper(trim($plain));
        return str_replace([' ', '-', '_'], '', $plain);
    }

    /**
     * @param string $plain 已规范化或原始卡密
     */
    public static function hash(string $plain): string
    {
        return hash('sha256', self::normalize($plain));
    }

    /**
     * 校验面额：大于 0、不超过上限、最多两位小数。
     *
     * @return string DECIMAL 字符串
     */
    public static function normalizeAmount($amount): string
    {
        $raw = trim((string) $amount);
        if ($raw === '' || !preg_match('/^\d+(\.\d{1,2})?$/', $raw)) {
            throw new RechargeCodeException('INPUT', '请输入有效金额（最多两位小数）');
        }
        $value = (float) $raw;
        if ($value <= 0 || $value > self::MAX_AMOUNT) {
            throw new RechargeCodeException('INPUT', '金额须大于 0 且不超过 ' . (int) self::MAX_AMOUNT);
        }
        return number_format($value, 2, '.', '');
    }

    /**
     * 批量生成。明文写入未使用行，后台可再次复制。
     *
     * @param mixed  $db
     * @param mixed  $amount
     * @param mixed  $count
     * @param string $note
     * @param int    $createdBy
     * @return array{batch_id:string,amount:string,count:int,codes:list<array{id:int,plain:string}>}
     */
    public static function generate($db, $amount, $count, string $note, int $createdBy): array
    {
        Schema::ensure($db);
        $amountStr = self::normalizeAmount($amount);
        $n = (int) $count;
        if ($n < 1 || $n > self::MAX_COUNT) {
            throw new RechargeCodeException('INPUT', '张数须为 1～' . self::MAX_COUNT);
        }
        $note = trim($note);
        if (function_exists('mb_substr')) {
            $note = mb_substr($note, 0, 80);
        } else {
            $note = substr($note, 0, 80);
        }

        $batchId = strtoupper(bin2hex(random_bytes(8)));
        $codes = [];
        $db->beginTransaction();
        try {
            for ($i = 0; $i < $n; $i++) {
                $plain = self::newPlain();
                $db->execute(
                    'INSERT INTO recharge_codes (code_hash, code_plain, amount, status, batch_id, note, created_by)
                     VALUES (?, ?, ?, ?, ?, ?, ?)',
                    [
                        self::hash($plain),
                        $plain,
                        $amountStr,
                        self::STATUS_UNUSED,
                        $batchId,
                        $note,
                        $createdBy > 0 ? $createdBy : null,
                    ]
                );
                $codes[] = [
                    'id' => (int) $db->lastInsertId(),
                    'plain' => $plain,
                ];
            }
            $db->commit();
        } catch (\Exception $e) {
            $db->rollBack();
            if ($e instanceof RechargeCodeException) {
                throw $e;
            }
            throw new RechargeCodeException('INPUT', '生成失败，请重试');
        }

        return [
            'batch_id' => $batchId,
            'amount' => $amountStr,
            'count' => $n,
            'codes' => $codes,
        ];
    }

    /**
     * 登录用户核销一张未使用卡密，加余额并记流水。
     *
     * @param mixed $db
     * @param int   $userId
     * @param string $plain
     * @return array{id:int,amount:string,balance:string}
     */
    public static function redeem($db, int $userId, string $plain): array
    {
        Schema::ensure($db);
        if ($userId < 1) {
            throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
        }
        if (RedeemAttempts::isLocked($db, $userId)) {
            throw new RechargeCodeException('LOCKED', self::LOCKED_MESSAGE);
        }

        $normalized = self::normalize($plain);
        if ($normalized === '' || !preg_match('/^RC[0-9A-F]{32}$/', $normalized)) {
            RedeemAttempts::recordFailure($db, $userId);
            throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
        }

        $codeId = 0;
        $amountStr = '0.00';
        $balanceStr = '0.00';
        $db->beginTransaction();
        try {
            $row = $db->fetchOne(
                'SELECT id, amount, status FROM recharge_codes WHERE code_hash = ? FOR UPDATE',
                [self::hash($normalized)]
            );
            if (!$row || ($row['status'] ?? '') !== self::STATUS_UNUSED) {
                $db->rollBack();
                RedeemAttempts::recordFailure($db, $userId);
                throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
            }

            $codeId = (int) $row['id'];
            $amountStr = number_format((float) $row['amount'], 2, '.', '');
            $db->execute('UPDATE users SET balance = balance + ? WHERE id = ?', [$amountStr, $userId]);
            $db->execute(
                'INSERT INTO transactions (user_id, operator_id, type, amount, description, created_at)
                 VALUES (?, NULL, ?, ?, ?, NOW())',
                [$userId, 'recharge', $amountStr, '卡密充值 #' . $codeId]
            );
            $marked = $db->execute(
                'UPDATE recharge_codes SET status = ?, used_by = ?, used_at = NOW(), code_plain = NULL WHERE id = ? AND status = ?',
                [self::STATUS_USED, $userId, $codeId, self::STATUS_UNUSED]
            );
            if ($marked < 1) {
                $db->rollBack();
                RedeemAttempts::recordFailure($db, $userId);
                throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
            }
            $fresh = $db->fetchOne('SELECT balance FROM users WHERE id = ?', [$userId]);
            if (!$fresh) {
                $db->rollBack();
                throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
            }
            $balanceStr = number_format((float) ($fresh['balance'] ?? 0), 2, '.', '');
            $db->commit();
        } catch (RechargeCodeException $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw $e;
        } catch (\Exception $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw new RechargeCodeException('INVALID', self::INVALID_MESSAGE);
        }

        RedeemAttempts::clear($db, $userId);

        return [
            'id' => $codeId,
            'amount' => $amountStr,
            'balance' => $balanceStr,
        ];
    }

    /**
     * 作废未使用的卡密。已使用的不改余额。
     *
     * @param mixed $db
     * @param int   $id
     */
    public static function revokeUnused($db, int $id): void
    {
        Schema::ensure($db);
        if ($id < 1) {
            throw new RechargeCodeException('INPUT', '卡密不存在');
        }
        $n = $db->execute(
            'UPDATE recharge_codes SET status = ?, revoked_at = NOW(), code_plain = NULL WHERE id = ? AND status = ?',
            [self::STATUS_REVOKED, $id, self::STATUS_UNUSED]
        );
        if ($n < 1) {
            throw new RechargeCodeException('INPUT', '只能作废未使用的卡密');
        }
    }

    /**
     * 给未使用且没有明文的卡密换发新码（原码无法还原时用）。
     *
     * @param mixed $db
     * @param int   $id
     * @return array{id:int,plain:string,amount:string,batch_id:string}
     */
    public static function reissue($db, int $id): array
    {
        Schema::ensure($db);
        if ($id < 1) {
            throw new RechargeCodeException('INPUT', '卡密不存在');
        }
        $plain = '';
        $row = null;
        $db->beginTransaction();
        try {
            $row = $db->fetchOne(
                'SELECT id, amount, status, batch_id FROM recharge_codes WHERE id = ? FOR UPDATE',
                [$id]
            );
            if (!$row || ($row['status'] ?? '') !== self::STATUS_UNUSED) {
                throw new RechargeCodeException('INPUT', '只能为未使用的卡密补出');
            }
            $plain = self::replacePlain($db, $id);
            $db->commit();
        } catch (RechargeCodeException $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw $e;
        } catch (\Exception $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw new RechargeCodeException('INPUT', '补出失败，请重试');
        }

        return [
            'id' => $id,
            'plain' => $plain,
            'amount' => number_format((float) $row['amount'], 2, '.', ''),
            'batch_id' => (string) $row['batch_id'],
        ];
    }

    /**
     * 为本批（或全部）未使用且无明文的卡密换发新码。
     *
     * @param mixed       $db
     * @param string|null $batchId 空则处理全部缺失明文的未使用码
     * @return list<array{id:int,plain:string}>
     */
    public static function reissueMissingPlain($db, $batchId = null): array
    {
        Schema::ensure($db);
        $sql = 'SELECT id FROM recharge_codes
                WHERE status = ? AND (code_plain IS NULL OR code_plain = \'\')';
        $params = [self::STATUS_UNUSED];
        $batchId = strtoupper(trim((string) $batchId));
        if ($batchId !== '') {
            $sql .= ' AND batch_id = ?';
            $params[] = $batchId;
        }
        $sql .= ' ORDER BY id ASC';
        $rows = $db->fetchAll($sql, $params) ?: [];
        if (!$rows) {
            throw new RechargeCodeException('INPUT', '没有需要补出的卡密');
        }

        $codes = [];
        $db->beginTransaction();
        try {
            foreach ($rows as $row) {
                $id = (int) $row['id'];
                $codes[] = [
                    'id' => $id,
                    'plain' => self::replacePlain($db, $id),
                ];
            }
            $db->commit();
        } catch (RechargeCodeException $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw $e;
        } catch (\Exception $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            throw new RechargeCodeException('INPUT', '补出失败，请重试');
        }

        return $codes;
    }

    /**
     * 后台列表。未使用行可带明文供复制。
     *
     * @param mixed  $db
     * @param string $status unused|used|revoked|空
     * @return list<array<string,mixed>>
     */
    public static function listRecent($db, string $status = '', int $limit = 300): array
    {
        Schema::ensure($db);
        $limit = max(1, min(500, $limit));
        $sql = 'SELECT c.id, c.code_plain, c.amount, c.status, c.batch_id, c.note, c.created_at, c.used_at, c.revoked_at,
                       c.used_by, u.username AS used_by_name
                FROM recharge_codes c
                LEFT JOIN users u ON u.id = c.used_by';
        $params = [];
        if (in_array($status, [self::STATUS_UNUSED, self::STATUS_USED, self::STATUS_REVOKED], true)) {
            $sql .= ' WHERE c.status = ?';
            $params[] = $status;
        }
        $sql .= ' ORDER BY c.id DESC LIMIT ' . $limit;
        return $db->fetchAll($sql, $params) ?: [];
    }

    /**
     * 未使用行换成新明文与哈希。须在事务内调用。
     *
     * @param mixed $db
     */
    private static function replacePlain($db, int $id): string
    {
        $plain = self::newPlain();
        $n = $db->execute(
            'UPDATE recharge_codes SET code_hash = ?, code_plain = ? WHERE id = ? AND status = ?',
            [self::hash($plain), $plain, $id, self::STATUS_UNUSED]
        );
        if ($n < 1) {
            throw new RechargeCodeException('INPUT', '只能为未使用的卡密补出');
        }
        return $plain;
    }

    /**
     * RC + 32 位大写 hex。
     */
    private static function newPlain(): string
    {
        return 'RC' . strtoupper(bin2hex(random_bytes(16)));
    }
}
