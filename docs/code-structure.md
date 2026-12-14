# 代码结构与约定

服务端（PHP）的代码按**工具/业务**分目录，不再按技术层平铺。客户端源码目录没有变化。

## 目录

```
routes/web.php              路由入口：合并各模块的路由表并分发。新增页面不改这个文件
app/
  modules/<模块>/            一个工具或一块业务的服务端代码
    routes.php              该模块的路由表
    controllers/            控制器
    services/ helpers/      业务逻辑和辅助类
    views/admin/            后台页面
    views/user/             登录用户的页面
    views/home/             官网公开页
    views/auth/             登录、注册、找回密码
  common/                   各模块共用、没有业务归属的基础代码：安全、缓存、表结构、ZeroTier 接口、邮件、中间件
  cache/                    文件缓存（运行时）
  cron/ scripts/            定时任务入口。计划任务和 systemd 按固定路径调用，不要移动
tests/<模块>/                测试目录名与模块同名
```

## 模块

| 模块 | 负责的内容 |
|---|---|
| `account` | 注册、登录、找回密码、后台账号、子管理员、用户中心（仪表盘、团队、我的设备） |
| `admin` | 后台框架：仪表盘、全局设置、搜索、后台布局 |
| `network` | ZeroTier 网络：建网、授权、IP 池、网页控制台 |
| `server` | 服务器与控制器节点：接入、指标、中继 |
| `router` | QWRT 路由器插件 |
| `mesh` | XT 组网助手 |
| `box` | XT 盒子与软件中心 |
| `projects` | XT 项目管理：储存端、用户端、项目云；网站用户中心的「云端文件」只读浏览页（`ProjectCloudWebController`、`views/user/cloud_files.php`，前端 `public/js/cloud-files.js` + `design-system/cloud-files.css`） |
| `usb` | USB 锁远程 |
| `monitor` | XT 监控助手 |
| `exit` | 出口与分流：出口订阅、clashctl、出口流量；`agents/` 是下发给服务器的脚本 |
| `print` | 远程打印计费 |
| `membership` | 会员与网络锁：充值卡密、授权租期 |
| `mall` | 平台商城与订单 |
| `assist` | 品茗远程协助：激活、下载与更新 |
| `remote` | XT 远程：设备登记（受环境变量开关控制） |
| `desktop` | 桌面端公共接口：登录、注册码、会话票 |
| `site` | 官网公开页、下载中心、安装包下发 |
| `cron` | 定时任务入口 `/cron/run` |

## 新增代码放哪里

- 属于某个工具或业务，放进该模块；多个模块共用且没有业务归属，放进 `app/common/`。
- 引用别的模块的文件写完整路径：`require_once APP_DIR . '/modules/network/services/NetworkProvisionService.php';`。同一目录内可以用 `__DIR__` 相对路径。
- 页面视图按**访问位置**放进对应的 `views/` 子目录。布局文件在所属模块里：后台布局在 `admin`，用户中心布局在 `account`，官网布局在 `site`。
- 测试放进 `tests/<模块>/`，文件名以 `_test.php`、`_test.py` 或 `_test.js` 结尾。

## 后台写法约定

1. 后台页面和后台接口写在**独立的控制器**里，类名以 `AdminController` 结尾，放进业务所属模块的 `controllers/`。不要把后台动作加进面向用户或公开接口的控制器。
2. 路由写在该模块的 `routes.php` 里，直接指向控制器方法，不加转发层；URL 以 `/admin/` 开头，并写明 `'middleware' => 'admin'`。
3. 一个控制器只服务一种访问级别（管理员 / 登录用户 / 公开 / 设备接口）。同一块业务要给不同访问级别用，就拆成不同的控制器。
4. 登录检查靠路由中间件：`admin` 只允许管理员，`auth` 要求已登录，`subadmin` 允许管理员和子管理员。路由没写中间件就是公开接口，控制器里必须自己校验调用方（设备令牌、签名等）。
5. 模块路由文件在顶层执行，可以按条件追加路由；它返回的数组由 `routes/web.php` 合并，先匹配到的生效，所以不要新增与现有路由能匹配同一个请求的路径。
6. 改过路由后运行 `php -n tests/common/route_table_test.php`，它会检查每条路由的控制器和方法是否存在、有没有互相重叠的路由。

## 还没有做的

- 6 个控制器仍同时包含后台和用户/公开动作：`RouterController`、`PrintBillingController`、`MembershipController`、`NetworkExitController`、`AssistAccessController`、`ServerClashctlController`。新代码按上面的约定写，这些旧的没有拆。
- `Service` 和 `Helper` 的命名界限、没有 model 层，这两点没有改动。
- 桌面端、路由器插件等客户端源码仍在仓库根目录下各自的目录里。

## 命令行运行 PHP

本机命令行带 `php.ini` 运行时，ionCube 与 opcache 同时加载会导致进程崩溃。命令行检查和运行测试请加 `-n`（例如 `php -n -l file.php`），或加 `-d opcache.enable_cli=0`。
