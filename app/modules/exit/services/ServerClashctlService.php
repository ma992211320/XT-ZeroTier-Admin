<?php
namespace App\Services;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/DesktopApiException.php';
use App\Helpers\Schema;
use App\Helpers\DesktopApiException as Fault;

/** Commands are claimed by the authenticated server agent, never executed by PHP. */
class ServerClashctlService {
    private $db;
    public function __construct($db) {
        $this->db = $db;
        // The realtime endpoint is called each second. Run migrations only when needed,
        // rather than issuing the global schema's ALTER statements on every heartbeat.
        try { $db->fetchOne('SELECT m.clashctl_seen_at, c.phase, c.progress_seq, c.progress_at FROM server_metrics m LEFT JOIN server_clashctl_commands c ON c.server_id = m.server_id LIMIT 1'); }
        catch (\PDOException $e) {
            if (!in_array($e->getCode(), ['42S02', '42S22'], true)) { throw $e; }
            Schema::ensure($db);
        }
    }

    public static function parameters($action, array $input) {
        $out = [];
        $fields = [
            'install' => [], 'refresh' => [], 'start' => [], 'stop' => [],
            'node' => ['group', 'node'], 'delay' => ['group'], 'mode' => ['mode'],
            'sub-add' => ['name', 'url'], 'sub-delete' => ['name'],
            'sub-use' => ['name'], 'sub-update' => ['name'],
        ];
        if (!isset($fields[$action])) { throw new Fault('INVALID_INPUT', '不支持的操作', 400); }
        foreach ($fields[$action] as $field) {
            $v = trim((string) ($input[$field] ?? ''));
            if ($v === '' || strlen($v) > ($field === 'url' ? 4096 : 512) || preg_match('/[\x00-\x1f\x7f]/', $v) || $v[0] === '-') {
                throw new Fault('INVALID_INPUT', '请填写有效的' . ['group'=>'策略组', 'node'=>'线路', 'mode'=>'模式', 'name'=>'订阅名称', 'url'=>'订阅链接'][$field], 400);
            }
            $out[$field] = $v;
        }
        if ($action === 'mode' && !in_array($out['mode'], ['rule', 'global', 'direct'], true)) { throw new Fault('INVALID_INPUT', '代理模式无效', 400); }
        if ($action === 'sub-add') {
            $url = parse_url($out['url']);
            if (!$url || !in_array($url['scheme'] ?? '', ['https', 'http'], true) || empty($url['host']) || isset($url['user']) || isset($url['pass'])) {
                throw new Fault('INVALID_INPUT', '订阅链接必须是 HTTP 或 HTTPS 地址', 400);
            }
        }
        return $out;
    }

    private function expire($serverId) {
        $this->db->execute("UPDATE server_clashctl_commands SET state = 'done', ok = 0, output = '操作超时，请刷新状态确认服务器实际结果后重试', params_json = '{}', done_at = NOW()
            WHERE server_id = ? AND ((state = 'pending' AND created_at < NOW() - INTERVAL 5 MINUTE) OR (state = 'sent' AND sent_at < NOW() - INTERVAL 15 MINUTE))", [$serverId]);
    }

    public function status($serverId) {
        if (!$this->db->fetchOne('SELECT id FROM servers WHERE id = ?', [$serverId])) { throw new Fault('NOT_FOUND', '服务器不存在', 404); }
        $this->expire($serverId);
        $row = $this->db->fetchOne('SELECT clashctl_json, clashctl_reported_at, clashctl_seen_at, TIMESTAMPDIFF(SECOND, clashctl_seen_at, NOW()) AS channel_age, TIMESTAMPDIFF(SECOND, clashctl_reported_at, NOW()) AS age FROM server_metrics WHERE server_id = ?', [$serverId]);
        $state = json_decode((string) ($row['clashctl_json'] ?? ''), true);
        $command = $this->db->fetchOne('SELECT id, action, state, phase, ok, output, created_at, sent_at, progress_at, done_at FROM server_clashctl_commands WHERE server_id = ? ORDER BY id DESC LIMIT 1', [$serverId]);
        return ['snapshot' => is_array($state) ? $state : null, 'reported_at' => $row['clashctl_reported_at'] ?? null,
            'stale' => !$row || $row['age'] === null || (int) $row['age'] > 180,
            'realtime' => !empty($row['clashctl_seen_at']),
            'realtime_connected' => isset($row['channel_age']) && (int) $row['channel_age'] <= 20,
            'command' => $command ?: null];
    }

    public function queue($serverId, $action, array $input, $userId) {
        $params = self::parameters($action, $input);
        $status = $this->status($serverId);
        if ($status['stale'] || !is_array($status['snapshot']) || !is_bool($status['snapshot']['installed'] ?? null)) {
            throw new Fault('OFFLINE', '等待服务器代理检测上报；请确认监控在线，旧版采集服务会自动更新', 409);
        }
        if ($status['realtime'] && !$status['realtime_connected']) { throw new Fault('OFFLINE', '服务器实时通道已断开，正在等待重连', 409); }
        if ($action !== 'install' && !$status['snapshot']['installed']) { throw new Fault('NOT_INSTALLED', '请先安装 clashctl', 409); }
        if ($action === 'install' && $status['snapshot']['installed']) { throw new Fault('INSTALLED', '已安装 clashctl，请直接管理', 409); }
        $this->db->beginTransaction();
        try {
            $this->db->fetchOne('SELECT server_id FROM server_metrics WHERE server_id = ? FOR UPDATE', [$serverId]);
            if ($this->db->fetchOne("SELECT id FROM server_clashctl_commands WHERE server_id = ? AND state IN ('pending', 'sent') LIMIT 1", [$serverId])) {
                throw new Fault('BUSY', '这台服务器还有操作正在执行，请等待结果', 409);
            }
            $this->db->execute("INSERT INTO server_clashctl_commands (server_id, action, params_json, created_by) VALUES (?, ?, ?, ?)",
                [$serverId, $action, json_encode($params, JSON_UNESCAPED_UNICODE), $userId]);
            $id = (int) $this->db->lastInsertId();
            $this->db->commit();
            return ['id' => $id];
        } catch (\Throwable $e) { $this->db->rollBack(); throw $e; }
    }

    public function sync($serverId, array $data) {
        if (!empty($data['heartbeat']) || isset($data['progress'])) {
            $this->db->execute('UPDATE server_metrics SET clashctl_seen_at = NOW() WHERE server_id = ?', [$serverId]);
            $this->expire($serverId);
        }
        if (isset($data['snapshot']) && is_array($data['snapshot'])) {
            $snapshot = self::snapshot($data['snapshot']);
            $json = json_encode($snapshot, JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE);
            if (strlen($json) > 524288) { throw new Fault('TOO_LARGE', '代理状态过大', 422); }
            $this->db->execute('UPDATE server_metrics SET clashctl_json = ?, clashctl_reported_at = NOW() WHERE server_id = ?', [$json, $serverId]);
        }
        if (isset($data['result']) && is_array($data['result'])) {
            $r = $data['result'];
            $this->db->execute("UPDATE server_clashctl_commands SET state = 'done', phase = 'done', ok = ?, output = ?, params_json = '{}', done_at = NOW(), progress_at = NOW() WHERE id = ? AND server_id = ? AND state = 'sent'",
                [!empty($r['ok']) ? 1 : 0, self::output($r['output'] ?? ''), (int) ($r['id'] ?? 0), $serverId]);
        }
        if (isset($data['progress']) && is_array($data['progress'])) {
            $p = $data['progress'];
            $phase = ($p['phase'] ?? '') === 'received' ? 'received' : 'running';
            $seq = max(0, min(2147483647, (int) ($p['seq'] ?? 0)));
            $this->db->execute("UPDATE server_clashctl_commands SET phase = ?, output = ?, progress_seq = ?, progress_at = NOW()
                WHERE id = ? AND server_id = ? AND state = 'sent' AND progress_seq < ?",
                [$phase, self::output($p['output'] ?? ''), $seq, (int) ($p['id'] ?? 0), $serverId, $seq]);
        }
        if (!empty($data['report_only'])) { return ['command' => null]; }
        // One claim only. Lost responses expire; commands with side effects are never replayed automatically.
        $row = $this->db->fetchOne("SELECT id, action, params_json FROM server_clashctl_commands WHERE server_id = ? AND state = 'pending' ORDER BY id LIMIT 1", [$serverId]);
        if (!$row) { return ['command' => null]; }
        if (!$this->db->execute("UPDATE server_clashctl_commands SET state = 'sent', phase = '', sent_at = NOW(), params_json = '{}' WHERE id = ? AND server_id = ? AND state = 'pending'", [(int) $row['id'], $serverId])) { return ['command' => null]; }
        return ['command' => ['id' => (int) $row['id'], 'action' => $row['action'], 'params' => json_decode($row['params_json'], true) ?: []]];
    }

    public static function output($text) {
        $text = preg_replace('/\x1b\[[0-?]*[ -\/]*[@-~]/', '', (string) $text);
        $text = preg_replace('~https?://[^\s<>"\x27]+~iu', '[链接已隐藏]', $text);
        return mb_substr($text, -16000);
    }

    /** Keep only UI fields; config secrets and subscription credentials never enter snapshots. */
    public static function snapshot(array $data) {
        $text = static function ($v, $max = 512) { return mb_substr(preg_replace('/[\x00-\x08\x0b-\x1f\x7f]/u', '', (string) $v), 0, $max); };
        $out = ['installed' => is_bool($data['installed'] ?? null) ? $data['installed'] : null,
            'running' => ($data['running'] ?? false) === true, 'mode' => in_array($data['mode'] ?? '', ['rule','global','direct'], true) ? $data['mode'] : '',
            'current' => $text($data['current'] ?? ''), 'error' => $text($data['error'] ?? ''), 'groups' => [], 'profiles' => []];
        foreach (array_slice((array) ($data['groups'] ?? []), 0, 100) as $g) {
            if (!is_array($g)) { continue; }
            $out['groups'][] = ['name' => $text($g['name'] ?? ''), 'type' => $text($g['type'] ?? ''), 'now' => $text($g['now'] ?? ''),
                'all' => array_map($text, array_slice((array) ($g['all'] ?? []), 0, 2000))];
        }
        foreach (array_slice((array) ($data['profiles'] ?? []), 0, 200) as $p) {
            if (!is_array($p)) { continue; }
            $out['profiles'][] = ['name' => $text($p['name'] ?? ''), 'updated' => $text($p['updated'] ?? '')];
        }
        return $out;
    }
}
