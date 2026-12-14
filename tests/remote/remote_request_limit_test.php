<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteRequestLimit.php';
use App\Helpers\RemoteRequestLimit;
$dir=sys_get_temp_dir().'/xt-rate-'.bin2hex(random_bytes(8));
try{
 for($i=0;$i<3;$i++){if(!RemoteRequestLimit::allow($dir,'user7',3,60,100))throw new LogicException('premature throttle');}
 if(RemoteRequestLimit::allow($dir,'user7',3,60,101))throw new LogicException('limit bypass');
 if(!RemoteRequestLimit::allow($dir,'user8',3,60,101))throw new LogicException('account interference');
 if(!RemoteRequestLimit::allow($dir,'user7',3,60,160))throw new LogicException('window not expired');
 file_put_contents($dir.'/'.hash('sha256','user7').'.json','broken');
 if(RemoteRequestLimit::allow($dir,'user7',3,60,161))throw new LogicException('corrupt state fails open');
 echo "PASS: limit, subject isolation, expiry, corrupt-state rejection\n";
}finally{foreach(glob($dir.'/*')?:[] as $file)unlink($file);if(is_dir($dir))rmdir($dir);}
