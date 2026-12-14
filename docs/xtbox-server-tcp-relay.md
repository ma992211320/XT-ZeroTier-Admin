# XT 盒子服务器 TCP 中转部署示例

A 上的应用继续使用 B 的原地址和业务端口。原路径的 TCP 连接尝试超时重传后，盒子可通过 TLS 连接站点的 443 端口，独立 Go 网关再通过服务器的 ZeroTier 网卡连接 B 上允许的 TCP 端口。B 可以只运行原有服务，其连接日志会显示服务器的 ZeroTier 地址。每个目标按源设备所属的网络、目标 IPv4 地址和 TCP 端口精确配置。已建立的连接如果中断，应用通过下一次 TCP 连接使用备用路径。


## Go 网关

构建入口为 `cmd/xtbox-tcp-gateway`。将以下 JSON 放在站点文档根目录以外。示例网络 ID 和网卡名是占位值，部署时填入服务器已加入的 ZeroTier 网络 ID 及其 Linux 网卡名。source_prefix 填网关网卡自身的 IPv4 地址和掩码。示例中的网关地址是 192.168.54.12。

```json
{
  "listen": "127.0.0.1:18943",
  "auth_url": "http://127.0.0.1:8816/api/box/relay/stream-authorize",
  "networks": {
    "abcdef0123456789": {
      "interface": "zt-example",
      "source_prefix": "192.168.54.12/24",
      "targets": ["192.168.54.41:7800"]
    }
  }
}
```

示例启动命令为 `/usr/local/bin/xtbox-tcp-gateway -config /etc/xtbox/tcp-gateway.json`。用独立服务账户运行。Linux 需允许进程以 SO_BINDTODEVICE 绑定配置的 ZeroTier 网卡，systemd 可只授予 CAP_NET_RAW。长连接和 TCP 负载由该进程处理。PHP 处理短期设备授权查询。权限和目标准入分别由 PHP 的设备租约及 Go 的逐网络白名单决定。默认最多 64 条并发连接，同一节点最多 4 条，双向业务数据合计限速 1 MiB/s。可通过 `bytes_per_second` 调整总带宽。

## Nginx

以下三个精确路径放入该站点的 `server` 块。示例匹配现有 PHP 8.2 FPM socket 和 `0.websocket.conf` 定义的 `$connection_upgrade` 映射。前两个入口只接受 HTTPS，授权入口供同机 Go 进程经 8816 调用。WebSocket 的 `Upgrade` 和 `Connection` 需显式转发。[Nginx 官方文档](https://nginx.org/en/docs/http/websocket.html)

```nginx
location = /api/box/relay/stream {
    if ($https != on) { return 404; }
    proxy_pass http://127.0.0.1:18943;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $connection_upgrade;
    proxy_set_header Authorization $http_authorization;
    proxy_buffering off;
    proxy_read_timeout 120s;
    proxy_send_timeout 120s;
    access_log off;
}

location = /api/box/relay/stream/targets {
    if ($https != on) { return 404; }
    proxy_pass http://127.0.0.1:18943;
    proxy_http_version 1.1;
    proxy_set_header Authorization $http_authorization;
    access_log off;
}

location = /api/box/relay/stream-authorize {
    if ($server_port != 8816) { return 404; }
    allow 127.0.0.1;
    allow ::1;
    deny all;
    client_max_body_size 1k;
    include fastcgi_params;
    fastcgi_param SCRIPT_FILENAME $document_root/index.php;
    fastcgi_param HTTP_AUTHORIZATION $http_authorization;
    fastcgi_pass unix:/tmp/php-cgi-82.sock;
    access_log off;
}
```

站点的 `fastcgi_params` 将 `REMOTE_ADDR` 设为实际 TCP 对端 `$remote_addr`。同机网关以 POST、空请求体和 `Authorization: Bearer …` 查询。成功响应仅含 `network_id`、`node_id` 和整数 `expires_at`（Unix 秒）。无效令牌返回 401，超过每分钟 600 次的内部查询预算返回 429，部署开关关闭返回 503。客户端用设备授权头访问 `GET /api/box/relay/stream/targets` 取得自己网络允许的目标。

## 开关与验收

1. 初始状态下保留 `config/box-server-relay.example.php`。实际配置文件 `config/box-server-relay.php` 缺失、返回 `false` 或格式无效时停止所有服务器中转授权。返回布尔值 `true` 时向所有符合原有网络与设备资格的客户端开放。
2. 在独立环境运行 `php tests/network/box_relay_directory_test.php` 和 `php tests/network/box_relay_stream_authorize_test.php`，并对拟用反代配置执行 `nginx -t`。Go 网关的回归位于 internal/boxrelaystream，覆盖双向 TCP、关闭写入端及未授权端口拒绝。
3. 单机试点时先准备网关、反代和目标白名单。实际开关文件可写成 `<?php return ['network_id' => 'abcdef0123456789', 'node_id' => '0123456789'];`，将两个示例值分别替换为 A 已获授权的 ZeroTier 网络 ID（16 位小写十六进制）与节点 ID（10 位小写十六进制）。仅这一对身份的下一次换证得到 `data.server_relay: true`；其他设备的合法租约访问流鉴权也会收到 403。在启用 Windows 防火墙的 A 上运行具备该功能的盒子候选版本，验证直连正常、直连失败时同一个应用仍收到 B 的预期响应，以及取消目标或关闭中转后的行为。其他网络目标、其他端口和已过期租约应被拒绝。
4. 回退时关闭实际开关以停止新授权。需要立即切断现有流时停止独立 Go 服务。这个过程不需要修改用户的 ZeroTier 虚拟 IP。

## 多网络自动选择

每个符合条件的 ZeroTier 网络可独立提供备用路径。客户端从正在连接的应用读取目标 IP 与 TCP 端口。正常连接优先沿用 ZeroTier 原路径。同网成员已经有可用的单跳路径时，可使用该路径。服务器只有加入同一网络、能够用对应 ZeroTier 网卡连接目标，才有资格作为最后一条路径。整段路径使用应用原来的目标地址和端口，服务器代拨时，B 会看到服务器的 ZeroTier 地址。

网关每个网络可设置 `member_targets: true`，替代单目标试点中的 `targets`。这时客户端取得的是本网络候选网段，网段本身只用于观察实际连接。每次代拨由回环鉴权接口核查发起端、目的成员和准确的 TCP 地址端口；续租再次核查同一个目的节点。未发现实际连接时不扫描成员或端口。网关必须绑定该网络的 ZeroTier 网卡，规则不允许的成员、跨网络目标、地址冲突以及服务器自身地址均须拒绝。服务器未加入的网络可继续使用该网络自己的成员候选。

正式放开前需在原生 Windows 上比较健康流量的直连结果，覆盖服务关闭和重启、原路径与备用同时恢复、同网多端口、不同网络重叠 IP、目标授权撤销和高并发。验收要求健康连接持续传输，失败连接仅有一条已选路径，故障探测不会复制业务数据。已断开的 TCP 会话通过应用重连恢复，已有健康连接保留原路径。

## A 的 Windows 真机

在 A 上安装 ZeroTier 并确认它已经加入目标网络，再安装带 TCP 中转功能的盒子试点包。已安装 ZeroTier 的电脑可以直接安装试点包。B 保持原业务服务运行。试点包中的「网络管理」显示 A 的节点 ID、网络 ID 以及自动中转的认证结果。

如果旧版显示「本机 ZeroTier 身份校验未完成」，盒子已经拿到了网站的认证挑战，失败发生在 Windows 上读取身份或签名时。新版可区分身份目录打开失败、身份文件读取失败、身份目录或文件权限校验失败、身份格式或节点不匹配。反馈界面上的状态文字即可。无需读取或发送身份私钥及接口令牌。

如果显示权限校验失败，可在测试版 `cs-v2.2.14` 的「网络管理 → 自动中转」点「检查身份权限」，也可从 Windows 开始菜单打开「XT盒子 - ZeroTier 身份权限」。工具先读取权限元数据，区分 `ZeroTier`、`ZeroTier\One` 及身份文件。若某个目录其余权限符合已知规则，且唯一异常是该目录由当前管理员个人拥有，工具经确认只将该目录的所有者改为本机 Administrators 组，保留原授权条目并复查。检查通过后，还可单独处理 `identity.secret` 上 Everyone 或普通 Users 遗留的只读授权。遇到其他情况记录窗口上的目录和结果代码。工具处理完成后，在盒子内刷新身份认证状态。

可在 A 用 PowerShell 运行 `Test-NetConnection 192.168.54.41 -Port 7800` 测试 TCP 握手。应分别记录原路正常、原路断开且中转关闭、同一故障下中转开启三个结果。判断中转成功时还要核对网关确实接到该次连接，并用业务应用检查 B 的响应。测试期间保持 A 的 ZeroTier 网卡在线，否则盒子也无法识别原来的虚拟地址。
