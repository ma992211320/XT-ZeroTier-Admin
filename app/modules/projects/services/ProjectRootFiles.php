<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

trait ProjectRootFiles {
    // A slash cannot occur in a Windows category. Older clients display the returned string as a normal picker entry.
    private static function rootFilesLabel() { return '项目根目录 / 未分类文件'; }

    private static function rootAware(array $in) { return ($in['project_root_files'] ?? false) === true; }

    private static function mirrorCategory(array $in, $rootAware) {
        if ($rootAware && array_key_exists('category',$in) && $in['category']==='') { return ''; }
        return self::cleanName($in['category'] ?? '');
    }

    private static function checkMirrorLocation(array $p, $cat, $rel, $name, $rootAware) {
        $cats=json_decode((string)$p['categories_json'],true);
        if (!is_array($cats)) { throw new CloudFault('NOT_FOUND','项目分类列表不可用',409); }
        if ($cat!=='' && $cats && !in_array($cat,$cats,true)) { throw new CloudFault('NOT_FOUND','项目没有这个分类',409); }
        if (!$rootAware) { return; }
        $pieces=$rel==='' ? [] : explode('/',$rel);
        if ($cat!=='') { array_unshift($pieces,$cat); }
        if ($cat==='' && $pieces && in_array($pieces[0],$cats,true)) { throw new CloudFault('MIRROR_CHANGED','文件所属分类已登记，请刷新目录',409); }
        if (!$pieces && mb_strtolower($name)==='操作记录.txt') { throw new CloudFault('INVALID_INPUT','软件内部文件不参与项目镜像',400); }
        $pieces[]=$name;
        foreach ($pieces as $part) {
            if ($part==='_系统' || $part==='_根' || preg_match('/^\.xt-project-copy-[0-9a-f]{16}\.part$/D',$part) || $part!==rtrim($part," .")) {
                throw new CloudFault('INVALID_INPUT','项目内部目录或路径不可镜像',400);
            }
        }
    }

    // License lock is held by publication/move. An empty read-only location can remain visible after its last file is removed.
    private function rememberProjectRoot($lid,$pid) {
        $row=$this->db->fetchOne("SELECT scope_id FROM pm_cloud_mirror_policy WHERE license_id=? AND kind='rootfiles' AND scope_id=?",[$lid,$pid]);
        if (!$row) { $this->db->execute("INSERT INTO pm_cloud_mirror_policy(license_id,kind,scope_id) VALUES (?,'rootfiles',?)",[$lid,$pid]); }
    }

    private static function mirrorPhysicalAliases($cat,$rel) {
        if ($cat!=='') { return [$cat,$rel,'',$cat.($rel===''?'':'/'.$rel)]; }
        if ($rel==='') { return ['','','','']; }
        $parts=explode('/',$rel,2);
        return ['',$rel,$parts[0],$parts[1] ?? ''];
    }

    private function projectBrowserCategory(array $ctx,$sid,array $q) {
        if (($q['category'] ?? null)===self::rootFilesLabel() || ($q['category'] ?? null)==='') {
            if (!self::can($ctx,$sid,'download')) { throw new CloudFault('FORBIDDEN','没有这个共享的下载权限',403); }
            $this->requireDownloadCtx($ctx);
            return '';
        }
        return self::cleanName($q['category'] ?? '');
    }

    private function currentProjectFileShare(array $row) {
        if ($row['role']==='mirror') {
            $p=$this->db->fetchOne('SELECT share_id FROM pm_cloud_projects WHERE license_id=? AND project_id=?',[(int)$row['license_id'],$row['project_id']]);
            if (!$p) { throw new CloudFault('NOT_FOUND','项目已移除',409); }
            $row['share_id']=$p['share_id'];
        }
        return $row;
    }
    // Keep one row per immediate child. A nested subtree must not crowd out an unrelated file or folder.
    private function projectFilePage($lid,$sid,array $p,$cat,$rel,array $q) {
        $query=trim((string)($q['query'] ?? ''));
        if (mb_strlen($query)>160) { throw new CloudFault('INVALID_INPUT','搜索词太长',400); }
        $limit=isset($q['limit']) ? max(1,min(500,(int)$q['limit'])) : 5000;
        $offset=max(0,(int)($q['offset'] ?? 0));
        $escape=static function($v) { return str_replace(['!','%','_'],['!!','!%','!_'],$v); };
        $prefix=$rel==='' ? '' : $rel.'/';
        $where="license_id=? AND share_id=? AND project_id=? AND category=? AND state='ready'".
            ($cat==='' ? " AND role='mirror'" : " AND role IN ('mirror','staged')");
        $scope=[$lid,$sid,$p['project_id'],$cat];
        $cols="id,0 AS is_dir,name,rel_dir,role,size,sha256,account_name,ready_at";
        if ($query!=='') {
            $sql="SELECT $cols FROM pm_cloud_files WHERE $where AND (rel_dir=? OR rel_dir LIKE ? ESCAPE '!') AND name LIKE ? ESCAPE '!' ORDER BY name,rel_dir,id";
            $args=array_merge($scope,[$rel,$escape($prefix).'%','%'.$escape($query).'%']);
        } else {
            $rest="SUBSTR(rel_dir,".(mb_strlen($prefix)+1).")";
            $child="CASE WHEN INSTR($rest,'/')>0 THEN SUBSTR($rest,1,INSTR($rest,'/')-1) ELSE $rest END";
            $sql="SELECT $cols FROM pm_cloud_files WHERE $where AND rel_dir=?
                UNION ALL SELECT DISTINCT 0,1,$child,'','','0','','','' FROM pm_cloud_files
                    WHERE $where AND rel_dir<>? AND rel_dir LIKE ? ESCAPE '!'
                ORDER BY is_dir DESC,name,id";
            $args=array_merge($scope,[$rel],$scope,[$rel,$escape($prefix).'%']);
        }
        $rows=$this->db->fetchAll($sql.' LIMIT '.($limit+1).' OFFSET '.$offset,$args) ?: [];
        $more=count($rows)>$limit;
        if ($more) { array_pop($rows); }
        $out=['retain'=>(bool)$p['retain'],'dirs'=>[],'files'=>[],'has_more'=>$more];
        foreach ($rows as $row) {
            if ((int)$row['is_dir']) { $out['dirs'][]=$row['name']; continue; }
            $out['files'][]=['id'=>(int)$row['id'],'name'=>$row['name'],'size'=>(int)$row['size'],'sha256'=>$row['sha256'],
                'time'=>(string)$row['ready_at'],'by'=>$row['account_name'],'pending'=>$row['role']==='staged',
                'path'=>($row['rel_dir']===''?'':$row['rel_dir'].'/').$row['name']];
        }
        return $out;
    }

}
