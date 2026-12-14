<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/**
 * 桌面登录/注册失败限速：按 IP+邮箱计数，10 分钟 5 次后锁 15 分钟。
 * 模块：桌面认证。不用于网页表单。
 */
class LoginAttempts
{
    const WINDOW_SECONDS = 600;
    const MAX_ATTEMPTS = 5;
    const LOCK_SECONDS = 900;

    /**
     * 若已锁定则抛出 LOGIN_LOCKED。
     *
     * @param mixed  $db
     * @param string $email
     * @return void
     */
    public static function assertNotLocked($db, $email)
    {
        Schema::ensure($db);
        $row = $db->fetchOne(
            'SELECT * FROM login_attempts WHERE key_hash = ?',
            [self::keyHash($email)]
        );
        if (!$row || empty($row['locked_until'])) {
            return;
        }
        $until = strtotime($row['locked_until']);
        if ($until && $until > time()) {
            throw new DesktopApiException(
                'LOGIN_LOCKED',
                '尝试次数过多，请稍后再试',
                423,
                ['retry_after' => $until - time()]
            );
        }
    }

    /**
     * 记一次失败；达到阈值则加锁。
     *
     * @param mixed  $db
     * @param string $email
     * @return void
     */
    public static function recordFailure($db, $email)
    {
        Schema::ensure($db);
        $hash = self::keyHash($email);
        $row = $db->fetchOne('SELECT * FROM login_attempts WHERE key_hash = ?', [$hash]);
        $now = time();
        $attempts = 1;
        if ($row) {
            $updated = strtotime($row['updated_at'] ?? '');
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
        if ($lockedUntil !== null) {
            throw new DesktopApiException(
                'LOGIN_LOCKED',
                '尝试次数过多，请稍后再试',
                423,
                ['retry_after' => self::LOCK_SECONDS]
            );
        }
    }

    /**
     * 登录/注册成功后清计数。
     *
     * @param mixed  $db
     * @param string $email
     * @return void
     */
    public static function clear($db, $email)
    {
        Schema::ensure($db);
        $db->execute('DELETE FROM login_attempts WHERE key_hash = ?', [self::keyHash($email)]);
    }

    /**
     * @param string $email
     * @return string
     */
    private static function keyHash($email)
    {
        $ip = ServerEnroll::clientIp();
        return hash('sha256', $ip . '|' . strtolower(trim((string) $email)));
    }
}
