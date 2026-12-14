<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
use App\Helpers\DesktopApiException as Fault;
use App\Helpers\DesktopToken;
use App\Helpers\ServerEnroll;
use App\Helpers\ZeroTierApi;

/**
 * XT组网助手 Linux 版（无桌面服务器）一键登记：
 * 网络详情生成一次性命令 → 服务器上装 ZeroTier、加入网络、装 xtmesh → xtmesh enroll 回填节点地址，
 * 这里在控制器上授权并命名，再以生成命令的人的账号发一个桌面令牌给这台服务器（不用在服务器上输密码）。
 * 之后选出口、分流方式都在网站上设。
 */
class MeshEnrollService {
    private $db;
    private $apiFactory;
    private static $ensured = false;

    public function __construct($db, $apiFactory = null) {
        $this->db = $db;
        $this->apiFactory = $apiFactory;
    }

    public function ensure() {
        if (self::$ensured) { return; }
        try {
            $this->db->fetchOne('SELECT id FROM mesh_enroll_tokens LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            $this->db->execute(file_get_contents(DB_DIR . '/migrations/20261025_mesh_linux.sql'));
        }
        self::$ensured = true;
    }

    private function api(array $network) {
        if ($this->apiFactory) { return ($this->apiFactory)($network); }
        if ((empty($network['api_url']) || empty($network['api_key'])) && !empty($network['server_id'])) {
            $server = $this->db->fetchOne('SELECT ip, port, api_token FROM servers WHERE id = ?', [(int) $network['server_id']]);
            if ($server) {
                $network['api_url'] = 'http://' . $server['ip'] . ':' . $server['port'];
                $network['api_key'] = $server['api_token'];
            }
        }
        if (empty($network['api_url']) || empty($network['api_key'])) {
            throw new Fault('NO_CONTROLLER', '这个网络没有可用的控制器', 409);
        }
        return new ZeroTierApi($network['api_url'], $network['api_key']);
    }

    /** 生成一次性命令（2 小时内有效）。名称留空自动编号「Linux 服务器N」。 */
    public function create(array $network, $name, $createdBy) {
        $this->ensure();
        $name = mb_substr(trim((string) $name), 0, 80);
        if ($name === '') {
            $used = $this->db->fetchOne('SELECT COUNT(*) AS c FROM mesh_enroll_tokens WHERE network_id = ? AND used_at IS NOT NULL', [(int) $network['id']]);
            $name = 'Linux 服务器' . ((int) ($used['c'] ?? 0) + 1);
        }
        if ((int) $createdBy <= 0) { throw new Fault('FORBIDDEN', '请先登录', 403); }
        $k = bin2hex(random_bytes(24));
        $this->db->execute('INSERT INTO mesh_enroll_tokens (token_hash, network_id, name, expires_at, created_by) VALUES (?, ?, ?, DATE_ADD(NOW(), INTERVAL 2 HOUR), ?)',
            [ServerEnroll::hashToken($k), (int) $network['id'], $name, (int) $createdBy]);
        return [
            'id' => (int) $this->db->lastInsertId(),
            'name' => $name,
            'command' => 'curl -fsSL "' . ServerEnroll::panelBase() . '/install-xtmesh.sh?k=' . $k . '" | sudo bash',
        ];
    }

    /** 安装脚本用：凭密钥取到要加入的网络和名称（未用、未过期）。 */
    public function token($k) {
        $this->ensure();
        $k = trim((string) $k);
        if (!preg_match('/^[a-f0-9]{48}$/D', $k)) { return null; }
        $t = $this->db->fetchOne('SELECT t.*, n.network_id AS zt_network FROM mesh_enroll_tokens t JOIN networks n ON n.id = t.network_id
            WHERE t.token_hash = ? AND t.expires_at > NOW() AND t.used_at IS NULL', [ServerEnroll::hashToken($k)]);
        return $t ?: null;
    }

    /** 网络详情弹窗轮询：pending 等执行 / done 已登记 / expired。 */
    public function status($id, $networkDbId) {
        $this->ensure();
        $t = $this->db->fetchOne('SELECT used_at, node_id, (expires_at < NOW()) AS expired FROM mesh_enroll_tokens WHERE id = ? AND network_id = ?', [(int) $id, (int) $networkDbId]);
        if (!$t) { throw new Fault('NOT_FOUND', '命令不存在', 409); }
        if ($t['used_at']) { return ['status' => 'done', 'node_id' => $t['node_id']]; }
        return ['status' => !empty($t['expired']) ? 'expired' : 'pending'];
    }

    /**
     * xtmesh enroll 回填：授权并命名节点，发桌面令牌。返回 token、name、network_id。
     */
    public function enroll($k, $nodeId, $hostname) {
        $t = $this->token($k);
        if (!$t) { throw new Fault('INVALID_KEY', '命令无效、已使用或已过期，请回网站重新生成', 403); }
        $nodeId = strtolower(trim((string) $nodeId));
        if (!preg_match('/^[a-f0-9]{10}$/D', $nodeId)) { throw new Fault('INVALID_INPUT', '本机 ZeroTier 地址不正确', 400); }
        $network = $this->db->fetchOne('SELECT * FROM networks WHERE id = ?', [(int) $t['network_id']]);
        if (!$network) { throw new Fault('NOT_FOUND', '网络已不存在', 409); }
        $isController = ZeroTierApi::isControllerNode($nodeId, $network['network_id']);
        // 控制器也可以运行组网助手，但它可能承载其他账号的网络，只允许平台管理员登记。
        // 登记只借用已有成员身份，不能按普通新设备重命名、重授权或清掉租期。
        if ($isController) {
            $creator = $this->db->fetchOne('SELECT role FROM users WHERE id = ?', [(int) $t['created_by']]);
            if (($creator['role'] ?? '') !== 'admin') {
                throw new Fault('FORBIDDEN', '控制器本机使用组网助手需要平台管理员生成安装命令', 403);
            }
        }

        // 先占用密钥，防止同一条命令被并发用两次
        if (!$this->db->execute('UPDATE mesh_enroll_tokens SET used_at = NOW(), node_id = ? WHERE id = ? AND used_at IS NULL', [$nodeId, (int) $t['id']])) {
            throw new Fault('INVALID_KEY', '命令已被使用，请回网站重新生成', 403);
        }
        $name = $t['name'];
        try {
            $api = $this->api($network);
            if ($isController) {
                $member = $api->getMemberFresh($network['network_id'], $nodeId);
                if (empty($member['authorized'])) {
                    throw new Fault('INVALID_INPUT', '控制器本机尚未在此网络授权，请先检查已有成员状态', 409);
                }
            } else {
                $api->authorizeMember($network['network_id'], $nodeId, true);
                $api->setMemberName($network['network_id'], $nodeId, $name);
            }
        } catch (\Throwable $e) {
            // 控制器没连上：放回密钥，修好后同一条命令还能再用
            $this->db->execute('UPDATE mesh_enroll_tokens SET used_at = NULL, node_id = NULL WHERE id = ?', [(int) $t['id']]);
            throw $e instanceof Fault ? $e : new Fault('CONTROLLER', '控制器暂时连不上，请稍后重新执行命令：' . $e->getMessage(), 503);
        }
        if (!$isController && $this->db->fetchOne('SELECT id FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $nodeId])) {
            $this->db->execute('UPDATE network_members SET member_name = ?, authorization_status = 1, authorized_at = NOW(), expiry_at = NULL, updated_at = NOW() WHERE network_id = ? AND member_id = ?',
                [$name, $network['network_id'], $nodeId]);
        } elseif (!$isController) {
            $this->db->execute('INSERT INTO network_members (network_id, member_id, member_name, authorized_at, authorization_status, created_at, updated_at) VALUES (?, ?, ?, NOW(), 1, NOW(), NOW())',
                [$network['network_id'], $nodeId, $name]);
        }
        $device = $name . ($hostname !== '' ? '（' . mb_substr((string) $hostname, 0, 40) . '）' : '');
        $token = DesktopToken::issue($this->db, (int) $t['created_by'], $device, 'client');
        return ['token' => $token['plain'], 'name' => $name, 'network_id' => $network['network_id']];
    }

    /**
     * 安装脚本：识别 CPU → 没装 ZeroTier 就装 → 加入网络 → 下载 xtmesh 和分流内核（校验 sha256）
     * → systemd 服务 → xtmesh enroll 登记。
     */
    public function installScript($k, array $token) {
        $vars = 'ENROLL_KEY=' . ServerEnroll::bashQuote($k) . "\n"
            . 'PANEL_BASE=' . ServerEnroll::bashQuote(ServerEnroll::panelBase()) . "\n"
            . 'NETWORK_ID=' . ServerEnroll::bashQuote($token['zt_network']) . "\n"
            . 'DEVICE_NAME=' . ServerEnroll::bashQuote($token['name']) . "\n"
            . 'ZT_DOWNLOAD_BASE=' . ServerEnroll::bashQuote(ServerEnroll::ztDownloadBase($this->db)) . "\n";
        $main = <<<'BASH'
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) fail "暂不支持这种 CPU：$(uname -m)（支持 x86_64 和 ARM64）" ;;
esac
command -v systemctl >/dev/null 2>&1 || fail "需要 systemd"
command -v ip >/dev/null 2>&1 || fail "缺少 ip 命令（iproute2），请先安装"
command -v curl >/dev/null 2>&1 || fail "缺少 curl"
command -v sha256sum >/dev/null 2>&1 || fail "缺少 sha256sum"

systemctl enable --now zerotier-one >/dev/null 2>&1 || systemctl restart zerotier-one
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
zerotier-cli join "$NETWORK_ID" >/dev/null || fail "加入网络 $NETWORK_ID 失败"
log "ZeroTier 节点 $NODE，已加入网络 $NETWORK_ID"

TMP="$(mktemp -d /tmp/xtmesh-install.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
curl -fsSL --connect-timeout 10 --max-time 60 "$PANEL_BASE/downloads/xtmesh/SHA256SUMS" -o "$TMP/SHA256SUMS" || fail "下载文件清单失败"
fetch() { # 文件名
  curl -fsSL --connect-timeout 10 --max-time 600 "$PANEL_BASE/downloads/xtmesh/$1" -o "$TMP/$1" || fail "下载 $1 失败"
  (cd "$TMP" && grep " $1\$" SHA256SUMS | sha256sum -c --quiet -) || fail "$1 校验不对，已停止安装"
}
fetch "xtmesh-linux-$ARCH"
fetch "xtmesh-core-linux-$ARCH.gz"
for f in Country.mmdb geosite.dat; do fetch "$f"; done
for n in applications private icloud apple google proxy direct lancidr cncidr telegramcidr; do fetch "$n.txt"; done

systemctl stop xtmesh >/dev/null 2>&1 || true
install -m 755 "$TMP/xtmesh-linux-$ARCH" /usr/local/bin/xtmesh
mkdir -p /usr/local/lib/xtmesh/ruleset
gunzip -c "$TMP/xtmesh-core-linux-$ARCH.gz" > /usr/local/lib/xtmesh/xtmesh-core
chmod 755 /usr/local/lib/xtmesh/xtmesh-core
grep " xtmesh-core-linux-$ARCH.gz\$" "$TMP/SHA256SUMS" | awk '{printf "%s", $1}' > /usr/local/lib/xtmesh/core.sha256
install -m 644 "$TMP/Country.mmdb" "$TMP/geosite.dat" /usr/local/lib/xtmesh/
for n in applications private icloud apple google proxy direct lancidr cncidr telegramcidr; do install -m 644 "$TMP/$n.txt" /usr/local/lib/xtmesh/ruleset/; done
log "已安装 xtmesh $(/usr/local/bin/xtmesh version)"

[ -c /dev/net/tun ] || log "提示：本机没有 /dev/net/tun（多见于容器），只能用「全局」方式，不能用智能分流"

/usr/local/bin/xtmesh enroll "$ENROLL_KEY" || fail "登记失败"

cat > /etc/systemd/system/xtmesh.service <<'EOF'
[Unit]
Description=XT组网助手（按网站上的选择切换出口）
After=network-online.target zerotier-one.service
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/xtmesh daemon
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable --now xtmesh >/dev/null 2>&1 || fail "启动 xtmesh 服务失败"

log "完成：本机已登记为「$DEVICE_NAME」。回网站网络详情给它选出口和分流方式，约 30 秒生效。"
log "查看状态：xtmesh status　　查看日志：xtmesh log　　卸载：xtmesh uninstall"
BASH;
        return "#!/bin/bash\nset -eu\n\n" . $vars
            . "\nlog() { echo \"[xtmesh] \$*\"; }\nfail() { echo \"[xtmesh] 失败: \$*\" >&2; exit 1; }\n\n"
            . ServerEnroll::ztInstallSection() . "\n\n" . $main . "\n";
    }
}
