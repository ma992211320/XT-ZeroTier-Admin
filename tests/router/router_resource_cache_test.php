<?php
require dirname(__DIR__, 2).'/app/modules/router/services/RouterResourceCache.php';
use App\Services\RouterResourceCache;
$root=sys_get_temp_dir().'/router-cache-test-'.bin2hex(random_bytes(6));$now=time();$cache=new RouterResourceCache($root,static function()use(&$now){return $now;});
function cacheAssert($ok,$message){if(!$ok){throw new RuntimeException($message);}}
try{
 $target='/luci-static/argon/cascade.css?v=1';$reply=['status'=>200,'body'=>base64_encode('body{color:red}'),'content_type'=>'text/css; charset=utf-8','cookies'=>[],'location'=>''];
 cacheAssert($cache->get(1,'beta4',$target)===null,'empty cache hit');$cache->put(1,'beta4',$target,$reply);
 cacheAssert($cache->get(1,'beta4',$target)===$reply,'asset response changed');
 cacheAssert($cache->get(2,'beta4',$target)===null&&$cache->get(1,'beta5',$target)===null&&$cache->get(1,'beta4',$target.'2')===null,'cache device/version/query isolation failed');
 foreach(glob($root.'/*.json') as $path){cacheAssert((fileperms($path)&0777)===0600,'cache file permission wrong');}
 $now+=301;cacheAssert($cache->get(1,'beta4',$target)===null,'expired resource served');$now-=301;
 $private=$reply;$private['cookies']=['sysauth=secret'];$cache->put(1,'beta4',$target.'private',$private);cacheAssert($cache->get(1,'beta4',$target.'private')===null,'authenticated response cached');
 $html=$reply;$html['content_type']='text/html';$cache->put(1,'beta4',$target.'html',$html);cacheAssert($cache->get(1,'beta4',$target.'html')===null,'HTML page cached');
 $error=$reply;$error['status']=404;$cache->put(1,'beta4',$target.'404',$error);cacheAssert($cache->get(1,'beta4',$target.'404')===null,'error response cached');
 $cache->put(1,'beta4','/cgi-bin/luci/admin/wizard',$reply);cacheAssert($cache->get(1,'beta4','/cgi-bin/luci/admin/wizard')===null,'dynamic console endpoint cached');
 echo "PASS: static cache hits, router/version/query isolation, expiry, private permissions and rejection of cookies, HTML, errors and dynamic requests\n";
}finally{foreach(glob($root.'/*')?:[] as $p){unlink($p);}@rmdir($root);}
