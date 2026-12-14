<?php
namespace App\Helpers;

require_once __DIR__ . '/Schema.php';

/**
 * 账号可绑定多枚 ZeroTier 节点。users.zerotier_id 仍作主地址，兼容旧页面。
 * 协助端 ip-names 也走这里取账号姓名；查新表失败时回落到主地址，不挡修复工具。
 */
class UserZerotier {
    /**
     * @param string $address
     * @return string
     */
    public static function normalize($address) {
        return strtolower(trim((string) $address));
    }

    /**
     * @param string $address
     * @return bool
     */
    public static function valid($address) {
        return (bool) preg_match('/^[0-9a-f]{10}$/', self::normalize($address));
    }

    /**
     * @param mixed $db
     * @param int $userId
     * @return array
     */
    public static function listAddresses($db, $userId) {
        Schema::ensure($db);
        $out = array();
        $seen = array();
        $rows = array();
        try {
            $got = $db->fetchAll(
                'SELECT address FROM user_zerotier_nodes WHERE user_id = ? ORDER BY id ASC',
                array((int) $userId)
            );
            if (is_array($got)) {
                $rows = $got;
            }
        } catch (\Exception $e) {
            $rows = array();
        }
        foreach ($rows as $r) {
            $a = self::normalize(isset($r['address']) ? $r['address'] : '');
            if (!self::valid($a) || isset($seen[$a])) {
                continue;
            }
            $seen[$a] = true;
            $out[] = $a;
        }
        try {
            $primary = $db->fetchOne('SELECT zerotier_id FROM users WHERE id = ?', array((int) $userId));
        } catch (\Exception $e) {
            $primary = null;
        }
        $p = self::normalize(isset($primary['zerotier_id']) ? $primary['zerotier_id'] : '');
        if (self::valid($p) && !isset($seen[$p])) {
            array_unshift($out, $p);
        }
        return $out;
    }

    /**
     * @param mixed $db
     * @param string $address
     * @return int|null
     */
    public static function ownerId($db, $address) {
        Schema::ensure($db);
        $address = self::normalize($address);
        if (!self::valid($address)) {
            return null;
        }
        try {
            $row = $db->fetchOne('SELECT user_id FROM user_zerotier_nodes WHERE address = ?', array($address));
            if ($row) {
                return (int) $row['user_id'];
            }
        } catch (\Exception $e) {
            // 新表未就绪时走主列
        }
        try {
            $legacy = $db->fetchOne('SELECT id FROM users WHERE zerotier_id = ?', array($address));
            if ($legacy) {
                return (int) $legacy['id'];
            }
        } catch (\Exception $e) {
            return null;
        }
        return null;
    }

    /**
     * @param mixed $db
     * @param string $address
     * @return string
     */
    public static function usernameByAddress($db, $address) {
        try {
            $uid = self::ownerId($db, $address);
        } catch (\Exception $e) {
            return '';
        }
        if ($uid === null) {
            return '';
        }
        try {
            $u = $db->fetchOne('SELECT username FROM users WHERE id = ?', array($uid));
        } catch (\Exception $e) {
            return '';
        }
        return trim((string) (isset($u['username']) ? $u['username'] : ''));
    }

    /**
     * @param mixed $db
     * @param int $userId
     * @param string $address
     * @param string $deviceName
     * @return void
     */
    public static function bind($db, $userId, $address, $deviceName) {
        Schema::ensure($db);
        $address = self::normalize($address);
        if (!self::valid($address)) {
            throw new \Exception('ZeroTier 地址必须是 10 位十六进制');
        }
        $userId = (int) $userId;
        $deviceName = mb_substr(trim((string) $deviceName), 0, 120);
        $exist = $db->fetchOne('SELECT id, user_id FROM user_zerotier_nodes WHERE address = ?', array($address));
        if ($exist) {
            if ((int) $exist['user_id'] !== $userId) {
                throw new \RuntimeException('ZT_ADDRESS_TAKEN');
            }
            if ($deviceName !== '') {
                $db->execute('UPDATE user_zerotier_nodes SET device_name = ? WHERE id = ?', array($deviceName, (int) $exist['id']));
            }
        } else {
            $db->execute(
                'INSERT INTO user_zerotier_nodes (user_id, address, device_name) VALUES (?, ?, ?)',
                array($userId, $address, $deviceName)
            );
        }
        $u = $db->fetchOne('SELECT zerotier_id FROM users WHERE id = ?', array($userId));
        $primary = self::normalize(isset($u['zerotier_id']) ? $u['zerotier_id'] : '');
        if ($primary === '') {
            $db->execute('UPDATE users SET zerotier_id = ? WHERE id = ?', array($address, $userId));
        }
    }

    /**
     * 客户端登录后上报本机地址时自动绑定。地址已被别的账号绑了就不动，不抢别人的设备；
     * 已绑在本账号下只在还没名字时补上名字，不覆盖用户自己改的。
     *
     * @param mixed $db
     * @param int $userId
     * @param string $address
     * @param string $deviceName
     * @return bool 是否新绑定
     */
    public static function autoBind($db, $userId, $address, $deviceName) {
        $address = self::normalize($address);
        if (!self::valid($address) || (int) $userId <= 0) {
            return false;
        }
        // 管理员常拿自己的号帮客户装机，自动绑过去客户就绑不了了
        $u = $db->fetchOne('SELECT role FROM users WHERE id = ?', array((int) $userId));
        if (!$u || ($u['role'] ?? '') === 'admin') {
            return false;
        }
        $deviceName = mb_substr(trim((string) $deviceName), 0, 120);
        $exist = $db->fetchOne('SELECT id, user_id, device_name FROM user_zerotier_nodes WHERE address = ?', array($address));
        if ($exist) {
            if ((int) $exist['user_id'] === (int) $userId && $deviceName !== '' && trim((string) $exist['device_name']) === '') {
                $db->execute('UPDATE user_zerotier_nodes SET device_name = ? WHERE id = ?', array($deviceName, (int) $exist['id']));
            }
            return false;
        }
        $owner = self::ownerId($db, $address);
        if ($owner !== null && $owner !== (int) $userId) {
            return false;
        }
        try {
            self::bind($db, $userId, $address, $deviceName);
        } catch (\RuntimeException $e) {
            // 并发时被别的账号先绑了
            return false;
        }
        $db->execute("UPDATE user_zerotier_nodes SET source = 'auto' WHERE address = ? AND user_id = ?", array($address, (int) $userId));
        return true;
    }

    /**
     * @param mixed $db
     * @param int $userId
     * @param string $address
     * @return bool 是否删到了本账号的记录
     */
    public static function unbind($db, $userId, $address) {
        Schema::ensure($db);
        $address = self::normalize($address);
        $userId = (int) $userId;
        if (!self::valid($address)) {
            return false;
        }
        $row = $db->fetchOne(
            'SELECT id FROM user_zerotier_nodes WHERE user_id = ? AND address = ?',
            array($userId, $address)
        );
        if ($row) {
            $db->execute('DELETE FROM user_zerotier_nodes WHERE id = ?', array((int) $row['id']));
        }
        $u = $db->fetchOne('SELECT zerotier_id FROM users WHERE id = ?', array($userId));
        $primary = self::normalize(isset($u['zerotier_id']) ? $u['zerotier_id'] : '');
        if ($primary === $address) {
            $rest = $db->fetchOne(
                'SELECT address FROM user_zerotier_nodes WHERE user_id = ? ORDER BY id ASC',
                array($userId)
            );
            $next = self::normalize(isset($rest['address']) ? $rest['address'] : '');
            $db->execute(
                'UPDATE users SET zerotier_id = ? WHERE id = ?',
                array(self::valid($next) ? $next : null, $userId)
            );
        }
        return (bool) $row || $primary === $address;
    }
}
