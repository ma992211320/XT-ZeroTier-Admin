<?php
// Isolated registration verification tests. Sender is a fake; no mail is sent.
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',ROOT_DIR.'/db');define('CONFIG_DIR',ROOT_DIR.'/config');
require APP_DIR . '/modules/account/services/RegistrationEmailService.php';
use App\Services\RegistrationEmailService;
use App\Services\RegistrationEmailException;
class RegistrationTestDb {
    private $pdo;
    public function __construct(){
        $this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT,email TEXT UNIQUE);
        CREATE TABLE registration_email_codes(email_key TEXT PRIMARY KEY,binding_hash TEXT DEFAULT '',code_hash TEXT DEFAULT '',requested_at INT DEFAULT 0,expires_at INT DEFAULT 0,attempts INT DEFAULT 0,state TEXT DEFAULT 'pending');
        CREATE TABLE registration_email_limits(bucket_key TEXT PRIMARY KEY,window_start INT,attempts INT DEFAULT 0)");
    }
    private function q($sql,$p){$sql=str_replace(['INSERT IGNORE',' FOR UPDATE'],['INSERT OR IGNORE',''],$sql);$s=$this->pdo->prepare($sql);$s->execute($p);return $s;}
    public function execute($sql,$p=[]){return $this->q($sql,$p)->rowCount();}public function fetchOne($sql,$p=[]){return $this->q($sql,$p)->fetch(PDO::FETCH_ASSOC);}public function fetchAll($sql,$p=[]){return $this->q($sql,$p)->fetchAll(PDO::FETCH_ASSOC);}
    public function getPdo(){return $this->pdo;}public function beginTransaction(){return $this->pdo->beginTransaction();}public function commit(){return $this->pdo->commit();}public function rollBack(){return $this->pdo->rollBack();}
}
function yes($v,$message){if(!$v)throw new RuntimeException($message);}
function denied($fn,$status=400){try{$fn();}catch(RegistrationEmailException $e){yes($e->status===$status,'unexpected HTTP status');return $e;}throw new RuntimeException('verification restriction bypassed');}
$db=new RegistrationTestDb();$now=1800000000;$sent=[];$fail=false;$binding=str_repeat('a',64);
$svc=new RegistrationEmailService($db,function($email,$subject,$text)use(&$sent,&$fail){if($fail)throw new RuntimeException('transport offline');preg_match('/[0-9]{6}/',$text,$m);$sent[$email]=$m[0];},function()use(&$now){return $now;});
$create=function($email)use($db){$db->execute('INSERT INTO users(email) VALUES (?)',[$email]);return $email;};
denied(fn()=>$svc->complete('new@example.test','123456',$binding,$create));
denied(fn()=>$svc->send('bad-email',$binding,'127.0.0.1'));
$svc->send('New@Example.Test',$binding,'127.0.0.1');$code=$sent['new@example.test'];yes(strlen($code)===6,'code must preserve leading zeros');
$r=$db->fetchOne('SELECT * FROM registration_email_codes');yes($r['code_hash']!==$code&&strlen($r['code_hash'])===64,'OTP stored in plaintext');
$cooldown=denied(fn()=>$svc->send('new@example.test',$binding,'127.0.0.1'),429);yes($cooldown->retryAfter===60,'cooldown wrong');
denied(fn()=>$svc->complete('new@example.test',$code,str_repeat('b',64),$create));denied(fn()=>$svc->complete('other@example.test',$code,$binding,$create));
$wrong=$code==='000000'?'111111':'000000';denied(fn()=>$svc->complete('new@example.test',$wrong,$binding,$create));
try{$svc->complete('new@example.test',$code,$binding,function($email)use($db){$db->execute('INSERT INTO users(email) VALUES (?)',[$email]);throw new RuntimeException('simulated database failure');});}catch(RuntimeException $e){}
yes(!$db->fetchOne('SELECT id FROM users'),'failed account creation committed');yes($db->fetchOne('SELECT state FROM registration_email_codes')['state']==='sent','failed transaction consumed OTP');
yes($svc->complete('new@example.test',$code,$binding,$create)==='new@example.test','correct verification failed');
denied(fn()=>$svc->complete('new@example.test',$code,$binding,$create));$now+=61;denied(fn()=>$svc->send('new@example.test',$binding,'127.0.0.1'));
$svc->send('attempt@example.test',$binding,'127.0.0.1');$right=$sent['attempt@example.test'];$wrong=$right==='000000'?'111111':'000000';
for($i=0;$i<5;$i++)denied(fn()=>$svc->complete('attempt@example.test',$wrong,$binding,$create));
denied(fn()=>$svc->complete('attempt@example.test',$right,$binding,$create));
$now+=61;$svc->send('attempt@example.test',$binding,'127.0.0.1');$now+=300;denied(fn()=>$svc->complete('attempt@example.test',$sent['attempt@example.test'],$binding,$create));
$fail=true;denied(fn()=>$svc->send('failed@example.test',$binding,'127.0.0.1'),503);$row=$db->fetchOne('SELECT state FROM registration_email_codes WHERE email_key=?',[hash('sha256','register:failed@example.test')]);yes($row['state']==='failed','failed delivery remained usable');$fail=false;
for($i=0;$i<5;$i++){$now+=61;$svc->send('limited@example.test',$binding,'127.0.0.2');}
$now+=61;denied(fn()=>$svc->send('limited@example.test',$binding,'127.0.0.3'),429);
for($i=0;$i<10;$i++){$svc->send('ip'.$i.'@example.test',$binding,'127.0.0.4');}
denied(fn()=>$svc->send('ip-overflow@example.test',$binding,'127.0.0.4'),429);
$now+=3601;$svc->send('ip-overflow@example.test',$binding,'127.0.0.4');
$changeCode='';$changeMail='';
$change=new RegistrationEmailService($db,function($email,$subject,$text,$html)use(&$changeCode,&$changeMail){preg_match('/[0-9]{6}/',$text,$m);$changeCode=$m[0];$changeMail=$html;yes($subject==='修改邮箱验证码','wrong change-email subject');},function()use(&$now){return $now;},'change-email:1');
$otherAccount=new RegistrationEmailService($db,null,function()use(&$now){return $now;},'change-email:2');
$change->send('changed@example.test',$binding,'127.0.0.5');
yes(str_contains($changeMail,'验证你的新邮箱')&&!str_contains($changeMail,'欢迎注册'),'change email template incorrect');
denied(fn()=>$svc->complete('changed@example.test',$changeCode,$binding,$create));
denied(fn()=>$otherAccount->complete('changed@example.test',$changeCode,$binding,$create));
denied(fn()=>$change->complete('different@example.test',$changeCode,$binding,$create));
denied(fn()=>$change->complete('changed@example.test',$changeCode,str_repeat('c',64),$create));
$uid=$db->fetchOne('SELECT id FROM users WHERE email=?',['new@example.test'])['id'];
$updated=$change->complete('changed@example.test',$changeCode,$binding,function($email)use($db,$uid){$db->execute('UPDATE users SET email=? WHERE id=?',[$email,$uid]);return $email;});
yes($updated==='changed@example.test'&&$db->fetchOne('SELECT email FROM users WHERE id=?',[$uid])['email']===$updated,'email update failed');
denied(fn()=>$change->complete('changed@example.test',$changeCode,$binding,$create));
$now+=61;denied(fn()=>$change->send('changed@example.test',$binding,'127.0.0.5'));
echo "PASS: change-email purpose/account/session isolation, email update, one-time consumption and occupied email rejection\n";
$now+=7200;$resetSent=[];$resetSubject='';
$reset=new RegistrationEmailService($db,function($email,$subject,$text)use(&$resetSent,&$resetSubject){$resetSubject=$subject;preg_match('/[0-9]{6}/',$text,$m);$resetSent[$email]=$m[0];},function()use(&$now){return $now;},'reset-password');
denied(fn()=>$reset->send('nobody@example.test',$binding,'127.0.0.9'));
$db->execute('INSERT INTO users(email) VALUES (?)',['reset@example.test']);
$reset->send('Reset@Example.Test',$binding,'127.0.0.9');yes($resetSubject==='重置密码验证码','reset subject wrong');
$resetCode=$resetSent['reset@example.test'];
denied(fn()=>$svc->complete('reset@example.test',$resetCode,$binding,$create));
yes($reset->complete('reset@example.test',$resetCode,$binding,function($e){return 'ok:'.$e;})==='ok:reset@example.test','reset complete failed');
denied(fn()=>$reset->complete('reset@example.test',$resetCode,$binding,function($e){return $e;}));
echo "PASS: reset-password requires a registered email, purpose isolation and one-time consumption\n";
echo "PASS: email/session binding, hash-only storage, resend cooldown, OTP expiry, five-attempt lockout, one-time use, transactional account creation/rollback, failed delivery, email/IP rate limits and reset; no real email sent\n";
