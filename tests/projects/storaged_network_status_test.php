<?php
// In-memory fixtures only: no production database, device or token is used.
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app');
require APP_DIR . '/modules/projects/helpers/StoragedAcl.php';
use App\Helpers\Schema;
use App\Helpers\DesktopToken;
use App\Helpers\DesktopApiException;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;
use App\Helpers\StoragedNetworkStatus;
(new ReflectionProperty(Schema::class, 'ensured'))->setValue(null, true);
class NetworkTestDb {
    public $pdo; public $networkWrites = 0;
    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->exec("CREATE TABLE storaged_licenses(id INTEGER PRIMARY KEY,user_id INT,install_id TEXT,refresh_token_hash TEXT,refresh_revoked_at TEXT,status TEXT,expires_at TEXT,acl_synced_at TEXT,host_network_json TEXT);
          CREATE TABLE storaged_acl_shares(license_id INT,share_id TEXT);
          CREATE TABLE storaged_acl_devices(license_id INT,device_id TEXT);
          CREATE TABLE storaged_acl_commands(id INT,license_id INT,device_id TEXT,action TEXT,payload_json TEXT,status TEXT);");
    }
    public function execute($sql,$params=[]) { if(str_contains($sql,'SET host_network_json'))$this->networkWrites++;$s=$this->pdo->prepare($sql);$s->execute($params);return $s->rowCount(); }
    public function fetchOne($sql,$params=[]) { $s=$this->pdo->prepare($sql);$s->execute($params);return $s->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql,$params=[]) { $s=$this->pdo->prepare($sql);$s->execute($params);return $s->fetchAll(PDO::FETCH_ASSOC); }
}
function check($v,$m) { if(!$v)throw new RuntimeException($m); }
$db=new NetworkTestDb();$install=str_repeat('a',64);$token=str_repeat('b',64);
$db->execute('INSERT INTO storaged_licenses VALUES (1,7,?,?,NULL,?,?,NULL,NULL)',[$install,DesktopToken::hash($token),'active','2099-01-01 00:00:00']);
$db->execute('INSERT INTO storaged_licenses VALUES (2,8,?,?,NULL,?,?,NULL,NULL)',[str_repeat('c',64),DesktopToken::hash(str_repeat('d',64)),'active','2099-01-01 00:00:00']);
$read=fn()=>$db->fetchOne('SELECT * FROM storaged_licenses WHERE id=1');
$body=['host_network'=>['zerotier_ips'=>['192.168.42.41','10.42.0.7','192.168.42.41','127.0.0.1','169.254.2.3','0.0.0.0','224.0.0.1','240.0.0.1','bad',123,'::1']]];
$license=StoragedLicense::findBoundByRefresh($db,$install,$token);
StoragedAcl::syncFromStorage($db,$license,[],[],[],[],$body+['license_id'=>2,'install_id'=>str_repeat('c',64)]);
$row=$read();$snap=json_decode($row['host_network_json'],true);
check(StoragedNetworkStatus::addresses($row)===['10.42.0.7','192.168.42.41'],'authenticated ACL sync must persist normalized host IPs');
check($snap['install_id']===$install&&abs(time()-strtotime($snap['reported_at']))<5,'identity/time must come from authenticated license and server');
check($db->fetchOne('SELECT host_network_json FROM storaged_licenses WHERE id=2')['host_network_json']===null,'report must not affect another account installation');
$writes=$db->networkWrites;StoragedNetworkStatus::receive($db,$read(),$body);check($db->networkWrites===$writes,'unchanged network refresh must be throttled');
foreach([[],['host_network'=>false],['host_network'=>['zerotier_ips'=>'192.168.42.1']],['host_network'=>['zerotier_ips'=>array_fill(0,17,'10.1.0.2')]]] as $legacyOrInvalid) {
    StoragedNetworkStatus::receive($db,$read(),$legacyOrInvalid);
    check($db->networkWrites===$writes,'legacy/malformed report must not touch network state');
}
$legacyResult=StoragedAcl::syncFromStorage($db,$read(),[],[],[],[],[]);
check(isset($legacyResult['acl_synced_at'])&&$db->networkWrites===$writes,'legacy ACL sync remains compatible without refreshing network snapshot');
$changed=['host_network'=>['zerotier_ips'=>['192.168.42.139']]];StoragedNetworkStatus::receive($db,$read(),$changed);
check(StoragedNetworkStatus::addresses($read())===['192.168.42.139'],'IP change must replace old snapshot immediately');
StoragedNetworkStatus::receive($db,$read(),['host_network'=>['zerotier_ips'=>[]]]);
check(StoragedNetworkStatus::addresses($read())===[],'adapter removal must clear IPs immediately');
StoragedNetworkStatus::receive($db,$read(),$changed);$row=$read();
check(StoragedNetworkStatus::addresses(array_replace($row,['install_id'=>str_repeat('c',64)]))===[],'rebound installation must not inherit previous host IP');
check(StoragedNetworkStatus::addresses(array_replace($row,['install_id'=>null]))===[],'unbound installation must not expose previous IP');
foreach([-181,86400] as $offset) {
    $snapshot=json_decode($row['host_network_json'],true);$snapshot['reported_at']=date('Y-m-d H:i:s',time()+$offset);
    $stale=array_replace($row,['host_network_json'=>json_encode($snapshot)]);
    check(StoragedNetworkStatus::addresses($stale)===[],'expired/future address snapshot is not current');
    $writes=$db->networkWrites;StoragedNetworkStatus::receive($db,$stale,[]);check($db->networkWrites===$writes,'legacy heartbeat must not revive old IP snapshot');
}
$wrongToken=false;
try { StoragedLicense::findBoundByRefresh($db,$install,str_repeat('e',64)); } catch(DesktopApiException $e) { $wrongToken=$e->errorCode==='TOKEN_INVALID'; }
check($wrongToken,'wrong refresh token must fail before accepting host network');
$wrongInstall=false;
try { StoragedLicense::findBoundByRefresh($db,str_repeat('c',64),$token); } catch(DesktopApiException $e) { $wrongInstall=$e->errorCode==='TOKEN_INVALID'; }
check($wrongInstall,'another installation must not use this token');
echo "storaged_network_status_test OK: authenticated ACL path, identity isolation, IP changes/removal, freshness, legacy compatibility and malformed data\n";
