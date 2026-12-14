# 储存端绿色版双击无界面

## 现象

Windows 11 下载并打开 `XT项目管理-储存端-1.0.0.exe`（绿色版）后，没有设置窗口，任务管理器里也没有进程。

## 根因

1. 储存端清单是 `highest available`。管理员账户双击先出 UAC，点「否」或关掉则进程不会出现。用户端已是 `as invoker`，两端不一致。
2. 绿色版用 `-H windowsgui`。`wails.Run` 或读引导配置失败时只 `fmt.Printf`，没有控制台也没有 MessageBox，看起来像没反应。
3. 安装版会检测并安装 WebView2，绿色版不带。缺运行时界面起不来，同样静默退出。
4. Win11 SmartScreen / 「来自网络」锁定拦在进程之前，exe 内部无法处理。

## 修复

- 储存端清单改为 `as invoker`，与用户端一致；装服务仍在界面里提示提权。
- 新增 `internal/winui`：启动前检测 WebView2，失败弹中文框并可打开微软下载页；引导配置 / 界面启动失败同样弹框。
- 启动日志：储存端 `%LOCALAPPDATA%\PinmingProjects\ui.log`，用户端 `%APPDATA%\PinmingProjects\ui.log`。
- 首页与 README 补充首次打开说明。版本升到 1.0.2。
- 1.0.1 未提权读不了已被收紧的 `C:\ProgramData\PinmingProjects\storaged.json`（UAC 下 Administrators 组不生效）。拒绝访问时 `runas` 提权重开，并把当前用户写入 ACL。
- 1.0.2 管理员仍 Access is denied：中文 Windows 上 `icacls` 授英文名 `Administrators` 失败，`/inheritance:r` 后目录只剩 SYSTEM。改为 SID（`*S-1-5-18` / `*S-1-5-32-544`），提权后自动 takeown 并重写 ACL。
- 1.0.3「修复后仍无法读取」：探测只在目录里新建 `.acl-ok`，已有 `storaged.json` 仍可能只有 SYSTEM 可读；`icacls` 带中文用户名和 `takeown /D Y` 在中文系统上会失败。1.0.4 改用 `SetNamedSecurityInfo` 按 SID 改目录和文件，读不到则改名为 `.broken` 并重建。

未签名 exe 仍可能被 SmartScreen 拦在启动前，需要用户点「仍要运行」或改用安装版。

## 验证

- `go test ./internal/...`（含 WebView2 版本判定与写日志）
- Linux 交叉编译储存端 / 用户端绿色版能通过
- 绿色版 1.0.4 已发布到面板 `downloads/`，`GET /api/projects/latest` 的 portable 通道应返回 1.0.4
- Windows 11 真机（待确认）：双击绿色版应直接出设置窗口，不再先 UAC；SmartScreen 放行后应有进程和窗口；缺 WebView2 时应出中文框并写 `ui.log`；已打开的 1.0.0 点「检查更新」应看到 1.0.1

## 预防

- 新的 Wails 绿色版启动失败必须弹框或写用户能找到的日志，禁止只打到虚空的 stdout。
- 储存端与用户端清单提权策略保持一致：界面 `as invoker`，需要管理员的操作在界面里说明。
- 发布前在 Win11 上走一遍：下载 → 解除锁定 → 双击 → 应出窗口或中文错误。
