<?php

declare(strict_types=1);

namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';
require_once __DIR__ . '/StoragedLicense.php';
require_once __DIR__ . '/StoragedNetworkStatus.php';

/**
 * 储存端用户端授权：专机快照观测列与网站指令队列。
 * 模块：储存端用户授权。快照不得覆盖未执行指令。
 * @author 马海清
 */
class StoragedAcl
{
    public const OFFLINE_SECONDS = 120;
    public const MAX_DEVICES = 500;
    public const MAX_SHARES = 200;
    public const MAX_PENDING = 80;
    public const MAX_PROJECTS = 3000;
    public const RATE_LIMIT = 960;
    /** 专机每 15 秒同步一次；同步时间只在超过这么久才落库，仍远小于 OFFLINE_SECONDS。 */
    public const SYNC_TOUCH_SECONDS = 60;
    /** 设备 last_seen_at 仅前进这么多秒时不单独落库（其他字段变了照写）。网页按它判断用户端在不在线，不能太大。 */
    public const LAST_SEEN_SLACK = 60;
    /** 用户端开着时每分钟会访问储存端；最后活跃在这么多秒内算在线。 */
    public const DEVICE_ONLINE_SECONDS = 180;

    /**
     * 解绑时清空该许可下的快照与未执行指令。
     *
     * @param mixed $db
     * @param int   $licenseId
     * @return void
     */
    public static function clearForLicense($db, int $licenseId)
    {
        if ($licenseId <= 0) {
            return;
        }
        Schema::ensure($db);
        $db->execute(
            "UPDATE storaged_acl_commands SET status = 'cancelled' WHERE license_id = ? AND status = 'pending'",
            [$licenseId]
        );
        $db->execute('DELETE FROM storaged_acl_devices WHERE license_id = ?', [$licenseId]);
        $db->execute('DELETE FROM storaged_acl_shares WHERE license_id = ?', [$licenseId]);
        $db->execute('UPDATE storaged_licenses SET acl_synced_at = NULL WHERE id = ?', [$licenseId]);
    }

    /**
     * 处理储存端 acl-sync：回执、覆盖观测列、返回 pending 指令。
     *
     * @param mixed                $db
     * @param array<string,mixed>  $license
     * @param array<int,mixed>     $shares
     * @param array<int,mixed>     $devices
     * @param array<int,mixed>     $appliedIds
     * @param array<int,mixed>     $rejected
     * @return array{acl_synced_at:string,commands:array<int,array<string,mixed>>}
     */
    public static function syncFromStorage($db, array $license, array $shares, array $devices, array $appliedIds, array $rejected = [], array $extra = [])
    {
        Schema::ensure($db);
        $licenseId = (int) ($license['id'] ?? 0);
        // 先写快照再回执：网页看到「已执行」时列表已经是新的
        self::applySnapshot($db, $licenseId, $shares, $devices);
        $projectsHash = self::saveExtraSnapshot($db, $license, $extra);
        StoragedNetworkStatus::receive($db, $license, $extra);
        self::ackCommands($db, $licenseId, $appliedIds);
        self::rejectCommands($db, $licenseId, $rejected);
        // 储存端版本、远程更新结果；点过「远程更新」的这次下发后清掉
        $updateNow = !empty($license['update_requested_at']);
        if (isset($extra['storage_version'])) {
            $ver = mb_substr(trim((string) $extra['storage_version']), 0, 32);
            $note = mb_substr(trim((string) ($extra['update_note'] ?? '')), 0, 200);
            if ($updateNow || $ver !== (string) ($license['storage_version'] ?? '') || $note !== (string) ($license['update_note'] ?? '')) {
                $db->execute('UPDATE storaged_licenses SET storage_version = ?, update_note = ?, update_requested_at = NULL WHERE id = ?', [$ver, $note, $licenseId]);
            }
        } elseif ($updateNow) {
            // 老版本储存端不上报版本，也不认识远程更新
            $db->execute("UPDATE storaged_licenses SET update_requested_at = NULL, update_note = '储存端版本过旧，不支持远程更新，请在专机上手动更新一次' WHERE id = ?", [$licenseId]);
        }
        $now = date('Y-m-d H:i:s');
        $lastTs = strtotime((string) ($license['acl_synced_at'] ?? '')) ?: 0;
        if (time() - $lastTs >= self::SYNC_TOUCH_SECONDS) {
            $db->execute('UPDATE storaged_licenses SET acl_synced_at = ? WHERE id = ?', [$now, $licenseId]);
        }
        return [
            'acl_synced_at' => $now,
            'commands' => self::pendingCommands($db, $licenseId),
            'update_now' => $updateNow,
            'projects_hash' => $projectsHash,
        ];
    }

    /** 网站上点批准、改权限、改共享和项目时，从这个版本起储存端秒级执行、也能在网站管共享与项目。 */
    public const WEB_SHARES_VERSION = '1.0.72';
    public const WEB_SHARES_BETA = '1.0.18';
    /** 储存端长连接每次在网站挂多久。 */
    public const WAIT_SECONDS = 25;
    /** 储存端新建项目共享时默认的分类、业务类型（和储存端界面一致）。 */
    public const DEFAULT_CATEGORIES = ['项目资料', '报告存档', '初审', '终审', '中标通知书存档', '合同存档'];
    public const DEFAULT_TYPES = ['结算审核', '结算复审', '预算审核', '预算编制', '概算审核', '招标控制价', '概算编制', '清单编制'];
    /** 共享与项目、副管理员这些不针对设备的指令。 */
    public const ADMIN_ACTIONS = ['share_create', 'share_update', 'share_types', 'share_trename', 'share_nocreate', 'share_rename', 'share_reorder', 'share_delete', 'proj_rename', 'set_deputy'];

    /**
     * 储存端版本是否支持网站管共享与项目。测试版 CS1.0.18 起、正式版 1.0.72 起。
     *
     * @param string $ver
     * @return bool
     */
    public static function supportsWebShares($ver)
    {
        $ver = trim((string) $ver);
        if (preg_match('/^CS(\d+\.\d+\.\d+)/i', $ver, $m)) {
            return version_compare($m[1], self::WEB_SHARES_BETA, '>=');
        }
        return $ver !== '' && version_compare(ltrim($ver, 'vV'), self::WEB_SHARES_VERSION, '>=');
    }

    /**
     * 有新指令：叫醒挂着的储存端长连接。
     *
     * @param mixed $db
     * @param int   $licenseId
     * @return void
     */
    public static function wake($db, int $licenseId)
    {
        Schema::ensure($db);
        $db->execute('UPDATE storaged_licenses SET acl_wake = acl_wake + 1 WHERE id = ?', [$licenseId]);
    }

    /**
     * 储存端长连接：网站有新指令（acl_wake 变了）就马上返回，否则挂满 WAIT_SECONDS。
     * cursor 小于 0 时立即返回当前值。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @param int                 $cursor
     * @return array{wake:bool,cursor:int}
     */
    public static function waitForWake($db, array $license, int $cursor)
    {
        Schema::ensure($db);
        $id = (int) $license['id'];
        $waitTs = strtotime((string) ($license['acl_wait_at'] ?? '')) ?: 0;
        if (time() - $waitTs >= 20) {
            $db->execute('UPDATE storaged_licenses SET acl_wait_at = NOW() WHERE id = ?', [$id]);
        }
        $deadline = microtime(true) + self::WAIT_SECONDS;
        while (true) {
            $row = $db->fetchOne('SELECT acl_wake, install_id FROM storaged_licenses WHERE id = ?', [$id]);
            if (!$row || trim((string) $row['install_id']) !== trim((string) ($license['install_id'] ?? ''))) {
                throw new DesktopApiException('NOT_BOUND', '许可已解绑', 403);
            }
            $now = (int) $row['acl_wake'];
            if ($cursor < 0 || $now !== $cursor) {
                return ['wake' => $cursor >= 0, 'cursor' => $now];
            }
            if (microtime(true) >= $deadline || connection_aborted()) {
                return ['wake' => false, 'cursor' => $now];
            }
            usleep(400000);
        }
    }

    /**
     * 存储端随同步报来的机主、副管理员和项目清单。返回网站存着的项目清单摘要。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @param array<string,mixed> $extra
     * @return string
     */
    private static function saveExtraSnapshot($db, array $license, array $extra)
    {
        $licenseId = (int) ($license['id'] ?? 0);
        $hash = (string) ($license['acl_projects_hash'] ?? '');
        if (!array_key_exists('owner_account_id', $extra)) {
            return $hash;
        }
        $owner = max(0, (int) $extra['owner_account_id']);
        $deps = [];
        foreach (is_array($extra['deputy_account_ids'] ?? null) ? $extra['deputy_account_ids'] : [] as $d) {
            if ((int) $d > 0 && count($deps) < 50) {
                $deps[(int) $d] = (int) $d;
            }
        }
        sort($deps);
        $depStr = implode(',', $deps);
        $sets = [];
        $params = [];
        if ($owner !== (int) ($license['acl_owner_account'] ?? 0)) {
            $sets[] = 'acl_owner_account = ?';
            $params[] = $owner;
        }
        if ($depStr !== (string) ($license['acl_deputy_ids'] ?? '')) {
            $sets[] = 'acl_deputy_ids = ?';
            $params[] = $depStr;
        }
        if (isset($extra['projects']) && is_array($extra['projects'])) {
            $clean = [];
            foreach ($extra['projects'] as $p) {
                if (!is_array($p) || count($clean) >= self::MAX_PROJECTS) {
                    continue;
                }
                $pid = self::normalizeId((string) ($p['id'] ?? ''));
                $sid = self::normalizeId((string) ($p['share_id'] ?? ''));
                if ($pid === '' || $sid === '') {
                    continue;
                }
                $clean[] = [
                    'id' => $pid,
                    'share_id' => $sid,
                    'name' => mb_substr(trim((string) ($p['name'] ?? '')), 0, 120),
                    'type' => mb_substr(trim((string) ($p['type'] ?? '')), 0, 60),
                    'created_by' => mb_substr(trim((string) ($p['created_by'] ?? '')), 0, 60),
                    'created_at' => mb_substr(trim((string) ($p['created_at'] ?? '')), 0, 32),
                    'task_done' => max(0, (int) ($p['task_done'] ?? 0)),
                    'task_total' => max(0, (int) ($p['task_total'] ?? 0)),
                    'task_now' => mb_substr(trim((string) ($p['task_now'] ?? '')), 0, 60),
                ];
            }
            $newHash = mb_substr(trim((string) ($extra['projects_hash'] ?? '')), 0, 40);
            $sets[] = 'acl_projects_json = ?';
            $params[] = json_encode($clean, JSON_UNESCAPED_UNICODE);
            $sets[] = 'acl_projects_hash = ?';
            $params[] = $newHash;
            $hash = $newHash;
        }
        if ($sets) {
            $params[] = $licenseId;
            $db->execute('UPDATE storaged_licenses SET ' . implode(', ', $sets) . ' WHERE id = ?', $params);
        }
        return $hash;
    }

    /**
     * 网站上改共享与项目、设副管理员：校验后入队并叫醒储存端。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @param string              $action
     * @param array<string,mixed> $in
     * @param int                 $createdBy
     * @return int
     */
    public static function enqueueAdmin($db, array $license, string $action, array $in, int $createdBy)
    {
        Schema::ensure($db);
        $licenseId = (int) ($license['id'] ?? 0);
        if (!in_array($action, self::ADMIN_ACTIONS, true)) {
            throw new \RuntimeException('未知操作');
        }
        if (!self::supportsWebShares((string) ($license['storage_version'] ?? ''))) {
            throw new \RuntimeException('储存端版本过旧，请先升级到 ' . self::WEB_SHARES_VERSION . ' 或更高（可以点「远程更新」）');
        }
        self::assertQueueRoom($db, $licenseId);
        $shares = [];
        foreach (self::listShares($db, $licenseId) as $sh) {
            $shares[(string) $sh['share_id']] = $sh;
        }
        $needShare = function () use ($in, $shares) {
            $id = (string) ($in['id'] ?? '');
            if (!isset($shares[$id])) {
                throw new \RuntimeException('共享不存在，请刷新页面');
            }
            return $id;
        };
        $name = function ($key, $label, $max = 60) use ($in) {
            $v = trim((string) ($in[$key] ?? ''));
            if ($v === '') {
                throw new \RuntimeException($label . '不能为空');
            }
            if (mb_strlen($v) > $max || preg_match('#[\\\\/:*?"<>|\x00-\x1f]#u', $v)) {
                throw new \RuntimeException($label . '不能超过 ' . $max . ' 个字，也不能含 \\ / : * ? " < > |');
            }
            return $v;
        };
        $list = function ($key) use ($in) {
            $raw = $in[$key] ?? [];
            if (is_string($raw)) {
                $raw = preg_split('/[,，\n]+/u', $raw);
            }
            $out = [];
            foreach (is_array($raw) ? $raw : [] as $v) {
                $v = trim((string) $v);
                if ($v !== '' && mb_strlen($v) <= 40 && !in_array($v, $out, true) && count($out) < 40) {
                    $out[] = $v;
                }
            }
            return $out;
        };
        $keep = function () use ($in) {
            $k = (int) ($in['keepVer'] ?? 8);
            return max(2, min(8, $k));
        };
        $projectIds = function ($raw) use ($license) {
            $known = [];
            foreach (self::projectsOf($license) as $p) {
                $known[$p['id']] = true;
            }
            $out = [];
            foreach ((array) $raw as $v) {
                $v = (string) $v;
                if (!isset($known[$v])) {
                    throw new \RuntimeException('项目不存在，请刷新页面');
                }
                $out[$v] = $v;
            }
            if (!$out) {
                throw new \RuntimeException('请选择项目');
            }
            return array_values($out);
        };

        switch ($action) {
            case 'share_create':
                $payload = ['name' => $name('name', '共享名称'), 'keepVer' => $keep(), 'categories' => $list('categories'), 'types' => $list('types')];
                break;
            case 'share_update':
                $payload = ['id' => $needShare(), 'keepVer' => $keep(), 'categories' => $list('categories')];
                break;
            case 'share_types':
                $payload = ['id' => $needShare(), 'types' => $list('types')];
                break;
            case 'share_trename':
                $payload = ['id' => $needShare(), 'oldName' => $name('oldName', '原业务类型', 40), 'newName' => $name('newName', '新业务类型', 40)];
                break;
            case 'share_nocreate':
                $payload = ['id' => $needShare(), 'noCreate' => !empty($in['noCreate'])];
                break;
            case 'share_rename':
                $payload = ['id' => $needShare(), 'name' => $name('name', '共享名称')];
                break;
            case 'share_delete':
                $payload = ['id' => $needShare()];
                break;
            case 'share_reorder':
                $ids = [];
                foreach ((array) ($in['ids'] ?? []) as $v) {
                    if (!isset($shares[(string) $v])) {
                        throw new \RuntimeException('共享不存在，请刷新页面');
                    }
                    $ids[(string) $v] = (string) $v;
                }
                if (count($ids) !== count($shares)) {
                    throw new \RuntimeException('共享列表已变化，请刷新页面');
                }
                $payload = ['ids' => array_values($ids)];
                break;
            case 'proj_rename':
                $payload = ['id' => $projectIds([(string) ($in['id'] ?? '')])[0], 'name' => $name('name', '项目名称', 80)];
                break;
            default: // set_deputy
                $acc = (int) ($in['account_id'] ?? 0);
                $seen = $db->fetchOne('SELECT id FROM storaged_acl_devices WHERE license_id = ? AND account_id = ? LIMIT 1', [$licenseId, $acc]);
                if ($acc <= 0 || !$seen) {
                    throw new \RuntimeException('这个账号没有在这台储存端登录过');
                }
                if ($acc === (int) ($license['acl_owner_account'] ?? 0)) {
                    throw new \RuntimeException('机主本来就是管理员');
                }
                $payload = ['account_id' => $acc, 'on' => !empty($in['on'])];
        }
        $db->execute(
            'INSERT INTO storaged_acl_commands (license_id, device_id, action, payload_json, status, created_by)
             VALUES (?, ?, ?, ?, ?, ?)',
            [$licenseId, '', $action, json_encode($payload, JSON_UNESCAPED_UNICODE), 'pending', $createdBy]
        );
        $id = (int) $db->lastInsertId();
        self::wake($db, $licenseId);
        return $id;
    }

    /**
     * 网页上的一个操作（后台、机主、副管理员共用）。返回指令 id。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @param string              $op
     * @param array<string,mixed> $in
     * @param int                 $uid
     * @param string              $role admin|owner|deputy
     * @return int
     */
    public static function webCommand($db, array $license, string $op, array $in, int $uid, string $role)
    {
        if (trim((string) ($license['install_id'] ?? '')) === '') {
            throw new \RuntimeException('许可未绑定储存端');
        }
        if ($op === 'set_deputy' && $role === 'deputy') {
            throw new \RuntimeException('只有机主能设副管理员');
        }
        if ($op === 'cloud_retain') {
            // 云端快照是网站上的状态，改完叫醒储存端马上上传或删副本；不用等储存端回执
            require_once __DIR__ . '/../services/ProjectCloudService.php';
            $svc = new \App\Services\ProjectCloudService($db);
            if (!$svc->licenseAllowed($license)) {
                throw new \RuntimeException('这台储存端还没开通云端服务（需 Ultra 会员）');
            }
            $svc->setRetain((int) $license['id'], (string) ($in['project_id'] ?? ''), !empty($in['on']));
            self::wake($db, (int) $license['id']);
            return 0;
        }
        if (in_array($op, ['approve', 'set_perms', 'revoke'], true)) {
            return self::enqueue($db, $license, (string) ($in['device_id'] ?? ''), $op, self::permsFromPost($in['perms'] ?? []), $uid, (string) ($in['note'] ?? ''));
        }
        return self::enqueueAdmin($db, $license, $op, $in, $uid);
    }

    /**
     * 待执行指令不能太多。
     *
     * @param mixed $db
     * @param int   $licenseId
     * @return void
     */
    private static function assertQueueRoom($db, int $licenseId)
    {
        $pendingCount = (int) ($db->fetchOne(
            "SELECT COUNT(*) AS c FROM storaged_acl_commands WHERE license_id = ? AND status = 'pending'",
            [$licenseId]
        )['c'] ?? 0);
        if ($pendingCount >= self::MAX_PENDING) {
            throw new \RuntimeException('待同步指令过多，请等专机执行后再试');
        }
    }

    /**
     * 网页轮询指令结果。
     *
     * @param mixed            $db
     * @param int              $licenseId
     * @param array<int,mixed> $ids
     * @return array<int,array{id:int,status:string,reason:string}>
     */
    public static function commandStatus($db, int $licenseId, array $ids)
    {
        $clean = [];
        foreach ($ids as $id) {
            if ((int) $id > 0 && count($clean) < 20) {
                $clean[(int) $id] = (int) $id;
            }
        }
        if (!$clean) {
            return [];
        }
        $params = array_values($clean);
        $params[] = $licenseId;
        $rows = $db->fetchAll(
            'SELECT id, status, reject_reason FROM storaged_acl_commands WHERE id IN (' . implode(',', array_fill(0, count($clean), '?')) . ') AND license_id = ?',
            $params
        ) ?: [];
        $out = [];
        foreach ($rows as $r) {
            $out[] = ['id' => (int) $r['id'], 'status' => (string) $r['status'], 'reason' => (string) $r['reject_reason']];
        }
        return $out;
    }

    /**
     * 储存端上报的项目清单。
     *
     * @param array<string,mixed> $license
     * @return array<int,array<string,mixed>>
     */
    public static function projectsOf(array $license)
    {
        $raw = (string) ($license['acl_projects_json'] ?? '');
        $list = $raw !== '' ? json_decode($raw, true) : [];
        return is_array($list) ? $list : [];
    }

    /**
     * 项目的云端快照开关：没开通云端时 enabled=false；known 是网站已收到的项目（才能开关）。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @return array{enabled:bool,retain:array<string,bool>,known:array<string,bool>}
     */
    public static function cloudRetainMap($db, array $license)
    {
        require_once __DIR__ . '/../services/ProjectCloudService.php';
        $out = ['enabled' => false, 'retain' => [], 'known' => []];
        if (!$license || !(new \App\Services\ProjectCloudService($db))->licenseAllowed($license)) {
            return $out;
        }
        $out['enabled'] = true;
        foreach ($db->fetchAll('SELECT project_id, retain FROM pm_cloud_projects WHERE license_id = ?', [(int) $license['id']]) ?: [] as $r) {
            $out['known'][(string) $r['project_id']] = true;
            if ((int) $r['retain'] === 1) {
                $out['retain'][(string) $r['project_id']] = true;
            }
        }
        return $out;
    }

    /**
     * 储存端上记的副管理员账号。
     *
     * @param array<string,mixed> $license
     * @return array<int,int>
     */
    public static function deputiesOf(array $license)
    {
        $out = [];
        foreach (explode(',', (string) ($license['acl_deputy_ids'] ?? '')) as $v) {
            if ((int) $v > 0) {
                $out[] = (int) $v;
            }
        }
        return $out;
    }

    /**
     * 用户中心：自己买的储存端；没有的话找自己当副管理员的那台。
     *
     * @param mixed $db
     * @param int   $userId
     * @return array{0:array<string,mixed>|null,1:bool} [许可, 是否以副管理员身份]
     */
    public static function licenseForUser($db, int $userId)
    {
        Schema::ensure($db);
        $own = StoragedLicense::findByUser($db, $userId);
        if ($own) {
            return [$own, false];
        }
        $rows = $db->fetchAll(
            "SELECT * FROM storaged_licenses WHERE install_id IS NOT NULL AND install_id <> '' AND FIND_IN_SET(?, acl_deputy_ids) ORDER BY id DESC",
            [(string) $userId]
        ) ?: [];
        return $rows ? [$rows[0], true] : [null, false];
    }

    /**
     * @param mixed             $db
     * @param int               $licenseId
     * @param array<int,mixed>  $ids
     * @return void
     */
    public static function ackCommands($db, int $licenseId, array $ids)
    {
        $clean = [];
        foreach ($ids as $id) {
            $n = (int) $id;
            if ($n > 0) {
                $clean[$n] = $n;
            }
        }
        if ($clean === []) {
            return;
        }
        $placeholders = implode(',', array_fill(0, count($clean), '?'));
        $params = array_values($clean);
        $params[] = $licenseId;
        $db->execute(
            "UPDATE storaged_acl_commands
             SET status = 'applied', applied_at = NOW()
             WHERE id IN ($placeholders) AND license_id = ? AND status = 'pending'",
            $params
        );
    }

    /**
     * @param mixed            $db
     * @param int              $licenseId
     * @param array<int,mixed> $items
     * @return void
     */
    public static function rejectCommands($db, int $licenseId, array $items)
    {
        foreach ($items as $item) {
            if (!is_array($item)) {
                continue;
            }
            $id = (int) ($item['id'] ?? 0);
            if ($id <= 0) {
                continue;
            }
            $reason = mb_substr(trim((string) ($item['reason'] ?? '')), 0, 200);
            $db->execute(
                "UPDATE storaged_acl_commands
                 SET status = 'rejected', reject_reason = ?, applied_at = NOW()
                 WHERE id = ? AND license_id = ? AND status = 'pending'",
                [$reason, $id, $licenseId]
            );
        }
    }

    /**
     * @param mixed             $db
     * @param int               $licenseId
     * @param array<int,mixed>  $shares
     * @param array<int,mixed>  $devices
     * @return void
     */
    public static function applySnapshot($db, int $licenseId, array $shares, array $devices)
    {
        if (count($shares) > self::MAX_SHARES) {
            throw new DesktopApiException('INVALID_INPUT', '共享数量超出上限', 400);
        }
        if (count($devices) > self::MAX_DEVICES) {
            throw new DesktopApiException('INVALID_INPUT', '设备数量超出上限', 400);
        }

        // 先读现有快照，只写变化的行、只删消失的行，避免每次心跳都整表重写。
        $oldShares = [];
        foreach ($db->fetchAll('SELECT * FROM storaged_acl_shares WHERE license_id = ?', [$licenseId]) ?: [] as $r) {
            $oldShares[strtolower((string) $r['share_id'])] = $r;
        }
        $oldDevices = [];
        foreach ($db->fetchAll('SELECT * FROM storaged_acl_devices WHERE license_id = ?', [$licenseId]) ?: [] as $r) {
            $oldDevices[strtolower((string) $r['device_id'])] = $r;
        }

        $shareIds = [];
        foreach ($shares as $row) {
            if (!is_array($row)) {
                continue;
            }
            $sid = self::normalizeId((string) ($row['id'] ?? ''));
            if ($sid === '') {
                continue;
            }
            $kind = trim((string) ($row['kind'] ?? 'project'));
            if ($kind !== 'scan') {
                $kind = 'project';
            }
            $name = mb_substr(trim((string) ($row['name'] ?? '')), 0, 120);
            $sort = (int) ($row['sort'] ?? 0);
            $detail = null;
            if (array_key_exists('keep_ver', $row)) {
                $strs = function ($v) {
                    $out = [];
                    foreach (is_array($v) ? $v : [] as $x) {
                        if (is_scalar($x) && count($out) < 60) {
                            $out[] = mb_substr(trim((string) $x), 0, 40);
                        }
                    }
                    return $out;
                };
                $detail = json_encode([
                    'dir' => mb_substr((string) ($row['dir'] ?? ''), 0, 120),
                    'categories' => $strs($row['categories'] ?? []),
                    'types' => $strs($row['types'] ?? []),
                    'keep_ver' => (int) $row['keep_ver'],
                    'no_create' => !empty($row['no_create']),
                    'external_path' => mb_substr((string) ($row['external_path'] ?? ''), 0, 260),
                    'projects' => max(0, (int) ($row['projects'] ?? 0)),
                ], JSON_UNESCAPED_UNICODE);
            }
            $shareIds[] = $sid;
            $old = $oldShares[strtolower($sid)] ?? null;
            if ($old && (string) $old['name'] === $name && (string) $old['kind'] === $kind && (int) $old['sort'] === $sort
                && ($detail === null || (string) ($old['detail_json'] ?? '') === $detail)) {
                continue;
            }
            $db->execute(
                'INSERT INTO storaged_acl_shares (license_id, share_id, name, kind, sort, detail_json)
                 VALUES (?, ?, ?, ?, ?, ?)
                 ON DUPLICATE KEY UPDATE name = VALUES(name), kind = VALUES(kind), sort = VALUES(sort), detail_json = COALESCE(VALUES(detail_json), detail_json)',
                [$licenseId, $sid, $name, $kind, $sort, $detail]
            );
        }
        self::deleteMissing($db, 'storaged_acl_shares', 'share_id', $licenseId, $shareIds, $oldShares);

        $deviceIds = [];
        foreach ($devices as $row) {
            if (!is_array($row)) {
                continue;
            }
            $did = self::normalizeId((string) ($row['id'] ?? ''));
            if ($did === '') {
                continue;
            }
            $status = trim((string) ($row['status'] ?? 'pending'));
            if (!in_array($status, ['pending', 'approved', 'revoked', 'suspended'], true)) {
                $status = 'pending';
            }
            $accountId = (int) ($row['account_id'] ?? 0);
            if ($accountId < 0) {
                $accountId = 0;
            }
            $accountName = mb_substr(trim((string) ($row['account_name'] ?? '')), 0, 32);
            $perms = self::normalizePerms($row['perms'] ?? []);
            $lastSeen = self::normalizeDateTime((string) ($row['last_seen_at'] ?? ''));
            $created = mb_substr(trim((string) ($row['created_at'] ?? '')), 0, 32);
            $machine = mb_substr(trim((string) ($row['machine'] ?? '')), 0, 120);
            $osUser = mb_substr(trim((string) ($row['user'] ?? '')), 0, 80);
            $ip = mb_substr(trim((string) ($row['ip'] ?? '')), 0, 64);
            $permsJson = json_encode($perms, JSON_UNESCAPED_UNICODE);
            $clientVer = mb_substr(trim((string) ($row['client_version'] ?? '')), 0, 32);
            $deviceIds[] = $did;
            $old = $oldDevices[strtolower($did)] ?? null;
            if ($old
                && (string) $old['machine'] === $machine
                && (string) $old['os_user'] === $osUser
                && (string) $old['ip'] === $ip
                && (int) $old['account_id'] === $accountId
                && (string) $old['account_name'] === $accountName
                && (string) $old['status'] === $status
                && (string) $old['perms_json'] === $permsJson
                && (string) $old['remote_created_at'] === $created
                && (string) ($old['client_version'] ?? '') === $clientVer
                && self::sameLastSeen($old['last_seen_at'] ?? null, $lastSeen)) {
                continue;
            }
            $db->execute(
                'INSERT INTO storaged_acl_devices
                    (license_id, device_id, machine, os_user, ip, account_id, account_name,
                     status, perms_json, last_seen_at, remote_created_at, client_version, synced_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())
                 ON DUPLICATE KEY UPDATE
                    machine = VALUES(machine), os_user = VALUES(os_user), ip = VALUES(ip),
                    account_id = VALUES(account_id), account_name = VALUES(account_name),
                    status = VALUES(status), perms_json = VALUES(perms_json),
                    last_seen_at = VALUES(last_seen_at), remote_created_at = VALUES(remote_created_at),
                    client_version = VALUES(client_version), synced_at = VALUES(synced_at)',
                [
                    $licenseId,
                    $did,
                    $machine,
                    $osUser,
                    $ip,
                    $accountId,
                    $accountName,
                    $status,
                    $permsJson,
                    $lastSeen,
                    $created,
                    $clientVer,
                ]
            );
        }
        self::deleteMissing($db, 'storaged_acl_devices', 'device_id', $licenseId, $deviceIds, $oldDevices);
    }

    /**
     * @param mixed $db
     * @param int   $licenseId
     * @return array<int,array<string,mixed>>
     */
    public static function pendingCommands($db, int $licenseId)
    {
        $rows = $db->fetchAll(
            "SELECT id, device_id, action, payload_json
             FROM storaged_acl_commands
             WHERE license_id = ? AND status = 'pending'
             ORDER BY id ASC
             LIMIT 50",
            [$licenseId]
        ) ?: [];
        $out = [];
        foreach ($rows as $row) {
            $payload = [];
            $raw = (string) ($row['payload_json'] ?? '');
            if ($raw !== '') {
                $decoded = json_decode($raw, true);
                if (is_array($decoded)) {
                    $payload = $decoded;
                }
            }
            $out[] = [
                'id' => (int) $row['id'],
                'device_id' => (string) $row['device_id'],
                'action' => (string) $row['action'],
                'payload' => $payload,
            ];
        }
        return $out;
    }

    /**
     * 网页入队。
     *
     * @param mixed                     $db
     * @param array<string,mixed>       $license
     * @param string                    $deviceId
     * @param string                    $action
     * @param array<string,mixed>       $perms
     * @param int                       $createdBy
     * @param string                    $note
     * @return int
     */
    public static function enqueue($db, array $license, string $deviceId, string $action, array $perms, int $createdBy, string $note = '')
    {
        Schema::ensure($db);
        $licenseId = (int) ($license['id'] ?? 0);
        $deviceId = self::normalizeId($deviceId);
        if ($licenseId <= 0 || $deviceId === '') {
            throw new \RuntimeException('设备无效');
        }
        if (!in_array($action, ['approve', 'set_perms', 'revoke'], true)) {
            throw new \RuntimeException('未知操作');
        }
        $device = $db->fetchOne(
            'SELECT * FROM storaged_acl_devices WHERE license_id = ? AND device_id = ?',
            [$licenseId, $deviceId]
        );
        if (!$device) {
            throw new \RuntimeException('专机尚未上报该设备，请确认储存端已升级且在线');
        }
        self::assertQueueRoom($db, $licenseId);

        $payload = [];
        if ($action === 'approve' || $action === 'set_perms') {
            $shares = self::listShares($db, $licenseId);
            if ($shares === []) {
                throw new \RuntimeException('还没有共享，请先在储存端建共享');
            }
            $allowed = [];
            foreach ($shares as $sh) {
                $allowed[(string) $sh['share_id']] = true;
            }
            $clean = [];
            foreach ($perms as $shareId => $p) {
                $sid = self::normalizeId((string) $shareId);
                if ($sid === '' || empty($allowed[$sid]) || !is_array($p)) {
                    continue;
                }
                $item = [
                    'download' => !empty($p['download']),
                    'upload' => !empty($p['upload']),
                    'delete' => !empty($p['delete']),
                    'move' => !empty($p['move']),
                    'cloud' => !empty($p['cloud']),
                ];
                if ($item['download'] || $item['upload'] || $item['delete'] || $item['move']) {
                    $clean[$sid] = $item;
                }
            }
            $payload['perms'] = $clean;
        }
        if ($action === 'revoke') {
            $payload['note'] = mb_substr(trim($note), 0, 200);
        }

        $db->execute(
            'INSERT INTO storaged_acl_commands (license_id, device_id, action, payload_json, status, created_by)
             VALUES (?, ?, ?, ?, ?, ?)',
            [$licenseId, $deviceId, $action, json_encode($payload, JSON_UNESCAPED_UNICODE), 'pending', $createdBy]
        );
        $id = (int) $db->lastInsertId();
        self::wake($db, $licenseId);
        return $id;
    }

    /**
     * @param mixed $db
     * @param int   $licenseId
     * @return int
     */
    /**
     * 网站上点「远程更新」：储存端在线时下次同步（约 15 秒内）收到并立即更新。
     *
     * @param mixed $db
     * @param array $license
     * @return void
     */
    public static function requestRemoteUpdate($db, array $license)
    {
        Schema::ensure($db);
        $ts = strtotime((string) ($license['acl_synced_at'] ?? '')) ?: 0;
        if ($ts <= 0 || time() - $ts > self::OFFLINE_SECONDS) {
            throw new \RuntimeException('储存端不在线，上线后才能远程更新');
        }
        $db->execute("UPDATE storaged_licenses SET update_requested_at = NOW(), update_note = '已发出远程更新，等储存端接收' WHERE id = ?", [(int) $license['id']]);
        self::wake($db, (int) $license['id']);
    }

    public static function pendingDeviceCount($db, int $licenseId)
    {
        if ($licenseId <= 0) {
            return 0;
        }
        Schema::ensure($db);
        $row = $db->fetchOne(
            "SELECT COUNT(*) AS c FROM storaged_acl_devices WHERE license_id = ? AND status = 'pending'",
            [$licenseId]
        );
        return (int) ($row['c'] ?? 0);
    }

    /**
     * 用户页/后台共用的列表数据。
     *
     * @param mixed               $db
     * @param array<string,mixed> $license
     * @return array<string,mixed>
     */
    public static function pageData($db, $license)
    {
        Schema::ensure($db);
        if (!$license) {
            return [
                'bound' => false,
                'synced' => false,
                'offline' => false,
                'acl_synced_at' => '',
                'shares' => [],
                'devices' => [],
                'pending_count' => 0,
            ];
        }
        $licenseId = (int) ($license['id'] ?? 0);
        $syncedAt = trim((string) ($license['acl_synced_at'] ?? ''));
        $syncedTs = $syncedAt !== '' ? strtotime($syncedAt) : 0;
        $shares = self::listShares($db, $licenseId);
        $devices = $db->fetchAll(
            'SELECT d.*, u.email AS site_email, u.username AS site_username
             FROM storaged_acl_devices d
             LEFT JOIN users u ON u.id = d.account_id AND d.account_id > 0
             WHERE d.license_id = ?
             ORDER BY FIELD(d.status, \'pending\', \'approved\', \'suspended\', \'revoked\'), d.machine',
            [$licenseId]
        ) ?: [];
        $cmds = $db->fetchAll(
            "SELECT * FROM storaged_acl_commands WHERE license_id = ? AND status = 'pending' ORDER BY id DESC",
            [$licenseId]
        ) ?: [];
        $cmdByDevice = [];
        foreach ($cmds as $cmd) {
            $did = (string) ($cmd['device_id'] ?? '');
            if ($did !== '' && !isset($cmdByDevice[$did])) {
                $cmdByDevice[$did] = $cmd;
            }
        }
        $outDevices = [];
        $pendingCount = 0;
        foreach ($devices as $d) {
            $did = (string) $d['device_id'];
            $status = (string) ($d['status'] ?? '');
            if ($status === 'pending') {
                $pendingCount++;
            }
            $pendingCmd = $cmdByDevice[$did] ?? null;
            $row = $d;
            $row['perms'] = [];
            $raw = (string) ($d['perms_json'] ?? '');
            if ($raw !== '') {
                $decoded = json_decode($raw, true);
                if (is_array($decoded)) {
                    $row['perms'] = $decoded;
                }
            }
            $row['pending_command'] = $pendingCmd;
            $row['display_name'] = self::displayName($d);
            $row['ui_status'] = self::uiStatus($status, $pendingCmd, $syncedTs);
            $outDevices[] = $row;
        }
        return [
            'bound' => trim((string) ($license['install_id'] ?? '')) !== '',
            'synced' => $syncedTs > 0,
            'offline' => $syncedTs > 0 && (time() - $syncedTs) > self::OFFLINE_SECONDS,
            'acl_synced_at' => $syncedAt,
            'shares' => $shares,
            'devices' => $outDevices,
            'pending_count' => $pendingCount,
            'storage_version' => (string) ($license['storage_version'] ?? ''),
            'update_note' => (string) ($license['update_note'] ?? ''),
            'update_pending' => !empty($license['update_requested_at']),
            'web_shares' => self::supportsWebShares((string) ($license['storage_version'] ?? '')),
            'realtime' => (time() - (strtotime((string) ($license['acl_wait_at'] ?? '')) ?: 0)) <= 60,
            'projects' => self::projectsOf($license),
            'cloud' => self::cloudRetainMap($db, $license),
            'owner_account' => (int) ($license['acl_owner_account'] ?? 0),
            'deputies' => self::deputiesOf($license),
            'pending_admin' => array_values(array_filter($cmds, function ($c) { return (string) $c['device_id'] === ''; })),
        ];
    }

    /**
     * @param mixed $db
     * @return array<int,array<string,mixed>>
     */
    public static function listBoundLicenses($db)
    {
        Schema::ensure($db);
        return $db->fetchAll(
            "SELECT l.*, u.email, u.username
             FROM storaged_licenses l
             JOIN users u ON u.id = l.user_id
             WHERE l.install_id IS NOT NULL AND l.install_id <> ''
             ORDER BY l.id DESC"
        ) ?: [];
    }

    /**
     * @param mixed $db
     * @param int   $licenseId
     * @return array<int,array<string,mixed>>
     */
    public static function listShares($db, int $licenseId)
    {
        $rows = $db->fetchAll(
            'SELECT * FROM storaged_acl_shares WHERE license_id = ? ORDER BY sort ASC, id ASC',
            [$licenseId]
        ) ?: [];
        foreach ($rows as &$r) {
            $d = json_decode((string) ($r['detail_json'] ?? ''), true);
            $r['detail'] = is_array($d) ? $d : null;
        }
        unset($r);
        return $rows;
    }

    /**
     * @param array<string,mixed> $device
     * @return string
     */
    public static function displayName(array $device)
    {
        $email = trim((string) ($device['site_email'] ?? ''));
        $user = trim((string) ($device['site_username'] ?? ''));
        $name = trim((string) ($device['account_name'] ?? ''));
        if ($user !== '' && $email !== '') {
            return $user . '（' . $email . '）';
        }
        if ($name !== '') {
            return $name;
        }
        $machine = trim((string) ($device['machine'] ?? ''));
        $os = trim((string) ($device['os_user'] ?? ''));
        if ($machine !== '' && $os !== '') {
            return $machine . ' / ' . $os;
        }
        return $machine !== '' ? $machine : '未知设备';
    }

    /**
     * @param string                   $status
     * @param array<string,mixed>|null $pendingCmd
     * @param int                      $syncedTs
     * @return string
     */
    public static function uiStatus($status, $pendingCmd, $syncedTs)
    {
        if ($syncedTs <= 0) {
            return 'upgrade';
        }
        if ((time() - $syncedTs) > self::OFFLINE_SECONDS) {
            return 'offline';
        }
        if ($pendingCmd) {
            return 'queued';
        }
        return $status;
    }

    /**
     * 表单权限数组。
     *
     * @param mixed $raw
     * @return array<string,array<string,bool>>
     */
    public static function permsFromPost($raw)
    {
        if (!is_array($raw)) {
            return [];
        }
        $out = [];
        foreach ($raw as $shareId => $p) {
            if (!is_array($p)) {
                continue;
            }
            $out[(string) $shareId] = [
                'download' => !empty($p['download']),
                'upload' => !empty($p['upload']),
                'delete' => !empty($p['delete']),
                'move' => !empty($p['move']),
                'cloud' => !empty($p['cloud']),
            ];
        }
        return $out;
    }

    /**
     * @param mixed $raw
     * @return array<string,array<string,bool>>
     */
    private static function normalizePerms($raw)
    {
        if (!is_array($raw)) {
            return [];
        }
        $out = [];
        foreach ($raw as $shareId => $p) {
            $sid = self::normalizeId((string) $shareId);
            if ($sid === '' || !is_array($p)) {
                continue;
            }
            $item = [
                'download' => !empty($p['download']),
                'upload' => !empty($p['upload']),
                'delete' => !empty($p['delete']),
                'move' => !empty($p['move']),
                'cloud' => !empty($p['cloud']),
            ];
            if ($item['download'] || $item['upload'] || $item['delete'] || $item['move']) {
                $out[$sid] = $item;
            }
        }
        return $out;
    }

    /**
     * @param mixed  $db
     * @param string $table
     * @param string $idCol
     * @param int    $licenseId
     * @param array<int,string> $keep
     * @param array<string,mixed> $existing 现有行，键为小写 id
     * @return void
     */
    private static function deleteMissing($db, $table, $idCol, int $licenseId, array $keep, array $existing)
    {
        $keepLower = array_flip(array_map('strtolower', $keep));
        $gone = [];
        foreach ($existing as $key => $row) {
            if (!isset($keepLower[$key])) {
                $gone[] = (string) $row[$idCol];
            }
        }
        if ($gone === []) {
            return;
        }
        $placeholders = implode(',', array_fill(0, count($gone), '?'));
        $params = $gone;
        $params[] = $licenseId;
        $db->execute(
            "DELETE FROM `$table` WHERE $idCol IN ($placeholders) AND license_id = ?",
            $params
        );
    }

    /**
     * last_seen_at 前进不足 LAST_SEEN_SLACK 秒视为未变化。
     *
     * @param mixed       $old
     * @param string|null $new
     * @return bool
     */
    private static function sameLastSeen($old, $new)
    {
        $oldTs = $old ? (strtotime((string) $old) ?: 0) : 0;
        $newTs = $new ? (strtotime($new) ?: 0) : 0;
        if ($oldTs === 0 || $newTs === 0) {
            return $oldTs === $newTs;
        }
        return abs($newTs - $oldTs) < self::LAST_SEEN_SLACK;
    }

    /**
     * @param string $id
     * @return string
     */
    private static function normalizeId($id)
    {
        $id = trim($id);
        if ($id === '' || strlen($id) > 64) {
            return '';
        }
        if (!preg_match('/^[A-Za-z0-9._-]+$/', $id)) {
            return '';
        }
        return $id;
    }

    /**
     * @param string $s
     * @return string|null
     */
    private static function normalizeDateTime($s)
    {
        $s = trim($s);
        if ($s === '') {
            return null;
        }
        $ts = strtotime($s);
        if (!$ts) {
            return null;
        }
        return date('Y-m-d H:i:s', $ts);
    }
}
