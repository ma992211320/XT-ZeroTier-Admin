<?php
// Isolated account/session tests: no production database or network calls.
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',ROOT_DIR.'/db');
require APP_DIR . '/modules/account/services/AdminAccountService.php';
use App\Services\AdminAccountService;
use App\Helpers\WebLoginSession;
class AccountTestDb {
    private $pdo;
    public $fail=false;
    public function __construct(){
        $this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW',fn()=>date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY,username TEXT,email TEXT,name TEXT,role TEXT,password TEXT);
        CREATE TABLE web_login_sessions(session_hash TEXT PRIMARY KEY,user_id INT,ip_address TEXT,user_agent TEXT,created_at TEXT DEFAULT CURRENT_TIMESTAMP,last_seen_at TEXT DEFAULT CURRENT_TIMESTAMP,revoked_at TEXT);
        CREATE TABLE desktop_tokens(id INTEGER PRIMARY KEY,user_id INT,device_name TEXT,product TEXT,created_at TEXT,last_used_at TEXT,expires_at TEXT,revoked_at TEXT);
        CREATE TABLE assist_sessions(token_hash TEXT PRIMARY KEY,user_id INT,created_at TEXT,expires_at TEXT);
        CREATE TABLE desktop_web_tickets(id INTEGER PRIMARY KEY,user_id INT,token_id INT,used_at TEXT,ticket_hash TEXT,expires_at TEXT)");
    }
    public function query($q,$p=[]){if($this->fail&&strpos($q,'DELETE FROM assist_sessions')!==false){throw new RuntimeException('simulated write failure');}$q=str_replace(' FOR UPDATE','',$q);$s=$this->pdo->prepare($q);$s->execute($p);return $s;}
    public function execute($q,$p=[]){return $this->query($q,$p)->rowCount();}public function fetchOne($q,$p=[]){return $this->query($q,$p)->fetch(PDO::FETCH_ASSOC);}public function fetchAll($q,$p=[]){return $this->query($q,$p)->fetchAll(PDO::FETCH_ASSOC);}
    public function getPdo(){return $this->pdo;}public function beginTransaction(){return $this->pdo->beginTransaction();}public function commit(){return $this->pdo->commit();}public function rollBack(){return $this->pdo->rollBack();}
}
function ok($x,$m){if(!$x){throw new RuntimeException($m);}}
function invalid($fn){try{$fn();}catch(InvalidArgumentException $e){return;}throw new RuntimeException('invalid request accepted');}
$db=new AccountTestDb();$svc=new AdminAccountService($db);$old='Old-Pass&123';
foreach([1,2] as $id){$db->execute('INSERT INTO users VALUES(?,?,?,?,?,?)',[$id,'admin'.$id,'admin'.$id.'@example.test','管理员'.$id,'admin',password_hash($old,PASSWORD_DEFAULT)]);}
$u=$svc->profile(1,'新显示名称');ok($u['name']==='新显示名称'&&$u['email']==='admin1@example.test','profile changed login identity');invalid(fn()=>$svc->profile(1,''));
$db->execute('ALTER TABLE users ADD COLUMN zerotier_id TEXT');
$db->execute('CREATE TABLE user_zerotier_nodes(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,address TEXT UNIQUE,device_name TEXT)');
$bindingSchema=new ReflectionProperty(App\Helpers\Schema::class,'ensured');$bindingSchema->setValue(null,true);
invalid(fn()=>$svc->profile(1,'无效绑定','1234'));
$bound=$svc->profile(1,'新显示名称','ABCDEF1234');ok($bound['zerotier_id']==='abcdef1234','first binding not normalized');
ok((int)$db->fetchOne('SELECT user_id FROM user_zerotier_nodes WHERE address=?',['abcdef1234'])['user_id']===1,'binding table not synchronized');
invalid(fn()=>$svc->profile(1,'不应保存','abcdef1235'));
invalid(fn()=>$svc->profile(2,'不应保存','abcdef1234'));
ok($svc->user(2)['zerotier_id']===null&&$svc->user(2)['name']==='管理员2','rejected binding partially saved');
$svc->profile(1,'新显示名称','ABCDEF1234');$svc->profile(1,'新显示名称','');
ok($svc->user(1)['zerotier_id']==='abcdef1234','blank profile cleared existing binding');
$db->execute('UPDATE users SET zerotier_id=? WHERE id=2',['1234567890']);
invalid(fn()=>$svc->profile(1,'不应保存','1234567890'));
echo "PASS: first ZeroTier binding, normalization, binding table synchronization, format/ownership validation and existing binding protection\n";
$session=['user'=>$svc->user(1)];$foreign=['user'=>$svc->user(2)];
ok(WebLoginSession::validate($db,$session,'session-one',['REMOTE_ADDR'=>'127.0.0.1','HTTP_USER_AGENT'=>'Chrome/1 Windows']),'web session not registered');
WebLoginSession::validate($db,$foreign,'session-two',[]);
ok(!$svc->revoke(1,'web',WebLoginSession::hash('session-two')),'revoked another account browser');
ok($svc->revoke(1,'web',WebLoginSession::hash('session-one')),'web revoke failed');ok(!WebLoginSession::validate($db,$session,'session-one',[]),'revoked session resurrected');
WebLoginSession::validate($db,$session,'session-three',[]);
foreach([1,2] as $id){$db->execute('INSERT INTO desktop_tokens VALUES(?,?,?,?,?,?,?,NULL)',[$id,$id,'电脑'.$id,'client','2026-10-01','2026-10-21','2099-01-01']);$db->execute('INSERT INTO assist_sessions VALUES(?,?,?,?)',[str_repeat((string)$id,64),$id,'2026-10-01','2099-01-01']);$db->execute('INSERT INTO desktop_web_tickets(id,user_id,token_id,used_at) VALUES(?,?,?,NULL)',[$id,$id,$id]);}
invalid(fn()=>$svc->password(1,'wrong','New<&Pass123','New<&Pass123'));invalid(fn()=>$svc->password(1,$old,'short','short'));invalid(fn()=>$svc->password(1,$old,'New<&Pass123','different'));invalid(fn()=>$svc->password(1,$old,$old,$old));
$db->fail=true;try{$svc->password(1,$old,'New<&Pass123','New<&Pass123');}catch(RuntimeException $e){}$db->fail=false;
ok(password_verify($old,$svc->user(1)['password']),'failed transaction changed password');ok($db->fetchOne('SELECT revoked_at FROM desktop_tokens WHERE id=1')['revoked_at']===null,'partial revocation not rolled back');
$hash=$svc->password(1,$old,'New<&Pass123','New<&Pass123');ok(password_verify('New<&Pass123',$hash)&&AdminAccountService::verifyPassword('New<&Pass123',$hash),'special password not usable');ok(!WebLoginSession::validate($db,$session,'session-three',[]),'old session survived password change');
$session['user']['password']=$hash;ok(WebLoginSession::validate($db,$session,'session-four',[]),'current browser cannot re-register');
ok($db->fetchOne('SELECT revoked_at FROM desktop_tokens WHERE id=1')['revoked_at']!==null,'desktop token survived');ok(!$db->fetchOne('SELECT token_hash FROM assist_sessions WHERE user_id=1'),'assist token survived');ok($db->fetchOne('SELECT used_at FROM desktop_web_tickets WHERE id=1')['used_at']!==null,'web login ticket survived');
ok($db->fetchOne('SELECT revoked_at FROM desktop_tokens WHERE id=2')['revoked_at']===null&&$db->fetchOne('SELECT token_hash FROM assist_sessions WHERE user_id=2'),'another account was revoked');
ok(!$svc->revoke(1,'desktop','2')&&!$svc->revoke(1,'assist',str_repeat('2',64)),'cross-account device revoke');
$devices=$svc->devices(1,'session-four');ok(count($devices)===1&&$devices[0]['current'],'current session listing wrong');
$legacy=password_hash(App\Helpers\Security::sanitize('Legacy&<123'),PASSWORD_DEFAULT);ok(AdminAccountService::verifyPassword('Legacy&<123',$legacy),'legacy password compatibility broken');
require APP_DIR . '/modules/desktop/helpers/DesktopWebTicket.php';
$schemaFlag=new ReflectionProperty(App\Helpers\Schema::class,'ensured');$schemaFlag->setValue(null,true);
foreach([[11,1,1,'a'],[12,2,2,'b'],[13,1,2,'c']] as [$id,$uid,$tokenId,$char]){
 $plain=str_repeat($char,64);$db->execute('INSERT INTO desktop_web_tickets(id,user_id,token_id,used_at,ticket_hash,expires_at) VALUES(?,?,?,NULL,?,?)',[$id,$uid,$tokenId,hash('sha256',$plain),'2099-01-01']);
}
ok(App\Helpers\DesktopWebTicket::consume($db,str_repeat('a',64))===0,'revoked desktop token opened a new web login');
ok(App\Helpers\DesktopWebTicket::consume($db,str_repeat('b',64))===2,'valid web ticket broken');
ok(App\Helpers\DesktopWebTicket::consume($db,str_repeat('b',64))===0,'web ticket replay accepted');
ok(App\Helpers\DesktopWebTicket::consume($db,str_repeat('c',64))===0,'cross-account web ticket source accepted');
echo "PASS: profile validation, web session registration/revocation, cross-account protection, password validation, atomic rollback, browser/desktop/assist/ticket revocation, special and legacy passwords, revoked-source ticket rejection and one-time ticket consumption\n";
