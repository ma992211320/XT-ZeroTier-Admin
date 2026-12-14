<?php
namespace App\Helpers;

final class RemoteAccountRollout
{
    public static function enabled(): bool
    {
        return getenv('XT_REMOTE_ACCOUNTS_ENABLED') === '1' || self::pilotIds() !== [];
    }

    public static function allows(int $userId): bool
    {
        return $userId > 0 && (getenv('XT_REMOTE_ACCOUNTS_ENABLED') === '1'
            || in_array((string)$userId, self::pilotIds(), true));
    }

    private static function pilotIds(): array
    {
        $ids = getenv('XT_REMOTE_PILOT_IDS');
        if (!is_string($ids) || !preg_match('/^[1-9][0-9]*(,[1-9][0-9]*)*$/D', $ids)) {
            return [];
        }
        return explode(',', $ids);
    }
}
