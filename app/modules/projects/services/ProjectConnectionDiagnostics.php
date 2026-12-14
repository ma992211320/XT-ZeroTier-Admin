<?php

declare(strict_types=1);

namespace App\Services;

require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';

use App\Helpers\DesktopApiException;
use App\Helpers\Schema;

/** Website intake for XT Projects connection probes. Logs are available in the private DB only. */
final class ProjectConnectionDiagnostics
{
    public const MAX_BODY_BYTES = 65536;
    public const MAX_RECORDS = 16;
    public const RETENTION_SECONDS = 7 * 86400;

    private const BATCHES_PER_HOUR = 180;
    private const STATUS = ['ok', 'offline', 'error', 'pending', 'approved', 'revoked', 'suspended', 'unknown'];
    private const ROUTES = ['lan', 'zt', 'relay', 'unknown', 'proxy_or_other'];
    private const EVENT_STAGES = ['dial_start', 'dial_done', 'connection', 'write_request', 'first_byte'];
    private const FAILURE_STAGES = ['connect', 'write_request', 'wait_for_response', 'read_response_headers', 'read_response_body', 'decode_response', 'storage_response', 'build_request'];

    public static function submit($db, array $token, array $body, ?int $clock = null): array
    {
        if (($token['product'] ?? null) !== 'client' || (int) ($token['id'] ?? 0) <= 0 || (int) ($token['user_id'] ?? 0) <= 0) {
            throw new DesktopApiException('TOKEN_INVALID', '需要 XT项目管理用户端登录', 401);
        }
        $records = $body['records'] ?? null;
        if (!is_array($records) || !array_is_list($records) || count($records) < 1 || count($records) > self::MAX_RECORDS) {
            throw self::invalid();
        }

        $now = $clock ?? time();
        $first = $now;
        $accepted = [];
        $expired = 0;
        foreach ($records as $record) {
            if (!is_array($record)) {
                throw self::invalid();
            }
            $clean = self::normalizeRecord($record);
            // Do not revive expired local records on retry or extend retention for future client clocks.
            $started = min($now, self::timestamp($clean['started_at']));
            if ($started <= $now - self::RETENTION_SECONDS) {
                $expired++;
                continue;
            }
            $first = min($first, $started);
            $accepted[] = $clean;
        }
        if ($accepted !== []) {
            self::ensure($db);
            $payload = json_encode($accepted, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);
            self::save($db, (int) $token['id'], (int) $token['user_id'], $first, $now, $payload);
        }
        return ['accepted' => count($accepted), 'expired' => $expired];
    }

    public static function prune($db, ?int $clock = null): int
    {
        self::ensure($db);
        return $db->execute('DELETE FROM project_connection_diagnostic_batches WHERE expires_at <= ?', [$clock ?? time()]);
    }

    private static function ensure($db): void
    {
        $sql = ROOT_DIR . '/db/migrations/20261116_project_connection_diagnostics.sql';
        Schema::once($db, 'project_connection_diagnostics', [$sql], static function () use ($db, $sql): void {
            $db->execute(file_get_contents($sql));
        });
    }

    private static function save($db, int $tokenId, int $userId, int $first, int $now, string $payload): void
    {
        $hash = hash('sha256', $payload);
        $db->beginTransaction();
        try {
            // Serialize uploads from a device so its rate check and deduplication stay consistent.
            $active = $db->fetchOne('SELECT id FROM desktop_tokens WHERE id = ? AND user_id = ? AND revoked_at IS NULL FOR UPDATE', [$tokenId, $userId]);
            if (!$active) {
                throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
            }
            $duplicate = $db->fetchOne('SELECT id FROM project_connection_diagnostic_batches WHERE desktop_token_id = ? AND batch_hash = ?', [$tokenId, $hash]);
            if (!$duplicate) {
                $usage = $db->fetchOne('SELECT COUNT(*) AS total FROM project_connection_diagnostic_batches WHERE desktop_token_id = ? AND received_at > ?', [$tokenId, $now - 3600]);
                if ((int) ($usage['total'] ?? 0) >= self::BATCHES_PER_HOUR) {
                    throw new DesktopApiException('RATE_LIMITED', '诊断记录上传过于频繁，请稍后重试', 429);
                }
                $db->execute('INSERT INTO project_connection_diagnostic_batches (user_id, desktop_token_id, batch_hash, first_started_at, received_at, expires_at, payload) VALUES (?, ?, ?, ?, ?, ?, COMPRESS(?))',
                    [$userId, $tokenId, $hash, $first, $now, $first + self::RETENTION_SECONDS, $payload]);
            }
            $db->commit();
        } catch (\Throwable $e) {
            $db->rollBack();
            throw $e;
        }
    }

    private static function normalizeRecord(array $record): array
    {
        $started = $record['started_at'] ?? null;
        $version = $record['client_version'] ?? null;
        if (!is_string($started) || !is_string($version) || !preg_match('/^(?:CS)?[0-9]{1,5}(?:\.[0-9]{1,5}){2}$/D', $version)) {
            throw self::invalid();
        }
        $stages = $record['hello'] ?? [];
        $auth = $record['authorization'] ?? [];
        if (!is_array($stages) || !array_is_list($stages) || count($stages) > 3 || !is_array($auth)) {
            throw self::invalid();
        }
        $clean = [
            'started_at' => $started,
            'client_version' => $version,
            'status' => self::enum($record['status'] ?? null, self::STATUS),
            'elapsed_ms' => self::elapsed($record['elapsed_ms'] ?? null),
            'hello' => array_map([self::class, 'normalizeProbe'], $stages),
            'authorization' => ['source' => self::enum($auth['source'] ?? null, ['network', 'cache', 'skipped'])],
        ];
        if (isset($auth['status'])) {
            $clean['authorization']['status'] = self::enum($auth['status'], self::STATUS);
        }
        if (isset($auth['probe'])) {
            $clean['authorization']['probe'] = self::normalizeProbe($auth['probe']);
        }
        if (($record['note'] ?? null) === 'protocol_mismatch') {
            $clean['note'] = 'protocol_mismatch';
        }
        return $clean;
    }

    private static function normalizeProbe($probe): array
    {
        if (!is_array($probe)) {
            throw self::invalid();
        }
        $events = $probe['events'] ?? [];
        if (!is_array($events) || !array_is_list($events) || count($events) > 16) {
            throw self::invalid();
        }
        $clean = [
            'elapsed_ms' => self::elapsed($probe['elapsed_ms'] ?? null),
            'route' => self::enum($probe['route'] ?? 'unknown', self::ROUTES),
            'events' => [],
        ];
        if (($target = self::address($probe['target'] ?? null)) !== null) {
            $clean['target'] = $target;
        }
        $code = $probe['http_status'] ?? null;
        if (is_int($code) && $code >= 100 && $code <= 599) {
            $clean['http_status'] = $code;
        }
        if (isset($probe['failure'])) {
            $failure = $probe['failure'];
            if (!is_array($failure)) {
                throw self::invalid();
            }
            $clean['failure'] = [
                'stage' => self::enum($failure['stage'] ?? null, self::FAILURE_STAGES),
                'cause' => self::cause($failure['cause'] ?? null),
            ];
        }
        foreach ($events as $event) {
            if (!is_array($event)) {
                throw self::invalid();
            }
            $entry = ['stage' => self::enum($event['stage'] ?? null, self::EVENT_STAGES), 'elapsed_ms' => self::elapsed($event['elapsed_ms'] ?? null)];
            if (isset($event['route'])) {
                $entry['route'] = self::enum($event['route'], self::ROUTES);
            }
            if (($address = self::address($event['address'] ?? null)) !== null) {
                $entry['address'] = $address;
            }
            if (isset($event['cause'])) {
                $entry['cause'] = self::cause($event['cause']);
            }
            if (is_bool($event['reused'] ?? null)) {
                $entry['reused'] = $event['reused'];
            }
            $clean['events'][] = $entry;
        }
        return $clean;
    }

    private static function timestamp(string $value): int
    {
        if (!preg_match('/^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?(?:Z|[+-][0-9]{2}:[0-9]{2})$/D', $value)) {
            throw self::invalid();
        }
        try {
            $at = new \DateTimeImmutable($value);
        } catch (\Exception $e) {
            throw self::invalid();
        }
        if (\DateTimeImmutable::getLastErrors() !== false) {
            throw self::invalid();
        }
        return $at->getTimestamp();
    }

    private static function enum($value, array $allowed): string
    {
        if (!in_array($value, $allowed, true)) {
            throw self::invalid();
        }
        return $value;
    }

    private static function elapsed($value): int
    {
        if (!is_int($value) || $value < 0 || $value > 600000) {
            throw self::invalid();
        }
        return $value;
    }

    private static function address($value): ?string
    {
        if (!is_string($value) || !preg_match('/^(\[[0-9a-fA-F:.]+\]|[a-zA-Z0-9.-]{1,253}):([0-9]{1,5})$/D', $value, $matches)) {
            return null;
        }
        $port = (int) $matches[2];
        if ($port < 1 || $port > 65535 || preg_match('/[a-f0-9]{32,}/i', $matches[1])) {
            return null;
        }
        return $value;
    }

    private static function cause($value): string
    {
        if (!is_string($value) || strlen($value) > 256 || preg_match('/[\x00-\x1f\x7f]/', $value)
            || preg_match('/(?:https?:\/\/|\b(?:Bearer\s|Authorization\s*:)|\b(?:token|secret|password|signature)["\']?\s*[:=]|[a-zA-Z0-9_-]{32,})/iu', $value)) {
            return '[redacted]';
        }
        return $value;
    }

    private static function invalid(): DesktopApiException
    {
        return new DesktopApiException('INVALID_INPUT', '连接诊断记录格式无效', 400);
    }
}
