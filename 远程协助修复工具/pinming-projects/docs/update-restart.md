# 绿色版更新后自动重启

## 现象

两端点「立即更新」后，新包已经换上，但窗口不再出现。储存端服务通常还在；用户端则整个程序没了。同目录可能留下 `*.exe.old`。

## 根因

1. 立刻拉起或只 ping 2 秒会撞上 Wails 单实例锁（用户端 `XT-PinmingProjects-Client`，储存端界面 `XT-PinmingProjects-StorageUI`）。退出阶段互斥体和消息窗口还在，第二实例 `SendMessage` 后 `os.Exit(0)`。
2. 托盘消息循环没绑 OS 线程：`GetMessage` 换线程后收不到 `WM_DESTROY`，`stop()` 永远阻塞 → `shutdown` 不返回 → 窗口已关、进程仍活，单实例锁一直占着。关闭选「缩到托盘」后正好会踩到。
3. 监视脚本（cmd / PowerShell）若仍在 WebView2 作业里，旧窗口退出时子进程会被一起带走；中文路径 UTF-8/GBK 对不上会静默失败。
4. `.old` 只在启动删一次；僵尸旧进程的映像就是 `.exe.old`，删不掉。
5. 拉起新窗口的是**旧进程**里的 `RestartSelf`。升到带新逻辑的版本这一跳，仍跑旧代码。

## 修改（用户端 1.0.36 / 储存端 1.0.41）

1. 托盘 `loop` 绑 `LockOSThread`；`stop` 最多等 3 秒，不挡退出。
2. `RestartSelf` 直接 `CreateProcess` 新 exe，带 `--wait-pid <旧PID>`（尝试 `CREATE_BREAKAWAY_FROM_JOB`）。新进程在开窗口前等旧 PID 退出（≤60 秒），再等单实例互斥体消失（≤10 秒）。
3. `DoUpdate` 调 `Quit` 后 15 秒仍未退则 `os.Exit(0)`。
4. 储存端换包后写 `<exe>.reopen`。新服务启动若见到标记或 30 分钟内的 `.exe.old`，在当前用户会话 `CreateProcessAsUser` 开一次界面，然后删标记。
5. 启动后 2 / 6 / 15 / 40 秒重试删 `*.exe.old` 和 `.reopen`。
6. 上述步骤写入 `ui.log`（用户端 `%APPDATA%\PinmingProjects\ui.log`，储存端 `%LOCALAPPDATA%\PinmingProjects\ui.log`；服务走 `storaged.log`）。

安装版仍走 Inno `/NORESTART`，不会自动开界面。本机只发绿色版。

## 生效时点

- 现网 1.0.35 / 1.0.40 升到本版：拉起者仍是 1.0.35 的 cmd 脚本。储存端有服务兜底；用户端若窗口没回来，手开一次即可。
- 从 **1.0.36 / 1.0.41** 再往上升，走 `--wait-pid`，不再依赖脚本。

## 验证

- `go test ./internal/...`
- `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/client ./cmd/storaged`

Windows：手开到 1.0.35 / 1.0.40，再更新到 1.0.36 / 1.0.41。储存端界面应自动出现；用户端若没有，手开后看 `ui.log`。再更新一次，两端界面都应自动出现。
