<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteDeviceEnrollment.php';
use App\Helpers\RemoteDeviceEnrollment;
use App\Helpers\RemoteEnrollmentChallenge;
function enrollCheck($v,$m){if(!$v)throw new RuntimeException($m);}
$db=new PDO('sqlite::memory:');$db->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
$db->exec('CREATE TABLE remote_enrollment_challenges(nonce TEXT PRIMARY KEY,user_id INT,device_id TEXT,public_key TEXT,expires_at INT,consumed_at INT);
CREATE TABLE remote_account_devices(device_id TEXT PRIMARY KEY,user_id INT,public_key TEXT,name TEXT,remark TEXT,created_at INT,updated_at INT)');
$pair=sodium_crypto_sign_keypair();$key=base64_encode(sodium_crypto_sign_publickey($pair));$now=1800000000;
$challenge=new RemoteEnrollmentChallenge($db);$service=new RemoteDeviceEnrollment($db);
function proof($user){global $challenge,$pair,$key,$now;$c=$challenge->issue($user,'123456789',$key,$now);return [$c['nonce'],base64_encode(sodium_crypto_sign_detached($c['message'],sodium_crypto_sign_secretkey($pair)))];}
[$nonce,$sig]=proof(7);$service->enroll(7,$nonce,$sig,$key,'Office',$now);
enrollCheck(count($service->devices(7))===1,'owner list');enrollCheck($service->devices(8)===[],'cross account listing');
[$nonce,$sig]=proof(8);
try{$service->enroll(8,$nonce,$sig,$key,'Stolen',$now);throw new LogicException('ownership stolen');}catch(RuntimeException $e){}
enrollCheck($db->query("SELECT consumed_at FROM remote_enrollment_challenges WHERE nonce='$nonce'")->fetchColumn()===null,'failed binding consumed proof');
enrollCheck($service->devices(7)[0]['name']==='Office','existing device changed');
[$nonce,$sig]=proof(7);$service->enroll(7,$nonce,$sig,$key,'Renamed',$now);
enrollCheck(count($service->devices(7))===1 && $service->devices(7)[0]['name']==='Renamed','same owner reenrollment');
// Remark ordering: a remarked device sorts by its remark, an unremarked one by hostname.
$q=$db->prepare('INSERT INTO remote_account_devices(device_id,user_id,public_key,name,created_at,updated_at) VALUES(?,?,?,?,?,?)');
$q->execute(['223456789',7,$key,'Alpha',$now,$now]);
enrollCheck(array_column($service->devices(7),'device_id')===['223456789','123456789'],'hostname ordering');
$service->rename(7,'123456789','A 前台',$now);
enrollCheck(array_column($service->devices(7),'device_id')===['123456789','223456789'],'remark ordering');
enrollCheck($service->devices(7)[1]['remark']==='','missing remark not normalized to empty string');
echo "PASS: owner-scoped list, cross-account takeover rejection, rollback, reenrollment, remark ordering\n";
