<?php
// Isolated SQLite tests of activation/expiry decisions; never connects to the production database/controller.
define('APP_DIR',dirname(__DIR__, 2).'/app');define('DB_DIR',dirname(__DIR__, 2).'/db');define('ROOT_DIR',dirname(__DIR__, 2));
require APP_DIR . '/modules/assist/services/AssistAccessService.php';
class TestDb {
    private $pdo;
    function __construct(){
        $this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
        $this->pdo->sqliteCreateFunction('NOW',fn()=>date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY,role TEXT); INSERT INTO users VALUES(1,'user'),(2,'user'),(3,'user');
        CREATE TABLE assist_accounts(user_id INTEGER PRIMARY KEY,user_type TEXT);
        CREATE TABLE network_members(id INTEGER PRIMARY KEY AUTOINCREMENT,network_id TEXT,member_id TEXT,member_name TEXT,authorization_status INT DEFAULT 0,expiry_at TEXT,updated_at TEXT);
        CREATE TABLE assist_node_types(node_id TEXT PRIMARY KEY,node_type TEXT,updated_at TEXT DEFAULT CURRENT_TIMESTAMP);
        CREATE TABLE assist_access_settings(id INTEGER PRIMARY KEY,network_id TEXT,lock_host TEXT,lock_port INT);
        INSERT INTO assist_access_settings VALUES(1,'1234567890abcdef','192.168.42.41',7800);
        CREATE TABLE assist_devices(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,network_id TEXT,node_id TEXT,device_hash TEXT,device_name TEXT,access_type TEXT DEFAULT 'pending',state TEXT DEFAULT 'pending',expires_at TEXT,last_seen_at TEXT,UNIQUE(network_id,node_id));
        CREATE TABLE assist_activation_codes(id INTEGER PRIMARY KEY,code_hash TEXT,code_plain TEXT,network_id TEXT,duration_days INT,note TEXT,state TEXT DEFAULT 'unused',used_by INT,device_id INT,used_at TEXT)");
    }
    function query($sql,$params=[]){$sql=str_replace(['INSERT IGNORE',' FOR UPDATE'],['INSERT OR IGNORE',''],$sql);$sql=str_replace('ON DUPLICATE KEY UPDATE node_type=VALUES(node_type),updated_at=NOW()','ON CONFLICT(node_id) DO UPDATE SET node_type=excluded.node_type,updated_at=NOW()',$sql);$s=$this->pdo->prepare($sql);$s->execute($params);return $s;}
    function fetchOne($sql,$params=[]){if(strpos($sql,'GET_LOCK')!==false)return ['acquired'=>1];if(strpos($sql,'RELEASE_LOCK')!==false)return [];return $this->query($sql,$params)->fetch(PDO::FETCH_ASSOC);}
    function fetchAll($sql,$params=[]){return $this->query($sql,$params)->fetchAll(PDO::FETCH_ASSOC);}
    function execute($sql,$params=[]){return $this->query($sql,$params)->rowCount();}
    function beginTransaction(){return $this->pdo->beginTransaction();}function commit(){return $this->pdo->commit();}function rollBack(){return $this->pdo->rollBack();}function getPdo(){return $this->pdo;}
}
class TestController {
    public $authorized=[];public $fail=false;public $revocations=[];
    function getMemberFresh($n,$id){return ['id'=>$id,'authorized'=>$this->authorized[$id]??false];}
    function authorizeMember($n,$id){if($this->fail)throw new RuntimeException('controller offline');$this->authorized[$id]=true;}
    function deauthorizeMember($n,$id){if($this->fail)throw new RuntimeException('controller offline');$this->authorized[$id]=false;$this->revocations[]=$id;}
}
class Service extends App\Services\AssistAccessService {public $controller;protected function api($n){return $this->controller;}}
function check($v,$message){if(!$v)throw new RuntimeException($message);}
function rejects($fn,$code){try{$fn();}catch(App\Helpers\DesktopApiException $e){check($e->errorCode===$code,'wrong rejection '.$e->errorCode);return;}throw new RuntimeException('expected '.$code);}
$db=new TestDb();$s=new Service($db);$s->controller=new TestController();
$b=['node_id'=>'abcdef1234','device_secret'=>str_repeat('a',64),'device_name'=>'test'];
function issue($db,$n,$days=30){$code=str_repeat($n,32);$db->execute('INSERT INTO assist_activation_codes(code_hash,code_plain,network_id,duration_days) VALUES(?,?,?,?)',[hash('sha256',$code),$code,'1234567890abcdef',$days]);return $code;}
$code=issue($db,'A');$b['code']=$code;$s->activate(1,$b);$r=$s->status(1,$b);check($r['valid']&&$r['access_type']==='customer','activation failed');$expiry=$r['expires_at'];
$member=$db->fetchOne('SELECT * FROM network_members WHERE member_id=?',[$b['node_id']]);
check($member['member_name']==='（客户：'.$expiry.'）'&&(int)$member['authorization_status']===1,'activation did not annotate and authorize member');
check($member['expiry_at']===null,'customer expiry leaked into generic employee-unaware expiry task');
$s->activate(1,$b);check($s->status(1,$b)['expires_at']===$expiry,'retry extended license twice');
rejects(fn()=>$s->status(2,$b),'DEVICE_BOUND');
$b2=['node_id'=>'abcdef1235','device_secret'=>str_repeat('b',64),'code'=>$code];rejects(fn()=>$s->activate(2,$b2),'CODE_USED');
$b2['code']=issue($db,'B');$s->controller->authorized[$b2['node_id']]=true;rejects(fn()=>$s->activate(2,$b2),'MANUAL_AUTH');
$db->execute("INSERT INTO assist_accounts VALUES(2,'employee')");
check($s->status(2,$b2)['user_type']==='customer','legacy account employee classification leaked');
$s->setNodeType(strtoupper($b2['node_id']),'employee');
check($s->status(2,$b2)['valid']&&$s->status(2,$b2)['node_id']===$b2['node_id'],'employee node not recognized');
rejects(fn()=>$s->activate(2,$b2),'STAFF_EXEMPT');
$b4=['node_id'=>'abcdef1237','device_secret'=>str_repeat('d',64),'code'=>issue($db,'E')];

$db->execute('INSERT INTO network_members(network_id,member_id,member_name,authorization_status) VALUES (?,?,?,1)',['1234567890abcdef',$b2['node_id'],'员工原备注']);
$s->activate(2,$b4);check($s->status(2,$b4)['user_type']==='customer','same account inherited employee node identity');
$s->setNodeType('abcdef1238','admin');check($s->nodeType('abcdef1238')==='admin','pre-registration node classification failed');
rejects(fn()=>$s->setNodeType('1234567890abcdef','employee'),'INVALID_NODE_TYPE');
$b['code']=issue($db,'C',7);$s->activate(1,$b);check(strtotime($s->status(1,$b)['expires_at'])===strtotime($expiry)+7*86400,'renewal lost remaining days');
check($db->fetchOne('SELECT member_name FROM network_members WHERE member_id=?',[$b['node_id']])['member_name']==='（客户：'.$s->status(1,$b)['expires_at'].'）','renewal did not update member note');
$db->execute("UPDATE assist_devices SET expires_at='2000-01-01 00:00:00' WHERE user_id=1");check(!$s->status(1,$b)['valid'],'expired license accepted');
$s->controller->fail=true;$r=$s->expire();check($r['errors']===1,'failed revocation not tracked');check($db->fetchOne('SELECT state FROM assist_devices WHERE user_id=1')['state']==='active','failed revocation lost retry');
$s->controller->fail=false;$r=$s->expire();check($r['revoked']===1,'expiry did not retry');
check((int)$db->fetchOne('SELECT authorization_status FROM network_members WHERE member_id=?',[$b['node_id']])['authorization_status']===0,'expiry did not clear displayed authorization');check($s->controller->revocations===['abcdef1234'],'employee/manual node revoked');
$db->execute("UPDATE users SET role='admin' WHERE id=3");
$b3=['node_id'=>'abcdef1236','device_secret'=>str_repeat('c',64),'code'=>issue($db,'D')];$s->controller->fail=true;
try{$s->activate(3,$b3);}catch(RuntimeException $e){}
check($db->fetchOne('SELECT state FROM assist_activation_codes WHERE code_hash=?',[hash('sha256',$b3['code'])])['state']==='used','grant not persisted before controller call');
$s->controller->fail=false;check($s->status(3,$b3)['valid']&&$s->controller->authorized[$b3['node_id']],'grant recovery failed');
check((int)$db->fetchOne('SELECT authorization_status FROM network_members WHERE member_id=?',[$b3['node_id']])['authorization_status']===1,'grant recovery did not update displayed status');
check($s->status(3,$b3)['user_type']==='customer','website admin inherited node exemption');
$db->execute("UPDATE assist_devices SET expires_at='2000-01-01 00:00:00' WHERE user_id=3");
$s->setNodeType($b3['node_id'],'employee');
check($s->expire()['revoked']===0&&$s->status(3,$b3)['valid'],'employee node wrongly expired');
$s->setNodeType($b3['node_id'],'customer');
check($s->expire()['revoked']===1&&!$s->status(3,$b3)['valid'],'website admin customer node bypassed expiry');
check($s->controller->authorized[$b2['node_id']]===true,'another employee node was affected');
check($db->fetchOne('SELECT member_name FROM network_members WHERE member_id=?',[$b2['node_id']])['member_name']==='员工原备注','employee note overwritten');
echo "PASS: node-only identity, same-account isolation, no website-admin exemption, pre-registration, reclassification, activation, replay, manual protection, renewal, expiry retries and grant recovery; activation/renewal member notes, displayed authorization and employee note protection\n";
