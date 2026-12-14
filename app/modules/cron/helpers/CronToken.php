<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/**
 * 计划任务访问令牌。明文只给后台设置页展示，请求用 hash_equals 校验。
 * 模块：定时任务。
 */
class CronToken
{
    const SETTING_KEY = 'cron_token';

    /**
     * 没有令牌就生成一枚并写入 settings。
     *
     * @param mixed $db
     * @return string
     */
    public static function ensure($db)
    {
        $current = trim(ServerEnroll::getSetting($db, self::SETTING_KEY));
        if ($current !== '' && preg_match('/^[a-f0-9]{32,128}$/i', $current)) {
            return $current;
        }
        $plain = bin2hex(random_bytes(24));
        ServerEnroll::saveSetting($db, self::SETTING_KEY, $plain);
        return $plain;
    }

    /**
     * @param mixed  $db
     * @param string $plain
     * @return bool
     */
    public static function check($db, $plain)
    {
        $want = self::ensure($db);
        $plain = trim((string) $plain);
        return $plain !== '' && hash_equals($want, $plain);
    }

    /**
     * 后台展示用的可访问 URL（走站点路由，不经过 /app/scripts）。
     *
     * @param mixed  $db
     * @param string $base
     * @return array{frequent:string,hourly:string}
     */
    public static function urls($db, $base)
    {
        $base = rtrim((string) $base, '/');
        $token = self::ensure($db);
        return [
            'frequent' => $base . '/cron/run?job=frequent&token=' . $token,
            'hourly' => $base . '/cron/run?job=hourly&token=' . $token,
        ];
    }
}
