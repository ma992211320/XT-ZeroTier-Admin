<?php
namespace App\Services;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/UserZerotier.php';
require_once __DIR__ . '/../../../common/helpers/ZeroTierApi.php';

use App\Helpers\Schema;
use App\Helpers\UserZerotier;
use App\Helpers\ZeroTierApi;

/**
 * 输出某张网的「受管 IP → 成员名称」映射，给协助端 / 储存端只读接口用。
 * 返回体不变：ip => name。已绑账号优先用账号姓名，否则回落网络备注。
 * 账号表查失败不影响备注名，避免修复工具拉不到名称。
 */
class MemberIpNameService {
    private $db;

    public function __construct($db) {
        $this->db = $db;
        Schema::ensure($db);
    }

    /**
     * @param string $nwid 16 位 hex 的 ZeroTier 网络 ID
     * @return array ip => name（名称为空的成员不输出）
     * @throws \Exception 网络不在库中或控制器不可达
     */
    public function ipNames($nwid) {
        return $this->nameMaps($nwid, false)['ip_names'];
    }

    /**
     * Keep the account-name map for existing tools and expose the network aliases separately.
     * An ambiguous assigned address may not identify a device, so it is left out of device_names.
     */
    public function nameMaps($nwid, $includeDevices) {
        $nwid = strtolower(trim((string) $nwid));
        if (!preg_match('/^[0-9a-f]{16}$/', $nwid)) {
            throw new \Exception('Network ID 无效');
        }

        $network = $this->db->fetchOne(
            'SELECT api_url, api_key FROM networks WHERE network_id = ?',
            [$nwid]
        );
        if (!$network) {
            throw new \Exception('网络不存在');
        }

        $names = [];
        $dbMembers = $this->db->fetchAll(
            'SELECT member_id, member_name FROM network_members WHERE network_id = ?',
            [$nwid]
        );
        foreach ((array) $dbMembers as $m) {
            if (!is_array($m)) {
                continue;
            }
            $name = trim((string) (isset($m['member_name']) ? $m['member_name'] : ''));
            $nodeId = strtolower((string) $m['member_id']);
            if ($name !== '' || !isset($names[$nodeId])) {
                $names[$nodeId] = $name;
            }
        }

        $map = [];
        $deviceNames = [];
        $ipOwners = [];
        foreach ((array) $this->members($network, $nwid) as $member) {
            if (!is_array($member)) {
                continue;
            }
            $nodeId = strtolower((string) (isset($member['nodeId']) ? $member['nodeId'] : ''));
            if ($nodeId === '') {
                continue;
            }
            $acct = '';
            try {
                $acct = UserZerotier::usernameByAddress($this->db, $nodeId);
            } catch (\Exception $e) {
                $acct = '';
            }
            $alias = $names[$nodeId] ?? '';
            $name = $acct !== '' ? $acct : $alias;
            $ips = (array) ($member['ipAssignments'] ?? []);
            if ($name !== '') {
                foreach ($ips as $ip) {
                    $ip = trim((string) $ip);
                    if ($ip !== '') {
                        $map[$ip] = $name;
                    }
                }
            }
            if (!$includeDevices || !preg_match('/^[0-9a-f]{10}$/', $nodeId)) {
                continue;
            }
            $addresses = [];
            foreach ($ips as $ip) {
                $ip = is_string($ip) ? filter_var(trim($ip), FILTER_VALIDATE_IP) : false;
                if ($ip === false) {
                    continue;
                }
                $ip = inet_ntop(inet_pton($ip));
                if (strpos($ip, '::ffff:') === 0 && filter_var(substr($ip, 7), FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
                    $ip = substr($ip, 7);
                }
                $addresses[$ip] = true;
                if (!array_key_exists($ip, $ipOwners)) {
                    $ipOwners[$ip] = $nodeId;
                } elseif ($ipOwners[$ip] !== $nodeId) {
                    $ipOwners[$ip] = null;
                }
            }
            // The panel's member field overrides a controller alias, including when it was cleared.
            if (!isset($names[$nodeId]) && is_string($member['name'] ?? null)) {
                $alias = trim($member['name']);
            }
            if ($alias !== '' && strcasecmp($alias, $nodeId) !== 0) {
                $deviceNames[$nodeId] = [
                    'name' => $alias,
                    'ips' => array_keys($addresses),
                ];
            }
        }
        foreach ($deviceNames as $nodeId => &$device) {
            $device['ips'] = array_values(array_filter($device['ips'], static function ($ip) use ($ipOwners, $nodeId) {
                return $ipOwners[$ip] === (string) $nodeId;
            }));
        }
        unset($device);

        ksort($map, SORT_NATURAL);
        ksort($deviceNames, SORT_STRING);
        return ['ip_names' => $map, 'device_names' => $deviceNames];
    }

    protected function members($network, $nwid) {
        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
        return $api->getMembers($nwid);
    }
}
