<?php
namespace App\Services;

/** 仅缓存 LuCI 静态资源原始响应；读取缓存前仍校验设备和临时访问凭据。 */
class RouterResourceCache {
    const TTL=300;
    private $root;
    private $clock;
    public function __construct($root=null,$clock=null){$this->root=$root?:sys_get_temp_dir().'/kjrouter-resource-cache-v1';$this->clock=$clock?:static function(){return time();};}
    private function file($routerId,$version,$target){return $this->root.'/'.hash('sha256',(int)$routerId.'|'.$version.'|'.$target).'.json';}
    public function get($routerId,$version,$target){
        if(!str_starts_with($target,'/luci-static/')){return null;}
        $path=$this->file($routerId,$version,$target);
        if(is_link($path)||!is_file($path)||filemtime($path)<($this->clock)()-self::TTL){return null;}
        $r=json_decode((string)@file_get_contents($path),true);
        return is_array($r)&&$this->cacheable($r)?$r:null;
    }
    private function cacheable($r){
        return ($r['status']??0)===200&&empty($r['cookies'])&&empty($r['location'])&&is_string($r['body']??null)&&strlen($r['body'])<=2800000&&
            is_string($r['content_type']??null)&&preg_match('#^(?:text/(?:css|javascript)|application/(?:javascript|x-javascript|font-woff|vnd\.ms-fontobject|octet-stream)|image/[a-z0-9.+-]+|font/[a-z0-9.+-]+)(?:\s*;|$)#i',$r['content_type']);
    }
    public function put($routerId,$version,$target,$response){
        if(!str_starts_with($target,'/luci-static/')||!$this->cacheable($response)){return;}
        if(is_link($this->root)){return;}
        if(!is_dir($this->root)&&!@mkdir($this->root,0700,true)&&!is_dir($this->root)){return;}
        $file=$this->file($routerId,$version,$target);$old=umask(0077);
        try{$temp=@tempnam($this->root,'.resource-');if(!$temp){return;}if(@file_put_contents($temp,json_encode($response))===false){@unlink($temp);return;}@chmod($temp,0600);@rename($temp,$file);}
        finally{umask($old);}
        $files=glob($this->root.'/*.json')?:[];
        if(count($files)>128){usort($files,static function($a,$b){return filemtime($a)<=>filemtime($b);});foreach(array_slice($files,0,count($files)-128) as $oldFile){@unlink($oldFile);}}
    }
}
