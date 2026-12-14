<?php
namespace App\Helpers;

require_once __DIR__ . '/Schema.php';
require_once __DIR__ . '/DesktopApiException.php';

/**
 * 桌面端登录令牌：库里只存 sha256，90 天绝对过期，使用时滑动续 30 天（不超过绝对上限）。
 * 模块：桌面认证。与协助端令牌、会话 Cookie 分开。
 */
class DesktopToken
{
    const ABSOLUTE_DAYS = 90;
    const SLIDE_DAYS = 30;

    /**
     * 发放令牌。明文只在返回值里出现这一次。
     *
     * @param mixed  $db
     * @param int    $userId
     * @param string $deviceName
     * @param string $product    storaged|client
     * @return array{plain:string,expires_at:string,id:int}
     */
    public static function issue($db, $userId, $deviceName, $product)
    {
        Schema::ensure($db);
        $plain = bin2hex(random_bytes(32));
        $expires = date('Y-m-d H:i:s', time() + self::ABSOLUTE_DAYS * 86400);
        $product = $product === 'client' ? 'client' : 'storaged';
        $db->execute(
            'INSERT INTO desktop_tokens (user_id, token_hash, device_name, product, last_used_at, expires_at)
             VALUES (?, ?, ?, ?, NOW(), ?)',
            [
                (int) $userId,
                self::hash($plain),
                mb_substr(trim((string) $deviceName), 0, 100),
                $product,
                $expires,
            ]
        );
        return [
            'id' => (int) $db->lastInsertId(),
            'plain' => $plain,
            'expires_at' => $expires,
        ];
    }

    /**
     * 校验 Bearer 明文。失败抛 TOKEN_INVALID。
     *
     * @param mixed $db
     * @return array 令牌行
     */
    public static function requireValid($db)
    {
        Schema::ensure($db);
        $plain = self::readBearer();
        if ($plain === '' || !preg_match('/^[a-f0-9]{32,128}$/i', $plain)) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }
        $row = $db->fetchOne(
            'SELECT * FROM desktop_tokens WHERE token_hash = ?',
            [self::hash($plain)]
        );
        if (!$row || !empty($row['revoked_at'])) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }
        $now = time();
        $created = strtotime($row['created_at'] ?? '');
        $absolute = $created ? $created + self::ABSOLUTE_DAYS * 86400 : 0;
        $expires = strtotime($row['expires_at'] ?? '');
        if (($expires && $expires < $now) || ($absolute && $absolute < $now)) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }

        $slide = $now + self::SLIDE_DAYS * 86400;
        $newExpTs = $absolute ? min($slide, $absolute) : $slide;
        $newExp = date('Y-m-d H:i:s', $newExpTs);
        // 客户端频繁调用：一分钟内用过就不再刷新使用时间和滑动过期
        $lastUsed = strtotime((string) ($row['last_used_at'] ?? '')) ?: 0;
        if ($now - $lastUsed < 60) {
            return $row;
        }
        $db->execute(
            'UPDATE desktop_tokens SET last_used_at = NOW(), expires_at = ? WHERE id = ?',
            [$newExp, $row['id']]
        );
        $row['expires_at'] = $newExp;
        $row['last_used_at'] = date('Y-m-d H:i:s');
        return $row;
    }

    /**
     * 吊销当前请求的令牌。
     *
     * @param mixed $db
     * @param int   $tokenId
     * @return void
     */
    public static function revoke($db, $tokenId)
    {
        Schema::ensure($db);
        $db->execute(
            'UPDATE desktop_tokens SET revoked_at = NOW() WHERE id = ? AND revoked_at IS NULL',
            [(int) $tokenId]
        );
    }

    /**
     * 用户资料页：未吊销且未过期的桌面登录。
     *
     * @param mixed $db
     * @param int   $userId
     * @return array
     */
    public static function listActiveForUser($db, $userId)
    {
        Schema::ensure($db);
        return $db->fetchAll(
            'SELECT id, device_name, product, last_used_at, expires_at, created_at, zerotier_address, zerotier_nwids
             FROM desktop_tokens
             WHERE user_id = ? AND revoked_at IS NULL AND expires_at > NOW()
             ORDER BY last_used_at DESC, id DESC',
            [(int) $userId]
        ) ?: [];
    }

    /**
     * 把本机节点地址和已加入网络写到当前桌面令牌。有值才覆盖，空串不抹掉。
     *
     * @param mixed              $db
     * @param int                $tokenId
     * @param string             $address
     * @param string|array<int,mixed> $nwids
     * @return void
     */
    public static function updateZeroTier($db, $tokenId, $address, $nwids)
    {
        Schema::ensure($db);
        $sets = [];
        $params = [];
        $addr = strtolower(trim((string) $address));
        if (preg_match('/^[0-9a-f]{10}$/', $addr)) {
            $sets[] = 'zerotier_address = ?';
            $params[] = $addr;
        }
        $joined = self::normalizeNwids($nwids);
        if ($joined !== '') {
            $sets[] = 'zerotier_nwids = ?';
            $params[] = $joined;
        }
        if ($sets === []) {
            return;
        }
        $params[] = (int) $tokenId;
        $db->execute(
            'UPDATE desktop_tokens SET ' . implode(', ', $sets) . ' WHERE id = ?',
            $params
        );
    }

    /**
     * @param string|array<int,mixed> $nwids
     * @return string
     */
    public static function normalizeNwids($nwids)
    {
        if (is_string($nwids)) {
            $parts = preg_split('/[\s,]+/', $nwids) ?: [];
        } elseif (is_array($nwids)) {
            $parts = $nwids;
        } else {
            $parts = [];
        }
        $out = [];
        foreach ($parts as $part) {
            $id = strtolower(trim((string) $part));
            if (!preg_match('/^[0-9a-f]{16}$/', $id)) {
                continue;
            }
            if (!in_array($id, $out, true)) {
                $out[] = $id;
            }
            if (count($out) >= 8) {
                break;
            }
        }
        return implode(',', $out);
    }

    /**
     * 用户主动吊销指定设备。
     *
     * @param mixed $db
     * @param int   $userId
     * @param int   $tokenId
     * @return bool
     */
    public static function revokeForUser($db, $userId, $tokenId)
    {
        Schema::ensure($db);
        $row = $db->fetchOne(
            'SELECT id FROM desktop_tokens WHERE id = ? AND user_id = ? AND revoked_at IS NULL',
            [(int) $tokenId, (int) $userId]
        );
        if (!$row) {
            return false;
        }
        self::revoke($db, (int) $row['id']);
        return true;
    }

    /**
     * @param string $plain
     * @return string
     */
    public static function hash($plain)
    {
        return hash('sha256', (string) $plain);
    }

    /**
     * 读 Authorization: Bearer 或 ?k=。
     *
     * @return string
     */
    public static function readBearer()
    {
        $header = (string) ($_SERVER['HTTP_AUTHORIZATION'] ?? '');
        if ($header === '' && function_exists('apache_request_headers')) {
            $headers = array_change_key_case((array) apache_request_headers(), CASE_LOWER);
            $header = (string) ($headers['authorization'] ?? '');
        }
        if (preg_match('/^\s*Bearer\s+(\S+)\s*$/i', $header, $m)) {
            return $m[1];
        }
        return (string) ($_GET['k'] ?? '');
    }
}
