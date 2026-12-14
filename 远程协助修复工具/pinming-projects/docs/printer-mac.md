# XT远程打印 Mac 版（使用端）对接说明

给在 Mac 上开发 Mac 版的人看。目标：**Mac 电脑添加办公室 Windows 电脑共享出来的打印机，在任何软件里点打印就从办公室出纸。Mac 上不需要装这台打印机的驱动。**

## 1. 整体思路

Windows 使用端走「原样转发」：用本机同型号驱动生成打印机语言，共享端原样交给打印机。Mac 大多没有这台打印机的驱动，所以 Mac 版默认换一种做法：

| 模式 | Mac 要不要驱动 | 谁来生成打印机语言 | 能用的打印选项 | 什么时候用 |
|---|---|---|---|---|
| **PDF 模式（默认）** | **不要** | 办公室 Windows 电脑，用它已经装好的驱动 | 份数、单双面、纸张大小、纸盒、彩色 / 黑白、页码范围 | 绝大多数情况 |
| 原样模式（可选） | 要装厂商的 Mac 驱动 | Mac | 驱动里的全部选项（含装订、打孔等） | 必须用装订等高级功能时 |

为什么 PDF 模式能做到不要驱动：macOS 的打印系统内部本来就是 PDF，任何软件点打印，系统都能直接拿到一份 PDF。Mac 只要把这份 PDF 和打印选项发给办公室电脑，办公室电脑用自己的驱动去打即可。

Mac 当共享端（打印机接在 Mac 上给 Windows 用）暂不做。

## 2. 分工

| 部分 | 谁做 |
|---|---|
| Mac 版：搜索、添加打印机、后台转发服务、设置界面、安装包 | Mac 这边（Cursor） |
| Windows 共享端：新增「收 PDF 并用本机驱动打印」接口（第 3.3 节） | 网站 / Windows 这边（`pinming-projects` 仓库） |
| 网站下载中心加 Mac 安装包入口 | 网站这边 |

**接口约定以本文为准**，两边按本文并行开发。Windows 共享端加好之后，`/v1/info` 会返回 `"pdf": true`。

## 3. 通信协议

共享端默认端口 **9640**，普通 HTTP。只接受内网来源（回环、私有网段、100.64.0.0/10），ZeroTier 地址都在范围内。设了访问口令时，每个请求都要带请求头 `X-XTPrint-Key: <口令>`。

### 3.1 查共享端：`GET /v1/info`（已有）

```json
{
  "name": "OFFICE-PC",
  "version": "1.0.5",
  "needKey": false,
  "authorized": true,
  "pdf": true,
  "addrs": ["10.147.17.5", "192.168.1.20"],
  "printers": [
    {"name": "Canon iR-ADV C3520", "driver": "Canon Generic Plus UFR II",
     "port": "USB001", "status": "就绪", "online": true, "jobs": 0, "default": true}
  ]
}
```

- `pdf`：**新增字段**。为 `true` 才支持 PDF 模式；没有这个字段说明办公室电脑的 XT远程打印 版本太旧，Mac 界面提示「请把办公室电脑的 XT远程打印 升级到最新版」。
- `addrs`：共享端的地址，ZeroTier 在前、局域网在后。全部存下来，打印时按顺序试，上次成功的放最前。
- 口令不对时 `authorized=false`，`printers` 为空。

### 3.2 原样打印：`POST /v1/print`（已有，原样模式用）

```
POST /v1/print?printer=<共享端打印机名>&doc=<文档名>&from=<本机电脑名>
Content-Type: application/octet-stream

<请求体：打印机语言数据，整体 gzip 压缩>
```

### 3.3 PDF 打印：`POST /v1/print-pdf`（**新增**，PDF 模式用）

```
POST /v1/print-pdf?printer=<共享端打印机名>&doc=<文档名>&from=<本机电脑名>
        &copies=1&sides=one-sided&media=A4&source=auto&color=color&pages=
Content-Type: application/pdf

<请求体：PDF 文件，整体 gzip 压缩>
```

| 参数 | 取值 | 默认 |
|---|---|---|
| `copies` | 1～999 | 1 |
| `sides` | `one-sided` 单面 / `two-sided-long-edge` 双面长边翻 / `two-sided-short-edge` 双面短边翻 | 打印机默认 |
| `media` | `A4`、`A3`、`A5`、`B5`、`Letter`、`Legal` | 打印机默认 |
| `source` | `auto` 或共享端打印机的纸盒名（来自 3.4） | `auto` |
| `color` | `color` 彩色 / `monochrome` 黑白 | 打印机默认 |
| `pages` | 页码范围，如 `1-3,5`；空表示全部（Mac 一般已在本机处理好，可不传） | 全部 |

- 参数值用 CUPS / IPP 的标准写法，Mac 端从作业属性里直接取，不用翻译。
- 不认识的参数值共享端忽略并按打印机默认打印，不报错。
- 返回、状态码同 3.2；另外 415 表示「不是 PDF」。

### 3.4 打印机能力：`GET /v1/caps?printer=<名>`（**新增**，可选）

返回这台打印机在办公室驱动里支持的纸张、纸盒、双面、彩色，Mac 端用来生成打印对话框里的选项。没做这个接口之前，Mac 端用固定的常见选项即可。

```json
{"duplex": true, "color": true, "media": ["A4", "A3", "B5"], "sources": ["auto", "纸盒1", "纸盒2", "手送纸盘"]}
```

### 3.5 状态码

| HTTP 状态 | 含义 |
|---|---|
| 200 | 已交给打印机，返回 `{"ok":true,"job":12}` |
| 400 | 数据不完整或传输中断 |
| 401 | 访问口令不对 |
| 404 | 共享端没共享这台打印机，或打印机已被删除 |
| 413 | 解压后超过 4 GB |
| 415 | 不是 PDF（仅 `/v1/print-pdf`） |
| 502 | 共享端交给打印机失败 |

失败时都返回 `{"ok":false,"error":"中文原因"}`。

请求体都必须 gzip 压缩。共享端先完整收下并校验，再交给打印机；中途断开就整份丢弃，不会打出半份。

`GET /v1/driver` 返回的是 Windows 驱动，**Mac 不要调用**。

## 4. Mac 端结构

```
Word / 预览 / 网页 / CAD …
   │ 点打印（系统打印对话框：份数、双面、纸张、纸盒、彩色）
   ▼
macOS 打印系统（CUPS）
   │ 队列用我们自带的「XT远程打印 PDF」PPD：不转换，直接输出 PDF
   │ 打印机地址：socket://127.0.0.1:19640（CUPS 自带的 socket 后端）
   ▼
XT远程打印后台服务（LaunchDaemon，常驻，Go）
   │ ① 收下 PDF
   │ ② 问 CUPS 这份作业的选项（份数、双面、纸张…）和文档名
   │ ③ gzip 压缩，POST /v1/print-pdf
   ▼
办公室 Windows 共享端 → 用本机驱动打印
```

不写 CUPS 自定义后端（`/usr/libexec/cups/backend/`）：系统完整性保护（SIP）和 CUPS 沙盒都会限制它。用系统自带的 `socket://` 后端加本机常驻服务最省事，也和 Windows 版的结构一致。

### 4.1 自带的 PPD（PDF 模式的关键）

做一个 PPD 文件随安装包装到 `/Library/Printers/XTRemotePrint/XT-PDF.ppd`，要点：

```
*cupsFilter2: "application/vnd.cups-pdf application/pdf 0 -"
```

意思是：系统处理好的 PDF 不经过任何转换，原样交给后端。打印对话框里的选项在 PPD 里声明：

- `*Duplex`：None / DuplexNoTumble / DuplexTumble
- `*PageSize`：A4、A3、A5、B5、Letter、Legal（A4 为默认）
- `*InputSlot`：Auto 加若干纸盒（有 3.4 接口后，按办公室打印机的实际纸盒为每台打印机生成一份 PPD）
- `*ColorModel`：彩色 / 黑白
- `*cupsManualCopies: False`、`*ColorDevice: True`

页码范围、多页合一张、方向这些，macOS 在生成 PDF 时已经处理好，不需要再传。

**份数**：要确认 macOS 有没有已经把多份展开在 PDF 里。如果已展开，就传 `copies=1`，避免打出双倍。这一点要在 Mac 上实测。

### 4.2 取作业选项

后台服务每收到一次连接，向本机 CUPS（`http://localhost:631`，IPP 协议）查这台打印机正在处理的作业，取下面这些属性，对应到 3.3 的参数：

| IPP 作业属性 | 参数 |
|---|---|
| `job-name` | `doc` |
| `copies` | `copies` |
| `sides` | `sides` |
| `media` / `PageSize` | `media` |
| `media-source` / `InputSlot` | `source` |
| `print-color-mode` / `ColorModel` | `color` |

Go 里可以直接发 IPP 请求（`Get-Jobs` 再 `Get-Job-Attributes`），也可以调用 `lpstat -o` 加 `lpoptions`，选好写的即可。取不到就不传，共享端按打印机默认打。

### 4.3 添加打印机

1. 用户点「搜索」，调用 `Scan(9640, 口令, 手动填的IP)`，列出共享端和打印机。
2. 共享端 `pdf` 不是 `true` 时，提示升级办公室电脑的 XT远程打印。
3. 用户选打印机，填「本机显示的名字」（默认用共享端的打印机名）。
4. `FreeLocalPort()` 分配本机端口（19640～19899），写进设置文件的 `remotes`（新增字段 `"mode": "pdf"`）。后台服务 2 秒内开始监听。
5. 执行：

```sh
lpadmin -p "XT_Canon_iR_ADV_C3520" \
        -D "Canon iR-ADV C3520（办公室）" \
        -L "XT远程打印 · OFFICE-PC" \
        -v socket://127.0.0.1:19640 \
        -P "/Library/Printers/XTRemotePrint/XT-PDF.ppd" \
        -o printer-is-shared=false \
        -o printer-error-policy=retry-job \
        -E
```

- `-p` 队列名只能用字母、数字、下划线；中文名放在 `-D`。
- `printer-error-policy=retry-job`：办公室电脑连不上时，作业留在 Mac 队列里自动重试，不会把打印机停掉。
- 删除：`lpadmin -x <队列名>`，同时从设置文件删掉这条。只删 Mac 本机的，不影响办公室电脑。

**原样模式**（高级选项，界面上放在「使用本机驱动（可选）」里）：`-P` 换成 `-m <lpinfo -m 里选的厂商驱动>`，`mode` 记为 `raw`，后台服务改走 `/v1/print`，不需要取作业选项。

### 4.4 Go 代码复用

仓库 `pinming-projects` 的 `internal/rprint` 不绑 Windows，已验证 `GOOS=darwin GOARCH=arm64 go build ./internal/rprint/` 能编译。

| 直接用 | 作用 |
|---|---|
| `Scan`（discover.go）、`FetchInfo`（host.go） | 搜共享端、查打印机 |
| `Forwarder`（forward.go） | 监听本机端口、多地址切换、gzip 上传（PDF 模式要加：取作业选项、改走 `/v1/print-pdf`） |
| `Runtime`（runtime.go） | 按设置文件启停转发器 |
| `Config` / `Remote` / `FreeLocalPort`（config.go） | 设置文件（`Remote` 加 `Mode` 字段，空值按 `raw`，兼容 Windows） |
| `JobLog`（spool.go） | 打印记录 |

| Mac 新写，放在 `_darwin.go` 里 | |
|---|---|
| `spool_darwin.go` | 实现 `Spooler`；`spool_other.go` 的构建标签改成 `!windows && !darwin` |
| `DataDir()` | Mac 用 `/Library/Application Support/XTRemotePrint`，拆成 `datadir_windows.go` / `datadir_darwin.go` |
| 添加 / 删除打印机 | 调用 `lpadmin` |
| 取作业选项 | 见 4.2 |
| `cmd/printd-mac` | 入口：后台服务加设置界面 |

**不要改动 Windows 专用文件**（`*_windows.go`、`cmd/printd`、`cmd/printd7`），`forward.go`、`config.go` 这类共用文件的改动要保持 Windows 行为不变，并跑 `go test ./internal/rprint/`。

### 4.5 后台服务与设置界面

- LaunchDaemon：`/Library/LaunchDaemons/com.xt.remoteprint.plist`，`RunAtLoad` + `KeepAlive`，以 root 运行。
- 设置文件 `/Library/Application Support/XTRemotePrint/config.json`，格式和 Windows 一样。设置界面通过后台服务的本机接口去改设置和执行 `lpadmin`，界面本身不需要 root。
- `from` 参数用 `scutil --get ComputerName`。
- 设置界面二选一：SwiftUI 原生 App（体验最好），或本机网页（和 Win7 版一样，可参考 `cmd/printd7/web/index.html`，全部 Go 写最省事）。
- 界面功能对齐 Windows 版：ZeroTier 状态（没装就引导去官网下 Mac 版）、搜索与添加、已添加的打印机（在线 / 延迟、打印测试页、删除）、打印记录、检查更新。

## 5. 打包与发布

- arm64 和 amd64 各编一份，`lipo -create` 合成通用二进制。
- `.pkg`（`pkgbuild` + `productbuild`），装程序、PPD、LaunchDaemon，安装后 `launchctl bootstrap system ...`。
- **签名和公证**：没有 Apple 开发者账号（每年 99 美元）签名并公证，用户双击会被 Gatekeeper 拦住，要到「系统设置 → 隐私与安全性」放行。正式发给客户建议签名公证。
- 卸载脚本：`launchctl bootout`、`lpadmin -x` 删掉所有 XT 打印机、删除程序目录和 PPD。
- 文件名：`XT远程打印-Mac-1.0.0.pkg`，测试版 `测试版-XT远程打印-Mac-CS1.0.0.pkg`，传到网站 `downloads/` 后网站加下载入口。
- 自动更新放第二期：网站接口会加 `printerMac` 项，第一期只做「检查更新 → 打开下载页」。

## 6. 开发顺序

1. Mac：装好自带 PPD，`lpadmin` 加一台指向 `socket://127.0.0.1:19640` 的打印机，用 `nc -l 19640 > out.pdf` 收一份，确认收到的是完整 PDF，并确认份数是否已展开（4.1）。
2. Mac：用 IPP 或 `lpstat` 取到这份作业的份数、双面、纸张、纸盒、彩色。
3. Windows 共享端完成 `/v1/print-pdf` 后，用 `gzip -c out.pdf | curl -H "Content-Type: application/pdf" --data-binary @- "http://<办公室ZeroTier IP>:9640/v1/print-pdf?printer=<名>&sides=two-sided-long-edge"` 验证出纸。
4. 写后台服务和设置界面，打包。

## 7. 验收清单

- [ ] Mac 上**没有装任何打印机驱动**，也能添加并正常打印
- [ ] 能搜到共享端；搜不到时手动填 IP 能加上
- [ ] 共享端设了口令：不填看不到打印机，填对了能添加
- [ ] 办公室电脑版本太旧（没有 `pdf`）时，提示升级
- [ ] Word、预览（PDF）、Safari 网页、WPS 各打印一份，内容和排版正确
- [ ] 份数、单双面、A4 / A3、纸盒、黑白在纸上生效；打 2 份不会变成 4 份
- [ ] 页码范围、每张纸打多页生效
- [ ] 办公室电脑关机时打印：作业留在 Mac 队列，开机后自动打出
- [ ] 同一路由器下走局域网地址（共享端打印记录里看来源 IP）
- [ ] 共享端打印记录显示「来自 Mac 电脑名」和文档名
- [ ] Apple 芯片和 Intel 的 Mac 都能装、都能打
- [ ] 删除远程打印机后 Mac 列表里也没有了，办公室电脑不受影响
- [ ] 卸载干净
- [ ] （可选）装了厂商 Mac 驱动时，原样模式能用装订等高级选项
