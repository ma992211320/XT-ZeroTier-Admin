<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/MailSettings.php';
require_once __DIR__ . '/../../../common/services/SmtpMailer.php';
require_once __DIR__.'/RegistrationEmailTemplate.php';
use App\Helpers\MailSettings;

class RegistrationEmailException extends \RuntimeException {
    public $status;
    public $retryAfter;
    public function __construct($message,$status=400,$retry=0){parent::__construct($message);$this->status=$status;$this->retryAfter=$retry;}
}
/** 注册验证码：只存哈希，绑定目标邮箱与验证会话，创建账号与核销同一事务。 */
class RegistrationEmailService {
    const TTL=300;
    const RESEND=60;
    const MAX_TRIES=5;
    private $db;
    private $sender;
    private $clock;
    private $purpose;
    public function __construct($db,$sender=null,$clock=null,$purpose='register'){if(!preg_match('/^(register|reset-password|change-email:[1-9][0-9]*)$/D',$purpose)){throw new \InvalidArgumentException('验证码用途不正确');}$this->purpose=$purpose;$this->db=$db;$this->sender=$sender;$this->clock=$clock?:static function(){return time();};}
    public function ensure(){
        try{$this->db->fetchOne('SELECT email_key FROM registration_email_codes LIMIT 1');$this->db->fetchOne('SELECT bucket_key FROM registration_email_limits LIMIT 1');}
        catch(\PDOException $e){if($e->getCode()!=='42S02'){throw $e;}foreach(explode(';',file_get_contents(DB_DIR.'/migrations/20261021_registration_email.sql')) as $sql){if(trim($sql)!==''){$this->db->execute($sql);}}}
    }
    public static function email($email){
        if(!is_string($email)){throw new RegistrationEmailException('请输入有效的邮箱地址');}
        try{$email=strtolower(MailSettings::address($email));}catch(\InvalidArgumentException $e){throw new RegistrationEmailException('请输入有效的邮箱地址');}
        // 现有 users.email 字段长度为 100。
        if(strlen($email)>100){throw new RegistrationEmailException('邮箱地址过长，请使用 100 字符以内的邮箱');}return $email;
    }
    private static function binding($binding){if(!is_string($binding)||!preg_match('/^[a-f0-9]{64}$/D',$binding)){throw new RegistrationEmailException('验证会话已失效，请重新获取验证码');}return (string)$binding;}
    private function rate($key,$max,$now){
        $key=hash('sha256',$key);
        $this->db->execute('INSERT IGNORE INTO registration_email_limits(bucket_key,window_start,attempts) VALUES (?,?,0)',[$key,$now]);
        $r=$this->db->fetchOne('SELECT window_start,attempts FROM registration_email_limits WHERE bucket_key=? FOR UPDATE',[$key]);
        if($now-(int)$r['window_start']>=3600){$this->db->execute('UPDATE registration_email_limits SET window_start=?,attempts=1 WHERE bucket_key=?',[$now,$key]);}
        else{
            if((int)$r['attempts']>=$max){throw new RegistrationEmailException('验证码发送次数过多，请稍后再试',429,max(1,3600-($now-(int)$r['window_start'])));}
            $this->db->execute('UPDATE registration_email_limits SET attempts=attempts+1 WHERE bucket_key=?',[$key]);
        }
    }
    private function assertAccount($email){
        $exists=(bool)$this->db->fetchOne('SELECT id FROM users WHERE email=?',[$email]);
        if($this->purpose==='reset-password'){if(!$exists){throw new RegistrationEmailException('该邮箱未注册，请检查后重试');}}
        elseif($exists){throw new RegistrationEmailException('该邮箱已被注册，请直接登录');}
    }
    public function send($email,$binding,$ip){
        $email=self::email($email);$binding=self::binding($binding);$this->ensure();
        $ip=filter_var($ip,FILTER_VALIDATE_IP)?(string)$ip:'unknown';$now=($this->clock)();$key=hash('sha256',$this->purpose.':'.$email);
        $code=str_pad((string)random_int(0,999999),6,'0',STR_PAD_LEFT);$hash=hash_hmac('sha256',$email.':'.$code,$binding);
        $this->db->beginTransaction();
        try{
            $this->rate('register-ip:'.$ip,10,$now);$this->rate('register-email:'.$email,5,$now);
            $this->assertAccount($email);
            $this->db->execute('INSERT IGNORE INTO registration_email_codes(email_key) VALUES (?)',[$key]);
            $previous=$this->db->fetchOne('SELECT requested_at FROM registration_email_codes WHERE email_key=? FOR UPDATE',[$key]);
            $remaining=self::RESEND-($now-(int)$previous['requested_at']);
            if($remaining>0){throw new RegistrationEmailException('请稍后再获取验证码',429,$remaining);}
            $this->db->execute("UPDATE registration_email_codes SET binding_hash=?,code_hash=?,requested_at=?,expires_at=?,attempts=0,state='pending' WHERE email_key=?",[hash('sha256',$binding),$hash,$now,$now+self::TTL,$key]);
            $this->db->commit();
        }catch(\Throwable $e){if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}throw $e;}
        try{
            $cfg=$this->sender?null:(new MailSettings($this->db))->sendingConfig();
            $mail=RegistrationEmailTemplate::build($code,$cfg['from_name']??'ZeroTier 管理平台');
            $subject='注册邮箱验证码';
            if($this->purpose==='reset-password'){
                $subject='重置密码验证码';
                foreach($mail as &$part){$part=str_replace(['注册邮箱验证码','你的注册验证码','仅用于注册账号','邮箱验证 · ACCOUNT VERIFICATION','欢迎注册，验证你的邮箱','你好，感谢你的注册。请在注册页面输入下方验证码，完成邮箱验证。','完成邮箱验证，开启你的账号。'],['重置密码验证码','你的重置密码验证码','仅用于修改账号密码','账号安全 · PASSWORD RESET','验证邮箱，设置新密码','你好，你正在修改账号密码。请在页面输入下方验证码，完成邮箱验证后设置新密码。','验证邮箱后即可设置新密码。'],$part);}unset($part);
            }elseif($this->purpose!=='register'){
                $subject='修改邮箱验证码';
                foreach($mail as &$part){$part=str_replace(['注册邮箱验证码','你的注册验证码','仅用于注册账号','欢迎注册，验证你的邮箱','你好，感谢你的注册。请在注册页面输入下方验证码，完成邮箱验证。','完成邮箱验证，开启你的账号。'],['修改邮箱验证码','你的邮箱修改验证码','仅用于修改账号邮箱','验证你的新邮箱','你好，你正在修改账号邮箱。请在个人资料页面输入下方验证码，完成新邮箱验证。','验证新邮箱，完成账号邮箱修改。'],$part);}unset($part);
            }
            if($this->sender){($this->sender)($email,$subject,$mail['text'],$mail['html']);}
            else{(new SmtpMailer())->send($cfg,$email,$subject,$mail['text'],$mail['html']);}
            $n=$this->db->execute("UPDATE registration_email_codes SET state='sent' WHERE email_key=? AND code_hash=? AND state='pending'",[$key,$hash]);
            if(!$n){throw new RegistrationEmailException('验证码已更新，请使用最后一次收到的验证码');}
        }catch(\Throwable $e){
            $this->db->execute("UPDATE registration_email_codes SET state='failed' WHERE email_key=? AND code_hash=? AND state='pending'",[$key,$hash]);
            if($e instanceof RegistrationEmailException){throw $e;}
            // 不向匿名注册请求返回 SMTP 主机、认证信息或邮件正文。
            error_log('registration email send failed: '.get_class($e));
            throw new RegistrationEmailException('验证码发送失败，请稍后重试或联系管理员',503,self::RESEND);
        }
        return ['message'=>'验证码已发送，请查收邮箱及垃圾邮件；5 分钟内有效','retry_after'=>self::RESEND];
    }
    public function complete($email,$code,$binding,callable $create){
        $email=self::email($email);$binding=self::binding($binding);$this->ensure();$code=is_string($code)?trim($code):'';
        $key=hash('sha256',$this->purpose.':'.$email);$now=($this->clock)();
        $this->db->beginTransaction();
        try{
            $r=$this->db->fetchOne('SELECT * FROM registration_email_codes WHERE email_key=? FOR UPDATE',[$key]);
            if(!$r||!hash_equals($r['binding_hash'],hash('sha256',$binding))){throw new RegistrationEmailException('请先为当前邮箱获取验证码');}
            if($r['state']!=='sent'||(int)$r['expires_at']<=$now){throw new RegistrationEmailException('验证码已失效，请重新获取');}
            if((int)$r['attempts']>=self::MAX_TRIES){throw new RegistrationEmailException('验证码错误次数过多，请重新获取');}
            $correct=preg_match('/^[0-9]{6}$/D',$code)&&hash_equals($r['code_hash'],hash_hmac('sha256',$email.':'.$code,$binding));
            if(!$correct){
                $this->db->execute('UPDATE registration_email_codes SET attempts=attempts+1 WHERE email_key=?',[$key]);
                $this->db->commit();throw new RegistrationEmailException((int)$r['attempts']+1>=self::MAX_TRIES?'验证码错误次数过多，请重新获取':'验证码不正确，请重新输入');
            }
            $this->assertAccount($email);
            $this->db->execute("UPDATE registration_email_codes SET state='consumed',code_hash='' WHERE email_key=?",[$key]);
            $result=$create($email);
            $this->db->commit();return $result;
        }catch(\Throwable $e){if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}throw $e;}
    }
}
