<?php

declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/**
 * 网页卡密兑换失败限速：按用户 + IP 计数，10 分钟 5 次后锁 15 分钟。
 * 复用 login_attempts 表，key 前缀 redeem，不抛桌面异常。
 * 模块：充值卡密。
 */
class RedeemAttempts
{
    public const WINDOW_SECONDS = 600;
    public const MAX_ATTEMPTS = 5;
    public const LOCK_SECONDS = 900;

    /**
     * 是否仍在锁定期。
     *
     * @param mixed $db
     * @param int   $userId
     */
    public static function isLocked($db, int $userId): bool
    {
        Schema::ensure($db);
        $row = $db->fetchOne(
            'SELECT locked_until FROM login_attempts WHERE key_hash = ?',
            [self::keyHash($userId)]
        );
        if (!$row || empty($row['locked_until'])) {
            return false;
        }
        $until = strtotime((string) $row['locked_until']);
        return $until !== false && $until > time();
    }

    /**
     * 记一次失败；达到阈值则加锁。
     *
     * @param mixed $db
     * @param int   $userId
     */
    public static function recordFailure($db, int $userId): void
    {
        Schema::ensure($db);
        $hash = self::keyHash($userId);
        $row = $db->fetchOne('SELECT * FROM login_attempts WHERE key_hash = ?', [$hash]);
        $now = time();
        $attempts = 1;
        if ($row) {
            $updated = strtotime((string) ($row['updated_at'] ?? ''));
            if ($updated && $updated > $now - self::WINDOW_SECONDS) {
                $attempts = ((int) $row['attempts']) + 1;
            }
        }
        $lockedUntil = null;
        if ($attempts >= self::MAX_ATTEMPTS) {
            $lockedUntil = date('Y-m-d H:i:s', $now + self::LOCK_SECONDS);
        }
        if ($row) {
            $db->execute(
                'UPDATE login_attempts SET attempts = ?, locked_until = ?, updated_at = NOW() WHERE id = ?',
                [$attempts, $lockedUntil, $row['id']]
            );
        } else {
            $db->execute(
                'INSERT INTO login_attempts (key_hash, attempts, locked_until) VALUES (?, ?, ?)',
                [$hash, $attempts, $lockedUntil]
            );
        }
    }

    /**
     * 兑换成功后清计数。
     *
     * @param mixed $db
     * @param int   $userId
     */
    public static function clear($db, int $userId): void
    {
        Schema::ensure($db);
        $db->execute('DELETE FROM login_attempts WHERE key_hash = ?', [self::keyHash($userId)]);
    }

    /**
     * @param int $userId
     */
    private static function keyHash(int $userId): string
    {
        return hash('sha256', 'redeem|' . $userId . '|' . ServerEnroll::clientIp());
    }
}
