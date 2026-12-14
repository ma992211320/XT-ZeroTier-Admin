# 收费远程打印 1.1.2

## 1.1.2 盒子自动登录

- 服务端、用户端未登录时，从当前 Windows 用户的 XT盒子登录换取各自的独立令牌，保存给打印后台服务使用；已有打印账号保持原有登录。
- 主动退出打印账号后停止自动登录，手动登录成功后恢复；服务端、用户端的退出标记独立，盒子账号不受影响。自动登录后仍校验共享端收款权限。
- 发布两端 `1.1.2` 安装包和 ZIP 后执行 `db/migrations/20261029_paid_print_box_sso.sql`，后台和盒子清单的自动登录列才会显示支持。

## 1.1.0 拆成服务端和用户端，服务端加用户列表

- 同一份源码 `cmd/printd`，构建标签 `paidprint` 出服务端（XTPaidPrint.exe，沿用 1.0.0 的 AppId/服务名/数据目录，可覆盖升级），`paidprint,paidclient` 出用户端（XTPaidPrintClient.exe，服务 XTPaidPrintClient、数据目录 XTPaidPrintClient、本机端口 20900–21159、端口前缀 XTPPC_）。`rprint.PaidRole` = server / client，界面按它隐藏页签，后端也拦截：服务端不能添加远程打印机，用户端不能共享。
- 网站新表 `print_printer_users`（printer_id、user_id、owner_id、added_at、last_seen_at），用户端添加 / 修复打印机（access）和每次授权（authorize）时记录；上线时用已有任务回填。`print_jobs` 加 `copies`（用户端从 XPS PrintTicket 读出上报，pages 仍含份数；旧版用户端为空）。
- 新接口 `/api/print-billing/owner_users`、`/api/print-billing/owner_jobs`（user_id、page）供服务端"用户列表"页；网站"打印收支"页对共享方显示"我的打印机用户"，`?payer=` 只看某个用户的明细。用户邮箱只显示前两位。
- 文件名前缀改为 `XT远程打印收费版服务端-` / `XT远程打印收费版用户端-`（测试版加 `测试版-`），XT盒子 printer-paid 改名服务端、新增 printer-paid-client。发布：`publish-print-paid.sh 1.1.0`（共用 `publish-print-paid-common.sh`）。


## 1.0.0 正式版（同 CS1.0.5 + 自动关闭 Windows 共享）

- 共享端开启收费共享时，服务读到设置（含开机启动）就把这些打印机的 Windows 网络共享关掉（GetPrinter/SetPrinter 第 2 级，只清共享位），防止绕过计费；推翻 CS1.0.2 的"由共享方自行决定"。
- 正式版文件名 `XT远程打印收费版-Setup-1.0.0.exe` / `XT远程打印收费版-1.0.0.zip`，用 `publish-print-paid.sh` 发布；XT盒子 printer-paid 的正式版通道按前缀取最新安装包。

## CS1.0.5 修复收费打印乱码页

CS1.0.4 的判断有误。Microsoft XPS Document Writer v4 生成 OpenXPS，SumatraPDF 3.6.1 内置 MuPDF 1.27 认不出 OpenXPS 入口，把文件当 CBZ 图片包，打出缩略图（显得很小或放大后马赛克）和页面里的图片各一页。共享端交给 SumatraPDF 前把根关系入口类型改成老式 XPS（`internal/rprint/paid_oxps.go`），并撤回 CS1.0.4 的 `fit`，恢复默认缩放。

## CS1.0.4 修复收费打印出纸很小

用户实测样本（Windows 测试页，HP LaserJet 1020）显示 XPS 本身是标准 A4（FixedPage 793.76×1122.56，PrintTicket ISOA4），问题在共享端 SumatraPDF 的默认缩放 shrink：它按驱动报的 LOGPIXELSX/72 算「原尺寸」，驱动报的 DPI 低于实际像素时整页按比例缩小。收费任务改为传 `fit`，按驱动实际可打印区域（HORZRES/PHYSICALWIDTH）缩放；纸张已按 PrintTicket 指定，页面与纸张同尺寸时即为 1:1 物理大小。免费版 PDF 模式未改。

## CS1.0.3 允许与免费版共享同一台打印机

启用收费共享不再要求先在免费版 XT远程打印 中取消共享同一台打印机（两版端口 9640/9650 独立；经免费版打印不计费）。

## CS1.0.2 允许 Windows 共享并留存诊断样本

- 共享端启用收费共享不再要求关闭打印机的 Windows 网络共享（由共享方自行决定；经 Windows 共享打印不计费）。
- 新增 Inno 安装包 `测试版-XT远程打印收费版-Setup-CS1.0.x.exe`（`installer/print-paid-setup.iss`，AppId 与免费版不同，装到 Program Files\XTPaidPrint，服务 XTPaidPrint，仅 Win10/11 x64），并上架 XT盒子（box_apps 的 `printer-paid`，前缀 `XT远程打印收费版-` / `测试版-XT远程打印收费版-`），由 XT盒子 负责下载和更新。发布用 `publish-print-paid-beta.sh`。
- 共享端在 `%ProgramData%\XTPaidPrint\samples` 保留最近 3 份收费任务的 XPS（目录仅管理员/SYSTEM 可读），用于排查收费打印出纸偏小、版面不对的问题。


Windows 10/11 x64 独立测试版本，通过 `paidprint` build tag 构建，同一份 UI/服务源码，独立服务 `XTPaidPrint`、目录、9650 共享端口及本机转发端口。免费版本的构建参数、更新渠道保持原有行为。收费版不会自动下载免费版更新。

## CS1.0.1 自动准备打印环境

修复 CS1.0.0 直接调用 `Add-PrinterDriver`，在驱动未暂存或 Windows XPS 打印组件关闭时要求客户手动启用的问题。添加及修复收费打印机均自动执行：启动已停止的打印服务、检测已有驱动、从当前系统 DriverStore 注册或从 Windows INF 暂存匹配驱动，必要时启用 `Printing-XPSServices-Features` 并再次注册、核验驱动。驱动核验通过后才创建打印机。

启用组件使用 `Enable-WindowsOptionalFeature -Online -All -NoRestart`，缺少 PowerShell DISM 模块时回退系统 `dism.exe`；允许系统使用 Windows Update 补齐移除的安装源。不会禁用或删除已有组件、重启打印服务、删除队列或自动重启电脑。仅在组件服务返回等待重启时提示客户保存工作后重启。组件安装最长等待 15 分钟，界面按阶段显示状态，完整系统错误记录在 `driver-setup.log`，不再向客户直接抛 PowerShell 堆栈。

驱动准备流程的单元测试覆盖已有驱动、暂存驱动、缺组件自动安装、组件安装失败、重启要求及最终核验失败。已完成 Windows x64 交叉编译，尚未在真实 Windows 系统中执行组件启用。

官方接口：[启用 Windows 可选功能](https://learn.microsoft.com/en-us/powershell/module/dism/enable-windowsoptionalfeature)、[安装打印驱动及 DriverStore InfPath](https://learn.microsoft.com/en-us/powershell/module/printmanagement/add-printerdriver)。

## 计费约定

- 单价为元/面，最多两位小数；双面两面计两页，份数另乘。
- 共享端使用本站登录账户收款，使用端使用另一账户付款。共享账户余额可为零。
- 手续费按后台配置的万分率计算，初始 6%，可以关闭，授权任务保存费率快照。
- 每元使用 1,000,000 个整数单位：0.20 元 = 200000；6% 手续费 = 12000；共享方 = 188000。
- 保留既有 `users.balance`、`transactions.amount` 两位精度。共享方整数分转入主余额，不足分部分存 `print_income_remainders`，后续累计。客户端和“打印收支”显示精确总额。
- 平台手续费由 `print_jobs` 独立记账；管理员 `/admin/print-billing` 逐笔及累计展示。不会作为管理员个人充值混入余额。

## 直接打印与信任边界

收费客户端安装使用 Microsoft XPS Document Writer v4 的系统队列并使用本机 TCP 转发口，Word/WPS/CAD 等仍通过系统打印窗口打印。使用端和共享端从同一 XPS 文档的 FixedDocumentSequence/FixedDocument/PageContent 核验页数，按 PrintTicket 的整份份数计费。共享端将该文件交给安装包中既有的 SumatraPDF 3.6.1 渲染，并显式指定份数，防止共享端驱动默认多份。

完整文档 SHA-256、页数、打印机、单价、系统任务标识均绑定到一次授权；使用端桌面 Bearer 令牌仅发往 HTTPS 面板，不发到局域网共享端。共享端核销时用自己的登录令牌，由服务端校验收款身份、打印用户登录状态和余额。收费端的 `/v1/print`、`/v1/print-pdf` 返回 402，不能走普通 RAW 入口绕过付费。

本机保存的登录采用 Windows DPAPI LocalMachine 加密；数据目录 ACL 限管理员与 SYSTEM，以便后台服务读取。Windows 系统队列由本机服务使用该客户端当前登录账户付款，首次添加会确认单价与自动扣费。切换或退出账户作用于本机所有收费队列，关窗口不退出登录。

## 状态与一致性

`authorized`（不扣款）→ `reserved`（原子扣用户余额并记流水）→ `submitting`（原子发放一次提交许可）→ `succeeded`（共享方入账并确认手续费）。

每次 `start` 仅有一个调用得到 `permit=true`。如果许可响应丢失、进程崩溃、打印渲染错误或结算响应无法确认，则不再提交打印，维持 `reserved/submitting/review`，由管理员核对后结算或全额退款（提交中的任务至少等待 15 分钟，避免与进行中的打印冲突）。重复结算、重复退款均不再改变余额。确定性错误在扣款之前拒绝。打印完成的状态指交给系统队列；不承诺从普通 USB 打印机取到物理出纸数。

数据库行锁顺序：任务 → 打印机 → 登录令牌 → 账户。结算锁任务及共享方账户，尾数与整数分转账和任务状态一起提交。授权任务以付款账户 + request_id 唯一；request_id 使用本机安装 ID、远程队列 ID、Windows JobID/提交时间及文档摘要生成。一个文档主动打印两次是两个任务，系统重试复用原任务。

## 页面和 API

- `/admin/print-billing`：费率开关、费率设置、已结算总额、每页 200 笔的完整任务历史及状态筛选、异常核对处理。
- `/user/print-billing`：本人打印收支、主余额、累计尾数与合计。
- `POST /api/print-billing/{register,access,authorize,reserve,start,finish,account}`：沿用桌面登录 Bearer 令牌。
- 表结构按需创建，迁移 `db/migrations/20261027_paid_print.sql`。新设置只首次插入，不覆盖管理员修改。

## 构建和验证

```sh
/www/server/php/80/bin/php tests/print/print_billing_service_test.php
cd 远程协助修复工具/pinming-projects
./publish-print-paid-beta.sh CS1.0.2
```

构建脚本在独立源码副本中执行收费任务与 UI 接口测试，编译安装器内部程序，再生成服务端和用户端 Setup 安装候选及校验记录，不发布。完整 ZIP 已取消；`build-print-paid.sh` 仅由安装候选入口内部调用，不再单独发行 ZIP。原有环境禁止本机监听套接字时，依赖 `httptest.NewServer` 的网络集成测试需在允许回环监听的环境中运行。最终版本仍需在 Windows 和实体打印机上验收。

实机发布门槛：两台 Win10/11 电脑，验证驱动可以通过自定义 TCP 端口输出 XPS；Word、WPS、CAD 各测一份；1页、双面2页、2份各核对纸张及扣款；未登录、0余额、余额少于整单费用不出纸；断网重试不重复出纸；共享方调价、退出后停止打印；核对平台手续费及尾数累计。通过后再投入客户收费使用。

首版不含 Win7、Mac、32 位；不支持任意 RAW/PCL 文档计页、厂商专属装订设置、提现、平台个人钱包入账和实体出纸传感器回执。免费版远程共享（CS1.0.3 起）和 Windows SMB 共享（CS1.0.2 起）都由共享方自行决定是否关闭。
