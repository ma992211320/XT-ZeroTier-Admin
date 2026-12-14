# 桌面 JSON API

储存端（及预留的用户端）用 Bearer 令牌调用本站，不走 Session / CSRF。
基址默认 `https://zero.kj1001.top`，路径前缀 `/api/desktop/`。

## 约定

成功：`{ "ok": true, "data": { ... } }`  
失败：`{ "ok": false, "code": "BALANCE_INSUFFICIENT", "message": "...", "data": { ... } }`

鉴权：`Authorization: Bearer <token>`。

错误码：`INVALID_INPUT` `BAD_CREDENTIALS` `LOGIN_LOCKED`（`data.retry_after` 秒）`EMAIL_TAKEN` `INVITE_INVALID` `TOKEN_INVALID`（401）`ROLE_NOT_ALLOWED` `PRODUCT_UNAVAILABLE` `BALANCE_INSUFFICIENT`（`balance`/`price`）`NETWORK_NAME_TAKEN` `ZT_ADDRESS_TAKEN` `NETWORK_NOT_OWNED` `NETWORK_INACTIVE` `SEAT_LIMIT` `DUPLICATE_REQUEST` `LICENSE_REQUIRED` `LICENSE_BOUND`（409）`LICENSE_EXPIRED` `LICENSE_DISABLED` `RATE_LIMITED`（429）。

密码处理与网页登录一致（含 `Security::sanitize`）。桌面注册不收 ZeroTier ID，`users.zerotier_id` 写 NULL。`account_type` 为 `personal` 或 `company`（省略按个人）；公司须带 `company_name`（2～80 字）。`GET /me` 含 `account_type`、`company_name`。

## 接口

| 方法 | 路径 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| POST | `/login` | 否 | email, password, device_name, product(storaged/client) |
| POST | `/register-code` | 否 | email, verification_token?；发送验证码并返回绑定令牌 |
| POST | `/register` | 否 | username（姓名，2～32 字）, email, password, confirm_password, email_code, verification_token, account_type?, company_name?, invite_ref?, device_name, product |
| GET | `/me` | 是 | 当前用户（含余额、account_type、company_name、zerotier_id、zerotier_ids） |
| POST | `/session/zerotier` | 是 | 当前桌面会话上报本机节点地址（10 位）与已加入网络 ID（16 位，数组或逗号串）；有值才覆盖，不改账号资料 |
| POST | `/logout` | 是 | 吊销当前令牌 |
| POST | `/web-ticket` | 是 | 签发 90 秒一次性网页登录票（只存 sha256，再用即废） |
| GET | `/products` | 是 | 仅网络套餐；每条含 `tiers[]`（id/seats/price），`price` 为最低档 |
| POST | `/networks/check-name` | 是 | product_id, network_name |
| POST | `/purchase` | 是 | 仅开通网络；client_request_id(UUID), product_id, network_name, tier_id?；多档必须传 tier_id；忽略任何 CIDR |
| GET | `/networks` | 是 | 我开通的网络 |
| POST | `/nodes/bind` | 是 | address(10 位)。追加绑定，可多枚；被他人占用 409 |
| POST | `/nodes/unbind` | 是 | address(10 位)。解绑本账号下的一枚 |
| POST | `/networks/{nwid}/authorize-self` | 是 | 仅网主；address, member_name |
| GET | `/software/license` | 是 | 储存端授权：是否已买、是否已绑、今日对码、到期 |
| POST | `/software/activate` | 是 | 绑定 install_id + machine_name；已绑其他机器 409；返回续票令牌（只此一次）和 24 小时票 |
| POST | `/software/ticket` | 续票令牌 | body：install_id、refresh_token。不依赖用户登录。返回新 24 小时票和今日对码 |
| POST | `/software/acl-sync` | 续票令牌 | 储存端上报共享/设备快照，回执已执行指令，返回 pending 授权指令 |
| POST | `/software/unbind` | 是 | 解绑本机，购买有效期保留 |
| POST | `/software/identity` | 是 | 用户端身份票。body：install_id（目标储存端）。返回 `ticket{install_id,account_id,name,exp,server_time,signature}`，24 小时有效 |

`POST /software/identity` 用许可票同一把私钥签名，原文为 `xt-identity|install_id|account_id|base64(name)|exp|server_time`。储存端用许可票里的公钥验签，只有验过的账号才用于网盘、成员和任务。目标储存端必须已激活且授权有效，否则 404 / 403。

`POST /software/acl-sync` 用与续票相同的 `install_id` + `refresh_token`。body 另含 `shares[]`、`devices[]`（观测快照）、`applied_command_ids[]`、`rejected[]`（`{id,reason}`）。成功返回 `{ acl_synced_at, commands[] }`，`commands` 为待执行的 `approve` / `set_perms` / `revoke`。快照只更新观测列，不会覆盖未 ack 的指令。储存端 1.0.51 起每 15 秒及本地变更后同步。机主在 `/user/storaged-members` 操作；最高管理后台 `/admin/storaged-members` 共用队列。

`GET /products` 仍只返回 `network` 商品。储存端使用权只在网站商城购买。新储存端（1.0.29+）必须登录、激活；之后服务自动续票并对码（24 小时票 + 2 小时宽限），不必手抄。未升级的旧储存端不验票。用户端不锁。

票字段：`install_id`、`user_id`、`exp`、`server_time`、`daily_code`、`signature`、`public_key`。签名原文为 `install_id|user_id|exp|server_time|daily_code`，RSA-SHA256。票有效 24 小时，另有 2 小时宽限。续票令牌只存哈希。私钥只在服务器 `settings`，不进接口回包。

购买走用户余额。`client_request_id` 幂等：重复提交返回原订单（`DUPLICATE_REQUEST` 或客户端按原结果继续）。开通后平台按档位自动配 IPv4 池和路由：授权 ≤254 时池子 254 个地址；超过则池子 = 授权数 × 2。该网 `seat_limit` 即所选档位；满员授权返回 `SEAT_LIMIT`。买家不能自选网段。

令牌存 `desktop_tokens`（只存 sha256），90 天绝对过期，使用时滑动续 30 天。网页「个人信息」可查看并注销桌面设备。

`POST /web-ticket` 返回 `{ ticket, expires_in, path }`。桌面打开 `https://站点{path}`，网站 `GET /sso/web` 核销后写入网页 Session。库表 `desktop_web_tickets` 只存哈希；签发新票会作废该用户未用旧票；用过或超过 90 秒即失效。

更新清单 `GET /api/projects/latest` 在原有 storage/client 之外附带 `zerotier`（MSI 地址与 sha256），供储存端服务静默安装。

## 账号姓名与 ZeroTier 绑定

用户端注册填写的 `username` 是姓名。登录后用户端调用 `POST /nodes/bind` 把本机 10 位节点地址追加到账号，一账号可绑多枚；`POST /nodes/unbind` 解绑其中一枚。`GET /me` 的 `zerotier_ids` 是全部已绑地址，`zerotier_id` 仍是主地址（兼容旧页）。

储存端显示人名时：用户端连上后会 `POST /api/profile` 上报姓名；同时 `GET /api/networks/{nwid}/ip-names` 对已绑节点优先用账号姓名，没有绑定再回落网络备注。该接口的路径、令牌和 `{ success, ip_names }` 字段不变，现有修复工具 / 协助端不用升级。

**不要**在 `/admin/assist-tokens` 为这件事加权限。协助令牌只发「一网一令」，给协助端/储存端拉 IP→名称；账号绑定和解绑走桌面登录 Bearer，和协助令牌无关。

注册现要求邮箱验证码，规则见 [注册邮箱验证码](registration-email.md)。未传验证令牌的旧客户端会收到 `EMAIL_VERIFICATION_REQUIRED`，请引导用户在网站注册后回客户端登录。
