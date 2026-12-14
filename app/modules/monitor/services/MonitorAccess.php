<?php

namespace App\Services;

require_once APP_DIR . '/modules/router/services/RouterService.php';
require_once APP_DIR . '/modules/box/services/BoxAppService.php';

use App\Helpers\DesktopApiException as Fault;

class MonitorAccess
{
    private $db;
    private $userId;
    private $networks;

    public function __construct($db, int $userId)
    {
        $this->db = $db;
        $this->userId = $userId;
    }

    public function requireRemoteService(): void
    {
        $box = new BoxAppService($this->db);
        $app = $box->find('monitor');
        $user = $this->db->fetchOne('SELECT id, role FROM users WHERE id=?', [$this->userId]);
        if (!$app || empty($app['is_active']) || !$user) {
            throw new Fault('MONITOR_UNAVAILABLE', '远程监控服务未启用', 403);
        }
        $block = $box->blockReason($app, $user);
        if ($block !== '') {
            $message = $block === 'purchase' ? '当前账号需要开通 XT 监控服务' : '当前账号无权使用远程监控服务';
            throw new Fault('MONITOR_ACCESS', $message, 403);
        }
    }

    public static function connectedNetworks($value): ?array
    {
        if ($value === null) {
            return null;
        }
        if (!is_string($value) || strlen($value) > 1087) {
            throw new Fault('INVALID_INPUT', '本机网络列表无效', 400);
        }
        $ids = $value === '' ? [] : explode(',', strtolower($value));
        foreach ($ids as $id) {
            if (!preg_match('/^[0-9a-f]{16}$/D', $id)) {
                throw new Fault('INVALID_INPUT', '本机网络 ID 格式不正确', 400);
            }
        }
        return array_values(array_unique($ids));
    }

    private function accountNetworks(): array
    {
        if ($this->networks === null) {
            $this->networks = [];
            foreach ((new RouterService($this->db))->networks($this->userId) as $network) {
                if (RouterService::active($network)) {
                    $this->networks[$network['network_id']] = $network['name'];
                }
            }
        }
        return $this->networks;
    }

    public function routerNetworks(array $router, ?array $connected = null, bool $requireConnected = true): array
    {
        $account = $this->accountNetworks();
        $selected = (json_decode($router['config_json'] ?? '{}', true)['networks'] ?? []);
        $reported = (json_decode($router['status_json'] ?? '{}', true)['networks'] ?? []);
        $authorized = $this->db->fetchAll(
            'SELECT network_id FROM router_network_access WHERE router_id=? AND authorized=1',
            [(int) $router['id']]
        ) ?: [];
        $allowed = array_intersect(array_map('strval', array_keys($account)), is_array($selected) ? $selected : [],
            array_column($authorized, 'network_id'));
        if ($connected !== null) {
            $allowed = array_intersect($allowed, $connected);
        }
        if (!$requireConnected) {
            return array_map(static fn($id) => ['id' => $id, 'name' => $account[$id]], array_values($allowed));
        }
        $result = [];
        foreach (is_array($reported) ? $reported : [] as $network) {
            $id = $network['id'] ?? '';
            if (in_array($id, $allowed, true) && ($network['status'] ?? '') === 'OK' && !empty($network['ip'])) {
                $result[$id] = ['id' => $id, 'name' => $account[$id]];
            }
        }
        return array_values($result);
    }

    public function routers(?array $connected): array
    {
        $routers = $this->db->fetchAll(
            'SELECT id,name,last_seen_at,config_json,status_json FROM router_devices
             WHERE user_id=? AND revoked_at IS NULL ORDER BY id',
            [$this->userId]
        ) ?: [];
        $result = [];
        foreach ($routers as $router) {
            $networks = $this->routerNetworks($router, $connected);
            if (!$networks) {
                continue;
            }
            $status = json_decode($router['status_json'] ?? '{}', true) ?: [];
            $result[] = [
                'id' => (int) $router['id'],
                'name' => $router['name'],
                'online' => strtotime($router['last_seen_at'] ?? '') >= time() - 90,
                'onvif' => version_compare((string) ($status['version'] ?? '0.0.0'), '1.1.13', '>='),
                'networks' => $networks,
            ];
        }
        return $result;
    }
}
