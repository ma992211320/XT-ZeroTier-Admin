# 路由器插件体积与内存优化验证

2026-10-25；正式版 1.1.2 已发布到公开更新源。本次未批量下发真实路由器升级；下列结果为发布前的本机模拟测量。

## 安装包与文件体积

| 项目 | 本次优化前 | 本次优化后 |
| --- | ---: | ---: |
| 1.1.2 IPK 安装包 | 41,404 字节，40.4 KiB | 42,756 字节，41.8 KiB |
| 插件文件逻辑总大小 | 131,156 字节，128.1 KiB | 135,555 字节，132.4 KiB |

体积由实际 IPK 和包内文件测量，不含 Python、ZeroTier、LuCI 等依赖，不含文件系统块开销、运行时缓存和 Python 自动生成的字节码。此前发布的 1.1.1 IPK 为 39,970 字节（39.0 KiB）。此次新增轻量状态模块与流式处理代码，安装包略有增加；归档使用 gzip 最高压缩级别，构建开销发生在发布端。

依赖的安装体积及 Python 代理、独立 ZeroTier 实例、dnsmasq、内核路由表的总内存，需要在目标 QWRT 软件源和设备上测量，不能用本机 Python 的 RSS 代替。

## 同机模拟结果

环境：x86_64、Python 3.10.12，每个场景运行 5 个独立进程，取中位数。网络请求和系统命令使用模拟结果；不连接网站、控制器或真实路由器。完整数值及源码 SHA-256 见 [JSON 记录](router-plugin-performance.json)。

| 场景 | 优化前 | 优化后 | 范围 |
| --- | ---: | ---: | --- |
| 状态查询进程 RSS | 18.8 MiB | 11.4 MiB | 仅 Python 查询进程，下降约 40% |
| 代理空闲初始化 RSS | 18.6 MiB | 18.0 MiB | 未登录、单轮空闲循环；不是完整业务常驻内存 |
| 模拟上传 5 MiB Base64 响应的临时分配峰值 | 10.0 MiB | 196.1 KiB | tracemalloc 测量新增 Python 分配，不含已存在的响应内容和系统网络缓冲 |
| 5 万条域名的 DNS 完整性检查临时分配峰值 | 6.56 MiB | 44.6 KiB | 不含检查前已加载的域名列表 |
| 健康防火墙配置的 UCI 读取命令数 | 21 | 1 | 保留逐字段校验与缺失规则修复 |

模拟不计真实网络时延、ZeroTier 内存、TLS 握手、dnsmasq 内存及完整工作负载。RSS 包含可共享页面，多个进程的 RSS 不宜直接相加。本结果不能视为目标路由器的内存承诺。

5 万条域名上限场景中，按行校验的本机计时约 52 ms，原先整块字符串比较约 36 ms；它以少量校验时间换取更低的瞬时内存。真实设备需结合实际列表和整轮同步时间评估。

## 实现与功能保持

- rpcd 的状态查询直接读取设备状态和板型快照，避免为每次页面轮询载入网络、升级和线程池代码。登录、配置、退出、同步和升级仍调用原来的受锁代理。
- 板型信息在成功读取后缓存在 `/tmp/kjrouter/board.json`，避免每次状态查询和同步重复启动 ubus；读取失败不会缓存错误，重启后自动重新读取。
- 同一进程的 HTTPS 请求复用只读 TLS 证书库，各请求仍单独创建处理器，保留证书和主机名验证、固定域名及禁止跳转。
- 升级归档模块和 TTYD 模块按需加载，后台线程池在首次实际任务时创建，连续 60 秒无任务时回收。需要时仍使用 4 路并发；终端的会话上限、缓冲上限和认证机制保持原样。
- 大后台响应使用固定 Content-Length 的标准 JSON 流，直接分段发送 Base64 内容，避免构造整份 JSON 字符串和字节副本；不使用 chunked 编码，不改变服务器 API。小请求与非 Base64 内容仍使用普通 JSON 编码。
- DNS 配置逐行比较与写入，批量路由逐行写入临时文件，更新包 SHA-256 按 64 KiB 分块计算。原有单次请求 1 MiB、响应 4 MiB 和更新包 8 MiB 上限保持不变。
- 防火墙一次读取当前 UCI 快照后检查全部必要字段；解析失败不会继续修改配置。原有防火墙修复和旧接口迁移仍执行，同轮同步不重复扫描旧接口。
- 紧凑 JSON 减少状态快照和请求体积。没有缩减网络数量、分流列表数量、TTL、授权检查、回滚保护或远程终端功能。

## 复测与发布

测量脚本只使用临时文件与模拟调用：

```sh
python3 scripts/router-memory-benchmark.py router-plugin/root/usr/lib/kjrouter status
python3 scripts/router-memory-benchmark.py router-plugin/root/usr/lib/kjrouter idle
python3 scripts/router-memory-benchmark.py router-plugin/root/usr/lib/kjrouter upload
python3 scripts/router-memory-benchmark.py router-plugin/root/usr/lib/kjrouter dns
python3 scripts/router-memory-benchmark.py router-plugin/root/usr/lib/kjrouter firewall
```

当前会话的优化前快照保存在 `/tmp/kjrouter-perf-before/router-plugin/root/usr/lib/kjrouter`，可作为脚本的第一个参数对照复测。该路径为临时审查材料，长期记录以 JSON 中的源码校验值为准。

```sh
python3 router-plugin/build.py --output-dir /tmp/kjrouter-release-1.1.2
KJROUTER_TEST_FEED=/tmp/kjrouter-release-1.1.2 python3 tests/router/router_agent_test.py
python3 tests/router/router_websocket_test.py
KJROUTER_TEST_FEED=/tmp/kjrouter-release-1.1.2 python3 tests/router/router_feed_test.py
```

发布前仍需在目标 QWRT 上测量正常连接、打开远程后台、TTYD 和大响应并发时的代理与 ZeroTier RSS/PSS，并检查真实 DNS、跨网段访问和在线升级。当前包通过构建、模拟功能与签名验证，不代表完成真机验收。
