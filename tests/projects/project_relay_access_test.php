<?php

declare(strict_types=1);

define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
require_once APP_DIR . '/modules/projects/services/ProjectRelayAccess.php';

use App\Helpers\DesktopApiException;
use App\Helpers\Schema;
use App\Services\ProjectRelayAccess;

final class RelayTestDb
{
    public bool $revoked = false;
    public int $nodeOwner = 17;
    public array $license;
    public array $device;

    public function fetchAll(string $sql, array $params): array
    {
        if (str_contains($sql, 'FROM storaged_licenses WHERE install_id')) {
            return [$this->license];
        }
        if (str_contains($sql, 'FROM network_members')) {
            return [['network_id' => 'aaaaaaaaaaaaaaaa']];
        }
        throw new RuntimeException('Unexpected query: ' . $sql);
    }

    public function fetchOne(string $sql, array $params): array|false
    {
        if (str_contains($sql, 'FROM users WHERE id')) {
            return ['id' => 17];
        }
        if (str_contains($sql, 'FROM user_zerotier_nodes')) {
            return ['user_id' => $this->nodeOwner];
        }
        if (str_contains($sql, 'FROM storaged_licenses WHERE refresh_token_hash')) {
            return hash_equals($this->license['refresh_token_hash'], $params[0]) ? $this->license : false;
        }
        if (str_contains($sql, 'FROM storaged_acl_devices')) {
            return $this->device;
        }
        if (str_contains($sql, 'FROM storaged_acl_commands')) {
            return $this->revoked ? ['id' => 1] : false;
        }
        if (str_contains($sql, 'FROM networks')) {
            return false; // Unknown or expired networks cannot satisfy the live check.
        }
        throw new RuntimeException('Unexpected query: ' . $sql);
    }
}

function requireRelay(bool $condition, string $message): void
{
    if (!$condition) {
        throw new RuntimeException($message);
    }
}

function requireRelayError(callable $run, string $expected): void
{
    try {
        $run();
    } catch (DesktopApiException $error) {
        requireRelay($error->errorCode === $expected, "Expected $expected, got " . $error->errorCode);
        return;
    }
    throw new RuntimeException("Expected $expected");
}

(new ReflectionProperty(Schema::class, 'ensured'))->setValue(null, true);
$key = str_repeat('a', 64);
$keyFile = tempnam(sys_get_temp_dir(), 'xt-project-relay-');
file_put_contents($keyFile, $key);
putenv('XT_PROJECT_RELAY_KEY_FILE=' . $keyFile);

try {
    $db = new RelayTestDb();
    $install = str_repeat('e', 40);
    $network = str_repeat('a', 16);
    $refresh = str_repeat('2', 64);
    $now = time();
    $db->license = [
        'id' => 12, 'install_id' => $install, 'status' => 'active',
        'expires_at' => date('Y-m-d H:i:s', $now + 86400),
        'refresh_token_hash' => hash('sha256', $refresh),
        'host_network_json' => json_encode([
            'install_id' => $install, 'ips' => ['10.70.10.3'],
            'reported_at' => date('Y-m-d H:i:s', $now),
        ]),
    ];
    $db->device = ['device_id' => 'device-a', 'account_id' => 17, 'status' => 'approved', 'ip' => '10.70.10.27'];
    $user = ['user_id' => 17, 'product' => 'client', 'zerotier_address' => 'bbbbbbbbbb',
        'expires_at' => date('Y-m-d H:i:s', $now + 300)];
    $client = ['install_id' => $install, 'device_id' => 'device-a', 'host' => '10.70.10.3'];
    $relay = new ProjectRelayAccess($db);

    $host = ProjectRelayAccess::signTicket($key, $db->license, $network, 'host', time() + 50);
    $parts = explode('.', $host);
    requireRelay(count($parts) === 5 && $parts[1] === 'host', 'bound storage receives a host ticket');
    requireRelay(hash_hmac('sha256', implode('.', array_slice($parts, 0, 4)), $key) === $parts[4], 'signature format');
    requireRelay((int) $parts[2] <= time() + 40, 'ticket lifetime limit');
    $peer = explode('.', ProjectRelayAccess::signTicket($key, $db->license, $network, 'client', time() + 5));
    requireRelay($peer[0] === $parts[0] && $peer[1] === 'client', 'same installation uses matching scope with distinct roles');
    $other = explode('.', ProjectRelayAccess::signTicket($key, ['id' => 13] + $db->license, $network, 'host', time() + 5));
    requireRelay($other[0] !== $parts[0], 'same install ID under a different license cannot claim the storage slot');
    $otherNetwork = explode('.', ProjectRelayAccess::signTicket($key, $db->license, str_repeat('b', 16), 'host', time() + 5));
    requireRelay($otherNetwork[0] !== $parts[0], 'host and client cannot pair across networks');
    $hostInput = ['install_id' => $install, 'network_id' => $network, 'refresh_token' => $refresh];
    requireRelayError(fn() => $relay->hostTicket(['refresh_token' => str_repeat('3', 64)] + $hostInput), 'TOKEN_INVALID');
    requireRelayError(fn() => $relay->hostTicket($hostInput), 'RELAY_FORBIDDEN');
    requireRelayError(fn() => $relay->clientTicket(['product' => 'storaged'] + $user, $client), 'TOKEN_INVALID');
    requireRelayError(fn() => $relay->clientTicket($user, ['host' => '10.70.10.4'] + $client), 'RELAY_FORBIDDEN');
    requireRelayError(fn() => $relay->clientTicket($user, ['node_id' => 'cccccccccc'] + $client), 'RELAY_FORBIDDEN');
    $db->nodeOwner = 27;
    requireRelayError(fn() => $relay->clientTicket($user, $client), 'RELAY_FORBIDDEN');
    $db->nodeOwner = 17;
    $db->device['account_id'] = 27;
    requireRelayError(fn() => $relay->clientTicket($user, $client), 'RELAY_FORBIDDEN');
    $db->device['account_id'] = 17;
    $db->revoked = true;
    requireRelayError(fn() => $relay->clientTicket($user, $client), 'RELAY_FORBIDDEN');
    $db->revoked = false;
    requireRelayError(fn() => $relay->clientTicket($user, $client), 'RELAY_FORBIDDEN');
} finally {
    putenv('XT_PROJECT_RELAY_KEY_FILE');
    unlink($keyFile);
}

echo "Project relay authorization tests passed\n";
