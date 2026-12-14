<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/**
 * 协助端令牌：XT远程修复助手用它拉「IP → 人员名称」。
 * 一网一发、库里只存 sha256、可吊销、记录最后使用。
 */
class AssistToken {
    // 协助端可能开着「自动 30 秒」检测，每次都会拉一遍，限流放宽到 120 次/小时。
    public const RATE_LIMIT = 120;
    public const RATE_WINDOW = 3600;

    public static function assertRateLimit($bucket = 'ip-names', $limit = 0) {
        $dir = ROOT_DIR . '/logs/assist-rate';
        if (!is_dir($dir)) {
            @mkdir($dir, 0755, true);
        }
        $safeIp = preg_replace('/[^0-9a-fA-F:.]/', '_', ServerEnroll::clientIp());
        $bucket = preg_replace('/[^a-z0-9-]/', '_', (string) $bucket);
        $file = $dir . '/' . $bucket . '-' . $safeIp . '.log';
        $now = time();
        $max = (int) $limit > 0 ? (int) $limit : self::RATE_LIMIT;
        $kept = [];
        if (is_file($file)) {
            foreach ((array) @file($file, FILE_IGNORE_NEW_LINES | FILE_SKIP_EMPTY_LINES) as $line) {
                $ts = (int) $line;
                if ($ts > $now - self::RATE_WINDOW) {
                    $kept[] = $ts;
                }
            }
        }
        if (count($kept) >= $max) {
            return false;
        }
        $kept[] = $now;
        @file_put_contents($file, implode("\n", $kept) . "\n", LOCK_EX);
        return true;
    }

    public static function hashToken($token) {
        return hash('sha256', (string) $token);
    }

    /**
     * 发放令牌。明文只在返回值里出现这一次。
     */
    public static function issue($db, $networkId, $name, $createdBy) {
        Schema::ensure($db);
        $plain = bin2hex(random_bytes(32));
        $db->execute(
            'INSERT INTO assist_tokens (network_id, token_hash, name, status, created_by) VALUES (?, ?, ?, 1, ?)',
            [
                strtolower(trim((string) $networkId)),
                self::hashToken($plain),
                mb_substr(trim((string) $name), 0, 80),
                (int) $createdBy ?: null,
            ]
        );
        return [
            'id' => (int) $db->lastInsertId(),
            'plain' => $plain,
        ];
    }

    /**
     * 校验令牌：格式 + 有效 + 网络匹配。失败返回 null。
     */
    public static function findUsable($db, $plain, $networkId) {
        $plain = trim((string) $plain);
        if ($plain === '' || !preg_match('/^[a-f0-9]{32,128}$/i', $plain)) {
            return null;
        }
        Schema::ensure($db);
        $row = $db->fetchOne(
            'SELECT * FROM assist_tokens WHERE token_hash = ? AND status = 1',
            [self::hashToken($plain)]
        );
        if (!$row) {
            return null;
        }
        if (!hash_equals(strtolower((string) $row['network_id']), strtolower(trim((string) $networkId)))) {
            return null;
        }
        return $row;
    }

    public static function touch($db, $tokenId) {
        $db->execute(
            'UPDATE assist_tokens SET last_used_at = NOW(), last_used_ip = ?, use_count = use_count + 1 WHERE id = ?',
            [ServerEnroll::clientIp(), (int) $tokenId]
        );
    }

    public static function revoke($db, $tokenId) {
        $db->execute('UPDATE assist_tokens SET status = 0 WHERE id = ?', [(int) $tokenId]);
    }
}
