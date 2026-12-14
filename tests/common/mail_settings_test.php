<?php
// Isolated SMTP settings and transport tests; never sends a real email.
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',ROOT_DIR.'/db');define('CONFIG_DIR',ROOT_DIR.'/config');
require APP_DIR . '/common/helpers/MailSettings.php';require APP_DIR . '/common/services/SmtpMailer.php';
use App\Helpers\MailSettings;use App\Services\SmtpMailer;
$flag=new ReflectionProperty(App\Helpers\Schema::class,'ensured');$flag->setValue(null,true);
class MailTestDb {
    private $pdo;
    public function __construct(){$this->pdo=new PDO('sqlite::memory:');$this->pdo->exec('CREATE TABLE settings (`key` TEXT PRIMARY KEY, `value` TEXT)');}
    private function q($sql,$p){$sql=str_replace('ON DUPLICATE KEY UPDATE `value` = ?','ON CONFLICT(`key`) DO UPDATE SET `value` = ?',$sql);$s=$this->pdo->prepare($sql);$s->execute($p);return $s;}
    public function execute($sql,$p=[]){return $this->q($sql,$p)->rowCount();}public function fetchOne($sql,$p=[]){return $this->q($sql,$p)->fetch(PDO::FETCH_ASSOC);}
}
function checkMail($v,$m){if(!$v){throw new RuntimeException($m);}}
function rejectMail($fn){try{$fn();}catch(InvalidArgumentException $e){return;}throw new RuntimeException('invalid mail settings accepted');}
$db=new MailTestDb();$key=tempnam('/tmp','smtp-test-key-');unlink($key);$service=new MailSettings($db,$key);
try {
 checkMail(!$service->publicConfig()['enabled'],'mail enabled before configuration');
 $body=['enabled'=>'1','host'=>'smtp.example.test','port'=>'465','security'=>'ssl','username'=>'sender@example.test','password'=>'test-secret<&123','from_email'=>'sender@example.test','from_name'=>'测试发件人'];
 $public=$service->save($body);checkMail($public['password_configured']&&!isset($public['password'])&&!isset($public['password_ciphertext']),'public config leaks password');
 $stored=$db->fetchOne('SELECT value FROM settings WHERE `key`=?',[MailSettings::KEY]);checkMail(!str_contains($stored['value'],$body['password']),'plaintext stored in database');
 checkMail($service->sendingConfig()['password']===$body['password'],'password cannot decrypt');
 $body['password']='';$service->save($body);checkMail($service->sendingConfig()['password']==='test-secret<&123','blank password erased previous secret');
 foreach([['host'=>'smtp://evil.test/path'],['host'=>"smtp.example.test\r\nRCPT TO:x"],['port'=>'0'],['security'=>'none'],['from_email'=>"sender@example.test\r\nBcc: x@example.test"],['from_name'=>"发件人\nBcc:x"]] as $change){rejectMail(fn()=>$service->save(array_merge($body,$change)));}
 $cfg=$service->sendingConfig();$called=false;
 $mailer=new SmtpMailer(function($options)use(&$called){$called=true;checkMail($options[CURLOPT_URL]==='smtps://smtp.example.test:465','wrong implicit TLS URL');checkMail($options[CURLOPT_SSL_VERIFYPEER]&&$options[CURLOPT_SSL_VERIFYHOST]===2,'certificate checking disabled');checkMail($options[CURLOPT_MAIL_RCPT]===['receiver@example.test'],'wrong recipient');$data=stream_get_contents($options[CURLOPT_INFILE]);checkMail(str_contains($data,'Content-Transfer-Encoding: base64'),'MIME encoding missing');return ['errno'=>0,'code'=>250];});
 $mailer->send($cfg,'receiver@example.test','测试邮件','邮件正文');checkMail($called,'transport not called');
 rejectMail(fn()=>$mailer->send($cfg,"receiver@example.test\r\nBcc: evil@example.test",'test','body'));
 rejectMail(fn()=>SmtpMailer::message($cfg,'receiver@example.test',"test\r\nBcc:evil",'body'));
 $cfg['security']='tls';$cfg['port']=587;(new SmtpMailer(function($options){checkMail($options[CURLOPT_URL]==='smtp://smtp.example.test:587'&&$options[CURLOPT_USE_SSL]===CURLUSESSL_ALL,'STARTTLS not required');return ['errno'=>0,'code'=>250];}))->send($cfg,'receiver@example.test','test','body');
 try{(new SmtpMailer(fn()=>['errno'=>SmtpMailer::LOGIN_DENIED,'code'=>535]))->send($cfg,'receiver@example.test','test','body');throw new LogicException('SMTP rejection accepted');}catch(RuntimeException $e){checkMail(!str_contains($e->getMessage(),'test-secret'),'transport error leaked password');}
 rejectMail(fn()=>MailSettings::qqCredentials('invalid-account','abcdefghijklmnop'));
 rejectMail(fn()=>MailSettings::qqCredentials('mailbox@example.test','wrong-short'));
 [$qqUser,$qqCode]=MailSettings::qqCredentials('mailbox@example.test',"abcd efgh ijkl mnop");checkMail($qqCode==='abcdefghijklmnop','QQ grouped authorization code not normalized');
 $qqBody=array_merge($body,['host'=>'smtp.qq.com','username'=>$qqUser,'from_email'=>$qqUser,'password'=>'abcd efgh ijkl mnop']);
 $service->save($qqBody);$qqCfg=$service->sendingConfig();checkMail($qqCfg['password']==='abcdefghijklmnop','saved QQ code not normalized');
 try {
  (new SmtpMailer(function($options) {
   checkMail($options[CURLOPT_LOGIN_OPTIONS]==='AUTH=LOGIN','QQ LOGIN compatibility missing');
   ($options[CURLOPT_HEADERFUNCTION])(null,"334 ".base64_encode('Password:')."\r\n");
   ($options[CURLOPT_HEADERFUNCTION])(null,"535 Login fail user=mailbox@example.test secret=abcdefghijklmnop encoded=".base64_encode('abcdefghijklmnop')."\r\n");
   return ['errno'=>SmtpMailer::LOGIN_DENIED,'code'=>535];
  }))->send($qqCfg,'receiver@example.test','test','body');
  throw new LogicException('QQ refusal accepted');
 } catch(RuntimeException $e) {
  checkMail(str_contains($e->getMessage(),'535')&&str_contains($e->getMessage(),'Login fail'),'provider rejection hidden');
  foreach(['abcdefghijklmnop',base64_encode('abcdefghijklmnop'),'mailbox@example.test'] as $private){checkMail(!str_contains($e->getMessage(),$private),'SMTP diagnostics leaked credentials');}
 }
 $body['enabled']='';$body['clear_password']='1';$service->save($body);checkMail(!$service->publicConfig()['password_configured'],'password not cleared');rejectMail(fn()=>$service->sendingConfig());
 $body['enabled']='1';rejectMail(fn()=>$service->save($body));
 echo "PASS: encrypted settings, hidden credentials, blank-preserve, disabled/clear, validation, MIME/header injection, SSL/STARTTLS, certificate checks and SMTP rejection; no real email sent\n";
}finally{@unlink($key);}
