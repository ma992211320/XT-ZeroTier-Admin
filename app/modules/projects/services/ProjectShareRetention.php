<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

trait ProjectShareRetention {
    private static function createMirrorPolicyTable($db) {
        // Inheritance is additive. Existing retain=1 rows with no marker remain individually enabled.
        $db->execute("CREATE TABLE IF NOT EXISTS pm_cloud_mirror_policy (
            license_id INT NOT NULL, kind VARCHAR(12) NOT NULL, scope_id VARCHAR(64) NOT NULL,
            PRIMARY KEY(license_id,kind,scope_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    private function retainShareIDs($lid) {
        return array_column($this->db->fetchAll("SELECT p.scope_id FROM pm_cloud_mirror_policy p
            JOIN storaged_acl_shares s ON s.license_id=p.license_id AND s.share_id=p.scope_id AND s.kind='project'
            WHERE p.license_id=? AND p.kind='share' ORDER BY p.scope_id",[$lid]) ?: [], 'scope_id');
    }

    private function queueProjectMirrors($lid,$pid) {
        $this->db->execute("DELETE FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='rootfiles' AND scope_id=?",[$lid,$pid]);
        $this->db->execute("UPDATE pm_cloud_files SET state='deleting',note='已关闭云端保留'
            WHERE license_id=? AND project_id=? AND role='mirror' AND state IN ('ready','uploading')",[$lid,$pid]);
    }

    // Caller holds the license row lock. retain remains the effective flag read by legacy consumers.
    private function reconcileMirrorRetention($lid) {
        // Only the stored policy revokes inheritance. The independently refreshed ACL catalog may be temporarily empty.
        $shares=array_fill_keys(array_column($this->db->fetchAll("SELECT scope_id FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='share'",[$lid]) ?: [],'scope_id'),true);
        $inherited=array_fill_keys(array_column($this->db->fetchAll("SELECT scope_id FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='inherited'",[$lid]) ?: [],'scope_id'),true);
        if (!$shares && !$inherited) { return; }
        $projects=$this->db->fetchAll('SELECT project_id,share_id,retain FROM pm_cloud_projects WHERE license_id=?',[$lid]) ?: [];
        foreach ($projects as $p) {
            $pid=$p['project_id'];
            $fromShare=isset($shares[$p['share_id']]);
            $wasInherited=isset($inherited[$pid]);
            unset($inherited[$pid]);
            if ($fromShare && !$p['retain']) {
                if (!$wasInherited) {
                    $this->db->execute("INSERT INTO pm_cloud_mirror_policy(license_id,kind,scope_id) VALUES (?,'inherited',?)",[$lid,$pid]);
                }
                $this->db->execute('UPDATE pm_cloud_projects SET retain=1 WHERE license_id=? AND project_id=?',[$lid,$pid]);
            } elseif (!$fromShare && $wasInherited) {
                $this->db->execute('UPDATE pm_cloud_projects SET retain=0 WHERE license_id=? AND project_id=?',[$lid,$pid]);
                $this->db->execute("DELETE FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='inherited' AND scope_id=?",[$lid,$pid]);
                $this->queueProjectMirrors($lid,$pid);
            }
        }
        foreach ($inherited as $pid=>$_) {
            $this->db->execute("DELETE FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='inherited' AND scope_id=?",[$lid,$pid]);
        }
    }

    private function mirrorPolicyState($lid,$enabled) {
        if (!$enabled) { return ['enabled'=>false,'retain_projects'=>[],'retain_shares'=>[],'individual_projects'=>[]]; }
        $rows=$this->db->fetchAll("SELECT p.project_id,i.scope_id AS inherited FROM pm_cloud_projects p
            LEFT JOIN pm_cloud_mirror_policy i ON i.license_id=p.license_id AND i.kind='inherited' AND i.scope_id=p.project_id
            WHERE p.license_id=? AND p.retain=1 ORDER BY p.project_id",[$lid]) ?: [];
        $direct=[];
        foreach ($rows as $p) { if ($p['inherited']===null) { $direct[]=$p['project_id']; } }
        return ['enabled'=>true,'retain_projects'=>array_column($rows,'project_id'),'retain_shares'=>$this->retainShareIDs($lid),'individual_projects'=>$direct];
    }

    public function storageSetShareRetain(array $license,$sid,$on) {
        if (!is_string($sid) || !preg_match('/^[A-Za-z0-9_-]{1,64}$/D',$sid) || !is_bool($on)) { throw new CloudFault('INVALID_INPUT','项目共享开关格式错误',400); }
        $lid=(int)$license['id'];
        if (!$this->licenseAllowed($license)) { throw new CloudFault('CLOUD_OFF','此储存端尚未开通项目云端',403); }
        if ($on && !$this->access($license)['upload']) { throw new CloudFault('CLOUD_READONLY','此储存端当前无法上传项目镜像',403); }
        $this->scanTransaction($lid,function() use($lid,$sid,$on) {
            if (!$this->db->fetchOne("SELECT id FROM storaged_acl_shares WHERE license_id=? AND share_id=? AND kind='project'",[$lid,$sid])) {
                throw new CloudFault('NOT_FOUND','网站还没收到这个项目共享',409);
            }
            $current=$this->db->fetchOne("SELECT scope_id FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='share' AND scope_id=?",[$lid,$sid]);
            if ($on && !$current) { $this->db->execute("INSERT INTO pm_cloud_mirror_policy(license_id,kind,scope_id) VALUES (?,'share',?)",[$lid,$sid]); }
            if (!$on && $current) { $this->db->execute("DELETE FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='share' AND scope_id=?",[$lid,$sid]); }
            $this->reconcileMirrorRetention($lid);
        });
        return $this->mirrorPolicyState($lid,$this->licenseAllowed($license));
    }
}
