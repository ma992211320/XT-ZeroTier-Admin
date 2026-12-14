# USB 锁远程 CS0.2.7

根据用户提供的两端事件时间线修复。第一次挂载服务端已进入 Attached 并持续收到心跳，客户端十次设备探测均正常退出但未确认虚拟锁，进入 Recovery 后停止心跳，服务端随后回收。后续一次防火墙 / 共享准备耗时约 20.6 秒，刚进入 Attaching 即回收；另有旧导出忙碌现象。两台电脑时钟有约两秒差异，不能仅按绝对时间判断网络先后。

## 改动

- 原虚拟控制器识别条件把硬件 ID 当作实例 ID；改查父节点的 usbip2_ude 驱动服务或准确硬件 ID，保留 Configuration Manager 父节点回退。
- 将租约 Created / Heartbeat 重置到访问限制和共享验证完成后。20 秒真实心跳超时回收策略保持有效。
- 挂载前、卸载前后及恢复期间调用固定 USB/IP 0.9.8.1 支持的 attach --stop，限定已保存的服务端 / BusId，不使用 stop-all。--once 只保证初始失败不重试，不能替代旧重连请求清理。
- 记录具体命令操作、设备检测结果及服务端回收原因，不记录 USB 数据或密码。

## 验证与交付

设备检测、客户端恢复、核心状态机和防火墙回归全部通过。新增慢准备、真实形式实例 ID、指定端点重连取消、完整连接断开测试。两端 Windows x64 自带运行时安装包构建后校验结构与依赖哈希。真实 Windows 原生 API、实体 CA 锁和网页登录 / 签章需现场验证，不宣称硬件兼容验收完成。

完整源代码在 _dev/usbbridge-CS0.2.7/，验证日志在 verification/，源码 ZIP、补丁和安装包在 downloads/。不要将用户上传的配置和诊断复制到公开下载目录。两端均须关闭业务软件后覆盖升级，保留配置 / 旧会话记录，待清理完成后再连接。

官方参考：
- https://github.com/vadimgrn/usbip-win2/blob/v.0.9.8.1/drivers/ude/usbip2_ude.inf
- https://github.com/vadimgrn/usbip-win2/blob/v.0.9.8.1/userspace/usbip/usbip.cpp
- https://github.com/vadimgrn/usbip-win2/blob/v.0.9.8.1/userspace/usbip/attach.cpp
