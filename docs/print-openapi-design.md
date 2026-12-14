# XT云打印开放平台设计文档

Oct 27, 2026 · @sugarbot

## 1. 概述

XT云打印开放平台让开发者用服务端接口，把打印任务发到自己账号下的打印机上，打印机不需要和调用方在同一个网络里，也不需要 ZeroTier。我们自己的官方打印小程序也调用这套接口。

**第一版范围**

- 只提供服务端接口：开发者的后端用 AppID 和 AppSecret 调用，小程序前端不直接调我们。
- 应用只能使用开发者本人平台账号下的打印机（共享端登录了这个账号的打印机）。授权别人的打印机放到后续版本。
- 只支持 PDF 和图片（JPG、PNG）。Word、Excel 由调用方先转成 PDF。
- 计费：按打印页数收取接口调用费，每页 0.0001 元，从平台账号余额扣。
- 域名：直接使用 `zero.kj1001.top`。

**术语**

| 名称 | 含义 |
| --- | --- |
| 平台账号 | zero.kj1001.top 的用户账号，余额、打印机、应用都挂在它下面 |
| 应用 | 开发者在开发者平台创建的调用方，有一对 AppID 和 AppSecret |
| 共享端 | 装在连着打印机的电脑上的 XT远程打印程序，登录平台账号后接收云端任务 |
| 打印机 | 共享端上报的一台可用打印机，有平台分配的 printer\_id |
| 文件 | 上传或按地址导入到平台的待打印文件，24 小时后自动删除 |
| 打印任务 | 一次打印请求：哪台打印机、哪个文件、什么参数 |
| 计费页数 | 实际打印出的页面数，见第 3 节 |

## 2. 总体架构

打印任务全部经过平台中转：开发者的后端把任务交给开放接口，共享端主动连到平台把任务取走。共享端只发起出站连接，不开端口，所以在任何能上网的网络里都能收到任务。原来局域网和 ZeroTier 的直连打印保持不变。

&#91;embedded content: 系统架构 · 调用方、平台、共享端\]

小程序只和开发者自己的后端通信；平台和共享端之间的连接始终由共享端发起。

**组成部分**

| 部分 | 位置 | 作用 |
| --- | --- | --- |
| 开放接口 | `https://zero.kj1001.top/openapi/v1` | 给开发者后端调用：令牌、打印机、文件、任务、计费 |
| 共享端接口 | `https://zero.kj1001.top/api/print-host/v1` | 只给共享端用：登录、心跳、拉任务、回报结果 |
| 任务队列 | 平台数据库 | 按打印机排队，记录状态和计费 |
| 文件暂存 | 平台磁盘（站点目录外） | 待打印文件，打印完成或 24 小时后删除 |
| 回调推送 | 平台定时任务 | 任务状态变化时推送到应用的回调地址 |
| 开发者平台 | `https://zero.kj1001.top/developer` | 创建应用、管密钥、看日志和用量、读文档 |
| 共享端程序 | 办公室电脑 | XT远程打印升级版，登录平台账号，用已有的 PDF 打印功能出纸 |

**一次打印的完整过程**

1. 开发者后端用 AppID 和 AppSecret 换取访问令牌。
2. 调用「打印机列表」，选一台在线的打印机。
3. 上传文件，或者传一个文件下载地址让平台去取；平台算出页数。
4. 提交打印任务，任务进入队列，状态为 `queued`。
5. 共享端的长轮询收到任务，确认接收（`dispatched`），下载文件。
6. 共享端调用本机打印，回报 `printing`，打完回报 `completed` 和实际页数，失败回报 `failed` 和原因。
7. 平台按实际页数计费，删除文件，向应用的回调地址推送结果；开发者也可以随时查询任务。

## 3. 计费

每成功打印 1 页收 0.0001 元接口调用费，只按实际打出的页数收；失败、取消、过期的任务不收费。其他接口（查打印机、传文件、查任务）不收费。

**计费页数**

- 计费页数 = 实际打印的页面数 × 份数。按「面」算，不按纸张算：双面打 1 张纸算 2 页。
- 指定了页码范围时，只算范围内的页。一张图片算 1 页。
- 任务失败但共享端报告已打出部分页（比如中途缺纸），按已打出的页数收费。

**费用怎么扣**

平台余额只到分（`users.balance` 是两位小数），扣不了 0.0001 元，所以先累计、再结算：

1. 任务完成时，费用以「万分之一元」为单位记在账号的未结算金额里（整数，1 单位 = 0.0001 元），并写一条计费明细。
2. 每天 00:05 结算一次：未结算金额满 0.01 元的部分从余额扣掉，写一条消费流水「开放平台打印费」；不足 0.01 元的零头留到下次。
3. 未结算金额一旦满 1 元，不等第二天，立即结算一次。

**余额不足**

- 提交打印任务时，要求「余额 − 未结算金额 − 排队中任务的预估费用 ≥ 本任务预估费用」，否则返回 `BALANCE_NOT_ENOUGH`，任务不创建。
- 预估费用 = 文件页数（按页码范围）× 份数 × 0.0001 元。
- 已经在队列里的任务照常打印；结算时余额不够，余额扣到 0 为止，差额留在未结算里，充值后下次结算再扣。

**金额在接口里的写法**

所有金额字段都用字符串、保留 4 位小数，单位元，例如 `"0.0012"`，避免浮点误差。

## 4. 鉴权

开发者后端用 AppID 和 AppSecret 换一个 2 小时有效的访问令牌，之后每个请求在请求头里带上它。AppSecret 只能放在服务器上，绝不能放进小程序、App 或网页前端。

**凭证**

| 凭证 | 格式 | 说明 |
| --- | --- | --- |
| AppID | `xtp_` + 16 位小写字母数字，例如 `xtp_8f3k2m9q4w7e1r5t` | 公开的应用标识 |
| AppSecret | 40 位字母数字 | 创建或重置时只显示一次，平台只存哈希；重置后旧的立即失效 |
| 访问令牌 | 48 位字母数字 | 有效期 7200 秒；同一应用最多同时有 5 个有效令牌，再申请会作废最早的一个 |
| 回调密钥 | 32 位字母数字 | 只用来校验回调通知的签名，见第 11 节 |

**请求头**

```
Authorization: Bearer <access_token>
```

**校验规则**

- 只接受 HTTPS；HTTP 请求返回 403。
- 令牌过期或被作废返回 `TOKEN_INVALID`，重新换一个即可。建议在到期前 5 分钟主动换。
- 应用可设 IP 白名单（最多 20 条，支持 IPv4 和 CIDR）；设置后，换令牌和所有接口只接受白名单里的来源 IP，否则返回 `IP_NOT_ALLOWED`。
- 应用被停用、或平台账号被禁用时，换令牌和所有接口返回 `APP_DISABLED`。
- 换令牌接口连续失败 10 次，该 AppID 锁定 15 分钟。

## 5. 通用约定

所有开放接口的基础地址是 `https://zero.kj1001.top/openapi/v1`，请求和响应都是 UTF-8 编码的 JSON（上传文件除外），响应外层格式统一。

**响应格式**

成功：

```json
{
  "ok": true,
  "data": { },
  "request_id": "req_7c1e9a0b3f2d4e56"
}
```

失败：

```json
{
  "ok": false,
  "error": { "code": "PRINTER_OFFLINE", "message": "打印机离线" },
  "request_id": "req_7c1e9a0b3f2d4e56"
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| ok | boolean | 是否成功 |
| data | object | 成功时的数据，各接口不同 |
| error.code | string | 错误码，见第 12 节；程序按它判断 |
| error.message | string | 给人看的中文说明，可能调整，程序不要依赖它 |
| request\_id | string | 这次请求的编号，排查问题时提供给我们 |

HTTP 状态码和 `error.code` 一一对应：参数错 400、未鉴权 401、无权限 403、不存在 404、状态冲突 409、超限 429、服务器错误 500。

**其他约定**

| 项目 | 约定 |
| --- | --- |
| 时间 | ISO 8601，带时区，例如 `2026-10-27T14:30:05+08:00` |
| 金额 | 字符串，4 位小数，单位元 |
| ID | 带前缀的字符串：打印机 `prt_`、文件 `fil_`、任务 `job_`、共享端 `hst_`、请求 `req_`；不要解析它的内容 |
| 分页 | 列表接口用 `page`（从 1 开始）和 `page_size`（默认 20，最大 100）；返回 `items`、`page`、`page_size`、`total` |
| 幂等 | 提交打印任务时可带请求头 `Idempotency-Key`（最长 64 位）。同一个应用 24 小时内重复提交同一个 key，返回第一次创建的任务，不重复打印 |
| 频率限制 | 每个应用每秒 20 次、每分钟 600 次；提交打印任务每分钟 120 次。超出返回 429 和 `RATE_LIMITED`，响应头 `Retry-After` 给出等待秒数 |
| 响应头 | 每个响应带 `X-Request-Id`，和 `request_id` 相同 |

## 6. 接口：令牌

### 6.1 获取访问令牌

`POST /openapi/v1/token`，不需要 `Authorization` 头。

请求体：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| app\_id | string | 是 | 应用的 AppID |
| app\_secret | string | 是 | 应用的 AppSecret |

```json
{ "app_id": "xtp_8f3k2m9q4w7e1r5t", "app_secret": "<40 位密钥>" }
```

返回 `data`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| access\_token | string | 访问令牌 |
| token\_type | string | 固定 `Bearer` |
| expires\_in | integer | 剩余有效秒数，固定 7200 |
| expires\_at | string | 到期时间 |

```json
{
  "ok": true,
  "data": {
    "access_token": "<48 位令牌>",
    "token_type": "Bearer",
    "expires_in": 7200,
    "expires_at": "2026-10-27T16:30:05+08:00"
  },
  "request_id": "req_7c1e9a0b3f2d4e56"
}
```

可能的错误：`INVALID_PARAMS`、`APP_CREDENTIALS_INVALID`、`APP_DISABLED`、`IP_NOT_ALLOWED`、`APP_LOCKED`。

### 6.2 作废访问令牌

`POST /openapi/v1/token/revoke`，带 `Authorization` 头，作废当前这个令牌。无请求体，返回 `data` 为 `{}`。

## 7. 接口：打印机

应用能看到开发者平台账号下所有共享端上报且设为「允许云打印」的打印机。共享端 90 秒没有心跳，它下面的打印机都算离线。

### 7.1 打印机对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| printer\_id | string | 打印机 ID，例如 `prt_5k2j8d0a1m3n` |
| name | string | 显示名，共享端设置的名字，例如「财务室 HP M1136」 |
| model | string | 驱动上报的型号，可能为空 |
| host\_id | string | 所属共享端 ID |
| host\_name | string | 共享端电脑名 |
| status | string | `online` 在线空闲 · `busy` 正在打印 · `error` 打印机有故障 · `offline` 离线 |
| status\_reason | string | 非 `online` 时的原因，例如「缺纸」「卡纸」「共享端离线」；否则为空串 |
| queue\_length | integer | 平台里等待这台打印机的任务数（`queued` + `dispatched` + `printing`） |
| capabilities | object | 打印能力，见下表 |
| last\_seen\_at | string | 共享端最后一次心跳时间 |
| created\_at | string | 第一次上报时间 |

`capabilities` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| color | boolean | 是否支持彩色 |
| duplex | boolean | 是否支持自动双面 |
| paper\_sizes | string\[\] | 支持的纸张，取值 `A3` `A4` `A5` `B5` `Letter` `Legal` |
| default\_paper | string | 默认纸张 |
| trays | object\[\] | 纸盒列表，每项 `{ "id": "tray1", "name": "纸盒 1" }`；不支持选纸盒时为空数组 |
| max\_copies | integer | 单个任务最多份数，固定 99 |

### 7.2 打印机列表

`GET /openapi/v1/printers`

查询参数：

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| status | string | 否 | 只返回这个状态的，取值同上 |
| host\_id | string | 否 | 只返回这个共享端的 |
| page / page\_size | integer | 否 | 分页，见第 5 节 |

返回 `data`：`{ "items": [打印机对象], "page": 1, "page_size": 20, "total": 3 }`，在线的排前面。

```json
{
  "printer_id": "prt_5k2j8d0a1m3n",
  "name": "财务室 HP M1136",
  "model": "HP LaserJet M1136 MFP",
  "host_id": "hst_9w1e4r7t2y5u",
  "host_name": "CAIWU-PC",
  "status": "online",
  "status_reason": "",
  "queue_length": 0,
  "capabilities": {
    "color": false,
    "duplex": false,
    "paper_sizes": ["A4", "A5", "B5"],
    "default_paper": "A4",
    "trays": [],
    "max_copies": 99
  },
  "last_seen_at": "2026-10-27T14:30:05+08:00",
  "created_at": "2026-10-20T09:12:40+08:00"
}
```

### 7.3 打印机详情

`GET /openapi/v1/printers/{printer_id}`，返回一个打印机对象。不存在或不属于本账号返回 `PRINTER_NOT_FOUND`。

## 8. 接口：文件

打印前先把文件放到平台：直接上传，或者给一个下载地址让平台去取。支持 PDF、JPG、PNG，单个文件最大 50 MB、最多 500 页。文件在创建 24 小时后自动删除；用它提交的任务打完后也会删除，除非提交时设了 `keep_file`。

### 8.1 文件对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| file\_id | string | 文件 ID，例如 `fil_3h6j9k2l5z8x` |
| name | string | 文件名 |
| source | string | `upload` 上传 · `url` 按地址导入 |
| mime\_type | string | `application/pdf` · `image/jpeg` · `image/png` |
| size | integer | 字节数 |
| sha256 | string | 文件内容的 SHA-256，小写十六进制 |
| status | string | `processing` 处理中 · `ready` 可以打印 · `failed` 处理失败 |
| page\_count | integer | 页数；图片固定 1；`ready` 之前为 0 |
| page\_size | string | 第一页尺寸，如 `A4`；识别不出时为 `custom` |
| error\_code | string | `failed` 时的错误码，否则为空串 |
| error\_message | string | `failed` 时的说明，否则为空串 |
| expires\_at | string | 自动删除时间 |
| created\_at | string | 创建时间 |

### 8.2 上传文件

`POST /openapi/v1/files`，`Content-Type: multipart/form-data`。

| 表单字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| file | 文件 | 是 | 文件内容 |
| name | string | 否 | 文件名，最长 200 字；不填用上传时的文件名 |

上传是同步处理的：成功时返回的文件对象 `status` 已经是 `ready`，`page_count` 已经算好。可能的错误：`FILE_TOO_LARGE`、`FILE_TYPE_UNSUPPORTED`、`FILE_DAMAGED`、`FILE_ENCRYPTED`、`FILE_TOO_MANY_PAGES`。

### 8.3 按地址导入

`POST /openapi/v1/files/import`，适合文件本来就存在调用方自己的存储里的情况。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| url | string | 是 | 文件下载地址，只支持 `https://`；建议用带签名、短时有效的地址 |
| name | string | 否 | 文件名；不填从地址里取 |
| headers | object | 否 | 下载时要带的请求头，最多 5 个，例如 `{ "Authorization": "Bearer xxx" }`；平台不保存它们 |

导入是异步的：返回的文件对象 `status` 为 `processing`，平台在 60 秒内下载并算页数。用 8.4 查询，或直接用这个 `file_id` 提交打印任务：任务会等文件处理好再下发，文件失败则任务也失败。下载失败时文件的 `error_code` 为 `FILE_DOWNLOAD_FAILED`。平台不会去下载内网地址（10.x、172.16–31.x、192.168.x、127.x 等）。

### 8.4 文件详情

`GET /openapi/v1/files/{file_id}`，返回文件对象。不存在、已删除或不属于本应用返回 `FILE_NOT_FOUND`。

### 8.5 页面预览图

`GET /openapi/v1/files/{file_id}/pages/{page}/preview`，返回这一页的 PNG 图片（不是 JSON），用于打印前预览。

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| page | integer | 是 | 页码，从 1 开始（在路径里） |
| width | integer | 否 | 图片宽度，像素，120–1200，默认 600 |

页码超出范围返回 `PAGE_OUT_OF_RANGE`。预览图不计费。

### 8.6 删除文件

`DELETE /openapi/v1/files/{file_id}`，立即删除。还有排队中的任务在用它时返回 `FILE_IN_USE`。成功返回 `data` 为 `{}`。

## 9. 接口：打印任务

一个任务 = 一台打印机 + 一个文件 + 一组打印参数。同一台打印机的任务按提交顺序一个一个下发；排队超过 24 小时没被共享端取走的任务变成 `expired`。

### 9.1 任务状态

&#91;embedded content: 打印任务状态 · 7 个状态\]

`completed`、`failed`、`canceled`、`expired` 是终态，不会再变；失败但已打出部分页的任务按已打出的页数计费。

### 9.2 任务对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| job\_id | string | 任务 ID，例如 `job_2b5n8m1q4w7e` |
| printer\_id | string | 打印机 ID |
| file\_id | string | 文件 ID |
| file\_name | string | 文件名 |
| status | string | 见 9.1 |
| options | object | 打印参数，见 9.3 |
| pages\_estimated | integer | 预估计费页数 = 范围内页数 × 份数 |
| pages\_printed | integer | 共享端报告的实际打印页数；未完成时为 0 |
| fee | string | 实际费用，元，4 位小数；未完成时为 `"0.0000"` |
| fee\_estimated | string | 预估费用 |
| client\_ref | string | 调用方自己的业务单号，原样返回 |
| error\_code | string | `failed` 时的错误码，否则为空串 |
| error\_message | string | `failed` 时的说明，例如「打印机缺纸」 |
| created\_at | string | 提交时间 |
| dispatched\_at | string | 共享端取走的时间，未取走为 null |
| started\_at | string | 开始打印时间，未开始为 null |
| finished\_at | string | 结束时间（完成、失败、取消、过期），未结束为 null |

### 9.3 打印参数 options

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| copies | integer | 否 | 1 | 份数，1–99 |
| color | string | 否 | `mono` | `mono` 黑白 · `color` 彩色；打印机不支持彩色时传 `color` 返回 `OPTION_UNSUPPORTED` |
| duplex | string | 否 | `none` | `none` 单面 · `long_edge` 双面长边翻 · `short_edge` 双面短边翻 |
| paper | string | 否 | 打印机默认纸张 | 必须在 `capabilities.paper_sizes` 里 |
| orientation | string | 否 | `auto` | `auto` 按页面宽高 · `portrait` 纵向 · `landscape` 横向 |
| page\_ranges | string | 否 | 全部 | 页码范围，如 `1-3,5,8-10`；超出页数返回 `PAGE_OUT_OF_RANGE` |
| fit | string | 否 | `fit` | `fit` 缩放到纸张 · `actual` 实际大小 |
| tray | string | 否 | 自动 | 纸盒 id，必须在 `capabilities.trays` 里 |
| collate | boolean | 否 | true | 多份时是否逐份打印 |

### 9.4 提交打印任务

`POST /openapi/v1/jobs`，可带 `Idempotency-Key` 头。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| printer\_id | string | 是 | 打印机 ID |
| file\_id | string | 是 | 文件 ID，`processing` 或 `ready` 的都可以 |
| options | object | 否 | 打印参数，见 9.3 |
| client\_ref | string | 否 | 调用方业务单号，最长 64 字 |
| keep\_file | boolean | 否 | 为 true 时任务结束后不删文件（仍在 24 小时后删），默认 false |
| callback\_url | string | 否 | 只用于本任务的回调地址，覆盖应用设置；必须 `https://` |

```json
{
  "printer_id": "prt_5k2j8d0a1m3n",
  "file_id": "fil_3h6j9k2l5z8x",
  "options": { "copies": 2, "duplex": "long_edge", "page_ranges": "1-4" },
  "client_ref": "ORDER-20261027-0001"
}
```

返回任务对象，`status` 为 `queued`。可能的错误：`PRINTER_NOT_FOUND`、`PRINTER_OFFLINE`（离线超过 24 小时才拒绝，短暂离线仍可排队）、`FILE_NOT_FOUND`、`FILE_NOT_READY`（文件已 `failed`）、`OPTION_UNSUPPORTED`、`PAGE_OUT_OF_RANGE`、`BALANCE_NOT_ENOUGH`、`QUEUE_FULL`（一台打印机最多排 200 个任务）。

### 9.5 任务详情

`GET /openapi/v1/jobs/{job_id}`，返回任务对象。不存在或不属于本应用返回 `JOB_NOT_FOUND`。建议用回调拿结果；要轮询的话间隔不少于 3 秒。

### 9.6 任务列表

`GET /openapi/v1/jobs`，按提交时间倒序。

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| status | string | 否 | 按状态筛选，多个用英文逗号隔开 |
| printer\_id | string | 否 | 按打印机筛选 |
| client\_ref | string | 否 | 按业务单号精确查找 |
| created\_from | string | 否 | 提交时间不早于 |
| created\_to | string | 否 | 提交时间早于 |
| page / page\_size | integer | 否 | 分页 |

只能查到最近 90 天的任务。

### 9.7 取消任务

`POST /openapi/v1/jobs/{job_id}/cancel`，只有 `queued` 和 `dispatched` 的任务能取消；已经开始打印返回 `JOB_NOT_CANCELABLE`。`dispatched` 的任务取消后，共享端下次心跳会收到取消通知并放弃打印。返回取消后的任务对象。

## 10. 接口：余额与计费

### 10.1 账户余额

`GET /openapi/v1/account`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| balance | string | 平台账号当前余额 |
| unsettled | string | 已产生、还没从余额扣的费用 |
| reserved | string | 排队中任务的预估费用 |
| available | string | 可用于新任务的金额 = balance − unsettled − reserved |
| price\_per\_page | string | 单价，固定 `"0.0001"` |

```json
{
  "balance": "482.0000",
  "unsettled": "0.0036",
  "reserved": "0.0008",
  "available": "481.9956",
  "price_per_page": "0.0001"
}
```

### 10.2 计费明细

`GET /openapi/v1/billing/records`，每个完成或部分完成的任务一条，按时间倒序。

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| date\_from | string | 否 | 日期，`YYYY-MM-DD`，含当天 |
| date\_to | string | 否 | 日期，`YYYY-MM-DD`，含当天 |
| page / page\_size | integer | 否 | 分页 |

每条记录：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| record\_id | string | 明细 ID |
| job\_id | string | 对应任务 |
| client\_ref | string | 任务的业务单号 |
| pages | integer | 计费页数 |
| amount | string | 费用 |
| settled | boolean | 是否已从余额扣除 |
| settled\_at | string | 结算时间，未结算为 null |
| created\_at | string | 产生时间 |

返回里另带一个 `summary`：筛选范围内的 `pages` 总数和 `amount` 总额。

## 11. 回调通知

任务状态一变，平台就 `POST` 到应用设置的回调地址（或任务自己的 `callback_url`）。应用在 5 秒内返回 HTTP 2xx 即视为收到，否则重试。没设回调地址就不推送。

**事件**

| 事件 | 什么时候发 |
| --- | --- |
| `job.dispatched` | 共享端取走了任务 |
| `job.printing` | 开始打印 |
| `job.completed` | 打印完成，已计费 |
| `job.failed` | 打印失败 |
| `job.canceled` | 已取消 |
| `job.expired` | 排队 24 小时未被取走 |
| `printer.offline` | 打印机离线（共享端 90 秒没心跳，或打印机报故障） |
| `printer.online` | 打印机恢复 |

应用可在开发者平台勾选要哪些事件，默认只推送 `job.completed`、`job.failed`、`job.canceled`、`job.expired`。

**请求头**

| 请求头 | 说明 |
| --- | --- |
| `Content-Type` | `application/json` |
| `X-XT-Event` | 事件名 |
| `X-XT-Delivery` | 这次推送的 ID；重试时不变，可用来去重 |
| `X-XT-Timestamp` | 发送时的 Unix 秒 |
| `X-XT-Signature` | 签名，见下文 |

**请求体**

```json
{
  "event": "job.completed",
  "delivery_id": "dlv_6t9y2u5i8o1p",
  "app_id": "xtp_8f3k2m9q4w7e1r5t",
  "occurred_at": "2026-10-27T14:32:18+08:00",
  "data": { "job": { "…": "完整的任务对象，见 9.2" } }
}
```

`printer.*` 事件的 `data` 是 `{ "printer": 打印机对象 }`。

**校验签名**

```
X-XT-Signature = hex( HMAC-SHA256( 回调密钥, X-XT-Timestamp + "." + 原始请求体 ) )
```

- 用收到的原始字节算，不要先解析再序列化。
- 时间戳和服务器时间相差超过 300 秒的请求应拒绝，防止重放。
- 用常量时间比较签名。

**重试**

失败后按 1 分钟、5 分钟、30 分钟、2 小时、6 小时重试，共 6 次（含第一次）。全部失败后不再重试，开发者平台里可以看到并手动重发。同一任务的事件可能乱序到达，以任务对象里的 `status` 和时间字段为准。

## 12. 错误码

程序按 `error.code` 判断，不要按 `message`。标「可重试」的稍后用同样的参数再试可能成功。

| 错误码 | HTTP | 可重试 | 说明 |
| --- | --- | --- | --- |
| INVALID\_PARAMS | 400 | 否 | 参数缺失或格式不对，`message` 说明哪个字段 |
| APP\_CREDENTIALS\_INVALID | 401 | 否 | AppID 或 AppSecret 不对 |
| TOKEN\_INVALID | 401 | 否 | 访问令牌缺失、过期或已作废，重新换一个 |
| APP\_DISABLED | 403 | 否 | 应用已停用，或平台账号已禁用 |
| APP\_LOCKED | 403 | 是 | 换令牌失败太多次，15 分钟后再试 |
| IP\_NOT\_ALLOWED | 403 | 否 | 来源 IP 不在应用的白名单里 |
| HTTPS\_REQUIRED | 403 | 否 | 用了 HTTP |
| PRINTER\_NOT\_FOUND | 404 | 否 | 打印机不存在或不属于本账号 |
| PRINTER\_OFFLINE | 409 | 是 | 打印机已离线超过 24 小时 |
| QUEUE\_FULL | 409 | 是 | 这台打印机已有 200 个任务在排队 |
| OPTION\_UNSUPPORTED | 400 | 否 | 打印机不支持这个参数（彩色、双面、纸张、纸盒） |
| PAGE\_OUT\_OF\_RANGE | 400 | 否 | 页码超出文件页数 |
| FILE\_NOT\_FOUND | 404 | 否 | 文件不存在、已删除或不属于本应用 |
| FILE\_NOT\_READY | 409 | 否 | 文件处理失败，不能打印 |
| FILE\_IN\_USE | 409 | 是 | 还有排队中的任务在用这个文件 |
| FILE\_TOO\_LARGE | 413 | 否 | 超过 50 MB |
| FILE\_TOO\_MANY\_PAGES | 400 | 否 | 超过 500 页 |
| FILE\_TYPE\_UNSUPPORTED | 415 | 否 | 不是 PDF、JPG、PNG |
| FILE\_DAMAGED | 400 | 否 | 文件损坏，打不开 |
| FILE\_ENCRYPTED | 400 | 否 | PDF 有打开密码 |
| FILE\_DOWNLOAD\_FAILED | — | 否 | 按地址导入时下载失败；只出现在文件对象的 `error_code` 里 |
| JOB\_NOT\_FOUND | 404 | 否 | 任务不存在或不属于本应用 |
| JOB\_NOT\_CANCELABLE | 409 | 否 | 任务已开始打印或已结束 |
| BALANCE\_NOT\_ENOUGH | 402 | 否 | 可用余额不够本任务的预估费用，充值后再提交 |
| RATE\_LIMITED | 429 | 是 | 调用太频繁，按 `Retry-After` 等待 |
| INTERNAL\_ERROR | 500 | 是 | 平台内部错误，带上 `request_id` 联系我们 |

**任务失败原因**（只出现在任务对象的 `error_code` 里，由共享端报告）

| 错误码 | 说明 |
| --- | --- |
| PRINTER\_OUT\_OF\_PAPER | 缺纸 |
| PRINTER\_PAPER\_JAM | 卡纸 |
| PRINTER\_OUT\_OF\_TONER | 缺墨或缺粉 |
| PRINTER\_DOOR\_OPEN | 盖板打开 |
| PRINTER\_UNAVAILABLE | 打印机断开、关机或驱动不可用 |
| PRINT\_SPOOL\_FAILED | 系统打印队列拒绝了任务 |
| FILE\_TRANSFER\_FAILED | 共享端下载文件失败 |
| HOST\_TIMEOUT | 共享端取走任务后一直没有回报结果，重发 2 次仍然没有（见 13.3） |

## 13. 共享端协议

共享端（XT远程打印，Windows 10/11 版和 Win7 版）升级后增加「登录平台账号」，用下面的接口接收云端任务。基础地址 `https://zero.kj1001.top/api/print-host/v1`，响应外层格式和开放接口相同。登录后的请求带 `Authorization: Bearer <host_token>`。这组接口只给共享端用，不对外公开。

**共享端的改动**

- 设置页增加「云打印」：登录/退出平台账号，每台共享打印机增加「允许云打印」开关和显示名。
- 后台服务常驻一个长轮询循环，程序窗口关掉也能收任务。
- 打印用已有的 PDF 打印功能（`/v1/print-pdf` 同一套代码）；图片先转成单页 PDF。
- 本机局域网和 ZeroTier 直连打印保持不变。

### 13.1 登录

`POST /api/print-host/v1/login`

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| email | string | 是 | 平台账号邮箱 |
| password | string | 是 | 密码 |
| device\_id | string | 是 | 本机唯一标识，安装时生成并保存，32 位十六进制 |
| device\_name | string | 是 | 电脑名 |
| os | string | 是 | 如 `windows-10`、`windows-7` |
| version | string | 是 | 共享端版本号 |

返回 `data`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| host\_id | string | 共享端 ID；同一 `device_id` 重新登录保持不变 |
| host\_token | string | 共享端令牌，64 位，长期有效直到退出或在平台上解绑 |
| account\_name | string | 登录的账号名，用于在设置页显示 |

同一 `device_id` 换账号登录时，旧账号下的这台共享端和打印机解绑，排队中的任务变成 `failed`（`PRINTER_UNAVAILABLE`）。

### 13.2 心跳

`POST /api/print-host/v1/heartbeat`，每 30 秒一次，打印机列表或状态变化时立即发一次。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| version | string | 是 | 共享端版本号 |
| printers | object\[\] | 是 | 本机允许云打印的打印机，字段见下表；不在列表里的视为已取消云打印 |
| busy | integer | 是 | 正在处理的云端任务数 |

`printers` 每项：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| local\_name | string | Windows 里的打印机名，本机唯一，平台用它对应 `printer_id` |
| display\_name | string | 显示名 |
| model | string | 驱动名 |
| status | string | `ready` · `printing` · `error` |
| status\_reason | string | `error` 时的原因码，取值同第 12 节「任务失败原因」 |
| capabilities | object | 同 7.1 的 `capabilities`，由驱动读出 |

返回 `data`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| printers | object\[\] | `[{ "local_name": "HP M1136", "printer_id": "prt_5k2j8d0a1m3n" }]`，平台分配的 ID |
| canceled\_jobs | string\[\] | 已被取消、共享端应放弃的任务 ID（已取走但未开始打印的） |
| heartbeat\_interval | integer | 下次心跳间隔秒数，默认 30 |
| latest\_version | string | 最新共享端版本，用于提示升级 |

### 13.3 拉取任务（长轮询）

`GET /api/print-host/v1/jobs/next?wait=25`

- `wait`：最多等多少秒，1–25。有任务立即返回，没有就等到超时返回空。
- 共享端收到空结果后立即再发下一个；网络出错时等 5 秒再试，最长退避到 60 秒。
- 同一台打印机同一时间只下发一个任务，上一个结束前不下发下一个。

返回 `data`：没有任务时为 `{ "job": null }`；有任务时：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| job.job\_id | string | 任务 ID |
| job.printer\_id | string | 打印机 ID |
| job.local\_name | string | 本机打印机名 |
| job.title | string | 打印队列里显示的文档名，即文件名 |
| job.file.url | string | 文件下载地址，带签名，10 分钟内有效 |
| job.file.mime\_type | string | 文件类型 |
| job.file.size | integer | 字节数 |
| job.file.sha256 | string | 下载后必须校验，不一致按 `FILE_TRANSFER_FAILED` 回报 |
| job.options | object | 打印参数，同 9.3，已补齐默认值 |
| job.created\_at | string | 提交时间 |

平台把任务交出去时状态即变为 `dispatched`。共享端 5 分钟内没回报 `printing` 或结果，任务回到 `queued` 重新下发，最多重发 2 次；之后仍没回报则失败（`HOST_TIMEOUT`）。

### 13.4 回报任务状态

`POST /api/print-host/v1/jobs/{job_id}/status`

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| status | string | 是 | `printing` 已交给系统打印队列 · `completed` 打完 · `failed` 失败 |
| pages\_printed | integer | `completed`/`failed` 时必填 | 实际打出的页面数（含份数）；读不到时 `completed` 填预估值、`failed` 填 0 |
| spool\_job\_id | integer | 否 | Windows 打印队列里的任务号，便于排查 |
| error\_code | string | `failed` 时必填 | 取值见第 12 节「任务失败原因」 |
| error\_message | string | 否 | 补充说明 |

状态只能往前走：`dispatched → printing → completed/failed`，也可以跳过 `printing` 直接报结果。重复回报同一个结果返回成功，不重复计费。共享端断网时把未送达的回报存在本地，恢复后补发。

### 13.5 下载文件

`GET` 13.3 给出的 `job.file.url`，需要同时带 `Authorization: Bearer <host_token>`；只有拿到这个任务的共享端能下载。支持 `Range` 断点续传。

### 13.6 退出

`POST /api/print-host/v1/logout`，作废 `host_token`，这台共享端下的打印机从账号里移除，排队中的任务变成 `failed`（`PRINTER_UNAVAILABLE`）。平台网页上解绑共享端效果相同。

## 14. 数据表设计

新增 8 张表，都是 InnoDB、utf8mb4，由 `Schema::ensure` 自动创建。金额统一用整数存，单位 0.0001 元（下表记为「万分元」）。只列出关键字段和索引。

| 表 | 字段 | 索引 |
| --- | --- | --- |
| `open_apps` 应用 | id、app\_id、user\_id、name、secret\_hash、webhook\_url、webhook\_secret、webhook\_events（JSON）、ip\_whitelist（JSON）、status（active/disabled）、failed\_logins、locked\_until、created\_at、updated\_at | app\_id 唯一；user\_id |
| `open_tokens` 访问令牌 | id、app\_id、token\_hash、expires\_at、revoked\_at、created\_at | token\_hash 唯一；app\_id |
| `print_hosts` 共享端 | id、host\_id、user\_id、device\_id、device\_name、os、version、token\_hash、last\_seen\_at、last\_ip、revoked\_at、created\_at | host\_id 唯一；device\_id 唯一；token\_hash 唯一；user\_id |
| `print_printers` 打印机 | id、printer\_id、host\_id、user\_id、local\_name、display\_name、model、status、status\_reason、capabilities（JSON）、enabled、created\_at、updated\_at | printer\_id 唯一；(host\_id, local\_name) 唯一；user\_id |
| `print_files` 文件 | id、file\_id、app\_id、user\_id、name、source、source\_url、mime\_type、size、sha256、storage\_path、status、page\_count、page\_size、error\_code、error\_message、expires\_at、deleted\_at、created\_at | file\_id 唯一；app\_id；expires\_at |
| `print_jobs` 打印任务 | id、job\_id、app\_id、user\_id、printer\_id、file\_id、status、options（JSON）、pages\_estimated、pages\_printed、fee\_units（万分元）、client\_ref、idempotency\_key、callback\_url、keep\_file、dispatch\_count、spool\_job\_id、error\_code、error\_message、created\_at、dispatched\_at、started\_at、finished\_at | job\_id 唯一；(app\_id, idempotency\_key) 唯一；(printer\_id, status, id)；(app\_id, created\_at)；client\_ref |
| `print_billing` 计费明细 | id、record\_id、user\_id、app\_id、job\_id、pages、amount\_units（万分元）、settled\_at、settle\_tx\_id（对应 `transactions.id`）、created\_at | record\_id 唯一；job\_id 唯一；(user\_id, settled\_at) |
| `open_webhook_deliveries` 回调记录 | id、delivery\_id、app\_id、event、url、payload、attempts、next\_attempt\_at、last\_status\_code、last\_error、delivered\_at、created\_at | delivery\_id 唯一；(delivered\_at, next\_attempt\_at) |

另外在 `users` 上不加字段：未结算金额 = `print_billing` 里 `settled_at IS NULL` 的 `amount_units` 之和，按需计算。接口调用日志写到日志文件，不进数据库，保留 30 天。

**定时任务**（挂在现有的 `CronRunner`）

| 任务 | 频率 | 做什么 |
| --- | --- | --- |
| 回调推送 | 每分钟 | 发送到期的回调和重试 |
| 任务超时 | 每分钟 | `dispatched` 5 分钟没回报的重新排队或置为失败；`queued` 满 24 小时的置为 `expired` |
| 打印机离线 | 每分钟 | 共享端 90 秒没心跳的打印机标为离线并发 `printer.offline` |
| 文件清理 | 每小时 | 删除到期和已用完的文件 |
| 费用结算 | 每天 00:05，另在未结算满 1 元时触发 | 见第 3 节 |

## 15. 开发者平台、安全与开发计划

### 15.1 开发者平台页面

开发者平台在 `https://zero.kj1001.top/developer`，用平台账号登录，属于用户后台的一部分。

| 页面 | 内容 |
| --- | --- |
| 概览 | 余额、未结算金额、本月打印页数和费用、在线打印机数 |
| 应用 | 创建应用（每个账号最多 10 个）、查看 AppID、重置 AppSecret、设置回调地址和事件、IP 白名单、停用应用 |
| 打印机 | 本账号下的共享端和打印机、在线状态、队列长度；解绑共享端；修改显示名 |
| 打印任务 | 按应用、打印机、状态、日期查任务；查看失败原因；取消排队中的任务 |
| 回调记录 | 每次推送的请求体、对方返回的状态码、重试次数；手动重发 |
| 计费 | 计费明细和每天的结算记录；充值入口沿用现有的卡密充值 |
| 接口文档 | 本文档第 4–12 节的对外版本，加 PHP、Node.js、Python、Java 调用示例，和一篇「在小程序里接入打印」的教程（小程序 → 开发者自己的后端 → 我们的接口） |

### 15.2 限制与安全

- AppSecret、共享端令牌、访问令牌都只存 SHA-256 哈希，泄露数据库也拿不到原文。
- 应用只能看到和操作自己创建的文件和任务；同一账号下的其他应用也看不到。打印机在同一账号的应用之间共享。
- 文件存在站点目录以外，文件名用随机 ID，不能通过网址直接访问；只有拿到任务的共享端能下载。
- 按地址导入时，拒绝内网和本机地址（包括跳转后的地址），最多跟 3 次跳转，下载超过 50 MB 或 60 秒就断开。
- 上传的 PDF 只用来算页数和生成预览图，在限制了内存和时间的子进程里处理。
- 共享端只接收本账号的任务，下载后校验 SHA-256，只打印不执行；文件在打印完成后从本机删除。
- 开发者平台里重置 AppSecret、解绑共享端、停用应用都要再输一次登录密码。

### 15.3 开发计划

1. **共享端协议和任务队列**：第 13 节的接口、数据表、定时任务；共享端 Win10/11 版和 Win7 版加上登录和长轮询；先用平台网页上一个内部测试页上传文件、打印，把整条链路跑通。
2. **开放接口和计费**：第 4–11 节的接口、回调、结算。
3. **开发者平台和文档**：15.1 的页面、对外文档、示例代码。
4. **官方打印小程序**：小程序调用我们自己的后端，后端再调开放接口，和外部开发者的接入方式一致。

**待定事项**

- Word、Excel 是否在后续版本由平台转换；第一版只接受 PDF 和图片。
- 是否给开发者一台沙箱打印机（不出纸、不计费，只生成预览），方便没有打印机时调试。
- 授权使用别人账号下的打印机，放在哪个版本。
