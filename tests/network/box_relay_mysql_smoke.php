<?php
// Requires a private MySQL test instance in a temporary directory, without TCP.
// Never load the site's Connection class, DB credentials or real provider config.
define('APP_DIR',dirname(__DIR__,2).'/app');
define('DB_DIR',dirname(__DIR__,2).'/db');
require_once APP_DIR.'/modules/network/services/BoxRelayEventService.php';
require_once APP_DIR.'/modules/network/services/BoxRelayDirectory.php';
use App\Services\BoxRelayDirectory;
use App\Services\BoxRelayEventService;
use App\Services\BoxRelayDiagnosis;

function checkRelayMysql($test, string $message): void { if (!$test) { throw new RuntimeException($message); } }
$socket=$argv[1]??'';
if (!preg_match('#^/tmp/xt-relay-test-[a-zA-Z0-9_]+/mysql\.sock$#D',$socket) || !file_exists($socket)) {
    echo "SKIP pass a private temporary MySQL socket to run InnoDB tests\n"; exit;
}
$db=new PDO('mysql:unix_socket='.$socket.';charset=utf8mb4','root','',[
    PDO::ATTR_ERRMODE=>PDO::ERRMODE_EXCEPTION,PDO::ATTR_EMULATE_PREPARES=>false,
]);
checkRelayMysql(realpath($db->query('SELECT @@datadir')->fetchColumn())===realpath(dirname($socket).'/data')
    && (int)$db->query('SELECT @@skip_networking')->fetchColumn()===1,'requires dedicated socket-only test instance');
$db->exec('CREATE DATABASE relay_fixture');
$db->exec('USE relay_fixture');
foreach (['20261201_box_relay_events.sql','20261201_box_relay_directory.sql'] as $migration) {
    foreach (explode(';',file_get_contents(DB_DIR.'/migrations/'.$migration)) as $statement) {
        if (trim($statement)!=='') { $db->exec($statement); }
    }
}
$adapter=new class($db) {
    private PDO $db;
    public function __construct(PDO $db) { $this->db=$db; }
    public function fetchOne($sql,$args=[]) {
        $s=$this->db->prepare($sql); $s->execute($args); return $s->fetch(PDO::FETCH_ASSOC);
    }
};
$now=time(); $token=str_repeat('1',64); $node='0010203040'; $net='aa00112233445566';
$s=$db->prepare('INSERT INTO box_relay_devices(network_id,node_id,token_hash,issued_at,expires_at) VALUES(?,?,?,?,?)');
$s->execute([$net,$node,hash('sha256',$token),$now,$now+90]);
$identity=BoxRelayDirectory::authenticate($adapter,$token);
checkRelayMysql($identity['network_id']===$net && $identity['node_id']===$node,'device token scope');
try {
    BoxRelayDirectory::authenticate($adapter,str_repeat('2',64));
    throw new RuntimeException('unknown bearer accepted');
} catch (\App\Helpers\DesktopApiException $e) { checkRelayMysql($e->httpStatus===401,'bad identity response'); }
$items=[];
for ($i=0;$i<16;++$i) {
    $items[]=['id'=>sprintf('%032x',$i),'at'=>$now,'incident'=>str_repeat('d',32),'kind'=>'direct_failed',
        'peer'=>'aa33445566','reason'=>'unreachable','latency_ms'=>60000];
}
$body=json_encode(['events'=>$items],JSON_THROW_ON_ERROR);
$body.=str_repeat(' ',BoxRelayEventService::BODY_BYTES-strlen($body));
$svc=new BoxRelayEventService($db);
memory_reset_peak_usage(); $base=memory_get_usage();
checkRelayMysql($svc->ingest($identity,$body,$now)===['accepted'=>16,'duplicates'=>0],'max-size request with native prepares');
$delta=memory_get_peak_usage()-$base;
checkRelayMysql($svc->ingest($identity,$body,$now)===['accepted'=>0,'duplicates'=>16],'idempotency');
$settings=new class { public function runtimeConfig() { return ['model'=>'offline','daily_limit'=>1,'api_key'=>'synthetic']; }};
$worker=new BoxRelayDiagnosis($db);
$response=static fn()=>['choices'=>[['finish_reason'=>'stop','message'=>['content'=>json_encode([
    'basis'=>'direct_failed','hypothesis'=>'unknown','confidence'=>'low','check'=>'observe',
])]]]];
checkRelayMysql($worker->work($settings,$response,$now+181)==='complete','InnoDB paid-call lease (simulated provider)');
checkRelayMysql(count($worker->recent($net,$now+181))===1 && (int)$worker->daily($net,$now)[0]['n']===16,'tenant timeline and daily totals');
$worker->purge($now+31*86400);
checkRelayMysql($svc->purge($now+8*86400)===16,'prune');
echo "PASS socket-only MySQL migration, native PDO, scoped token, max batch, deduplication, mock analysis, retention. CLI ingest PHP allocation peak increment {$delta} bytes.\n";
