<?php
namespace App\Helpers;
require_once __DIR__.'/ServerEnroll.php';

/** 邮件配置：授权码加密存储，模板只接收公开字段。 */
class MailSettings {
    const KEY='smtp_service';
    private $db;
    private $keyFile;
    public function __construct($db,$keyFile=null){$this->db=$db;$this->keyFile=$keyFile?:CONFIG_DIR.'/mail-key.php';}
    private function stored(){
        $s=json_decode(ServerEnroll::getSetting($this->db,self::KEY,'{}'),true);
        return array_merge(['enabled'=>false,'host'=>'','port'=>465,'security'=>'ssl','username'=>'','from_email'=>'','from_name'=>'ZeroTier 管理平台','password_ciphertext'=>''],is_array($s)?$s:[]);
    }
    public function publicConfig(){
        $s=$this->stored();$s['password_configured']=$s['password_ciphertext']!=='';unset($s['password_ciphertext']);return $s;
    }
    private function key(){
        if(!is_file($this->keyFile)){
            $f=@fopen($this->keyFile,'x');
            if($f){
                @chmod($this->keyFile,0600);
                try{if(fwrite($f,"<?php\nreturn '".bin2hex(random_bytes(32))."';\n")===false){throw new \RuntimeException('保存邮件密钥失败');}}
                finally{fclose($f);}
            }
        }
        $content=@file_get_contents($this->keyFile);
        if(!is_string($content)||!preg_match("/\\A<\\?php\\nreturn '([a-f0-9]{64})';\\n\\z/",$content,$m)){throw new \RuntimeException('邮件密钥无法读取，请检查配置目录权限');}
        return hex2bin($m[1]);
    }
    private function encrypt($plain){
        $nonce=random_bytes(SODIUM_CRYPTO_SECRETBOX_NONCEBYTES);
        return base64_encode($nonce.sodium_crypto_secretbox($plain,$nonce,$this->key()));
    }
    private function decrypt($cipher){
        $raw=base64_decode($cipher,true);
        if($raw===false||strlen($raw)<=SODIUM_CRYPTO_SECRETBOX_NONCEBYTES){throw new \RuntimeException('邮件授权码不可用，请重新保存');}
        $plain=sodium_crypto_secretbox_open(substr($raw,SODIUM_CRYPTO_SECRETBOX_NONCEBYTES),substr($raw,0,SODIUM_CRYPTO_SECRETBOX_NONCEBYTES),$this->key());
        if($plain===false){throw new \RuntimeException('邮件授权码无法解密，请重新填写并保存');}return $plain;
    }
    public static function address($address){
        $address=trim((string)$address);
        if(!filter_var($address,FILTER_VALIDATE_EMAIL)||preg_match('/[\r\n]/',$address)){throw new \InvalidArgumentException('请输入有效的邮箱地址');}return $address;
    }
    public function save(array $body){
        $s=$this->stored();$enabled=($body['enabled']??'')==='1';$host=strtolower(trim((string)($body['host']??'')));
        $port=filter_var($body['port']??'',FILTER_VALIDATE_INT,['options'=>['min_range'=>1,'max_range'=>65535]]);
        $security=(string)($body['security']??'ssl');$username=trim((string)($body['username']??''));$from=trim((string)($body['from_email']??''));$name=trim((string)($body['from_name']??''));
        if(!in_array($security,['ssl','tls'],true)){throw new \InvalidArgumentException('请选择 SSL/TLS 或 STARTTLS 加密');}
        if(!$port){throw new \InvalidArgumentException('SMTP 端口须为 1 至 65535');}
        if(($enabled||$host!=='') && (!preg_match('/\A[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?\z/D',$host)||str_contains($host,'..'))){throw new \InvalidArgumentException('SMTP 服务器请填写域名或 IPv4 地址，不要填写协议或路径');}
        if($from!==''||$enabled){$from=self::address($from);}
        if(mb_strlen($name)>60||preg_match('/[\x00-\x1f\x7f]/u',$name)||strlen($username)>254||preg_match('/[\x00-\x1f\x7f]/',$username)){throw new \InvalidArgumentException('发件名称或 SMTP 账号格式不正确');}
        $password=(string)($body['password']??'');$cipher=$s['password_ciphertext'];
        if(!empty($body['clear_password'])){$cipher='';}
        if($password!==''){
            if(strlen($password)>1024||strpbrk($password,"\r\n\0")!==false){throw new \InvalidArgumentException('SMTP 授权码格式不正确');}
            $cipher=$this->encrypt($password);
        }
        if($enabled && ($username===''||$cipher==='')){throw new \InvalidArgumentException('启用发送前请填写 SMTP 账号和密码或授权码');}
        if($enabled&&$host==='smtp.qq.com') {
            $candidate=$password!==''?$password:$this->decrypt($cipher);
            [$username,$clean]=self::qqCredentials($username,$candidate);
            if($clean!==$candidate){$cipher=$this->encrypt($clean);}
        }
        $config=['enabled'=>$enabled,'host'=>$host,'port'=>$port,'security'=>$security,'username'=>$username,'from_email'=>$from,'from_name'=>$name?:'ZeroTier 管理平台','password_ciphertext'=>$cipher];
        ServerEnroll::saveSetting($this->db,self::KEY,json_encode($config,JSON_UNESCAPED_UNICODE|JSON_THROW_ON_ERROR));
        return $this->publicConfig();
    }
    /** QQ 授权码复制时可能附带分组空格，按授权码格式整理。 */
    public static function qqCredentials($username,$password) {
        $username=trim((string)$username);
        if(!filter_var($username,FILTER_VALIDATE_EMAIL)) {throw new \InvalidArgumentException('QQ SMTP 账号必须填写完整邮箱地址，例如 mailbox@example.test，不能只填 QQ 号码');}
        $password=preg_replace('/[\s\x{200B}\x{FEFF}]+/u','',(string)$password);
        if(!is_string($password)||!preg_match('/\A[A-Za-z0-9]{16}\z/D',$password)) {throw new \InvalidArgumentException('QQ SMTP 需要该邮箱生成的 16 位授权码，请确认没有复制说明文字或邮箱登录密码');}
        return [$username,$password];
    }
    public function sendingConfig(){
        $s=$this->stored();if(!$s['enabled']){throw new \InvalidArgumentException('邮件发送尚未启用，请先保存并启用配置');}
        $s['password']=$this->decrypt($s['password_ciphertext']);
        if(strtolower($s['host'])==='smtp.qq.com'){[$s['username'],$s['password']]=self::qqCredentials($s['username'],$s['password']);}
        unset($s['password_ciphertext']);return $s;
    }
}
