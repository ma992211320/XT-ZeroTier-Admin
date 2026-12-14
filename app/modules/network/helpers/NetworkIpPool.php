<?php
declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Security.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';

/**
 * ZeroTier 受管 IP 池与本地路由。
 * 模块：网络开通。购买按授权档位自动派段；管理员可手填。
 */
class NetworkIpPool
{
    public const SUPERNET = '10.147.0.0/16';

    /**
     * 授权 ≤254 时池子 254；超过则授权数 × 2。
     */
    public static function neededAddresses(int $seats): int
    {
        if ($seats <= 254) {
            return 254;
        }
        return $seats * 2;
    }

    /**
     * 能装下所需地址数的最小前缀（最大 /24，最小 /16）。
     */
    public static function prefixForAddresses(int $needed): int
    {
        for ($prefix = 24; $prefix >= 16; $prefix--) {
            $usable = (1 << (32 - $prefix)) - 2;
            if ($usable >= $needed) {
                return $prefix;
            }
        }
        throw new \Exception('所需 IP 数量超出 10.147.0.0/16 容量，请联系管理员');
    }

    /**
     * 在 10.147.0.0/16 内按席位派一个未重叠网段。
     *
     * @param list<string> $usedCidrs
     * @return array{cidr:string,ipRangeStart:string,ipRangeEnd:string}
     */
    public static function generatePoolForSeats(int $seats, array $usedCidrs = []): array
    {
        $needed = self::neededAddresses($seats);
        $prefix = self::prefixForAddresses($needed);
        $cidr = self::allocateBlock($prefix, $usedCidrs);
        return self::poolFromCidr($cidr);
    }

    /**
     * 兼容旧调用：随机一个未占用 /24。
     *
     * @param list<string> $usedStarts
     * @return array{cidr:string,ipRangeStart:string,ipRangeEnd:string}
     */
    public static function generatePool(array $usedStarts = [])
    {
        $usedCidrs = [];
        foreach ($usedStarts as $start) {
            $cidr = self::cidrFromStart((string) $start);
            if ($cidr !== '') {
                $usedCidrs[] = $cidr;
            }
        }
        return self::generatePoolForSeats(50, $usedCidrs);
    }

    /**
     * 收集控制器上已有路由与 IP 池占用的 CIDR。
     *
     * @return list<string>
     */
    public static function collectUsedCidrs(ZeroTierApi $api): array
    {
        $cidrs = [];
        try {
            $networkIds = $api->getAllNetworks();
            if (!is_array($networkIds)) {
                return $cidrs;
            }
            foreach ($networkIds as $networkId) {
                try {
                    $info = $api->getNetworkInfo($networkId);
                    foreach ($info['routes'] ?? [] as $route) {
                        $target = trim((string) ($route['target'] ?? ''));
                        if (self::isCidr($target)) {
                            $cidrs[] = $target;
                        }
                    }
                    foreach ($info['ipAssignmentPools'] ?? [] as $pool) {
                        $start = trim((string) ($pool['ipRangeStart'] ?? ''));
                        $end = trim((string) ($pool['ipRangeEnd'] ?? ''));
                        $fromPool = self::cidrCovering($start, $end);
                        if ($fromPool !== '') {
                            $cidrs[] = $fromPool;
                        }
                    }
                } catch (\Exception $e) {
                    Security::log('读取网络 IP 池失败: ' . $networkId . ' - ' . $e->getMessage(), 'error');
                }
            }
        } catch (\Exception $e) {
            Security::log('收集已有 IP 池失败: ' . $e->getMessage(), 'error');
        }
        return array_values(array_unique($cidrs));
    }

    /**
     * 收集已有池起始地址（管理员手填冲突检测）。
     *
     * @return list<string>
     */
    public static function collectUsedPoolStarts(ZeroTierApi $api)
    {
        $starts = [];
        foreach (self::collectUsedCidrs($api) as $cidr) {
            $pool = self::poolFromCidr($cidr);
            $starts[] = $pool['ipRangeStart'];
        }
        return $starts;
    }

    /**
     * @param array $pool
     * @return array{cidr:string,ipRangeStart:string,ipRangeEnd:string}
     */
    public static function normalizePool(array $pool)
    {
        $start = trim((string) ($pool['ipRangeStart'] ?? $pool['ip_start'] ?? ''));
        $end = trim((string) ($pool['ipRangeEnd'] ?? $pool['ip_end'] ?? ''));
        $cidr = trim((string) ($pool['cidr'] ?? ''));

        if ($start === '' || $end === '' || !filter_var($start, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) || !filter_var($end, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            throw new \Exception('IP 池起始/结束地址无效');
        }
        if (ip2long($start) > ip2long($end)) {
            throw new \Exception('IP 池起始地址不能大于结束地址');
        }
        if ($cidr === '') {
            $parts = explode('.', $start);
            $cidr = $parts[0] . '.' . $parts[1] . '.' . $parts[2] . '.0/24';
        }
        if (!self::isCidr($cidr)) {
            throw new \Exception('CIDR 网段格式无效');
        }

        return [
            'cidr' => $cidr,
            'ipRangeStart' => $start,
            'ipRangeEnd' => $end,
        ];
    }

    /**
     * 新网段是否与已占用 CIDR 重叠。
     *
     * @param list<string> $usedCidrs
     */
    public static function overlapsAny(string $cidr, array $usedCidrs): bool
    {
        foreach ($usedCidrs as $used) {
            if (self::cidrsOverlap($cidr, (string) $used)) {
                return true;
            }
        }
        return false;
    }

    /**
     * 为新网络添加 IP 池、本地路由，并启用 IPv4 自动分配。
     *
     * @return array{cidr:string,ipRangeStart:string,ipRangeEnd:string}
     */
    public static function applyPool(ZeroTierApi $api, $networkId, array $pool)
    {
        $pool = self::normalizePool($pool);
        $networkInfo = $api->getNetworkInfo($networkId);

        if (!isset($networkInfo['ipAssignmentPools']) || !is_array($networkInfo['ipAssignmentPools'])) {
            $networkInfo['ipAssignmentPools'] = [];
        }

        $exists = false;
        foreach ($networkInfo['ipAssignmentPools'] as $existing) {
            if (($existing['ipRangeStart'] ?? '') === $pool['ipRangeStart']
                && ($existing['ipRangeEnd'] ?? '') === $pool['ipRangeEnd']) {
                $exists = true;
                break;
            }
        }
        if (!$exists) {
            $networkInfo['ipAssignmentPools'][] = [
                'ipRangeStart' => $pool['ipRangeStart'],
                'ipRangeEnd' => $pool['ipRangeEnd'],
            ];
        }

        if (!isset($networkInfo['routes']) || !is_array($networkInfo['routes'])) {
            $networkInfo['routes'] = [];
        }

        $routeExists = false;
        foreach ($networkInfo['routes'] as $route) {
            if (($route['target'] ?? '') === $pool['cidr']) {
                $routeExists = true;
                break;
            }
        }
        if (!$routeExists) {
            $networkInfo['routes'][] = [
                'target' => $pool['cidr'],
                'via' => null,
            ];
        }

        $networkInfo['v4AssignMode'] = ['zt' => true];
        $networkInfo['private'] = true;
        $api->updateNetwork($networkId, $networkInfo);

        return $pool;
    }

    public static function applyDefaultPool(ZeroTierApi $api, $networkId, array $usedStarts = [])
    {
        return self::applyPool($api, $networkId, self::generatePool($usedStarts));
    }

    /**
     * @return array{cidr:string,ipRangeStart:string,ipRangeEnd:string}
     */
    public static function poolFromCidr(string $cidr): array
    {
        if (!self::isCidr($cidr)) {
            throw new \Exception('CIDR 网段格式无效');
        }
        [$net, $prefix] = explode('/', $cidr, 2);
        $prefix = (int) $prefix;
        $base = ip2long($net);
        if ($base === false) {
            throw new \Exception('CIDR 网段格式无效');
        }
        $size = 1 << (32 - $prefix);
        return [
            'cidr' => long2ip($base) . '/' . $prefix,
            'ipRangeStart' => long2ip($base + 1),
            'ipRangeEnd' => long2ip($base + $size - 2),
        ];
    }

    /**
     * @param list<string> $usedCidrs
     */
    private static function allocateBlock(int $prefix, array $usedCidrs): string
    {
        $base = ip2long('10.147.0.0');
        $last = ip2long('10.147.255.255');
        $step = 1 << (32 - $prefix);
        for ($addr = $base; $addr + $step - 1 <= $last; $addr += $step) {
            $cidr = long2ip($addr) . '/' . $prefix;
            if (!self::overlapsAny($cidr, $usedCidrs)) {
                return $cidr;
            }
        }
        throw new \Exception('地址空间 10.147.0.0/16 已无可用网段，请联系管理员');
    }

    private static function isCidr(string $cidr): bool
    {
        if (!preg_match('/^(\d{1,3}\.){3}\d{1,3}\/(\d{1,2})$/', $cidr, $m)) {
            return false;
        }
        $prefix = (int) $m[2];
        if ($prefix < 0 || $prefix > 32) {
            return false;
        }
        $ip = substr($cidr, 0, (int) strrpos($cidr, '/'));
        return (bool) filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4);
    }

    private static function cidrsOverlap(string $a, string $b): bool
    {
        $ra = self::cidrRange($a);
        $rb = self::cidrRange($b);
        if ($ra === null || $rb === null) {
            return false;
        }
        return $ra[0] <= $rb[1] && $rb[0] <= $ra[1];
    }

    /**
     * @return array{0:int,1:int}|null
     */
    private static function cidrRange(string $cidr)
    {
        if (!self::isCidr($cidr)) {
            return null;
        }
        [$ip, $prefix] = explode('/', $cidr, 2);
        $prefix = (int) $prefix;
        $addr = ip2long($ip);
        if ($addr === false) {
            return null;
        }
        $addr = $addr & 0xFFFFFFFF;
        $hostBits = 32 - $prefix;
        $mask = $hostBits >= 32 ? 0 : ((~((1 << $hostBits) - 1)) & 0xFFFFFFFF);
        $start = $addr & $mask;
        $end = $start | (~$mask & 0xFFFFFFFF);
        return [$start, $end];
    }

    private static function cidrFromStart(string $start): string
    {
        if (!filter_var($start, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return '';
        }
        $parts = explode('.', $start);
        return $parts[0] . '.' . $parts[1] . '.' . $parts[2] . '.0/24';
    }

    private static function cidrCovering(string $start, string $end): string
    {
        if (!filter_var($start, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) || !filter_var($end, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return '';
        }
        $a = ip2long($start) & 0xFFFFFFFF;
        $b = ip2long($end) & 0xFFFFFFFF;
        if ($a > $b) {
            return '';
        }
        $xor = $a ^ $b;
        $prefix = 32;
        while ($xor > 0 && $prefix > 0) {
            $xor >>= 1;
            $prefix--;
        }
        $mask = $prefix === 0 ? 0 : ((~((1 << (32 - $prefix)) - 1)) & 0xFFFFFFFF);
        $net = $a & $mask;
        return long2ip($net) . '/' . $prefix;
    }
}
