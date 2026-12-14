<?php
declare(strict_types=1);

namespace App\Services;

use App\Helpers\DesktopApiException as Fault;
use App\Helpers\NetworkLifecycle;
use App\Helpers\ZeroTierApi;

require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';

/** Short-lived directory of authenticated box services in one private ZeroTier network. */
final class BoxRelayDirectory
{
    public const LEASE = 90;

    /** Either a global switch or one exact network/node pair for a pilot. */
    public static function serverRelayPolicy(): bool|array
    {
        $file = (defined('CONFIG_DIR') ? CONFIG_DIR : dirname(APP_DIR).'/config') . '/box-server-relay.php';
        if (!is_file($file) || !is_readable($file)) { return false; }
        try {
            $policy = require $file;
        } catch (\Throwable $e) {
            return false;
        }
        if ($policy === true) { return true; }
        if (!is_array($policy) || count($policy) !== 2 ||
            !is_string($policy['network_id'] ?? null) || !preg_match('/^[a-f0-9]{16}$/D', $policy['network_id']) ||
            !is_string($policy['node_id'] ?? null) || !preg_match('/^[a-f0-9]{10}$/D', $policy['node_id'])) {
            return false;
        }
        return $policy;
    }

    public static function serverRelayAllows(bool|array $policy, string $network, string $node): bool
    {
        return $policy === true || (is_array($policy) && $policy['network_id'] === $network && $policy['node_id'] === $node);
    }

    private static function context($db, array $body): array
    {
        $net = $body['network_id'] ?? null;
        $node = $body['node_id'] ?? null;
        if (!is_string($net) || !preg_match('/^[a-f0-9]{16}$/D', $net) ||
            !is_string($node) || !preg_match('/^[a-f0-9]{10}$/D', $node)) {
            throw new Fault('INVALID_INPUT', '设备或网络标识无效');
        }
        $network = $db->fetchOne("SELECT network_id, server_id, api_url, api_key, UNIX_TIMESTAMP(expiry_date) AS expiry FROM networks
            WHERE network_id=? AND deleted_at IS NULL AND COALESCE(lifecycle_status,'active')='active' AND (expiry_date IS NULL OR expiry_date>NOW())", [$net]);
        $credentials = $network ? NetworkLifecycle::resolveApiCredentials($db, $network) : null;
        if (!$credentials) { throw new Fault('DENIED', '无法验证当前网络授权', 403); }
        return [$net, $node, $credentials, (int)($network['expiry'] ?? 0)];
    }

    private static function mac(string $net, string $node, string $nonce, string $secret): string
    {
        return hash_hmac('sha256', "XTBOX-RELAY-1\n$net\n$node\n$nonce", $secret);
    }

    public static function challenge($db, array $body): array
    {
        [$net, $node, $creds] = self::context($db, $body);
        $nonce = sprintf('%08x', time()) . bin2hex(random_bytes(16));
        return ['challenge'=>$nonce . self::mac($net, $node, $nonce, $creds['api_key'])];
    }

    /** Only an unconditional IPv4 permit is currently supported. Never widen custom flow rules. */
    public static function eligiblePolicy(array $network, string $net): bool
    {
        $rules = $network['rules'] ?? [];
        if (($network['nwid'] ?? $network['id'] ?? '') !== $net || ($network['private'] ?? false) !== true ||
            !is_array($rules) || count($rules) !== 1 || !is_array($rules[0] ?? null)) { return false; }
        $rule = $rules[0];
        return ($rule['type'] ?? '') === 'ACTION_ACCEPT' && empty($rule['not']) && empty($rule['or'])
            && !array_diff(array_keys($rule), ['type', 'not', 'or']);
    }

    /** ZeroTier idtool signs the first 32 bytes of SHA-512 with the identity's Ed25519 key. */
    public static function verifyProof(string $identity, string $node, string $message, string $signature): bool
    {
        if (!preg_match('/^([0-9a-f]{10}):0:([0-9a-f]{128})$/Di', $identity, $m) ||
            strtolower($m[1]) !== $node || !preg_match('/^[0-9a-f]{192}$/Di', $signature)) { return false; }
        $sig = hex2bin($signature);
        $digest = substr(hash('sha512', $message, true), 0, 32);
        return hash_equals($digest, substr($sig, 64)) &&
            sodium_crypto_sign_verify_detached(substr($sig, 0, 64), $digest, substr(hex2bin($m[2]), 32));
    }

    public static function exchange($db, array $body): array
    {
        [$net, $node, $creds, $networkExpiry] = self::context($db, $body);
        $challenge = $body['challenge'] ?? null;
        $key = $body['public_key'] ?? null;
        $ip = $body['ip'] ?? null;
        $sig = $body['signature'] ?? null;
        $now = time();
        if (!is_string($challenge) || !preg_match('/^[0-9a-f]{104}$/D', $challenge) ||
            !is_string($key) || !preg_match('/^[0-9a-f]{64}$/D', $key) || $key === str_repeat('0',64) ||
            !is_string($sig) || !preg_match('/^[0-9a-f]{192}$/D', $sig) ||
            !is_string($ip) || !filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            throw new Fault('INVALID_INPUT', '设备证明格式无效');
        }
        $issued = hexdec(substr($challenge, 0, 8));
        $nonce = substr($challenge, 0, 40);
        if ($issued > $now || $issued < $now-30 || !hash_equals(self::mac($net,$node,$nonce,$creds['api_key']), substr($challenge,40))) {
            throw new Fault('STALE', '设备挑战已失效', 401);
        }
        // Verify the signature against the controller's identity, never a self-asserted public identity.
        $api = new ZeroTierApi($creds['api_url'], $creds['api_key']);
        try {
            $member = $api->getMemberFresh($net, $node);
        } catch (\Exception $e) {
            if ((int)$e->getCode() === 404) { throw new Fault('DENIED', '成员已移除', 403); }
            throw $e;
        }
        if (!is_array($member) || ($member['authorized'] ?? false) !== true ||
            ($member['nwid'] ?? '') !== $net || !in_array($ip, $member['ipAssignments'] ?? [], true) ||
            (!empty($member['authenticationExpiryTime']) && empty($member['ssoExempt']) && (int)$member['authenticationExpiryTime'] < $now*1000) ||
            !self::verifyProof((string)($member['identity'] ?? ''), $node, "XTBOX-RELAY-1\n$net\n$node\n$ip\n$key\n$challenge", $sig)) {
            throw new Fault('DENIED', '设备签名或成员授权无效', 403);
        }
        try {
            $info = $api->getNetworkInfo($net, true);
        } catch (\Exception $e) {
            if ((int)$e->getCode() === 404) { throw new Fault('DENIED', '网络已移除', 403); }
            throw $e;
        }
        if (!is_array($info) || !self::eligiblePolicy($info, $net)) {
            throw new Fault('POLICY', '当前网络策略不允许启用成员中转', 403);
        }
        if (!empty($info['ssoEnabled']) && empty($member['ssoExempt']) &&
            (int)($member['authenticationExpiryTime'] ?? 0) <= $now * 1000) {
            throw new Fault('DENIED', '成员登录授权已到期', 403);
        }
        $account = $db->fetchOne('SELECT authorization_status, UNIX_TIMESTAMP(expiry_at) AS expiry
            FROM network_members WHERE network_id=? AND member_id=?', [$net,$node]);
        $limits = [$now + self::LEASE];
        if ($networkExpiry > 0) { $limits[] = $networkExpiry; }
        if ($account) {
            if ((int)$account['authorization_status'] !== 1) {
                throw new Fault('DENIED', '本站成员授权已撤销', 403);
            }
            if ($account['expiry'] !== null) { $limits[] = (int)$account['expiry']; }
        }
        if (!empty($member['authenticationExpiryTime']) && empty($member['ssoExempt'])) {
            $limits[] = intdiv((int)$member['authenticationExpiryTime'], 1000);
        }
        $expires = min($limits);
        if ($expires <= $now) { throw new Fault('DENIED', '成员授权已到期', 403); }
        $token = bin2hex(random_bytes(32));
        $db->beginTransaction();
        try {
            $db->execute('INSERT INTO box_relay_devices (network_id,node_id) VALUES (?,?) ON DUPLICATE KEY UPDATE node_id=VALUES(node_id)',[$net,$node]);
            $row = $db->fetchOne('SELECT issued_at FROM box_relay_devices WHERE network_id=? AND node_id=? FOR UPDATE',[$net,$node]);
            if (!$row || $issued <= (int)$row['issued_at']) { throw new Fault('STALE', '请重新获取设备挑战', 409); }
            $db->execute('UPDATE box_relay_devices SET previous_hash=token_hash,previous_expiry=expires_at,
                token_hash=?,ip=?,public_key=?,issued_at=?,expires_at=? WHERE network_id=? AND node_id=?',
                [hash('sha256',$token),$ip,$key,$issued,$expires,$net,$node]);
            $peers=$db->fetchAll('SELECT node_id,ip,public_key,expires_at FROM box_relay_devices WHERE network_id=? AND expires_at>? ORDER BY node_id LIMIT 257',[$net,$now]) ?: [];
            if (count($peers)>256) { throw new Fault('CAPACITY','成员目录已达容量',429); }
            $db->commit();
        } catch (\Throwable $e) { $db->rollBack(); throw $e; }
        return ['token'=>$token,'expires_at'=>$expires,'server_time'=>$now,'members'=>$peers,
                'server_relay'=>self::serverRelayAllows(self::serverRelayPolicy(), $net, $node)];
    }

    public static function authenticate($db, string $bearer): array
    {
        if (!preg_match('/^[a-f0-9]{64}$/D',$bearer)) {throw new Fault('DENIED','设备会话无效',401);}
        $hash=hash('sha256',$bearer); $now=time();
        // Rotation can shorten either lease. The previous token can use only
        // the portion of its own lifetime still covered by the current grant.
        $row=$db->fetchOne('SELECT network_id,node_id,
            CASE WHEN token_hash=? OR expires_at<previous_expiry THEN expires_at ELSE previous_expiry END AS expires_at
            FROM box_relay_devices WHERE (token_hash=? AND expires_at>?)
            OR (previous_hash=? AND previous_expiry>? AND expires_at>?) LIMIT 1',[$hash,$hash,$now,$hash,$now,$now]);
        if (!$row) {throw new Fault('DENIED','设备会话已失效',401);}
        return $row;
    }

    /** Return the exact current target member; nothing from the client selects the source network. */
    public static function authorizeStreamTarget($db, array $device, string $target): array
    {
        if (strlen($target)>21 || !preg_match('/^([0-9.]+):([1-9][0-9]{0,4})$/D', $target, $parts) ||
            !filter_var($parts[1], FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) || (int)$parts[2]>65535) {
            throw new Fault('INVALID_INPUT','',400);
        }
        $ip = $parts[1];
        $first = (int)explode('.', $ip, 2)[0];
        if (inet_ntop(inet_pton($ip)) !== $ip || $first===0 || $first===127 || $first>=224 || str_starts_with($ip,'169.254.')) {
            throw new Fault('DENIED','',403);
        }
        [$net,$source,$creds,$networkExpiry] = self::context($db,$device);
        $api = new ZeroTierApi($creds['api_url'], $creds['api_key']);
        $network = $api->getRelayNetworkFresh($net);
        if (!is_array($network) || !self::eligiblePolicy($network, $net) ||
            !is_bool($network['ssoEnabled'] ?? false)) {
            throw new Fault('POLICY','',403);
        }
        $bulk = $api->getRelayMembersFresh($net);
        $members = $bulk['data'] ?? null;
        if (!is_array($members) || !array_is_list($members) || count($members)>256 ||
            ($bulk['meta']['totalCount'] ?? null) !== count($members)) {
            throw new Fault('UNAVAILABLE','',503);
        }

        $seen = [];
        $authorized = 0;
        $from = $to = null;
        foreach ($members as $member) {
            $id = $member['id'] ?? null;
            $ips = $member['ipAssignments'] ?? null;
            if (!is_string($id) || !preg_match('/^[0-9a-f]{10}$/D',$id) || isset($seen[$id]) ||
                ($member['nwid'] ?? null) !== $net || !is_bool($member['authorized'] ?? null) ||
                !is_array($ips) || !array_is_list($ips)) {
                throw new Fault('UNAVAILABLE','',503);
            }
            foreach ($ips as $assignment) {
                if (!is_string($assignment) || !filter_var($assignment,FILTER_VALIDATE_IP)) {
                    throw new Fault('UNAVAILABLE','',503);
                }
            }
            $seen[$id] = true;
            if (!$member['authorized']) { continue; }
            ++$authorized;
            if ($id === $source) { $from = $member; }
            if (in_array($ip,$ips,true)) {
                if ($to !== null) { throw new Fault('DENIED','',403); }
                $to = $member;
            }
        }
        if (($bulk['meta']['authorizedCount'] ?? null) !== $authorized) { throw new Fault('UNAVAILABLE','',503); }
        if ($from === null || $to === null || $to['id'] === $source) { throw new Fault('DENIED','',403); }
        $expires = (int)$device['expires_at'];
        if ($networkExpiry > 0) { $expires = min($expires,$networkExpiry); }
        foreach ([$from,$to] as $member) {
            $ssoExpiry = $member['authenticationExpiryTime'] ?? 0;
            $exempt = $member['ssoExempt'] ?? false;
            if (!is_int($ssoExpiry) || !is_bool($exempt)) { throw new Fault('UNAVAILABLE','',503); }
            if (!$exempt && ($ssoExpiry !== 0 || ($network['ssoEnabled'] ?? false))) {
                $expires = min($expires,intdiv($ssoExpiry,1000));
            }
        }
        $accounts = $db->fetchAll('SELECT authorization_status, UNIX_TIMESTAMP(expiry_at) AS expiry
            FROM network_members WHERE network_id=? AND member_id IN (?,?)',[$net,$source,$to['id']]);
        foreach ($accounts as $account) {
            if ((int)$account['authorization_status'] !== 1) { throw new Fault('DENIED','',403); }
            if ($account['expiry'] !== null) { $expires = min($expires,(int)$account['expiry']); }
        }
        if ($expires <= time()) { throw new Fault('DENIED','',403); }
        return ['target'=>$target,'target_node_id'=>$to['id'],'expires_at'=>$expires];
    }
}
