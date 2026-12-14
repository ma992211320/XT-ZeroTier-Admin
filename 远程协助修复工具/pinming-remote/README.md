# 品茗远程协助诊断（Go 版）

## CS3.1.0 测试版：远程桌面协助

在左侧新增「远程协助」，双方安装同一测试版即可互相发起连接。本页与网络锁激活分开；
远程桌面不要求先完成 ZeroTier 加网或网络锁授权。正式版版本号和发布文件不变。

- 使用未修改的 **RustDesk 1.5.0 Windows x64**，在独立窗口显示远程桌面。
- 本机设备码从 RustDesk `--get-id` 读取，不能读取时提示打开原生窗口查看，不生成假设备码。
- 输入对方设备码，可选择「申请对方授权」或「使用密码连接」。实际认证由 RustDesk 处理：
  密码在原生连接窗口输入；现场人员在被控端连接管理窗口接受或拒绝。
  两个入口均进入组件的同一认证流程，不会覆盖被控端的安全策略。
- CS3.1.1 起使用本站自建 ID/中继服务器 `zero.kj1001.top`（rustdesk-server 1.1.16，
  systemd 服务 `rustdesk-hbbs` / `rustdesk-hbbr`，目录 `/opt/rustdesk-server`，`data/id_ed25519` 是私钥勿外传）。
  需放行 TCP 21115-21117、UDP 21116（本机 ufw 已放行，云安全组需同步放行）。
- 不改官方文件：启动时把校验过的组件复制成 `rustdesk-host=服务器,key=公钥,.exe`，
  RustDesk 按文件名使用该 ID 服务器和公钥，中继用同一主机。双方都要升级到 CS3.1.1 才能互相找到。
- 机主需在「设置 → 安全」允许密码或点击接受。无人值守要先自行设置固定密码，
  并在原生窗口中安装后台服务；电脑保持开机联网。不会自动启用无人值守或设置通用密码。
- 会话方向切换时先断开上一场。连接状态、传输方式及断开按钮在原生远程窗口。
  关闭诊断软件不会自动结束 RustDesk 会话或停止其后台服务。

首次点击「准备远程组件」才下载约 25 MB，先尝试本站镜像，未镜像时走官方 GitHub。
下载、离线导入和每次启动均校验下面的固定 SHA256，再确认是 Windows x64 PE 文件：

```
文件：rustdesk-1.5.0-x86_64.exe
SHA256：8555777215510d83d2d61c9dc984e4fcc838bd7e79f9d18a42585431f5e8bb47
发布：https://github.com/rustdesk/rustdesk/releases/tag/1.5.0
校验来源：https://github.com/rustdesk/rustdesk/releases/expanded_assets/1.5.0
源码与许可证：https://github.com/rustdesk/rustdesk/tree/1.5.0
```

下载中断或校验失败不会发布不完整文件；离线可在官方发布页下载指定 EXE 后点击
「导入官方组件」。测试包内不嵌入远程引擎。文件放在测试版配置目录下的
`remote-desktop/`，原生 RustDesk 的配置和服务仍由 RustDesk 管理。

远程模块的通用逻辑测试：`go test ./internal/remoteassist`。
界面交互检查：`node tools/remote-ui-check.cjs`（使用工作区已有的 jsdom）。
Windows 上仍须实际验证 A→B、B→A、密码连接、点击接受/拒绝、断开、UAC/锁屏、
直连及中继；Linux 交叉编译或界面 mock 均不能代替这些实测。

测试步骤见 [CS3.1.0 测试说明](docs/远程协助-CS3.1.0-测试说明.md)。

PowerShell 版工具的 Go 重写：协助端 GUI（Wails/WebView2）+ 锁主机只读 Agent，
JSON 协议与 PS Agent v1.4.11 完全兼容（新旧两端可互连），用 Inno Setup 打成单个安装包。

## 产物

| 文件 | 运行位置 | 权限 | 说明 |
| --- | --- | --- | --- |
| `PinmingRemoteAssist.exe` | 协助方电脑 | 普通用户 | 诊断界面：概览 + ZeroTier + 检测日志 + 授权明细 + 品茗已安装程序 |
| `PinmingLockAgent.exe` | 锁主机 | 管理员（清单强制） | 只读 HTTP 7810：`/health` `/lockinfo` `/status`，启动自检 + 自动放行防火墙 |
| `品茗远程协助诊断-Setup-*.exe` | — | — | 安装包：协助端默认 + Agent 可选组件 + WebView2 检测安装 |

## 构建

```powershell
# 依赖：Go 1.27+、go-winres、Inno Setup 6.5+
.\build.ps1
```

## 目录结构

```
cmd/assist/          Wails 协助端（frontend/dist 原生 HTML/CSS/JS，go:embed）
cmd/agent/           锁主机 Agent（net/http，无 CLR、无 urlacl 依赖）
internal/model/      与 PS 版逐字段一致的 JSON schema
internal/softmap/    内置 softid -> 中文名映射（exe 旁 softid-map.json 可覆盖；softid-map.local.json 只补未知 ID）
internal/gbk/        GBK 解码（品茗日志/ini/NetBIOS 均为 ANSI 中文）
internal/session/    会话在线模型（对拍 tools/test-onlinemodel.ps1 的 5 个场景）
internal/lockhost/   锁主机侧解析：error.log / log_*.log / netstat / NetBIOS UDP137
internal/probe/      协助端探测 + 诊断流水线（对应 Invoke-Diagnose）
internal/readlock/   本机 RockTool 读锁明文解析与合并
internal/monitor/    锁主机服务日志占用聚合（界面已移除，保留备用）
internal/winsys/     服务状态 / ZeroTier CLI / 网络类别等系统查询
internal/ztsetup/    ZeroTier 一键安装 / 加网 / 网卡类别改专用
internal/boxsetup/   品茗盒子一键下载安装（读锁工具的来源）
internal/pmnet/      本机 PmNet.exe / jencli.ini 检测与备份修复
internal/inidoc/     保留注释/顺序/编码的 INI 读写
internal/pmpath/     定位 RockTool 目录与卸载表里的品茗产品
internal/pminstall/  本机品茗已安装程序（盒子缓存 + 主 EXE 现场验证）
internal/prodlock/   各业务软件独立 jencli.ini 检测与备份修复（只改 LoadNetUrl/Online）
internal/elevate/    以管理员身份重跑自身执行短任务（结果经 JSON 文件回传）
internal/enroll/     把本机节点 + 使用人姓名登记到面板（不做授权）
build/               图标与 winres 资源脚本
installer/setup.iss  Inno Setup 脚本（含 WebView2 Evergreen 检测）
```

## Agent 命令行

```
PinmingLockAgent.exe [-installdir D:\品茗软件\品茗网络锁V2.2] [-port 7810]
                     [-window 30] [-allow 192.168.1.0/24,...|any]
                     [-autoupdate=true] [-apibase https://zero.kj1001.top]
                     [-install | -uninstall | -testlog | -checkupdate]
```

**自动更新（2.2.0）**：锁主机一般只装 Agent，没人点协助端的「立即更新」，所以服务自己升级。
服务启动后 10~40 分钟查第一次，之后每 24 小时一次，读 Inno 卸载项的 `DisplayVersion`
（即安装包版本）和面板 `/api/assist/latest` 的 setup 版本比，**只升不降，下载后强制校验 sha256**，
与协助端同一份清单、同一个安装包。有新版就在 `%ProgramData%\PinmingLockAgent\update\`
写一个脚本静默跑 Setup（沿用上次选的组件）：安装包停服务 → 覆盖 → `-install` 重新注册并启动，
脚本最后再 `sc start` 兜底，安装失败服务也不会一直停着；升级时旧服务的 `-port/-allow` 等参数沿用。
同机协助端开着时推迟 1 小时；同一版本失败 3 次不再重试。非安装包安装（手工拷 exe）不自动更新。
`-autoupdate=false` 关闭；`-checkupdate` 现场手动查一次、只打印不安装。

`-testlog`：只解析一次日志并打印 /lockinfo JSON，不启动 HTTP 服务（现场排查用）。

**后台服务（2.2.0）**：安装包勾选 Agent 组件会执行 `-install`，注册为
「品茗锁主机只读 Agent」服务（自动·延迟启动，崩溃 10s/30s/60s 自动重启），
锁主机重启、关窗口都不掉线。`-install` 时显式给的其他参数（如 `-port`、`-allow`）
一并写进服务启动命令；改参数就带新参数再 `-install` 一次。服务模式输出写到
`%ProgramData%\PinmingLockAgent\agent.log`（超过 2MB 轮转）。服务在跑时双击快捷方式
只显示运行状态。清单是 `as invoker`，只有 `-install/-uninstall` 需要管理员。

**访问控制（2.2.0）**：只放行本机回环和 ZeroTier 网卡所在网段（每 30 秒重新识别，
ZeroTier 晚起或换网能自动跟上），其他来源返回 403 并记一次日志；不再发 CORS 头。
防火墙规则「PinmingLockAgent 端口」的 remoteip 也只写这些网段，网段变化自动重建。
协助端必须和锁主机在同一个 ZeroTier 网（原本就是这样要求的），新旧协助端都不用改。
现场确需局域网直连时用 `-allow` 追加网段，`-allow any` 恢复旧版的全放行。

## ZeroTier 一键接入（2.3.0）

「ZeroTier」页把接入拆成五步显示：安装 → 服务 → 加入网络 → 管理员授权 → 网卡网络类别。

- **一键安装并加入网络**：从面板 `downloads/ZeroTierOne-x.y.z.msi` 下载（强制校验 sha256，不走
  国外源），然后**只弹一次 UAC**，在管理员子进程里 `msiexec /i ... /qn /norestart` →
  等 `ZeroTierOneService` 起来 → `zerotier-cli join <网络ID>`。已装未加网时只做 join。
- **一键改为专用**：网卡类别是「公用」时按钮才出现，提权执行
  `Get-NetConnectionProfile | Where InterfaceAlias -match ZeroTier | Set-NetConnectionProfile -NetworkCategory Private`。
  公用类别会让 Windows 防火墙拦入站，这是现场最常见的「ping 通但端口不通」。
- **登记使用人**：填姓名后调面板 `POST /api/networks/{nwid}/enroll`（带协助端令牌），
  面板只写成员备注名，**授权仍由管理员在面板点一下**。工具没有授权能力，令牌泄露也进不了内网。
  刚 join 完控制器有几秒看不到节点，工具会自动重试。

提权实现见 `internal/elevate`：父进程 `ShellExecute("runas")` 拉起
`自身 --elevated <任务> <结果文件> [参数...]`，子进程干完把 `{ok,message}` 写进结果文件，
父进程轮询取回（失败原因能带中文，比退出码好用）。主程序清单是 `as invoker`，
平时不以管理员运行。

## 部署配置

锁助手中的网络 ID 和锁主机是示例值，请在构建前与管理端的配置同步。Windows 组网控制服务默认解析面板域名。需要固定引导地址时，使用环境变量 `XT_CONTROL_BOOTSTRAP_IPS`，多个 IPv4 地址以半角逗号分隔。可选的 `XT_FAST_COM_TOKEN` 用于 Fast.com 测速接口，未配置时使用 Netflix 页面检测。

## 人员名称（IP → 谁的电脑）

协助端可从 ZeroTier 管理面板拉取「受管 IP → 成员名称」，把 `192.168.42.154(DEMO-PC-01)`
显示成 `192.168.42.154 示例成员甲电脑（DEMO-PC-01）`。只影响显示，不改 Agent 协议。
面板对已绑定本站账号的节点会优先返回账号姓名，未绑定仍用网络备注；接口路径和 JSON 字段不变，现有协助端不用改。

1. 面板地址默认使用公开服务域名。请向管理员领取令牌，并确认目标网络 ID 和锁主机地址。
2. 以下为示例。请使用实际参数，在 `%APPDATA%\PinmingRemoteAssist\config.json` 手填覆盖：

```json
{
  "apiBase": "https://panel.example.com",
  "hostIp": "192.168.42.41",
  "apiToken": "面板「协助端令牌」页发的令牌",
  "networkId": "1111111111000001"
}
```

3. 每次「开始检测」自动拉一次（3 秒超时），成功缓存到同目录 `ip-names.json`；
   拉不到用上次缓存，不阻断检测。改名后重新检测即生效。
4. 完全离线的现场可在 exe 同目录放 `ip-name-map.json`（`{"192.168.42.154":"示例成员甲电脑"}`），
   优先级最高。
5. 检测日志「远程读锁」区块会显示加载状态（如 `人员名称: 27 条，来自面板（更新于 08-28 13:50）`）。
6. 令牌在面板「协助端令牌」页（`/admin/assist-tokens`）发放/吊销，明文只显示一次；
   内置这枚泄露就吊销它、发新的，改 `defaults.go` 重新打包。

## 读锁明文查找顺序（授权总数/到期的来源）

品茗盒子装在哪个盘、哪层目录都能找到，不做全盘扫描，按代价从低到高：

1. **config.json 记住的路径**：`readLockPath` 字段（手动弹窗选择过一次就写入）。
2. **注册表**：卸载表里 DisplayName 含「品茗」的 `InstallLocation`，拼 `Tools\RockTool`。
3. **全盘符定点探测**：枚举所有本地盘，每盘只试几个已知相对路径
   （`X:\PinMing\PMSS\*\...`、`X:\Program Files\PinMing\PMSS\*\...`、`X:\品茗软件\...`），毫秒级。
4. 都找不到：点「授权明细」页的[运行读锁工具]会弹窗让你手动定位 `ReadLock.exe`，
   选一次永久记住。本机压根没装盒子时，见下节一键安装。

锁主机 Agent 同样按此顺序回退：`CommonDll\error.log` 没有授权明文时，自动扫锁主机
本机品茗盒子的 RockTool 明文并随 `/lockinfo` 下发——**锁主机上读过一次锁，所有协助端
就都能看到全量授权，不再要求每个协助端自己装品茗盒子**。Agent 的 `-installdir` 参数
不对时也会按 `PMNetService` 服务注册表自动定位安装目录。

## 品茗盒子一键安装（2.4.0）

新机器上没装品茗盒子时，`Tools\RockTool\ReadLock.exe` 不存在，协助端读不到授权
**总数与到期日**（锁主机服务日志里只有「谁在用」）。「授权明细」页因此多了一张卡片，
只在定位不到读锁工具时出现：

- **没装盒子** → 显示[一键安装品茗盒子]：从面板 `downloads/PinmingBox-x.y.z[.w].exe`
  下载（约 147 MB，强制校验 sha256，不依赖品茗官网地址——官网下载地址会变），
  然后弹一次 UAC，在管理员子进程里静默安装。安装包是 Inno Setup 打的，参数
  `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-`，安装目录用安装包默认值。
  装完轮询等 `ReadLock.exe` 出现（最多 90 秒），拿到后写进 `config.json` 的 `readLockPath`。
- **装了盒子但定位不到工具目录** → 不重复下 147 MB，直接引导点[运行读锁工具]手动定位一次。
  这两种情况靠注册表卸载表区分（`pmpath.InstalledBox()`，按 DisplayName 含「盒子」判定）。
- 概览页第四行始终显示本机盒子/读锁工具状态（已安装、尚未读过锁、需定位、未安装），不并入检测总评。
- 点[运行读锁工具]会提示真实锁主机地址（如 `192.168.42.41:7800`）。装了盒子但从未读过锁时，打开「授权明细」会提示先读一次。
- 概览页的检测日志同步区分「没装盒子」和「装了但找不到工具」；未装盒子时直接提示到「授权明细」页一键安装。

发布新盒子版本 = 把 `PinmingBox-<版本>.exe` 传进服务器 `downloads/`。文件名前缀必须避开
协助端自己的 `品茗远程协助诊断-`，否则会被当成协助端新版下发给所有客户端。

## 本机网络锁设置（2.5.0）

协助端电脑上品茗软件连的是哪台锁、是不是「网络锁（新）」，写在 **PmNet.exe 同目录** 的 `jencli.ini`，不是 LockTool/RockTool 里那份（那份 `TCPPORT=7900` 是另一套协议，不要改）。

定位不写死 C 盘：运行中的 `PmNet.exe` → 卸载表 `InstallLocation` → 各本地盘的 `PinMing\PMSS\*\PmNet.exe`（以及 Program Files / 品茗软件 同类路径）。不做全盘递归。找到多个时取修改时间最新且带同目录 `jencli.ini` 的一个。

检测项对照协助端当前锁主机（默认 `http://192.168.42.41:7800`）：

- `ComponentUrl.LoadNetUrl`
- `EncryptTypeSet.Online=1`（网络锁（新））
- `EncryptTypeSet.ZjLock=1`
- `OnlineParamSet.CheckNetLockWhenLocalLockEnabled=2`
- `OnlineParamSet.AutoSearch=0`

默认只检测。一键修复会先确认、再写成 `jencli.ini.yyyyMMdd_HHmmss.bak`，只改上述键，保留注释和未知字段。`PmNet.exe` 在跑则拒绝修复、不杀进程。配置对但 TCP 不通算警告，不算修复失败。日志在 `%APPDATA%\PinmingRemoteAssist\logs\PmNetRepair-*.log`，不写品茗安装目录、不记录整份 ini。

## LockTool 全量授权（2.6.0）

授权总数/到期的首选明文改为品茗盒子 `Tools\LockTool\error.log`（由用户手动启动的 `LockTool.exe` 写入）。`RockTool` 与 `CommonDll\error.log` 仍作兼容回退。路径继续按注册表卸载表 + 各盘 `PinMing/PMSS/*/Tools/...` 查找，不写死盘符。

- `/lockinfo` **加字段** `schemaVersion: 2`（`authSource` / `authTime` / `available` / `modules` / `unmatchedSessions`），不删 `lockNumber`、`softwares[].softId|used|total|expire|clients`。
- 会话主键不变：仍是现有 `softId|Hwid|Pss`。授权清单有、会话无则 `used=0`；会话里的软件 ID 不在授权 map 时单独标「未匹配」，不丢弃。
- `LockTool.exe` **只在用户点「重新读取网络锁」时启动**；Agent 与 30 秒自动检测只读日志（按文件 mtime）。启动前记下日志 size，回来只读新增；文件变短当轮转从 0 读。
- 不调用 `/api/token/testgetalllockinfo`，不复制品茗加解密。
- 未知软件名展示为「未知软件（ID xxx）」；`softid-map.local.json` 不覆盖表内已有名称（261=我材助手新版，961=钢筋）。
- 协助端 2.6 能读扩展字段，旧 Agent 没有新字段也能工作。锁主机若也装了盒子+LockTool，建议同步替换 `bin/PinmingLockAgent.exe` 才能在服务端读到 LockTool 明文。

## 品茗已安装程序（2.6.1）

协助端新增「品茗已安装程序」页，用来看本机实际装了哪些品茗业务软件、以及品茗盒子+工作台能不能识别到。

**判定：** `soft_dic.cache` 只能证明工作台曾经识别过，不能单独当作「当前已安装」。最终状态 = 盒子记录 + 主程序 EXE 现场验证。

| 状态 | 含义 |
| --- | --- |
| 已安装 `installed` | 盒子有记录，且主 EXE 存在 |
| 历史记录 `stale` | 盒子有记录，盘符在，但主 EXE 不存在 |
| 安装盘离线 `drive_offline` | 盒子有记录，对应盘符当前不存在 |
| 额外发现 `discovered` | 盒子没有记录，但注册表/进程/定点目录/手动选择找到主 EXE |
| 待确认 `unknown` | 找到疑似品茗程序，无法确认产品类型 |

其它约定：

- 候选记录要求 `IsMainVerSion=true` 且安装路径、EXE 名非空；**不用 `bSuccess` 判断安装**。
- 去重：产品按 `nSoftType + 规范化 EXE 路径`；实例按 EXE 路径。
- 品茗盒子+、PmNet 以及 Tools/cef/卸载器等只出现在「公共组件」或被排除，不计入业务实际安装。
- 只读缓存，不调用未公开刷新接口。页面提供「打开品茗盒子+」和「重新检测」。
- 缓存超过 24 小时提示可能过期，超过 7 天标为历史缓存；过期时不把 `hasUpdate=false` 显示成「已是最新版」。
- 本轮不把安装状态与网络锁授权 ID 直接比对（两套 ID 不保证一致），也不改 `softid-map.json`。
- 授权明细页的「盒子已安装」仍表示能找到 ReadLock/LockTool，与本页的 `PMBox.exe` 判定分开。
- 设置页的锁主机、锁端口、Agent 端口改为只读展示（出厂默认或 `%APPDATA%\PinmingRemoteAssist\config.json`），界面不能改。

验证：`go test ./internal/...`（缓存解析与状态机可在 Linux 跑）。目录扫描、注册表、进程、快捷方式、Wails 构建需在 Windows 上再用 `.\build.ps1` 打一次。当前电脑手验预期：盒子与 PmNet 在公共组件已安装，业务实际安装 0，工作台 4 条 F 盘历史为 `stale`。

风险：定点目录扫描有 12 秒超时和取消；不要改 `boxsetup.Installed` 或 `softid-map.json` 的现有结构。

## 业务软件独立网络锁（2.6.2）

有的业务软件（如我材助手）不读盒子旁那份 `jencli.ini`，而是读**主程序同目录**的独立配置。2.6.1 的「网络锁设置」只修 `PmNet.exe` 同目录，救不了这类学习版。

「品茗已安装程序」每条增加锁配置 / 锁状态：

| 主程序同目录 | 模式 | 本页一键修复 |
| --- | --- | --- |
| 有 `jencli.ini` | 独立 | 备份后只改 `LoadNetUrl`、`Online=1` |
| 无 ini、有「新加密锁客户端配置程序.exe」 | 独立缺 ini | 不凭空新建，打开官方配置程序 |
| 两者都无 | 共用盒子 | 去「网络锁设置」修 PmNet |

其它约定：

- 路径复用已安装程序定位，不写死 `F:\WOCAI` / `C:\PinMing\PMSS`。
- 我材与默认独立 profile **不改** `CheckNetLockWhenLocalLockEnabled`（我材现场是 `1`，不能套盒子的 `2`）。
- 不改 `Tools\PmConfig.ini`（其中 `LoadNetUrl=http://bimapi.pinming.cn:8001` 是 BIM/云，不是锁）。
- 不覆盖盒子整份 `jencli.ini`，不改 LockTool/RockTool。
- 授权对照用 `rockeyInfo.ini` 的 SoftId（我材 261），**不用** `nSoftType == 锁软件ID`。未读过锁时不说成「没买授权」。
- 「学习版」只认**本次由本工具启动之后**的 `error.log`，禁止扫历史日志误报。
- 主程序在跑则拒绝写 ini，不杀进程。
- 官方配置程序文件名必须仍是 `新加密锁客户端配置程序.exe`。该第三方配置工具按需从面板 `downloads/` 下载，**原名复制**到该软件目录再启动（该程序按自身所在目录写 ini）。

清单新增 `lockConfigTool`，匹配 `downloads/新加密锁客户端配置程序.exe`（不改名）。没放这个文件时，「配置程序」按钮会提示联系管理员。

验证：`go test ./internal/prodlock/ ./internal/update/`。Windows 手验我材：修 `jencli.ini` 后启动，本次日志不再出现学习版。

## 已安装程序布局与配置程序下发（2.6.3）

打开「品茗已安装程序」时摘要改为一行标签，公共组件收成横条，剩余高度给业务表。表只留名称、版本、路径、状态、盒子可见、锁配置、锁状态、操作；路径单行省略。

`downloads/新加密锁客户端配置程序.exe` 已原名发布，清单键 `lockConfigTool`。修锁失败或缺少独立 ini 时，从面板下载并**原名复制到该软件目录**再打开设置，不从协助端或缓存目录启动。共用盒子仍去「网络锁设置」，不往业务目录新建 ini。

## 版本发布与自动更新

协助端内置自动更新：启动 3 秒后向面板 `GET /api/assist/latest` 静默查询，
发现新版在状态栏上方弹横幅，点「立即更新」自动下载、sha256 校验、替换并重启。
只接受比当前更高的版本（防降级），校验不过直接丢弃。

- 版本号唯一来源：`cmd/assist/version.go` 的 `AppVersion`，须与 `installer/setup.iss`
  的 `MyAppVersion` 一致（`build.ps1` 会校验并拒绝打包）。
- 正式版与测试版均只发行安装包，文件名必须带版本号：
  `XT远程修复助手-Setup-x.y.z.exe`，测试版为 `测试版-XT远程修复助手-Setup-CSx.y.z.exe`。
- `build.ps1`、`publish-stable.sh`、`publish-beta.sh` 仅生成独立安装候选；
  Agent 和桌面程序仍编译在内部 bin 中供安装器打包，不作为绿色版导出。
- Windows 实机验证通过并获得发布授权后，才将对应安装包放入服务器 `downloads/`；
  首页下载区和 `/api/assist/latest` 清单会按文件名识别更新。
- 安装版下载新 Setup 静默升级（`/SILENT /NORESTART`，快捷方式与卸载项保留）。
  已有绿色版请下载安装版迁移，更新接口不再提供 portable 形态。
- 接口与下载走 `https://zero.kj1001.top`（`defaults.go` 出厂默认，`config.json`
  的 `apiBase` 可覆盖）；清单接口公开、按 IP 限流，sha256 服务端旁路缓存。
- 清单里还有两项第三方安装包，供「一键安装」下载，换版本都只需传新文件名进 `downloads/`：
  `zerotier`（`ZeroTierOne-x.y.z.msi`）、`box`（`PinmingBox-x.y.z[.w].exe`）、
  `lockConfigTool`（`新加密锁客户端配置程序.exe`，不改名）。

## 兼容性说明

- `/lockinfo` 旧字段与 PS Agent v1.4.11 逐字段一致：`_pmagent / generatedAt / source /
  lockNumber / company / hardwareId / note / error / liveOnline / softwares[]`；
  2.6.0 起追加 `schemaVersion=2` 及展示字段，旧协助端忽略即可
- Agent 版本号仍报 2.x（协助端要求 >= 1.4.0，旧 PS 协助端同样接受）
- 配置仍存 `%APPDATA%\PinmingRemoteAssist\config.json`，与 PS 版互通
