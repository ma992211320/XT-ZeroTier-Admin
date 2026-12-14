<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
// Real service methods against an isolated database. The existing cloud suite supplies SQLite and fake COS.
require_once __DIR__.'/project_cloud_service_test.php';

class MirrorFixtureService extends App\Services\ProjectCloudService {
    public function access(array $license) { return ['upload'=>!empty($license['id']),'download'=>true,'notice'=>'','mode'=>'test','quota'=>1000000]; }
    public function licenseAllowed(array $license) { return !empty($license['id']); }
}

function mirrorFixture($db) {
    $svc=new MirrorFixtureService($db);
    $cos=new FakeCos();
    (new ReflectionProperty(App\Services\ProjectCloudService::class,'cos'))->setValue($svc,$cos);
    $db->execute("INSERT INTO storaged_licenses(id,user_id,status) VALUES (71,17,'active'),(72,17,'active')");
    $lic=['id'=>71,'user_id'=>17];
    $other=['id'=>72,'user_id'=>17];
    $db->execute("INSERT INTO storaged_acl_shares(id,license_id,share_id,name,kind,sort) VALUES (710,71,'s1','一','project',0),(711,71,'s2','二','project',1),(712,71,'scan','三','scan',2)");
    foreach ([['s1','legacy',1],['s1','p',0],['s2','elsewhere',1]] as $v) {
        $db->execute("INSERT INTO pm_cloud_projects(license_id,share_id,project_id,name,categories_json,retain) VALUES (71,?,?,?,'[\"A\",\"B\"]',?)",[$v[0],$v[1],$v[1],$v[2]]);
    }
    $db->execute("INSERT INTO pm_cloud_projects(license_id,share_id,project_id,name,categories_json,retain) VALUES (72,'s1','p','p','[\"A\"]',1)");
    $status=$svc->storageSetShareRetain($lic,'s1',true);
    check($status['retain_shares']===['s1'] && $status['individual_projects']===['elsewhere','legacy'] && $status['retain_projects']===['elsewhere','legacy','p'],'shared + explicit policy');
    fault(fn () => $svc->storageSetRetain($lic,'p',false),'SHARE_RETAINED');
    fault(fn () => $svc->storageSetShareRetain($lic,'scan',true),'NOT_FOUND');
    fault(fn () => $svc->storageSetShareRetain($other,'s1',true),'NOT_FOUND');
    $emit=function ($pid,$name,$role='mirror',$lid=71) use ($db) {
        $op=op();
        $db->execute("INSERT INTO pm_cloud_files(license_id,op_id,role,state,share_id,project_id,category,rel_dir,name,size,sha256,object_key,part_size,ready_at)
          VALUES (?,?,?,'ready','s1',?,'A','',?,7,?,?,5242880,NOW())",[$lid,$op,$role,$pid,$name,str_repeat('f',64),'pm/test/'.$op]);
        return (int)$db->fetchOne('SELECT id FROM pm_cloud_files WHERE license_id=? AND op_id=?',[$lid,$op])['id'];
    };
    $sourceIDs=[];
    for ($i=0;$i<503;$i++) { $sourceIDs[]=$emit('p','x'.$i); }
    $staged=$emit('p','separate','staged');
    $foreign=$emit('p','foreign','mirror',72);
    $legacy=$emit('legacy','keep');
    $h=$svc->storageMirrorHead($lic,'p')['head'];
    check($h===hash('sha256',"pm-mirror-v1\np\n".implode("\n",$sourceIDs)."\n"),'known full digest');
    $first=$svc->storageMirrorPage($lic,'p',0,0);
    check(count($first['files'])===500 && $first['has_more'] && $first['upper_id']===end($sourceIDs),'bounded page');
    $late=$emit('p','added-later');
    $last=$svc->storageMirrorPage($lic,'p',$first['next_id'],$first['upper_id']);
    check(!$last['has_more'] && count($last['files'])===3 && $last['next_id']===end($sourceIDs),'upper fence');
    check($svc->storageMirrorHead($lic,'p')['head']!==$h,'concurrent mutation invalidates digest');
    fault(fn () => $svc->storageMirrorPage($lic,'p',10,0),'INVALID_INPUT');
    fault(fn () => $svc->storageMirrorHead(['id'=>0],'p'),'CLOUD_READONLY');
    $src=$first['files'][0];
    $key=$db->fetchOne('SELECT object_key FROM pm_cloud_files WHERE id=?',[$src['file_id']])['object_key'];
    $cos->objects[$key]=7;
    $move=['project_id'=>'p','share_id'=>'s1','source'=>$src,'name'=>'moved','rel_dir'=>'sub','category'=>'B'];
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['rel_dir'=>'../outside'])),'INVALID_INPUT');
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['category'=>'absent'])),'NOT_FOUND');
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['project_id'=>'legacy'])),'MIRROR_CHANGED');
    fault(fn () => $svc->storageMirrorMove($other,array_replace($move,['category'=>'A'])),'MIRROR_CHANGED');
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['source'=>array_replace($src,['size'=>8])])),'MIRROR_CHANGED');
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['category'=>'A','rel_dir'=>'','name'=>'x1'])),'MIRROR_CONFLICT');
    fault(fn () => $svc->storageMirrorMove($lic,array_replace($move,['category'=>'A','rel_dir'=>'','name'=>'separate'])),'MIRROR_CONFLICT');
    $before=$svc->storageMirrorHead($lic,'p')['head'];
    $moved=$svc->storageMirrorMove($lic,$move)['file'];
    check($moved['file_id']>$late && $moved['rel_dir']==='sub' && $moved['name']==='moved','fresh ID after move');
    check($svc->storageMirrorMove($lic,$move)['file']===$moved,'idempotent lost reply');
    check($svc->storageMirrorHead($lic,'p')['head']!==$before,'move invalidates head');
    fault(fn () => $svc->storageMirrorDropPage($lic,'p',[$sourceIDs[1],$foreign]),'MIRROR_CHANGED');
    fault(fn () => $svc->storageMirrorDropPage($lic,'p',[$staged]),'MIRROR_CHANGED');
    fault(fn () => $svc->storageMirrorDropPage($lic,'p',array_fill(0,501,1)),'INVALID_INPUT');
    fault(fn () => $svc->storageMirrorDropPage($lic,'p',[$late,$late]),'INVALID_INPUT');
    $svc->storageMirrorDropPage($lic,'p',[$src['file_id'],$sourceIDs[1]]);
    $svc->storageMirrorDropPage($lic,'p',[$src['file_id'],$sourceIDs[1]]);
    $svc->gc(71,30);
    $m=$db->fetchOne('SELECT object_key,state FROM pm_cloud_files WHERE id=?',[$moved['file_id']]);
    check($m['object_key']===$key && $m['state']==='ready' && isset($cos->objects[$key]),'stale deletion preserves transferred COS object');
    $req=['manifest_protocol'=>1,'share_id'=>'s1','project_id'=>'p','category'=>'A','rel_dir'=>'','name'=>'fast','size'=>13,'sha256'=>sha(),'op_id'=>op()];
    $plan=$svc->storageMirrorInit($lic,$req);
    $rec=$db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id=?',[$plan['file_id']]);
    $cos->putPart($rec['cos_upload_id'],1,13);
    $done=$svc->storageMirrorComplete($lic,$plan['file_id']);
    check($done['state']==='ready' && $done['file_id']===$plan['file_id'],'CS .57 quota reservation init -> complete');
    check((int)$db->fetchOne('SELECT byte_ceiling FROM pm_cloud_mirror_quota WHERE license_id=71')['byte_ceiling']>0,'reservation checkpoint advanced');
    fault(fn () => $svc->storageMirrorInit($lic,array_replace($req,['op_id'=>op(),'size'=>1000000])),'QUOTA_EXCEEDED');
    $rootReq=array_replace($req,['project_root_files'=>true,'category'=>'','rel_dir'=>'','name'=>'根文件.pdf','op_id'=>op()]);
    $rootUpload=function($r) use ($svc,$db,$cos,$lic) {
        $plan=$svc->storageMirrorInit($lic,$r);
        $rec=$db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id=?',[$plan['file_id']]);
        $cos->putPart($rec['cos_upload_id'],1,13);
        $done=$svc->storageMirrorComplete($lic,$plan['file_id']);
        return $done['file_id'];
    };
    $rootID=$rootUpload($rootReq);
    $childID=$rootUpload(array_replace($rootReq,['op_id'=>op(),'rel_dir'=>'临时资料/组甲','name'=>'设计.pdf']));
    $child2=$rootUpload(array_replace($rootReq,['op_id'=>op(),'rel_dir'=>'临时资料/组乙','name'=>'设计.pdf']));
    foreach ([['_系统/config','token.txt'],['extra/_根','sample'],['','操作记录.txt'],['folder','.xt-project-copy-0123456789abcdef.part'],['A','注册分类.txt']] as [$rel,$name]) {
        fault(fn () => $svc->storageMirrorInit($lic,array_replace($rootReq,['op_id'=>op(),'rel_dir'=>$rel,'name'=>$name])),
              $rel==='A'?'MIRROR_CHANGED':'INVALID_INPUT');
    }
    $oldReq=$rootReq; unset($oldReq['project_root_files']);
    fault(fn()=>$svc->storageMirrorInit($lic,array_replace($oldReq,['op_id'=>op()])),'INVALID_INPUT');
    fault(fn()=>$svc->storageMirrorInit($lic,array_replace($rootReq,['rel_dir'=>'another'])),'MIRROR_CHANGED');
    $oldHead=$svc->storageMirrorHead($lic,'p');
    $newHead=$svc->storageMirrorHead($lic,'p',true);
    check($newHead['project_root_files'] && !$oldHead['project_root_files'] && $oldHead['head']!==$newHead['head'],'legacy manifest excludes roots');
    check(!in_array($rootID,array_column($svc->storageMirrorList($lic,'p'),'file_id'),true),'legacy list excludes roots');
    fault(fn()=>$svc->storageMirrorDropPage($lic,'p',[$rootID]),'MIRROR_CHANGED');
    $svc->storageMirrorDrop($lic,[$rootID]);
    check($db->fetchOne('SELECT state FROM pm_cloud_files WHERE id=?',[$rootID])['state']==='ready','legacy cleanup protects root copy');
    $reader=['license'=>$lic,'perms'=>['s1'=>['download'=>true]],'device'=>['device_id'=>'d'],'user'=>['id'=>18]];
    $writer=array_replace($reader,['perms'=>['s1'=>['upload'=>true]]]);
    $noAccess=array_replace($reader,['perms'=>['s2'=>['download'=>true]]]);
    $query=['kind'=>'project','share_id'=>'s1','project_id'=>'p','category'=>'项目根目录 / 未分类文件','rel_dir'=>''];
    check($svc->webList($reader,$query)['dirs']===['临时资料'],'unknown directories available directly under root');
    check(array_column($svc->clientList($reader,$query)['files'],'id')===[$rootID],'desktop root lists files');
    $hits=$svc->webList($reader,$query+['query'=>'设计','limit'=>1,'offset'=>0]);
    check($hits['has_more'] && count($hits['files'])===1 && strpos($hits['files'][0]['path'],'临时资料/组')===0,'search result has full relative path');
    $second=$svc->webList($reader,$query+['query'=>'设计','limit'=>1,'offset'=>1]);
    check(!$second['has_more'] && $second['files'][0]['id']!==$hits['files'][0]['id'],'search pagination preserves duplicate basenames');
    fault(fn()=>$svc->clientList($writer,$query),'FORBIDDEN');
    fault(fn()=>$svc->webList($noAccess,$query+['query'=>'设计']),'FORBIDDEN');
    fault(fn()=>$svc->clientDownloadRow($writer,$childID),'FORBIDDEN');
    fault(fn()=>$svc->webFileRow($noAccess,'project',$childID),'FORBIDDEN');
    check((int)$svc->webFileRow($reader,'project',$childID)['id']===$childID,'authorized web read by ID');
    $oldcat=$svc->storageMirrorPage($lic,'p',0,0)['files'][0];
    $db->execute("UPDATE pm_cloud_projects SET categories_json='[\"B\"]' WHERE license_id=71 AND project_id='p'");
    $demote=['share_id'=>'s1','project_id'=>'p','project_root_files'=>true,'category'=>'','rel_dir'=>'A','name'=>$oldcat['name'],'source'=>$oldcat];
    $demoted=$svc->storageMirrorMove($lic,$demote)['file'];
    check($demoted['category']==='' && $demoted['file_id']!==$oldcat['file_id'],'unregister category -> same physical path');
    $db->execute("UPDATE pm_cloud_projects SET categories_json='[\"A\",\"B\"]' WHERE license_id=71 AND project_id='p'");
    $promoted=$svc->storageMirrorMove($lic,array_replace($demote,['category'=>'A','rel_dir'=>'','source'=>$demoted]))['file'];
    check($promoted['category']==='A' && $promoted['size']===$demoted['size'],'register category -> same physical path');
    $syncProjects=[];
    foreach ([['legacy','s2'],['p','s1'],['elsewhere','s2'],['new','s1']] as $p) {
        $syncProjects[]=['share_id'=>$p[1],'project_id'=>$p[0],'name'=>$p[0],'categories'=>['A','B']];
    }
    $svc->storageSync($lic,$syncProjects);
    $l=$db->fetchOne('SELECT share_id,state FROM pm_cloud_files WHERE id=?',[$legacy]);
    check($l['share_id']==='s2' && $l['state']==='ready','moving legacy project keeps mirror bytes in new share');
    $base=['license'=>$lic,'device'=>['device_id'=>'fixture']];
    fault(fn () => $svc->clientDownloadRow($base+['perms'=>['s1'=>['download'=>true]]],$legacy),'FORBIDDEN');
    $dl=$svc->clientDownloadRow($base+['perms'=>['s2'=>['download'=>true]]],$legacy);
    check((int)$dl['id']===$legacy && $dl['share_id']==='s2','old ID downloads only under current share permission');
    $atStart=['share_id'=>'s2','project_id'=>'legacy','project_root_files'=>true,'manifest_protocol'=>1,'category'=>'A','rel_dir'=>'','name'=>'keep','op_id'=>op(),'sha256'=>sha(),'size'=>13];
    $plan=$svc->storageMirrorInit($lic,$atStart);
    $upload=$db->fetchOne('SELECT cos_upload_id FROM pm_cloud_files WHERE id=?',[$plan['file_id']]);
    $cos->putPart($upload['cos_upload_id'],1,13);
    $cos->onComplete=function() use ($svc,$lic,$syncProjects) {
        foreach ($syncProjects as &$p) { if ($p['project_id']==='legacy') { $p['share_id']='s1'; } }
        unset($p);
        $svc->storageSync($lic,$syncProjects);
    };
    $svc->storageMirrorComplete($lic,$plan['file_id']);
    $latest=$db->fetchOne('SELECT share_id,state FROM pm_cloud_files WHERE id=?',[$plan['file_id']]);
    check($latest['share_id']==='s1' && $latest['state']==='ready','upload follows project move during multipart');
    check($db->fetchOne('SELECT state FROM pm_cloud_files WHERE id=?',[$legacy])['state']==='deleting','retire old row in the new share');
    $st=$svc->storageSetRetain($lic,'',null);
    check(in_array('new',$st['retain_projects'],true) && !in_array('new',$st['individual_projects'],true),'new member inherits');
    $off=$svc->storageSetShareRetain($lic,'s1',false);
    check($off['retain_shares']===[] && $off['retain_projects']===['elsewhere','legacy'],'disable only inheritance');
    check($db->fetchOne('SELECT state FROM pm_cloud_files WHERE id=?',[$staged])['state']==='ready','never clean staged');
    check($db->fetchOne('SELECT state FROM pm_cloud_files WHERE id=?',[$foreign])['state']==='ready','other tenant remains ready');
    fault(fn () => $svc->storageMirrorHead($lic,'p'),'MIRROR_OFF');
    $db->execute("INSERT INTO pm_cloud_projects(license_id,share_id,project_id,name,categories_json,retain) VALUES (71,'s1','many','many','[]',1)");
    $db->beginTransaction();
    try {
        $insert=$db->getPdo()->prepare("INSERT INTO pm_cloud_files(license_id,op_id,role,state,share_id,project_id,category,rel_dir,name,size,sha256,object_key,part_size) VALUES (71,?,'mirror','ready','s1','many','','',?,0,?,'fixture',1)");
        for ($i=0;$i<5105;$i++) { $insert->execute([op(),sprintf('%05d.txt',$i),str_repeat('f',64)]); }
        $db->commit();
    } catch (Throwable $e) { $db->rollBack(); throw $e; }
    $deep=$svc->webList($reader,array_replace($query,['project_id'=>'many','limit'=>200,'offset'=>5000]));
    check(!$deep['has_more'] && count($deep['files'])===105 && $deep['files'][104]['name']==='05104.txt','root browse past row 5000');
    $match=$svc->webList($reader,array_replace($query,['project_id'=>'many','query'=>'05104','limit'=>200]));
    check(count($match['files'])===1 && $match['files'][0]['name']==='05104.txt','search past row 5000');

}
mirrorFixture(new CloudTestDb());
echo "project_mirror_manifest_test OK\n";
