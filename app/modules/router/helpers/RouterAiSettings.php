<?php
namespace App\Helpers;
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';

/** DeepSeek credentials stay encrypted on the website, never in a router response. */
class RouterAiSettings {
    private $db;
    private $keyFile;
    public function __construct($db,$keyFile=null){$this->db=$db;$this->keyFile=$keyFile?:CONFIG_DIR.'/router-ai-key.php';}
    private function stored(){
        $data=json_decode(ServerEnroll::getSetting($this->db,'router_ai','{}'),true);
        return array_merge(['enabled'=>false,'auto_repair'=>false,'model'=>'deepseek-flash','daily_limit'=>6,'ciphertext'=>''],is_array($data)?$data:[]);
    }
    public function publicConfig(){
        $s=$this->stored();$s['key_configured']=$s['ciphertext']!=='';unset($s['ciphertext']);return $s;
    }
    private function key(){
        if(!is_file($this->keyFile)){
            $f=@fopen($this->keyFile,'x');
            if($f){@chmod($this->keyFile,0600);try{$text="<?php\nreturn '".bin2hex(random_bytes(32))."';\n";if(fwrite($f,$text)!==strlen($text)){throw new \RuntimeException('保存 AI 加密密钥失败');}}finally{fclose($f);}}
        }
        $text=@file_get_contents($this->keyFile);
        if(!is_string($text)||!preg_match("/\\A<\\?php\\nreturn '([a-f0-9]{64})';\\n\\z/",$text,$m)){throw new \RuntimeException('AI 加密密钥不可用');}
        return hex2bin($m[1]);
    }
    public function save(array $body){
        $s=$this->stored();$model=$body['model']??'deepseek-flash';
        if(!in_array($model,['deepseek-flash','deepseek-v4-pro'],true)){throw new \InvalidArgumentException('请选择支持的 DeepSeek 模型');}
        $limit=filter_var($body['daily_limit']??6,FILTER_VALIDATE_INT,['options'=>['min_range'=>1,'max_range'=>24]]);
        if($limit===false){throw new \InvalidArgumentException('每台每日调用上限须为 1 至 24');}
        $cipher=$s['ciphertext'];if(!empty($body['clear_key'])){$cipher='';}
        $plain=$body['api_key']??'';
        if(!is_string($plain)||strlen($plain)>512||($plain!==''&&!preg_match('/\A[A-Za-z0-9_.-]{16,512}\z/D',$plain))){throw new \InvalidArgumentException('API Key 格式不正确');}
        if($plain!==''){$nonce=random_bytes(SODIUM_CRYPTO_SECRETBOX_NONCEBYTES);$cipher=base64_encode($nonce.sodium_crypto_secretbox($plain,$nonce,$this->key()));}
        $enabled=($body['enabled']??'')==='1';
        if($enabled&&$cipher===''){throw new \InvalidArgumentException('启用前请填写 DeepSeek API Key');}
        $s=['enabled'=>$enabled,'auto_repair'=>($body['auto_repair']??'')==='1','model'=>$model,'daily_limit'=>$limit,'ciphertext'=>$cipher];
        ServerEnroll::saveSetting($this->db,'router_ai',json_encode($s,JSON_THROW_ON_ERROR));return $this->publicConfig();
    }
    public function runtimeConfig(){
        $s=$this->stored();if(!$s['enabled']){return null;}
        $raw=base64_decode($s['ciphertext'],true);
        if($raw===false||strlen($raw)<=SODIUM_CRYPTO_SECRETBOX_NONCEBYTES){throw new \RuntimeException('请重新保存 DeepSeek API Key');}
        $plain=sodium_crypto_secretbox_open(substr($raw,SODIUM_CRYPTO_SECRETBOX_NONCEBYTES),substr($raw,0,SODIUM_CRYPTO_SECRETBOX_NONCEBYTES),$this->key());
        if($plain===false){throw new \RuntimeException('请重新保存 DeepSeek API Key');}
        unset($s['ciphertext']);$s['api_key']=$plain;return $s;
    }
}
