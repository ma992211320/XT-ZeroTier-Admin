<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

/**
 * 后台「项目云端 › 云端文件」：管理员按客户的目录结构浏览 COS 上的全部文件，像资源管理器一样。
 * 目录、文件、下载、打包都复用网页端的方法（scanList / clientList / webFileRow / webFolderZip），只是换成管理员身份
 * （adminContext：这台储存端的共享都有下载权限，带 admin 标志，requireDownloadCtx 不再按会员过期锁定拦）。
 *
 * 文件夹的合计大小（含子文件夹）来自统计表 pm_cloud_dir_stats：每个目录节点一行，子节点按 parent_hash 找。
 * 共享概要读取已有统计，打开目录时按需重算选中的共享。统计按清单版本区分。
 * 节点的哈希：扫描共享沿用清单里的 path_hash / parent_hash；项目共享的 共享 / 项目 / 分类 / 文件夹 用
 * 「共享 ID、项目 ID、分类、相对路径」拼成逻辑路径后取哈希，父节点就是去掉最后一段。
 *
 * 对账：把桶里 pm/<储存端>/ 下的对象列一遍，和数据库逐个比。桶里有、库里没有（或已标记删除）的是孤儿，可以删；
 * 库里说有、桶里没有的是缺失，只报告。核对期间刚传完的文件和还没传完的分块上传都不算。
 */
trait CloudAdminActions {
    const STATS_TTL = 600;          // 统计多久过期（秒）
    const RECONCILE_PAGES = 500;    // 对账最多列多少页对象（每页 1000 个）
    const RECONCILE_LIST = 500;     // 对账结果里孤儿、缺失各最多留多少条
    const ORPHAN_KEYS = 200;        // 一次最多删这么多孤儿
    const RECONCILE_GRACE = 3600;   // 对账开始前这么多秒内才出现在桶里、库里没有记录的对象不算孤儿：可能是文件先传完、记录后到
    const STATS_COLS = 'license_id, share_id, rev, node_hash, parent_hash, label, path, kind, depth, project_id, category, files, dirs, bytes, newest, computed_at';

    // ------------------------------------------------------------------ 身份与节点

    /** 管理员看这台储存端的身份：共享都有下载权限，带 admin 标志。 */
    public function adminContext($licenseId) {
        $license = $this->db->fetchOne('SELECT * FROM storaged_licenses WHERE id = ?', [(int) $licenseId]);
        if (!$license || $license['install_id'] === null || $license['install_id'] === '') { throw new CloudFault('NOT_FOUND', '没有这台储存端', 404); }
        $perms = [];
        foreach ($this->db->fetchAll('SELECT share_id FROM storaged_acl_shares WHERE license_id = ?', [(int) $license['id']]) ?: [] as $sh) { $perms[(string) $sh['share_id']] = ['download' => true]; }
        return ['license' => $license, 'user' => $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $license['user_id']]) ?: [],
                'device' => null, 'perms' => $perms, 'role' => 'admin', 'web' => true, 'admin' => true];
    }

    private static function adminHash(array $parts) { return hash('sha256', implode("\x00", $parts)); }

    /**
     * 目录节点在统计表里的寻址。$q：kind、share_id；扫描共享再带 path（'' 是根）。
     * 项目共享按层级带 project_id、category、rel（文件夹在分类下的相对路径），由 level 说明是哪一层：0 共享、1 项目、2 分类、3 文件夹。
     * （「（未分类）」的分类是空串，光看 category 分不清项目和分类，所以要带 level。）
     */
    private function adminNode(array $ctx, array $q) {
        $lid = (int) $ctx['license']['id'];
        $kind = (string) ($q['kind'] ?? '');
        $sid = trim((string) ($q['share_id'] ?? ''));
        $share = ($sid === '' || !in_array($kind, ['scan', 'project'], true)) ? null
            : $this->db->fetchOne('SELECT name FROM storaged_acl_shares WHERE license_id = ? AND share_id = ? AND kind = ?', [$lid, $sid, $kind]);
        if (!$share) { throw new CloudFault('NOT_FOUND', '没有这个共享', 404); }
        if ($kind === 'scan') {
            $path = self::scanPath($q['path'] ?? '', true);
            $rev = self::scanRevision($this->scanState($lid, $sid), true);
            if ($rev === '') { throw new CloudFault('NOT_FOUND', '这个共享还没有同步过', 404); }
            $cut = strrpos($path, '/');
            return ['lid' => $lid, 'kind' => 'scan', 'sid' => $sid, 'rev' => $rev, 'path' => $path, 'project' => '', 'category' => '', 'level' => 3,
                    'hash' => self::scanHash($path), 'parent' => $cut === false ? '' : self::scanHash(substr($path, 0, $cut))];
        }
        $level = max(0, min(3, (int) ($q['level'] ?? 0)));
        $project = trim((string) ($q['project_id'] ?? ''));
        $category = trim((string) ($q['category'] ?? ''));
        $category = $category === '' ? '' : self::cleanName($category);
        $rel = self::cleanRel($q['rel'] ?? '');
        $parts = [$sid];
        if ($level >= 1) { $this->projectRow($lid, $sid, $project); $parts[] = $project; }
        if ($level >= 2) { $parts[] = $category; }
        if ($level >= 3) {
            if ($rel === '') { throw new CloudFault('INVALID_INPUT', '缺少文件夹路径', 400); }
            $parts = array_merge($parts, explode('/', $rel));
        }
        return ['lid' => $lid, 'kind' => 'project', 'sid' => $sid, 'rev' => '', 'path' => $rel, 'project' => $project, 'category' => $category, 'level' => $level,
                'hash' => self::adminHash($parts), 'parent' => count($parts) > 1 ? self::adminHash(array_slice($parts, 0, -1)) : ''];
    }

    /** 节点自己那一行统计，加上定位它要的字段。统计里没有这个节点，就是目录已经移除了（或这个文件夹里还没有能下载的文件）。 */
    private function adminNodeOut(array $n) {
        $r = $this->db->fetchOne('SELECT label, files, dirs, bytes, newest, computed_at FROM pm_cloud_dir_stats WHERE license_id = ? AND share_id = ? AND rev = ? AND node_hash = ?',
            [$n['lid'], $n['sid'], $n['rev'], $n['hash']]);
        if (!$r) { throw new CloudFault('NOT_FOUND', '这个目录已经不在了，请刷新页面', 409); }
        return ['kind' => $n['kind'], 'share_id' => $n['sid'], 'snapshot' => $n['rev'], 'path' => $n['path'], 'project_id' => $n['project'], 'category' => $n['category'], 'level' => $n['level'],
                'label' => (string) ($r['label'] ?? ''), 'files' => (int) ($r['files'] ?? 0), 'dirs' => (int) ($r['dirs'] ?? 0), 'bytes' => (int) ($r['bytes'] ?? 0),
                'newest' => (int) ($r['newest'] ?? 0), 'computed_at' => (string) ($r['computed_at'] ?? '')];
    }

    /** 某个节点的下一层（统计表里 parent_hash 是它的），带合计大小。type：dir 文件夹、project 项目、category 分类。 */
    private function adminChildren(array $n) {
        $rows = $this->db->fetchAll('SELECT label, path, kind, project_id, category, files, dirs, bytes, newest FROM pm_cloud_dir_stats WHERE license_id = ? AND share_id = ? AND rev = ? AND parent_hash = ? ORDER BY kind, label, node_hash',
            [$n['lid'], $n['sid'], $n['rev'], $n['hash']]) ?: [];
        $type = ['dir', 'project', 'category', 'dir'];
        return array_map(fn($r) => [
            'type' => $n['kind'] === 'scan' ? 'dir' : $type[(int) $r['kind']], 'label' => (string) $r['label'], 'path' => (string) $r['path'],
            'project_id' => (string) $r['project_id'], 'category' => (string) $r['category'],
            'files' => (int) $r['files'], 'dirs' => (int) $r['dirs'], 'bytes' => (int) $r['bytes'], 'newest' => (int) $r['newest'],
        ], $rows);
    }

    /** 目录树展开一个节点：它自己和下一层。 */
    public function adminTree(array $ctx, array $q) {
        $n = $this->adminNode($ctx, $q);
        $this->adminStatsEnsure($ctx['license'], $n['sid']);
        return ['node' => $this->adminNodeOut($n), 'children' => $this->adminChildren($n)];
    }

    // ------------------------------------------------------------------ 概要与列表

    /** 这台储存端的概要。首屏可只读已有统计，打开共享后再按需计算。 */
    public function adminSummary(array $ctx, $force = false, array $options = []) {
        $license = $ctx['license'];
        $lid = (int) $license['id'];
        $cacheOnly = !$force && ($options['cache_only'] ?? false);
        $a = $this->access($license);
        $owner = $this->db->fetchOne('SELECT username FROM users WHERE id = ?', [(int) $license['user_id']]) ?: ['username' => ''];
        $shares = [];
        foreach ($this->db->fetchAll('SELECT share_id, name, kind FROM storaged_acl_shares WHERE license_id = ? ORDER BY sort, name', [$lid]) ?: [] as $s) {
            $item = ['kind' => $s['kind'], 'id' => $s['share_id'], 'name' => $s['name'], 'state' => '', 'stats_at' => '', 'files' => 0, 'dirs' => 0, 'bytes' => 0, 'newest' => 0];
            $rev = '';
            if ($s['kind'] === 'scan') {
                $st = $this->db->fetchOne('SELECT active, draft, expected_files FROM pm_scan_shares WHERE license_id = ? AND share_id = ?', [$lid, $s['share_id']]);
                $scan = self::adminScanStatus($st ?: []);
                $item['state'] = $scan['state'];
                $item['snapshot'] = $rev = $scan['snapshot'];
                if ($st) {
                    $item['expected_files'] = (int) $st['expected_files'];
                    if ($item['state'] === 'syncing' && !$cacheOnly && !$force) {
                        $item['files_done'] = $this->scanFilesDone($lid, $s['share_id'], $rev);
                    }
                }
            } else {
                $item['projects'] = (int) $this->db->fetchOne('SELECT COUNT(*) AS n FROM pm_cloud_projects WHERE license_id = ? AND share_id = ?', [$lid, $s['share_id']])['n'];
                $item['retain'] = (int) $this->db->fetchOne('SELECT COUNT(*) AS n FROM pm_cloud_projects WHERE license_id = ? AND share_id = ? AND retain = 1', [$lid, $s['share_id']])['n'];
            }
            if (!$cacheOnly) {
                try {
                    $this->adminStatsEnsure($license, $s['share_id'], $force);
                } catch (CloudFault $e) {
                    $item['error'] = $e->getMessage();
                }
            }
            $root = $this->adminStatsRoot($lid, $s['share_id'], $s['kind'], $rev);
            if ($root) {
                $item['stats_at'] = (string) $root['computed_at'];
                foreach (['files', 'dirs', 'bytes', 'newest'] as $field) { $item[$field] = (int) $root[$field]; }
            }
            if ($cacheOnly && $item['state'] === 'syncing') {
                $item['files_done'] = null;
            }
            $shares[] = $item;
        }
        return ['license' => [
            'id' => $lid, 'machine_name' => (string) $license['machine_name'], 'username' => (string) $owner['username'],
            'online' => self::storageOnline($license), 'storage_seen_at' => (string) $license['acl_synced_at'], 'storage_version' => (string) ($license['storage_version'] ?? ''),
            'used' => ($options['include_usage'] ?? true) ? $this->usedBytes($lid) : null,
            'quota' => (int) $a['quota'], 'mode' => $a['mode'], 'download' => (bool) $a['download'], 'notice' => (string) $a['notice'],
        ], 'shares' => $shares];
    }

    private static function adminScanStatus(array $row): array {
        $active = (string) ($row['active'] ?? '');
        $draft = (string) ($row['draft'] ?? '');
        return [
            'state' => !isset($row['active']) ? 'off' : ($active !== '' ? 'active' : ($draft !== '' ? 'syncing' : 'waiting')),
            'snapshot' => $active !== '' ? $active : $draft,
        ];
    }

    /** 首屏之后单独查询同步进度；目录统计的文件数和大小保留各自的计算时间。 */
    public function adminProgress(array $ctx): array {
        $rows = $this->db->fetchAll("SELECT s.share_id AS id, c.active, c.draft, c.expected_files,
                CASE WHEN c.active = '' AND c.draft <> '' THEN (SELECT COUNT(*) FROM pm_scan_entries e
                    WHERE e.license_id = c.license_id AND e.share_id = c.share_id AND e.snapshot = c.draft AND e.is_dir = 0)
                ELSE NULL END AS files_done
            FROM storaged_acl_shares s LEFT JOIN pm_scan_shares c ON c.license_id = s.license_id AND c.share_id = s.share_id
            WHERE s.license_id = ? AND s.kind = 'scan' ORDER BY s.sort, s.name", [(int) $ctx['license']['id']]) ?: [];
        return ['scan_progress' => array_map(static fn($row) => self::adminScanStatus($row) + [
            'id' => $row['id'],
            'files_done' => $row['files_done'] === null ? null : (int) $row['files_done'],
            'files_total' => $row['expected_files'] === null ? null : (int) $row['expected_files'],
        ], $rows)];
    }

    /** 右侧列表：这个节点的下一层（带合计大小）和直下的文件（每页 200 个，扫描共享可以按文件名搜索）。 */
    public function adminList(array $ctx, array $q) {
        $n = $this->adminNode($ctx, $q);
        $this->adminStatsEnsure($ctx['license'], $n['sid']);
        $limit = 200;
        $offset = max(0, (int) ($q['offset'] ?? 0));
        $query = $n['kind'] === 'scan' ? trim((string) ($q['query'] ?? '')) : '';
        if (mb_strlen($query) > 255) { throw new CloudFault('INVALID_INPUT', '搜索词过长', 400); }
        $out = ['node' => $this->adminNodeOut($n), 'children' => $this->adminChildren($n), 'files' => [], 'has_more' => false, 'offset' => $offset, 'query' => $query];
        if ($n['kind'] === 'scan') {
            $st = $this->db->fetchOne('SELECT active, draft, expected_files FROM pm_scan_shares WHERE license_id = ? AND share_id = ?', [$n['lid'], $n['sid']]) ?: [];
            if ($query === '') {
                $rows = $this->db->fetchAll('SELECT e.file_id, e.name, e.path, e.mtime, f.size, f.state FROM pm_scan_entries e LEFT JOIN pm_cloud_files f ON f.id = e.file_id
                    WHERE e.license_id = ? AND e.share_id = ? AND e.snapshot = ? AND e.parent_hash = ? AND e.is_dir = 0 ORDER BY e.name, e.path_hash LIMIT ' . ($limit + 1) . ' OFFSET ' . $offset,
                    [$n['lid'], $n['sid'], $n['rev'], $n['hash']]) ?: [];
            } else {
                // 搜索：这个文件夹（含下级）里文件名匹配的文件，带上所在的目录，页面上可以直接跳过去
                $esc = str_replace(['!', '%', '_'], ['!!', '!%', '!_'], $query);
                $sql = 'SELECT e.file_id, e.name, e.path, e.mtime, f.size, f.state FROM pm_scan_entries e LEFT JOIN pm_cloud_files f ON f.id = e.file_id
                    WHERE e.license_id = ? AND e.share_id = ? AND e.snapshot = ? AND e.is_dir = 0 AND LOWER(e.name) LIKE LOWER(?) ESCAPE \'!\'';
                $args = [$n['lid'], $n['sid'], $n['rev'], '%' . $esc . '%'];
                if ($n['path'] !== '') {
                    $sql .= ' AND LOWER(e.path) LIKE LOWER(?) ESCAPE \'!\'';
                    $args[] = str_replace(['!', '%', '_'], ['!!', '!%', '!_'], $n['path']) . '/%';
                }
                $rows = $this->db->fetchAll($sql . ' ORDER BY e.name, e.path_hash LIMIT ' . ($limit + 1) . ' OFFSET ' . $offset, $args) ?: [];
            }
            if ($st && $st['active'] === '') {
                $out['syncing'] = true;
                $out['files_done'] = ($q['include_progress'] ?? true) !== false ? $this->scanFilesDone($n['lid'], $n['sid'], $n['rev']) : null;
                $out['files_total'] = (int) $st['expected_files'];
            }
            $out['has_more'] = count($rows) > $limit;
            if ($out['has_more']) { array_pop($rows); }
            foreach ($rows as $e) {
                $cut = strrpos($e['path'], '/');
                $out['files'][] = ['id' => (int) $e['file_id'], 'name' => (string) $e['name'], 'size' => (int) $e['size'], 'time' => (int) $e['mtime'],
                                   'path' => $cut === false ? '' : substr($e['path'], 0, $cut), 'ready' => ($e['state'] ?? '') === 'ready'];
            }
        } elseif ($n['level'] >= 2) {
            // 项目共享的文件只在分类和文件夹下面；共享和项目这两层只有下一层。（clientList 不认「未分类」，这里自己查直下的文件）
            $rows = $this->db->fetchAll("SELECT id, name, size, role, account_name, ready_at FROM pm_cloud_files
                WHERE license_id = ? AND share_id = ? AND project_id = ? AND category = ? AND rel_dir = ? AND role <> 'scan' AND state = 'ready' ORDER BY name, id",
                [$n['lid'], $n['sid'], $n['project'], $n['category'], $n['path']]) ?: [];
            foreach ($rows as $f) {
                $out['files'][] = ['id' => (int) $f['id'], 'name' => (string) $f['name'], 'size' => (int) $f['size'], 'time' => $f['ready_at'] ? (int) strtotime((string) $f['ready_at']) : 0,
                                   'pending' => $f['role'] === 'staged', 'by' => (string) $f['account_name'], 'ready' => true];
            }
        }
        return $out;
    }

    /** 手动重算这台储存端全部共享的统计。返回各共享的统计时间。 */
    public function adminRefresh(array $ctx) {
        $out = [];
        foreach ($this->adminSummary($ctx, true, ['include_usage' => false])['shares'] as $s) { $out[$s['id']] = $s['stats_at']; }
        return ['stats' => $out];
    }

    // ------------------------------------------------------------------ 统计表

    /** 用主键只读根节点，与当前版本不同的统计不会混入。 */
    private function adminStatsRoot($lid, $sid, $kind, $rev) {
        if ($kind === 'scan' && $rev === '') { return null; }
        $hash = $kind === 'scan' ? self::scanHash('') : self::adminHash([$sid]);
        return $this->db->fetchOne('SELECT files, dirs, bytes, newest, computed_at FROM pm_cloud_dir_stats WHERE license_id = ? AND share_id = ? AND rev = ? AND node_hash = ?',
            [$lid, $sid, $rev, $hash]);
    }

    /** 这个共享的统计过期了（或没有）就重算；顺手清掉别的版本留下的行。返回统计时间，没有可算的版本返回 ''。 */
    private function adminStatsEnsure(array $license, $sid, $force = false) {
        $lid = (int) $license['id'];
        $share = $this->db->fetchOne('SELECT name, kind FROM storaged_acl_shares WHERE license_id = ? AND share_id = ?', [$lid, $sid]);
        if (!$share) { throw new CloudFault('NOT_FOUND', '没有这个共享', 404); }
        $rev = '';
        if ($share['kind'] === 'scan') {
            try { $rev = self::scanRevision($this->scanState($lid, $sid), true); }
            catch (CloudFault $e) { if ($e->errorCode !== 'SCAN_OFF') { throw $e; } }
            if ($rev === '') {
                $this->db->execute('DELETE FROM pm_cloud_dir_stats WHERE license_id = ? AND share_id = ?', [$lid, $sid]);
                return '';
            }
        }
        $at = $this->adminStatsRoot($lid, $sid, $share['kind'], $rev)['computed_at'] ?? null;
        if ($at !== null && !$force && strtotime((string) $at) > time() - self::STATS_TTL) { return (string) $at; }
        $now = date('Y-m-d H:i:s');
        // 清单使用普通 SELECT，避免给同步正在写入的源表加锁。
        // 清理旧版本和发布新统计同一事务，命中缓存时完全跳过写操作。
        $this->db->beginTransaction();
        try {
            $this->db->execute('DELETE FROM pm_cloud_dir_stats WHERE license_id = ? AND share_id = ?', [$lid, $sid]);
            if ($share['kind'] === 'scan') { $this->adminStatsScan($lid, $sid, $rev, $share['name'], $now); }
            else { $this->adminInsertStats($this->adminStatsProject($lid, $sid, $share['name'], $now)); }
            $this->db->commit();
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
        return $now;
    }

    private function adminInsertStats(array $rows) {
        $cols = self::STATS_COLS;
        foreach (array_chunk($rows, 100) as $chunk) {
            $ph = implode(',', array_fill(0, count($chunk), '(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)'));
            $this->db->execute("INSERT INTO pm_cloud_dir_stats ($cols) VALUES $ph", array_merge(...$chunk));
        }
    }

    /**
     * 扫描共享：每个目录一行，边算边写（调用方已经开了事务）。目录记录、文件记录用不带缓冲的查询流着读出来，在 PHP 里汇总
     * （直下的文件数、大小、最新修改时间），再由深到浅往上加。文件几十万个只过一遍，进内存的只有目录（几万个，约 30 MB；
     * FPM 的 memory_limit 是 128M，所以不另建一份行数组）。
     */
    private function adminStatsScan($lid, $sid, $rev, $name, $now) {
        $root = self::scanHash('');
        $dirs = [];   // path_hash → [parent, label, path, files, bytes, newest, dirs]；根目录自己的记录（path 是空的）不算文件夹
        $this->eachRow("SELECT path_hash, parent_hash, name, path FROM pm_scan_entries WHERE license_id = ? AND share_id = ? AND snapshot = ? AND is_dir = 1 AND path <> ''", [$lid, $sid, $rev],
            function ($d) use (&$dirs) {
                $dirs[$d['path_hash']] = ['parent' => (string) $d['parent_hash'], 'label' => (string) $d['name'], 'path' => (string) $d['path'], 'files' => 0, 'bytes' => 0, 'newest' => 0, 'dirs' => 0];
            });
        $top = ['files' => 0, 'bytes' => 0, 'newest' => 0, 'dirs' => 0];
        $this->eachRow("SELECT e.parent_hash, f.size, e.mtime FROM pm_scan_entries e JOIN pm_cloud_files f ON f.id = e.file_id AND f.state = 'ready'
            WHERE e.license_id = ? AND e.share_id = ? AND e.snapshot = ? AND e.is_dir = 0", [$lid, $sid, $rev], function ($e) use (&$dirs, &$top, $root) {
            $h = (string) $e['parent_hash'];
            if ($h === $root) { $t = &$top; }
            elseif (isset($dirs[$h])) { $t = &$dirs[$h]; }
            else { return; }
            $t['files']++;
            $t['bytes'] += (int) $e['size'];
            $t['newest'] = max($t['newest'], (int) $e['mtime']);
            unset($t);
        });
        // 由深到浅往上加：深的一层先并进它的上级，轮到上级时它已经拿全了
        $order = array_keys($dirs);
        usort($order, fn($a, $b) => substr_count($dirs[$b]['path'], '/') <=> substr_count($dirs[$a]['path'], '/'));
        foreach ($order as $h) {
            $d = $dirs[$h];
            if ($d['parent'] === $root) {
                $top['files'] += $d['files']; $top['bytes'] += $d['bytes']; $top['newest'] = max($top['newest'], $d['newest']); $top['dirs']++;
            } elseif (isset($dirs[$d['parent']])) {
                $p = $d['parent'];
                $dirs[$p]['files'] += $d['files']; $dirs[$p]['bytes'] += $d['bytes']; $dirs[$p]['newest'] = max($dirs[$p]['newest'], $d['newest']); $dirs[$p]['dirs']++;
            }
        }
        unset($order);
        $cols = self::STATS_COLS;
        $this->db->execute("INSERT INTO pm_cloud_dir_stats ($cols) VALUES (?, ?, ?, ?, '', ?, '', 0, 0, '', '', ?, ?, ?, ?, ?)",
            [$lid, $sid, $rev, $root, $name, $top['files'], $top['dirs'], $top['bytes'], $top['newest'], $now]);
        $ph = '(' . implode(',', array_fill(0, 16, '?')) . ')';
        $chunk = [];   // [node_hash, 行参数]
        $flush = function () use (&$chunk, $cols, $ph) {
            if (!$chunk) { return; }
            $args = [];
            foreach ($chunk as $r) { array_push($args, ...$r[1]); }
            $this->db->execute("INSERT INTO pm_cloud_dir_stats ($cols) VALUES " . implode(',', array_fill(0, count($chunk), $ph)), $args);
            $chunk = [];
        };
        foreach ($dirs as $h => $d) {
            $chunk[] = [$h, [$lid, $sid, $rev, $h, $d['parent'], $d['label'], $d['path'], 3, substr_count($d['path'], '/') + 1, '', '', $d['files'], $d['dirs'], $d['bytes'], $d['newest'], $now]];
            if (count($chunk) === 100) { $flush(); }
        }
        $flush();
    }

    /** 项目共享：共享、项目、分类、文件夹各一行，返回要写入的行。没有文件的项目和分类也列出来（大小为 0）。文件不多，在 PHP 里汇总。 */
    private function adminStatsProject($lid, $sid, $name, $now) {
        $nodes = [];
        $node = function (array $parts, $label, $kind) use (&$nodes) {
            $key = implode("\x00", $parts);
            if (!isset($nodes[$key])) {
                $nodes[$key] = ['label' => $label, 'kind' => $kind, 'depth' => count($parts) - 1, 'project' => $parts[1] ?? '', 'category' => $parts[2] ?? '',
                                'rel' => implode('/', array_slice($parts, 3)), 'files' => 0, 'dirs' => 0, 'bytes' => 0, 'newest' => 0];
            }
            return $key;
        };
        $node([$sid], $name, 0);
        foreach ($this->db->fetchAll('SELECT project_id, name, categories_json FROM pm_cloud_projects WHERE license_id = ? AND share_id = ? ORDER BY name', [$lid, $sid]) ?: [] as $p) {
            $node([$sid, $p['project_id']], $p['name'] !== '' ? $p['name'] : $p['project_id'], 1);
            $cats = json_decode((string) $p['categories_json'], true);
            foreach (is_array($cats) ? $cats : [] as $cat) { $node([$sid, $p['project_id'], (string) $cat], (string) $cat, 2); }
        }
        foreach ($this->db->fetchAll("SELECT project_id, category, rel_dir, size, ready_at FROM pm_cloud_files WHERE license_id = ? AND share_id = ? AND role <> 'scan' AND state = 'ready'", [$lid, $sid]) ?: [] as $f) {
            $node([$sid, $f['project_id']], $f['project_id'], 1);
            $parts = [$sid, $f['project_id'], $f['category']];
            $node($parts, $f['category'] !== '' ? $f['category'] : '（未分类）', 2);
            foreach ($f['rel_dir'] === '' ? [] : explode('/', $f['rel_dir']) as $seg) { $parts[] = $seg; $node($parts, $seg, 3); }
            $k = implode("\x00", $parts);
            $nodes[$k]['files']++;
            $nodes[$k]['bytes'] += (int) $f['size'];
            $nodes[$k]['newest'] = max($nodes[$k]['newest'], (int) strtotime((string) $f['ready_at']));
        }
        // 由深到浅往上加
        $order = array_keys($nodes);
        usort($order, fn($a, $b) => $nodes[$b]['depth'] <=> $nodes[$a]['depth']);
        foreach ($order as $key) {
            $parts = explode("\x00", $key);
            array_pop($parts);
            if (!$parts) { continue; }
            $pk = implode("\x00", $parts);
            $nodes[$pk]['files'] += $nodes[$key]['files'];
            $nodes[$pk]['bytes'] += $nodes[$key]['bytes'];
            $nodes[$pk]['newest'] = max($nodes[$pk]['newest'], $nodes[$key]['newest']);
            $nodes[$pk]['dirs']++;
        }
        $rows = [];
        foreach ($nodes as $key => $v) {
            $parts = explode("\x00", $key);
            $parent = array_slice($parts, 0, -1);
            $rows[] = [$lid, $sid, '', self::adminHash($parts), $parent ? self::adminHash($parent) : '', $v['label'], $v['rel'], $v['kind'], $v['depth'], $v['project'], $v['category'],
                       $v['files'], $v['dirs'], $v['bytes'], $v['newest'], $now];
        }
        return $rows;
    }

    // ------------------------------------------------------------------ 对账与孤儿

    /** 对象键的 60 位指纹：对账时桶里和库里的键都只留指纹，几十万个对象也只占几十 MB 内存。 */
    private static function keyFp($key) { return (int) hexdec(substr(hash('sha256', (string) $key), 0, 15)); }

    /** 这台储存端下允许清理的键的形状：文件 pm/<id>/<年月>/<32 位>-<8 位>、测速 pm/<id>/speedtest/<16 位>；别的不处理。 */
    private static function orphanShape($key, $lid) {
        if (preg_match('#^pm/' . (int) $lid . '/[0-9]{6}/[a-f0-9]{32}-[a-f0-9]{8}$#D', (string) $key)) { return 'file'; }
        if (preg_match('#^pm/' . (int) $lid . '/speedtest/[a-f0-9]{16}$#D', (string) $key)) { return 'speedtest'; }
        return '';
    }

    /** 对账结果的保存目录（每台储存端一个 JSON）；测试里改到临时目录。 */
    private static $reconcileDir = ROOT_DIR . '/logs/cloud-reconcile';

    private static function reconcileFile($licenseId) { return self::$reconcileDir . '/' . (int) $licenseId . '.json'; }

    private function adminPdo() { return method_exists($this->db, 'getPdo') ? $this->db->getPdo() : $this->db->pdo; }

    /** 逐行读数据库（MySQL 用不带缓冲的查询，结果不整个读进内存），每行交给 $fn。读完之前不能在同一个连接上发别的查询。 */
    private function eachRow($sql, array $args, callable $fn) {
        $pdo = $this->adminPdo();
        $opts = $pdo->getAttribute(\PDO::ATTR_DRIVER_NAME) === 'mysql' ? [\PDO::MYSQL_ATTR_USE_BUFFERED_QUERY => false] : [];
        $st = $pdo->prepare($sql, $opts);
        $st->execute($args);
        while ($row = $st->fetch(\PDO::FETCH_ASSOC)) { $fn($row); }
        $st->closeCursor();
    }

    /**
     * 对账。$run 为 false 时只返回上次的结果（没有就是 null）：列一遍桶要几十秒，打开页面时不现算，点了「对账」才算。
     * 桶里有、库里没有（或已标记删除）的是孤儿 extra；库里说有、桶里没有的是缺失 missing；等待删除的只计数。
     * 核对开始之后才传完的不算缺失，还在上传中的不算缺失也不算孤儿；对账开始前一个小时内才出现在桶里、库里没有记录的只计数（recent），可能是记录还没到。
     */
    public function adminReconcile(array $ctx, $run = false) {
        $lid = (int) $ctx['license']['id'];
        $file = self::reconcileFile($lid);
        if (!$run) {
            $saved = is_file($file) ? json_decode((string) file_get_contents($file), true) : null;
            return is_array($saved) && isset($saved['at']) ? $saved : null;
        }
        $prefix = 'pm/' . $lid . '/';
        // 库里的键 → 状态码：1 可用 2 等待删除 3 上传中 4 已删除
        $state = [];
        $this->eachRow("SELECT object_key, state, deleted_at FROM pm_cloud_files WHERE license_id = ? AND object_key <> ''", [$lid], function ($r) use (&$state) {
            $code = $r['state'] === 'ready' ? 1 : ($r['state'] === 'uploading' ? 3 : ($r['deleted_at'] === null ? 2 : 4));
            $state[self::keyFp($r['object_key'])] = $code;
        });
        $this->eachRow('SELECT object_key, deleted FROM pm_cloud_speedtests WHERE license_id = ?', [$lid], function ($r) use (&$state) {
            $state[self::keyFp($r['object_key'])] = (int) $r['deleted'] ? 4 : 1;
        });
        $started = time();
        $bucket = [];   // 桶里的键 → 大小
        $extra = [];
        $other = [];
        $n = ['objects' => 0, 'bytes' => 0, 'live' => 0, 'pending' => 0, 'recent' => 0, 'extra' => 0, 'extra_bytes' => 0, 'other' => 0];
        $marker = '';
        $pages = 0;
        $more = true;
        while ($more) {
            $r = $this->cos()->listObjects($prefix, $marker);
            $pages++;
            foreach ($r['objects'] as $o) {
                $key = (string) $o['key'];
                if (strpos($key, $prefix) !== 0) { continue; }
                $fp = self::keyFp($key);
                $bucket[$fp] = (int) $o['size'];
                $n['objects']++;
                $n['bytes'] += (int) $o['size'];
                $code = $state[$fp] ?? 0;
                if ($code === 1 || $code === 3) { $n['live']++; }
                elseif ($code === 2) { $n['pending']++; }
                elseif ($code === 0 && (int) $o['time'] >= $started - self::RECONCILE_GRACE) { $n['recent']++; }
                elseif ($code === 0 && self::orphanShape($key, $lid) === '') {
                    $n['other']++;
                    if (count($other) < 50) { $other[] = ['key' => $key, 'size' => (int) $o['size']]; }
                } else {
                    $n['extra']++;
                    $n['extra_bytes'] += (int) $o['size'];
                    if (count($extra) < self::RECONCILE_LIST) {
                        $extra[] = ['key' => $key, 'size' => (int) $o['size'], 'time' => (int) $o['time'], 'shape' => self::orphanShape($key, $lid),
                                    'note' => $code === 4 ? '数据库里已标记删除' : '数据库里没有记录'];
                    }
                }
            }
            $more = !empty($r['more']);
            $marker = (string) $r['marker'];
            if ($pages >= self::RECONCILE_PAGES) { break; }
        }
        // 缺失：库里说有（ready）、桶里没有
        $missing = [];
        $n['missing'] = 0;
        $this->eachRow("SELECT id, object_key, name, size, role, ready_at FROM pm_cloud_files WHERE license_id = ? AND state = 'ready' AND object_key <> ''", [$lid], function ($r) use (&$missing, &$n, $bucket, $started) {
            if (isset($bucket[self::keyFp($r['object_key'])]) || strtotime((string) $r['ready_at']) >= $started) { return; }
            $n['missing']++;
            if (count($missing) < self::RECONCILE_LIST) {
                $missing[] = ['id' => (int) $r['id'], 'key' => (string) $r['object_key'], 'name' => (string) $r['name'], 'size' => (int) $r['size'], 'role' => (string) $r['role'], 'ready_at' => (string) $r['ready_at']];
            }
        });
        $result = ['at' => date('Y-m-d H:i:s'), 'seconds' => time() - $started, 'pages' => $pages, 'truncated' => $more] + $n
                + ['extra_list' => $extra, 'missing_list' => $missing, 'other_list' => $other];
        if (!is_dir(dirname($file)) && !@mkdir(dirname($file), 0755, true)) { throw new CloudFault('CLOUD_ERROR', '对账结果没处保存', 502); }
        file_put_contents($file, json_encode($result, JSON_UNESCAPED_UNICODE) . "\n", LOCK_EX);
        return $result;
    }

    /**
     * 删除孤儿：只删上次对账列出来的、这台储存端下、形状已知、没有任何记录还占着的对象。删之前逐个再核一次。
     * 返回 ['deleted' => 键, 'bytes' => 删掉的字节, 'refused' => 不符合条件没删的, 'failed' => [key, error]]，日志由调用方记。
     */
    public function adminDeleteOrphans(array $ctx, array $keys) {
        $lid = (int) $ctx['license']['id'];
        $prefix = 'pm/' . $lid . '/';
        $file = self::reconcileFile($lid);
        $saved = is_file($file) ? json_decode((string) file_get_contents($file), true) : [];
        $sizes = [];
        foreach (is_array($saved) && isset($saved['extra_list']) ? $saved['extra_list'] : [] as $it) { $sizes[(string) $it['key']] = (int) $it['size']; }
        $listed = $sizes !== [];
        $out = ['deleted' => [], 'bytes' => 0, 'refused' => [], 'failed' => []];
        foreach (array_slice(array_unique(array_map('strval', (array) $keys)), 0, self::ORPHAN_KEYS) as $key) {
            if (!$listed || !isset($sizes[$key]) || strpos($key, $prefix) !== 0 || self::orphanShape($key, $lid) === '' || !CosClient::validKey($key)
                // 还占着这个对象的记录不能删：上传中、可用、等待删除的文件，没删掉的测速文件。已经标记删除的记录不拦（那正是要清的）
                || $this->db->fetchOne("SELECT 1 AS x FROM pm_cloud_files WHERE object_key = ? AND (state IN ('uploading','ready','deleting') OR (state = 'rejected' AND deleted_at IS NULL)) LIMIT 1", [$key])
                || $this->db->fetchOne('SELECT 1 AS x FROM pm_cloud_speedtests WHERE object_key = ? AND deleted = 0 LIMIT 1', [$key])) {
                $out['refused'][] = $key;
                continue;
            }
            try {
                $this->cos()->delete($key);
                $out['deleted'][] = $key;
                $out['bytes'] += $sizes[$key] ?? 0;
            } catch (\Exception $e) {
                $out['failed'][] = ['key' => $key, 'error' => $e->getMessage()];
            }
        }
        // 上次对账的结果里去掉已经删掉的，页面上不用为此重新对账
        if ($out['deleted'] && is_array($saved) && isset($saved['extra_list'])) {
            $gone = array_flip($out['deleted']);
            $saved['extra_list'] = array_values(array_filter($saved['extra_list'], fn($it) => !isset($gone[(string) $it['key']])));
            $saved['extra'] = max(0, (int) ($saved['extra'] ?? 0) - count($out['deleted']));
            $saved['extra_bytes'] = max(0, (int) ($saved['extra_bytes'] ?? 0) - $out['bytes']);
            $saved['objects'] = max(0, (int) ($saved['objects'] ?? 0) - count($out['deleted']));
            $saved['bytes'] = max(0, (int) ($saved['bytes'] ?? 0) - $out['bytes']);
            $out['reconcile'] = $saved;
            file_put_contents($file, json_encode($saved, JSON_UNESCAPED_UNICODE) . "\n", LOCK_EX);
        }
        return $out;
    }
}
