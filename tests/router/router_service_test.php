<?php
// Isolated SQLite + fake ZeroTier controller. Never touches a real device or network.
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',ROOT_DIR.'/db');
require APP_DIR . '/modules/router/services/RouterService.php'; require_once __DIR__ . '/../common/membership_test_tables.php';
use App\Services\RouterService;
use App\Helpers\DesktopApiException;
$flag=new ReflectionProperty(App\Helpers\Schema::class,'ensured');$flag->setValue(null,true);
class RouterTestDb {
    public $fail=false;public $failTraffic=false;private $pdo;
    public bool $failConfigSave = false;
    public function __construct(){
        $this->pdo=new PDO('sqlite::memory:');$this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);$this->pdo->sqliteCreateFunction('NOW',fn()=>date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INTEGER PRIMARY KEY,zerotier_id TEXT,role TEXT DEFAULT 'admin');
          CREATE TABLE settings(`key` TEXT PRIMARY KEY,`value` TEXT);
          CREATE TABLE user_zerotier_nodes(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,address TEXT UNIQUE,device_name TEXT);
          CREATE TABLE router_devices(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,address TEXT UNIQUE,name TEXT,token_hash TEXT UNIQUE,config_json TEXT,config_rev INT DEFAULT 1,applied_rev INT DEFAULT 0,status_json TEXT,update_requested INT DEFAULT 0,revoked_at TEXT,last_seen_at TEXT,created_at TEXT DEFAULT CURRENT_TIMESTAMP);
          CREATE TABLE router_traffic_streams(router_id INT,stream_id TEXT,last_sequence INT,PRIMARY KEY(router_id,stream_id));
          CREATE TABLE router_network_access(router_id INT,network_id TEXT,authorized INT,PRIMARY KEY(router_id,network_id));
          CREATE TABLE router_site_routes(router_id INT,network_id TEXT,lan TEXT,target TEXT,gateway TEXT,managed INT,published INT,PRIMARY KEY(router_id,network_id));
          CREATE TABLE network_users(network_id INT,user_id INT,PRIMARY KEY(network_id,user_id));
          CREATE TABLE networks(id INTEGER PRIMARY KEY,user_id INT,network_id TEXT,name TEXT,expiry_date TEXT,lifecycle_status TEXT,seat_limit INT);
          CREATE TABLE network_members(id INTEGER PRIMARY KEY AUTOINCREMENT,network_id TEXT,member_id TEXT,member_name TEXT,authorized_at TEXT,expiry_at TEXT,authorization_status INT,created_at TEXT,updated_at TEXT);
          CREATE TABLE router_console_requests(id TEXT,router_id INT,request_json TEXT,response_json TEXT,created_at TEXT);
          CREATE TABLE router_console_sessions(token_hash TEXT,router_id INT,cookies_json TEXT,expires_at TEXT);
          CREATE TABLE network_exits(id INTEGER PRIMARY KEY AUTOINCREMENT,network_id TEXT,member_id TEXT,kind TEXT,ref_id INT,label TEXT DEFAULT '',zt_ip TEXT,subnet TEXT,state TEXT DEFAULT 'pending',message TEXT DEFAULT '',created_at TEXT,updated_at TEXT);
          CREATE TABLE network_exit_choices(network_id TEXT,member_id TEXT,exit_id INT,zt_ip TEXT DEFAULT '',mode TEXT DEFAULT '',items TEXT,fallback INT DEFAULT 0,state TEXT DEFAULT 'pending',message TEXT DEFAULT '',updated_at TEXT,PRIMARY KEY(network_id,member_id));
          CREATE TABLE exit_enroll_tokens(id INTEGER PRIMARY KEY AUTOINCREMENT);
          CREATE TABLE exit_traffic_plans(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INT,order_id INT,product_id INT,monthly_bytes INT,starts_at TEXT,expires_at TEXT,note TEXT DEFAULT '',granted_by INT,voided_at TEXT,created_at TEXT);
          CREATE TABLE exit_account_usage(month TEXT,user_id INT,bytes INT DEFAULT 0,updated_at TEXT,PRIMARY KEY(month,user_id));
          CREATE TABLE exit_node_accounts(member_id TEXT PRIMARY KEY,user_id INT,updated_at TEXT);
          CREATE TABLE network_exit_traffic(month TEXT,network_id TEXT,member_id TEXT,exit_id INT,up_bytes INT DEFAULT 0,down_bytes INT DEFAULT 0,updated_at TEXT,PRIMARY KEY(month,network_id,member_id,exit_id));
          INSERT INTO users(id,zerotier_id) VALUES(1,NULL),(2,NULL)");
    }
    private function query($q,$p=[]){if($this->failConfigSave&&str_starts_with($q,'UPDATE router_devices SET config_json=')){throw new RuntimeException('simulated router configuration save failure');}if($this->failTraffic&&str_starts_with($q,'INSERT INTO router_traffic_streams')){throw new RuntimeException('simulated traffic commit failure');}if($this->fail&&str_starts_with($q,'INSERT INTO network_members')){throw new RuntimeException('simulated database failure');}$q=str_replace(' FOR UPDATE','',$q);$s=$this->pdo->prepare($q);$s->execute($p);return $s;}
    public function execute($q,$p=[]){return $this->query($q,$p)->rowCount();}public function fetchOne($q,$p=[]){return $this->query($q,$p)->fetch(PDO::FETCH_ASSOC);}public function fetchAll($q,$p=[]){return $this->query($q,$p)->fetchAll(PDO::FETCH_ASSOC);}
    public function beginTransaction(){$this->pdo->beginTransaction();}public function commit(){$this->pdo->commit();}public function rollBack(){$this->pdo->rollBack();}public function lastInsertId(){return $this->pdo->lastInsertId();}
    public function getPdo(): PDO {return $this->pdo;}
}
class RouterTestApi {
    public $joined=true;public $authorized=false;public $deauth=0;public $failure=false;
    public array $ipAssignments = [];
    public function getMemberFresh($n,$a){return $this->joined?['id'=>$a,'authorized'=>$this->authorized,'ipAssignments'=>$this->ipAssignments[$n]??[]]:[];}
    public function authorizeMember($n,$a,$on,$expiry){$this->authorized=$on;return [];}
    public function deauthorizeMember($n,$a){if($this->failure){throw new RuntimeException('controller unavailable');}$this->authorized=false;$this->deauth++;}
}
function routerCheck($v,$m){if(!$v){throw new RuntimeException($m);}}
function routerDenied($fn,$status){try{$fn();}catch(DesktopApiException $e){routerCheck($e->httpStatus===$status,'wrong rejection status: '.$e->getMessage());return;}throw new RuntimeException('unsafe router request accepted');}
$db=new RouterTestDb();$api=new RouterTestApi(); membership_test_tables($db);$svc=new RouterService($db,fn($network)=>$api);
$first=$svc->enroll(1,'ABCDEF1234','京东云测试路由器');$device=$svc->authenticate($first['token']);
routerCheck($device['address']==='abcdef1234'&&$device['token_hash']!==$first['token'],'device identity/token hashing failed');
$svc->rename($device,'  新路由器名称  ');
routerCheck($db->fetchOne('SELECT name FROM router_devices WHERE id=?',[$device['id']])['name']==='新路由器名称','router rename did not persist');
routerCheck($db->fetchOne('SELECT device_name FROM user_zerotier_nodes WHERE address=?',['abcdef1234'])['device_name']==='新路由器名称','router node label did not follow rename');
routerDenied(fn()=>$svc->rename($device,'  '),400);
routerDenied(fn()=>$svc->rename($device,str_repeat('甲',101)),400);
routerDenied(fn()=>$svc->owned(2,$device['id']),403);routerDenied(fn()=>$svc->enroll(2,'abcdef1234','other'),409);routerDenied(fn()=>$svc->authenticate('bad'),401);
routerDenied(fn()=>RouterService::config(['mode'=>'bad']),400);routerDenied(fn()=>RouterService::config(['networks'=>['shell; reboot']]),400);
foreach([[1,1,'1234567890123456','2099-01-01','active'],[2,2,'2234567890123456','2099-01-01','active'],[3,1,'3234567890123456','2000-01-01','active'],[4,1,'4234567890123456','2099-01-01','deleted'],[5,1,'5234567890123456','2099-01-01','active']] as $n){$db->execute('INSERT INTO networks(id,user_id,network_id,expiry_date,lifecycle_status,name) VALUES(?,?,?,?,?,?)',array_merge($n,['网络'.$n[0]]));}
routerDenied(fn()=>$svc->save($device,['networks'=>['2234567890123456']]),409);routerDenied(fn()=>$svc->save($device,['networks'=>['3234567890123456']]),409);routerDenied(fn()=>$svc->save($device,['networks'=>['4234567890123456']]),409);
$svc->save($device,['mode'=>'bypass','networks'=>['1234567890123456','5234567890123456']]);$device=$svc->authenticate($first['token']);
$api->joined=false;routerDenied(fn()=>$svc->authorize($device,'1234567890123456'),409);$api->joined=true;
$svc->authorize($device,'1234567890123456');routerCheck($api->authorized,'authorization missing');routerCheck((int)$db->fetchOne('SELECT authorization_status FROM network_members')['authorization_status']===1,'member record missing');
$api->authorized=false;$db->fail=true;try{$svc->authorize($device,'5234567890123456');throw new LogicException('failure accepted');}catch(RuntimeException $e){routerCheck(!($e instanceof LogicException),'rollback test failed');}$db->fail=false;routerCheck(!$api->authorized,'failed transaction left external authorization active');
$reply=$svc->heartbeat($device,['version'=>'0.1.0-beta1','token'=>'do-not-store','api_key'=>'do-not-store','networks'=>[['id'=>'1234567890123456','status'=>'OK','ip'=>'10.0.0.2']]]);
routerCheck(count($reply['config']['networks'])===2&&$reply['lease_seconds']===300,'desired networks wrong');routerCheck(!str_contains($db->fetchOne('SELECT status_json FROM router_devices')['status_json'],'do-not-store'),'heartbeat stored secrets');
routerCheck($reply['exits']===[],'router without exits got tasks');
$db->execute("INSERT INTO network_exits(network_id,member_id,kind,ref_id,zt_ip,subnet) VALUES ('1234567890123456','abcdef1234','router',?,'192.168.42.17','192.168.42.0/24')",[$device['id']]);$exitId=(int)$db->lastInsertId();
$db->execute("INSERT INTO network_exit_choices(network_id,member_id,exit_id,zt_ip) VALUES ('1234567890123456','aabbcc0006',?,'192.168.42.103')",[$exitId]);
$svc->heartbeat($device,['version'=>'1.1.4','networks'=>[],'memory'=>['total_kb'=>487000,'available_kb'=>999999]]);
$mem=json_decode($db->fetchOne('SELECT status_json FROM router_devices WHERE id=?',[$device['id']])['status_json'],true)['memory']??null;
routerCheck($mem===['total_kb'=>487000,'available_kb'=>487000],'memory report not stored or not clamped');
$svc->heartbeat($device,['version'=>'1.1.3','networks'=>[],'memory'=>'junk']);
routerCheck(!isset(json_decode($db->fetchOne('SELECT status_json FROM router_devices WHERE id=?',[$device['id']])['status_json'],true)['memory']),'bad memory report stored');
$reply=$svc->heartbeat($device,['version'=>'1.0.6','networks'=>[]]);
routerCheck($reply['exits'][0]['exit_id']===$exitId&&$reply['exits'][0]['sources']===['192.168.42.103'],'exit task not sent to router');
$row=$db->fetchOne('SELECT state,message FROM network_exits WHERE id=?',[$exitId]);routerCheck($row['state']==='error'&&str_contains($row['message'],'1.0.7'),'old plugin not flagged for upgrade');
$svc->heartbeat($device,['version'=>'1.0.7','networks'=>[],'exit_results'=>[['exit_id'=>$exitId,'ok'=>true,'message'=>''],['exit_id'=>999,'ok'=>true]]]);
routerCheck($db->fetchOne('SELECT state FROM network_exits WHERE id=?',[$exitId])['state']==='active','exit result not recorded');
$svc->heartbeat($device,['version'=>'1.0.8','networks'=>[],'exit_traffic'=>[['exit_id'=>$exitId,'ip'=>'192.168.42.103','up'=>300,'down'=>4000],'junk']]);
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic WHERE member_id=?',['aabbcc0006'])['down_bytes']===4000,'router traffic not recorded');
$db->execute("UPDATE network_exits SET kind='server' WHERE id=?",[$exitId]);$svc->heartbeat($device,['version'=>'1.0.7','networks'=>[],'exit_results'=>[['exit_id'=>$exitId,'ok'=>false,'message'=>'x']]]);
routerCheck($db->fetchOne('SELECT state FROM network_exits WHERE id=?',[$exitId])['state']==='active','router changed another device exit');
// 路由器作为使用者走出口：网站选了出口 → 心跳下发 exit_route（带走法），插件回报写回选择
$db->execute("INSERT INTO network_exits(network_id,member_id,kind,ref_id,label,zt_ip,subnet,state) VALUES ('1234567890123456','aabbcc0005','server',7,'首尔','10.0.0.243','10.0.0.0/24','active')");$useExit=(int)$db->lastInsertId();
$db->execute("INSERT INTO network_exit_choices(network_id,member_id,exit_id,zt_ip) VALUES ('1234567890123456','abcdef1234',?,'10.0.0.2')",[$useExit]);
$device=$svc->authenticate($first['token']);$cfgNow=$svc->desired($device);
$reply=$svc->heartbeat($device,['version'=>'1.0.9','networks'=>[],'exit_client'=>['network_id'=>'1234567890123456','ok'=>true,'message'=>'','ip'=>'10.0.0.2'],'exit_text'=>'智能分流走出口「首尔」']);
routerCheck(in_array("1234567890123456",$cfgNow["networks"],true),"router not connected to the exit network in fixture: ".json_encode($cfgNow));
if(true){
    routerCheck($reply['exit_route']['gateway']==='10.0.0.243'&&$reply['exit_route']['mode']==='smart'&&$reply['exit_route']['ready'],'exit route not sent: '.json_encode($reply['exit_route']));
}
routerCheck(preg_match('/^[a-f0-9]{16}$/',$reply['route_lists'])===1,'route lists version missing');
routerCheck($db->fetchOne("SELECT state FROM network_exit_choices WHERE member_id='abcdef1234'")['state']==='active','router exit report not stored');
routerCheck((int)$db->fetchOne("SELECT user_id FROM exit_node_accounts WHERE member_id='abcdef1234'")['user_id']===(int)$device['user_id'],'router not bound to its owner account');
routerCheck(str_contains($db->fetchOne('SELECT status_json FROM router_devices WHERE id=?',[$device['id']])['status_json'],'首尔'),'exit text not stored');
routerCheck(RouterService::config(['exit_mode'=>'all'])['exit_mode']==='all'&&RouterService::config(['exit_mode'=>'x'])['exit_mode']==='smart','exit mode validation wrong');
$db->execute('DELETE FROM network_exits');$db->execute('DELETE FROM network_exit_choices');$db->execute('DELETE FROM network_exit_traffic');
echo "PASS: router exit tasks, old-plugin upgrade notice, result reporting scoped to own exits, router using an exit (route, mode, report, account)\n";

// The QWRT 1.1.14 configure request saves local network, exit, and routing choices together.
$exitDb = new RouterTestDb();
membership_test_tables($exitDb);
$exitApi = new RouterTestApi();
$exitApi->authorized = true;
$exitApi->ipAssignments = ['1234567890123456' => ['10.0.0.2'], '5234567890123456' => ['10.1.0.2']];
$exitSvc = new RouterService($exitDb, fn($network) => $exitApi);
$exitRouter = $exitSvc->enroll(1, 'abcdef4321', 'QWRT exit regression');
$selectedNetworks = array_map('strval', array_keys($exitApi->ipAssignments));
foreach ($selectedNetworks as $index => $networkId) {
    $exitDb->execute('INSERT INTO networks(id,user_id,network_id,name,expiry_date,lifecycle_status) VALUES (?,1,?,?,?,?)',
        [$index+1, $networkId, '出口网络', '2099-01-01', 'active']);
}
foreach ([
    [$selectedNetworks[0], 'aabbcc0005', '首尔', '10.0.0.243', '10.0.0.0/24'],
    [$selectedNetworks[1], 'aabbcc0005', '首尔备用', '10.1.0.243', '10.1.0.0/24'],
    [$selectedNetworks[1], 'aabbcc0013', '美国家庭', '10.1.0.244', '10.1.0.0/24'],
] as [$networkId, $memberId, $label, $gateway, $subnet]) {
    $exitDb->execute("INSERT INTO network_exits(network_id,member_id,kind,ref_id,label,zt_ip,subnet,state) VALUES (?,?,'server',7,?,?,?,'active')",
        [$networkId, $memberId, $label, $gateway, $subnet]);
}
$seoul = ['network_id' => $selectedNetworks[0], 'exit_id' => 1];
$usHome = ['network_id' => $selectedNetworks[1], 'exit_id' => 3];
$saveExit = fn(?array $choice, string $mode = 'smart') => $exitSvc->saveDevice($exitSvc->authenticate($exitRouter['token']), [
    'mode' => 'main',
    'networks' => $selectedNetworks,
    'exit_mode' => $mode,
    'exit_settings' => ['choice' => $choice, 'routing_mode' => $mode, 'serving' => array_fill_keys($selectedNetworks, false)],
]);
$exitHeartbeat = fn() => $exitSvc->heartbeat($exitSvc->authenticate($exitRouter['token']), ['version' => '1.1.14', 'networks' => []]);
$saveExit($seoul);
$saved = $exitHeartbeat();
routerCheck($saved['exit_settings']['choice'] === $seoul && $saved['exit_route']['mode'] === 'smart',
    'QWRT named exit or smart mode was not saved');
routerCheck(array_column($saved['exit_routes'], 'exit_id') === [1, 2], 'QWRT named exit did not keep the fallback line');
routerCheck(array_column($saved['exit_settings']['options'], 'gateway', 'exit_id') === [1 => '10.0.0.243', 2 => '10.1.0.243', 3 => '10.1.0.244'],
    'QWRT exit options did not include the ZeroTier address of each exit for latency measurement');

$exitDb->failConfigSave = true;
try {
    $saveExit($usHome, 'all');
    throw new LogicException('router configuration save failure was not propagated');
} catch (RuntimeException $error) {
    routerCheck($error->getMessage() === 'simulated router configuration save failure', 'unexpected router save failure');
} finally {
    $exitDb->failConfigSave = false;
}
$afterFailure = $exitHeartbeat();
routerCheck($afterFailure['config_rev'] === $saved['config_rev'] && $afterFailure['exit_routes'] === $saved['exit_routes'],
    'failed QWRT save left exit choices or router configuration changed');

$saveExit($usHome, 'all');
$switched = $exitHeartbeat();
routerCheck($switched['exit_settings']['choice'] === $usHome && $switched['exit_route']['mode'] === 'all',
    'QWRT could not switch to another named exit in global mode');
routerCheck(array_column($switched['exit_routes'], 'exit_id') === [3], 'QWRT kept a stale fallback after switching exits');

$saveExit(null);
$direct = $exitHeartbeat();
routerCheck($direct['exit_settings']['choice'] === null && $direct['exit_route'] === null && $direct['exit_routes'] === [],
    'QWRT direct mode still has an exit');
routerCheck($direct['config']['networks'] === $selectedNetworks, 'QWRT lost selected networks when changing exits');
echo "PASS: QWRT named exit selection, fallback, atomic save rollback, exit switching, and direct mode\n";

$db->execute('UPDATE networks SET expiry_date=? WHERE id=1',['2000-01-01']);$desired=$svc->desired($device);routerCheck($desired['networks']===['5234567890123456']&&$api->deauth>0,'expiry did not deauthorize independently');
$svc->save($device,['mode'=>'main','networks'=>[]]);$device=$svc->authenticate($first['token']);routerCheck($svc->desired($device)['networks']===[],'disconnect config not applied');
// A network assigned through the admin's network_users relation is also available.
$db->execute('INSERT INTO network_users(network_id,user_id) VALUES (?,?)',[2,1]);
$db->execute('INSERT INTO network_users(network_id,user_id) VALUES (?,?)',[5,1]);
$listed=array_column($svc->networks(1),'network_id');
routerCheck(in_array('2234567890123456',$listed,true),'admin-assigned network omitted');
routerCheck(count(array_filter($listed,fn($id)=>$id==='5234567890123456'))===1,'owned and assigned network duplicated');
$svc->save($device,['mode'=>'main','networks'=>['2234567890123456']]);$device=$svc->authenticate($first['token']);
routerCheck($svc->desired($device)['networks']===['2234567890123456'],'assigned network rejected from desired config');
$svc->authorize($device,'2234567890123456');routerCheck($api->authorized,'assigned network authorization failed');
$db->execute('DELETE FROM network_users WHERE network_id=? AND user_id=?',[2,1]);
routerCheck(!in_array('2234567890123456',array_column($svc->networks(1),'network_id'),true),'removed assignment remains listed');
routerCheck($svc->desired($device)['networks']===[]&&!$api->authorized,'removed assignment kept router authorized');
routerDenied(fn()=>$svc->save($device,['networks'=>['2234567890123456']]),409);
routerDenied(fn()=>$svc->authorize($device,'2234567890123456'),403);
echo "PASS: administrator-assigned network visibility, ownership deduplication, selection/authorization, removal and deauthorization\n";
$second=$svc->enroll(1,'abcdef1234','重新登录');routerDenied(fn()=>$svc->authenticate($first['token']),401);$device=$svc->authenticate($second['token']);$svc->revoke($device);routerDenied(fn()=>$svc->authenticate($second['token']),401);
routerCheck($svc->reconcile()['errors']===0,'reconciliation failed');
echo "PASS: router token hashing/rotation/revocation, owner isolation, input validation, multi-network config, expiry, join-before-authorize, external rollback compensation, secret filtering, disconnect and reconciliation\n";

// Lost heartbeat responses, delayed retries, and transaction failures must not count bytes twice.
$db=new RouterTestDb();membership_test_tables($db);$svc=new RouterService($db,fn($network)=>new RouterTestApi());
$enrolled=$svc->enroll(1,'abcdef1234','report test');$device=$svc->authenticate($enrolled['token']);
$db->execute("INSERT INTO network_exits(network_id,member_id,kind,ref_id,zt_ip,subnet) VALUES ('1234567890123456','abcdef1234','router',?,'192.168.42.17','192.168.42.0/24')",[$device['id']]);$exitId=(int)$db->lastInsertId();
$db->execute("INSERT INTO network_exit_choices(network_id,member_id,exit_id,zt_ip) VALUES ('1234567890123456','aabbcc0006',?,'192.168.42.103')",[$exitId]);
$report=['stream'=>str_repeat('a',32),'sequence'=>1,'rows'=>[['exit_id'=>$exitId,'ip'=>'192.168.42.103','up'=>300,'down'=>4000]]];
$beat=fn($r)=>$svc->heartbeat($device,['version'=>'1.1.2','networks'=>[],'traffic_report'=>$r]);
$one=$beat($report);$two=$beat($report);
routerCheck($one['traffic_ack']===$two['traffic_ack']&&$one['traffic_ack']===['stream'=>$report['stream'],'sequence'=>1],'retry acknowledgement changed');
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic')['down_bytes']===4000,'retry counted twice');
$next=$report;$next['sequence']=2;$beat($next);$beat($report);
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic')['down_bytes']===8000,'old report replay after next report counted twice');
$gap=$report;$gap['sequence']=4;routerDenied(fn()=>$beat($gap),409);
$bad=$report;$bad['stream']=[];routerDenied(fn()=>$beat($bad),400);
$bad=$report;$bad['sequence']='3';routerDenied(fn()=>$beat($bad),400);
$bad=$report;$bad['rows']=array_fill(0,501,[]);routerDenied(fn()=>$beat($bad),400);
$failed=$report;$failed['stream']=str_repeat('b',32);$db->failTraffic=true;
try{$beat($failed);throw new LogicException('traffic failure accepted');}catch(RuntimeException $e){routerCheck(!($e instanceof LogicException),'traffic rollback test failed');}
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic')['down_bytes']===8000,'failed report left partial traffic committed');
$db->failTraffic=false;$beat($failed);$beat($failed);
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic')['down_bytes']===12000,'retry after rollback lost or duplicated traffic');
$other=$svc->enroll(2,'aabbcc0012','other router');$other=$svc->authenticate($other['token']);
$svc->heartbeat($other,['version'=>'1.1.2','networks'=>[],'traffic_report'=>$report]);
routerCheck((int)$db->fetchOne('SELECT down_bytes FROM network_exit_traffic')['down_bytes']===12000,'another router charged traffic to this exit');
routerCheck(count($db->fetchAll('SELECT * FROM router_traffic_streams'))===3,'streams not isolated by device and stream ID');
echo "PASS: traffic report retry deduplication, delayed replay, sequences, input limits, atomic rollback/retry and device isolation\n";

// A failed controller revocation must not withhold other networks or clear retry state.
$retryDb=new RouterTestDb();
$controllers=['1111111111111111'=>new RouterTestApi(),'2222222222222222'=>new RouterTestApi(),'3333333333333333'=>new RouterTestApi()];
$controllers['1111111111111111']->failure=true;$warnings=[];
$retrySvc=new RouterService($retryDb,fn($n)=>$controllers[$n['network_id']],function($message,$level)use(&$warnings){$warnings[]=[$message,$level];});
foreach([[81,'1111111111111111','2000-01-01'],[82,'2222222222222222','2099-01-01'],[83,'3333333333333333','2000-01-01']] as [$id,$nwid,$expiry]){
 $retryDb->execute('INSERT INTO networks(id,user_id,network_id,name,expiry_date,lifecycle_status) VALUES (?,?,?,?,?,?)',[$id,1,$nwid,'controller-isolation',$expiry,'active']);
}
$retryDb->execute('INSERT INTO router_devices(id,user_id,address,name,token_hash,config_json,status_json) VALUES (?,?,?,?,?,?,?)',[77,1,'abcdef1234','audit-router',str_repeat('a',64),json_encode(['mode'=>'main','networks'=>array_map('strval',array_keys($controllers))]),'{}']);
foreach(['1111111111111111','3333333333333333'] as $nwid){
 $retryDb->execute('INSERT INTO router_network_access(router_id,network_id,authorized) VALUES (?,?,1)',[77,$nwid]);
 $retryDb->execute('INSERT INTO network_members(network_id,member_id,authorization_status) VALUES (?,?,1)',[$nwid,'abcdef1234']);
}
$retryRouter=$retryDb->fetchOne('SELECT * FROM router_devices WHERE id=77');
$desired=$retrySvc->desired($retryRouter);
routerCheck($desired['networks']===['2222222222222222'],'unavailable expired network blocked healthy configuration');
routerCheck((int)$retryDb->fetchOne('SELECT authorized FROM router_network_access WHERE network_id=?',['1111111111111111'])['authorized']===1,'failed revocation incorrectly marked complete');
routerCheck((int)$retryDb->fetchOne('SELECT authorization_status FROM network_members WHERE network_id=?',['1111111111111111'])['authorization_status']===1,'failed controller operation changed member state');
routerCheck((int)$retryDb->fetchOne('SELECT authorized FROM router_network_access WHERE network_id=?',['3333333333333333'])['authorized']===0,'one failed revocation prevented other revocations');
$retrySvc->authorize($retryRouter,'2222222222222222');
routerCheck($controllers['2222222222222222']->authorized,'unavailable old network prevented healthy network authorization');
routerCheck($retrySvc->reconcile()['errors']===1,'pending controller failure disappeared from reconciliation report');
routerCheck(count($warnings)>0&&$warnings[0][1]==='warning','revocation failure not recorded');
$controllers['1111111111111111']->failure=false;
routerCheck($retrySvc->reconcile()['errors']===0,'controller recovery was not retried successfully');
routerCheck((int)$retryDb->fetchOne('SELECT authorized FROM router_network_access WHERE network_id=?',['1111111111111111'])['authorized']===0,'successful retry did not clear pending revocation');
routerCheck((int)$retryDb->fetchOne('SELECT authorization_status FROM network_members WHERE network_id=?',['1111111111111111'])['authorization_status']===0,'successful retry did not update member state');
routerCheck($controllers['2222222222222222']->authorized,'revocation retry interrupted healthy network');
echo "PASS: controller-failure isolation, successful independent revocations, healthy authorization, pending retries, warnings and recovery\n";
