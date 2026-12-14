# XT 远程打包助手 0.2.0

Windows 和 Mac 常开机各运行一个客户端，发起端上传源码快照和打包类型，目标电脑主动领取任务，在新目录执行本机打包，再上传产物及日志。发起端使用 `submit --wait` 时，完成后自动下载到发起端的 `--output` 目录。

当前服务器已部署 HTTPS 任务服务，运行及维护位置见 [部署记录](deploy/README.md)。Windows 首次启动需要专属 `agent.json`；普通发行包不包含有效配对密钥，聊天中另行提供的私有配对包才包含该文件。

Windows 0.1.1 每次启动先自动检测编译环境，缺少工具时自动准备，再真实编译运行一个测试 EXE 并生成测试安装包。窗口实时显示进度，服务器记录 `checking`、`ready` 或 `failed` 及具体日志，不需要等到第一个业务打包任务。多台电脑各用独立设备编号和配对密钥，不能把同一份配对文件复制给多台后仍当作独立节点。

远程任务默认只回传产物；通过受信任的项目发布策略接入 pipeline.py 后，自动校验并发布。现已在网站 scripts/software-release.py 中接入 xtbox-native；原有 router、usb-bridge 入口保留各自流程。客户端自身是独立可执行程序，无需安装 Go/Python；Windows 项目构建前由任务脚本自动准备受支持的编译工具和依赖。源码使用 Go 1.25 标准库，无第三方依赖。

## 文件与首次接入

- `release/*windows-amd64.zip`：普通 Intel/AMD Windows 电脑；另有 Windows ARM64 版。
- `release/*darwin-arm64.zip`：Apple 芯片 Mac；`darwin-amd64` 为 Intel Mac。
- `release/*linux-amd64.tar.gz`：本服务器使用的服务端及发起端。
- 每个程序都支持 `server`、`agent`、`submit`、`status`、`fetch`，通过配置区分角色。

程序和源码提供在本目录；私有配对配置由服务端生成，发行包不包含任何有效凭据。正式 Windows/macOS 电脑尚需安装和实机验收；Linux 测试不能代表这两种系统已经验证通过。当前没有图形配置界面，也没有 Developer ID 公证或 Windows 发布者签名。

### 1. 在本服务器生成私有配置

将 Linux 发行包解压到私有程序目录，示例 `/opt/xt-build`。配置、队列、源码、日志和安装包必须放在网站目录之外，例如 `/var/lib/xt-build`；不要放在 `downloads` 或可直接通过网站访问的目录。

```bash
./xt-build init --dir /var/lib/xt-build --url https://build.example.com
./xt-build server --config /var/lib/xt-build/server.json
```

`init` 创建新目录，拒绝覆盖已有配置。生成：

| 配置 | 用途 |
| --- | --- |
| `server.json` | 仅留在服务器；服务端设置和每台构建电脑的独立密钥 |
| `submit.json` | 仅给发起任务的电脑；可以提交和下载任务 |
| `windows-agent.json` | 仅给对应 Windows 电脑，复制过去后改名 `agent.json` |
| `mac-agent.json` | 仅给对应 Mac，复制过去后改名 `agent.json` |

服务默认只监听 `127.0.0.1:8787`。通过已有 HTTPS 反向代理转发到此地址，代理需允许最长 30 分钟请求、最大 2 GiB 请求体，并配置证书。示例 Nginx location：

```nginx
location / {
    client_max_body_size 2g;
    proxy_connect_timeout 10s;
    proxy_read_timeout 1800s;
    proxy_send_timeout 1800s;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_pass http://127.0.0.1:8787;
}
```

如果已有 HTTPS 域名，可单独代理 `/build-relay/` 到 `http://127.0.0.1:8787/`（注意两个末尾的 `/`），并在 `init --url` 中填完整前缀。内网调试也可把 `server.json` 的 `listen` 设为相应内网 IP，并在生成配置时显式加 `--allow-http`；只在可信网络使用此模式。客户端禁止 HTTP 重定向。

服务需要持续运行，可由进程管理器托管。当前服务器经用户明确授权，已安装 systemd 服务及 HTTPS 代理；没有新增公网监听端口或修改防火墙。上述配置示例供其他服务器首次安装时参考。

### 2. Windows 首次安装

1. 解压对应架构 ZIP 到固定目录。
2. 把仅属于这台电脑的 `windows-agent.json` 放在 `xt-build.exe` 同目录，改名 `agent.json`，限制其他用户访问。
3. 双击 `start.cmd`，窗口会先自动检查、补齐工具并验证编译。出现 `Compiler check PASSED` 后开始等待打包任务；失败原因也会自动上报，客户端保持连接。初次准备可能耗时几分钟。
4. 关闭手动启动的客户端后，在 PowerShell 执行 `powershell -NoProfile -ExecutionPolicy Bypass -File .\install-startup.ps1`。

启动任务以当前用户运行，在该用户登录 Windows 后自动启动；不需要日常手动打开。开机尚未登录、电脑睡眠时不领取任务。移除自启动执行 `uninstall-startup.ps1`。暂存文件在配置同目录的 `work`，不随卸载自启动删除。

### 3. Mac 首次安装

1. 解压对应架构 ZIP 到固定目录。
2. 将 `mac-agent.json` 放到程序同目录，改名 `agent.json`，执行 `chmod 600 agent.json`。
3. 在系统正常授权打开下载程序后，双击 `start.command` 先验证连接。
4. 关闭手动启动的客户端，再双击 `install-startup.command`。

安装的是当前用户的 LaunchAgent，登录后自动启动。移除执行 `uninstall-startup.command`。电脑需要保持唤醒；自启动不会改变系统睡眠设置。编译工具的 PATH 可在 LaunchAgent 中调整；签名、公证凭据保留在本机账户/钥匙串，具体签名命令由项目配方配置。

## 先验证自动执行与回传

`demo` 任务会在实际目标系统上生成 `demo.txt`，任务本身不调用项目编译器。Windows 0.1.1 启动时仍会先自动准备和检查编译环境。任选一个空目录作为源码：

```bash
mkdir -p /tmp/xt-build-demo-source
./xt-build status --config /var/lib/xt-build/submit.json --workers
./xt-build submit --config /var/lib/xt-build/submit.json \
  --source /tmp/xt-build-demo-source --platform windows --arch amd64 \
  --recipe demo --wait --output /var/lib/xt-build/returned
```

Mac Apple 芯片改为 `--platform darwin --arch arm64`，Intel Mac 改为 `--arch amd64`。完成后发起电脑出现：

```text
returned/job-.../artifacts/demo.txt
returned/job-.../build.log
returned/job-.../manifest.json
```

`manifest.json` 记录任务、实际构建系统/CPU 和每个产物的 SHA-256。Windows/Mac 客户端主动请求服务器，不需要开放家庭网络的入站端口，也不需要两台电脑能直接互访。

## 接入任意项目

客户端的 `agent.json` 有本机允许执行的 `recipes`。每个配方包含 `commands`（按顺序执行的参数数组）、可选 `directory`（源码内的工作子目录）和 `timeout_seconds`。只领取客户端存在的配方，发起端不能通过 API 任意指定命令。

```json
"recipes": {
  "my-windows-app": {
    "commands": [["powershell.exe", "-NoProfile", "-NonInteractive", "-File", "{source}/build.ps1", "-OutputDirectory", "{output}"]],
    "timeout_seconds": 7200
  }
}
```

将上例合并到客户端配置，而不是单独用它覆盖整份配置。`{source}`、`{output}`、`{relay}` 分别替换为本次源码目录、产物目录和客户端自身路径。也会设置 `XT_BUILD_SOURCE`、`XT_BUILD_OUTPUT`、`XT_BUILD_JOB` 环境变量。命令不会自动经过 shell；需要 shell 的项目须在本机配方中显式指定 PowerShell/Bash。

脚本必须把最终 `.exe`、`.msi`、`.zip`、`.dmg`、`.pkg` 等写到 `{output}`。不要把编译缓存写入产物目录。`.app` 的框架可能包含符号链接，先通过项目打包工具制成 ZIP/DMG 再回传。没有产物、命令非零退出或超时都算失败，仍返回日志和可收集的文件。这里的成功代表脚本执行成功，不代表软件功能已经完成实机验收。

构建代码可以执行本机程序，应使用专用构建账户，服务凭据只交给允许提交构建的人。归档不接受符号链接和特殊文件，限制解压总量 4 GiB、10 万条目；单个上传/下载归档最大 2 GiB。源码打包默认略过 `.git`、`node_modules`、`.aws`、`.ssh`、`.codex`、`.agents`、Python 缓存和 `.env*`；这不是完整的凭据扫描，请只提交准备好的项目快照，避免整个网站目录。

### 本仓库已有项目适配

`prepare-project.py` 只拷贝所选项目和共享打包辅助脚本，保留 Windows 原打包入口需要的相对路径，并排除旧构建输出。目标必须是网站目录之外的新目录。

Windows 远程助手：

```bash
python3 prepare-project.py --project pinming-remote --output /tmp/xt-remote-snapshot
./xt-build submit --config /var/lib/xt-build/submit.json \
  --source /tmp/xt-remote-snapshot --platform windows --arch amd64 \
  --recipe remote-windows --wait --output /var/lib/xt-build/returned
```

Windows 项目管理：改为 `--project pinming-projects`、`--recipe projects-windows`。Windows 客户端需把 `examples/recipes-windows.json` 的内容作为 `agent.json` 的 `recipes` 值，并重启客户端；聊天配对包已包含这两个类型。

新版 Windows 任务快照包含 `windows-environment.ps1` 和 `windows-tools.lock.json`，在调用项目脚本前自动检查和补齐 Go、go-winres、Inno Setup 6，并预下载项目依赖。工具放在当前账户的 `%LOCALAPPDATA%\XTBuildRelay`，只影响当前构建进程的工具选择；已有符合要求的 Go、Inno 6 可复用。候选构建仍使用 `GOPROXY=off` 和只读模块模式，依赖准备在此前完成。

Go 与 Inno 安装文件按固定 SHA-256 校验；Go 使用 ZIP 解压，Inno 使用官方 `/CURRENTUSER /PORTABLE=1` 模式，均可在普通用户权限下准备，不重启电脑。go-winres 从固定版本 Go 模块安装，保持 Go 模块校验。每次返回 `environment.json`；Inno 首次安装时还会返回 `inno-install.log`。缺少软件、下载失败、版本不兼容等错误会随任务日志回传。此环境目前针对 Windows amd64 及本仓库两个 Go 项目，其他技术栈按项目增加配方。

首次可单独准备环境并验证原生程序与安装包生成：

```bash
python3 fetch-windows-tools.py --output /tmp/xt-build-installers
python3 prepare-project.py --project pinming-remote --environment-only \
  --installers /tmp/xt-build-installers --output /tmp/xt-env-snapshot
./xt-build submit --config /var/lib/xt-build/submit.json \
  --source /tmp/xt-env-snapshot --platform windows --arch amd64 \
  --recipe remote-windows --wait --output /var/lib/xt-build/returned
```

`--installers` 可选，把校验后的官方安装文件随源码任务发送，可减少构建电脑访问下载站的需要；后续任务复用本机缓存。`--environment-only` 只复制项目锁文件并生成测试程序/安装包，不构建或安装实际业务软件。正常项目快照会保留 Go 内嵌需要的 `frontend/dist`，其余旧构建输出继续排除。

Apple 芯片 Mac 组网助手：

```bash
python3 prepare-project.py --project mesh-macos --version 0.1.2 --output /tmp/xt-mac-snapshot
./xt-build submit --config /var/lib/xt-build/submit.json \
  --source /tmp/xt-mac-snapshot --platform darwin --arch arm64 \
  --recipe mesh-macos --wait --output /var/lib/xt-build/returned
```

Mac 客户端需把 `examples/recipes-macos.json` 作为 `recipes` 值。现有项目需要 Go、Python 3、以及事先准备好的内核资源和许可证；适配器调用已有 `mac-mesh/build.sh`，不会自动发布或额外加入 Developer ID 签名/公证。`--version` 应与要构建的源码版本一致。

这两个项目适配器已按现有脚本接口编写，实际项目的 Windows/Mac 原生打包仍待连接电脑后验证。

## 状态、断线与恢复

```bash
./xt-build status --config /var/lib/xt-build/submit.json
./xt-build status --config /var/lib/xt-build/submit.json --job job-...
./xt-build fetch --config /var/lib/xt-build/submit.json --job job-... --output /var/lib/xt-build/returned
```

- 客户端每 5 秒领取任务，按平台、CPU、打包类型匹配；`--worker windows-1` 可以指定电脑。同一客户端一次只构建一个任务。
- 领取前任务保持 `queued`，电脑离线时保留等待。配置错误或缺失配方也会继续排队，可用 `status --workers` 核对最近联系时间。
- 构建中每 15 秒续约，超过 120 秒未收到续约时服务器标记断线失败，不自动重做；客户端超过约 75 秒无法续约会取消构建，并尝试终止当前命令的子进程。
- 回传失败保留本机结果，下次连接自动重传；即使服务器已显示断线失败，仍接受同一任务、同一客户端密钥和租约的迟到结果。失效凭据等拒绝会保留本地文件并继续后续任务。
- 客户端异常退出后不会重跑正在执行的脚本，重新启动会返回“被中断”的失败日志。任务失败需要重新提交源码，生成新任务。
- `submit --wait` 默认最多等待 7200 秒；发起程序关闭、网络错误或等待超时不会取消服务器任务，之后用 `status`、`fetch` 收取结果。断线任务显示失败但结果尚未上传时，后续恢复后可再 `fetch`。
- 已存在的本地结果目录拒绝覆盖。源码和结果都按传输校验值检查；上传结果可幂等重试。
- 服务端文件状态持久化；操作系统文件锁阻止多个进程同时使用同一数据目录，进程退出后锁自动释放。程序不自动清理历史目录，磁盘保留策略需另行配置。
- 日志在任务结束后随结果返回，当前没有实时日志界面。中断任务无法再次联机时，仅有最后的服务器状态。

Windows 0.1.1 的启动检测另有独立回报：`status --workers` 可看到设备名、`health` 和检查时间；管理端可通过 `/v1/workers/<设备编号>/health` 读取检查日志及工具版本。失败回报缓存在本机并重试上传，重启服务后仍保留最近报告。编译工具安装文件也可通过已认证的 `/v1/tools/<锁定文件名>` 从构建服务器下载，客户端仍核对固定 SHA-256，减少首次配置时访问国外下载站的需要。

## 编译与验证

```bash
go test -race ./...
go vet ./...
python3 make-release.py
```

可以通过 `GO_BIN` 指定 Go 可执行文件。发行脚本输出 Windows amd64/arm64、macOS amd64/arm64、Linux amd64，附 `SHA256SUMS.txt`。测试覆盖真实子进程的成功/失败构建、HTTP 下发与结果回传、发起端自动收取、架构与配方匹配、权限、归档路径、持久化、断线迟到结果、重启恢复和重复上传。


## 本站优先、空闲节点与验收清理（0.2.0）

统一执行入口是 `pipeline.py`，项目规则在 `policies/`。策略由服务器操作员维护，指定本地能力探测、本地构建命令和快速构建时限，以及远端平台、架构、配方、验证命令、验收回执和发布目标。网站现有脚本可调用此入口；没有接入策略的旧项目不会自动改变行为。

1. 本地探测通过则先本地构建；在快速时限内成功后直接验证发布，不创建远程任务。本地编译报错进入 `needs_repair`；本地超时先停止整个进程组，再交远程，避免重复构建。
2. 远程提交不指定 worker。客户端只有空闲时才领取，服务按平台、CPU、配方和已准备环境匹配，FIFO 排队；全部忙碌或离线则继续等待。0.2.0 上报物理机器标识的哈希，避免同一台电脑以两个编号并发构建。`status --workers` 显示 online、busy、job_id、agent_version 和 environments；ready 只是历史健康结果，不能代替当前心跳。
3. 构建结束自动下载 ZIP，检查归档 SHA256、任务/源码身份和每个文件的长度与 SHA256，再执行项目验收。缺失或 pending 的验收不允许发布。发布使用同目录临时文件和原子替换，拒绝覆盖同名的不同产物，并拒绝较旧版本晚到后覆盖新版本。
4. 验证发布后用 `POST /v1/jobs/<ID>/accept` 和结果校验值确认。服务端按项目/系统/架构保留最新一份已验收构建，清理更旧完成任务的源码/产物归档。排队、运行中的任务和其引用的旧源码受保护。小型状态记录保留用于审计。
5. 0.2.0 客户端空闲时领取清理计划，仅清理自己已回传完成且不再被引用的旧任务目录。额外候选目录须由 agent.json 的 project_outputs 显式登记，并要求绝对路径及 `{job}` 占位符。工具、Cargo/npm/Go/vcpkg 缓存放在任务目录之外，不参与清理。网站正式下载历史继续由各项目既有策略管理；这里的“一份”指构建资料，不会全站删除其他项目的下载文件。

任务关联字段由 submit 的 `--project`、`--version`、`--environment` 提供。恢复任务依赖旧任务的源码时，必须用 `--source-jobs job-...` 显式保护；普通新任务应发送完整独立源码，减少历史引用。

客户端配置示例（保留原有配对字段）：

```json
{
  "environments": {"xtbox-native-2.1": "C:\\XTBuild\\relay\\xtbox-2.1.0-environment.json"},
  "project_outputs": {"xtbox-native": ["C:\\XTBuild\\relay\\candidates\\XTBox-{version}-{job}"]}
}
```

XT盒子原生版首次构建任务自身会准备缺少的环境。后续依据持久化环境回执匹配节点，复用所有工具、源依赖和已编译库。原生构建脚本的新版本还支持独立的增量编译缓存；旧快照任务是否支持取决于其冻结的脚本，不能把新脚本的能力当成旧任务已具备。

```bash
python3 /www/wwwroot/xt.example.test/scripts/software-release.py xtbox-native \
  --source /tmp/xtbox-full-build-task --version 2.1.0
```

此策略要求 installer PE 版本、回执/安装包/原生清单校验一致，以及 Windows 安装和双机验证都 passed。当前开发候选脚本生成 pending 回执，须完成对应实测并提供有效验收结果后才能发布，不能简单改字样冒充实测。构建/验证错误写入私有 run 的 state.json 和日志，进入 needs_repair；人工修复源码后重建。当前不包含无人监督的通用 AI 源码修复服务。

等待超时会保留原任务，使用 `--resume <run>` 继续，不重复提交。`pipeline.py --adopt-job <ID>` 可以接收已经提交、项目及版本等字段完全匹配的任务。配置和 run 默认位于网站目录之外的 `/root/.config/xt-build` 与 `/var/lib/xt-build-pipeline`。

客户端升级任务 `tasks/agent-upgrade/` 使用原 worker/lease，先暂停该节点后续分配，结果成功回传后替换客户端并重新连接。新版本连接后恢复领取任务；不新增密钥，不安装常驻服务，不中断前一个构建。异常时保留旧客户端和本地 client-upgrade.log；操作员可对 `POST /v1/workers/<ID>/resume` 解除升级暂停。
