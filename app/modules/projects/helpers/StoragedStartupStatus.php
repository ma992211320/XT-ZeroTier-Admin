<?php

declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/StoragedLicense.php';
require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';

/** 储存端即使打不开项目库，也能独立上报服务启动结果；不触碰共享、设备快照。 */
class StoragedStartupStatus
{
    public const RATE_LIMIT = 60;
    public const MAX_REASON = 2000;
    public const STATES = ['failed', 'running', 'recovered'];
    public const STAGES = ['bootstrap', 'database', 'license', 'listen'];

    /**
     * @param mixed $db
     * @param array<string,mixed> $body
     * @return array{state:string,reported_at:string}
     */
    public static function receive($db, array $body): array
    {
        $install = self::text($body, 'install_id');
        $refresh = self::text($body, 'refresh_token');
        // 许可过期本身也是启动失败原因。仍要求有效且未吊销、未禁用的本机绑定令牌，
        // 只在此只写状态的接口放宽有效期，不签票、不开放业务访问。
        $license = StoragedLicense::findBoundByRefresh($db, $install, $refresh, false);
        $state = self::text($body, 'state');
        $stage = self::text($body, 'stage');
        if (!in_array($state, self::STATES, true) || !in_array($stage, self::STAGES, true)) {
            throw new DesktopApiException('INVALID_INPUT', '启动状态或阶段无效', 400);
        }
        $reason = trim(self::text($body, 'reason'));
        if ($state === 'failed' && $reason === '') {
            throw new DesktopApiException('INVALID_INPUT', '启动失败必须提供原因', 400);
        }
        // 不接受令牌意外进入日志；界面仍必须按普通文本转义。
        if ($refresh !== '') {
            $reason = str_replace($refresh, '[redacted]', $reason);
        }
        $reason = preg_replace('/\bBearer\s+[^\s,;]+/i', 'Bearer [redacted]', $reason) ?? '';
        $reason = preg_replace('/\b(admin[_-]?token|refresh[_-]?token)\b["\']?\s*[:=]\s*["\']?[^"\'\s,;}]+/i', '$1=[redacted]', $reason) ?? '';
        $reason = preg_replace('/[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]/u', '', $reason) ?? '';
        $reason = $state === 'running' ? '' : mb_substr($reason, 0, self::MAX_REASON, 'UTF-8');
        $version = mb_substr(trim(self::text($body, 'storage_version')), 0, 32, 'UTF-8');
        $reportedAt = date('Y-m-d H:i:s');
        $db->execute(
            'UPDATE storaged_licenses SET startup_state = ?, startup_stage = ?, startup_reason = ?, startup_reported_at = ?, storage_version = ? WHERE id = ?',
            [$state, $stage, $reason, $reportedAt, $version, (int) $license['id']]
        );
        return ['state' => $state, 'reported_at' => $reportedAt];
    }

    /** @param array<string,mixed> $body */
    private static function text(array $body, string $key): string
    {
        $value = $body[$key] ?? '';
        if (!is_string($value) || !mb_check_encoding($value, 'UTF-8')) {
            throw new DesktopApiException('INVALID_INPUT', '启动状态字段格式无效', 400);
        }
        return $value;
    }
}
