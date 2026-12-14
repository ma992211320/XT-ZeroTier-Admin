# XT Windows 应用出口保护第一版

状态：开发候选，未发布，Windows 实机验收未完成。

## 已实现

- 基于现有 ZeroTier + mihomo，不替换隧道协议。仅支持 Windows 10/11 x64。
- Claude / Claude Code、Codex / OpenAI 两个应用模板，使用已选择的单一出口。
- 按用户填写的实际 exe 完整路径分流；保存时检查文件并规范化符号链接路径。
- 本地应用策略优先于服务端普通分流模式。出口不可达、未选出口、退出登录或内核退出时，持久化 WFP 过滤器继续阻断所选程序的外部连接。
- WFP IPv4 只允许所选程序通过 XTMesh 虚拟网卡连接；虚拟网卡尚未就绪时阻断。IPv6 外连在第一版中对所选程序阻断，不修改系统 IPv6 开关。
- 应用模式开启 TUN strict-route 和 TCP/UDP DNS 接管，DNS 使用绑定出口的数字地址 DoH。
- 系统共享外部明文 DNS（目的端口 53）由 WFP 阻断；这一限制作用于全系统。XT 自身控制服务通过固定数字地址 DoH 解析本站域名，以便在内核离线时恢复出口。此控制服务引导解析是明确的例外。
- mihomo 原生 info 日志提供连接规则命中信息，界面显示最近 100 条连接及出口网关上下文；日志跨重启保留，每份不超过 8 MiB，最多保留当前和上一份。
- 保存配置与保护实际安装分别显示。旧配置的已安装状态不能冒充新配置生效；后台状态超过 90 秒未更新时显示无法确认。
- 配置损坏或已启用保护的配置文件缺失时，保留旧过滤器并报告错误。过滤器更换使用事务，失败回滚。
- 只有明确取消应用保护并保存，或执行卸载清理 `XTMeshHelper.exe --clear`，才解除本产品过滤器。关闭窗口不会解除。

## 使用边界

这是“指定 exe 路径”的保护，不是自动的完整进程树保护。通过 node.exe 启动的 CLI 需要填写实际 node.exe 路径；该路径运行的其他应用也会受影响。额外派生的可联网子进程需另外填写。

浏览器登录需要将实际浏览器 exe 加入策略；加入后该浏览器全部连接都走出口。只添加域名、未添加程序路径的浏览器流量，没有内核退出后的进程阻断保证。

本地回环连接保留，以支持 DNS 和 OAuth 回调。本地代理、其他 VPN 或转发程序可以代替应用建立外部连接，所以测试时必须关闭受保护应用已有的本地代理设置。这一版没有实现代理进程关联追踪。

系统 DNS 共享，因此采用全系统的外部明文 DNS 阻断。出口掉线时，普通软件也可能无法解析新域名；不应描述为对其他软件完全无影响。

本版不支持跨用户会话同时配置不同策略，不提供多出口同时分流、自动备用出口、自动识别全部子进程或双栈出口。不要在生产多用户主机上验收。

## 已完成的验证

- Go 回归：meshrule、meshagent、meshguard、meshaudit、meshroute、unlock。
- 新增用例：应用规则优先级、出口 DNS 绑定、TCP/UDP DNS 接管、无出口/出口连续失败、出口恢复、非法路径、双栈过滤计划、禁用计划、日志保留和轮转。
- 前端交互测试：加载和保存路径、等待后台安装、不同策略的旧状态不能表示生效、状态过期、日志按纯文本展示。
- Windows x64 主程序和 Windows 测试程序交叉编译。
- 使用随包的真实 XTMeshCore.exe 在隔离 Wine 环境执行 `-t`，生成配置被成功接受。这只验证配置语法。

新增 Windows 原生测试已编译，但未执行成功：当前 Wine 环境缺少 Go 1.27 运行时需要的 bcryptprimitives.dll。它不能替代 Windows 实机测试；没有声称 WFP 实际阻断或防泄漏已经通过。

## Windows 实机验收（隔离虚拟机）

1. 准备 Windows 10/11 x64、WebView2、已授权的 ZeroTier 网络和可上网的出口。保留虚拟机控制台或快照恢复能力。
2. 先运行普通 Windows 测试：`XTMeshGuard-Windows-tests.exe -test.run TestWindowsSDKLayouts -test.v`，以及 `XTMeshHelper-Windows-tests.exe -test.run "TestCorruptPolicy|TestMissingEnabledPolicy" -test.v`。
3. 在管理员 PowerShell 设置 `$env:XT_WFP_ISOLATED_VM_TEST='1'`，运行 `XTMeshGuard-Windows-tests.exe -test.run TestNativeWFPPersistentBlockingAndRollback -test.v`。此测试会替换 XT 自己的过滤规则，只能在隔离虚拟机运行，结束后取消该环境变量。
4. 运行候选助手；便携包不创建后台计划任务，需要另开管理员窗口运行 `XTMeshHelper.exe --watch`。不要与已安装版本的后台同时运行。
5. 登录、选择出口、填写 Claude/Codex 的真实 exe 路径并保存。确认系统阻断已经安装后，重新启动应用。
6. 分别执行 Claude/Codex API 请求、登录、附件访问、持续连接和 UDP 请求。检查进程路径、规则命中记录及实际出口公网 IP。不能仅用普通浏览器 IP 检测网页代替。
7. 断开出口，确认受保护程序的新连接及既有连接均不能从本机外网续传。结束 XTMeshCore.exe、结束后台、重启电脑、重置网卡、切换 Wi-Fi 后分别重复。
8. 使用实际连接测试 DNS UDP/53、TCP/53、应用自带 DoH、IPv6 字面地址和 AAAA 结果。对物理网卡抓包验证；排除 ZeroTier 自身隧道流量及 XT 的控制服务引导解析。
9. 恢复出口，确认应用恢复连接且出口 IP 一致。记录未配置子进程和本地代理的边界行为。
10. 取消勾选并保存，确认后台解除保护；再验证卸载清理不留下阻断。异常时先结束本候选后台，再以管理员运行 `XTMeshHelper.exe --clear`。

以上 4—10 项尚待 Windows 实机执行。未完成前不要发布为已验证的防泄漏正式版本。
