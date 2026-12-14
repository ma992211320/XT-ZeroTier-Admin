<?php
namespace App\Helpers;

require_once __DIR__ . '/Schema.php';
require_once __DIR__ . '/Security.php';
require_once __DIR__ . '/ZeroTierApi.php';
require_once __DIR__ . '/../../modules/server/helpers/ServerMetrics.php';
require_once __DIR__ . '/../../modules/server/helpers/ServerCredentialUpdate.php';

class ServerEnroll {
    public const TOKEN_TTL = 7200;
    public const RATE_LIMIT = 10;
    public const RATE_WINDOW = 3600;

    public static function getSetting($db, $key, $default = '') {
        Schema::ensure($db);
        $row = $db->fetchOne('SELECT `value` FROM `settings` WHERE `key` = ?', [$key]);
        if (!$row || !array_key_exists('value', $row) || $row['value'] === null) {
            return $default;
        }
        return (string) $row['value'];
    }

    public static function getPanelSettings($db) {
        return [
            'panel_public_ip' => self::getSetting($db, 'panel_public_ip'),
            'panel_extra_ips' => self::getSetting($db, 'panel_extra_ips'),
            'zt_download_base' => self::getSetting($db, 'zt_download_base'),
        ];
    }

    public static function saveSetting($db, $key, $value) {
        Schema::ensure($db);
        $db->execute(
            'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = ?',
            [$key, $value, $value]
        );
    }

    public static function panelBase() {
        $forwarded = strtolower((string) ($_SERVER['HTTP_X_FORWARDED_PROTO'] ?? ''));
        $https = (!empty($_SERVER['HTTPS']) && $_SERVER['HTTPS'] !== 'off')
            || $forwarded === 'https'
            || (string) ($_SERVER['SERVER_PORT'] ?? '') === '443';
        $host = trim((string) ($_SERVER['HTTP_HOST'] ?? 'localhost'));
        if ($host === '') {
            $host = 'localhost';
        }
        return ($https ? 'https' : 'http') . '://' . $host;
    }

    public static function hostIpGuess() {
        $host = trim((string) ($_SERVER['HTTP_HOST'] ?? ''));
        $host = preg_replace('/:\d+$/', '', $host);
        $normalized = self::normalizeIp($host);
        if ($normalized !== null) {
            return $normalized;
        }
        if ($host === '' || $host === 'localhost' || $host === '127.0.0.1') {
            return null;
        }
        $resolved = @gethostbyname($host);
        return self::normalizeIp($resolved);
    }

    public static function resolvePanelIps($db) {
        $settings = self::getPanelSettings($db);
        $ips = [];
        $primary = self::normalizeIp($settings['panel_public_ip']);
        if ($primary === null) {
            $primary = self::hostIpGuess();
        }
        if ($primary !== null) {
            $ips[] = $primary;
        }
        foreach (preg_split('/[\s,;]+/', (string) $settings['panel_extra_ips']) as $part) {
            $ip = self::normalizeIp($part);
            if ($ip !== null) {
                $ips[] = $ip;
            }
        }
        return array_values(array_unique($ips));
    }

    public static function normalizeIp($raw) {
        $raw = trim((string) $raw);
        if ($raw === '') {
            return null;
        }
        $raw = preg_replace('#/\d+$#', '', $raw);
        if ($raw === '0.0.0.0' || $raw === '::' || strpos($raw, '0.0.0.0') === 0) {
            return null;
        }
        if (filter_var($raw, FILTER_VALIDATE_IP)) {
            return $raw;
        }
        return null;
    }

    public static function hashToken($token) {
        return hash('sha256', (string) $token);
    }

    public static function findUsableToken($db, $k) {
        $k = trim((string) $k);
        if ($k === '' || !preg_match('/^[a-f0-9]{32,128}$/i', $k)) {
            return null;
        }
        Schema::ensure($db);
        return $db->fetchOne(
            'SELECT * FROM server_enroll_tokens WHERE token_hash = ? AND expires_at > NOW() AND used_at IS NULL',
            [self::hashToken($k)]
        ) ?: null;
    }

    public static function clientIp() {
        $ip = (string) ($_SERVER['REMOTE_ADDR'] ?? '0.0.0.0');
        return $ip !== '' ? $ip : '0.0.0.0';
    }

    public static function assertRateLimit($action) {
        $dir = ROOT_DIR . '/logs/enroll-rate';
        if (!is_dir($dir)) {
            @mkdir($dir, 0755, true);
        }
        $safeIp = preg_replace('/[^0-9a-fA-F:.]/', '_', self::clientIp());
        $file = $dir . '/' . preg_replace('/[^a-z0-9_-]/i', '', $action) . '-' . $safeIp . '.log';
        $now = time();
        $kept = [];
        if (is_file($file)) {
            foreach ((array) @file($file, FILE_IGNORE_NEW_LINES | FILE_SKIP_EMPTY_LINES) as $line) {
                $ts = (int) $line;
                if ($ts > $now - self::RATE_WINDOW) {
                    $kept[] = $ts;
                }
            }
        }
        if (count($kept) >= self::RATE_LIMIT) {
            return false;
        }
        $kept[] = $now;
        @file_put_contents($file, implode("\n", $kept) . "\n", LOCK_EX);
        return true;
    }

    public static function bashQuote($value) {
        return "'" . str_replace("'", "'\\''", (string) $value) . "'";
    }

    public static function buildInstallCommand($k) {
        // 不走本机代理：面板要按下载脚本的来源 IP 认出这台服务器的真实地址
        return 'curl -fsSL --noproxy \'*\' "' . self::panelBase() . '/install-zt.sh?k=' . rawurlencode($k) . '" | sudo bash';
    }

    public static function buildInstallScript($db, array $token) {
        $settings = self::getPanelSettings($db);
        $ips = self::resolvePanelIps($db);
        $base = rtrim((string) $settings['zt_download_base']);
        if ($base === '' || !preg_match('#^https?://#i', $base)) {
            $base = 'https://download.zerotier.com';
        }
        $base = rtrim($base, '/');

        $enrollKey = self::bashQuote((string) ($token['plain_k'] ?? ''));
        $serverName = self::bashQuote((string) ($token['name'] ?? ''));
        $panelBase = self::bashQuote(self::panelBase());
        $panelIps = self::bashQuote(implode(',', $ips));
        $downloadBase = self::bashQuote($base);
        $ztInstall = self::ztInstallSection();
        // 面板看到的下载脚本来源 IP，优先于国外查 IP 网站（本机设了出口时那些网站看到的是出口 IP）
        $seen = self::clientIp();
        $seenIp = self::bashQuote(filter_var($seen, FILTER_VALIDATE_IP, FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE) ? $seen : '');

        $script = <<<BASH
#!/bin/bash
set -eu

ENROLL_KEY={$enrollKey}
PANEL_BASE={$panelBase}
PANEL_IPS={$panelIps}
SERVER_NAME={$serverName}
ZT_DOWNLOAD_BASE={$downloadBase}
SEEN_IP={$seenIp}

log() { echo "[zt-enroll] \$*"; }
fail() { echo "[zt-enroll] 失败: \$*" >&2; exit 1; }

{$ztInstall}

if [ -z "\$PANEL_IPS" ]; then
  fail "脚本未嵌入面板 IP，请在系统设置填写面板公网 IP 后重新生成命令"
fi

ALLOW_JSON=""
IFS=',' read -r -a IP_ARR <<< "\$PANEL_IPS"
for ip in "\${IP_ARR[@]}"; do
  ip="\$(echo "\$ip" | tr -d '[:space:]')"
  [ -n "\$ip" ] || continue
  if echo "\$ip" | grep -q ':'; then
    cidr="\${ip}/128"
  else
    cidr="\${ip}/32"
  fi
  if [ -z "\$ALLOW_JSON" ]; then
    ALLOW_JSON="\"\$cidr\""
  else
    ALLOW_JSON="\${ALLOW_JSON}, \"\$cidr\""
  fi
done

mkdir -p /var/lib/zerotier-one
cat > /var/lib/zerotier-one/local.conf <<EOF
{
  "settings": {
    "portMappingEnabled": true,
    "softwareUpdate": "disable",
    "local": "0.0.0.0",
    "allowManagementFrom": [\$ALLOW_JSON]
  }
}
EOF
log "已写入 local.conf，仅放行面板 IP"

if command -v systemctl >/dev/null 2>&1; then
  systemctl enable zerotier-one >/dev/null 2>&1 || true
  systemctl restart zerotier-one
  systemctl enable --now zerotier-one >/dev/null 2>&1 || true
else
  fail "需要 systemd 才能启动 zerotier-one"
fi

TOKEN=""
i=0
while [ "\$i" -lt 40 ]; do
  if [ -s /var/lib/zerotier-one/authtoken.secret ]; then
    TOKEN="\$(tr -d '[:space:]' < /var/lib/zerotier-one/authtoken.secret)"
    [ -n "\$TOKEN" ] && break
  fi
  i=\$((i + 1))
  sleep 1
done
[ -n "\$TOKEN" ] || fail "等待 authtoken.secret 超时"

NODE="\$(zerotier-cli info 2>/dev/null | awk '{print \$3}' || true)"
echo "\$NODE" | grep -Eq '^[0-9a-f]{10}\$' || NODE=""

# 优先用面板看到的来源 IP：本机若设了出口，国外查 IP 网站看到的是出口的 IP
PUBLIC_IP="\$SEEN_IP"
if [ -z "\$PUBLIC_IP" ]; then
  for url in https://api.ipify.org https://ifconfig.me/ip https://icanhazip.com; do
    PUBLIC_IP="\$(curl -fsS --connect-timeout 5 --max-time 8 "\$url" 2>/dev/null | tr -d '[:space:]' || true)"
    if echo "\$PUBLIC_IP" | grep -Eq '^[0-9.]+$|^[0-9a-fA-F:]+$'; then
      break
    fi
    PUBLIC_IP=""
  done
fi
log "本机公网 IP: \$PUBLIC_IP"
if [ -z "\$PUBLIC_IP" ]; then
  PUBLIC_IP="\$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if(\$i=="src"){print \$(i+1); exit}}' || true)"
fi
[ -n "\$PUBLIC_IP" ] || fail "无法探测本机公网 IP"

if command -v ufw >/dev/null 2>&1; then
  ufw allow 9993/tcp >/dev/null 2>&1 || true
  ufw allow 9993/udp >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld; then
  firewall-cmd --permanent --add-port=9993/tcp >/dev/null 2>&1 || true
  firewall-cmd --permanent --add-port=9993/udp >/dev/null 2>&1 || true
  firewall-cmd --reload >/dev/null 2>&1 || true
fi
log "已尝试放行本机防火墙 TCP/UDP 9993。云安全组需在控制台手动放行，脚本改不了。"

RESP="\$(curl -fsS --noproxy '*' --connect-timeout 10 --max-time 30 -X POST "\${PANEL_BASE}/api/enroll-server" \\
  --data-urlencode "k=\${ENROLL_KEY}" \\
  --data-urlencode "name=\${SERVER_NAME}" \\
  --data-urlencode "ip=\${PUBLIC_IP}" \\
  --data-urlencode "port=9993" \\
  --data-urlencode "api_token=\${TOKEN}" \\
  --data-urlencode "node_id=\${NODE}" \\
  --data-urlencode "hostname=\$(hostname)" )" || fail "回填本系统失败，请检查面板地址是否可达"

log "回填成功: \$(echo "\$RESP" | sed 's/"agent_key":"[^"]*"/"agent_key":"***"/')"

AGENT_SID="\$(echo "\$RESP" | grep -o '"server_id":[0-9]*' | head -1 | cut -d: -f2 || true)"
AGENT_KEY="\$(echo "\$RESP" | grep -o '"agent_key":"[a-f0-9]*"' | head -1 | cut -d'"' -f4 || true)"
if [ -n "\$AGENT_SID" ] && [ -n "\$AGENT_KEY" ]; then
  log "安装服务器监控（内存、硬盘、带宽）"
  if ! curl -fsSL --connect-timeout 10 --max-time 30 "\${PANEL_BASE}/server-agent.sh" | bash -s -- "\$AGENT_SID" "\$AGENT_KEY"; then
    log "监控安装失败，不影响 ZeroTier。可稍后在面板「编辑服务器」页重新生成监控命令。"
  fi
else
  log "面板未返回监控密钥，跳过监控安装。可在面板「编辑服务器」页生成监控命令。"
fi

__EXIT_SECTION__
log "完成。请回到面板添加页，等待自动跳转服务器列表。"
BASH;
        return str_replace('__EXIT_SECTION__', self::exitSection($db, $token), $script);
    }

    /**
     * 出口服务器一键添加：控制器装好、监控装好后，加入选的各网络和它们的 Moon，
     * 等拿到 ZeroTier IP 后让面板设为出口。只做控制器时返回空串。
     */
    private static function exitSection($db, array $token) {
        $ids = array_filter(array_map('intval', explode(',', (string) ($token['exit_networks'] ?? ''))));
        if (!$ids) {
            return '';
        }
        $nwids = [];
        $moons = [];
        foreach ($ids as $id) {
            $n = $db->fetchOne('SELECT network_id, moon_id FROM networks WHERE id = ?', [$id]);
            if (!$n || !preg_match('/^[a-f0-9]{16}$/D', (string) $n['network_id'])) {
                continue;
            }
            $nwids[] = $n['network_id'];
            $moon = strtolower((string) ($n['moon_id'] ?? ''));
            if (preg_match('/^[a-f0-9]{10}$/D', $moon)) {
                $moons[$moon] = true;
            }
        }
        $vars = 'EXIT_NWIDS=' . self::bashQuote(implode(' ', $nwids)) . "\n"
            . 'EXIT_MOONS=' . self::bashQuote(implode(' ', array_keys($moons))) . "\n";
        return $vars . <<<'BASH'
[ -n "$NODE" ] || fail "读不到本机 ZeroTier 节点地址，无法做出口"
[ -n "${AGENT_SID:-}" ] && [ -n "${AGENT_KEY:-}" ] || fail "面板没返回监控密钥，出口转发需要监控代理"
[ -x /usr/local/bin/zt-panel-agent ] || fail "监控代理没装上，出口转发需要它；可在面板编辑服务器页重新生成监控命令后再试"
command -v iptables >/dev/null 2>&1 || fail "本机没有 iptables，做不了出口"

log "出口服务器：加入要做出口的网络"
for NW in $EXIT_NWIDS; do
  zerotier-cli join "$NW" >/dev/null && log "已加入网络 $NW" || log "加入网络 $NW 失败"
done
for M in $EXIT_MOONS; do
  [ "$M" = "$NODE" ] && continue
  if zerotier-cli orbit "$M" "$M" >/dev/null 2>&1; then
    log "已加入 Moon $M"
  else
    log "加入 Moon $M 失败，不影响使用；监控代理之后会再试"
  fi
done

log "等待各网络分配 ZeroTier IP（最多 2 分钟）…"
i=0
while [ "$i" -lt 60 ]; do
  MISSING=""
  for NW in $EXIT_NWIDS; do
    zerotier-cli listnetworks 2>/dev/null | awk -v n="$NW" '$3==n && / OK /' | grep -Eq '[0-9]+(\.[0-9]+){3}' || MISSING="$MISSING $NW"
  done
  [ -z "$MISSING" ] && break
  i=$((i + 1))
  sleep 2
done
[ -z "$MISSING" ] || log "这些网络 2 分钟内没拿到 IP，先跳过：$MISSING（到网站网络详情看是否已授权）"

R=""
i=0
while [ "$i" -lt 10 ]; do
  R="$(curl -sS --connect-timeout 10 --max-time 20 -X POST "$PANEL_BASE/api/server-agent/exit-ready"     -H "X-Agent-Key: $AGENT_KEY" --data-urlencode "server_id=$AGENT_SID" || true)"
  echo "$R" | grep -q '"ok":true' && break
  i=$((i + 1))
  sleep 3
done
echo "$R" | grep -q '"ok":true' || fail "设为出口失败：$(echo "$R" | grep -o '"error":"[^"]*"' | cut -d'"' -f4)"
log "已设为出口：$(echo "$R" | grep -o '"exits":{[^}]*}' | sed 's/"exits"://')，约 1 分钟内开始转发。"
BASH;
    }

    /**
     * 安装脚本里「检查 root → 识别发行版 → 没装 ZeroTier 就装」这一段，控制器接入和出口服务器共用。
     * 需要脚本里先定义 log、fail 和 ZT_DOWNLOAD_BASE。
     */
    public static function ztInstallSection() {
        return <<<BASH
if [ "\$(id -u)" -ne 0 ]; then
  fail "请使用 root 或 sudo 运行"
fi

if [ ! -f /etc/os-release ]; then
  fail "找不到 /etc/os-release，无法识别系统"
fi

. /etc/os-release
OS_ID="\${ID:-unknown}"
OS_LIKE="\${ID_LIKE:-}"
OS_VER="\${VERSION_ID:-}"
OS_CODE="\${VERSION_CODENAME:-}"
OS_MAJOR="\${OS_VER%%.*}"
ARCH="\$(uname -m)"
PKG=""
command -v apt-get >/dev/null 2>&1 && PKG=apt
command -v dnf >/dev/null 2>&1 && PKG=dnf
command -v yum >/dev/null 2>&1 && [ -z "\$PKG" ] && PKG=yum

FAMILY="unknown"
EL_VER=""
APT_SUITE=""

case "\$OS_ID" in
  alpine|openwrt)
    echo "----- /etc/os-release -----"
    cat /etc/os-release || true
    fail "不支持 \$OS_ID（无 systemd 或非目标环境）"
    ;;
esac

if [ "\$OS_ID" = "centos" ] && [ "\$OS_MAJOR" = "6" ]; then
  echo "----- /etc/os-release -----"
  cat /etc/os-release || true
  fail "不支持 CentOS 6"
fi

case "\$OS_ID" in
  ubuntu|debian)
    FAMILY=apt
    APT_SUITE="\$OS_CODE"
    if [ -z "\$APT_SUITE" ]; then
      case "\$OS_VER" in
        24.04*) APT_SUITE=noble ;;
        22.04*) APT_SUITE=jammy ;;
        20.04*) APT_SUITE=focal ;;
        13*) APT_SUITE=trixie ;;
        12*) APT_SUITE=bookworm ;;
        11*) APT_SUITE=bullseye ;;
        10*) APT_SUITE=buster ;;
        *) APT_SUITE=bookworm ;;
      esac
    fi
    ;;
  centos|rhel|rocky|almalinux|ol|fedora)
    FAMILY=el
    EL_VER="\$OS_MAJOR"
    [ "\$EL_VER" = "10" ] && EL_VER=9
    ;;
  alinux|alibaba|alinux3)
    FAMILY=el
    case "\$OS_MAJOR" in
      2) EL_VER=7 ;;
      3) EL_VER=8 ;;
      *) EL_VER=9 ;;
    esac
    ;;
  tencentos|tlinux)
    FAMILY=el
    case "\$OS_MAJOR" in
      2) EL_VER=7 ;;
      3) EL_VER=8 ;;
      *) EL_VER=9 ;;
    esac
    ;;
  opencloudos|anolis|openeuler)
    FAMILY=el
    case "\$OS_MAJOR" in
      7|8|9) EL_VER="\$OS_MAJOR" ;;
      *) EL_VER=8 ;;
    esac
    ;;
  *)
    case " \$OS_LIKE " in
      *" debian "*|*" ubuntu "*)
        FAMILY=apt
        APT_SUITE="\${OS_CODE:-bookworm}"
        ;;
      *" rhel "*|*" fedora "*|*" centos "*)
        FAMILY=el
        EL_VER="\${OS_MAJOR:-8}"
        ;;
    esac
    ;;
esac

ROUTE="跳过"
if [ "\$FAMILY" = "apt" ]; then
  ROUTE="APT \${APT_SUITE}"
elif [ "\$FAMILY" = "el" ]; then
  ROUTE="EL\${EL_VER}"
fi

log "检测到: \$OS_ID \${OS_VER:-?} / \$ARCH / \${PKG:-none} / 将走 \$ROUTE"

already_installed() {
  command -v zerotier-cli >/dev/null 2>&1
}

try_official() {
  log "尝试官方安装脚本"
  if curl -fsSL --connect-timeout 10 --max-time 90 https://install.zerotier.com -o /tmp/zt-official-install.sh; then
    if bash /tmp/zt-official-install.sh; then
      return 0
    fi
  fi
  return 1
}

install_apt_repo() {
  [ -n "\$APT_SUITE" ] || fail "无法确定 Debian/Ubuntu 套件名"
  mkdir -p /usr/share/keyrings
  curl -fsSL --connect-timeout 10 --max-time 60 "\${ZT_DOWNLOAD_BASE}/contact%40zerotier.com.gpg" | gpg --dearmor -o /usr/share/keyrings/zerotier-one-archive-keyring.gpg
  echo "deb [signed-by=/usr/share/keyrings/zerotier-one-archive-keyring.gpg] \${ZT_DOWNLOAD_BASE}/debian/\${APT_SUITE} \${APT_SUITE} main" > /etc/apt/sources.list.d/zerotier.list
  apt-get update -y
  DEBIAN_FRONTEND=noninteractive apt-get install -y zerotier-one
}

install_el_repo() {
  [ -n "\$EL_VER" ] || fail "无法确定 EL 版本"
  cat > /etc/yum.repos.d/zerotier.repo <<EOF
[zerotier]
name=ZeroTier, Inc.
baseurl=\${ZT_DOWNLOAD_BASE}/redhat/el/\${EL_VER}
enabled=1
gpgcheck=1
gpgkey=\${ZT_DOWNLOAD_BASE}/contact%40zerotier.com.gpg
EOF
  if command -v dnf >/dev/null 2>&1; then
    dnf -y install zerotier-one
  else
    yum -y install zerotier-one
  fi
}

if already_installed; then
  log "已安装 ZeroTier，跳过安装"
else
  INSTALLED=0
  if try_official && already_installed; then
    INSTALLED=1
    log "官方脚本安装成功"
  fi
  if [ "\$INSTALLED" -eq 0 ]; then
    log "官方脚本失败，改用家族源: \$ROUTE"
    case "\$FAMILY" in
      apt) install_apt_repo ;;
      el) install_el_repo ;;
      *)
        echo "----- /etc/os-release -----"
        cat /etc/os-release || true
        fail "无法识别发行版，请改用手填添加。ID=\$OS_ID LIKE=\$OS_LIKE VER=\$OS_VER ARCH=\$ARCH"
        ;;
    esac
    already_installed || fail "安装完成但找不到 zerotier-cli"
  fi
fi
BASH;
    }

    /**
     * 出口服务器一键添加脚本：没装 ZeroTier 就装 → 加入网络 → 回填面板（授权、命名）
     * → 装监控脚本（含出口转发）→ 拿到 ZeroTier IP 后通知面板设为出口。
     */
    public static function buildExitInstallScript($db, $k, $networkId, $name, $moonId = '') {
        $moonId = preg_match('/^[a-f0-9]{10}$/D', strtolower((string) $moonId)) ? strtolower((string) $moonId) : '';
        $vars = 'ENROLL_KEY=' . self::bashQuote($k) . "\n"
            . 'MOON_ID=' . self::bashQuote($moonId) . "\n"
            . 'PANEL_BASE=' . self::bashQuote(self::panelBase()) . "\n"
            . 'NETWORK_ID=' . self::bashQuote($networkId) . "\n"
            . 'SERVER_NAME=' . self::bashQuote($name) . "\n"
            . 'ZT_DOWNLOAD_BASE=' . self::bashQuote(self::ztDownloadBase($db)) . "\n";
        $ztInstall = self::ztInstallSection();
        $main = <<<'BASH'
if command -v systemctl >/dev/null 2>&1; then
  systemctl enable --now zerotier-one >/dev/null 2>&1 || systemctl restart zerotier-one
else
  fail "需要 systemd 才能启动 zerotier-one"
fi

NODE=""
i=0
while [ "$i" -lt 40 ]; do
  NODE="$(zerotier-cli info 2>/dev/null | awk '{print $3}')"
  echo "$NODE" | grep -Eq '^[0-9a-f]{10}$' && break
  NODE=""
  i=$((i + 1))
  sleep 1
done
[ -n "$NODE" ] || fail "ZeroTier 服务没起来，读不到本机节点地址"
log "本机节点地址: $NODE"

zerotier-cli join "$NETWORK_ID" >/dev/null || fail "加入网络 $NETWORK_ID 失败"
log "已加入网络 $NETWORK_ID"

# 加入网络的 Moon：世界 ID 和种子都是控制器节点地址，连控制器和其他成员更快更稳
if [ -n "$MOON_ID" ]; then
  if zerotier-cli orbit "$MOON_ID" "$MOON_ID" >/dev/null 2>&1; then
    log "已加入 Moon $MOON_ID"
  else
    log "加入 Moon $MOON_ID 失败，不影响使用；监控代理之后会再试"
  fi
fi

if command -v ufw >/dev/null 2>&1; then
  ufw allow 9993/udp >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld; then
  firewall-cmd --permanent --add-port=9993/udp >/dev/null 2>&1 || true
  firewall-cmd --reload >/dev/null 2>&1 || true
fi
log "已尝试放行本机防火墙 UDP 9993（ZeroTier 直连用）。云安全组需在控制台放行 UDP 9993，否则会绕中转、速度慢。"

PUBLIC_IP=""
for url in https://api.ipify.org https://ifconfig.me/ip https://icanhazip.com; do
  PUBLIC_IP="$(curl -fsS --connect-timeout 5 --max-time 8 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
  echo "$PUBLIC_IP" | grep -Eq '^[0-9.]+$|^[0-9a-fA-F:]+$' && break
  PUBLIC_IP=""
done
if [ -z "$PUBLIC_IP" ]; then
  PUBLIC_IP="$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}' || true)"
fi
[ -n "$PUBLIC_IP" ] || fail "无法探测本机公网 IP"

RESP="$(curl -sS --connect-timeout 10 --max-time 30 -X POST "$PANEL_BASE/api/exit-enroll" \
  --data-urlencode "k=$ENROLL_KEY" \
  --data-urlencode "node_id=$NODE" \
  --data-urlencode "ip=$PUBLIC_IP" \
  --data-urlencode "hostname=$(hostname)")" || fail "连不上面板 $PANEL_BASE"
echo "$RESP" | grep -q '"ok":true' || fail "面板拒绝：$(echo "$RESP" | grep -o '"error":"[^"]*"' | cut -d'"' -f4)"
SID="$(echo "$RESP" | grep -o '"server_id":[0-9]*' | head -1 | cut -d: -f2)"
AGENT_KEY="$(echo "$RESP" | grep -o '"agent_key":"[a-f0-9]*"' | head -1 | cut -d'"' -f4)"
log "面板已授权本机，名称：$SERVER_NAME"

log "安装服务器监控（含出口转发）"
curl -fsSL --connect-timeout 10 --max-time 30 "$PANEL_BASE/server-agent.sh" | bash -s -- "$SID" "$AGENT_KEY" \
  || fail "监控脚本安装失败，出口转发需要它"

log "等待分配 ZeroTier IP…"
ZT_IP=""
i=0
while [ "$i" -lt 60 ]; do
  ZT_IP="$(zerotier-cli listnetworks 2>/dev/null | awk -v n="$NETWORK_ID" '$3==n && / OK /{print $NF}' | grep -Eo '[0-9]+(\.[0-9]+){3}' | head -1 || true)"
  [ -n "$ZT_IP" ] && break
  i=$((i + 1))
  sleep 2
done
[ -n "$ZT_IP" ] || fail "2 分钟内没拿到 ZeroTier IP，请在网站网络详情里看这台是否已授权"
log "ZeroTier IP: $ZT_IP"

i=0
while [ "$i" -lt 10 ]; do
  R="$(curl -sS --connect-timeout 10 --max-time 20 -X POST "$PANEL_BASE/api/server-agent/exit-ready" \
    -H "X-Agent-Key: $AGENT_KEY" --data-urlencode "server_id=$SID" || true)"
  echo "$R" | grep -q '"ok":true' && break
  i=$((i + 1))
  sleep 3
done
echo "$R" | grep -q '"ok":true' || fail "设为出口失败：$(echo "$R" | grep -o '"error":"[^"]*"' | cut -d'"' -f4)"
log "完成：已设为出口，约 1 分钟内开始转发。回网站网络详情就能看到「$SERVER_NAME」。"
BASH;
        return "#!/bin/bash\nset -eu\n\n" . $vars
            . "\nlog() { echo \"[zt-exit] \$*\"; }\nfail() { echo \"[zt-exit] 失败: \$*\" >&2; exit 1; }\n\n"
            . $ztInstall . "\n\n" . $main . "\n";
    }

    /** 下载 ZeroTier 用的镜像地址（系统设置里可改，默认官方）。 */
    public static function ztDownloadBase($db) {
        $base = rtrim((string) (self::getPanelSettings($db)['zt_download_base'] ?? ''));
        if ($base === '' || !preg_match('#^https?://#i', $base)) {
            $base = 'https://download.zerotier.com';
        }
        return rtrim($base, '/');
    }

    /**
     * 用这个令牌连该地址的 ZeroTier 接口，返回本机监听的地址（去掉端口和 198.18 虚拟网卡，排好序），连不上返回 null。
     * 同一台机器两次查到的一样；镜像克隆出来、身份相同的两台机器内网地址不同。
     */
    private static function apiListenAddrs($ip, $port, $apiToken) {
        // 不用 ZeroTierApi：它的缓存只按地址区分，换了令牌也会拿到旧结果
        $ch = curl_init('http://' . $ip . ':' . (int) $port . '/status');
        curl_setopt_array($ch, [
            CURLOPT_RETURNTRANSFER => true, CURLOPT_CONNECTTIMEOUT => 2, CURLOPT_TIMEOUT => 5,
            CURLOPT_PROXY => '', CURLOPT_NOPROXY => '*', CURLOPT_HTTPHEADER => ['X-ZT1-Auth: ' . $apiToken],
        ]);
        $body = curl_exec($ch);
        $code = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        curl_close($ch);
        $st = $code === 200 ? json_decode((string) $body, true) : null;
        if (!is_array($st) || empty($st['address'])) {
            return null;
        }
        $out = [];
        foreach ((array) ($st['config']['settings']['listeningOn'] ?? []) as $a) {
            $host = preg_replace('#/\d+$#', '', (string) $a);
            if ($host !== '' && strpos($host, '198.18.') !== 0 && strpos($host, '198.19.') !== 0) { $out[$host] = true; }
        }
        $out = array_keys($out);
        sort($out);
        return $out;
    }

    public static function enroll($db, array $payload) {
        $k = trim((string) ($payload['k'] ?? ''));
        $token = self::findUsableToken($db, $k);
        if (!$token) {
            return ['ok' => false, 'error' => '接入密钥无效、已使用或已过期', 'http' => 403];
        }

        $name = trim((string) ($payload['name'] ?? ''));
        if ($name === '') {
            $name = trim((string) ($token['name'] ?? ''));
        }
        if ($name === '') {
            $name = '新服务器-' . date('YmdHi');
        }
        $name = mb_substr($name, 0, 80);

        $ip = self::normalizeIp($payload['ip'] ?? '');
        $port = (int) ($payload['port'] ?? 9993);
        $apiToken = trim((string) ($payload['api_token'] ?? ''));
        $hostname = trim((string) ($payload['hostname'] ?? ''));

        if ($ip === null || $port < 1 || $port > 65535 || $apiToken === '') {
            return ['ok' => false, 'error' => '缺少有效的 ip、端口或 API 令牌', 'http' => 400];
        }
        if (strlen($apiToken) > 255) {
            return ['ok' => false, 'error' => 'API 令牌过长', 'http' => 400];
        }
        $isExit = trim((string) ($token['exit_networks'] ?? '')) !== '';
        $nodeId = strtolower(trim((string) ($payload['node_id'] ?? '')));
        if ($isExit && !preg_match('/^[a-f0-9]{10}$/D', $nodeId)) {
            return ['ok' => false, 'error' => '出口服务器需要回填本机 ZeroTier 节点地址', 'http' => 400];
        }

        $remark = $hostname !== '' ? ('hostname: ' . mb_substr($hostname, 0, 80)) : '';
        // 先按 ZeroTier 节点认机器（出入口 IP 不同、走了出口的服务器，回填的 IP 不可靠），认不出再按 IP
        $hasNode = (bool) preg_match('/^[a-f0-9]{10}$/D', $nodeId);
        $existing = $hasNode
            ? $db->fetchOne('SELECT id, name, ip, port FROM servers WHERE zt_node = ? OR moon_id = ? ORDER BY id LIMIT 1', [$nodeId, $nodeId])
            : null;
        if (!$existing) {
            $existing = $db->fetchOne('SELECT id, name, ip, port, zt_node, moon_id FROM servers WHERE ip = ? AND port = ?', [$ip, $port]);
            $otherNode = $existing ? strtolower((string) ($existing['zt_node'] ?: $existing['moon_id'])) : '';
            if ($hasNode && $otherNode !== '' && $otherNode !== $nodeId) {
                return ['ok' => false, 'http' => 409, 'error' => 'IP ' . $ip . ' 已是服务器「' . $existing['name'] . '」（节点 ' . $otherNode . '），本机节点是 ' . $nodeId
                    . '。多半是本机设了代理或出口，查到的是出口 IP。请先关掉代理再重新生成命令执行'];
            }
        } elseif ($existing['ip'] !== $ip || (int) $existing['port'] !== $port) {
            // 节点相同、回填 IP 不同：可能是同一台机器出入口 IP 不同，也可能是镜像克隆的另一台（ZeroTier 身份被复制了）
            $oldAddrs = self::apiListenAddrs($existing['ip'], (int) $existing['port'], $apiToken);
            $newAddrs = self::apiListenAddrs($ip, $port, $apiToken);
            if ($oldAddrs !== null && $newAddrs !== null && $oldAddrs !== $newAddrs) {
                return ['ok' => false, 'http' => 409, 'error' => '本机和服务器「' . $existing['name'] . '」（' . $existing['ip'] . '）的 ZeroTier 身份相同（节点 ' . $nodeId
                    . '），多半是用同一个系统镜像克隆的。请先在本机重置 ZeroTier 身份，再重新生成命令执行'];
            }
            // 同一台机器：原地址还能用新令牌连上就不动，连不上才换成新回填的地址
            if ($oldAddrs !== null
                || $db->fetchOne('SELECT id FROM servers WHERE ip = ? AND port = ? AND id <> ?', [$ip, $port, (int) $existing['id']])) {
                $ip = $existing['ip'];
                $port = (int) $existing['port'];
            }
        }

        if ($existing) {
            $serverId = (int) $existing['id'];
            try {
                $db->beginTransaction();
                $previous = $db->fetchOne('SELECT * FROM servers WHERE id = ? FOR UPDATE', [$serverId]);
                if (!$previous) {
                    throw new \RuntimeException('服务器记录已变更，请重新接入');
                }
                $next = array_merge($previous, ['ip' => $ip, 'port' => $port, 'api_token' => $apiToken]);
                if (ServerCredentialUpdate::dependentNetworks($db, $previous)) {
                    $next = ServerCredentialUpdate::prepare($db, $previous, $ip, $port, $apiToken);
                }
                $db->execute(
                    'UPDATE servers SET name = ?, ip = ?, port = ?, api_token = ?, remark = CASE WHEN remark IS NULL OR remark = \'\' THEN ? ELSE remark END, updated_at = NOW() WHERE id = ?',
                    [$name, $ip, $port, $apiToken, $remark, $serverId]
                );
                ServerCredentialUpdate::synchronizeCopiedNetworks($db, $previous, $next);
                $db->commit();
            } catch (\Exception $error) {
                if ($db->getPdo()->inTransaction()) { $db->rollBack(); }
                Security::log('服务器重新接入未保存 server_id=' . $serverId, 'error');
                return ['ok' => false, 'http' => 502, 'error' => '服务器重新接入验证或保存失败，原服务器及网络配置已保留，请检查控制器地址和 API 令牌'];
            }
        } else {
            $db->execute(
                'INSERT INTO servers (name, ip, port, api_token, remark, status) VALUES (?, ?, ?, ?, ?, ?)',
                [$name, $ip, $port, $apiToken, $remark, 'inactive']
            );
            $serverId = (int) $db->lastInsertId();
        }

        $status = 'inactive';
        try {
            $api = new ZeroTierApi('http://' . $ip . ':' . $port, $apiToken);
            $api->getStatus();
            $status = 'active';
        } catch (\Exception $e) {
            $status = 'inactive';
        }

        // 有令牌就是控制器（旧版只做出口的服务器重新接入后也升级成控制器）
        $db->execute("UPDATE servers SET status = ?, role = 'controller', updated_at = NOW() WHERE id = ?", [$status, $serverId]);
        $db->execute(
            'UPDATE server_enroll_tokens SET used_at = NOW(), server_id = ? WHERE id = ?',
            [$serverId, (int) $token['id']]
        );

        // 出口服务器一键添加：在选的各网络里预先授权本机节点，脚本随后加入这些网络并设为出口
        $exitNetworks = [];
        if ($isExit) {
            require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
            $exitNetworks = (new \App\Services\NetworkExitService($db))->attachExitNode($serverId, $nodeId, $token, $name);
        }

        $agentKey = null;
        try {
            $agentKey = ServerMetrics::issueKey($db, $serverId);
        } catch (\Exception $e) {
            Security::log('一键接入生成监控密钥失败 server_id=' . $serverId . ': ' . $e->getMessage(), 'error');
        }

        Security::log('服务器一键接入完成 enroll_id=' . (int) $token['id'] . ' server_id=' . $serverId . ' status=' . $status);

        return [
            'ok' => true,
            'http' => 200,
            'server_id' => $serverId,
            'name' => $name,
            'ip' => $ip,
            'port' => $port,
            'status' => $status,
            'agent_key' => $agentKey,
            'exit_networks' => $exitNetworks,
        ];
    }
}
