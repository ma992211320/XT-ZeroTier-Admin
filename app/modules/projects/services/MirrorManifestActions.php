<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

trait MirrorManifestActions {
    private function retainedMirrorProject($lid, $pid) {
        if (!preg_match('/^[A-Za-z0-9_-]{1,64}$/D', $pid)) { throw new CloudFault('INVALID_INPUT', '项目编号无效', 400); }
        $project = $this->db->fetchOne('SELECT project_id, share_id, retain,categories_json FROM pm_cloud_projects WHERE license_id=? AND project_id=?', [$lid,$pid]);
        if (!$project || !(int)$project['retain']) { throw new CloudFault('MIRROR_OFF', '这个项目没开云端保留', 409); }
        return $project;
    }

    private function requireMirrorAccess(array $license) {
        if (!$this->access($license)['upload']) { throw new CloudFault('CLOUD_READONLY','此储存端当前无法维护项目镜像',403); }
    }

    private function mirrorIndexSource() {
        // InnoDB appends the primary key to this composite index so project-scoped ID ranges are ordered.
        return $this->db->getPdo()->getAttribute(\PDO::ATTR_DRIVER_NAME)==='mysql'
            ? 'pm_cloud_files FORCE INDEX (idx_license_project)' : 'pm_cloud_files';
    }

    // One consistent SQL read of the covering ID index. No names, paths, blobs or whole result arrays.
    public function storageMirrorHead(array $license, $pid, $rootAware=false) {
        $this->requireMirrorAccess($license);
        $lid = (int)$license['id'];
        $this->retainedMirrorProject($lid, $pid);
        $pdo = $this->db->getPdo();
        $mysql = $pdo->getAttribute(\PDO::ATTR_DRIVER_NAME) === 'mysql';
        if ($mysql) {
            $buffered = $pdo->getAttribute(\PDO::MYSQL_ATTR_USE_BUFFERED_QUERY);
            $pdo->setAttribute(\PDO::MYSQL_ATTR_USE_BUFFERED_QUERY, false);
        }
        $table = $this->mirrorIndexSource();
        $cursor = null;
        try {
            $hash = hash_init('sha256');
            hash_update($hash, "pm-mirror-v1\n" . $pid . "\n");
            $visibility=$rootAware ? '' : " AND category<>''";
            $cursor = $pdo->prepare("SELECT id FROM $table WHERE license_id=? AND project_id=? AND role='mirror' AND state='ready'$visibility ORDER BY id");
            $cursor->execute([$lid,$pid]);
            while (($id = $cursor->fetchColumn()) !== false) { hash_update($hash, $id . "\n"); }
            return ['protocol'=>1,'project_root_files'=>$rootAware,'project_id'=>$pid,'head'=>hash_final($hash)];
        } finally {
            if ($cursor) { $cursor->closeCursor(); }
            if ($mysql) { $pdo->setAttribute(\PDO::MYSQL_ATTR_USE_BUFFERED_QUERY, $buffered); }
        }
    }

    public function storageMirrorPage(array $license, $pid, $after, $upper, $rootAware=false) {
        $this->requireMirrorAccess($license);
        $lid = (int)$license['id'];
        $this->retainedMirrorProject($lid, $pid);
        if (!is_int($after) || !is_int($upper) || $after < 0 || $after > $upper || ($after === 0) !== ($upper === 0)) {
            throw new CloudFault('INVALID_INPUT', '镜像清单分页范围无效', 400);
        }
        $table = $this->mirrorIndexSource();
        $scope = "license_id=? AND project_id=? AND role='mirror' AND state='ready'" . ($rootAware ? '' : " AND category<>''");
        if ($upper === 0) { $upper = (int)$this->db->fetchOne("SELECT MAX(id) AS hi FROM $table WHERE $scope",[$lid,$pid])['hi']; }
        $rows = $this->db->fetchAll("SELECT id AS file_id,category,rel_dir,name,size,sha256 FROM $table WHERE $scope AND id>? AND id<=? ORDER BY id LIMIT ".(self::MIRROR_PAGE_SIZE+1),[$lid,$pid,$after,$upper]) ?: [];
        $more = count($rows) > self::MIRROR_PAGE_SIZE;
        if ($more) { array_pop($rows); }
        $next = $after;
        foreach ($rows as &$row) {
            $row['file_id'] = $next = (int)$row['file_id'];
            $row['size'] = (int)$row['size'];
        }
        unset($row);
        return ['protocol'=>1,'project_root_files'=>$rootAware,'project_id'=>$pid,'after_id'=>$after,'upper_id'=>$upper,'next_id'=>$next,'has_more'=>$more,'files'=>$rows];
    }

    // Transfer object ownership to a fresh immutable ID. Never recopy or delete the COS object.
    public function storageMirrorMove(array $license, array $in) {
        $this->requireMirrorAccess($license);
        $lid=(int)$license['id'];
        $pid=$in['project_id'] ?? null;
        $sid=$in['share_id'] ?? null;
        $old=$in['source'] ?? null;
        if (!is_string($pid) || !is_string($sid) || !is_array($old) || !is_int($old['file_id'] ?? null) || $old['file_id']<=0 ||
            !is_string($old['sha256'] ?? null) || !preg_match('/^[0-9a-f]{64}$/D',$old['sha256']) ||
            !is_int($old['size'] ?? null) || $old['size']<0) {
            throw new CloudFault('INVALID_INPUT','镜像源记录无效',400);
        }
        $rootAware=self::rootAware($in);
        $category=self::mirrorCategory($in,$rootAware);
        $rel=self::cleanRel($in['rel_dir'] ?? '');
        $name=self::cleanName($in['name'] ?? '');
        if ($category!==($in['category'] ?? null) || $rel!==($in['rel_dir'] ?? null) || $name!==($in['name'] ?? null) ||
            mb_strlen($category)>100) { throw new CloudFault('INVALID_INPUT','目标路径无效',400); }
        $id=$old['file_id'];
        $op=substr(hash('sha256',json_encode(['mirror-move-v1',$lid,$pid,$sid,$id,$old['category'] ?? null,
            $old['rel_dir'] ?? null,$old['name'] ?? null,$old['size'],$old['sha256'],$category,$rel,$name])),0,32);
        return $this->scanTransaction($lid,function() use ($lid,$pid,$sid,$old,$id,$category,$rel,$name,$op,$rootAware) {
            $project=$this->projectRow($lid,$sid,$pid);
            if (!(int)$project['retain']) { throw new CloudFault('MIRROR_OFF','这个项目没开云端保留',409); }
            self::checkMirrorLocation($project,$category,$rel,$name,$rootAware);
            $row=$this->db->fetchOne("SELECT * FROM pm_cloud_files WHERE id=? AND license_id=? AND project_id=? AND share_id=? AND role='mirror' FOR UPDATE",[$id,$lid,$pid,$sid]);
            if (!$row || (!$rootAware && $row['category']==='') || $row['sha256']!==$old['sha256'] || (int)$row['size']!==$old['size'] ||
                $row['category']!==($old['category'] ?? null) || $row['rel_dir']!==($old['rel_dir'] ?? null) || $row['name']!==($old['name'] ?? null)) {
                throw new CloudFault('MIRROR_CHANGED','源镜像已经变化',409);
            }
            $retired='pm/'.$lid.'/retired/'.$op;
            $select="SELECT id AS file_id,category,rel_dir,name,size,sha256 FROM pm_cloud_files
                WHERE license_id=? AND project_id=? AND share_id=? AND op_id=? AND role='mirror' AND state='ready'";
            $args=[$lid,$pid,$sid,$op];
            if ($row['state']==='ready') {
                if ($category===$row['category'] && $rel===$row['rel_dir'] && $name===$row['name']) { throw new CloudFault('INVALID_INPUT','源路径与目标路径相同',400); }
                $paths=self::mirrorPhysicalAliases($category,$rel);
                $conflict=$this->db->fetchOne("SELECT id FROM pm_cloud_files WHERE license_id=? AND share_id=? AND project_id=?
                    AND ((category=? AND rel_dir=?) OR (category=? AND rel_dir=?)) AND name=?
                    AND role IN ('staged','mirror') AND state IN ('uploading','ready') AND id<>? LIMIT 1",array_merge([$lid,$sid,$pid],$paths,[$name,$id]));
                if ($conflict) { throw new CloudFault('MIRROR_CONFLICT','目标路径已有文件',409); }
                $this->db->execute("UPDATE pm_cloud_files SET state='deleted',object_key=?,cos_upload_id='',deleted_at=NOW(),note='镜像已移动' WHERE id=?",[$retired,$id]);
                $this->db->execute("INSERT INTO pm_cloud_files (license_id,op_id,role,state,share_id,project_id,category,rel_dir,name,size,sha256,object_key,part_size,ready_at,account_name)
                    VALUES (?,?,'mirror','ready',?,?,?,?,?,?,?,?,?,?,?)",[$lid,$op,$sid,$pid,$category,$rel,$name,$old['size'],$old['sha256'],$row['object_key'],$row['part_size'],$row['ready_at'],$row['account_name']]);
            } elseif ($row['object_key']!==$retired) { throw new CloudFault('MIRROR_CHANGED','源镜像已过期',409); }
            if ($category==='') { $this->rememberProjectRoot($lid,$pid); }
            $moved=$this->db->fetchOne($select,$args);
            if (!$moved) { throw new CloudFault('MIRROR_CHANGED','目标镜像已变动',409); }
            $moved['file_id']=(int)$moved['file_id'];
            $moved['size']=(int)$moved['size'];
            return ['protocol'=>1,'project_root_files'=>$rootAware,'project_id'=>$pid,'source_id'=>$id,'file'=>$moved];
        });
    }

    public function storageMirrorDropPage(array $license, $pid, $ids, $rootAware=false) {
        $this->requireMirrorAccess($license);
        $lid = (int)$license['id'];
        if (!is_array($ids) || !$ids || count($ids)>self::MIRROR_PAGE_SIZE) { throw new CloudFault('INVALID_INPUT','清理批次无效',400); }
        foreach ($ids as $id) {
            if (!is_int($id) || $id<=0) { throw new CloudFault('INVALID_INPUT','文件编号无效',400); }
        }
        if (count(array_unique($ids))!==count($ids)) { throw new CloudFault('INVALID_INPUT','清理批次有重复编号',400); }
        $this->scanTransaction($lid,function() use($lid,$pid,$ids,$rootAware) {
            $this->retainedMirrorProject($lid,$pid);
            $ph = implode(',',array_fill(0,count($ids),'?'));
            $args = array_merge([$lid,$pid],$ids);
            $visibility=$rootAware ? '' : " AND category<>''";
            // Repeating a confirmed batch is safe; deletions can only address its original immutable IDs.
            $identity = $this->db->fetchOne("SELECT COUNT(*) AS n FROM pm_cloud_files WHERE license_id=? AND project_id=? AND role='mirror'$visibility AND id IN ($ph)",$args);
            if ((int)$identity['n']!==count($ids)) { throw new CloudFault('MIRROR_CHANGED','清理批次与项目不符，请重新核对',409); }
            $this->db->execute("UPDATE pm_cloud_files SET state='deleting',note='本地已删除' WHERE license_id=? AND project_id=? AND role='mirror'$visibility AND state='ready' AND id IN ($ph)",$args);
        });
        return ['protocol'=>1,'project_root_files'=>$rootAware,'project_id'=>$pid,'accepted'=>count($ids)];
    }
}
