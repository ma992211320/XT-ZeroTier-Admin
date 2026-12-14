<?php

declare(strict_types=1);

define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
require_once APP_DIR . '/modules/projects/services/ProjectConnectionDiagnostics.php';

use App\Helpers\DesktopApiException;
use App\Services\ProjectConnectionDiagnostics as Diagnostics;

final class DiagnosticsTestDb
{
    private PDO $pdo;

    public function __construct()
    {
        $this->pdo = new PDO('sqlite::memory:', null, null, [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
        $this->pdo->sqliteCreateFunction('COMPRESS', 'gzcompress', 1);
        $this->pdo->exec('CREATE TABLE settings (`key` TEXT PRIMARY KEY, `value` TEXT NOT NULL)');
        $this->pdo->exec('CREATE TABLE desktop_tokens (id INTEGER PRIMARY KEY, user_id INTEGER, revoked_at TEXT)');
        $this->pdo->exec('INSERT INTO desktop_tokens VALUES (7, 3, NULL), (8, 3, NULL), (9, 3, NULL), (10, 3, \'revoked\')');
    }

    public function fetchOne(string $sql, array $args = []): array|false
    {
        $stmt = $this->pdo->prepare(str_replace(' FOR UPDATE', '', $sql));
        $stmt->execute($args);
        return $stmt->fetch(PDO::FETCH_ASSOC);
    }

    public function execute(string $sql, array $args = []): int
    {
        if (str_starts_with($sql, 'CREATE TABLE IF NOT EXISTS project_connection_diagnostic_batches')) {
            $sql = 'CREATE TABLE IF NOT EXISTS project_connection_diagnostic_batches (id INTEGER PRIMARY KEY,
                user_id INTEGER, desktop_token_id INTEGER, batch_hash TEXT, first_started_at INTEGER,
                received_at INTEGER, expires_at INTEGER, payload BLOB, UNIQUE (desktop_token_id, batch_hash))';
        }
        $sql = str_replace('ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)', 'ON CONFLICT(`key`) DO UPDATE SET `value` = excluded.`value`', $sql);
        $stmt = $this->pdo->prepare($sql);
        $stmt->execute($args);
        return $stmt->rowCount();
    }

    public function beginTransaction(): void { $this->pdo->beginTransaction(); }
    public function commit(): void { $this->pdo->commit(); }
    public function rollBack(): void { $this->pdo->rollBack(); }
}

function check(bool $condition, string $message): void
{
    if (!$condition) {
        throw new RuntimeException($message);
    }
}

function expectCode(callable $fn, string $code): void
{
    try {
        $fn();
    } catch (DesktopApiException $e) {
        check($e->errorCode === $code, 'unexpected code: ' . $e->errorCode);
        return;
    }
    throw new RuntimeException('request was accepted when ' . $code . ' was expected');
}

$db = new DiagnosticsTestDb();
$now = strtotime('2026-11-16T02:00:00Z');
$token = ['id' => 7, 'user_id' => 3, 'product' => 'client'];
$secret = str_repeat('a', 64);
$record = [
    'started_at' => '2026-11-16T09:59:58.456854987+08:00',
    'client_version' => 'CS1.0.35',
    'status' => 'offline',
    'elapsed_ms' => 4008,
    'hello' => [[
        'elapsed_ms' => 4,
        'route' => 'lan',
        'target' => '192.168.3.21:7820',
        'http_status' => 200,
        'response' => $secret,
        'events' => [['stage' => 'connection', 'elapsed_ms' => 0, 'address' => '192.168.3.21:7820', 'reused' => true]],
    ]],
    'authorization' => [
        'source' => 'network',
        'probe' => [
            'elapsed_ms' => 4000, 'route' => 'zt', 'target' => '10.90.2.81:7820',
            'failure' => ['stage' => 'wait_for_response', 'cause' => 'context deadline exceeded'],
            'events' => [
                ['stage' => 'dial_done', 'elapsed_ms' => 1, 'route' => 'zt', 'address' => '10.90.2.81:7820', 'cause' => 'dial: errno 10061: connection refused'],
                ['stage' => 'write_request', 'elapsed_ms' => 4, 'cause' => 'Bearer ' . $secret],
            ],
        ],
    ],
    'token' => $secret,
];
$body = ['records' => [$record]];
check(Diagnostics::submit($db, $token, $body, $now) === ['accepted' => 1, 'expired' => 0], 'accept diagnostics');
check(Diagnostics::submit($db, $token, $body, $now + 1) === ['accepted' => 1, 'expired' => 0], 'retry acknowledgments remain idempotent');
$row = $db->fetchOne('SELECT * FROM project_connection_diagnostic_batches WHERE id = 1');
$payload = gzuncompress($row['payload']);
$clean = json_decode($payload, true)[0];
check($row['desktop_token_id'] === 7 && $row['user_id'] === 3, 'association uses authenticated account and device');
check($row['first_started_at'] === $now - 2 && $row['expires_at'] === $now - 2 + Diagnostics::RETENTION_SECONDS, 'expiry uses time of first event');
check(!str_contains($payload, $secret) && !array_key_exists('response', $clean['hello'][0]) && !array_key_exists('token', $clean), 'never retain request, response or token');
check($clean['hello'][0]['events'][0]['reused'] === true, 'preserve reused connection marker');
check($clean['authorization']['probe']['failure'] === $record['authorization']['probe']['failure'], 'preserve the failed phase and timeout');
check($clean['authorization']['probe']['events'][0]['cause'] === $record['authorization']['probe']['events'][0]['cause'], 'preserve socket error');
check($clean['authorization']['probe']['events'][1]['cause'] === '[redacted]', 'redact free-text credentials');
check($db->fetchOne('SELECT COUNT(*) AS n FROM project_connection_diagnostic_batches')['n'] === 1, 'no duplicate stored');

expectCode(fn () => Diagnostics::submit($db, array_replace($token, ['product' => 'storaged']), $body, $now), 'TOKEN_INVALID');
expectCode(fn () => Diagnostics::submit($db, array_replace($token, ['id' => 10]), $body, $now), 'TOKEN_INVALID');
expectCode(fn () => Diagnostics::submit($db, $token, ['records' => array_fill(0, Diagnostics::MAX_RECORDS + 1, $record)], $now), 'INVALID_INPUT');
expectCode(fn () => Diagnostics::submit($db, $token, ['records' => [array_replace($record, ['started_at' => '2026-02-30T02:00:00Z'])]], $now), 'INVALID_INPUT');
$future = array_replace($record, ['started_at' => '2099-11-16T09:59:58+08:00']);
$old = array_replace($record, ['started_at' => gmdate('Y-m-d\TH:i:s\Z', $now - Diagnostics::RETENTION_SECONDS)]);
check(Diagnostics::submit($db, array_replace($token, ['id' => 8]), ['records' => [$old, $future]], $now) === ['accepted' => 1, 'expired' => 1], 'skip expired replay');
check($db->fetchOne('SELECT expires_at FROM project_connection_diagnostic_batches WHERE desktop_token_id = 8')['expires_at'] === $now + Diagnostics::RETENTION_SECONDS, 'future timestamp cannot extend retention');
check(Diagnostics::prune($db, $now + Diagnostics::RETENTION_SECONDS - 3) === 0, 'keep just under seven days');
check(Diagnostics::prune($db, $now + Diagnostics::RETENTION_SECONDS - 2) === 1, 'delete at the seven-day boundary');
check(Diagnostics::prune($db, $now + Diagnostics::RETENTION_SECONDS) === 1, 'remove all expired rows');
check($db->fetchOne('SELECT COUNT(*) AS n FROM project_connection_diagnostic_batches')['n'] === 0, 'all diagnostic payloads expired');

for ($i = 0; $i < 180; $i++) {
    $db->execute('INSERT INTO project_connection_diagnostic_batches (desktop_token_id, batch_hash, received_at) VALUES (9, ?, ?)', ['fixture' . $i, $now]);
}
expectCode(fn () => Diagnostics::submit($db, array_replace($token, ['id' => 9]), $body, $now), 'RATE_LIMITED');
echo "project_connection_diagnostics_test: OK\n";
