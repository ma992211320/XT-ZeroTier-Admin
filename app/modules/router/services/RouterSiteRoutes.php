<?php
namespace App\Services;

require_once APP_DIR . '/modules/network/helpers/NetworkIpPool.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\NetworkIpPool;
use App\Helpers\NetworkLifecycle;
use App\Helpers\ZeroTierApi;

/** Publishes an owner router's LAN after the router has applied its forwarding rules. */
final class RouterSiteRoutes
{
    public function __construct(private $db, private $apiFactory = null) {}

    public static function lan($value): ?string
    {
        if (!is_string($value) || !preg_match('~^([0-9.]{7,15})/(1[6-9]|2[0-9]|30)$~D', $value, $parts)
            || !filter_var($parts[1], FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return null;
        }
        $pool = NetworkIpPool::poolFromCidr($value);
        return NetworkIpPool::overlapsAny($value, ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16'])
            ? $pool['cidr'] : null;
    }

    public static function chooseTarget(string $lan, array $occupied, int $router): ?string
    {
        if (!NetworkIpPool::overlapsAny($lan, $occupied)) {
            return $lan;
        }
        $prefix = (int) substr(strrchr($lan, '/'), 1);
        $step = 1 << (32 - $prefix);
        $slots = 1 << ($prefix - 12);
        $start = ip2long('10.224.0.0');
        // Bound retries even on a controller with no room left in the mapping pool.
        for ($i = 0; $i < min($slots, 512); ++$i) {
            $target = long2ip($start + (($router + $i) % $slots) * $step) . '/' . $prefix;
            if (!NetworkIpPool::overlapsAny($target, [$lan, ...$occupied])) {
                return $target;
            }
        }
        return null;
    }

    private function network(string $id): ?array
    {
        return $this->db->fetchOne('SELECT * FROM networks WHERE network_id=?', [$id]) ?: null;
    }

    private function api(array $network)
    {
        if ($this->apiFactory) {
            return ($this->apiFactory)($network);
        }
        $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
        if (!$credentials) {
            throw new Fault('CONTROLLER_UNAVAILABLE', '网络控制器暂不可用', 503);
        }
        return new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
    }

    private static function routeTargets(array $routes): array
    {
        return array_values(array_filter(array_column($routes, 'target'), static fn($target) =>
            is_string($target) && !str_contains($target, ':') && $target !== '0.0.0.0/0'));
    }

    private static function exact(array $routes, string $target, string $gateway): bool
    {
        foreach ($routes as $route) {
            if (($route['target'] ?? null) === $target && ($route['via'] ?? null) === $gateway) {
                return true;
            }
        }
        return false;
    }

    private function locked(callable $work)
    {
        $lock = $this->db->fetchOne('SELECT GET_LOCK(?, 3) AS acquired', ['xt_router_site_routes']);
        if (empty($lock['acquired'])) {
            throw new Fault('SITE_ROUTE_BUSY', '现场路由正在同步，请稍后重试', 409);
        }
        try {
            return $work();
        } finally {
            $this->db->fetchOne('SELECT RELEASE_LOCK(?) AS released', ['xt_router_site_routes']);
        }
    }

    public function sync(array $router, array $body): array
    {
        $nwid = $body['network_id'] ?? '';
        $lan = self::lan($body['lan'] ?? null);
        $applied = $body['applied'] ?? null;
        if (!is_string($nwid) || !preg_match('/^[a-f0-9]{16}$/D', $nwid) || !$lan
            || ($applied !== null && self::lan($applied) !== $applied)) {
            throw new Fault('INVALID_INPUT', '现场网段或已应用配置无效', 400);
        }
        $this->ensure();
        return $this->locked(function () use ($router, $nwid, $lan, $applied) {
            $router = $this->db->fetchOne('SELECT * FROM router_devices WHERE id=? AND revoked_at IS NULL', [$router['id']]);
            $network = $this->network($nwid);
            $config = json_decode($router['config_json'] ?? '{}', true)['networks'] ?? [];
            if (!$router || !RouterService::active($network) || (int) $network['user_id'] !== (int) $router['user_id']
                || !in_array($nwid, $config, true) || !$this->db->fetchOne(
                    'SELECT router_id FROM router_network_access WHERE router_id=? AND network_id=? AND authorized=1',
                    [$router['id'], $nwid])) {
                throw new Fault('SITE_ROUTE_FORBIDDEN', '现场路由只能发布到本账号拥有且已授权路由器的网络', 403);
            }
            $api = $this->api($network);
            $info = $api->getNetworkInfo($nwid, true);
            if (($info['private'] ?? null) !== true || !is_array($info['routes'] ?? null)) {
                throw new Fault('SITE_ROUTE_UNAVAILABLE', '现场路由需要有效的私有 ZeroTier 网络', 409);
            }
            $routes = $info['routes'];
            $member = $api->getMemberFresh($nwid, $router['address']);
            $gateway = null;
            $onLink = self::routeTargets(array_filter($routes, static fn($route) => empty($route['via'])));
            if (($member['authorized'] ?? null) === true) {
                foreach ($member['ipAssignments'] ?? [] as $address) {
                    if (is_string($address) && filter_var($address, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)
                        && NetworkIpPool::overlapsAny($address . '/32', $onLink)) {
                        $gateway = $address;
                        break;
                    }
                }
            }
            if ($gateway === null) {
                throw new Fault('SITE_ROUTE_NO_GATEWAY', '等待控制器为现场路由器分配有效的 ZeroTier 地址', 409);
            }
            $id = (int) $router['id'];
            $old = $this->db->fetchOne('SELECT * FROM router_site_routes WHERE router_id=? AND network_id=?', [$id, $nwid]);
            if ($old && ($old['lan'] !== $lan || $old['gateway'] !== $gateway)) {
                $routes = $this->removePublished($api, $nwid, $routes, $old);
                $this->db->execute('DELETE FROM router_site_routes WHERE router_id=? AND network_id=?', [$id, $nwid]);
                $old = null;
            }
            if (!$old) {
                $adopt = self::exact($routes, $lan, $gateway);
                $reserved = $this->db->fetchAll(
                    'SELECT DISTINCT s.target FROM router_site_routes s JOIN router_devices r ON r.id=s.router_id
                     WHERE s.network_id=? OR r.user_id=? OR s.target<>s.lan',
                    [$nwid, $router['user_id']]
                ) ?: [];
                $target = $adopt ? $lan : self::chooseTarget($lan, [...self::routeTargets($routes), ...array_column($reserved, 'target')], $id);
                if ($target === null) {
                    throw new Fault('SITE_ROUTE_NO_PREFIX', '暂无可用的现场映射网段', 409);
                }
                $this->db->execute(
                    'INSERT INTO router_site_routes(router_id,network_id,lan,target,gateway,managed,published) VALUES (?,?,?,?,?,?,0)',
                    [$id, $nwid, $lan, $target, $gateway, $adopt ? 0 : 1]
                );
                $old = ['target' => $target, 'managed' => !$adopt];
            }
            $target = $old['target'];
            $published = false;
            if ($applied === $target) {
                $published = self::exact($routes, $target, $gateway);
                if (!$published) {
                    if (NetworkIpPool::overlapsAny($target, self::routeTargets($routes))) {
                        // Reserve a new mapping on the next request, without replacing the other route.
                        $this->db->execute('DELETE FROM router_site_routes WHERE router_id=? AND network_id=?', [$id, $nwid]);
                        throw new Fault('SITE_ROUTE_CHANGED', '发现新的网段冲突，将自动重新分配', 409);
                    }
                    $this->db->execute('UPDATE router_site_routes SET managed=1 WHERE router_id=? AND network_id=?', [$id, $nwid]);
                    $api->updateNetwork($nwid, ['routes' => [...$routes, ['target' => $target, 'via' => $gateway]]]);
                    $verified = $api->getNetworkInfo($nwid, true);
                    $published = self::exact($verified['routes'] ?? [], $target, $gateway);
                }
                $this->db->execute('UPDATE router_site_routes SET published=? WHERE router_id=? AND network_id=?',
                    [$published ? 1 : 0, $id, $nwid]);
            }
            return ['lan' => $lan, 'target' => $target, 'published' => $published];
        });
    }

    private function removePublished($api, string $nwid, array $routes, array $row): array
    {
        if (empty($row['managed']) || !self::exact($routes, $row['target'], $row['gateway'])) {
            return $routes;
        }
        $routes = array_values(array_filter($routes, static fn($route) =>
            ($route['target'] ?? null) !== $row['target'] || ($route['via'] ?? null) !== $row['gateway']));
        $api->updateNetwork($nwid, ['routes' => $routes]);
        $result = $api->getNetworkInfo($nwid, true);
        if (!is_array($result['routes'] ?? null) || self::exact($result['routes'], $row['target'], $row['gateway'])) {
            throw new Fault('SITE_ROUTE_RETRY', '现场路由撤回等待控制器确认', 503);
        }
        return $result['routes'];
    }

    public function revoke(int $router, string $nwid): void
    {
        $this->locked(function () use ($router, $nwid) {
            $row = $this->db->fetchOne('SELECT * FROM router_site_routes WHERE router_id=? AND network_id=?', [$router, $nwid]);
            if (!$row) {
                return;
            }
            $network = $this->network($nwid);
            if ($network && ($network['lifecycle_status'] ?? '') !== 'deleted' && !empty($row['managed'])) {
                $api = $this->api($network);
                $info = $api->getNetworkInfo($nwid, true);
                if (!is_array($info['routes'] ?? null)) {
                    throw new Fault('SITE_ROUTE_RETRY', '现场路由撤回等待控制器确认', 503);
                }
                $this->removePublished($api, $nwid, $info['routes'], $row);
            }
            $this->db->execute('DELETE FROM router_site_routes WHERE router_id=? AND network_id=?', [$router, $nwid]);
        });
    }

    public function reconcile(): int
    {
        try {
            $rows = $this->db->fetchAll(
                "SELECT s.router_id,s.network_id FROM router_site_routes s
                 LEFT JOIN router_devices r ON r.id=s.router_id
                 LEFT JOIN networks n ON n.network_id=s.network_id
                 LEFT JOIN router_network_access a ON a.router_id=s.router_id AND a.network_id=s.network_id
                 WHERE r.id IS NULL OR r.revoked_at IS NOT NULL OR n.id IS NULL OR n.user_id<>r.user_id
                    OR n.lifecycle_status<>'active' OR n.expiry_date<=NOW()
                    OR a.authorized IS NULL OR a.authorized<>1"
            ) ?: [];
        } catch (\PDOException $error) {
            if ($error->getCode() !== '42S02') {
                throw $error;
            }
            return 0;
        }
        $errors = 0;
        foreach ($rows as $row) {
            try {
                $this->revoke((int) $row['router_id'], $row['network_id']);
            } catch (\Throwable $error) {
                ++$errors;
            }
        }
        return $errors;
    }

    private function ensure(): void
    {
        try {
            $this->db->fetchOne('SELECT router_id FROM router_site_routes LIMIT 1');
        } catch (\PDOException $error) {
            if ($error->getCode() !== '42S02') {
                throw $error;
            }
            $this->db->execute(file_get_contents(DB_DIR . '/migrations/20261109_router_site_routes.sql'));
        }
    }
}
