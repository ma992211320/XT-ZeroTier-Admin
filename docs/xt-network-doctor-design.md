# XT 网络体检设计方案

日期：2026-11-07。状态：方案，未开工。本文不含密码、令牌、密钥。

## 目标

成员电脑在 XT盒子里点一次「网络体检」，就能知道到锁主机、储存端、打印主机、出口这些关键设备是直连还是经中继、延迟和丢包多少、业务端口通不通，并给出能看懂的处理建议；结果可一键发给技术支持，网站上能看到每个成员的连接质量。

## 现状

| 项 | 现在的情况 | 位置 |
|---|---|---|
| 调用 ZeroTier | 只用 `zerotier-cli`（隐藏窗口、8 秒超时，令牌缺失时用缓存令牌重试）；Windows 上不用本地 9993 接口 | `pinming-remote/internal/winsys/winsys.go` |
| 读取的字段 | `info`（节点、版本、在线）、`listnetworks`（状态、IP）、`-j peers` 只取公网地址做出口绕行 | `internal/ztsetup`、`internal/meshroute`、`cmd/xtbox/network_windows.go` |
| 没读的字段 | `paths[].active/preferred`、`latency`、`role`、`tunneled`、`tcpFallbackActive`、`surfaceAddresses`、`listmoons` | — |
| XT盒子诊断 | 「诊断修复」页只有四项：已安装、服务运行、节点在线、已授权有 IP | `cmd/xtbox/frontend/dist/network-ui.js` |
| 网站数据 | 控制器 `/peer` 给出每个成员到控制器的延迟和首选路径，显示为「首选地址 + 毫秒」；只反映成员到控制器，不反映成员之间 | `app/common/helpers/ZeroTierApi.php`、`UserController.php` |
| Moon | 网站生成并签名 Moon，只下发给路由器；电脑不加入 Moon | `ServerMetrics.php`、`RouterService::moonFiles` |
| 丢包与历史 | 没有丢包统计；出口延迟只缓存 90 秒；`network_status` 表未使用 | `MeshLatencyService.php` |

## 检查项（第一期）

| 检查 | 数据来源 | 判定 | 建议示例 |
|---|---|---|---|
| ZeroTier 服务 | `-j info` | 服务未运行、离线、`tcpFallbackActive=true` | TCP 回退说明 UDP 被拦，路由器或防火墙放行 UDP 9993 |
| 网络状态 | `-j listnetworks` | `ACCESS_DENIED`、`NOT_FOUND`、无 IP | 未授权时提示联系管理员或在网站授权 |
| 网段冲突 | 已分配地址、受管路由 vs 本机网卡网段 | 重叠 | 现网用 192.168.42.0/24、192.168.43.0/24，家用路由器常见同段，提示改家里路由器网段或换网络网段 |
| 到关键设备的路径 | `-j peers` 按节点 ID 查 | 有 active 直连路径为「直连」；只有经根服务器或 Moon 的路径为「中继」；无路径为「不可达」 | 中继且延迟高：开 UPnP、放行 UDP 9993，或加入 Moon |
| 连通质量 | 对关键设备 ZeroTier IP 连续 ping 20 次（间隔 200 毫秒） | 丢包率、平均延迟、P95 | ping 不通但 TCP 通：判为对方禁 ping，不算离线 |
| 业务端口 | TCP 连接 | 锁服务 7800、锁 Agent 7810、储存端 7820、远程打印 9640（收费版 9650） | 端口不通但设备在线：对方服务未运行或防火墙拦截 |
| Moon | `listmoons` vs 网络的 Moon（`nwid` 前 10 位） | 未加入 | 第一期只提示；第三期一键加入 |
| 本机环境 | 网卡网络类别、其他 VPN/TUN、系统代理 | ZeroTier 网卡为「公用」、检测到 Clash 等 TUN | 改为「专用」；关闭其他虚拟网卡模式 |
| NAT 提示 | `-j info` 的 `surfaceAddresses`、`portMappingEnabled` | 多个不同的外部端口，可能是对称型 NAT | 直连困难，建议 UPnP 或依赖 Moon |

评级不只看路径：中继但延迟和丢包都低，判为「可用」；直连但丢包高，同样要提示。

## 关键设备从哪来

新增 `GET /api/desktop/doctor/targets?nwid=`（桌面令牌，调用者须是该网络成员或所有者），返回这个网络里的关键设备：

| 角色 | 来源 |
|---|---|
| 锁主机 | `lock_hosts`（见锁看板方案）或 `assist_access_settings` |
| 储存端 | `storaged_licenses` 绑定的节点 |
| 打印主机 | `print_printers` 所在节点 |
| 出口 | `network_exits` |
| 路由器 | `router_devices` 和 `router_network_access` |

每项返回名称、角色、节点 ID、ZeroTier IP、要测的端口。取不到时只做本机检查。

## 报告与网站展示

- `POST /api/desktop/doctor/report`，存入新表 `network_doctor_reports`（id、user_id、node_id、network_id、app_version、summary_json、findings_json、created_at），每个节点保留最近 20 份。
- 网站网络详情页增加「连接质量」：每个成员最近一次体检的直连或中继、丢包、延迟，并列出控制器 `/peer` 的延迟；管理员看全部成员，普通成员只看自己。
- 「发给技术支持」：生成一个报告编号，技术支持在后台按编号查看。
- 隐私：报告里的公网 IP、外部地址只对平台管理员显示；本机局域网信息只保留网段，不保留主机名。

## 一键修复

复用 XT盒子现有的提权任务（`cmd/xtbox/sys_windows.go`）：

- 把 ZeroTier 网卡改为「专用网络」。
- 重启 ZeroTier 服务、重新加入网络。
- 第三期：网站按网络下发控制器的 Moon（`servers.moon_world` 已有），XT盒子写入 `moons.d` 后重启服务，或执行 `zerotier-cli orbit`。

所有修复先说明会做什么，用户确认后再执行，结果写回报告。

## 放在哪里

放在 XT盒子：它是 Wails 应用，已有「诊断修复」页、提权任务和缓存的 ZeroTier 令牌，并且已用桌面令牌登录。采集逻辑写成共享包 `internal/ztdoctor`，以后 XT远程修复助手和组网助手可以复用。

## 分期与工作量

| 阶段 | 内容 | 工作量 |
|---|---|---|
| 一期 | `internal/ztdoctor` 采集与评级、XT盒子界面、本机建议（不上传） | 约 1 周 |
| 二期 | 关键设备接口、报告上传、网站连接质量、技术支持编号 | 约 1 周 |
| 三期 | 电脑加入 Moon、一键修复；可选：电脑测试中继服务器并补充 `relay_reports` | 约 1 周 |

## 风险与待确认

- 不同 ZeroTier 版本 `-j peers` 字段有差异，缺字段时要降级判定，不能误报。
- 关键设备可能禁 ping，必须结合 TCP 端口结果判断在线。
- 体检会产生少量流量和几十秒等待，界面要显示进度，可中途取消。
- 网站「连接质量」是否对网络内普通成员展示其他成员的数据，需要确定。
