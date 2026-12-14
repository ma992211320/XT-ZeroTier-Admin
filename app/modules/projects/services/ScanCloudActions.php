<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

/** Published manifests are immutable. A storage device builds a replacement off to the side. */
trait ScanCloudActions {
    private static function createScanTables($db) {
        $db->execute("CREATE TABLE IF NOT EXISTS pm_scan_shares (
            license_id INT NOT NULL, share_id VARCHAR(64) NOT NULL, source_identity VARCHAR(128) NOT NULL DEFAULT '',
            active CHAR(32) NOT NULL DEFAULT '', draft CHAR(32) NOT NULL DEFAULT '', touched_at DATETIME DEFAULT NULL,
            expected_files INT NOT NULL DEFAULT 0 COMMENT '这轮同步开始时储存端报的文件总数，0 = 没报（老版本）',
            PRIMARY KEY(license_id,share_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        // NULL distinguishes a legacy in-flight draft from an explicitly bound empty previous generation.
        foreach (['expected_files'=>'INT NOT NULL DEFAULT 0', 'previous_snapshot'=>'CHAR(32) DEFAULT NULL', 'draft_has_files'=>'TINYINT DEFAULT NULL',
                  'gc_pending'=>'TINYINT NOT NULL DEFAULT 0', 'gc_file_cursor'=>'BIGINT NOT NULL DEFAULT 0'] as $column=>$definition) {
            try {
                $db->execute("ALTER TABLE pm_scan_shares ADD COLUMN $column $definition");
            } catch (\PDOException $e) {
                if ((string)$e->getCode() !== '42S21' && (int)($e->errorInfo[1] ?? 0) !== 1060) { throw $e; }
            }
        }
        $db->execute("CREATE TABLE IF NOT EXISTS pm_scan_entries (
            license_id INT NOT NULL, share_id VARCHAR(64) NOT NULL, snapshot CHAR(32) NOT NULL,
            path_hash CHAR(64) CHARACTER SET ascii NOT NULL, parent_hash CHAR(64) CHARACTER SET ascii NOT NULL,
            path TEXT NOT NULL, name VARCHAR(255) NOT NULL, is_dir TINYINT NOT NULL,
            file_id BIGINT NOT NULL DEFAULT 0, mtime BIGINT NOT NULL DEFAULT 0,
            PRIMARY KEY(license_id,share_id,snapshot,path_hash),
            KEY idx_pm_scan_children(license_id,share_id,snapshot,parent_hash),
            KEY idx_pm_scan_file(license_id,file_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    private function scanTransaction($lid, callable $op) {
        $this->db->beginTransaction();
        try {
            $this->db->fetchOne('SELECT id FROM storaged_licenses WHERE id=? FOR UPDATE', [$lid]);
            $r = $op();
            $this->db->commit();
            return $r;
        } catch (\Throwable $e) {
            $this->db->rollBack();
            throw $e;
        }
    }

    private function scanShareExists($lid, $sid) {
        if (!is_string($sid) || $sid === '' || strlen($sid) > 64 || !$this->db->fetchOne(
            "SELECT share_id FROM storaged_acl_shares WHERE license_id=? AND share_id=? AND kind='scan'", [$lid,$sid]
        )) { throw new CloudFault('NOT_FOUND', '扫描共享已移除或尚未登记', 409); }
    }

    private function scanState($lid, $sid) {
        $this->scanShareExists($lid,$sid);
        $r = $this->db->fetchOne('SELECT * FROM pm_scan_shares WHERE license_id=? AND share_id=?', [$lid,$sid]);
        if (!$r) { throw new CloudFault('SCAN_OFF','扫描共享未开启云端',409); }
        return $r;
    }

    private function scanDraft($lid, $sid, $rev) {
        $r = $this->scanState($lid,$sid);
        if (!is_string($rev) || $rev === '' || $r['draft'] !== $rev) {
            throw new CloudFault('SCAN_CHANGED','扫描任务已更新，请重新同步',409);
        }
        return $r;
    }

    private static function scanPath($v, $root = false) {
        if ($root && $v === '') { return ''; }
        if (!is_string($v) || $v === '' || strlen($v) > 16384 || mb_strlen($v) > 4096 || strpos($v,'\\') !== false) {
            throw new CloudFault('INVALID_INPUT','无效的共享相对路径',400);
        }
        foreach (explode('/', $v) as $part) {
            if ($part === '' || $part === '.' || $part === '..' || mb_strlen($part) > 255 ||
                preg_match('/[\x00-\x1f:*?"<>|]/u', $part) || preg_match('/[. ]$/u',$part) ||
                preg_match('/^(?:CON|PRN|AUX|NUL|(?:LPT|COM)[1-9])(?:\.|$)/i',$part)) {
                throw new CloudFault('INVALID_INPUT','无效的共享相对路径',400);
            }
        }
        return $v;
    }

    private static function scanHash($path) { return hash('sha256', mb_strtolower($path,'UTF-8')); }

    private function scanWriteAccess($license) {
        $a = $this->access($license);
        if (!$a['upload']) { throw new CloudFault('CLOUD_READONLY','此储存端当前无法上传扫描镜像',403); }
    }

    public function scanRetain(array $license, array $b) {
        $lid = (int)$license['id'];
        $allowed = $this->access($license)['upload'];
        if (array_key_exists('on',$b)) {
            if (!is_bool($b['on'])) { throw new CloudFault('INVALID_INPUT','开关格式错误',400); }
            $sid = (string)($b['share_id'] ?? '');
            $on = $b['on'];
            if ($on) { $this->scanWriteAccess($license); }
            $this->scanTransaction($lid,function () use($lid,$sid,$on) {
                if ($on) {
                    $this->scanShareExists($lid,$sid);
                    if (!$this->db->fetchOne('SELECT share_id FROM pm_scan_shares WHERE license_id=? AND share_id=?',[$lid,$sid])) {
                        $this->db->execute('INSERT INTO pm_scan_shares (license_id,share_id) VALUES (?,?)',[$lid,$sid]);
                    }
                } else {
                    $this->db->execute('DELETE FROM pm_scan_entries WHERE license_id=? AND share_id=?',[$lid,$sid]);
                    $this->db->execute('DELETE FROM pm_scan_shares WHERE license_id=? AND share_id=?',[$lid,$sid]);
                    $this->scanReclaim($lid,$sid);
                }
            });
        }
        $rows=$this->db->fetchAll("SELECT c.share_id,c.active FROM pm_scan_shares c JOIN storaged_acl_shares s ON s.license_id=c.license_id AND s.share_id=c.share_id AND s.kind='scan' WHERE c.license_id=? ORDER BY c.share_id",[$lid]) ?: [];
        return ['enabled'=>(bool)$allowed,'retain_shares'=>array_column($rows,'share_id'),
            'active_snapshots'=>(object)array_column($rows,'active','share_id')];
    }

    public function scanBegin(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? '');
        $source=(string)($b['source_identity'] ?? '');
        if ($source === '' || !preg_match('/^[A-Za-z0-9_:.\/-]{1,128}$/D',$source)) {
            throw new CloudFault('INVALID_INPUT','无效的扫描根目录标识',400);
        }
        // 新版储存端列完目录就知道总共有多少文件，一并报上来；网页端据此显示「已同步 N / 共 M 个文件」。老版本不报，按 0
        $count=$b['file_count'] ?? 0;
        $expected=is_int($count) && $count>=0 ? $count : 0;
        return $this->scanTransaction($lid,function() use($lid,$sid,$source,$expected) {
            $r=$this->scanState($lid,$sid);
            if ($r['source_identity'] !== '' && $r['source_identity'] !== $source) {
                throw new CloudFault('SOURCE_CHANGED','扫描目录身份已改变，请确认新目录并重新开启',409);
            }
            $rev=bin2hex(random_bytes(16));
            $previous='';
            if ($r['draft']!=='') {
                $hasEntries=$this->db->fetchOne('SELECT path_hash FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? LIMIT 1',[$lid,$sid,$r['draft']]);
                $previous=$this->scanPrevious($lid,$sid,$r);
                // New clients submit all directories first. An interruption there cannot
                // make that directory-only generation a useful replacement for file reuse.
                if ($hasEntries && ($r['draft_has_files']===null || (int)$r['draft_has_files']===1 || $previous==='')) {
                    $previous=$r['draft'];
                }
            }
            $this->db->execute('UPDATE pm_scan_shares SET touched_at=NOW(),draft=?,previous_snapshot=?,draft_has_files=0,source_identity=?,expected_files=?,gc_pending=1 WHERE license_id=? AND share_id=?',[$rev,$previous,$source,$expected,$lid,$sid]);
            // Interrupted multipart uploads are scoped to the superseded draft. This lookup
            // uses idx_license_project; ready objects remain reusable while a draft is being built.
            if ($r['draft']!=='') {
                $abandoned=$this->db->fetchAll("SELECT id FROM pm_cloud_files WHERE license_id=? AND project_id=? AND role='scan' AND state='uploading' AND share_id=? LIMIT 128",[$lid,$r['draft'],$sid]) ?: [];
                $this->scanRetireFileIDs($lid,$sid,array_column($abandoned,'id'),"('uploading')");
            }
            $r['draft']=$rev;
            $r['previous_snapshot']=$previous;
            $this->scanPruneEntries($lid,$sid,$r,128);
            return ['snapshot'=>$rev,'previous'=>$previous];
        });
    }

    /** 没有任何清单引用的扫描文件标记删除；$stateIn 限定哪些状态，只会是代码里写死的字面量。 */
    private function scanReclaim($lid,$sid,$stateIn="('ready','uploading')") {
        $this->db->execute("UPDATE pm_cloud_files SET state='deleting',note='扫描镜像已释放'
            WHERE license_id=? AND share_id=? AND role='scan' AND state IN $stateIn
            AND NOT EXISTS (SELECT 1 FROM pm_scan_entries e WHERE e.license_id=? AND e.share_id=? AND e.file_id=pm_cloud_files.id)",[$lid,$sid,$lid,$sid]);
    }

    // Seek past protected generations using the leading columns of the entries primary key.
    private function scanNextObsolete($lid,$sid,array $keep,$after='') {
        do {
            $row=$this->db->fetchOne('SELECT snapshot FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot>? ORDER BY snapshot LIMIT 1',[$lid,$sid,$after]);
            if (!$row) { return ''; }
            $after=$row['snapshot'];
        } while (in_array($after,$keep,true));
        return $after;
    }

    private function scanPrevious($lid,$sid,array $r) {
        if ($r['previous_snapshot']!==null) { return $r['previous_snapshot']; }
        if ($r['draft']==='') { return ''; }
        // Before this column existed, begin retained exactly active + old draft.
        // Only recover an unambiguous extra generation for this one share and binding.
        $keep=[$r['active'],$r['draft']];
        $old=$this->scanNextObsolete($lid,$sid,$keep);
        return $old!=='' && $this->scanNextObsolete($lid,$sid,$keep,$old)==='' ? $old : '';
    }

    // The caller holds the license lock. A superseded generation cannot acquire new entries.
    // Return true if there are more superseded entries to remove after this one bounded batch.
    private function scanPruneEntries($lid,$sid,array $r,$limit) {
        $keep=[$r['active'],$r['draft'],$this->scanPrevious($lid,$sid,$r)];
        $old=$this->scanNextObsolete($lid,$sid,$keep);
        if ($old==='') { return false; }
        $key=[$lid,$sid,$old];
        $rows=$this->db->fetchAll('SELECT path_hash FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? ORDER BY path_hash LIMIT '.($limit+1),$key);
        $more=count($rows)>$limit;
        if ($rows) {
            $last=$rows[min(count($rows),$limit)-1]['path_hash'];
            $this->db->execute('DELETE FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND path_hash<=?',array_merge($key,[$last]));
        }
        return $more || $this->scanNextObsolete($lid,$sid,$keep,$old)!=='';
    }

    private function scanRetireFileIDs($lid,$sid,array $ids,$states) {
        if (!$ids) { return; }
        $placeholders=implode(',',array_fill(0,count($ids),'?'));
        $this->db->execute("UPDATE pm_cloud_files SET state='deleting',note='扫描镜像已释放'
            WHERE id IN ($placeholders) AND license_id=? AND share_id=? AND role='scan' AND state IN $states
            AND NOT EXISTS (SELECT 1 FROM pm_scan_entries e WHERE e.license_id=? AND e.share_id=? AND e.file_id=pm_cloud_files.id)",array_merge($ids,[$lid,$sid,$lid,$sid]));
    }

    // Scan the two state ranges by primary ID within idx_license_state. Bounded reads include
    // other shares of this license so a small share never forces a whole-table orphan search.
    private function scanCleanBatch($lid,$sid,array $r,$limit) {
        if ($this->scanPruneEntries($lid,$sid,$r,$limit)) { return true; }
        if ($r['draft']!=='') {
            $this->db->execute('UPDATE pm_scan_shares SET gc_pending=0 WHERE license_id=? AND share_id=?',[$lid,$sid]);
            return false;
        }
        $cursor=(int)$r['gc_file_cursor'];
        $files=[];
        foreach (['uploading','ready'] as $state) {
            $rows=$this->db->fetchAll('SELECT id,share_id,role FROM pm_cloud_files WHERE license_id=? AND state=? AND id>? ORDER BY id LIMIT '.($limit+1),[$lid,$state,$cursor]) ?: [];
            foreach ($rows as $f) { $files[(int)$f['id']]=$f; }
        }
        ksort($files,SORT_NUMERIC);
        $more=count($files)>$limit;
        $dead=[];
        foreach (array_slice($files,0,$limit,true) as $cursor=>$f) {
            if ($f['role']==='scan' && $f['share_id']===$sid) { $dead[]=$cursor; }
        }
        $this->scanRetireFileIDs($lid,$sid,$dead,"('uploading','ready')");
        // A publication during an existing sweep may release references behind its
        // cursor. Finish that pass before starting one new pass from the beginning.
        $pending=$more ? (int)$r['gc_pending'] : ((int)$r['gc_pending']===2 ? 1 : 0);
        $this->db->execute('UPDATE pm_scan_shares SET gc_pending=?,gc_file_cursor=? WHERE license_id=? AND share_id=?',[$pending,$more?$cursor:0,$lid,$sid]);
        return $pending!==0;
    }

    private function scanSweep($lid) {
        $cutoff=date('Y-m-d H:i:s',time()-self::STALE_UPLOAD_HOURS*3600);
        $candidates=$this->db->fetchAll("SELECT c.share_id FROM pm_scan_shares c LEFT JOIN storaged_acl_shares s ON s.license_id=c.license_id AND s.share_id=c.share_id AND s.kind='scan'
            WHERE c.license_id=? AND (c.gc_pending<>0 OR s.share_id IS NULL OR (c.draft<>'' AND c.touched_at<?)) ORDER BY c.share_id",[$lid,$cutoff]) ?: [];
        // Each share gets a bounded maintenance budget; release the lock between batches.
        foreach ($candidates as $c) {
            $sid=$c['share_id'];
            for ($i=0;$i<8;$i++) {
                $more=$this->scanTransaction($lid,function() use ($lid,$sid,$cutoff) {
                    $r=$this->db->fetchOne('SELECT * FROM pm_scan_shares WHERE license_id=? AND share_id=?',[$lid,$sid]);
                    if (!$r) { return false; }
                    $exists=$this->db->fetchOne("SELECT share_id FROM storaged_acl_shares WHERE license_id=? AND share_id=? AND kind='scan'",[$lid,$sid]);
                    $expired=$r['draft']!=='' && $r['touched_at']<$cutoff;
                    if ((!$exists && ($r['active']!=='' || $r['draft']!=='' || !$r['gc_pending'])) || $expired) {
                        if (!$exists) { $r['active']=''; }
                        $r['draft']=''; $r['previous_snapshot']=''; $r['gc_pending']=$r['gc_file_cursor']>0 ? 2 : 1;
                        $this->db->execute("UPDATE pm_scan_shares SET active=?,draft='',previous_snapshot='',draft_has_files=0,gc_pending=? WHERE license_id=? AND share_id=?",[$r['active'],$r['gc_pending'],$lid,$sid]);
                    }
                    if (!$r['gc_pending']) { return false; }
                    $more=$this->scanCleanBatch($lid,$sid,$r,1024);
                    if (!$exists && !$more) {
                        $this->db->execute('DELETE FROM pm_scan_shares WHERE license_id=? AND share_id=?',[$lid,$sid]);
                    }
                    return $more;
                });
                if (!$more) { break; }
            }
        }
    }

    public function scanInit(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? ''); $rev=(string)($b['snapshot'] ?? '');
        $this->scanDraft($lid,$sid,$rev);
        $this->db->execute('UPDATE pm_scan_shares SET touched_at=NOW() WHERE license_id=? AND share_id=? AND draft=? AND (touched_at IS NULL OR touched_at<?)',[$lid,$sid,$rev,date('Y-m-d H:i:s',time()-600)]);
        $rel=self::scanPath($b['rel_dir'] ?? '',true);
        $leaf=self::scanPath($b['name'] ?? '');
        if (strpos($leaf,'/')!==false) { throw new CloudFault('INVALID_INPUT','名称格式错误',400); }
        $key=self::scanHash(self::scanPath($rel === '' ? $leaf : $rel.'/'.$leaf));
        $size=$b['size'] ?? null; $sha=(string)($b['sha256'] ?? '');
        if (!is_int($size) || $size<0 || $size>self::MAX_SIZE || !preg_match('/^[a-f0-9]{64}$/D',$sha)) {
            throw new CloudFault('INVALID_INPUT','文件大小或修订无效',400);
        }
        $r=$this->db->fetchOne("SELECT id,part_size FROM pm_cloud_files WHERE license_id=? AND share_id=? AND role='scan' AND state='ready' AND name=? AND size=? AND sha256=? ORDER BY id DESC LIMIT 1",[$lid,$sid,$key,$size,$sha]);
        if ($r) { return ['file_id'=>(int)$r['id'],'state'=>'ready','done'=>true,'part_size'=>(int)$r['part_size'],'parts'=>[]]; }
        $b['name']=$key; $b['project_id']=$rev; $b['category']='scan'; $b['rel_dir']='';
        return $this->beginUpload($license,['role'=>'scan'],$b);
    }

    /**
     * 批量核对。重来的一轮把「路径、大小、修改时间」成批报上来（每批最多 500）：上一代记录（scanBegin 留下的 previous）里
     * 同一路径登记过、修改时间相同、文件仍是 ready 且大小相同的，直接给出现成的 file_id，储存端随后用 scan/entries 登记；
     * 其余返回 0，储存端照旧读文件、算校验值、scan/init。只比这些、不读内容，储存端就不必把几十 GB 重新读一遍。
     * 只读：不开事务、不加锁（首次同步期间 scan/init 每秒十几次，不能挡）。
     */
    public function scanReuse(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? ''); $rev=(string)($b['snapshot'] ?? ''); $prev=(string)($b['previous'] ?? '');
        $files=$b['entries'] ?? null;
        if (!is_array($files) || !$files || count($files)>500) { throw new CloudFault('INVALID_INPUT','每批最多500条',400); }
        if (!preg_match('/^[a-f0-9]{32}$/D',$rev) || !preg_match('/^[a-f0-9]{32}$/D',$prev) || $prev===$rev) {
            throw new CloudFault('INVALID_INPUT','扫描批次标识无效',400);
        }
        $state=$this->scanDraft($lid,$sid,$rev);
        if ($prev===$state['active']) { throw new CloudFault('INVALID_INPUT','扫描批次标识无效',400); }
        $want=[];
        foreach ($files as $f) {
            if (!is_array($f) || !is_int($f['size'] ?? null) || $f['size']<0 || !is_int($f['mtime'] ?? null)) {
                throw new CloudFault('INVALID_INPUT','目录记录格式错误',400);
            }
            $want[]=['h'=>self::scanHash(self::scanPath($f['path'] ?? '')),'size'=>$f['size'],'mtime'=>$f['mtime']];
        }
        if ($this->scanPrevious($lid,$sid,$state)!==$prev) { return ['file_ids'=>array_fill(0,count($want),0)]; }
        $found=[];
        foreach (array_chunk($want,200) as $part) {
            $rows=$this->db->fetchAll("SELECT e.path_hash,e.mtime,e.file_id,f.size FROM pm_scan_entries e JOIN pm_cloud_files f ON f.id=e.file_id AND f.license_id=e.license_id AND f.share_id=e.share_id AND f.role='scan' AND f.state='ready' AND f.name=e.path_hash WHERE e.license_id=? AND e.share_id=? AND e.snapshot=? AND e.is_dir=0 AND e.path_hash IN (".implode(',',array_fill(0,count($part),'?')).")",array_merge([$lid,$sid,$prev],array_column($part,'h'))) ?: [];
            foreach ($rows as $row) { $found[$row['path_hash']]=$row; }
        }
        $ids=[];
        foreach ($want as $w) {
            $row=$found[$w['h']] ?? null;
            $ids[]=$row && (int)$row['mtime']===$w['mtime'] && (int)$row['size']===$w['size'] ? (int)$row['file_id'] : 0;
        }
        return ['file_ids'=>$ids];
    }

    public function scanComplete(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? ''); $rev=(string)($b['snapshot'] ?? '');
        $this->scanDraft($lid,$sid,$rev);
        $id=(int)($b['file_id'] ?? 0);
        if (!$this->db->fetchOne("SELECT id FROM pm_cloud_files WHERE id=? AND license_id=? AND share_id=? AND project_id=? AND role='scan'",[$id,$lid,$sid,$rev])) {
            throw new CloudFault('NOT_FOUND','该次扫描中没有这个上传',409);
        }
        $row=$this->finishUpload($license,'scan',$id);
        $this->scanDraft($lid,$sid,$rev);
        return ['done'=>true,'file_id'=>(int)$row['id']];
    }

    public function scanEntries(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? ''); $rev=(string)($b['snapshot'] ?? '');
        $entries=$b['entries'] ?? null;
        if (!is_array($entries) || count($entries)>500) { throw new CloudFault('INVALID_INPUT','每批最多500条',400); }
        return $this->scanTransaction($lid,function() use($lid,$sid,$rev,$entries) {
            $state=$this->scanDraft($lid,$sid,$rev);
            $hasFiles=false;
            foreach ($entries as $e) {
                if (!is_array($e) || !is_bool($e['is_dir'] ?? null) || !is_int($e['mtime'] ?? null)) {
                    throw new CloudFault('INVALID_INPUT','目录记录格式错误',400);
                }
                $p=self::scanPath($e['path'] ?? ''); $dir=$e['is_dir']; $mtime=$e['mtime'];
                $at=strrpos($p,'/'); $parent=$at===false ? '' : substr($p,0,$at); $leaf=$at===false ? $p : substr($p,$at+1);
                $hash=self::scanHash($p); $id=$dir ? 0 : (int)($e['file_id'] ?? 0);
                if (!$dir && !$this->db->fetchOne("SELECT id FROM pm_cloud_files WHERE id=? AND license_id=? AND share_id=? AND role='scan' AND state='ready' AND name=?",[$id,$lid,$sid,$hash])) {
                    throw new CloudFault('SCAN_CHANGED','文件版本尚未就绪或不属于该路径',409);
                }
                if (!$dir) { $hasFiles=true; }
                $pk=[$lid,$sid,$rev,$hash];
                $old=$this->db->fetchOne('SELECT path,file_id,mtime,is_dir FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND path_hash=?',$pk);
                if ($old) {
                    if ($old['path']!==$p || (int)$old['file_id']!==$id || (bool)$old['is_dir']!==$dir || (int)$old['mtime']!==$mtime) {
                        throw new CloudFault('SCAN_CHANGED','扫描批次中同一路径存在不同记录',409);
                    }
                    continue;
                }
                $this->db->execute('INSERT INTO pm_scan_entries (license_id,share_id,snapshot,path_hash,parent_hash,path,name,is_dir,file_id,mtime) VALUES (?,?,?,?,?,?,?,?,?,?)',
                    array_merge($pk,[self::scanHash($parent),$p,$leaf,$dir?1:0,$id,$mtime]));
            }
            if (!empty($state['gc_pending']) && $entries) {
                if (!$this->scanPruneEntries($lid,$sid,$state,count($entries))) {
                    $this->db->execute('UPDATE pm_scan_shares SET gc_pending=0 WHERE license_id=? AND share_id=?',[$lid,$sid]);
                }
            }
            $this->db->execute('UPDATE pm_scan_shares SET touched_at=NOW()'.($hasFiles?',draft_has_files=1':'').' WHERE license_id=? AND share_id=?',[$lid,$sid]);
            return ['received'=>count($entries)];
        });
    }

    public function scanCommit(array $license,array $b) {
        $this->scanWriteAccess($license);
        $lid=(int)$license['id']; $sid=(string)($b['share_id'] ?? ''); $rev=(string)($b['snapshot'] ?? '');
        $count=$b['entry_count'] ?? null;
        if (!is_int($count) || $count<0) { throw new CloudFault('SCAN_INCOMPLETE','缺少完整清单的记录总数',409); }
        return $this->scanTransaction($lid,function() use($lid,$sid,$rev,$count) {
            $r=$this->scanState($lid,$sid);
            if ($rev!=='' && $r['active']===$rev) { return ['published'=>true]; }
            $this->scanDraft($lid,$sid,$rev);
            $total=$this->db->fetchOne('SELECT COUNT(*) AS total FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=?',[$lid,$sid,$rev]);
            if ((int)$total['total']!==$count) { throw new CloudFault('SCAN_INCOMPLETE','收到的目录记录数与完整扫描不一致',409); }
            $broken=$this->db->fetchOne('SELECT e.path FROM pm_scan_entries e LEFT JOIN pm_scan_entries p ON p.license_id=e.license_id AND p.share_id=e.share_id AND p.snapshot=e.snapshot AND p.path_hash=e.parent_hash AND p.is_dir=1 WHERE e.license_id=? AND e.share_id=? AND e.snapshot=? AND e.parent_hash<>? AND p.path_hash IS NULL LIMIT 1',[$lid,$sid,$rev,self::scanHash('')]);
            if ($broken) { throw new CloudFault('SCAN_INCOMPLETE','清单缺少父目录',409); }
            $r['gc_pending']=$r['gc_file_cursor']>0 ? 2 : 1;
            $this->db->execute("UPDATE pm_scan_shares SET active=?,draft='',previous_snapshot='',draft_has_files=0,gc_pending=? WHERE license_id=? AND share_id=?",[$rev,$r['gc_pending'],$lid,$sid]);
            $r['active']=$rev; $r['draft']=''; $r['previous_snapshot']='';
            $this->scanCleanBatch($lid,$sid,$r,128);
            return ['published'=>true];
        });
    }

    public function scanShares(array $ctx,array $b=[]) {
        $this->requireDownloadCtx($ctx);
        return ['shares' => $this->scanSharesAllowed($ctx)];
    }

    private function scanSharesAllowed(array $ctx) {
        $rows=$this->db->fetchAll("SELECT s.share_id AS id,s.name,c.active AS snapshot,c.source_identity FROM storaged_acl_shares s JOIN pm_scan_shares c ON c.license_id=s.license_id AND c.share_id=s.share_id WHERE s.license_id=? AND s.kind='scan' AND c.active<>'' ORDER BY s.sort,s.name",[(int)$ctx['license']['id']]) ?: [];
        $out=[]; foreach ($rows as $r) { if (self::can($ctx,$r['id'],'download')) { $r['download']=true; $out[]=$r; } }
        return $out;
    }

    /** 这次该读哪个版本：已发布的优先；还没有已发布版本的（首次同步中）且允许时读草稿。 */
    private function scanRevision(array $state, $allowDraft) {
        if ($state['active'] !== '') { return (string) $state['active']; }
        return $allowDraft ? (string) $state['draft'] : '';
    }

    private function scanFilesDone(int $lid, string $sid, string $rev): int {
        $row = $this->db->fetchOne('SELECT COUNT(*) AS files FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND is_dir=0', [$lid, $sid, $rev]);
        return (int) $row['files'];
    }

    /**
     * 列目录。默认只读已发布的清单（桌面端）。$allowDraft 时首次同步还没发布的共享可以先看草稿里已经同步到的部分：
     * 父目录一定先于子项（老版储存端按路径顺序逐项写记录，新版先发全部目录记录），文件记录也只在上传完成后才写入，所以草稿结构完整、只是内容不全。
     */
    public function scanList(array $ctx,array $b,$allowDraft=false,bool $includeProgress=true) {
        $this->requireDownloadCtx($ctx);
        $lid=(int)$ctx['license']['id']; $sid=(string)($b['share_id'] ?? '');
        if (!self::can($ctx,$sid,'download')) { throw new CloudFault('FORBIDDEN','缺少扫描共享下载权限',403); }
        $r=$this->scanState($lid,$sid); $rev=$this->scanRevision($r,$allowDraft);
        if ($rev==='' || (!empty($b['snapshot']) && $b['snapshot']!==$rev)) { throw new CloudFault('SCAN_CHANGED','目录已更新，请刷新',409); }
        $parent=self::scanPath($b['path'] ?? '',true); $ph=self::scanHash($parent);
        if ($parent!=='' && !$this->db->fetchOne('SELECT path FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND path_hash=? AND is_dir=1',[$lid,$sid,$rev,$ph])) {
            throw new CloudFault('NOT_FOUND','目录已移除',409);
        }
        $sql='SELECT e.path,e.name,e.is_dir,e.mtime,e.file_id,f.size,f.sha256 FROM pm_scan_entries e LEFT JOIN pm_cloud_files f ON f.id=e.file_id WHERE e.license_id=? AND e.share_id=? AND e.snapshot=? ';
        $args=[$lid,$sid,$rev]; $query=(string)($b['query'] ?? '');
        if (mb_strlen($query)>255) { throw new CloudFault('INVALID_INPUT','搜索词过长',400); }
        if ($query==='') { $sql.='AND e.parent_hash=? '; $args[]=$ph; }
        else {
            $escape=function($s){return str_replace(['!','%','_'],['!!','!%','!_'],$s);};
            $sql.="AND LOWER(e.name) LIKE LOWER(?) ESCAPE '!' "; $args[]='%'.$escape($query).'%';
            if ($parent!=='') { $sql.="AND LOWER(e.path) LIKE LOWER(?) ESCAPE '!' "; $args[]=$escape($parent).'/%'; }
        }
        $limit=max(1,min(500,(int)($b['limit'] ?? 200))); $offset=max(0,(int)($b['offset'] ?? 0));
        $rows=$this->db->fetchAll($sql.' ORDER BY e.is_dir DESC,e.name,e.path_hash LIMIT '.($limit+1).' OFFSET '.$offset,$args) ?: [];
        // 草稿在同步中会不断变长：如果期间发布了（版本号不变，只是从草稿变成已发布）照样继续；换了版本才算过期
        $after=$this->scanState($lid,$sid);
        if ($this->scanRevision($after,$allowDraft)!==$rev) { throw new CloudFault('SCAN_CHANGED','目录已更新，请刷新',409); }
        $more=count($rows)>$limit; if ($more) { array_pop($rows); }
        foreach ($rows as &$entry) {
            $entry['is_dir']=(bool)$entry['is_dir']; $entry['size']=(int)$entry['size']; $entry['mtime']=(int)$entry['mtime'];
            $entry['file_id']=(int)$entry['file_id']; $entry['sha256']=(string)$entry['sha256'];
        }
        unset($entry);
        $out=['snapshot'=>$rev,'source_identity'=>$r['source_identity'],'entries'=>$rows,'has_more'=>$more];
        if ($after['active']==='') {
            // 还在首次同步：告诉网页端已同步了多少个文件、这一轮一共多少（新版储存端在 scan/begin 报的，0 = 不知道），页面据此显示进度
            $out['syncing']=true;
            $out['files_done']=$includeProgress ? $this->scanFilesDone($lid, $sid, $rev) : null;
            $out['files_total']=(int)($after['expected_files'] ?? 0);
        }
        return $out;
    }

    /** 取要下载的文件行。$allowDraft 时，首次同步中的草稿里的文件也能取（网页端），已发布的共享仍只认已发布的清单。 */
    public function scanDownloadRow(array $ctx,$id,$allowDraft=false) {
        $this->requireDownloadCtx($ctx);
        $draft=$allowDraft ? " OR (c.active='' AND c.draft=e.snapshot)" : '';
        $r=$this->db->fetchOne("SELECT f.*,e.name AS actual_name FROM pm_cloud_files f JOIN pm_scan_entries e ON e.license_id=f.license_id AND e.share_id=f.share_id AND e.file_id=f.id JOIN pm_scan_shares c ON c.license_id=e.license_id AND c.share_id=e.share_id AND (c.active=e.snapshot".$draft.") JOIN storaged_acl_shares s ON s.license_id=c.license_id AND s.share_id=c.share_id AND s.kind='scan' WHERE f.license_id=? AND f.role='scan' AND f.state='ready' AND f.id=? LIMIT 1",[(int)$ctx['license']['id'],(int)$id]);
        if (!$r) { throw new CloudFault('NOT_FOUND','云端文件版本已移除或替换',409); }
        if (!self::can($ctx,$r['share_id'],'download')) { throw new CloudFault('FORBIDDEN','缺少扫描共享下载权限',403); }
        $r['name']=$r['actual_name'];
        return $r;
    }
}
