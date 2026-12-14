# 用户端拖入上传 / 拖出下载

## 背景

用户端 1.0.28 起界面已有拖入上传、拖出下载，但 Windows 上从资源管理器拖进文件区无反应，从列表拖到桌面也不下载。点「上传 / 下载」按钮正常。储存端协议无需改动。

## 现象

- 从资源管理器拖文件或文件夹到右侧列表：出现系统「+」复制光标，没有「松开后上传到当前文件夹」提示，松手后无 toast、无队列任务。
- 从文件行 / 分类页签 / 左侧项目拖到桌面或文件夹：能拖一下，松手无下载、无明确报错。
- 微信 / QQ 直接拖附件：即使接通拖入，也没有本机路径。

## 根因

### 拖入

Wails v2.15.0 在 Windows 上要两段配合：

1. 前端调用 `window.runtime.OnFileDrop()`，才会给 `window` 挂上 `dragover/dragleave/drop`，再通过 `postMessageWithAdditionalObjects('file:drop:…')` 把本机路径送给 Go。
2. Go 监听事件 `wails:file-drop`。

旧代码只在 Go `startup` 里调了 `runtime.OnFileDrop`，前端从未注册 JS 监听。Go 在听一个永远不会发出的事件。WebView2 仍显示系统复制光标，所以看起来「能放下」。

`body { --wails-drop-target: none }`、`.list { --wails-drop-target: drop }` 只控制高亮。若只在 Go 侧处理、忽略坐标，拖到侧栏 / 顶栏也会上传。

不要在 2.15.0 上同时开 `DisableWebViewDrop`：该版本会调用 `AllowExternalDrag(false)`，与 `EnableFileDrop` 同开时 Windows 拖入会彻底失效（Wails issue #3563 / PR #4743，修复未进 2.15.0）。

### 拖出

旧逻辑在 HTML5 `dragstart` 里 `preventDefault` 后异步调 Go `DoDragDrop`。OLE 要求左键仍按住。到达 Go 时鼠标状态已被 WebView 吃掉，`QueryContinueDrag` 见左键抬起就返回 `DRAGDROP_S_DROP`，本窗口不是接收方，`effect=0` 被当成「用户取消」返回 `nil`，界面无提示。

## 修改（用户端 1.0.30）

- 前端启动时调用 `runtime.OnFileDrop(cb, true)`，只有松在文件区才回调，再调 Go `DropUpload`。
- 删掉 Go 侧 `wruntime.OnFileDrop`，避免与 JS 各处理一次、以及拖到侧栏也上传。
- `DropUpload` 过滤空路径；未打开可上传文件夹、微信/QQ 无本机路径时返回明确错误。
- `enableDragOut` 改为 `pointerdown` + 约 6px 阈值后启动 OLE；复选框 / 按钮不启动。
- `DoDragDrop` 前检查左键仍按住；`DRAGDROP_S_DROP` 且 `effect=0` 且耗时 < 200ms 时返回错误，不再当取消。Esc / `DRAGDROP_S_CANCEL` 仍静默。

## 验证

- `node --check cmd/client/frontend/dist/app.js`
- `go vet ./cmd/client/... ./internal/windrag/...`
- `GOOS=windows go build ./cmd/client`
- `go test ./internal/windrag ./internal/pmclient ./internal/store ./internal/srv`

打包安装后在 Windows 上：

1. 打开有上传权限的分类，从资源管理器拖文件和文件夹到右侧列表，出现蓝框提示，松手后底部队列出现任务，子文件夹结构保留。
2. 拖到顶栏 / 侧栏不上传、无报错；回收站或无上传权限时 toast 提示。
3. 微信直接拖附件：toast「未识别到本机文件」。
4. 按住文件行拖到桌面 /「下载」文件夹：开始下载；未按住或立刻落空：明确失败提示。
5. 复选框、单击选中、右键菜单不受影响。

## 风险与预防

- 拖入依赖 WebView2 ≥ 1.0.1774.30（`postMessageWithAdditionalObjects`）。启动已检查 WebView2。
- 拖出仍在 Go 工作线程跑 `DoDragDrop`，与 WebView2 抢鼠标捕获不能保证 100% 消除。若仍不稳，下一步把 `DoDragDrop` 派发到主窗口 UI 线程。
- 微信 / QQ 虚拟附件只做提示，不实现窗口级 `IDropTarget`。
- 升级 Wails 时复核 `DisableWebViewDrop` / `AllowExternalDrag` 行为，不要在未验证前同时打开。
- 绿色版已发布：`downloads/XT项目管理-用户端-1.0.30.exe`（2026-09-09）。安装版需在 Windows 上打 Setup，本机未发。
- 未发布的 1.0.29 回收站批量删除随 1.0.30 一并带上。
