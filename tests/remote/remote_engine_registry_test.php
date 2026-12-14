<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteEngineRegistry.php';
use App\Helpers\RemoteEngineRegistry;
$file=tempnam(sys_get_temp_dir(),'xt-registry-');
try {
 $db=new PDO('sqlite:'.$file);$db->exec('CREATE TABLE peer(id TEXT,pk BLOB)');
 $q=$db->prepare('INSERT INTO peer(id,pk) VALUES(?,?)');$q->execute(['123456',str_repeat('k',32)]);
 $r=new RemoteEngineRegistry($file);
 if($r->publicKey('123456')!==base64_encode(str_repeat('k',32)))throw new LogicException('key mismatch');
 foreach(['999999','bad'] as $id){$denied=false;try{$r->publicKey($id);}catch(RuntimeException|InvalidArgumentException $e){$denied=true;}if(!$denied)throw new LogicException('invalid identity accepted');}
 $q->execute(['123456',str_repeat('x',32)]);
 $denied=false;try{$r->publicKey('123456');}catch(RuntimeException $e){$denied=true;}if(!$denied)throw new LogicException('duplicate identity accepted');
 echo "PASS: registered key, missing/invalid IDs, ambiguous identity rejection\n";
}finally{unset($r,$db);unlink($file);}
