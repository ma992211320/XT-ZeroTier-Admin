# XT Windows DNS 防泄漏候选 v2

本包未发布。适用于 Windows 10/11 x64 的应用出口保护模式；不修改 macOS 版本，不改变未启用应用保护时的旧分流逻辑。

## 本次修正

1. 应用保护启用时，将活动网卡的 IPv4 DNS 指向 `127.0.0.1:53`。这是 XT 明确监听的本地入口，不使用未经分配的 `198.18.0.2`。
2. 不再依赖 TUN 自动劫持局域网 DNS：Windows 发往路由器或硬编码外部 DNS 的 53 端口请求由持久过滤规则阻断；系统正常查询进入本地入口，再通过绑定出口的数字地址 DoH 解析。
3. 系统过滤补充 TCP/UDP 853 端口，覆盖常见 DoT/DoQ 绕行路径。IPv6 外部 DNS 同样阻断；没有关闭系统 IPv6。
4. Chrome、Edge 的机器策略 `DnsOverHttpsMode=off`，Firefox 的 `DNSOverHTTPS/Enabled=0`、`Locked=1`，让这些浏览器通过系统解析。原用户偏好文件不修改。请完全退出浏览器，包括后台进程，再重新打开，并在浏览器策略页核对。
5. 本机／当前用户已有冲突的组织策略时，明确报告错误，不覆盖。云端组织策略、扩展自带 DoH、其他浏览器或其他本地代理未包含在已验证支持范围内。
6. 不仅检查内核控制接口：必须通过本地 UDP 与 TCP 查询，获得 `.invalid` 测试域名预期的上游 NXDOMAIN 回复，才报告 DNS 就绪。探测域名排除 fake-IP，不能用 fake-IP 的本地生成结果冒充上游可用。
7. 若本地 53 端口已被其他服务占用，拒绝启动并报告原因。发现其他 VPN/TUN 时也拒绝应用保护内核启动。

## 原设置如何保留

恢复记录位于当前测试用户 `%APPDATA%\XTMeshHelper\dns-recovery.json`，在任何 DNS／浏览器策略修改之前原子保存并同步落盘。记录包括网卡 GUID、原静态 DNS 顺序或 DHCP 模式，以及原浏览器策略是否存在和原值。

停用应用保护或运行 `--clear` 时，先恢复 DNS 和浏览器策略，再移除系统过滤器。只恢复仍由 XT 管理的值；用户或管理员后来修改的值保留。恢复中断会保留进度并可重试。网卡已被移除时保留恢复记录并提示重新接入，不默默丢弃。

守护进程与恢复工具通过线程绑定的全局互斥锁串行修改，避免恢复工具清掉正在写入的记录。恢复文件仅允许操作固定的四项浏览器策略，不接受任意注册表路径。

断线、内核退出、守护进程重启不自动恢复国内 DNS。这与“保持阻断”一致；普通程序可能暂时无法解析，依赖内网 DNS 的私有域名也可能无法解析。

## 使用测试包

仅在隔离 Windows 测试机／虚拟机验证，先保存快照。需要 WebView2、已授权的 ZeroTier 网络和可用出口，不要与已安装的 XT 助手后台同时运行。

1. 解压到固定目录，右键以管理员身份运行 `Start-Test.cmd`。它启动本候选后台和界面，不创建计划任务。
2. 登录并选择出口，填写 Claude/Codex 实际 exe 路径；如果要保护浏览器全部连接，也填写浏览器 exe。保存应用保护。
3. 等待“DNS 已由出口接管”，完全退出并重启浏览器。浏览器可能暂时显示“由组织管理”，这是本候选写入 DNS 策略后的表现。
4. 点击“检查网卡与浏览器 DNS”，查看 IPv4、本机原 IPv6 DNS、机器策略与实时 UDP/TCP 探测。此检查不等于抓包验收。
5. 测试结束，取消勾选应用保护并保存。异常时，以管理员运行 `Stop-Recover.cmd`：它只结束本包目录中的候选进程，再调用本包 `--clear` 恢复设置。恢复失败会报错并保留恢复文件，切勿在恢复完成前删除目录或恢复记录。

## 验证结果

已通过：DNS 接管／恢复状态机、静态多 DNS 和 DHCP 恢复、原设置跨重启保留、新接口接入、用户后来修改的值保留、策略冲突、设置／恢复中断重试、缓存刷新失败重试、恢复文件写入失败、篡改策略路径拒绝、UDP/TCP DNS 响应探测、上游失败、UDP-only 服务拒绝、53 端口冲突、相关 Go 回归、前端交互、Windows x64 构建与静态检查。

随包真实 XTMeshCore.exe 已在隔离 Wine 环境接受新配置（`-t`）。这仅代表语法兼容。Windows 原生测试程序已编译；当前服务器没有可完成原生网卡／注册表操作及抓包的 Windows 环境，不能声称这些实机行为已验收。

## Windows 实机验收清单

- 在 Wi-Fi 上分别配置静态 `114.114.114.114` 和路由器 DHCP DNS，启用后用 `Get-DnsClientServerAddress` 确认 IPv4 指向 `127.0.0.1`。
- Chrome/Edge 预先开启自定义安全 DNS，Firefox 预先开启 DoH；启用并重启浏览器后在 `chrome://policy`、`edge://policy`、`about:policies` 检查实际生效，而不仅看注册表值。
- 运行 `& '.\XTMeshDNS-Windows-tests.exe' '-test.v=true'`，测试恢复状态机与 UDP/TCP 探测；这些测试不修改实际网卡或浏览器。
- 管理员 PowerShell 设置 `$env:XT_WFP_ISOLATED_VM_TEST='1'`，运行 `& '.\XTMeshGuard-Windows-tests.exe' '-test.v=true'`，检查原生 TCP/UDP 53、853 阻断与回滚。只能在隔离虚拟机执行，测试会替换 XT 的过滤器槽位。
- 对物理网卡抓包检查 UDP/TCP 53、853、IPv6，以及浏览器 DoH。应区分 ZeroTier 隧道和 XT 平台域名的显式加密引导解析例外。
- 测试 Wi-Fi／有线切换、插拔网卡、内核退出、后台退出、出口掉线及重启。恢复后验证出口 IP 和 DNS；停用后验证原静态列表／DHCP 及原浏览器策略恢复。

DNS 递归解析器的标注地区不一定等于出口国家；验收目标是实际路由符合策略，不能以隐藏“中国”字样代替验证。本候选严格保护模式统一经出口解析，不承诺允许国内 DNS 直连的其他模式也不显示中国解析器。

## 依据

- [mihomo TUN 文档：局域网 DNS 接管限制及 strict-route](https://wiki.metacubex.one/config/inbound/tun/)
- [Microsoft Edge DnsOverHttpsMode 策略](https://learn.microsoft.com/en-us/deployedge/microsoft-edge-policies/dnsoverhttpsmode)
- [Chrome DnsOverHttpsMode 策略](https://chromeenterprise.google/policies/#DnsOverHttpsMode)
- [Firefox DNSOverHTTPS 策略](https://mozilla.github.io/policy-templates/#dnsoverhttps)

## 2026-11-06 启动脚本修复

修复 PowerShell 对未加引号的点号参数 `-test.run` / `-test.v` 的解析问题。启动脚本现使用显式字符串参数数组，以 `-test.run=TestWindowsAdapterDiscovery`、`-test.v=true` 的形式传递。此次只修复启动器，主程序及测试程序二进制不变；之前报错发生在测试参数解析阶段，没有启动 DNS 接管。

## 2026-11-06 fix02：原生网卡读取

Windows 只读检查出现“读取 Windows 网卡 DNS 失败：exit status 1”后，原日志不足以确定具体的 PowerShell/CIM 失败点。fix02 将读取路径改为 Windows IP Helper 的 GetAdaptersAddresses API 和只读注册表查询，不再调用 Get-NetAdapter 或 Get-DnsClientServerAddress。隐藏／未连接且没有 IPv4 配置的伪网卡不会使整个检查失败；无法保存原状态的活动 IPv4 网卡仍然报错并停止。

新增静态 DNS 顺序、分隔符、双栈地址及去重测试。原生错误携带接口名、GUID、失败接口或设置校验详情；netsh 修改失败保留命令返回内容。主程序和 DNS 测试程序均已重编译，所以不能只替换启动脚本。

这次只读检查通过后才会启动候选后台，不会跳过检查继续改 DNS。日志会先显示 `adapter discovery backend: Windows IP Helper (fix02)`，可用来确认正在运行正确版本。自动测试、Windows 交叉编译与静态检查不代替用户电脑上的原生读取验收。

## 2026-11-06 国内直连域名改用国内加密解析（CS1.3.8 之后）

CS1.3.3～CS1.3.8 开启独立 DNS 防泄漏后，智能分流也把所有域名交给出口的 `1.1.1.1` / `8.8.8.8` 解析，但国内网站仍按规则直连。CDN 按出口所在地调度，直连拿到的是海外节点，网页明显变慢。服务器实测 12 个常见国内站点：经东京解析的地址从国内直连，TCP 建连中位数 211 ms；国内解析的地址只要 5 ms。

现在只在智能分流和指定网站这两种模式下调整：`geosite:cn` 内的域名经阿里 `https://223.5.5.5/dns-query`、腾讯 `https://1.12.12.12/dns-query` 直连 DoH 解析；用户强制走出口的域名排在前面，仍经出口解析；检测站随机子域名等境外、未识别域名的默认解析仍经出口。这也是最初方案表中“智能分流：国外隧道内 DoH，国内 DNS 直连”的行为，并且国内这一侧也加密。这两种模式下，名单内域名本来就从用户真实地址直连，国内解析器得不到连接之外的新信息。上文“统一经出口解析”的说法对这两种模式不再适用。

以下不变：全局模式，以及应用保护（含受保护浏览器），因为任何域名都可能经出口访问，所有解析仍经出口；53/853 阻断、浏览器策略、断线停内核保持阻断。

不用智能分流的 `direct` 规则集做 DNS 名单：内核解析器开始应答约 3 秒后规则集才加载完，这段时间的查询会缓存出口结果。geosite 在解析配置时同步加载，第一条查询就能正确分流。

使用国内域名的检测工具（如 nstool.netease.com）会显示阿里 / 腾讯解析器，这是预期行为。proxypurity、ipleak、browserleaks 等检测域名不在名单内，仍显示出口侧解析器。

验证：单元测试；与随包内核同一发布构建的 Linux 版 mihomo v1.19.32 实际启动，检查名单内/外、用户强制域名、检测站子域名分别落到哪一侧（`TestBundledCoreResolvesOnlyDomesticListsDomestically`，可用 `XT_POLICY_CORE_VALIDATOR` 指向内核运行）。现有 wine 环境下 Windows 内核读不到工作目录里的地理数据，UDP 也不可用，不能做这项检查。Windows 原生运行和用户电脑上的检测站复测仍需完成。
