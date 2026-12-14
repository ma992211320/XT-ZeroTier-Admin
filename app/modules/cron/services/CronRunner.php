<?php
namespace App\Services;

require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
require_once APP_DIR . '/common/services/NotificationService.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\NetworkLifecycle;
use App\Helpers\ZeroTierApi;

/**
 * 平台定时任务：补授权、节点到期、网络生命周期、上下线通知。
 * 模块：定时任务。由 /cron/run 或 CLI 调用。
 */
class CronRunner
{
    // 和 MeshDeviceService::ROUTER_ONLINE_SECONDS 一致，后台显示离线的同时发通知
    const ROUTER_ONLINE_SECONDS = 150;
    // 成员到期前多少天提醒
    const EXPIRY_REMIND_DAYS = 3;

    private $db;

    /**
     * @param mixed $db
     */
    public function __construct($db)
    {
        $this->db = $db;
        Schema::ensure($db);
    }

    /**
     * @param string $job frequent|hourly|all|auth|expiry|lifecycle|notify|names|project-diagnostics
     * @return array
     */
    public function run($job)
    {
        $job = strtolower(trim((string) $job));
        $out = ['job' => $job, 'ok' => true, 'parts' => []];

        if ($job === 'frequent' || $job === 'all' || $job === 'assist') {
            require_once APP_DIR . '/modules/assist/services/AssistAccessService.php';
            try {
                $out['parts']['assist'] = (new AssistAccessService($this->db))->expire();
            } catch (\Throwable $e) {
                $out['parts']['assist'] = ['errors' => 1];
                Security::log('协助端到期任务失败: ' . $e->getMessage(), 'error');
            }
        }

        if ($job === 'frequent' || $job === 'all' || $job === 'routers') {
            require_once APP_DIR . '/modules/router/services/RouterService.php';
            try {$out['parts']['routers']=(new RouterService($this->db))->reconcile();}
            catch (\Throwable $e) {$out['parts']['routers']=['errors'=>1];Security::log('路由器授权对账失败: '.get_class($e),'error');}
        }

        if ($job === 'frequent' || $job === 'all' || $job === 'auth') {
            $out['parts']['auth'] = $this->runAuth();
        }
        // 先记设备在网情况，接着的上下线检查直接用缓存里的成员列表
        if ($job === 'frequent' || $job === 'all' || $job === 'notify' || $job === 'seen') {
            $out['parts']['seen'] = $this->runDeviceSeen();
        }
        if ($job === 'frequent' || $job === 'all' || $job === 'notify') {
            $out['parts']['notify'] = $this->runNotify();
        }
        // 成员到期取消授权：每 5 分钟检查一次，到期后最多晚 5 分钟断开
        if ($job === 'frequent' || $job === 'all' || $job === 'expiry') {
            $out['parts']['expiry'] = $this->runExpiry();
        }
        if ($job === 'hourly' || $job === 'all' || $job === 'lifecycle') {
            $out['parts']['lifecycle'] = $this->runLifecycle();
        }
        if (in_array($job, ['frequent', 'hourly', 'all', 'project-diagnostics'], true)) {
            require_once APP_DIR . '/modules/projects/services/ProjectConnectionDiagnostics.php';
            try {
                $out['parts']['project_connection_diagnostics'] = ['deleted' => ProjectConnectionDiagnostics::prune($this->db)];
            } catch (\Throwable $e) {
                $out['parts']['project_connection_diagnostics'] = ['errors' => 1];
                Security::log('项目管理连接诊断清理失败: ' . get_class($e), 'error');
            }
        }
        if (in_array($job, ['hourly','all','relay-events'], true)) {
            require_once APP_DIR . '/modules/network/services/BoxRelayEventService.php';
            try {
                $now = time();
                $pdo = $this->db->getPdo();
                $out['parts']['relay_events'] = ['deleted'=>(new BoxRelayEventService($pdo))->purge($now)];
                (new BoxRelayDiagnosis($pdo))->purge($now);
            } catch (\PDOException $e) {
                // Running the website before the optional relay database migration is harmless.
                if ((string)$e->getCode() !== '42S02') { $out['parts']['relay_events'] = ['errors'=>1]; }
            }
            try {
                $this->db->execute('DELETE FROM box_relay_devices WHERE expires_at < ? LIMIT 2000', [time()-86400]);
            } catch (\PDOException $e) {
                if ((string)$e->getCode() !== '42S02') { $out['parts']['relay_directory'] = ['errors'=>1]; }
            }
        }
        if ($job === 'relay-diagnostics') {
            require_once APP_DIR . '/modules/network/services/BoxRelayEventService.php';
            require_once APP_DIR . '/modules/router/helpers/RouterAiSettings.php';
            try {
                $worker = new BoxRelayDiagnosis($this->db->getPdo());
                $out['parts']['relay_diagnostics'] = ['state'=>$worker->work(new \App\Helpers\RouterAiSettings($this->db))];
            } catch (\Throwable $e) {
                $out['parts']['relay_diagnostics'] = ['errors'=>1];
            }
        }
        // 项目云端：会员过期满 90 天的删光，待删的继续删
        if ($job === 'hourly' || $job === 'all' || $job === 'pmcloud') {
            require_once APP_DIR . '/modules/projects/services/ProjectCloudService.php';
            try {
                $out['parts']['pmcloud'] = (new ProjectCloudService($this->db))->sweep();
                require_once APP_DIR . '/modules/projects/services/ProjectCloudPlans.php';
                $out['parts']['pmcloud_plans'] = (new ProjectCloudPlans($this->db))->renewAll();
                require_once APP_DIR . '/modules/projects/services/ProjectCloudTraffic.php';
                $out['parts']['pmcloud_traffic'] = (new \App\Services\ProjectCloudTraffic($this->db))->renewAll();
            } catch (\Throwable $e) {
                $out['parts']['pmcloud'] = ['errors' => 1];
                Security::log('项目云端清理失败: ' . $e->getMessage(), 'error');
            }
        }
        if ($job === 'hourly' || $job === 'all' || $job === 'names') {
            $out['parts']['names'] = $this->runMemberNames();
        }
        if ($out['parts'] === []) {
            $out['ok'] = false;
            $out['message'] = '未知任务：请用 frequent 或 hourly';
        }
        return $out;
    }

    /**
     * @return array
     */
    public function runAuth()
    {
        $service = new PlatformMallService($this->db);
        $count = $service->processPendingNodeAuthorizations();
        Security::log('定时补授权完成: ' . $count, 'info');
        return ['authorized' => (int) $count];
    }

    /**
     * @return array
     */
    public function runExpiry()
    {
        $now = date('Y-m-d H:i:s');
        $expired = $this->db->fetchAll(
            'SELECT * FROM network_members WHERE authorization_status = 1 AND expiry_at IS NOT NULL AND expiry_at < ?',
            [$now]
        ) ?: [];

        $done = 0;
        $errors = 0;
        $orphaned = 0;
        $expiredByNetwork = [];
        foreach ($expired as $member) {
            try {
                $network = $this->db->fetchOne(
                    'SELECT * FROM networks WHERE network_id = ?',
                    [$member['network_id']]
                );
                if (!$network) {
                    // 网络已从网站删除，只剩成员记录：控制器上没东西可取消，直接标成未授权，
                    // 不然每小时都会把它算成一次错误
                    $this->db->execute(
                        'UPDATE network_members SET authorization_status = 0 WHERE network_id = ? AND member_id = ?',
                        [$member['network_id'], $member['member_id']]
                    );
                    Security::log('节点到期：网络 ' . $member['network_id'] . ' 已不存在，成员 ' . $member['member_id'] . ' 标记为未授权', 'info');
                    $orphaned++;
                    continue;
                }
                $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
                if (!$credentials) {
                    $errors++;
                    continue;
                }
                $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                $api->deauthorizeMember($network['network_id'], $member['member_id']);
                $this->db->execute(
                    'UPDATE network_members SET authorization_status = 0 WHERE network_id = ? AND member_id = ?',
                    [$member['network_id'], $member['member_id']]
                );
                $expiredByNetwork[$network['id']]['network'] = $network;
                $expiredByNetwork[$network['id']]['members'][] = $member;
                $done++;
            } catch (\Exception $e) {
                Security::log('节点到期取消授权失败: ' . $e->getMessage(), 'error');
                $errors++;
            }
        }
        if ($expired) {
            Security::log('节点到期检查完成: done=' . $done . ' orphaned=' . $orphaned . ' errors=' . $errors, 'info');
        }
        foreach ($expiredByNetwork as $group) {
            $this->sendExpiryList($group['network'], $group['members'], '成员已到期', '已到期，已自动取消授权');
        }
        $reminded = $this->remindExpiring();
        return ['expired' => count($expired), 'deauthorized' => $done, 'orphaned' => $orphaned, 'errors' => $errors, 'reminded' => $reminded];
    }

    /**
     * 到期前 EXPIRY_REMIND_DAYS 天内提醒一次；续期后到期时间变了会再提醒
     *
     * @return int
     */
    private function remindExpiring()
    {
        $rows = $this->db->fetchAll(
            'SELECT m.*, n.id AS net_db_id FROM network_members m
             JOIN networks n ON n.network_id = m.network_id
             WHERE m.authorization_status = 1 AND m.expiry_at IS NOT NULL
               AND m.expiry_at >= NOW() AND m.expiry_at < DATE_ADD(NOW(), INTERVAL ' . (int) self::EXPIRY_REMIND_DAYS . ' DAY)
               AND (m.expiry_reminded_at IS NULL OR m.expiry_reminded_at <> m.expiry_at)
               AND n.id IN (SELECT network_id FROM network_notifications WHERE is_enabled = 1 AND notify_on_expiry = 1)'
        ) ?: [];
        $groups = [];
        foreach ($rows as $m) {
            $groups[$m['net_db_id']][] = $m;
        }
        foreach ($groups as $netDbId => $members) {
            $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [$netDbId]);
            if (!$network) {
                continue;
            }
            $this->sendExpiryList($network, $members, '成员即将到期', self::EXPIRY_REMIND_DAYS . ' 天内到期，到期后会自动取消授权');
            foreach ($members as $m) {
                $this->db->execute('UPDATE network_members SET expiry_reminded_at = expiry_at WHERE id = ?', [$m['id']]);
            }
        }
        return count($rows);
    }

    /**
     * 同一网络的到期成员合成一条消息，避免一次刷很多条
     */
    private function sendExpiryList(array $network, array $members, $title, $note)
    {
        $content = "**网络名称**: {$network['name']}\n";
        $content .= "**说明**: {$note}\n";
        foreach (array_slice($members, 0, 30) as $m) {
            $name = trim((string) ($m['member_name'] ?? ''));
            $content .= '> ' . ($name !== '' ? $name . ' ' : '') . '`' . $m['member_id'] . '` 到期 ' . substr((string) $m['expiry_at'], 0, 16) . "\n";
        }
        if (count($members) > 30) {
            $content .= '> …… 共 ' . count($members) . " 台\n";
        }
        $content .= "**续期**: [打开网络详情](" . $this->siteUrl() . '/admin/network-detail/' . (int) $network['id'] . ")\n";
        \NotificationService::sendToNetwork((int) $network['id'], 'notify_on_expiry', $title, $content);
    }

    /**
     * @return array
     */
    public function runLifecycle()
    {
        $summary = NetworkLifecycle::run($this->db);
        return $summary;
    }

    /**
     * 网络和成员名称对账：以网站库为准写进控制器。
     * 入网、协助端、路由器等很多地方只往库里写名字，控制器上没有，其他面板就拉不到。
     *
     * @return array
     */
    public function runMemberNames()
    {
        $networks = $this->db->fetchAll("SELECT * FROM networks WHERE lifecycle_status = 'active'") ?: [];
        $updated = 0;
        $networksUpdated = 0;
        $errors = 0;
        foreach ($networks as $network) {
            $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
            if (!$credentials) {
                continue;
            }
            try {
                $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                $api->invalidateNetworkCache($network['network_id']);
                $info = $api->getNetworkInfo($network['network_id'], true);
                $dbName = htmlspecialchars_decode((string) $network['name'], ENT_QUOTES);
                if ($dbName !== '' && $dbName !== (string) ($info['name'] ?? '')) {
                    $api->updateNetwork($network['network_id'], ['name' => $dbName]);
                    $networksUpdated++;
                }
                $ztNames = [];
                foreach ($api->getMembers($network['network_id']) as $member) {
                    $ztNames[$member['nodeId']] = (string) ($member['name'] ?? '');
                }
                $rows = $this->db->fetchAll(
                    "SELECT member_id, member_name FROM network_members WHERE network_id = ? AND member_name IS NOT NULL AND member_name <> ''",
                    [$network['network_id']]
                ) ?: [];
                foreach ($rows as $row) {
                    // 控制器上已没有的成员不写，POST 会把它重新建出来
                    if (!array_key_exists($row['member_id'], $ztNames)) {
                        continue;
                    }
                    if (htmlspecialchars_decode($row['member_name'], ENT_QUOTES) === $ztNames[$row['member_id']]) {
                        continue;
                    }
                    try {
                        $api->setMemberName($network['network_id'], $row['member_id'], $row['member_name']);
                        $updated++;
                    } catch (\Exception $e) {
                        Security::log('成员名称写入控制器失败: ' . $row['member_id'] . ' ' . $e->getMessage(), 'error');
                        $errors++;
                    }
                }
            } catch (\Exception $e) {
                Security::log('成员名称对账失败: ' . $network['network_id'] . ' ' . $e->getMessage(), 'error');
                $errors++;
            }
        }
        if ($updated > 0 || $networksUpdated > 0 || $errors > 0) {
            Security::log('名称对账完成: networks=' . $networksUpdated . ' members=' . $updated . ' errors=' . $errors, 'info');
        }
        return ['networks' => $networksUpdated, 'updated' => $updated, 'errors' => $errors];
    }

    /**
     * 未配置 webhook 时不打控制器 API。
     *
     * @return array
     */
    public function runNotify()
    {
        $hooks = $this->db->fetchOne('SELECT COUNT(*) AS c FROM network_notifications WHERE is_enabled = 1');
        if (!$hooks || (int) $hooks['c'] === 0) {
            return ['skipped' => true, 'reason' => 'no_hooks'];
        }

        // 每分钟一次的独立任务和每 5 分钟的 frequent 可能同时跑，加锁防止重复通知
        $lock = @fopen('/tmp/zt_member_status.lock', 'c');
        if (!$lock || !flock($lock, LOCK_EX | LOCK_NB)) {
            return ['skipped' => true, 'reason' => 'running'];
        }

        // 只查开了通知的网络
        $networks = $this->db->fetchAll(
            'SELECT n.* FROM networks n WHERE n.id IN (SELECT network_id FROM network_notifications WHERE is_enabled = 1)'
        );
        $statusFile = '/tmp/zt_member_status.json';
        $lastStatus = [];
        if (is_file($statusFile)) {
            $decoded = json_decode((string) file_get_contents($statusFile), true);
            if (is_array($decoded)) {
                $lastStatus = $decoded;
            }
        }

        // 状态文件里已经有记录的网络才发加入通知，刚开启通知的网络第一轮只记状态
        $seenNetworks = [];
        foreach (array_keys($lastStatus) as $key) {
            $seenNetworks[strstr($key, '_', true)] = true;
        }

        $changed = 0;
        $joined = 0;
        $errors = 0;
        foreach ($networks as $network) {
            $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
            if (!$credentials) {
                continue;
            }
            try {
                $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                $members = $api->getMembers($network['network_id']);
                if (!is_array($members)) {
                    continue;
                }
                $names = [];
                $dbMembers = $this->db->fetchAll(
                    'SELECT member_id, member_name FROM network_members WHERE network_id = ?',
                    [$network['network_id']]
                ) ?: [];
                foreach ($dbMembers as $row) {
                    $names[$row['member_id']] = $row['member_name'];
                }
                foreach ($members as $member) {
                    $memberId = $member['nodeId'] ?? '';
                    if ($memberId === '') {
                        continue;
                    }
                    $isOnline = !empty($member['online']);
                    $key = $network['id'] . '_' . $memberId;
                    $name = $names[$memberId] ?? '';
                    if (array_key_exists($key, $lastStatus)) {
                        if ((bool) $lastStatus[$key] !== $isOnline) {
                            \NotificationService::sendMemberStatusNotification(
                                (int) $network['id'],
                                $memberId,
                                $name,
                                $isOnline ? 'online' : 'offline',
                                $isOnline ? '在线' : '离线'
                            );
                            $changed++;
                        }
                    } elseif (isset($seenNetworks[(string) $network['id']]) && empty($member['authorized'])) {
                        $this->notifyJoin($network, $memberId, $name);
                        $joined++;
                    }
                    $lastStatus[$key] = $isOnline;
                }
            } catch (\Exception $e) {
                Security::log('通知巡检失败: ' . $e->getMessage(), 'error');
                $errors++;
            }
        }
        @file_put_contents($statusFile, json_encode($lastStatus));
        $routers = $this->notifyRouters();
        return ['changed' => $changed, 'joined' => $joined, 'routers' => $routers, 'errors' => $errors];
    }

    /**
     * 记下每台设备在哪些网络、IP、是否在线、最后在线时间，给「我的设备」页面用。
     *
     * @return array
     */
    public function runDeviceSeen()
    {
        $networks = $this->db->fetchAll(
            "SELECT * FROM networks WHERE lifecycle_status IS NULL OR lifecycle_status <> 'deleted'"
        ) ?: [];
        $rows = 0;
        $errors = 0;
        foreach ($networks as $network) {
            $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
            if (!$credentials) {
                continue;
            }
            $nwid = strtolower((string) $network['network_id']);
            try {
                $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
                $members = $api->getMembers($network['network_id']);
            } catch (\Exception $e) {
                $errors++;
                continue;
            }
            if (!is_array($members)) {
                continue;
            }
            foreach ($members as $member) {
                $address = strtolower((string) ($member['nodeId'] ?? ''));
                if (!preg_match('/^[0-9a-f]{10}$/', $address) || !empty($member['isController'])) {
                    continue;
                }
                $online = !empty($member['online']) ? 1 : 0;
                $ips = is_array($member['ipAssignments'] ?? null) ? implode(', ', $member['ipAssignments']) : '';
                $this->db->execute(
                    'INSERT INTO zerotier_device_seen (address, network_id, authorized, online, ip, last_online_at, updated_at)
                     VALUES (?, ?, ?, ?, ?, ' . ($online ? 'NOW()' : 'NULL') . ', NOW())
                     ON DUPLICATE KEY UPDATE authorized = VALUES(authorized), online = VALUES(online), ip = VALUES(ip),
                         last_online_at = ' . ($online ? 'NOW()' : 'last_online_at') . ', updated_at = NOW()',
                    [$address, $nwid, !empty($member['authorized']) ? 1 : 0, $online, mb_substr($ips, 0, 200)]
                );
                $rows++;
            }
        }
        // 退出网络或网络已删的，一天没再出现就清掉
        $this->db->execute('DELETE FROM zerotier_device_seen WHERE updated_at < DATE_SUB(NOW(), INTERVAL 1 DAY)');
        return ['rows' => $rows, 'errors' => $errors];
    }

    private function siteUrl()
    {
        $host = isset($_SERVER['HTTP_HOST']) ? (string) $_SERVER['HTTP_HOST'] : 'zero.kj1001.top';
        return 'https://' . $host;
    }

    /**
     * 新设备申请加入（未授权），提醒去后台授权
     */
    private function notifyJoin(array $network, $memberId, $name)
    {
        $content = "**网络名称**: {$network['name']}\n";
        $content .= "**设备ID**: {$memberId}\n";
        if ($name !== '') {
            $content .= "**设备名称**: {$name}\n";
        }
        $content .= "**状态**: 等待授权\n";
        $content .= "**去授权**: [打开网络详情](" . $this->siteUrl() . '/admin/network-detail/' . (int) $network['id'] . ")\n";
        $content .= "**时间**: " . date('Y-m-d H:i:s') . "\n";
        \NotificationService::sendToNetwork((int) $network['id'], 'notify_on_join', '新设备申请加入', $content);
    }

    /**
     * 路由器插件离线/恢复：按心跳判断，和后台显示的在线状态一致（150 秒没心跳算离线）。
     * 发给路由器已授权的网络里勾选了路由器通知的配置，同一个 webhook 只发一次。
     *
     * @return array
     */
    private function notifyRouters()
    {
        $hooks = $this->db->fetchAll(
            'SELECT nn.webhook_url, n.network_id AS nwid FROM network_notifications nn
             JOIN networks n ON n.id = nn.network_id
             WHERE nn.is_enabled = 1 AND nn.notify_on_router = 1 AND nn.notification_type = \'wecom\''
        ) ?: [];
        if (!$hooks) {
            return ['skipped' => true];
        }
        $hooksByNwid = [];
        foreach ($hooks as $h) {
            $hooksByNwid[$h['nwid']][] = $h['webhook_url'];
        }

        $routers = $this->db->fetchAll(
            'SELECT r.id, r.name, r.address, r.last_seen_at, TIMESTAMPDIFF(SECOND, r.last_seen_at, NOW()) AS idle,
                    GROUP_CONCAT(a.network_id) AS nwids
             FROM router_devices r JOIN router_network_access a ON a.router_id = r.id AND a.authorized = 1
             WHERE r.revoked_at IS NULL GROUP BY r.id'
        ) ?: [];

        $statusFile = '/tmp/zt_router_status.json';
        $last = [];
        if (is_file($statusFile)) {
            $decoded = json_decode((string) file_get_contents($statusFile), true);
            if (is_array($decoded)) {
                $last = $decoded;
            }
        }
        $now = [];
        $sent = 0;
        foreach ($routers as $r) {
            $online = $r['last_seen_at'] !== null && (int) $r['idle'] <= self::ROUTER_ONLINE_SECONDS;
            $key = (string) $r['id'];
            $now[$key] = $online;
            if (!array_key_exists($key, $last) || (bool) $last[$key] === $online) {
                continue;
            }
            $urls = [];
            foreach (explode(',', (string) $r['nwids']) as $nwid) {
                foreach ($hooksByNwid[$nwid] ?? [] as $url) {
                    $urls[$url] = true;
                }
            }
            if (!$urls) {
                continue;
            }
            $title = $online ? '路由器已恢复在线' : '路由器离线';
            $content = "**路由器**: {$r['name']}\n";
            $content .= "**设备ID**: {$r['address']}\n";
            $content .= "**状态**: " . ($online ? '在线' : '离线（超过 ' . self::ROUTER_ONLINE_SECONDS . ' 秒没有心跳）') . "\n";
            $content .= "**最后心跳**: " . ($r['last_seen_at'] ?: '无') . "\n";
            $content .= "**时间**: " . date('Y-m-d H:i:s') . "\n";
            foreach (array_keys($urls) as $url) {
                \NotificationService::sendWecomNotification($url, $title, $content);
            }
            $sent++;
        }
        @file_put_contents($statusFile, json_encode($now));
        return ['changed' => $sent];
    }
}
