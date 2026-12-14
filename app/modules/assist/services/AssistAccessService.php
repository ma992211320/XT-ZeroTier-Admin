<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
use App\Helpers\ZeroTierApi;
use App\Helpers\NetworkLifecycle;
use App\Helpers\DesktopApiException;

/** 品茗协助端专用授权。只管理本服务发放的客户权限，不接管已有手工授权。 */
class AssistAccessService {
    private $db;
    public function __construct($db) { $this->db = $db; }
    public function settings() {
        try {
            $row = $this->db->fetchOne('SELECT network_id, lock_host, lock_port FROM assist_access_settings WHERE id = 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            $row = false;
        }
        if (!$row) {
            foreach (explode(';',file_get_contents(DB_DIR . '/migrations/20261020_assist_access.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
            $row = $this->db->fetchOne('SELECT network_id, lock_host, lock_port FROM assist_access_settings WHERE id = 1');
        }
        if (!$row) { throw new \RuntimeException('协助端设置未初始化'); }
        try {
            $this->db->fetchOne('SELECT node_id FROM assist_node_types LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(';',file_get_contents(DB_DIR . '/migrations/20261020_assist_node_types.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        return $row;
    }
    /** 节点身份只按 10 位 ZeroTier ID 判定，账号及网站角色均不参与。 */
    public function nodeType($nodeId) {
        $row = $this->db->fetchOne('SELECT node_type FROM assist_node_types WHERE node_id = ?', [$nodeId]);
        return $row['node_type'] ?? 'customer';
    }
    public function setNodeType($nodeId, $type) {
        $nodeId = strtolower(trim((string)$nodeId));
        if (!preg_match('/^[a-f0-9]{10}$/D',$nodeId) || !in_array($type,['customer','employee','admin'],true)) {
            throw new DesktopApiException('INVALID_NODE_TYPE','请输入 10 位 ZeroTier 节点 ID 并选择身份',400);
        }
        $cfg = $this->settings();
        $networks = [$cfg['network_id']];
        foreach ($this->db->fetchAll('SELECT DISTINCT network_id FROM assist_devices WHERE node_id=?',[$nodeId]) as $row) {
            $networks[] = $row['network_id'];
        }
        $networks = array_values(array_unique($networks)); sort($networks);
        // 与该节点各网络的激活、撤权串行，修改身份时不会被到期任务抢先处理。
        $apply = function($i) use (&$apply,$networks,$nodeId,$type) {
            if ($i < count($networks)) {
                return $this->locked($networks[$i],function() use (&$apply,$i) { return $apply($i+1); });
            }
            $this->db->execute('INSERT INTO assist_node_types(node_id,node_type) VALUES (?,?) ON DUPLICATE KEY UPDATE node_type=VALUES(node_type),updated_at=NOW()',[$nodeId,$type]);
        };
        $apply(0);
    }
    protected function api($nwid) {
        $n = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$nwid]);
        if (!$n || in_array($n['lifecycle_status'] ?? '', ['expired','deleted'], true)) {
            throw new DesktopApiException('NETWORK_UNAVAILABLE', '网络已停用，请联系管理员', 409);
        }
        $c = NetworkLifecycle::resolveApiCredentials($this->db, $n);
        if (!$c) { throw new \RuntimeException('网络控制器未配置'); }
        return new ZeroTierApi($c['api_url'], $c['api_key']);
    }
    public function locked($network, callable $fn) {
        $key = 'assist-access:' . $network;
        $r = $this->db->fetchOne('SELECT GET_LOCK(?, 10) AS acquired', [$key]);
        if ((int) ($r['acquired'] ?? 0) !== 1) { throw new DesktopApiException('BUSY','正在处理，请稍后重试',409); }
        try { return $fn(); } finally { $this->db->fetchOne('SELECT RELEASE_LOCK(?)', [$key]); }
    }
    public function device($uid, array $body) {
        $cfg = $this->settings();
        $node = strtolower(trim((string) ($body['node_id'] ?? '')));
        $secret = (string) ($body['device_secret'] ?? '');
        if (!preg_match('/^[a-f0-9]{10}$/D', $node) || !preg_match('/^[a-f0-9]{64}$/D', $secret)) {
            throw new DesktopApiException('INVALID_DEVICE','请先完成网络准备',400);
        }
        if (ZeroTierApi::isControllerNode($node, $cfg['network_id'])) { throw new DesktopApiException('INVALID_DEVICE','不能绑定控制器节点',403); }
        $hash = hash('sha256', $secret);
        $this->db->execute('INSERT IGNORE INTO assist_devices (user_id,network_id,node_id,device_hash,device_name) VALUES (?,?,?,?,?)',
            [$uid,$cfg['network_id'],$node,$hash,mb_substr(trim((string)($body['device_name'] ?? '')),0,100)]);
        $d = $this->db->fetchOne('SELECT * FROM assist_devices WHERE network_id = ? AND node_id = ?', [$cfg['network_id'],$node]);
        if (!$d || (int)$d['user_id'] !== (int)$uid || !hash_equals($d['device_hash'], $hash)) {
            throw new DesktopApiException('DEVICE_BOUND','这台设备已绑定其他账号或安装身份，请联系管理员解绑',409);
        }
        $this->db->execute('UPDATE assist_devices SET last_seen_at = NOW() WHERE id = ?',[$d['id']]);
        return $d;
    }
    /** 网络详情读取 network_members.member_name；仅同步本服务管理的客户节点。 */
    private function syncCustomerMember(array $device, $authorized = null) {
        $name = '（客户：' . $device['expires_at'] . '）';
        $existing = $this->db->fetchOne(
            'SELECT member_name,authorization_status FROM network_members WHERE network_id=? AND member_id=?',
            [$device['network_id'],$device['node_id']]
        );
        if (!$existing) {
            $this->db->execute(
                'INSERT INTO network_members (network_id,member_id,member_name,authorization_status) VALUES (?,?,?,?)',
                [$device['network_id'],$device['node_id'],$name,$authorized === true ? 1 : 0]
            );
        } elseif ($existing['member_name'] !== $name || ($authorized !== null && (int)$existing['authorization_status'] !== (int)$authorized)) {
            if ($authorized === null) {
                $this->db->execute('UPDATE network_members SET member_name=?,updated_at=NOW() WHERE network_id=? AND member_id=?',
                    [$name,$device['network_id'],$device['node_id']]);
            } else {
                $this->db->execute('UPDATE network_members SET member_name=?,authorization_status=?,updated_at=NOW() WHERE network_id=? AND member_id=?',
                    [$name,(int)$authorized,$device['network_id'],$device['node_id']]);
            }
        }
        // 不把客户期限写入通用 expiry_at，避免通用任务误撤销后来改为员工的节点。
    }
    public function status($uid, array $body) {
        $d = $this->device($uid, $body);
        return $this->locked($d['network_id'], function () use ($uid,$d) {
            $d = $this->db->fetchOne('SELECT * FROM assist_devices WHERE id = ?',[$d['id']]);
            $type = $this->nodeType($d['node_id']);
            $staff = in_array($type,['employee','admin'],true);
            $valid = $staff || ($d['access_type'] === 'customer' && $d['state'] === 'active' && strtotime($d['expires_at'] ?? '') > time());
            if ($valid && !$staff) {
                // 上次激活时控制器暂不可用：心跳会重试，直到到期；与撤权共用同一把锁。
                $api = $this->api($d['network_id']);
                $member = $api->getMemberFresh($d['network_id'],$d['node_id']);
                if (empty($member['authorized'])) { $api->authorizeMember($d['network_id'],$d['node_id']); }
                $this->syncCustomerMember($d,true);
            }
            return ['user_type'=>$type,'node_id'=>$d['node_id'],'access_type'=>$staff ? $type : $d['access_type'],'valid'=>$valid,
                'expires_at'=>$staff ? null : $d['expires_at'], 'state'=>$valid ? 'active' : $d['state'],
                'device_id'=>(int)$d['id'],'settings'=>$this->settings()];
        });
    }
    public function activate($uid, array $body) {
        $plain = strtoupper(preg_replace('/[\s-]+/','',(string)($body['code'] ?? '')));
        if (!preg_match('/^[A-F0-9]{32}$/D',$plain)) { throw new DesktopApiException('INVALID_CODE','激活码不正确',400); }
        $d = $this->device($uid,$body);
        return $this->locked($d['network_id'],function () use ($uid,$body,$plain,$d) {
            $d = $this->db->fetchOne('SELECT * FROM assist_devices WHERE id = ?',[$d['id']]);
            $type = $this->nodeType($d['node_id']);
            if (in_array($type,['admin','employee'],true)) { throw new DesktopApiException('STAFF_EXEMPT','该 ZeroTier 节点已标记为员工或管理员，无需客户激活码',409); }
            $api = $this->api($d['network_id']);
            $member = $api->getMemberFresh($d['network_id'],$d['node_id']);
            if (empty($member['id']) && empty($member['address'])) { throw new DesktopApiException('NOT_JOINED','正在等待入网，请稍后重试',409); }
            if ($d['access_type'] === 'employee' || ($d['access_type'] !== 'customer' && !empty($member['authorized']))) {
                throw new DesktopApiException('MANUAL_AUTH','本机已有独立授权，可直接诊断修复；如需转为客户授权请联系管理员',409);
            }
            $this->db->beginTransaction();
            try {
                $c = $this->db->fetchOne('SELECT * FROM assist_activation_codes WHERE code_hash = ? FOR UPDATE',[hash('sha256',$plain)]);
                if (!$c || $c['state'] === 'revoked' || $c['network_id'] !== $d['network_id']) { throw new DesktopApiException('INVALID_CODE','激活码无效或不适用于当前网络',400); }
                if ($c['state'] === 'used') {
                    if ((int)$c['used_by'] !== (int)$uid || (int)$c['device_id'] !== (int)$d['id']) { throw new DesktopApiException('CODE_USED','激活码已被使用',409); }
                    $this->db->commit();
                    return ['activated'=>true]; // 同一设备重复请求不会重复延长。
                }
                $base = max(time(),strtotime($d['expires_at'] ?? '') ?: 0);
                $expires = date('Y-m-d H:i:s',$base + (int)$c['duration_days'] * 86400);
                $this->db->execute("UPDATE assist_devices SET access_type='customer',state='active',expires_at=? WHERE id=?",[$expires,$d['id']]);
                $this->db->execute("UPDATE assist_activation_codes SET state='used',code_plain=NULL,used_by=?,device_id=?,used_at=NOW() WHERE id=?",[$uid,$d['id'],$c['id']]);
                $d['expires_at']=$expires;
                $this->syncCustomerMember($d);
                // 先持久化到期记录，再放行控制器，避免中途崩溃产生永久授权。
                $this->db->commit();
            } catch (\Throwable $e) { if ($this->db->getPdo()->inTransaction()) {$this->db->rollBack();} throw $e; }
            $api->authorizeMember($d['network_id'],$d['node_id']);
            $this->syncCustomerMember($d,true);
            return ['activated'=>true];
        });
    }
    public function expire() {
        $this->settings();
        $done=0; $errors=0;
        $rows=$this->db->fetchAll("SELECT id,network_id FROM assist_devices WHERE access_type='customer' AND state IN ('active','revoking') AND (expires_at <= NOW() OR state='revoking')");
        foreach ($rows as $row) {
            try { $this->locked($row['network_id'],function () use ($row,&$done) {
                $d=$this->db->fetchOne('SELECT * FROM assist_devices WHERE id=?',[$row['id']]);
                if (!$d || $d['access_type'] !== 'customer' || !in_array($d['state'],['active','revoking'],true)) {return;}
                if ($d['state'] !== 'revoking' && strtotime($d['expires_at']) > time()) {return;}
                // 只豁免被明确标记的节点，不继承注册账号或网站管理员身份。
                if (in_array($this->nodeType($d['node_id']),['admin','employee'],true)) {return;}
                $this->api($d['network_id'])->deauthorizeMember($d['network_id'],$d['node_id']);
                $this->syncCustomerMember($d,false);
                $this->db->execute("UPDATE assist_devices SET state='expired' WHERE id=?",[$d['id']]);$done++;
            }); } catch (\Throwable $e) { $errors++; error_log('assist expiry failed device='.$row['id'].': '.$e->getMessage()); }
        }
        return ['revoked'=>$done,'errors'=>$errors];
    }
}
