<?php
namespace App\Services;

require_once __DIR__ . '/../helpers/Schema.php';
require_once __DIR__ . '/../helpers/UserZerotier.php';
require_once __DIR__ . '/../helpers/ZeroTierApi.php';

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
            if ($name !== '') {
                $names[strtolower((string) $m['member_id'])] = $name;
            }
        }

        $api = new ZeroTierApi($network['api_url'], $network['api_key']);
        $members = $api->getMembers($nwid);

        $map = [];
        foreach ((array) $members as $member) {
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
            $name = $acct !== '' ? $acct : (isset($names[$nodeId]) ? $names[$nodeId] : '');
            if ($name === '') {
                continue;
            }
            $ips = isset($member['ipAssignments']) ? $member['ipAssignments'] : array();
            foreach ((array) $ips as $ip) {
                $ip = trim((string) $ip);
                if ($ip !== '') {
                    $map[$ip] = $name;
                }
            }
        }
        ksort($map, SORT_NATURAL);
        return $map;
    }
}
