<?php
namespace App\Helpers;

require_once __DIR__ . '/../../../common/helpers/Schema.php';
require_once __DIR__ . '/../../../common/helpers/ServerEnroll.php';
require_once __DIR__ . '/../../exit/helpers/RegionalExitDNS.php';
require_once __DIR__ . '/../../exit/services/ExitSubscriptionService.php';

/**
 * 服务器监控：远程机器装采集脚本，每分钟把内存、硬盘、实时网速推给面板。
 */
class ServerMetrics {
    public const AGENT_VERSION = '11';
    private const FAST_EXIT_VERSION = '12';
    // 超过这么久没上报就算失联
    public const STALE_SECONDS = 180;
    // 用量超过这个比例标红
    public const ALERT_PERCENT = 85;
    // 同一台服务器两次上报的最小间隔
    public const MIN_INTERVAL = 20;

    /**
     * 生成新采集密钥，旧密钥立即失效。返回明文，只在这一刻能拿到。
     */
    public static function issueKey($db, $serverId) {
        Schema::ensure($db);
        $key = bin2hex(random_bytes(24));
        $hash = hash('sha256', $key);
        $db->execute(
            'INSERT INTO server_metrics (server_id, agent_key_hash, key_created_at) VALUES (?, ?, NOW())
             ON DUPLICATE KEY UPDATE agent_key_hash = ?, key_created_at = NOW()',
            [(int) $serverId, $hash, $hash]
        );
        return $key;
    }

    public static function buildAgentCommand($serverId, $key) {
        return 'curl -fsSL "' . ServerEnroll::panelBase() . '/server-agent.sh" | sudo bash -s -- '
            . (int) $serverId . ' ' . $key;
    }

    /**
     * 只校验服务器编号和采集密钥，供出口转发等其他代理接口使用。
     */
    public static function authenticate($db, $serverId, $key, $ensureSchema = true) {
        if ($ensureSchema) { Schema::ensure($db); }
        $key = trim((string) $key);
        if ((int) $serverId <= 0 || !preg_match('/^[a-f0-9]{48}$/', $key)) {
            return false;
        }
        $row = $db->fetchOne('SELECT agent_key_hash FROM server_metrics WHERE server_id = ?', [(int) $serverId]);
        return $row && hash_equals((string) $row['agent_key_hash'], hash('sha256', $key));
    }

    /**
     * 接收采集脚本上报。
     */
    public static function record($db, $serverId, $key, array $data) {
        Schema::ensure($db);
        $serverId = (int) $serverId;
        $key = trim((string) $key);
        if ($serverId <= 0 || !preg_match('/^[a-f0-9]{48}$/', $key)) {
            return ['ok' => false, 'http' => 403, 'error' => '缺少有效的服务器编号或密钥'];
        }
        // 后台已删除这台服务器：让采集脚本自行卸载（只认这一种情况，密钥错误不触发）
        if (!$db->fetchOne('SELECT id FROM servers WHERE id = ?', [$serverId])) {
            return ['ok' => false, 'http' => 410, 'uninstall' => true, 'error' => '服务器已在面板删除'];
        }
        $row = $db->fetchOne(
            'SELECT agent_key_hash, reported_at, TIMESTAMPDIFF(SECOND, reported_at, NOW()) AS age FROM server_metrics WHERE server_id = ?',
            [$serverId]
        );
        if (!$row || !hash_equals((string) $row['agent_key_hash'], hash('sha256', $key))) {
            return ['ok' => false, 'http' => 403, 'error' => '密钥无效，请回面板重新生成安装命令'];
        }
        if ($row['reported_at'] !== null && (int) $row['age'] < self::MIN_INTERVAL) {
            return ['ok' => false, 'http' => 429, 'error' => '上报过于频繁'];
        }

        $num = function ($name) use ($data) {
            $v = trim((string) ($data[$name] ?? ''));
            return preg_match('/^\d{1,20}$/', $v) ? $v : null;
        };
        $load = trim((string) ($data['load1'] ?? ''));
        $load = preg_match('/^\d{1,6}(\.\d{1,2})?$/', $load) ? $load : null;
        $cpus = $num('cpus');
        $iface = preg_replace('/[^A-Za-z0-9_.@-]/', '', (string) ($data['iface'] ?? ''));

        $db->execute(
            'UPDATE server_metrics SET mem_total = ?, mem_avail = ?, disk_total = ?, disk_used = ?, disk_avail = ?,
                net_iface = ?, net_rx_bps = ?, net_tx_bps = ?, load1 = ?, cpus = ?, agent_version = ?, reported_at = NOW()
             WHERE server_id = ?',
            [
                $num('mem_total'), $num('mem_avail'), $num('disk_total'), $num('disk_used'), $num('disk_avail'),
                substr($iface, 0, 32) ?: null, $num('rx_bps'), $num('tx_bps'), $load,
                $cpus !== null ? min((int) $cpus, 65535) : null,
                substr(preg_replace('/[^0-9A-Za-z.]/', '', (string) ($data['v'] ?? '')), 0, 16) ?: null,
                $serverId,
            ]
        );
        // 代理看到版本不同就自行重装成新版
        return ['ok' => true, 'http' => 200, 'agent_version' => self::desiredVersion($db, $serverId)];
    }

    public static function desiredVersion($db, $serverId) {
        $settings = RegionalExitDNS::settings();
        $version = in_array($serverId, $settings['fast_exit_servers'] ?? [], true) ? self::FAST_EXIT_VERSION : self::AGENT_VERSION;
        $version = RegionalExitDNS::desiredAgentVersion($serverId, $version, $settings);
        if ((new \App\Services\ExitSubscriptionService($db))->eligibleServer($serverId)) {
            $version .= \App\Services\ExitSubscriptionService::AGENT_SUFFIX;
        }
        return $version;
    }

    /**
     * 所有服务器的监控汇总，按 server_id 索引；没装采集脚本的不在里面。
     */
    public static function summaries($db) {
        Schema::ensure($db);
        $rows = $db->fetchAll(
            'SELECT m.*, s.bandwidth_mbps, TIMESTAMPDIFF(SECOND, m.reported_at, NOW()) AS age
             FROM server_metrics m JOIN servers s ON s.id = m.server_id'
        ) ?: [];
        $out = [];
        foreach ($rows as $row) {
            $out[(int) $row['server_id']] = self::summarize($row);
        }
        return $out;
    }

    public static function summarize(array $row) {
        $reported = $row['reported_at'] !== null;
        $age = $reported ? max(0, (int) $row['age']) : null;
        $pct = function ($used, $total) {
            return $total > 0 ? round($used * 100 / $total, 1) : null;
        };

        $memTotal = (float) ($row['mem_total'] ?? 0);
        $memAvail = (float) ($row['mem_avail'] ?? 0);
        $memUsed = max(0, $memTotal - $memAvail);
        $diskTotal = (float) ($row['disk_total'] ?? 0);
        $diskUsed = (float) ($row['disk_used'] ?? 0);
        $diskAvail = (float) ($row['disk_avail'] ?? 0);
        // df 的已用 + 可用不含系统保留块，按这两项算百分比才和 df 显示一致
        $diskBase = $diskUsed + $diskAvail > 0 ? $diskUsed + $diskAvail : $diskTotal;

        $capBps = (int) ($row['bandwidth_mbps'] ?? 0) * 1000000;
        $rx = (float) ($row['net_rx_bps'] ?? 0);
        $tx = (float) ($row['net_tx_bps'] ?? 0);

        $s = [
            'installed' => true,
            'reported' => $reported,
            'age' => $age,
            'stale' => !$reported || $age > self::STALE_SECONDS,
            'reported_at' => $row['reported_at'],
            'mem' => ['total' => $memTotal, 'used' => $memUsed, 'free' => $memAvail, 'pct' => $pct($memUsed, $memTotal)],
            'disk' => ['total' => $diskTotal, 'used' => $diskUsed, 'free' => $diskAvail, 'pct' => $pct($diskUsed, $diskBase)],
            'net' => [
                'iface' => $row['net_iface'],
                'cap' => $capBps,
                'rx' => $rx,
                'tx' => $tx,
                'rx_free' => $capBps > 0 ? max(0, $capBps - $rx) : null,
                'tx_free' => $capBps > 0 ? max(0, $capBps - $tx) : null,
                'rx_pct' => $pct($rx, $capBps),
                'tx_pct' => $pct($tx, $capBps),
            ],
            'load1' => $row['load1'] !== null ? (float) $row['load1'] : null,
            'cpus' => $row['cpus'] !== null ? (int) $row['cpus'] : null,
            'clashctl' => [
                'installed' => (json_decode((string) ($row['clashctl_json'] ?? ''), true)['installed'] ?? null),
                'reported_at' => $row['clashctl_reported_at'] ?? null,
            ],
        ];

        $alerts = [];
        if ($s['stale']) {
            $alerts[] = $reported ? '监控失联' : '等待首次上报';
        } else {
            if ($s['mem']['pct'] !== null && $s['mem']['pct'] >= self::ALERT_PERCENT) {
                $alerts[] = '内存 ' . $s['mem']['pct'] . '%';
            }
            if ($s['disk']['pct'] !== null && $s['disk']['pct'] >= self::ALERT_PERCENT) {
                $alerts[] = '硬盘 ' . $s['disk']['pct'] . '%';
            }
            $netPct = max((float) $s['net']['rx_pct'], (float) $s['net']['tx_pct']);
            if ($capBps > 0 && $netPct >= self::ALERT_PERCENT) {
                $alerts[] = '带宽 ' . $netPct . '%';
            }
        }
        $s['alerts'] = $alerts;
        return $s;
    }

    /**
     * 远程机器执行的安装脚本：bash -s -- <服务器编号> <密钥>
     */
    public static function buildAgentScript() {
        $settings = RegionalExitDNS::settings();
        $deployment = RegionalExitDNS::deployment($settings);
        $script = <<<'BASH'
#!/bin/bash
set -eu

PANEL_BASE=__PANEL_BASE__
AGENT_VERSION=__AGENT_VERSION__
SERVER_ID="${1:-}"
AGENT_KEY="${2:-}"

log() { echo "[zt-agent] $*"; }
fail() { echo "[zt-agent] 失败: $*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || fail "请使用 root 或 sudo 运行"
echo "$SERVER_ID" | grep -Eq '^[0-9]+$' || fail "缺少服务器编号，请从面板复制完整命令"
echo "$AGENT_KEY" | grep -Eq '^[a-f0-9]{48}$' || fail "缺少采集密钥，请从面板复制完整命令"
FAST_EXIT=0
case " __FAST_EXIT_SERVERS__ " in
  *" $SERVER_ID "*) FAST_EXIT=1; AGENT_VERSION=__FAST_EXIT_VERSION__ ;;
esac
command -v systemctl >/dev/null 2>&1 || fail "需要 systemd"
command -v curl >/dev/null 2>&1 || fail "需要 curl"

# Exit servers install the authenticated subscription listener during their upgrade.
SUB_INSTALLER="$(mktemp)"
if curl -fsS --connect-timeout 10 --max-time 60 "$PANEL_BASE/server-subscription.sh" -o "$SUB_INSTALLER" &&
   bash "$SUB_INSTALLER" "$SERVER_ID" "$AGENT_KEY"; then
    SUB_VERSION="$(cat /run/zt-panel-agent/subscription-version 2>/dev/null || true)"
    if [[ "$SUB_VERSION" =~ ^[0-9A-Za-z.]+\.sub[0-9]+$ ]]; then
        AGENT_VERSION="$SUB_VERSION"
        if grep -Fqx "SERVER_ID='$SERVER_ID'" /etc/zt-panel-agent/agent.conf 2>/dev/null &&
           grep -Fqx "AGENT_KEY='$AGENT_KEY'" /etc/zt-panel-agent/agent.conf; then
            sed -i "s/^AGENT_VERSION=.*/AGENT_VERSION='$AGENT_VERSION'/" /etc/zt-panel-agent/agent.conf
        fi
    fi
else
    rm -f "$SUB_INSTALLER"
    fail "订阅出口安装失败，将在下次监控更新时重试"
fi
rm -f "$SUB_INSTALLER"

# The targeted existing enrolled agent can install the sidecar without rewriting
# its credentials, timer, NAT, relay, or proxy-management worker.
if [ "$SERVER_ID" = __REGIONAL_DNS_SERVER__ ] &&
   grep -Fqx "SERVER_ID='$SERVER_ID'" /etc/zt-panel-agent/agent.conf 2>/dev/null &&
   grep -Fqx "AGENT_KEY='$AGENT_KEY'" /etc/zt-panel-agent/agent.conf; then
    install -d -m 0755 /etc/xt-exit-dns
    pilot=$(mktemp /etc/xt-exit-dns/provision.XXXXXX)
    cat > "$pilot" <<'REGIONAL_DNS_PROVISION'
__REGIONAL_DNS_PROVISION__
REGIONAL_DNS_PROVISION
    chmod 700 "$pilot"
    mv -f "$pilot" /etc/xt-exit-dns/provision.sh
    if bash /etc/xt-exit-dns/provision.sh >/var/log/xt-exit-dns-deploy.log 2>&1; then
        pilot_state=started
    else
        pilot_state=failed
    fi
    curl -fsS -o /dev/null --max-time 10 -H "X-Agent-Key: $AGENT_KEY" \
        --data-urlencode "server_id=$SERVER_ID" --data-urlencode "regional_dns_pilot=$pilot_state" \
        "$PANEL_BASE/api/server-agent/exits" || true
    [ "$pilot_state" = started ]
    exit
fi

install_agent_worker() {
local agent
agent="$(mktemp /usr/local/bin/.zt-panel-agent.XXXXXX)"
cat > "$agent" <<'AGENT'
#!/bin/bash
# 面板服务器监控采集：内存、根分区、默认出口网卡 5 秒平均网速
set -u
. /etc/zt-panel-agent/agent.conf

IFACE="$(ip route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"
if [ -z "$IFACE" ]; then
  IFACE="$(awk -F: 'NR>2{gsub(/ /,"",$1); if($1!="lo"){print $1; exit}}' /proc/net/dev)"
fi

net_bytes() { awk -v i="$IFACE" '{gsub(/:/," "); if($1==i){print $2, $10; exit}}' /proc/net/dev; }

report_metrics() {
read RX1 TX1 <<< "$(net_bytes)"
T1="$(date +%s%N)"
sleep 5
read RX2 TX2 <<< "$(net_bytes)"
T2="$(date +%s%N)"
RX1="${RX1:-0}"; TX1="${TX1:-0}"; RX2="${RX2:-0}"; TX2="${TX2:-0}"
MS=$(( (T2 - T1) / 1000000 ))
[ "$MS" -gt 0 ] || MS=5000
RX_BPS=$(( (RX2 > RX1 ? RX2 - RX1 : 0) * 8000 / MS ))
TX_BPS=$(( (TX2 > TX1 ? TX2 - TX1 : 0) * 8000 / MS ))

MEM_TOTAL="$(awk '/^MemTotal:/{print $2*1024}' /proc/meminfo)"
MEM_AVAIL="$(awk '/^MemAvailable:/{print $2*1024}' /proc/meminfo)"
if [ -z "$MEM_AVAIL" ]; then
  MEM_AVAIL="$(awk '/^(MemFree|Buffers|Cached):/{s+=$2} END{print s*1024}' /proc/meminfo)"
fi
read DISK_TOTAL DISK_USED DISK_AVAIL <<< "$(df -P -B1 / | awk 'NR==2{print $2, $3, $4}')"
LOAD1="$(cut -d' ' -f1 /proc/loadavg)"
CPUS="$(nproc 2>/dev/null || echo 1)"

BODY="$(mktemp)"
CODE="$(curl -sS -o "$BODY" -w '%{http_code}' --connect-timeout 10 --max-time 20 -X POST "$PANEL_BASE/api/server-metrics" \
  -H "X-Agent-Key: $AGENT_KEY" \
  --data-urlencode "server_id=$SERVER_ID" \
  --data-urlencode "v=$AGENT_VERSION" \
  --data-urlencode "iface=$IFACE" \
  --data-urlencode "mem_total=$MEM_TOTAL" \
  --data-urlencode "mem_avail=$MEM_AVAIL" \
  --data-urlencode "disk_total=$DISK_TOTAL" \
  --data-urlencode "disk_used=$DISK_USED" \
  --data-urlencode "disk_avail=$DISK_AVAIL" \
  --data-urlencode "rx_bps=$RX_BPS" \
  --data-urlencode "tx_bps=$TX_BPS" \
  --data-urlencode "load1=$LOAD1" \
  --data-urlencode "cpus=$CPUS")" || CODE=000
RESP="$(cat "$BODY")"
rm -f "$BODY"

# 面板明确说这台服务器已删除，才卸载自己；ZeroTier 不动
if [ "$CODE" = "410" ] && echo "$RESP" | grep -q '"uninstall":true'; then
  echo "面板已删除本服务器，卸载监控采集（ZeroTier 不受影响）"
  systemctl disable --now zt-panel-agent.timer >/dev/null 2>&1 || true
  systemctl disable --now zt-panel-exits.timer >/dev/null 2>&1 || true
  systemctl stop zt-panel-exits.service >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/zt-panel-exits.{service,timer}
  systemctl disable --now zt-panel-clashctl.service >/dev/null 2>&1 || true
  rm -f /usr/local/bin/zt-panel-clashctl /etc/systemd/system/zt-panel-clashctl.service
  rm -rf /etc/zt-panel-agent /etc/systemd/system/zt-panel-agent.service /etc/systemd/system/zt-panel-agent.timer /usr/local/bin/zt-panel-agent /usr/local/lib/zt-panel-agent
  systemctl daemon-reload >/dev/null 2>&1 || true
  exit 0
fi
echo "$RESP"
[ "$CODE" = "200" ] || exit 1
}

# 加入出口所在网络的 Moon（世界 ID 和种子都是控制器节点地址），已加入的跳过；本机就是控制器时不用加
join_moons() {
  command -v zerotier-cli >/dev/null 2>&1 || return 0
  local M SELF LISTED
  SELF="$(zerotier-cli info 2>/dev/null | awk '{print $3}')"
  LISTED="$(zerotier-cli listmoons 2>/dev/null || true)"
  for M in $1; do
    [ "$M" = "$SELF" ] && continue
    echo "$LISTED" | grep -q "\"000000$M\"" && continue
    zerotier-cli orbit "$M" "$M" >/dev/null 2>&1 && echo "已加入 Moon $M" || echo "加入 Moon $M 失败"
  done
}

# 出口转发：面板标记本机为某网络的出口时，对该网络网段做 NAT 出公网。
# 规则只放在 ZT_EXIT / ZT_EXIT_NAT / ZT_EXIT_MSS 三条自定义链里，不动其他防火墙规则。
sync_exits() {
  command -v iptables >/dev/null 2>&1 && command -v iptables-restore >/dev/null 2>&1 || return 1
  local TASKS
  TASKS="$(curl -fsS --connect-timeout 5 --max-time 10 -H "X-Agent-Key: $AGENT_KEY" "$PANEL_BASE/api/server-agent/exits?server_id=$SERVER_ID")" || return 1
  [ "$(echo "$TASKS" | head -n1)" = "ok" ] || return 1
  join_moons "$(echo "$TASKS" | grep -E '^moon [0-9a-f]{10}$' | awk '{print $2}')"
  TASKS="$(echo "$TASKS" | tail -n +2 | grep -E '^[0-9]+ [0-9a-f]{16} [0-9.]+/[0-9]+ (-|[0-9.,]+)$' || true)"

  local D=/run/zt-panel-agent SUM
  SUM="$(printf '%s|%s|%s' "$AGENT_VERSION" "$IFACE" "$TASKS" | sha256sum | cut -c1-64)"
  if [ "$(cat "$D/exits.sum" 2>/dev/null)" = "$SUM" ] && iptables -w 3 -C FORWARD -j ZT_EXIT 2>/dev/null; then
    return 0
  fi
  [[ "$IFACE" =~ ^[A-Za-z0-9_.@-]+$ ]] || return 1

  local FILTER='*filter
:ZT_EXIT - [0:0]
-F ZT_EXIT
' NAT='*nat
:ZT_EXIT_NAT - [0:0]
-F ZT_EXIT_NAT
' MSS='*mangle
:ZT_EXIT_MSS - [0:0]
-F ZT_EXIT_MSS
'
  local RESULTS="" ID NWID SUBNET SRCS SRC DEV NET NETWORKS
  if [ -n "$TASKS" ]; then
    sysctl -qw net.ipv4.ip_forward=1 || return 1
    NETWORKS="$(zerotier-cli listnetworks 2>/dev/null)" || return 1
    for NET in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 169.254.0.0/16 198.18.0.0/15 224.0.0.0/3; do
      FILTER+="-A ZT_EXIT -i zt+ -o $IFACE -d $NET -j DROP"$'\n'
    done
    while read -r ID NWID SUBNET SRCS; do
      DEV="$(echo "$NETWORKS" | awk -v n="$NWID" '$3==n{print $(NF-1); exit}')"
      if ! [[ "$DEV" =~ ^zt[A-Za-z0-9_.@-]+$ ]] || ! ip link show "$DEV" >/dev/null 2>&1; then
        RESULTS+="$ID error 本机未加入网络 $NWID"$'\n'
        continue
      fi
      for SRC in ${SRCS//,/ }; do
        [ "$SRC" != "-" ] || continue
        FILTER+="-A ZT_EXIT -i $DEV -o $IFACE -s $SRC -j ACCEPT"$'\n'
        FILTER+="-A ZT_EXIT -i $IFACE -o $DEV -d $SRC -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT"$'\n'
        NAT+="-A ZT_EXIT_NAT -s $SRC -o $IFACE -j MASQUERADE"$'\n'
      done
      FILTER+="-A ZT_EXIT -i $IFACE -o $DEV -d $SUBNET -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT"$'\n'
      MSS+="-A ZT_EXIT_MSS -i $DEV -o $IFACE -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu"$'\n'
      RESULTS+="$ID ok"$'\n'
    done <<< "$TASKS"
    FILTER+="-A ZT_EXIT -i zt+ -o zt+ -j DROP"$'\n'
    FILTER+="-A ZT_EXIT -i zt+ -o $IFACE -j DROP"$'\n'
  fi

  # Keep previous filters installed until the new set is ready. Only touch XT's chains.
  iptables -w 3 -C FORWARD -j ZT_EXIT 2>/dev/null || FILTER+="-I FORWARD 1 -j ZT_EXIT"$'\n'
  iptables -w 3 -t nat -C POSTROUTING -j ZT_EXIT_NAT 2>/dev/null || NAT+="-I POSTROUTING 1 -j ZT_EXIT_NAT"$'\n'
  iptables -w 3 -t mangle -C FORWARD -j ZT_EXIT_MSS 2>/dev/null || MSS+="-I FORWARD 1 -j ZT_EXIT_MSS"$'\n'
  report_traffic
  rm -f "$D/exits.sum"
  if ! printf '%sCOMMIT\n%sCOMMIT\n%sCOMMIT\n' "$MSS" "$NAT" "$FILTER" | iptables-restore -w 3 --noflush; then
    return 1
  fi
  rm -f "$D/acct.last"
  echo "$TASKS" | awk '{n=split($4,a,","); for(i=1;i<=n;i++) if(a[i]!="-") print a[i], $1}' > "$D/acct.map"
  if [ -n "$RESULTS" ]; then
    curl -sS -o /dev/null --connect-timeout 2 --max-time 4 -X POST "$PANEL_BASE/api/server-agent/exits" \
      -H "X-Agent-Key: $AGENT_KEY" --data-urlencode "server_id=$SERVER_ID" --data-urlencode "results=$RESULTS" || true
  fi
  if grep -q ' error ' <<< "$RESULTS"; then
    return 1
  fi
  echo "$SUM" > "$D/exits.sum"
}

# 按成员回报经出口的流量增量（每行：出口编号 成员IP 上传字节 下载字节），面板按自然月累计
report_traffic() {
  command -v iptables-save >/dev/null 2>&1 || return 0
  local D=/run/zt-panel-agent CUR LINES
  if [ ! -s "$D/acct.map" ] || ! iptables -C FORWARD -j ZT_EXIT 2>/dev/null; then
    rm -f "$D/acct.last"; return 0
  fi
  CUR="$(iptables-save -c -t filter 2>/dev/null | awk -v ifc="$IFACE" '
    / -A ZT_EXIT / && / -j ACCEPT/ {
      split(substr($1, 2, length($1) - 2), c, ":"); s = ""; d = ""; i = ""; o = ""
      for (k = 2; k <= NF; k++) { if ($k == "-s") s = $(k+1); if ($k == "-d") d = $(k+1); if ($k == "-i") i = $(k+1); if ($k == "-o") o = $(k+1) }
      sub(/\/32$/, "", s); sub(/\/32$/, "", d)
      if (o == ifc && s != "" && s !~ /\//) up[s] += c[2]
      else if (i == ifc && d != "" && d !~ /\//) down[d] += c[2]
    }
    END { for (x in up) print x, up[x], (x in down ? down[x] : 0); for (x in down) if (!(x in up)) print x, 0, down[x] }')"
  touch "$D/acct.last"
  LINES="$(echo "$CUR" | awk -v last="$D/acct.last" -v map="$D/acct.map" '
    BEGIN { while ((getline l < last) > 0) { split(l, a, " "); lu[a[1]] = a[2]; ld[a[1]] = a[3] }
            while ((getline l < map) > 0) { split(l, a, " "); m[a[1]] = a[2] } }
    NF == 3 && ($1 in m) {
      u = $2 - ($1 in lu ? lu[$1] : 0); d = $3 - ($1 in ld ? ld[$1] : 0)
      if (u < 0) u = $2; if (d < 0) d = $3
      if (u > 0 || d > 0) printf "%s %s %.0f %.0f\n", m[$1], $1, u, d
    }')"
  if [ -n "$LINES" ]; then
    curl -fsS -o /dev/null --connect-timeout 10 --max-time 20 -X POST "$PANEL_BASE/api/server-agent/exits" \
      -H "X-Agent-Key: $AGENT_KEY" --data-urlencode "server_id=$SERVER_ID" --data-urlencode "traffic=$LINES" || return 0
  fi
  echo "$CUR" > "$D/acct.last"
}

# 服务器互为中转：把别的控制器的 ZeroTier（UDP）和网站（TCP）原样转发过去，
# 规则只放在 ZT_RELAY / ZT_RELAY_NAT / ZT_RELAY_FWD 三条自定义链里。
sync_relay_rules() {
  local FWD="$1" SUM P LP IP RP
  [ -n "$FWD" ] && sysctl -qw net.ipv4.ip_forward=1 || true
  mkdir -p /run/zt-panel-agent
  SUM="$(printf '%s|%s' "$AGENT_VERSION" "$FWD" | sha256sum | cut -c1-64)"
  if [ "$(cat /run/zt-panel-agent/relays.sum 2>/dev/null)" = "$SUM" ] && iptables -t nat -C PREROUTING -j ZT_RELAY 2>/dev/null; then
    return 0
  fi
  iptables -t nat -N ZT_RELAY 2>/dev/null || true
  iptables -t nat -N ZT_RELAY_NAT 2>/dev/null || true
  iptables -N ZT_RELAY_FWD 2>/dev/null || true
  iptables -t nat -F ZT_RELAY; iptables -t nat -F ZT_RELAY_NAT; iptables -F ZT_RELAY_FWD
  iptables -t nat -C PREROUTING -j ZT_RELAY 2>/dev/null || iptables -t nat -I PREROUTING 1 -j ZT_RELAY
  iptables -t nat -C POSTROUTING -j ZT_RELAY_NAT 2>/dev/null || iptables -t nat -I POSTROUTING 1 -j ZT_RELAY_NAT
  iptables -C FORWARD -j ZT_RELAY_FWD 2>/dev/null || iptables -I FORWARD 1 -j ZT_RELAY_FWD
  local OK=1
  while read -r _ P LP IP RP; do
    [ -n "${P:-}" ] || continue
    iptables -t nat -A ZT_RELAY -p "$P" -m addrtype --dst-type LOCAL --dport "$LP" -j DNAT --to-destination "$IP:$RP" \
      && iptables -t nat -A ZT_RELAY_NAT -p "$P" -d "$IP" --dport "$RP" -m conntrack --ctstate DNAT -j MASQUERADE \
      && iptables -A ZT_RELAY_FWD -p "$P" -d "$IP" --dport "$RP" -m conntrack --ctstate DNAT -j ACCEPT \
      && iptables -A ZT_RELAY_FWD -p "$P" -s "$IP" --sport "$RP" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT || OK=0
    # 目标换了 IP 时，旧连接记录会让包继续发往旧地址
    command -v conntrack >/dev/null 2>&1 && conntrack -D -p "$P" --orig-port-dst "$LP" >/dev/null 2>&1 || true
  done <<< "$FWD"
  if [ "$OK" = 1 ]; then echo "$SUM" > /run/zt-panel-agent/relays.sum; else rm -f /run/zt-panel-agent/relays.sum; fi
}

# 本机是控制器时，按面板给的入口（自己的地址 + 各中转）重签 Moon 并上传。
# 只在入口变化时重签，签名密钥不变，已加入的设备会自动接受新版本；重签后重启 ZeroTier 才生效。
sync_moon() {
  local WANT="$1" PANEL_SHA="$2" D=/var/lib/zerotier-one SELF IDT J F EP CUR TMP ID IDENT SK SKS UPD SHA
  command -v zerotier-cli >/dev/null 2>&1 || return 0
  SELF="$(zerotier-cli info 2>/dev/null | awk '{print $3}')"
  echo "$SELF" | grep -Eq '^[0-9a-f]{10}$' || return 0
  IDT="$(command -v zerotier-idtool 2>/dev/null || true)"
  [ -n "$IDT" ] || { [ -x "$D/zerotier-idtool" ] && IDT="$D/zerotier-idtool"; } || return 0
  J="$D/moon.json"; F="$D/moons.d/000000$SELF.moon"
  if [ ! -s "$J" ]; then
    # 已有 Moon 却找不到签名密钥：重签会换密钥，已加入的设备不认，宁可不动
    [ -s "$F" ] && return 0
    "$IDT" initmoon "$D/identity.public" > "$J.new" 2>/dev/null && [ -s "$J.new" ] && mv "$J.new" "$J" && chmod 600 "$J" || { rm -f "$J.new"; return 0; }
  fi
  field() { tr -d '\n' < "$J" | grep -o "\"$1\": *\"[^\"]*\"" | head -n1 | sed 's/.*: *"\(.*\)"$/\1/'; }
  ID="$(field id)"; IDENT="$(field identity)"; SK="$(field signingKey)"; SKS="$(field signingKey_SECRET)"; UPD="$(field updatesMustBeSignedBy)"
  { [ "$ID" = "000000$SELF" ] || [ "$ID" = "$SELF" ]; } && echo "$IDENT" | grep -q "^$SELF:" && [ -n "$SK" ] && [ -n "$SKS" ] && [ -n "$UPD" ] || return 0
  EP="$(for e in $WANT; do printf '"%s",' "$e"; done | sed 's/,$//')"
  CUR="$(tr -d ' \n\t' < "$J" | grep -o '"stableEndpoints":\[[^]]*\]' | head -n1)"
  if [ "$CUR" != "\"stableEndpoints\":[$EP]" ] || [ ! -s "$F" ]; then
    [ -e "$J.bak-relay" ] || cp -p "$J" "$J.bak-relay"
    cat > "$J.new" <<MOON
{
  "id": "$ID",
  "objtype": "world",
  "roots": [ { "identity": "$IDENT", "stableEndpoints": [$EP] } ],
  "signingKey": "$SK",
  "signingKey_SECRET": "$SKS",
  "updatesMustBeSignedBy": "$UPD",
  "worldType": "moon"
}
MOON
    chmod 600 "$J.new"; mv "$J.new" "$J"
    TMP="$(mktemp -d)"
    if (cd "$TMP" && "$IDT" genmoon "$J" >/dev/null 2>&1) && [ -s "$TMP/000000$SELF.moon" ]; then
      mkdir -p "$D/moons.d"
      [ -s "$F" ] && cp -p "$F" "$F.bak-relay"
      cp "$TMP/000000$SELF.moon" "$F"
      id zerotier-one >/dev/null 2>&1 && chown zerotier-one:zerotier-one "$F" "$J" 2>/dev/null || true
      echo "Moon 入口已更新为：$WANT，重启 ZeroTier"
      systemctl restart zerotier-one || true
    fi
    rm -rf "$TMP"
  fi
  [ -s "$F" ] || return 0
  SHA="$(sha256sum "$F" | cut -c1-64)"
  [ "$SHA" = "$PANEL_SHA" ] && return 0
  curl -fsS -o /dev/null --connect-timeout 10 --max-time 20 -X POST "$PANEL_BASE/api/server-agent/relays" \
    -H "X-Agent-Key: $AGENT_KEY" --data-urlencode "server_id=$SERVER_ID" --data-urlencode "moon=$(base64 -w0 "$F")" || true
}

sync_relays() {
  command -v iptables >/dev/null 2>&1 || return 0
  local TASKS FWD MOON MOONSHA
  TASKS="$(curl -fsS --connect-timeout 10 --max-time 20 -H "X-Agent-Key: $AGENT_KEY" "$PANEL_BASE/api/server-agent/relays?server_id=$SERVER_ID")" || return 0
  [ "$(echo "$TASKS" | head -n1)" = "ok" ] || return 0
  FWD="$(echo "$TASKS" | grep -E '^forward (udp|tcp) [0-9]{1,5} [0-9]{1,3}(\.[0-9]{1,3}){3} [0-9]{1,5}$' || true)"
  MOON="$(echo "$TASKS" | grep -E '^moon( [0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,5}){1,32}$' | head -n1 | cut -d' ' -f2- || true)"
  MOONSHA="$(echo "$TASKS" | grep -E '^moon_sha ([0-9a-f]{64}|-)$' | head -n1 | awk '{print $2}' || true)"
  sync_relay_rules "$FWD"
  [ -n "$MOON" ] && sync_moon "$MOON" "$MOONSHA"
  return 0
}

mkdir -p /run/zt-panel-agent
if [ "${1:-}" = "--exit-only" ]; then
  (
    flock -n 9 || exit 0
    REV="$(curl -fsS --connect-timeout 2 --max-time 4 -H "X-Agent-Key: $AGENT_KEY" "$PANEL_BASE/api/server-agent/exits?server_id=$SERVER_ID&revision=1")" || exit 0
    [[ "$REV" =~ ^[a-f0-9]{64}$ ]] || exit 0
    [ "$(cat /run/zt-panel-agent/choice.rev 2>/dev/null)" != "$REV" ] || exit 0
    sync_exits && printf '%s\n' "$REV" > /run/zt-panel-agent/choice.rev
  ) 9>/run/zt-panel-agent/exits.lock
  exit $?
fi

report_metrics
(
  flock 9 || exit 1
  sync_exits || true
  report_traffic
) 9>/run/zt-panel-agent/exits.lock
sync_relays

# Proxy commands run independently of metrics/exits in the persistent service.
if ! command -v python3 >/dev/null 2>&1; then
  curl -fsS -o /dev/null --connect-timeout 10 --max-time 20 \
    -H "X-Agent-Key: $AGENT_KEY" -H 'Content-Type: application/json' \
    -d '{"snapshot":{"installed":null,"error":"缺少 Python 3，代理管理不可用，请检查采集安装日志"},"report_only":true}' \
    "$PANEL_BASE/api/server-agent/clashctl?server_id=$SERVER_ID" || true
fi

# 面板上的代理版本更新了：等这次运行结束后自行重装（失败的话一小时后再试）
NEWV="$(echo "$RESP" | sed -n 's/.*"agent_version":"\([0-9A-Za-z.]*\)".*/\1/p')"
if [ -n "$NEWV" ] && [ "$NEWV" != "$AGENT_VERSION" ] && command -v systemd-run >/dev/null 2>&1; then
  MARK="/run/zt-panel-agent/update-$NEWV"
  if [ ! -f "$MARK" ] || [ $(( $(date +%s) - $(stat -c %Y "$MARK") )) -gt 3600 ]; then
    mkdir -p /run/zt-panel-agent; touch "$MARK"
    systemd-run --quiet --unit="zt-panel-agent-update-$(date +%s)" --on-active=15 /bin/bash -c \
      "curl -fsS --max-time 60 '$PANEL_BASE/server-agent.sh' | bash -s '$SERVER_ID' '$AGENT_KEY'" >/dev/null 2>&1 || true
  fi
fi
AGENT
bash -n "$agent"
chmod 755 "$agent"
mv -f "$agent" /usr/local/bin/zt-panel-agent
}
write_exit_timer() {
if [ "$FAST_EXIT" = 1 ]; then
  command -v flock >/dev/null 2>&1 || fail "快速出口同步需要 flock"
  cat > /etc/systemd/system/zt-panel-exits.service <<'EOF'
[Unit]
Description=Apply changed ZeroTier exit choices
After=network-online.target

[Service]
Type=oneshot
TimeoutStartSec=1min
ExecStart=/usr/local/bin/zt-panel-agent --exit-only
EOF
  cat > /etc/systemd/system/zt-panel-exits.timer <<'EOF'
[Unit]
Description=Check for ZeroTier exit changes

[Timer]
OnBootSec=3s
OnUnitInactiveSec=3s
AccuracySec=500ms

[Install]
WantedBy=timers.target
EOF
else
  systemctl disable --now zt-panel-exits.timer >/dev/null 2>&1 || true
  systemctl stop zt-panel-exits.service >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/zt-panel-exits.{service,timer}
fi
}

# For an already enrolled exit, upgrade only the worker and its new timer.
# Leave the running proxy manager, ZeroTier and existing metrics timer alone.
if [ "$FAST_EXIT" = 1 ] &&
   grep -Fqx "SERVER_ID='$SERVER_ID'" /etc/zt-panel-agent/agent.conf 2>/dev/null &&
   grep -Fqx "AGENT_KEY='$AGENT_KEY'" /etc/zt-panel-agent/agent.conf; then
    write_exit_timer
    install_agent_worker
    conf=$(mktemp /etc/zt-panel-agent/agent.XXXXXX)
    sed "s/^AGENT_VERSION=.*/AGENT_VERSION='$AGENT_VERSION'/" /etc/zt-panel-agent/agent.conf > "$conf"
    grep -Fqx "AGENT_VERSION='$AGENT_VERSION'" "$conf"
    systemctl daemon-reload
    systemctl enable --now zt-panel-exits.timer >/dev/null 2>&1 || fail "启动出口同步失败"
    mv -f "$conf" /etc/zt-panel-agent/agent.conf
    log "出口已启用快速同步"
    exit 0
fi

mkdir -p /etc/zt-panel-agent
umask 077
cat > /etc/zt-panel-agent/agent.conf <<EOF
PANEL_BASE='$PANEL_BASE'
SERVER_ID='$SERVER_ID'
AGENT_KEY='$AGENT_KEY'
AGENT_VERSION='$AGENT_VERSION'
EOF
chmod 600 /etc/zt-panel-agent/agent.conf
umask 022

mkdir -p /usr/local/lib/zt-panel-agent
cat > /usr/local/lib/zt-panel-agent/clashctl.py <<'CLASHCTL_WORKER'
__CLASHCTL_WORKER__
CLASHCTL_WORKER
chmod 700 /usr/local/lib/zt-panel-agent/clashctl.py
# Python 只用于代理管理；安装失败不影响原有监控和出口转发。
if ! command -v python3 >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y python3 || true
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y python3 || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y python3 || true
  fi
fi

cat > /usr/local/bin/zt-panel-clashctl <<'CLASHCTL_SERVICE'
#!/bin/bash
set -eu
. /etc/zt-panel-agent/agent.conf
export PANEL_BASE SERVER_ID AGENT_KEY
exec python3 /usr/local/lib/zt-panel-agent/clashctl.py --daemon
CLASHCTL_SERVICE
chmod 700 /usr/local/bin/zt-panel-clashctl

cat > /etc/systemd/system/zt-panel-clashctl.service <<'CLASHCTL_UNIT'
[Unit]
Description=ZeroTier panel clashctl realtime management
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/zt-panel-clashctl
Restart=always
RestartSec=3
KillMode=mixed
TimeoutStopSec=15min
UMask=0077

[Install]
WantedBy=multi-user.target
CLASHCTL_UNIT

install_agent_worker

cat > /etc/systemd/system/zt-panel-agent.service <<'EOF'
[Unit]
Description=ZeroTier panel server metrics agent
After=network-online.target

[Service]
Type=oneshot
TimeoutStartSec=15min
ExecStart=/usr/local/bin/zt-panel-agent
EOF

cat > /etc/systemd/system/zt-panel-agent.timer <<'EOF'
[Unit]
Description=Run zt-panel-agent every minute

[Timer]
OnCalendar=*-*-* *:*:00
AccuracySec=5
RandomizedDelaySec=20

[Install]
WantedBy=timers.target
EOF

write_exit_timer

systemctl daemon-reload
systemctl enable --now zt-panel-agent.timer >/dev/null 2>&1 || fail "启动定时器失败"
if [ "$FAST_EXIT" = 1 ]; then
  systemctl enable --now zt-panel-exits.timer >/dev/null 2>&1 || fail "启动出口同步失败"
fi
if command -v python3 >/dev/null 2>&1; then
  systemctl enable zt-panel-clashctl.service >/dev/null 2>&1 || fail "启用代理管理服务失败"
  systemctl restart zt-panel-clashctl.service || fail "启动代理管理实时通道失败"
fi

log "正在做首次上报（约 5 秒）…"
if RESP="$(/usr/local/bin/zt-panel-agent 2>&1)"; then
  log "首次上报成功，之后每分钟自动上报。"
else
  log "首次上报失败：$RESP"
  log "定时器已装好，会每分钟重试；请检查本机能否访问 $PANEL_BASE"
fi
log "卸载：systemctl disable --now zt-panel-agent.timer zt-panel-exits.timer zt-panel-clashctl.service && rm -rf /etc/zt-panel-agent /usr/local/lib/zt-panel-agent /usr/local/bin/zt-panel-agent /usr/local/bin/zt-panel-clashctl /etc/systemd/system/zt-panel-agent.* /etc/systemd/system/zt-panel-exits.* /etc/systemd/system/zt-panel-clashctl.service"
BASH;
        return str_replace(
            ['__PANEL_BASE__', '__AGENT_VERSION__', '__FAST_EXIT_VERSION__', '__FAST_EXIT_SERVERS__', '__CLASHCTL_WORKER__', '__REGIONAL_DNS_SERVER__', '__REGIONAL_DNS_PROVISION__'],
            [ServerEnroll::bashQuote(ServerEnroll::panelBase()), ServerEnroll::bashQuote(self::AGENT_VERSION), ServerEnroll::bashQuote(self::FAST_EXIT_VERSION), implode(' ', array_map('intval', $settings['fast_exit_servers'] ?? [])), file_get_contents(__DIR__ . '/../../exit/agents/clashctl_agent.py'), (string) ($deployment['server_id'] ?? 0), RegionalExitDNS::buildProvisionScript($deployment)],
            $script
        );
    }
}
