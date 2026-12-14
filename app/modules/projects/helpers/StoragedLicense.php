<?php

declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';
require_once __DIR__ . '/../../../common/helpers/DesktopToken.php';

/**
 * 储存端使用权：购买记录、本机绑定、24 小时签名票与今日对码。
 * 模块：储存端授权。对码只在网站侧计算，私钥不离开 settings。
 */
class StoragedLicense
{
    public const TICKET_TTL = 86400;
    public const TICKET_GRACE = 7200;
    public const IDENTITY_TTL = 86400;
    // 同一公网 IP 下多台用户端每 6 小时各换一次，另有每次连上储存端时的申请。
    public const IDENTITY_RATE_LIMIT = 600;

    /**
     * 账号的储存端授权行，没有则 null。
     *
     * @param mixed $db
     * @param int   $userId
     * @return array<string,mixed>|null
     */
    public static function findByUser($db, int $userId)
    {
        Schema::ensure($db);
        $row = $db->fetchOne('SELECT * FROM storaged_licenses WHERE user_id = ?', [$userId]);
        return $row ?: null;
    }

    /**
     * 购买后写入或延长到期。一账号一行。
     *
     * @param mixed $db
     * @param int   $userId
     * @param int   $orderId
     * @param int   $durationDays
     * @return array<string,mixed>
     */
    public static function grantOrExtend($db, int $userId, int $orderId, int $durationDays)
    {
        Schema::ensure($db);
        $days = max(1, $durationDays);
        $row = self::findByUser($db, $userId);
        if (!$row) {
            $expires = date('Y-m-d H:i:s', time() + $days * 86400);
            $db->execute(
                'INSERT INTO storaged_licenses (user_id, order_id, expires_at, status) VALUES (?, ?, ?, ?)',
                [$userId, $orderId, $expires, 'active']
            );
            $got = self::findByUser($db, $userId);
            if (!$got) {
                throw new \RuntimeException('写入储存端授权失败');
            }
            return $got;
        }
        $base = time();
        $cur = strtotime((string) ($row['expires_at'] ?? ''));
        if ($cur && $cur > $base) {
            $base = $cur;
        }
        $expires = date('Y-m-d H:i:s', $base + $days * 86400);
        $db->execute(
            'UPDATE storaged_licenses SET order_id = ?, expires_at = ?, status = ? WHERE id = ?',
            [$orderId, $expires, 'active', (int) $row['id']]
        );
        $got = self::findByUser($db, $userId);
        return $got ?: $row;
    }

    /**
     * 绑定本机并签发续票令牌与 24 小时票。已绑其他安装则 409。
     *
     * @param mixed  $db
     * @param int    $userId
     * @param string $installId
     * @param string $machineName
     * @return array{license:array,refresh_token:string,ticket:array}
     */
    public static function activate($db, int $userId, string $installId, string $machineName)
    {
        Schema::ensure($db);
        $installId = self::normalizeInstallId($installId);
        if ($installId === '') {
            throw new DesktopApiException('INVALID_INPUT', '安装 ID 无效', 400);
        }
        $license = self::requirePurchased($db, $userId);
        $bound = trim((string) ($license['install_id'] ?? ''));
        if ($bound !== '' && $bound !== $installId) {
            throw new DesktopApiException(
                'LICENSE_BOUND',
                '已绑定其他电脑（' . (string) ($license['machine_name'] ?? '') . '），请先在网站解绑',
                409,
                ['machine_name' => (string) ($license['machine_name'] ?? '')]
            );
        }
        $refresh = bin2hex(random_bytes(32));
        $name = mb_substr(trim($machineName), 0, 100);
        $db->execute(
            'UPDATE storaged_licenses
             SET install_id = ?, machine_name = ?, bound_at = IFNULL(bound_at, NOW()),
                 refresh_token_hash = ?, refresh_revoked_at = NULL
             WHERE id = ?',
            [$installId, $name, DesktopToken::hash($refresh), (int) $license['id']]
        );
        $ticket = self::issueTicket($db, $installId, $userId);
        $fresh = self::findByUser($db, $userId);
        return [
            'license' => $fresh ?: $license,
            'refresh_token' => $refresh,
            'ticket' => $ticket,
        ];
    }

    /**
     * 用续票令牌换一张新的 24 小时票。
     *
     * @param mixed  $db
     * @param string $installId
     * @param string $refreshPlain
     * @return array<string,mixed>
     */
    public static function renewTicket($db, string $installId, string $refreshPlain)
    {
        $row = self::findBoundByRefresh($db, $installId, $refreshPlain);
        return self::issueTicket($db, $installId, (int) $row['user_id']);
    }

    /**
     * 用续票令牌定位已绑定许可，不签发新票。
     *
     * @param mixed  $db
     * @param string $installId
     * @param string $refreshPlain
     * @param bool   $requireUsable false 仅供启动结果上报，仍校验有效绑定、状态和吊销。
     * @return array<string,mixed>
     */
    public static function findBoundByRefresh($db, string $installId, string $refreshPlain, bool $requireUsable = true)
    {
        Schema::ensure($db);
        $installId = self::normalizeInstallId($installId);
        $refreshPlain = trim($refreshPlain);
        if ($installId === '' || !preg_match('/^[a-f0-9]{32,128}$/i', $refreshPlain)) {
            throw new DesktopApiException('TOKEN_INVALID', '续票令牌无效', 401);
        }
        $row = $db->fetchOne(
            'SELECT * FROM storaged_licenses WHERE refresh_token_hash = ?',
            [DesktopToken::hash($refreshPlain)]
        );
        if (!$row || ($row['status'] ?? '') !== 'active') {
            throw new DesktopApiException('TOKEN_INVALID', '续票令牌无效', 401);
        }
        if (!empty($row['refresh_revoked_at'])) {
            throw new DesktopApiException('TOKEN_INVALID', '续票令牌已吊销', 401);
        }
        if (trim((string) ($row['install_id'] ?? '')) !== $installId) {
            throw new DesktopApiException('TOKEN_INVALID', '安装不匹配', 401);
        }
        if ($requireUsable) {
            self::assertUsable($row);
        }
        return $row;
    }

    /**
     * 解绑本机，保留购买有效期。
     *
     * @param mixed $db
     * @param int   $userId
     * @return void
     */
    public static function unbind($db, int $userId)
    {
        Schema::ensure($db);
        $row = self::findByUser($db, $userId);
        $db->execute(
            'UPDATE storaged_licenses
             SET install_id = NULL, machine_name = ?, bound_at = NULL,
                 refresh_token_hash = NULL, refresh_revoked_at = NOW(),
                 acl_synced_at = NULL, startup_state = \'\', startup_stage = \'\',
                 startup_reason = NULL, startup_reported_at = NULL
             WHERE user_id = ?',
            ['', $userId]
        );
        if ($row) {
            require_once __DIR__ . '/StoragedAcl.php';
            StoragedAcl::clearForLicense($db, (int) $row['id']);
        }
    }

    /**
     * 给界面/接口的授权摘要，不含密钥。
     *
     * @param mixed                  $db
     * @param array<string,mixed>|null $license
     * @return array<string,mixed>
     */
    public static function publicStatus($db, $license)
    {
        Schema::ensure($db);
        if (!$license) {
            return [
                'purchased' => false,
                'usable' => false,
                'bound' => false,
                'expired' => false,
                'disabled' => false,
                'expires_at' => null,
                'install_id' => null,
                'machine_name' => '',
                'daily_code' => '',
                'last_sync_at' => null,
            ];
        }
        $expired = self::isExpired($license);
        $disabled = ($license['status'] ?? '') !== 'active';
        $installId = trim((string) ($license['install_id'] ?? ''));
        $bound = $installId !== '';
        $code = '';
        if ($bound && !$expired && !$disabled) {
            $code = self::dailyCode($db, $installId, (int) $license['user_id']);
        }
        return [
            'purchased' => true,
            'usable' => !$expired && !$disabled,
            'bound' => $bound,
            'expired' => $expired,
            'disabled' => $disabled,
            'expires_at' => $license['expires_at'] ?? null,
            'install_id' => $bound ? $installId : null,
            'machine_name' => (string) ($license['machine_name'] ?? ''),
            'daily_code' => $code,
            'last_sync_at' => $license['last_sync_at'] ?? null,
        ];
    }

    /**
     * 今日对码。未绑安装时返回空串。
     *
     * @param mixed  $db
     * @param string $installId
     * @param int    $userId
     * @param string $date      Y-m-d，空则网站当天
     * @return string
     */
    public static function dailyCode($db, string $installId, int $userId, string $date = '')
    {
        Schema::ensure($db);
        $installId = self::normalizeInstallId($installId);
        if ($installId === '') {
            return '';
        }
        if ($date === '' || !preg_match('/^\d{4}-\d{2}-\d{2}$/', $date)) {
            $date = date('Y-m-d');
        }
        $key = self::setting($db, 'storaged_code_key');
        if ($key === '') {
            return '';
        }
        $raw = hash_hmac('sha256', $installId . '|' . $userId . '|' . $date, $key, true);
        $hex = strtoupper(substr(bin2hex($raw), 0, 8));
        return substr($hex, 0, 4) . '-' . substr($hex, 4, 4);
    }

    /**
     * 签发 24 小时票并更新 last_sync_at。
     *
     * @param mixed  $db
     * @param string $installId
     * @param int    $userId
     * @return array<string,mixed>
     */
    public static function issueTicket($db, string $installId, int $userId)
    {
        Schema::ensure($db);
        $priv = self::setting($db, 'storaged_ticket_private_key');
        $pub = self::setting($db, 'storaged_ticket_public_key');
        if ($priv === '' || $pub === '') {
            throw new DesktopApiException('SERVER_ERROR', '授权密钥未就绪', 500);
        }
        $now = time();
        $exp = $now + self::TICKET_TTL;
        $code = self::dailyCode($db, $installId, $userId);
        $payload = $installId . '|' . $userId . '|' . $exp . '|' . $now . '|' . $code;
        $sig = '';
        if (!openssl_sign($payload, $sig, $priv, OPENSSL_ALGO_SHA256) || $sig === '') {
            throw new DesktopApiException('SERVER_ERROR', '签发许可票失败', 500);
        }
        $db->execute(
            'UPDATE storaged_licenses SET last_sync_at = NOW() WHERE user_id = ? AND install_id = ?',
            [$userId, $installId]
        );
        return [
            'install_id' => $installId,
            'user_id' => $userId,
            'exp' => $exp,
            'server_time' => $now,
            'daily_code' => $code,
            'signature' => base64_encode($sig),
            'public_key' => $pub,
        ];
    }

    /**
     * 给用户端签发「在某台储存端上我是谁」的身份票。
     * 原文带 xt-identity 前缀，与许可票原文不同，两种票不能互相冒充。
     *
     * @param mixed               $db
     * @param string              $installId 目标储存端安装 ID，必须已绑定且有效
     * @param array<string,mixed> $user
     * @return array<string,mixed>
     */
    public static function issueIdentity($db, string $installId, array $user)
    {
        Schema::ensure($db);
        $installId = self::normalizeInstallId($installId);
        if ($installId === '') {
            throw new DesktopApiException('INVALID_INPUT', '储存端安装 ID 无效', 400);
        }
        $license = $db->fetchOne('SELECT * FROM storaged_licenses WHERE install_id = ?', [$installId]);
        if (!$license) {
            throw new DesktopApiException('NOT_FOUND', '这台储存端尚未在网站激活', 404);
        }
        self::assertUsable($license);
        $priv = self::setting($db, 'storaged_ticket_private_key');
        $pub = self::setting($db, 'storaged_ticket_public_key');
        if ($priv === '' || $pub === '') {
            throw new DesktopApiException('SERVER_ERROR', '授权密钥未就绪', 500);
        }
        $userId = (int) ($user['id'] ?? 0);
        $name = mb_substr(trim((string) ($user['username'] ?? '')), 0, 32);
        $now = time();
        $exp = $now + self::IDENTITY_TTL;
        $payload = self::identityPayload($installId, $userId, $name, $exp, $now);
        $sig = '';
        if (!openssl_sign($payload, $sig, $priv, OPENSSL_ALGO_SHA256) || $sig === '') {
            throw new DesktopApiException('SERVER_ERROR', '签发身份票失败', 500);
        }
        return [
            'install_id' => $installId,
            'account_id' => $userId,
            'name' => $name,
            'exp' => $exp,
            'server_time' => $now,
            'signature' => base64_encode($sig),
        ];
    }

    /**
     * 身份票签名原文。姓名用 base64，避免里面的 | 打乱分段。
     *
     * @param string $installId
     * @param int    $userId
     * @param string $name
     * @param int    $exp
     * @param int    $now
     * @return string
     */
    public static function identityPayload(string $installId, int $userId, string $name, int $exp, int $now)
    {
        return 'xt-identity|' . $installId . '|' . $userId . '|' . base64_encode($name) . '|' . $exp . '|' . $now;
    }

    /**
     * 规范安装 ID（32～64 位十六进制）。
     *
     * @param string $id
     * @return string
     */
    public static function normalizeInstallId(string $id)
    {
        $id = strtolower(trim($id));
        if (!preg_match('/^[a-f0-9]{32,64}$/', $id)) {
            return '';
        }
        return $id;
    }

    /**
     * @param mixed $db
     * @param int   $userId
     * @return array<string,mixed>
     */
    public static function requirePurchased($db, int $userId)
    {
        $row = self::findByUser($db, $userId);
        if (!$row) {
            throw new DesktopApiException('LICENSE_REQUIRED', '请先在网站购买储存端使用权', 403);
        }
        self::assertUsable($row);
        return $row;
    }

    /**
     * @param array<string,mixed> $license
     * @return void
     */
    public static function assertUsable(array $license)
    {
        if (($license['status'] ?? '') !== 'active') {
            throw new DesktopApiException('LICENSE_DISABLED', '储存端授权已停用', 403);
        }
        if (self::isExpired($license)) {
            throw new DesktopApiException('LICENSE_EXPIRED', '储存端授权已过期，请续费', 403);
        }
    }

    /**
     * @param array<string,mixed> $license
     * @return bool
     */
    public static function isExpired(array $license)
    {
        $ts = strtotime((string) ($license['expires_at'] ?? ''));
        return !$ts || $ts < time();
    }

    /**
     * @param mixed  $db
     * @param string $key
     * @return string
     */
    private static function setting($db, string $key)
    {
        $row = $db->fetchOne('SELECT `value` FROM `settings` WHERE `key` = ?', [$key]);
        return $row ? trim((string) ($row['value'] ?? '')) : '';
    }
}
