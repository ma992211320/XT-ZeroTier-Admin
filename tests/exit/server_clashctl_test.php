<?php
define('APP_DIR', dirname(__DIR__, 2) . '/app');
require APP_DIR . '/modules/exit/services/ServerClashctlService.php';
use App\Services\ServerClashctlService as Service;
use App\Helpers\DesktopApiException as Fault;
(new ReflectionProperty(App\Helpers\Schema::class, 'ensured'))->setValue(null, true);
function check($v, $msg) { if (!$v) { throw new RuntimeException($msg); } }
function rejected(callable $fn, $error) { try { $fn(); } catch (Fault $e) { check($e->errorCode === $error, $e->getMessage()); return; } throw new RuntimeException('expected rejection: ' . $error); }

class ClashTestDb {
    public $state = ['installed'=>true, 'running'=>true]; public $age = 0; public $channelAge = null; public $commands = []; public $exists = true; public $saved;
    public function beginTransaction() {} public function commit() {} public function rollBack() {}
    public function lastInsertId() { return count($this->commands); }
    public function fetchOne($q, $p = []) {
        if (str_contains($q, 'FROM servers')) return $this->exists ? ['id'=>$p[0]] : false;
        if (str_contains($q, 'FROM server_metrics')) return ['server_id'=>$p[0]??0, 'clashctl_json'=>json_encode($this->state), 'clashctl_reported_at'=>'2026-10-28 20:00:00', 'clashctl_seen_at'=>$this->channelAge === null ? null : '2026-10-28 20:00:00', 'channel_age'=>$this->channelAge, 'age'=>$this->age];
        if (str_contains($q, 'FROM server_clashctl_commands')) {
            $rows = array_values(array_filter($this->commands, fn($r) => $r['server_id'] === $p[0]));
            if (str_contains($q, "state IN")) $rows = array_values(array_filter($rows, fn($r) => in_array($r['state'], ['pending','sent'], true)));
            if (str_contains($q, "state = 'pending'")) $rows = array_values(array_filter($rows, fn($r) => $r['state'] === 'pending'));
            if (str_contains($q, 'DESC')) $rows = array_reverse($rows);
            return $rows[0] ?? false;
        }
        throw new RuntimeException($q);
    }
    public function execute($q, $p = []) {
        if (str_contains($q, '操作超时')) return 0;
        if (str_contains($q, 'INSERT INTO server_clashctl_commands')) {
            $id = count($this->commands)+1; $this->commands[$id] = ['id'=>$id, 'server_id'=>$p[0], 'action'=>$p[1], 'params_json'=>$p[2], 'state'=>'pending', 'phase'=>'', 'progress_seq'=>0, 'ok'=>null, 'output'=>null]; return 1;
        }
        if (str_contains($q, 'SET clashctl_seen_at')) { $this->channelAge=0; return 1; }
        if (str_contains($q, 'UPDATE server_metrics')) { $this->saved=json_decode($p[0], true); return 1; }
        if (str_contains($q, 'SET phase = ?')) {
            $id=$p[3];
            if (!isset($this->commands[$id]) || $this->commands[$id]['server_id'] !== $p[4] || $this->commands[$id]['state'] !== 'sent' || $this->commands[$id]['progress_seq'] >= $p[5]) return 0;
            $this->commands[$id]['phase']=$p[0]; $this->commands[$id]['output']=$p[1]; $this->commands[$id]['progress_seq']=$p[2]; return 1;
        }
        if (str_contains($q, "SET state = 'sent'")) {
            if (!isset($this->commands[$p[0]]) || $this->commands[$p[0]]['server_id'] !== $p[1] || $this->commands[$p[0]]['state'] !== 'pending') return 0;
            $this->commands[$p[0]]['state']='sent'; $this->commands[$p[0]]['params_json']='{}'; return 1;
        }
        if (str_contains($q, "SET state = 'done'")) {
            if (!isset($this->commands[$p[2]]) || $this->commands[$p[2]]['server_id'] !== $p[3] || $this->commands[$p[2]]['state'] !== 'sent') return 0;
            $this->commands[$p[2]]['state']='done'; $this->commands[$p[2]]['ok']=$p[0]; $this->commands[$p[2]]['output']=$p[1]; return 1;
        }
        throw new RuntimeException($q);
    }
}

$db = new ClashTestDb; $svc = new Service($db);
check(Service::parameters('node',['group'=>'Proxy','node'=>'香港 | 1']) === ['group'=>'Proxy','node'=>'香港 | 1'], 'unicode names');
foreach ([['exec',[]], ['mode',['mode'=>'global;id']], ['node',['group'=>'--help','node'=>'x']], ['sub-add',['name'=>'a','url'=>'file:///etc/passwd']], ['sub-add',['name'=>'a','url'=>('https://' . implode(':', ['test-user', 'placeholder']) . '@example.test/s')]], ['sub-delete',['name'=>"a\nb"]]] as [$action,$params]) {
    rejected(fn()=>Service::parameters($action,$params), 'INVALID_INPUT');
}
$id = $svc->queue(1, 'sub-add', ['name'=>'主用','url'=>'https://example.com/sub?token=secret'], 5)['id'];
rejected(fn()=>$svc->queue(1,'stop',[],5), 'BUSY');
check($svc->sync(2,[])['command'] === null, 'another server cannot claim');
$cmd=$svc->sync(1,[])['command'];
check($cmd['id']===$id && $cmd['params']['url']==='https://example.com/sub?token=secret', 'claim retains URL for one authenticated response');
check($db->commands[$id]['params_json']==='{}', 'URL removed from queue after claim');
check($svc->sync(1,[])['command']===null, 'sent operation never replayed');
$svc->sync(1,['report_only'=>true,'progress'=>['id'=>$id,'phase'=>'received','seq'=>1,'output'=>'已收到']]);
check($db->commands[$id]['phase']==='received', 'receipt available before execution completes');
$svc->sync(1,['report_only'=>true,'progress'=>['id'=>$id,'phase'=>'running','seq'=>3,'output'=>"\033[31m下载 https://example.com/sub?token=secret\n"]]);
check($db->commands[$id]['phase']==='running' && !str_contains($db->commands[$id]['output'],'secret') && !str_contains($db->commands[$id]['output'],"\033"), 'intermediate output sanitized');
$svc->sync(1,['report_only'=>true,'progress'=>['id'=>$id,'phase'=>'received','seq'=>2,'output'=>'old']]);
check($db->commands[$id]['progress_seq']===3, 'out-of-order progress ignored');
$svc->sync(2,['report_only'=>true,'progress'=>['id'=>$id,'phase'=>'running','seq'=>99,'output'=>'forged']]);
check($db->commands[$id]['progress_seq']===3, 'progress is server-scoped');
$svc->sync(2,['result'=>['id'=>$id,'ok'=>true,'output'=>'forged']]);
check($db->commands[$id]['state']==='sent', 'another server cannot finish');
$svc->sync(1,['report_only'=>true,'result'=>['id'=>$id,'ok'=>true,'output'=>'done https://example.com/sub?token=secret']]);
check($db->commands[$id]['state']==='done' && !str_contains($db->commands[$id]['output'],'secret'), 'result saved and redacted');
$svc->sync(1,['result'=>['id'=>$id,'ok'=>false,'output'=>'replay']]);
check($db->commands[$id]['ok']===1, 'duplicate result is idempotent');
$svc->sync(1,['report_only'=>true,'progress'=>['id'=>$id,'phase'=>'running','seq'=>100,'output'=>'late']]);
check($db->commands[$id]['state']==='done' && !str_contains($db->commands[$id]['output'],'late'), 'late progress never overwrites completion');
$svc->queue(1,'start',[],5);
check($svc->sync(1,['report_only'=>true])['command']===null && $db->commands[2]['state']==='pending', 'report-only never consumes next command');
$s=Service::snapshot(['installed'=>true,'secret'=>'secret','profiles'=>[['name'=>'p','url'=>'https://secret']], 'groups'=>[['name'=>'Proxy','all'=>['a']]], 'current'=>'p']);
check(!isset($s['secret']) && !isset($s['profiles'][0]['url']), 'snapshot strips credentials');
$db->age=181; rejected(fn()=>$svc->queue(1,'stop',[],5), 'OFFLINE');
$db->age=0; $db->channelAge=21; rejected(fn()=>$svc->queue(1,'stop',[],5), 'OFFLINE');
$svc->sync(1,['heartbeat'=>true,'report_only'=>true]);
check($svc->status(1)['realtime_connected']===true, 'heartbeat reconnects realtime channel');
$db->age=0; $db->state=['installed'=>false]; $db->commands=[];
rejected(fn()=>$svc->queue(1,'start',[],5), 'NOT_INSTALLED');
check($svc->queue(1,'install',[],5)['id']===1, 'uninstalled server accepts install');
$db->state=['installed'=>true]; rejected(fn()=>$svc->queue(1,'install',[],5), 'INSTALLED');
$db->exists=false; rejected(fn()=>$svc->status(99), 'NOT_FOUND');
echo "PASS: validation, server isolation, ordered live progress, redaction, no replay, final-result precedence and realtime reconnect gating\n";
