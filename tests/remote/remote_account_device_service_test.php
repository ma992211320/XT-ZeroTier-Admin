<?php
require __DIR__ . '/../../app/modules/remote/services/RemoteAccountDeviceService.php';
use App\Helpers\RemoteEngineRegistry;
use App\Services\RemoteAccountDeviceService;
function mustReject($fn){$rejected=false;try{$fn();}catch(RuntimeException|InvalidArgumentException $e){$rejected=true;}if(!$rejected)throw new LogicException('unsafe enrollment accepted');}
$file=tempnam(sys_get_temp_dir(),'xt-registry-integration-');
try{
 $registry=new PDO('sqlite:'.$file);$registry->exec('CREATE TABLE peer(id TEXT,pk BLOB)');
 $pair=sodium_crypto_sign_keypair();$secret=sodium_crypto_sign_secretkey($pair);$public=sodium_crypto_sign_publickey($pair);
 $q=$registry->prepare('INSERT INTO peer(id,pk) VALUES(?,?)');$q->execute(['123456789',$public]);
 $db=new PDO('sqlite::memory:');$db->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
 $db->exec('CREATE TABLE remote_enrollment_challenges(nonce TEXT PRIMARY KEY,user_id INT,device_id TEXT,public_key TEXT,expires_at INT,consumed_at INT);
 CREATE TABLE remote_account_devices(device_id TEXT PRIMARY KEY,user_id INT,public_key TEXT,name TEXT,remark TEXT,created_at INT,updated_at INT)');
 $service=new RemoteAccountDeviceService($db,new RemoteEngineRegistry($file));$now=1800000000;
 mustReject(fn()=>$service->challenge(0,'123456789',$now));
 $c=$service->challenge(7,'123456789',$now);$sig=base64_encode(sodium_crypto_sign_detached($c['message'],$secret));
 try {
     $service->enroll(8,$c['nonce'],$sig,'PC',$now);
     throw new LogicException('cross-account enrollment accepted');
 } catch (App\Helpers\RemoteEnrollmentDenied $e) {
     // The controller maps a rejected proof to 403 rather than a server outage.
 }
 if($c['account_id']!==7 || $c['device_id']!=='123456789')throw new LogicException('challenge identity missing');
 $q=$registry->prepare('UPDATE peer SET pk=? WHERE id=?');$q->execute([str_repeat('x',32),'123456789']);
 mustReject(fn()=>$service->enroll(7,$c['nonce'],$sig,'PC',$now));
 $q->execute([$public,'123456789']);
 $service->enroll(7,$c['nonce'],$sig,'PC',$now);
 mustReject(fn()=>$service->enroll(7,$c['nonce'],$sig,'PC',$now));
 if(count($service->devices(7))!==1 || $service->devices(8)!==[])throw new LogicException('account isolation failed');
 if($service->devices(7)[0]['identity']!=='verified')throw new LogicException('verified identity lost');
 if($service->devices(7)[0]['verified_device_key']!==base64_encode($public))throw new LogicException('verified peer key missing');
 $q->execute([str_repeat('x',32),'123456789']);
 if($service->devices(7)[0]['identity']!=='changed')throw new LogicException('reassigned ID trusted');
 if(isset($service->devices(7)[0]['verified_device_key']))throw new LogicException('reassigned peer got credential identity');
 // A same-account upgrade must prove its new registry key before replacing a binding.
 $nextPair=sodium_crypto_sign_keypair();$nextSecret=sodium_crypto_sign_secretkey($nextPair);$nextPublic=sodium_crypto_sign_publickey($nextPair);
 $q->execute([$nextPublic,'123456789']);
 $renew=$service->challenge(7,'123456789',$now);
 $oldSignature=base64_encode(sodium_crypto_sign_detached($renew['message'],$secret));
 mustReject(fn()=>$service->enroll(7,$renew['nonce'],$oldSignature,'Upgraded',$now));
 $newSignature=base64_encode(sodium_crypto_sign_detached($renew['message'],$nextSecret));
 $service->enroll(7,$renew['nonce'],$newSignature,'Upgraded',$now);
 $device=$service->devices(7)[0];
 if($device['identity']!=='verified' || $device['verified_device_key']!==base64_encode($nextPublic) || count($service->devices(7))!==1)throw new LogicException('same-account rebind did not replace the old identity');
 mustReject(fn()=>$service->enroll(7,$renew['nonce'],$newSignature,'Replay',$now));
 $foreign=$service->challenge(8,'123456789',$now);
 $foreignSignature=base64_encode(sodium_crypto_sign_detached($foreign['message'],$nextSecret));
 mustReject(fn()=>$service->enroll(8,$foreign['nonce'],$foreignSignature,'Takeover',$now));
 if($service->devices(8)!==[] || $service->devices(7)[0]['name']!=='Upgraded')throw new LogicException('cross-account rebind changed ownership');
 // Remarks: owner only, validated, cleared by an empty string, and preserved across reenrollment.
 if($service->devices(7)[0]['remark']!=='')throw new LogicException('fresh device has a remark');
 $renamed=$service->rename(7,'123456789','财务室电脑',$now+1);
 if($renamed!==['device_id'=>'123456789','remark'=>'财务室电脑'] || $service->devices(7)[0]['remark']!=='财务室电脑')throw new LogicException('owner remark not stored');
 if($service->devices(7)[0]['name']!=='Upgraded')throw new LogicException('remark replaced the hostname');
 try{$service->rename(8,'123456789','别人的',$now+1);throw new LogicException('foreign remark accepted');}catch(App\Helpers\RemoteDeviceNotOwned $e){}
 mustReject(fn()=>$service->rename(7,'999999999','没有这台',$now+1));
 mustReject(fn()=>$service->rename(7,'123456789',str_repeat('长',54),$now+1));
 mustReject(fn()=>$service->rename(7,'123456789',"bad\x01name",$now+1));
 mustReject(fn()=>$service->rename(0,'123456789','x',$now+1));
 if($service->devices(7)[0]['remark']!=='财务室电脑')throw new LogicException('rejected remark changed the stored value');
 $again=$service->challenge(7,'123456789',$now);
 $service->enroll(7,$again['nonce'],base64_encode(sodium_crypto_sign_detached($again['message'],$nextSecret)),'Hostname-Changed',$now+2);
 $device=$service->devices(7)[0];
 if($device['name']!=='Hostname-Changed' || $device['remark']!=='财务室电脑')throw new LogicException('reenrollment dropped the remark');
 $service->rename(7,'123456789','  ',$now+3);
 if($service->devices(7)[0]['remark']!=='')throw new LogicException('blank remark did not clear');
 $registry->exec('DELETE FROM peer');
 if($service->devices(7)[0]['identity']!=='unknown')throw new LogicException('missing registry record trusted');
 if(isset($service->devices(7)[0]['verified_device_key']))throw new LogicException('unknown peer got credential identity');
 echo "PASS: registry -> challenge -> signed enrollment -> account list; unproven identity rejected, signed same-account rebind, cross-account isolation and replay rejection, owner-only remarks kept across reenrollment\n";
}finally{unset($service,$registry);unlink($file);}
