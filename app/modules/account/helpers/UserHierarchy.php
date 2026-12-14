<?php
namespace App\Helpers;

class UserHierarchy {
    const GRACE_DAYS = 7;

    /** A missing deployment setting must never allow the protected account to be deleted. */
    public static function accountDeletionProtected($email) {
        $protected = trim((string) getenv('XT_PROTECTED_ACCOUNT_EMAIL'));
        return !filter_var($protected, FILTER_VALIDATE_EMAIL)
            || strcasecmp(trim((string) $email), $protected) === 0;
    }

    public static function ensureSchema($db) {
        Schema::ensure($db);
    }

    public static function generateInviteCode($db) {
        do {
            $code = strtoupper(substr(bin2hex(random_bytes(4)), 0, 8));
            $exists = $db->fetchOne('SELECT id FROM users WHERE invite_code = ?', [$code]);
        } while ($exists);

        return $code;
    }

    public static function ensureSubadminInviteCode($db, $userId) {
        self::ensureSchema($db);

        $user = $db->fetchOne('SELECT id, role, invite_code FROM users WHERE id = ?', [$userId]);
        if (!$user || $user['role'] !== 'subadmin' || !empty($user['invite_code'])) {
            return $user['invite_code'] ?? null;
        }

        $code = self::generateInviteCode($db);
        $db->execute('UPDATE users SET invite_code = ?, updated_at = NOW() WHERE id = ?', [$code, $userId]);
        return $code;
    }

    public static function resolveInviter($db, $ref) {
        self::ensureSchema($db);

        $ref = trim((string) $ref);
        if ($ref === '') {
            return null;
        }

        $inviter = $db->fetchOne(
            'SELECT id, username, role, invite_code FROM users WHERE invite_code = ? AND role = ?',
            [$ref, 'subadmin']
        );

        return $inviter ?: null;
    }

    public static function buildRegisterLink($inviteCode) {
        $host = $_SERVER['HTTP_HOST'] ?? 'localhost';
        $scheme = (!empty($_SERVER['HTTPS']) && $_SERVER['HTTPS'] !== 'off') ? 'https' : 'http';
        return $scheme . '://' . $host . '/register?ref=' . urlencode($inviteCode);
    }

    public static function getParentSubadmin($db, $userId) {
        self::ensureSchema($db);
        $user = $db->fetchOne('SELECT parent_id FROM users WHERE id = ?', [(int) $userId]);
        if (!$user || empty($user['parent_id'])) {
            return null;
        }

        return $db->fetchOne(
            'SELECT id, username, email, invite_code, role FROM users WHERE id = ? AND role = ?',
            [(int) $user['parent_id'], 'subadmin']
        ) ?: null;
    }

    public static function isSubordinateUser($db, $subadminId, $targetUserId) {
        $target = $db->fetchOne(
            'SELECT id, role, parent_id FROM users WHERE id = ?',
            [$targetUserId]
        );

        if (!$target) {
            return false;
        }

        return $target['role'] === 'user'
            && (int) $target['parent_id'] === (int) $subadminId;
    }

    public static function canAdminRechargeTarget($targetRole) {
        return in_array($targetRole, ['subadmin', 'user'], true);
    }
}
