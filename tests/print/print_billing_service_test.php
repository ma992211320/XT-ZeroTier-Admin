<?php
// 独立内存库，不连接真实用户、余额或打印机。
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',ROOT_DIR.'/db');
require APP_DIR . '/modules/print/services/PrintBillingService.php';
use App\Services\PrintBillingService as Billing;
use App\Helpers\DesktopApiException as Fault;
class PrintTestDb {
 public $pdo;
 function __construct(){
  $this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
  $this->pdo->exec('CREATE TABLE settings(`key` TEXT PRIMARY KEY,`value` TEXT)');
  $sql=file_get_contents(DB_DIR.'/migrations/20261027_paid_print.sql');
  $sql=preg_replace(['/ENGINE=InnoDB DEFAULT CHARSET=utf8mb4/','/UNIQUE KEY \w+ \(([^)]+)\)/','/,\s*KEY \w+ \([^)]+\)/'],['','UNIQUE ($1)',''],$sql);$sql=str_replace('INSERT IGNORE','INSERT OR IGNORE',$sql);$this->pdo->exec($sql);
  $this->pdo->exec('ALTER TABLE print_jobs ADD COLUMN copies INT; CREATE TABLE print_printer_users(printer_id TEXT,user_id INT,owner_id INT,added_at TEXT DEFAULT CURRENT_TIMESTAMP,last_seen_at TEXT DEFAULT CURRENT_TIMESTAMP,PRIMARY KEY(printer_id,user_id))');
  $this->pdo->exec('CREATE TABLE users(id INTEGER PRIMARY KEY,username TEXT,balance NUMERIC); CREATE TABLE desktop_tokens(id INTEGER PRIMARY KEY,user_id INT,revoked_at TEXT,expires_at TEXT,created_at TEXT); CREATE TABLE transactions(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,type TEXT,amount NUMERIC,description TEXT); INSERT INTO users VALUES(1,"共享方",0),(2,"打印者",1),(3,"其他共享方",0);');
  $this->execute('INSERT INTO desktop_tokens VALUES(10,2,NULL,?,?)',[date('Y-m-d H:i:s',time()+86400),date('Y-m-d H:i:s')]);
 }
 private function q($s,$p=[]){$s=str_replace(' FOR UPDATE','',$s);$s=str_replace('(CURRENT_TIMESTAMP - INTERVAL 15 MINUTE)',"datetime(CURRENT_TIMESTAMP, '-15 minutes')",$s);$s=str_replace('ON DUPLICATE KEY UPDATE last_seen_at','ON CONFLICT(printer_id,user_id) DO UPDATE SET last_seen_at',$s);if(strpos($s,'ON DUPLICATE KEY UPDATE')!==false){$s=preg_replace('/ON DUPLICATE KEY UPDATE `value` = \?/','ON CONFLICT(`key`) DO UPDATE SET `value` = excluded.`value`',$s);array_pop($p);}$q=$this->pdo->prepare($s);$q->execute($p);return $q;}
 function execute($s,$p=[]){return $this->q($s,$p)->rowCount();}function fetchOne($s,$p=[]){return $this->q($s,$p)->fetch(PDO::FETCH_ASSOC);}function fetchAll($s,$p=[]){return $this->q($s,$p)->fetchAll(PDO::FETCH_ASSOC);}function beginTransaction(){$this->pdo->beginTransaction();}function commit(){$this->pdo->commit();}function rollBack(){$this->pdo->rollBack();}
}
function check($v,$m){if(!$v)throw new RuntimeException($m);}
function deny($fn,$code){try{$fn();}catch(Fault $e){check($e->errorCode===$code,'expected '.$code.', got '.$e->errorCode);return;}throw new RuntimeException('unsafe acceptance: '.$code);}
$db=new PrintTestDb();$flag=new ReflectionProperty(Billing::class,'ensured');$flag->setAccessible(true);$flag->setValue(null,true);$s=new Billing($db);$s->memberCheck=fn($o)=>true;
$s->saveSettings(['enabled'=>1,'percent'=>'6']);check($s->settings()['bps']===600,'config');
$p=$s->register(1,['install_id'=>str_repeat('a',32),'printer_name'=>'HP A4','unit_price'=>'0.20','active'=>true]);
$b=['printer_id'=>$p['id'],'request_id'=>str_repeat('b',64),'digest'=>str_repeat('c',64),'pages'=>1,'unit_price'=>'0.20','document_name'=>'合同'];
$j=$s->authorize(2,10,$b);check($j['gross']==='0.20'&&$j['fee']==='0.012000'&&$j['income']==='0.188000','exact split');check($s->account(2)['balance']==1,'authorize no debit');
function body($j,$p,$b){return ['id'=>$j['id'],'grant'=>$j['grant'],'printer_id'=>$p['id'],'digest'=>$b['digest'],'pages'=>$b['pages']];}
$c=body($j,$p,$b);deny(fn()=>$s->reserve(3,$c),'FORBIDDEN');$bad=$c;$bad['pages']=2;deny(fn()=>$s->reserve(1,$bad),'GRANT_INVALID');$bad=$c;$bad['grant']=str_repeat('e',64);deny(fn()=>$s->reserve(1,$bad),'GRANT_INVALID');
$s->reserve(1,$c);$s->reserve(1,$c);check($s->account(2)['balance']==0.8,'debit once');check($s->start(1,$j['id'])['permit'],'first permit');check(!$s->start(1,$j['id'])['permit'],'no second permit');deny(fn()=>$s->resolve(99,$j['id'],'refund','尚在打印'),'JOB_BUSY');
$s->finish(1,$j['id'],true);$s->finish(1,$j['id'],true);check($s->account(1)['total']==='0.188000'&&$s->account(1)['remainder']==='0.008000','exact income and remainder');check($s->summary()['fee_units']==12000,'admin fee total');check($s->authorize(2,10,$b)['status']==='succeeded','retry original result');
$bad=$b;$bad['digest']=str_repeat('d',64);deny(fn()=>$s->authorize(2,10,$bad),'JOB_CONFLICT');
$s->saveSettings(['enabled'=>0,'percent'=>'9.25']);$b['request_id']=str_repeat('d',64);$b['pages']=2;$j2=$s->authorize(2,10,$b);check($j2['gross']==='0.40'&&$j2['fee']==='0.000000','two faces, no fee');
$s->reserve(1,body($j2,$p,$b));$s->start(1,$j2['id']);$s->finish(1,$j2['id'],true);check($s->account(1)['total']==='0.588000','accumulated income');
$b['request_id']=str_repeat('e',64);$b['pages']=3;deny(fn()=>$s->authorize(2,10,$b),'BALANCE_INSUFFICIENT');$b['pages']=1;$j3=$s->authorize(2,10,$b);$c3=body($j3,$p,$b);
$db->execute('UPDATE desktop_tokens SET revoked_at=CURRENT_TIMESTAMP WHERE id=10');deny(fn()=>$s->reserve(1,$c3),'TOKEN_INVALID');$db->execute('UPDATE desktop_tokens SET revoked_at=NULL WHERE id=10');
$s->register(1,['install_id'=>str_repeat('a',32),'printer_name'=>'HP A4','unit_price'=>'0.25','active'=>true]);deny(fn()=>$s->reserve(1,$c3),'PRICE_CHANGED');
$s->register(1,['install_id'=>str_repeat('a',32),'printer_name'=>'HP A4','unit_price'=>'0.20','active'=>true]);$s->reserve(1,$c3);$s->start(1,$j3['id']);$s->finish(1,$j3['id'],false);check(!$s->start(1,$j3['id'])['permit'],'uncertain no reprint');
$s->resolve(99,$j3['id'],'refund','确认未进入打印队列');check(abs($s->account(2)['balance']-0.4)<0.0001,'full refund');deny(fn()=>$s->resolve(99,$j3['id'],'refund','重复退款'),'JOB_STATE');
$s->saveSettings(['enabled'=>1,'percent'=>'6']);$b['request_id']=str_repeat('f',64);$j4=$s->authorize(2,10,$b);$s->reserve(1,body($j4,$p,$b));$s->start(1,$j4['id']);$s->finish(1,$j4['id'],true);check($s->account(1)['total']==='0.776000'&&$s->account(1)['remainder']==='0.006000','fractional cents carry');
$sum=$s->summary();check((int)$sum['gross_cents']*10000===(int)$sum['fee_units']+(int)$sum['income_units'],'fund conservation');
foreach(['-1','1.001','1e2',[],null] as $v)deny(fn()=>Billing::cents($v),'INVALID_INPUT');deny(fn()=>$s->saveSettings(['percent'=>'100.01']),'INVALID_INPUT');check(count($s->jobs(3))===0,'user isolation');
echo "PASS: fee split, duplex, balance gating, revoked login, idempotency, price changes, refund, subcent carry, platform fee ledger\n";
