<?php

declare(strict_types=1);

require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
require_once APP_DIR . '/modules/projects/services/ProjectRelayAccess.php';

use App\Helpers\AssistToken;
use App\Helpers\DesktopApiException as Fault;
use App\Helpers\DesktopToken;
use App\Helpers\Security;
use App\Services\ProjectRelayAccess;

final class ProjectRelayApiController
{
    private const MAX_REQUEST = 4096;
    private const HOST_TICKETS_PER_HOUR = 2400;
    private const CLIENT_TICKETS_PER_HOUR = 3600;

    public function host(): void
    {
        $this->run('host', static fn($db, $body) => (new ProjectRelayAccess($db))->hostTicket($body));
    }

    public function client(): void
    {
        $this->run('client', static fn($db, $body) =>
            (new ProjectRelayAccess($db))->clientTicket(DesktopToken::requireValid($db), $body));
    }

    private function run(string $role, callable $issue): void
    {
        if (session_status() === PHP_SESSION_ACTIVE) {
            session_write_close();
        }
        try {
            $limit = $role === 'host' ? self::HOST_TICKETS_PER_HOUR : self::CLIENT_TICKETS_PER_HOUR;
            if (!AssistToken::assertRateLimit('projects-relay-' . $role, $limit)) {
                throw new Fault('RATE_LIMITED', '公网中转连接过于频繁，请稍后重试', 429);
            }
            $raw = file_get_contents('php://input', false, null, 0, self::MAX_REQUEST + 1);
            $body = is_string($raw) && strlen($raw) <= self::MAX_REQUEST ? json_decode($raw, true, 8) : null;
            if (!is_array($body) || array_is_list($body)) {
                throw new Fault('INVALID_INPUT', '公网中转请求格式无效', 400);
            }
            $ticket = $issue(Connection::getInstance(), $body);
            $this->respond(200, ['ok' => true, 'data' => ['ticket' => $ticket]]);
        } catch (Fault $e) {
            $this->respond($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (\Throwable $e) {
            Security::log('XT 项目管理公网中转发票失败 (' . get_class($e) . ')', 'error');
            $this->respond(503, ['ok' => false, 'code' => 'RELAY_UNAVAILABLE', 'message' => '公网中转服务暂不可用']);
        }
    }

    private function respond(int $status, array $payload): void
    {
        http_response_code($status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
    }
}
