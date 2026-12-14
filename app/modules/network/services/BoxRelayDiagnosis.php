<?php
namespace App\Services;

use PDO;

require_once __DIR__.'/../../../common/services/DeepSeekCompletion.php';

/** The web request only records evidence. A separately budgeted cron worker
 * can ask DeepSeek to classify an incident; results never go to the relay. */
final class BoxRelayDiagnosis
{
    public const QUEUE_LIMIT = 64;
    public const HYPOTHESES = [
        'path_instability'=>'原路径可能不稳定', 'relay_unavailable'=>'候选中转可能不可用',
        'resource_pressure'=>'候选设备可能达到了资源限额', 'route_conflict'=>'可能存在路由冲突',
        'authorization'=>'设备授权可能失效', 'unknown'=>'现有证据不足以判断原因',
    ];
    public const CHECKS = [
        'compare_paths'=>'对比原路径与中转路径的业务探测', 'check_candidate'=>'核对候选节点在线状态',
        'check_limits'=>'查看中转设备的负载与限额', 'check_routes'=>'核对临时路由与网络范围',
        'check_membership'=>'核对设备授权有效期', 'observe'=>'观察后续业务实测结果',
    ];
    private PDO $pdo;

    public function __construct(PDO $pdo) { $this->pdo=$pdo; }

    private function q(string $sql,array $params=[])
    {
        $s=$this->pdo->prepare($sql);
        $s->execute($params);
        return $s;
    }

    private function lockQueue(): array
    {
        $this->q('UPDATE box_relay_ai_budget SET id=id WHERE id=1');
        // InnoDB locking reads see the latest committed state even if this
        // transaction acquired a repeatable-read snapshot while deduplicating.
        $lock=$this->pdo->getAttribute(PDO::ATTR_DRIVER_NAME)==='mysql' ? ' FOR UPDATE' : '';
        $row=$this->q('SELECT * FROM box_relay_ai_budget WHERE id=1'.$lock)->fetch(PDO::FETCH_ASSOC);
        if (!$row) { throw new \RuntimeException('Missing AI queue state'); }
        return $row;
    }

    /** Called within the event transaction, for newly inserted rows only. */
    public function observe(string $network,string $node,array $events,int $now): void
    {
        $day=intdiv($now,86400)*86400;
        $counts=[]; $incidents=[];
        foreach ($events as $event) {
            $kind=$event['kind']; $id=$event['incident'];
            $counts[$kind]=($counts[$kind]??0)+1;
            $opens=in_array($kind,['direct_failed','relay_failed','route_unavailable','capacity_limited','probe_failed'],true);
            $incidents[$id]=($incidents[$id]??false)||$opens;
        }
        ksort($counts);
        $mysql=$this->pdo->getAttribute(PDO::ATTR_DRIVER_NAME)==='mysql';
        $upsert=$mysql ? ' ON DUPLICATE KEY UPDATE event_count=event_count+VALUES(event_count)'
            : ' ON CONFLICT(network_id,day_start,node_id,kind) DO UPDATE SET event_count=event_count+excluded.event_count';
        foreach ($counts as $kind=>$count) {
            $this->q('INSERT INTO box_relay_event_days(network_id,node_id,day_start,kind,event_count) VALUES (?,?,?,?,?)'.$upsert,
                [$network,$node,$day,$kind,$count]);
        }
        $this->lockQueue();
        // A bounded locking read makes queue capacity precise across PHP workers.
        $lock=$mysql ? ' FOR UPDATE' : '';
        $queued=count($this->q("SELECT incident_id FROM box_relay_diagnoses WHERE state='pending' LIMIT ".self::QUEUE_LIMIT.$lock)->fetchAll(PDO::FETCH_COLUMN));
        foreach ($incidents as $incident=>$opens) {
            $key=[$network,$node,(string)$incident];
            $old=$this->q('SELECT state,created_at FROM box_relay_diagnoses WHERE network_id=? AND node_id=? AND incident_id=?'.$lock,$key)->fetch(PDO::FETCH_ASSOC);
            if ($old) {
                if ($old['state']==='pending') {
                    $ready=min($now+180,(int)$old['created_at']+600);
                    $this->q('UPDATE box_relay_diagnoses SET ready_at=? WHERE network_id=? AND node_id=? AND incident_id=?',
                        array_merge([$ready],$key));
                }
            } elseif ($opens && $queued<self::QUEUE_LIMIT) {
                $this->q('INSERT INTO box_relay_diagnoses(network_id,node_id,incident_id,created_at,ready_at) VALUES (?,?,?,?,?)',
                    array_merge($key,[$now,$now+180]));
                ++$queued;
            }
        }
    }

    /** No identifiers, free text, credentials, IPs or absolute timestamps leave this process. */
    private function facts(array $job,int $now): array
    {
        $rows=$this->q('SELECT kind,reason,COUNT(*) AS n,MIN(occurred_at) AS first_at,MAX(occurred_at) AS last_at
            FROM box_relay_events WHERE network_id=? AND node_id=? AND incident_id=? AND received_at>=?
            GROUP BY kind,reason', [$job['network_id'],$job['node_id'],$job['incident_id'],BoxRelayEventService::cutoff($now)])->fetchAll(PDO::FETCH_ASSOC);
        $kinds=[]; $reasons=[]; $first=null; $last=null; $failed=null; $recovered=null;
        foreach ($rows as $r) {
            if (!isset(BoxRelayEventService::KINDS[$r['kind']])) { continue; }
            $count=(int)$r['n'];
            $kinds[$r['kind']]=($kinds[$r['kind']]??0)+$count;
            if (isset(BoxRelayEventService::REASONS[$r['reason']??''])) {
                $reasons[$r['reason']]=($reasons[$r['reason']]??0)+$count;
            }
            $first=min($first??PHP_INT_MAX,(int)$r['first_at']);
            $last=max($last??0,(int)$r['last_at']);
            if (in_array($r['kind'],['direct_failed','relay_failed','probe_failed','capacity_limited','route_unavailable'],true)) {
                $failed=max($failed??0,(int)$r['last_at']);
            } elseif ($r['kind']==='business_restored') {
                $recovered=max($recovered??0,(int)$r['last_at']);
            }
        }
        return ['event_counts'=>$kinds,'reason_counts'=>$reasons,'observed_span_s'=>$last===null ? 0 : $last-$first,
            'reported_state'=>($failed!==null && ($recovered===null || $failed>$recovered))?'open':'resolved'];
    }

    private function claim(int $now,int $limit): ?array
    {
        $day=intdiv($now,86400)*86400;
        $this->pdo->beginTransaction();
        try {
            $quota=$this->lockQueue();
            $used=(int)$quota['day_start']===$day ? (int)$quota['calls'] : 0;
            $job=null;
            if ((int)$quota['lease_until']<=$now && $used<$limit) {
                // A crashed or timed-out paid request cannot be safely replayed.
                $this->q("UPDATE box_relay_diagnoses SET state='failed' WHERE state='running' AND claimed_at<=?",[$now-90]);
                $job=$this->q("SELECT network_id,node_id,incident_id,created_at FROM box_relay_diagnoses
                    WHERE state='pending' AND ready_at<=? ORDER BY ready_at,network_id,node_id,incident_id LIMIT 1",[$now])->fetch(PDO::FETCH_ASSOC) ?: null;
                if ($job) {
                    $key=[$job['network_id'],$job['node_id'],$job['incident_id']];
                    $facts=$this->facts($job,$now);
                    $failures=array_sum(array_intersect_key($facts['event_counts'],array_flip(['direct_failed','relay_failed','probe_failed','capacity_limited','route_unavailable'])));
                    if (!$failures || ($failures===1 && $facts['reported_state']==='resolved' && $facts['observed_span_s']<180)) {
                        $this->q('DELETE FROM box_relay_diagnoses WHERE network_id=? AND node_id=? AND incident_id=?',$key);
                        $job=['skipped'=>true];
                    } else {
                        $job['facts']=$facts;
                        $this->q("UPDATE box_relay_diagnoses SET state='running',claimed_at=?,facts_json=? WHERE network_id=? AND node_id=? AND incident_id=?",
                            array_merge([$now,json_encode($facts,JSON_THROW_ON_ERROR)],$key));
                        $this->q('UPDATE box_relay_ai_budget SET day_start=?,calls=?,lease_until=? WHERE id=1',[$day,$used+1,$now+90]);
                    }
                }
            }
            $this->pdo->commit();
            return $job;
        } catch (\Throwable $e) { $this->pdo->rollBack(); throw $e; }
    }

    /** One incident per worker invocation. Rate accounting includes provider errors. */
    public function work($settings, ?callable $transport=null, ?int $now=null): string
    {
        $now=$now??time();
        $ready=$this->q("SELECT 1 FROM box_relay_diagnoses WHERE state='pending' AND ready_at<=? LIMIT 1",[$now])->fetchColumn();
        if (!$ready) { return 'idle'; }
        $cfg=$settings->runtimeConfig();
        if (!$cfg) { return 'disabled'; }
        $job=$this->claim($now,min(24,max(1,(int)$cfg['daily_limit'])));
        if (!$job) { return 'limited'; }
        if (isset($job['skipped'])) { return 'short_recovery'; }
        $key=[$job['network_id'],$job['node_id'],$job['incident_id'],$now];
        $facts=[]; $result=null; $state='failed';
        try {
            $facts=$job['facts'];
            $payload=['model'=>$cfg['model'],'stream'=>false,'thinking'=>['type'=>'disabled'],'max_tokens'=>200,
                'response_format'=>['type'=>'json_object'],'messages'=>[
                    ['role'=>'system','content'=>'根据事件种类、原因计数和观测跨度推测组网故障。relay_selected 只代表选路，business_restored 才表示业务验证成功。只返回 JSON。hypothesis 只能取 '.implode(',',array_keys(self::HYPOTHESES)).'；basis 取一个有记录的事件种类作为依据；confidence 取 low 或 medium；check 只能取 '.implode(',',array_keys(self::CHECKS)).'。缺乏证据用 unknown。'],
                    ['role'=>'user','content'=>json_encode($facts,JSON_THROW_ON_ERROR)],
                ]];
            $answer=DeepSeekCompletion::json($cfg,$payload,$transport);
            if (count($answer)!==4 || !is_string($answer['hypothesis']??null) || !isset(self::HYPOTHESES[$answer['hypothesis']])
                || !is_string($answer['check']??null) || !isset(self::CHECKS[$answer['check']])
                || !is_string($answer['basis']??null) || !isset($facts['event_counts'][$answer['basis']])
                || !in_array($answer['confidence']??null,['low','medium'],true)) {
                throw new \RuntimeException('Unexpected model classification');
            }
            $result=json_encode($answer,JSON_THROW_ON_ERROR);
            $state='complete';
        } catch (\Throwable $ignored) {
            // Never persist the response, key or provider exception as diagnostic text.
        }
        $this->pdo->beginTransaction();
        try {
            $this->lockQueue();
            $this->q("UPDATE box_relay_diagnoses SET state=?,facts_json=?,result_json=?
                WHERE network_id=? AND node_id=? AND incident_id=? AND claimed_at=? AND state='running'",
                array_merge([$state,json_encode($facts,JSON_THROW_ON_ERROR),$result],$key));
            $this->q('UPDATE box_relay_ai_budget SET lease_until=0 WHERE id=1 AND lease_until=?',[$now+90]);
            $this->pdo->commit();
        } catch (\Throwable $e) { $this->pdo->rollBack(); throw $e; }
        return $state;
    }

    public function recent(string $network,int $now): array
    {
        return $this->q('SELECT node_id,incident_id,created_at,state,facts_json,result_json FROM box_relay_diagnoses
            WHERE network_id=? AND created_at>=? ORDER BY created_at DESC LIMIT 20',[$network,intdiv($now,86400)*86400-29*86400])->fetchAll(PDO::FETCH_ASSOC);
    }

    public function daily(string $network,int $now): array
    {
        return $this->q('SELECT day_start,kind,SUM(event_count) AS n FROM box_relay_event_days WHERE network_id=? AND day_start>=?
            GROUP BY day_start,kind ORDER BY day_start DESC,kind',[$network,intdiv($now,86400)*86400-29*86400])->fetchAll(PDO::FETCH_ASSOC);
    }

    public function purge(int $now): void
    {
        $start=intdiv($now,86400)*86400;
        $limit=$this->pdo->getAttribute(PDO::ATTR_DRIVER_NAME)==='mysql' ? ' LIMIT 2000' : '';
        $this->q('DELETE FROM box_relay_event_days WHERE day_start<?'.$limit,[$start-29*86400]);
        $this->q('DELETE FROM box_relay_diagnoses WHERE created_at<?'.$limit,[$start-29*86400]);
        $this->q("DELETE FROM box_relay_diagnoses WHERE state='pending' AND created_at<?",[$start-6*86400]);
        $this->q("UPDATE box_relay_diagnoses SET state='failed' WHERE state='running' AND claimed_at<=?",[$now-90]);
    }
}
