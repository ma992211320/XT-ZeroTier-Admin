# XT 网络锁看板设计方案

日期：2026-11-07。状态：方案，未开工。本文不含密码、令牌、密钥。

## 目标

让用锁的人自己看到：这把锁现在谁在用、每个软件还剩几个授权、锁服务是否正常；锁服务停了或授权用满时通知管理员；有空位时提醒正在排队的人。现在这些信息只有技术支持在 XT远程修复助手的「远程读锁」里能看到。

## 现状

| 项 | 现在的情况 | 位置 |
|---|---|---|
| 锁主机 Agent | HTTP 7810，`/health`、`/status`、`/lockinfo`，无令牌，只允许本机和 ZeroTier 网段访问 | `pinming-remote/cmd/agent/main.go`、`access.go` |
| 授权数据 | `/lockinfo` 返回锁号、硬件号、每个软件的 `used/total/available/expire`、会话客户端（机器名、最后活动），以及 `liveOnline`（锁服务 TCP 连接的实时 IP 和机器名） | `pinming-remote/internal/model/model.go` |
| 服务状态 | `/status` 返回 PMNetService 状态、进程、7799/7800 监听、ZeroTier 状态 | `pinming-remote/internal/lockhost/status.go` |
| IP 对应到人 | `GET /api/networks/{nwid}/ip-names`，取绑定账号的用户名，否则成员备注名 | `app/modules/assist/services/MemberIpNameService.php` |
| 平台租用锁 | 示例网络 `1111111111000001`，锁主机 `192.168.54.41:7800`；租用就是给 ZeroTier 成员授权 | `app/modules/membership/services/LockLeaseService.php`、`cmd/lockhelper/api.go` |
| 通知 | 企业微信 webhook（`network_notifications`，只发管理员群）；站内通知 `notifications`；SMTP 邮件 | `app/common/services/NotificationService.php`、`CronRunner.php` |

示例部署中，网站服务器在同一个 ZeroTier 网段（192.168.54.12），`GET http://192.168.54.41:7810/health` 返回 200。第一期不改 Agent 就能由网站采集。

数据精度限制，界面必须写明：

- 每个软件的「已用」按会话模型算，有人关掉软件后最长约 30 分钟才减少；`liveOnline` 是实时连接，但不分软件。
- 授权总数和到期日来自最近一次 LockTool 读锁（`authTime`），没人重新读锁就不会更新。

另外发现：租用发放（`LockLeaseService::grant`）不检查锁的授权总数，可能卖出比授权数更多的使用权，人多时有人打不开软件。

## 方案

### 1. 采集（第一期：网站轮询）

- `CronRunner` 每分钟的 notify 循环里加 `lockboard`：对每台锁主机依次请求 `/health`（2 秒超时）、`/status`、`/lockinfo`。
- 状态判定：`ok`、`agent_unreachable`（Agent 连不上）、`service_down`（PMNetService 未运行或 7800 未监听）、`full`（某个软件 `available = 0`）。连续两次才算变化，避免抖动误报。
- 新表：

| 表 | 字段 |
|---|---|
| `lock_hosts` | id、network_id、name、zt_ip、agent_port、lock_port、owner_user_id、is_platform、created_at |
| `lock_host_snapshots` | lock_host_id（主键）、state、checked_at、softwares_json（只存软件级汇总）、live_count、detail_json（机器名和 IP，仅管理员可见）、error |
| `lock_host_events` | id、lock_host_id、from_state、to_state、created_at |
| `lock_waitlist` | id、lock_host_id、user_id、soft_id、created_at、notified_at、expires_at；唯一（lock_host_id、user_id、soft_id） |

- 用现有常量初始化平台租用锁这一行；`LockLeaseService`、`DesktopApiController` 改为从 `lock_hosts` 读，读不到时仍用原常量。

### 2. 展示

- **XT网络锁助手**：租用卡片下增加「当前占用 已用/总数（数据时间）」，按软件列出；用满时显示「有空位提醒我」；锁服务异常时顶部显示提示。
- **网站**：用户中心显示同样内容；后台锁主机页显示完整明细（机器名、IP → 姓名）和状态变化记录。
- **接口**：
  - `GET /api/desktop/lock/board`（桌面令牌）：只返回软件级数量、本机是否在线、排队位置，不返回别人的机器名和 IP。
  - `POST /api/desktop/lock/waitlist {soft_id, action}`：加入或退出排队。
- **隐私**：普通用户只看数量；机器名、IP、姓名只给锁主机所有者和平台管理员。

### 3. 告警与提醒

- 状态变化按 `notifyRouters` 的边沿触发写法：进入 `agent_unreachable`、`service_down` 时通知，恢复时再通知一次。
- 管理员：`network_notifications` 加 `notify_on_lock` 开关（`Schema::addColumnIfMissing`），后台通知页加勾选项；同时写站内通知。
- `full` 持续超过 15 分钟：通知管理员（租用锁意味着要加授权或暂停销售）。
- 空位提醒：某软件从满变为有空位，且排队表有人时，按排队先后通知第一位（站内通知 + XT网络锁助手轮询弹窗，可选邮件）；10 分钟内没用上再通知下一位。空位判断受 30 分钟会话窗口影响，`liveOnline` 连接数下降可作为提前提示，但不能据此保证有空位。

### 4. 租用座位上限（建议同期做）

- `grant()` 前比较「有效租用 + 会员设备数」与快照里的授权总数；用满时不再售出，界面提示排队，或按后台设置的超卖比例放行。
- 快照过期（超过 10 分钟）或采集失败时按后台设置处理：默认允许购买，但提示「当前占用未知」。

### 5. 客户自有锁主机（第二期）

- 客户办公室的锁主机在客户自己的网络里，网站服务器不一定在这个网络里，不能轮询。
- Agent 增加上报模式：管理员在网站绑定锁主机时签发每台主机的令牌，Agent 定时 `POST /api/lockhost/report` 上报 `/status` 和 `/lockinfo` 的汇总；网站按第一期的同一套表存储和告警。
- 看板按网络成员身份限定范围：该网络的成员看自己网络的锁。
- Agent 需要升级（当前 2.2.1），经现有协助端更新通道下发。

## 分期与工作量

| 阶段 | 内容 | 工作量 |
|---|---|---|
| 一期 | 平台租用锁：轮询、快照、XT网络锁助手和网站展示、管理员告警、排队提醒 | 约 5～7 人日 |
| 一期附加 | 租用座位上限 | 约 1～2 人日 |
| 二期 | 客户自有锁主机：Agent 上报、绑定和令牌、按网络限定看板 | 约 1.5～2 周 |

## 风险与待确认

- 轮询依赖网站服务器在锁主机所在网络里；网站服务器换网段或退出该网络时采集会中断，状态要显示为「采集失败」，不能显示为锁主机故障。
- 如果锁主机将来通过「整网接入」访问，远程用户的连接会经路由器做源地址转换，`liveOnline` 里看到的是路由器的 IP，按 IP 对应到人会失效。
- 租用超卖策略（不允许、允许一定比例）需要确定。
- 第二期给客户员工看的看板，机器名和姓名是否对同网络成员公开，需要客户管理员选择。
