# USB 锁远程 CS0.2.9

修复服务端在 0.2.8 中保留控制连接时，将不存在的 UsbBridgeHost-Control-Gate 加入 ActiveStore 验证名单导致 ObjectNotFound 和“共享未就绪”的问题。验证名单现在依据 preserve 仅包含当前必需规则，明确使用 ErrorAction Stop，真实必需规则缺失仍失败。

回归模拟改为逐项处理 Name，缺少名称时写入 ObjectNotFound 错误，遵守 PowerShell ErrorAction，覆盖缺少 Gate 的保留更新、缺少必需规则、初次创建、失败保护、重试和独立设备规则。原模拟对缺少名称静默返回，未覆盖此次实际 Windows 行为。

全部核心、恢复、跨账号 SQL、多锁/回环网络、设备探测和防火墙回归通过；两端 Windows x64 构建后检查结构、脚本和依赖哈希。Windows NetSecurity 实机仍需现场验证。

服务端需升级至 0.2.9；用户端 0.2.8 可继续使用。配置、设备名称及逐锁授权保持同格式。部署不涉及网站服务逻辑变更。源码位于 _dev/usbbridge-CS0.2.9，安装包和源码 ZIP 在 downloads。
