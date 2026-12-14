<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/DesktopToken.php';

/**
 * 桌面端打开网站用的一次性登录票。
 * 只存 sha256，默认 90 秒过期，核销或再次签发后立即作废，不能当长期令牌。
 * 模块：桌面认证。
 */
class DesktopWebTicket
{
    const TTL_SECONDS = 90;

    /**
     * 签发一张新票，并作废该用户尚未使用的旧票。
     *
     * @param mixed $db
     * @param int   $userId
     * @param int   $tokenId desktop_tokens.id
     * @return array{plain:string,expires_in:int}
     */
    public static function issue($db, $userId, $tokenId)
    {
        Schema::ensure($db);
        $userId = (int) $userId;
        $tokenId = (int) $tokenId;
        $plain = bin2hex(random_bytes(32));
        $expires = date('Y-m-d H:i:s', time() + self::TTL_SECONDS);

        $db->execute(
            'UPDATE desktop_web_tickets SET used_at = NOW() WHERE user_id = ? AND used_at IS NULL',
            [$userId]
        );
        $db->execute(
            'DELETE FROM desktop_web_tickets WHERE used_at IS NOT NULL AND used_at < DATE_SUB(NOW(), INTERVAL 1 DAY)'
        );
        $db->execute(
            'INSERT INTO desktop_web_tickets (user_id, token_id, ticket_hash, expires_at)
             VALUES (?, ?, ?, ?)',
            [$userId, $tokenId, DesktopToken::hash($plain), $expires]
        );

        return [
            'plain' => $plain,
            'expires_in' => self::TTL_SECONDS,
        ];
    }

    /**
     * 核销票据。成功返回 user_id，失败返回 0。同一张票只能成功一次。
     *
     * @param mixed  $db
     * @param string $plain
     * @return int
     */
    public static function consume($db, $plain)
    {
        Schema::ensure($db);
        $plain = strtolower(trim((string) $plain));
        if (!preg_match('/^[a-f0-9]{64}$/', $plain)) {
            return 0;
        }

        $hash = DesktopToken::hash($plain);
        $db->beginTransaction();
        try {
            $row = $db->fetchOne(
                'SELECT * FROM desktop_web_tickets WHERE ticket_hash = ? FOR UPDATE',
                [$hash]
            );
            if (!$row || !empty($row['used_at'])) {
                $db->rollBack();
                return 0;
            }

            // 已退出的桌面登录或改密前签发的票据不能重新建立网页登录。
            $source = $db->fetchOne('SELECT id FROM desktop_tokens WHERE id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > NOW()', [(int)$row['token_id'], (int)$row['user_id']]);
            if (!$source) {
                $db->execute('UPDATE desktop_web_tickets SET used_at = NOW() WHERE id = ?', [(int)$row['id']]);
                $db->commit();
                return 0;
            }

            $exp = strtotime($row['expires_at']);
            $db->execute(
                'UPDATE desktop_web_tickets SET used_at = NOW() WHERE id = ? AND used_at IS NULL',
                [(int) $row['id']]
            );
            $db->commit();

            if (!$exp || $exp < time()) {
                return 0;
            }
            return (int) $row['user_id'];
        } catch (\Exception $e) {
            if ($db->getPdo()->inTransaction()) {
                $db->rollBack();
            }
            return 0;
        }
    }
}
