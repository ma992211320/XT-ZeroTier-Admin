<?php
require_once dirname(__DIR__,2).'/app/modules/network/services/BoxRelayEventService.php';
use App\Services\BoxRelayEventService as Events;
use App\Services\BoxRelayDiagnosis as Diagnosis;
use App\Helpers\DesktopApiException;

function expectEvent($ok, string $why): void { if (!$ok) { throw new RuntimeException($why); } }
function failsEvent(callable $work, int $status): void {
    try { $work(); } catch (DesktopApiException $e) {
        expectEvent($e->httpStatus === $status, 'unexpected rejection: '.$e->errorCode); return;
    }
    throw new RuntimeException('expected rejection');
}
function eventDb(string $dsn='sqlite::memory:'): PDO {
    $db=new PDO($dsn,null,null,[PDO::ATTR_ERRMODE=>PDO::ERRMODE_EXCEPTION]);
    $db->exec('PRAGMA busy_timeout=4000');
    return $db;
}
function eventSchema(PDO $db): void {
    $db->exec('CREATE TABLE box_relay_events(id INTEGER PRIMARY KEY AUTOINCREMENT,network_id TEXT,node_id TEXT,event_id TEXT,incident_id TEXT,occurred_at INT,received_at INT,kind TEXT,peer_id TEXT,relay_id TEXT,reason TEXT,latency_ms INT, UNIQUE(network_id,node_id,event_id))');
    $db->exec('CREATE TABLE box_relay_event_budgets(node_id TEXT PRIMARY KEY,day_start INT,accepted INT DEFAULT 0,minute_start INT DEFAULT 0,requests INT DEFAULT 0)');
    $db->exec('CREATE TABLE box_relay_event_days(network_id TEXT,node_id TEXT,day_start INTEGER,kind TEXT,event_count INTEGER, PRIMARY KEY(network_id,day_start,node_id,kind))');
    $db->exec("CREATE TABLE box_relay_diagnoses(network_id TEXT,node_id TEXT,incident_id TEXT,created_at INTEGER,ready_at INTEGER,claimed_at INTEGER DEFAULT 0,state TEXT DEFAULT 'pending',facts_json TEXT,result_json TEXT,PRIMARY KEY(network_id,node_id,incident_id))");
    $db->exec('CREATE TABLE box_relay_ai_budget(id INTEGER PRIMARY KEY,day_start INTEGER DEFAULT 0,calls INTEGER DEFAULT 0,lease_until INTEGER DEFAULT 0)');
    $db->exec('INSERT INTO box_relay_ai_budget(id) VALUES(1)');
}
function eventBatch(array $list): string { return json_encode(['events'=>$list], JSON_THROW_ON_ERROR); }
function deviceFor(string $network, int $now): array { return ['network_id'=>$network,'node_id'=>'fedcba0123','expires_at'=>$now+864000]; }
$now=1800000500;
$net='abcdef1234567890';
$second='abcdef1234567891';
$device=deviceFor($net,$now);
$event=['id'=>str_repeat('a',32),'incident'=>str_repeat('f',32),'at'=>$now,'kind'=>'direct_failed','peer'=>'0123456789','reason'=>'timeout'];
$body=eventBatch([$event]);
$db=eventDb(); eventSchema($db);
$events=new Events($db);
$good=$events->ingest($device,$body,$now);
expectEvent($good===['accepted'=>1,'duplicates'=>0],'ingest');
expectEvent($events->ingest($device,eventBatch([$event,$event]),$now+1)===['accepted'=>0,'duplicates'=>2],'idempotent retry');
failsEvent(fn()=>$events->ingest($device,eventBatch([array_merge($event,['reason'=>'io'])]),$now+2),409);
failsEvent(fn()=>$events->ingest($device,json_encode(['node'=>'0000000000','events'=>[$event]]),$now+3),422);
failsEvent(fn()=>$events->ingest($device,eventBatch([array_merge($event,['text'=>'secret'])]),$now+4),422);
failsEvent(fn()=>$events->ingest($device,eventBatch([array_merge($event,['at'=>$now+1000])]),$now+5),422);
failsEvent(fn()=>$events->ingest($device,$body,$now+6),429);
failsEvent(fn()=>$events->ingest(array_merge($device,['expires_at'=>$now]),$body,$now),403);
failsEvent(fn()=>$events->ingest($device,str_repeat(' ',16385),$now),413);
expectEvent(count($events->timeline($net,0,$now))===1 && !$events->timeline($second,0,$now),'network isolation');
$rows=$events->timeline($net,0,$now);
expectEvent(!$events->timeline($net,(int)$rows[0]['id'],$now), 'cursor excludes last row');
$db->exec("UPDATE box_relay_event_budgets SET accepted=199,requests=0");
$b=array_merge($event,['id'=>str_repeat('b',32)]);
$c=array_merge($event,['id'=>str_repeat('c',32)]);
failsEvent(fn()=>$events->ingest(deviceFor($second,$now),eventBatch([$b,$c]),$now),429);
expectEvent(!$events->timeline($second,0,$now),'whole batch rolled back and cap spans networks');
expectEvent($events->ingest(deviceFor($second,$now),eventBatch([$b]),$now)['accepted']===1,'final slot');
expectEvent($events->ingest(deviceFor($second,$now),eventBatch([$b]),$now)['duplicates']===1,'duplicate at full quota');
$later=$now+7*86400;
expectEvent(!$events->timeline($net,0,$later),'retention at read');
expectEvent($events->purge($later)===2, 'purge details');
expectEvent((int)$db->query('SELECT COUNT(*) FROM box_relay_event_budgets')->fetchColumn()===0, 'purge budgets');
// Race two networks for the same device's last daily slot.
if (function_exists('pcntl_fork')) {
    $file=tempnam(sys_get_temp_dir(),'xt-relay-events-');
    try {
        $dsn='sqlite:'.$file;
        $a=eventDb($dsn); eventSchema($a);
        $stmt=$a->prepare('INSERT INTO box_relay_event_budgets(node_id,day_start,accepted) VALUES (?,?,199)');
        $stmt->execute([$device['node_id'],intdiv($now,86400)*86400]); unset($a,$stmt);
        $children=[];
        foreach ([$net,$second] as $nwid) {
            $pid=pcntl_fork();
            if ($pid===0) {
                try { (new Events(eventDb($dsn)))->ingest(deviceFor($nwid,$now),$body,$now); exit(0); }
                catch(DesktopApiException $e) { exit($e->httpStatus===429 ? 3 : 5); }
            }
            expectEvent($pid>0,'fork failed'); $children[]=$pid;
        }
        $statuses=[];
        foreach ($children as $pid) { pcntl_waitpid($pid,$status); $statuses[]=pcntl_wexitstatus($status); }
        sort($statuses); expectEvent($statuses===[0,3], 'racing writes exceeded final quota or both failed');
        expectEvent((int)eventDb($dsn)->query('SELECT COUNT(*) FROM box_relay_events')->fetchColumn()===1,'race count');
    } finally { unlink($file); }
}
echo "PASS ownership scope, strict schema, deduplication, quotas, atomic batches, concurrent daily cap, cursor and retention\n";

// Each test uses only synthetic fixtures. Provider recursion models a second worker
// arriving while the first is waiting for upstream; no external request is made.
$db=eventDb(); eventSchema($db);
$events=new Events($db); $ai=new Diagnosis($db);
$settings=new class {
    public int $limit=1;
    public bool $enabled=true;
    public function runtimeConfig(): ?array {
        return $this->enabled ? ['model'=>'test-model','api_key'=>'offline-example-secret','daily_limit'=>$this->limit] : null;
    }
};
$calls=0;
$hypothesis=['hypothesis'=>'path_instability','confidence'=>'low','basis'=>'direct_failed','check'=>'compare_paths'];
$transport=static function($cfg,$request) use (&$calls,$event,$device,$net,$settings,$ai,$hypothesis,$now) {
    ++$calls;
    expectEvent($ai->work($settings,static fn()=>throw new RuntimeException('second worker entered'),$now+210)==='limited','single global worker');
    $json=json_encode($request,JSON_THROW_ON_ERROR);
    foreach ([$net,$event['id'],$event['incident'],$event['peer'],$device['node_id'],(string)$now,$cfg['api_key']] as $sensitive) {
        expectEvent(!str_contains($json,$sensitive),'provider input contained an identifier');
    }
    $facts=json_decode($request['messages'][1]['content'],true,8,JSON_THROW_ON_ERROR);
    expectEvent(array_keys($facts)===['event_counts','reason_counts','observed_span_s','reported_state'],'only redacted aggregate fields');
    expectEvent($facts['event_counts']['direct_failed']===1 && $facts['reported_state']==='open','selected relay cannot confirm recovery');
    return ['choices'=>[['finish_reason'=>'stop','message'=>['content'=>json_encode($hypothesis)]]]];
};
$recovered=array_merge($event,['id'=>str_repeat('0',32),'kind'=>'business_restored','at'=>$now+5,'reason'=>'ok']);
$events->ingest($device,eventBatch([$event,$recovered]),$now+5);
$events->ingest($device,eventBatch([$event,$recovered]),$now+6);
expectEvent($ai->work($settings,$transport,$now+181)==='idle','quiet period');
expectEvent($ai->work($settings,$transport,$now+190)==='short_recovery' && $calls===0,'short recovered incident incurs no cost');
expectEvent((int)$db->query('SELECT SUM(event_count) FROM box_relay_event_days')->fetchColumn()===2,'aggregate ignores duplicates');
$one=array_merge($event,['id'=>str_repeat('b',32),'incident'=>str_repeat('1',32)]);
$two=array_merge($event,['id'=>str_repeat('c',32),'incident'=>str_repeat('2',32)]);
$selected=array_merge($one,['id'=>str_repeat('d',32),'kind'=>'relay_selected','relay'=>'9999999999']);
$events->ingest($device,eventBatch([$one,$two,$selected]),$now+10);
$settings->enabled=false;
expectEvent($ai->work($settings,$transport,$now+210)==='disabled','disabled AI honors existing settings');
$settings->enabled=true;
expectEvent($ai->work($settings,$transport,$now+210)==='complete' && $calls===1,'record classified result');
expectEvent($ai->work($settings,$transport,$now+211)==='limited','global site UTC quota');
expectEvent(count($ai->recent($net,$now+211))===2 && $ai->recent($second,$now+211)===[],'summaries scoped by network');
$row=$db->query("SELECT facts_json,result_json FROM box_relay_diagnoses WHERE state='complete'")->fetch(PDO::FETCH_ASSOC);
expectEvent(json_decode($row['result_json'],true)===$hypothesis && strlen($row['facts_json'])+strlen($row['result_json'])<1024,'bounded structured summary');
$settings->limit=2;
$unexpected=static fn()=>['choices'=>[['finish_reason'=>'stop','message'=>['content'=>'{"execute":"sensitive output"}']]]];
expectEvent($ai->work($settings,$unexpected,$now+220)==='failed','unknown output rejected');
expectEvent($ai->work($settings,$unexpected,$now+221)==='idle','no replay after provider failure');
expectEvent((int)$db->query('SELECT calls FROM box_relay_ai_budget')->fetchColumn()===2,'failed attempts charged');
expectEvent(!$db->query("SELECT result_json FROM box_relay_diagnoses WHERE state='failed'")->fetchColumn(),'no raw provider data persisted');
expectEvent(count($ai->daily($net,$now))===3 && !$ai->daily($second,$now),'daily counts scoped by network');
$ai->purge($now+30*86400);
expectEvent(!$db->query('SELECT COUNT(*) FROM box_relay_event_days')->fetchColumn() && !$db->query('SELECT COUNT(*) FROM box_relay_diagnoses')->fetchColumn(),'30 UTC dates of aggregates and summaries');

$db=eventDb(); eventSchema($db); $events=new Events($db);
for ($batch=0; $batch<5; ++$batch) {
    $items=[];
    for ($j=0; $j<16; ++$j) {
        $id=sprintf('%032x',$batch*16+$j);
        $items[]=array_merge($event,['id'=>$id,'incident'=>$id]);
    }
    $events->ingest($device,eventBatch($items),$now);
}
expectEvent((int)$db->query('SELECT COUNT(*) FROM box_relay_diagnoses')->fetchColumn()===Diagnosis::QUEUE_LIMIT,'hard queue ceiling');
expectEvent((int)$db->query('SELECT COUNT(*) FROM box_relay_events')->fetchColumn()===80,'overflow preserves evidence');
echo "PASS incident aggregation, short recovery, redaction, single worker, no AI actions, model failure, site quota, 30-day retention and bounded queue\n";

define('APP_DIR',dirname(__DIR__,2).'/app');
define('DB_DIR',dirname(__DIR__,2).'/db');
// A private template rendering with synthetic evidence. Do this before loading
// the site's Connection class, which the optional admin navigation examines.
require_once APP_DIR.'/common/helpers/Security.php';
$network=['name'=>'<test-network>','id'=>8];
$events=[]; $unavailable=false; $nextBefore=null; $daily=[];
$analyses=[['facts_json'=>json_encode(['event_counts'=>['direct_failed'=>2],'observed_span_s'=>200]),
    'result_json'=>json_encode($hypothesis),'state'=>'complete','created_at'=>$now,'incident_id'=>str_repeat('e',32),'node_id'=>$device['node_id']]];
ob_start();
include APP_DIR.'/modules/network/views/admin/relay_events.php';
$page=ob_get_clean();
expectEvent(str_contains($page,'设备上报实测') && str_contains($page,'DeepSeek 推测') && str_contains($page,'原路径可能不稳定')
    && str_contains($page,'&lt;test-network&gt;') && !str_contains($page,'<test-network>'),'timeline renders separate, escaped evidence and inference');
require_once APP_DIR.'/modules/network/controllers/BoxRelayEventController.php';
$slotTest=sys_get_temp_dir().'/xtbox-event-slot-test-'.bin2hex(random_bytes(12));
$controller=new BoxRelayEventController();
$acquire=new ReflectionMethod($controller,'acquireSlot');
$slots=[];
try {
    for ($i=0;$i<4;++$i) { $slots[]=$acquire->invoke($controller,$slotTest); }
    failsEvent(fn()=>$acquire->invoke($controller,$slotTest),429);
    fclose(array_pop($slots));
    failsEvent(fn()=>$acquire->invoke($controller,$slotTest),429);
    usleep(270000);
    $slots[]=$acquire->invoke($controller,$slotTest);
    expectEvent(count(glob($slotTest.'/*.lock'))===4,'bounded admission files');
} finally {
    foreach ($slots as $slot) { fclose($slot); }
    foreach (glob($slotTest.'/*.lock')?:[] as $file) { unlink($file); }
    if (is_dir($slotTest)) { rmdir($slotTest); }
}
echo "PASS four concurrent request slots, admission cooldown and fixed lock files\n";

$db=eventDb(); eventSchema($db); $events=new Events($db);
$day=intdiv($now,86400)*86400;
$edge=$day+5;
$fresh=array_merge($event,['id'=>str_repeat('5',32),'at'=>$edge]);
$lastHour=array_merge($event,['id'=>str_repeat('6',32),'at'=>$edge-7*86400]);
$stale=array_merge($event,['id'=>str_repeat('7',32),'at'=>$edge-7*86400-1]);
$mixed=eventBatch([$stale,$lastHour,$fresh]);
expectEvent($events->ingest($device,$mixed,$edge)===['accepted'=>2,'duplicates'=>0,'expired'=>1],'168h cutoff is per item and inclusive');
expectEvent($events->ingest($device,$mixed,$edge+1)===['accepted'=>0,'duplicates'=>1,'expired'=>2],'aging during retry cannot block a live sibling');
expectEvent($events->ingest($device,eventBatch([$stale]),$edge+1)===['accepted'=>0,'duplicates'=>0,'expired'=>1],'all expired yields terminal ack');
expectEvent((int)$db->query('SELECT accepted FROM box_relay_event_budgets')->fetchColumn()===2,'expiry and retransmission do not charge fresh storage');

$db=eventDb(); eventSchema($db); $events=new Events($db); $ai=new Diagnosis($db);
for ($d=0; $d<8; ++$d) {
    for ($first=0; $first<200; $first+=16) {
        $batch=[];
        $time=$day+$d*86400+intdiv($first,16)*15;
        for ($i=$first; $i<min(200,$first+16); ++$i) {
            $id=sprintf('%032x',$d*200+$i);
            $batch[]=array_merge($event,['id'=>$id,'at'=>$time,'kind'=>'candidate_tried']);
        }
        $network=($first%32===0) ? $net : $second;
        $events->ingest(deviceFor($network,$time),eventBatch($batch),$time);
        expectEvent((int)$db->query('SELECT COUNT(*) FROM box_relay_events')->fetchColumn()<=1400,'physical cap throughout quota rollover before cron');
    }
}
expectEvent((int)$db->query('SELECT COUNT(*) FROM box_relay_events')->fetchColumn()===1400,'200 x 7 retained rows across networks');
expectEvent($events->purge($time)===0,'hourly cleanup keeps all seven current dates');
$ai->purge($day+29*86400+86399);
expectEvent((int)$db->query('SELECT SUM(event_count) FROM box_relay_event_days')->fetchColumn()===1600,'all 30 in-window UTC dates survive cleanup');
$ai->purge($day+30*86400);
expectEvent((int)$db->query('SELECT SUM(event_count) FROM box_relay_event_days')->fetchColumn()===1400,'only oldest aggregate removed at midnight');
echo "PASS 168h offline window, partial expiry confirmation, UTC rollover hard cap and 30-date aggregate boundary\n";
