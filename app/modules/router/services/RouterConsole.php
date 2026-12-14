<?php
namespace App\Services;

/** LuCI 资源地址转换；资源路由不带文件后缀，避免被 Nginx 静态文件 location 截获。 */
class RouterConsole {
    public static function validPath($path){
        $decoded=rawurldecode(rawurldecode($path));
        return is_string($path)&&!str_contains($decoded,'..')&&!str_contains($decoded,'\\')&&!preg_match('/[\x00-\x20]/',$decoded)&&
            preg_match('#^/(cgi-bin/luci(?:/|$)|luci-static/|ubus/?$)#',$path);
    }
    public static function assetUrl($url,$prefix,$originPath=''){
        if(str_starts_with($url,$prefix.'/')){$url=substr($url,strlen($prefix));}
        if(preg_match('#^(?:https?:)?//#i',$url)||preg_match('#^(?:data:|blob:|javascript:|\#)#i',$url)){return $url;}
        $fragment='';$at=strpos($url,'#');if($at!==false){$fragment=substr($url,$at);$url=substr($url,0,$at);}
        $query='';$at=strpos($url,'?');if($at!==false){$query=substr($url,$at);$url=substr($url,0,$at);}
        if($url===''||$url[0]!=='/'){
            if(!str_starts_with($originPath,'/luci-static/')){return $url.$query.$fragment;}
            $url=dirname($originPath).'/'.$url;
        }
        $segments=[];foreach(explode('/',$url) as $part){if($part===''||$part==='.'){continue;}if($part==='..'){array_pop($segments);}else{$segments[]=$part;}}
        $url='/'.implode('/',$segments);
        if(!str_starts_with($url,'/luci-static/')||!self::validPath($url)){return $url.$query.$fragment;}
        $grant=basename($prefix);
        return '/router-resource/'.$grant.'/'.rtrim(strtr(base64_encode($url),'+/','-_'),'=').$query.$fragment;
    }
    /**
     * PHP 已把 multipart 请求体解析进 $_POST/$_FILES，php://input 为空；按解析结果重新拼一份转给路由器。
     * 只用于带文件的表单（页面脚本会把其余表单改成普通编码），PHP 会把字段名里的点改成下划线，同名字段只留最后一个。
     */
    public static function multipartBody($post,$files){
        $boundary='----KJRouter'.bin2hex(random_bytes(12));$body='';
        $fields=[];
        $walk=static function($name,$value)use(&$walk,&$fields){
            if(is_array($value)){foreach($value as $key=>$item){$walk($name.'['.(is_int($key)?'':$key).']',$item);}return;}
            $fields[]=[$name,(string)$value];
        };
        foreach($post as $name=>$value){$walk((string)$name,$value);}
        foreach($fields as [$name,$value]){
            $body.='--'.$boundary."\r\n".'Content-Disposition: form-data; name="'.addcslashes($name,"\"\r\n").'"'."\r\n\r\n".$value."\r\n";
        }
        foreach($files as $name=>$file){
            if(is_array($file['tmp_name']??null)){continue;}
            $data=($file['error']??UPLOAD_ERR_NO_FILE)===UPLOAD_ERR_OK&&is_uploaded_file($file['tmp_name'])?file_get_contents($file['tmp_name']):'';
            $type=preg_match('#^[\w.+-]+/[\w.+-]+$#',(string)($file['type']??''))?$file['type']:'application/octet-stream';
            $body.='--'.$boundary."\r\n".'Content-Disposition: form-data; name="'.addcslashes((string)$name,"\"\r\n").'"; filename="'.addcslashes((string)($file['name']??''),"\"\r\n").'"'."\r\n".'Content-Type: '.$type."\r\n\r\n".$data."\r\n";
        }
        return [$body.'--'.$boundary."--\r\n",'multipart/form-data; boundary='.$boundary];
    }
    public static function rewrite($data,$type,$prefix,$path){
        if(!preg_match('#(?:text/|javascript|json|svg\+xml)#i',$type)){return $data;}
        // Prefix LuCI entrypoints and resource base directories embedded in JS configuration.
        $data=preg_replace('#(?<![A-Za-z0-9/_-])/(cgi-bin/|luci-static/|ubus\b)#',$prefix.'/$1',$data);
        $escaped=str_replace('/','\\/',$prefix);
        $data=str_replace(['\\/cgi-bin\\/','\\/luci-static\\/'],[$escaped.'\\/cgi-bin\\/',$escaped.'\\/luci-static\\/'],$data);
        // Literal assets (HTML attributes, inline styles, JS strings) use the extension-free route.
        $pattern='#'.preg_quote($prefix,'#').'/luci-static/[^\s"\'<>`{}(),;\\\\]+#';
        $data=preg_replace_callback($pattern,static function($m)use($prefix){
            $asset=$m[0];$plain=parse_url($asset,PHP_URL_PATH);
            if(!preg_match('/\.[a-zA-Z0-9]{1,8}$/',$plain??'')){return $asset;}
            return self::assetUrl($asset,$prefix);
        },$data);
        if(stripos($type,'text/css')!==false){
            $data=preg_replace_callback('#url\(\s*(["\']?)([^)"\']+)\1\s*\)#i',static function($m)use($prefix,$path){return 'url('.$m[1].self::assetUrl(trim($m[2]),$prefix,$path).$m[1].')';},$data);
            $data=preg_replace_callback('#(@import\s+)(["\'])([^"\']+)\2#i',static function($m)use($prefix,$path){return $m[1].$m[2].self::assetUrl($m[3],$prefix,$path).$m[2];},$data);
        }
        if(stripos($type,'text/html')!==false){
            $script=file_get_contents(dirname(APP_DIR).'/public/js/router-console.js');
            $script.="\n".file_get_contents(dirname(APP_DIR).'/public/js/router-websocket.js');
            $tag='<script data-router-prefix="'.htmlspecialchars($prefix,ENT_QUOTES,'UTF-8').'">'.$script.'</script>';
            if(preg_match('/<head\b[^>]*>/i',$data)){$data=preg_replace_callback('/<head\b[^>]*>/i',static function($m)use($tag){return $m[0].$tag;},$data,1);}
            else{$data=$tag.$data;}
        }
        return $data;
    }
}
