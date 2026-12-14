<?php
namespace App\Services;

use App\Helpers\DesktopApiException as Fault;
use PDO;

require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';
require_once __DIR__ . '/BoxRelayDiagnosis.php';

final class BoxRelayEventService
{
    public const BODY_BYTES = 16384;
    public const BATCH_SIZE = 16;
    public const DAILY_LIMIT = 200;
    public const PAGE_SIZE = 50;
    public const KINDS = [
        'direct_failed' => '原路径故障', 'relay_selected' => '选中中转，等待验证',
        'relay_failed' => '中转故障', 'direct_restored' => '恢复直连',
        'capacity_limited' => '达到资源上限', 'route_unavailable' => '暂无可用路径',
        'candidate_tried' => '尝试中转候选', 'probe_failed' => '候选探测失败', 'business_restored' => '原业务 TCP 端口握手成功',
    ];
    public const REASONS = [
        'timeout' => '连接超时', 'unreachable' => '无法到达', 'offline' => '离线',
        'busy' => '节点繁忙', 'rate_limit' => '达到限额', 'auth' => '身份校验失败',
        'expired' => '已过期', 'route_conflict' => '路由冲突', 'io' => '读写错误', 'ok' => '成功',
    ];
    private PDO $pdo;

    public function __construct(PDO $pdo) { $this->pdo = $pdo; }

    public static function cutoff(int $now): int
    {
        return intdiv($now, 86400) * 86400 - 6 * 86400;
    }

    private static function invalid(): Fault
    {
        return new Fault('INVALID_EVENT', '上报内容或时间范围无效', 422);
    }

    private function query(string $sql, array $params)
    {
        $q = $this->pdo->prepare($sql);
        $q->execute($params);
        return $q;
    }

    // This write also obtains the row lock before reading. All networks and all
    // tokens for the same physical ZeroTier identity share one budget.
    private function lockBudget(string $node, int $day): array
    {
        $upsert = $this->pdo->getAttribute(PDO::ATTR_DRIVER_NAME) === 'sqlite'
            ? ' ON CONFLICT(node_id) DO UPDATE SET node_id=excluded.node_id'
            : ' ON DUPLICATE KEY UPDATE node_id=VALUES(node_id)';
        $this->query('INSERT INTO box_relay_event_budgets (node_id,day_start) VALUES (?,?)' . $upsert, [$node,$day]);
        return $this->query('SELECT * FROM box_relay_event_budgets WHERE node_id=?', [$node])->fetch(PDO::FETCH_ASSOC);
    }

    private function admit(string $node, int $now): void
    {
        $minute = intdiv($now, 60) * 60;
        $this->pdo->beginTransaction();
        try {
            $budget = $this->lockBudget($node, intdiv($now,86400) * 86400);
            $used = (int)$budget['minute_start'] === $minute ? (int)$budget['requests'] : 0;
            if ($used >= 6) {
                throw new Fault('EVENT_RATE_LIMIT', '本分钟上报次数已达上限', 429, ['retry_after'=>$minute+60-$now]);
            }
            $this->query('UPDATE box_relay_event_budgets SET minute_start=?,requests=? WHERE node_id=?', [$minute,$used+1,$node]);
            $this->pdo->commit();
        } catch (\Throwable $e) {
            $this->pdo->rollBack();
            throw $e;
        }
    }

    private static function node($id): bool
    {
        return is_string($id) && preg_match('/^[a-f0-9]{10}$/D', $id) === 1;
    }

    private static function normalize($e, string $node, int $now): ?array
    {
        if (!is_array($e) || array_diff(array_keys($e), ['id','incident','at','kind','peer','relay','reason','latency_ms'])
            || strlen(json_encode($e, JSON_THROW_ON_ERROR)) > 1024
            || !is_string($e['id'] ?? null) || !preg_match('/^[a-f0-9]{32}$/D', $e['id'])
            || !is_string($e['incident'] ?? null) || !preg_match('/^[a-f0-9]{32}$/D', $e['incident'])
            || !is_int($e['at'] ?? null) || $e['at'] < 1 || $e['at'] > $now+60
            || !is_string($e['kind'] ?? null) || !isset(self::KINDS[$e['kind']])
            || !self::node($e['peer'] ?? null) || $e['peer'] === $node) {
            throw self::invalid();
        }
        $relay = $e['relay'] ?? null;
        $reason = $e['reason'] ?? null;
        $latency = $e['latency_ms'] ?? null;
        if (($relay !== null && (!self::node($relay) || $relay === $node || $relay === $e['peer']))
            || ($e['kind'] === 'relay_selected' && $relay === null)
            || ($reason !== null && (!is_string($reason) || !isset(self::REASONS[$reason])))
            || ($latency !== null && (!is_int($latency) || $latency < 0 || $latency > 60000))) {
            throw self::invalid();
        }
        // Device outboxes expire after 168 hours. A record can pass that
        // boundary in transit, so acknowledge it without losing newer siblings.
        if ($e['at'] < $now-7*86400) { return null; }
        return [$e['id'],$e['at'],$e['kind'],$e['peer'],$relay,$reason,$latency,$e['incident']];
    }

    public function ingest(array $device, string $raw, int $now): array
    {
        $node = $device['node_id'] ?? null;
        $network = $device['network_id'] ?? null;
        if (!self::node($node) || !is_string($network) || !preg_match('/^[a-f0-9]{16}$/D', $network)
            || (int)($device['expires_at'] ?? 0) <= $now) {
            throw new Fault('DEVICE_UNAUTHORIZED', '设备凭据无效或已过期', 403);
        }
        if (strlen($raw) > self::BODY_BYTES) {
            throw new Fault('BODY_TOO_LARGE', '单次上报内容过大', 413);
        }
        $this->admit($node, $now);
        try {
            $body = json_decode($raw, true, 5, JSON_THROW_ON_ERROR);
        } catch (\JsonException $e) {
            throw self::invalid();
        }
        if (!is_array($body) || array_keys($body) !== ['events'] || !is_array($body['events'])
            || !array_is_list($body['events']) || !$body['events'] || count($body['events']) > self::BATCH_SIZE) {
            throw self::invalid();
        }
        $events = [];
        $expired = 0;
        foreach ($body['events'] as $event) {
            $row = self::normalize($event,$node,$now);
            if ($row === null) { ++$expired; } else { $events[] = $row; }
        }
        $expiredResult = $expired ? ['expired'=>$expired] : [];
        if (!$events) { return ['accepted'=>0,'duplicates'=>0]+$expiredResult; }

        $day = intdiv($now,86400)*86400;
        $this->pdo->beginTransaction();
        try {
            $budget = $this->lockBudget($node, $day);
            $count = (int)$budget['day_start'] === $day ? (int)$budget['accepted'] : 0;
            if ($count === 0) {
                // Free the previous window before consuming the first slot of a new day.
                $this->query('DELETE FROM box_relay_events WHERE node_id=? AND received_at<?', [$node,self::cutoff($now)]);
            }
            $added = 0;
            $accepted = [];
            foreach ($events as $event) {
                [$id,$at,$kind,$peer,$relay,$reason,$latency,$incident] = $event;
                $row = $this->query('SELECT event_id,occurred_at,kind,peer_id,relay_id,reason,latency_ms,incident_id
                    FROM box_relay_events WHERE network_id=? AND node_id=? AND event_id=?', [$network,$node,$id])->fetch(PDO::FETCH_NUM);
                if ($row) {
                    $row[1] = (int)$row[1];
                    if ($row[6] !== null) { $row[6] = (int)$row[6]; }
                    if ($row !== $event) { throw new Fault('EVENT_ID_CONFLICT', '事件编号与已有内容冲突', 409); }
                    continue;
                }
                if ($count+$added >= self::DAILY_LIMIT) {
                    throw new Fault('EVENT_DAILY_LIMIT', '设备今日上报明细已达上限', 429, ['retry_after'=>$day+86400-$now]);
                }
                $this->query('INSERT INTO box_relay_events
                    (network_id,node_id,event_id,occurred_at,received_at,kind,peer_id,relay_id,reason,latency_ms,incident_id)
                    VALUES (?,?,?,?,?,?,?,?,?,?,?)', [$network,$node,$id,$at,$now,$kind,$peer,$relay,$reason,$latency,$incident]);
                ++$added;
                $accepted[] = ['kind'=>$kind,'incident'=>$incident];
            }
            $this->query('UPDATE box_relay_event_budgets SET day_start=?,accepted=? WHERE node_id=?', [$day,$count+$added,$node]);
            if ($accepted) {
                (new BoxRelayDiagnosis($this->pdo))->observe($network,$node,$accepted,$now);
            }
            $this->pdo->commit();
            return ['accepted'=>$added,'duplicates'=>count($events)-$added]+$expiredResult;
        } catch (\Throwable $e) {
            $this->pdo->rollBack();
            throw $e;
        }
    }

    public function timeline(string $network, int $before, int $now): array
    {
        $where = 'network_id=? AND received_at>=?';
        $params = [$network,self::cutoff($now)];
        if ($before > 0) { $where .= ' AND id<?'; $params[] = $before; }
        return $this->query('SELECT id,node_id,incident_id,occurred_at,received_at,kind,peer_id,relay_id,reason,latency_ms
            FROM box_relay_events WHERE '.$where.' ORDER BY id DESC LIMIT '.(self::PAGE_SIZE+1), $params)->fetchAll(PDO::FETCH_ASSOC);
    }

    public function purge(int $now): int
    {
        $cutoff = self::cutoff($now);
        $limit = $this->pdo->getAttribute(PDO::ATTR_DRIVER_NAME) === 'mysql' ? ' LIMIT 2000' : '';
        $removed = $this->query('DELETE FROM box_relay_events WHERE received_at<?'.$limit, [$cutoff])->rowCount();
        $this->query('DELETE FROM box_relay_event_budgets WHERE day_start<? AND minute_start<?'.$limit, [$cutoff,$cutoff]);
        return $removed;
    }
}
