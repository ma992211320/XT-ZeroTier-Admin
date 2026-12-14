# ZeroTier Web管理平台部署文档

## 系统要求
- PHP 8.2+
- MySQL 5.7+
- Web服务器（Apache或Nginx）
- Composer

## 部署步骤

### 1. 克隆代码
```bash
git clone <repository-url> /path/to/project
cd /path/to/project
```

### 2. 安装依赖
```bash
composer install
```

### 3. 配置数据库

创建 MySQL 数据库，将 `db/config.example.php` 复制为 `db/config.php`，配置数据库连接。首次部署时，在开放网站访问前从项目根目录运行以下 Bash 命令。使用能接收邮件的管理员邮箱，密码长度为 8 至 72 字节。

```bash
(
    IFS= read -r -p '管理员邮箱：' XT_INITIAL_ADMIN_EMAIL
    IFS= read -r -s -p '管理员密码：' XT_INITIAL_ADMIN_PASSWORD
    echo
    export XT_INITIAL_ADMIN_EMAIL XT_INITIAL_ADMIN_PASSWORD
    php db/import.php
)
```

使用刚才输入的邮箱和密码登录。初始化脚本只在用户表为空时创建管理员。重复运行时会保留已有账号和密码。单独导入 `db/init.sql` 只创建基础表和初始套餐，仍需运行上述命令创建首个管理员。

### 4. 配置应用
- 为 PHP-FPM 配置环境变量 `XT_PROTECTED_ACCOUNT_EMAIL`，值为本部署需要保护的管理员邮箱，由部署者在服务器本地设置。配置缺失或格式错误时，后台会阻止删除任何用户。
- 编辑 `config/app.php` 文件，设置ZeroTier API密钥
```php
'zeroTier' => [
    'apiUrl' => 'https://my.zerotier.com/api/v1',
    'apiKey' => 'your-api-key-here'
]
```

### 5. 配置Web服务器

#### Apache配置
创建虚拟主机配置文件：
```apache
<VirtualHost *:80>
    ServerName example.com
    DocumentRoot /path/to/project
    
    <Directory /path/to/project>
        AllowOverride All
        Require all granted
    </Directory>
    
    ErrorLog ${APACHE_LOG_DIR}/error.log
    CustomLog ${APACHE_LOG_DIR}/access.log combined
</VirtualHost>
```

#### Nginx配置
创建站点配置文件：
```nginx
server {
    listen 80;
    server_name example.com;
    root /path/to/project;
    index index.php;
    
    location / {
        try_files $uri $uri/ /index.php?$query_string;
    }
    
    location ~ \.php$ {
        include snippets/fastcgi-php.conf;
        fastcgi_pass unix:/run/php/php8.2-fpm.sock;
    }
}
```

XT 项目管理的云端下载、预览和打包下载另需四个只内部可见的 location（`internal`，外部直接请求一律 404）：PHP 核完权限后用 `X-Accel-Redirect` 交过来，前三个由 nginx 从同地域 COS 内网读取并流式转发，最后一个发暂存目录里已经拼好的 zip。可参考仓库的 [Nginx 模板](../scripts/xt-pmscan-gateway/) 和 [网关环境变量示例](../scripts/xt-pmscan-gateway/environment.example)。使用当前地域的 COS 内网解析器和允许地址范围。宝塔可放在站点扩展目录 `/www/server/panel/vhost/nginx/extension/<站点>/`，改完 `nginx -t` 通过再 `nginx -s reload`：

- `pmcloud.conf` → `/_pmcloud_cos/`：下载，直连 COS
- `pmcloud-inline.conf` → `/_pmcloud_inl/`：网页端在线预览，直连 COS，把 `Content-Disposition` 改写成 `inline`
- `pmscan.conf` → `/_pmscan_cos/`：桌面端取扫描共享，经 xt-pmscan 网关（`/run/xt-pmscan/gateway.sock`，单元 `xt-pmscan-gateway.service`）
- `pmcloud-zip.conf` → `/_pmcloud_zip/`：网页端末端文件夹打包下载。PHP 先从 COS 内网取文件拼成 zip 放进 `/data/xt-runtime/pmcloud-zip/`（`www:www`，0700，数据盘、站点目录之外），再交到这里由 nginx 发送。用 `^~` 前缀匹配，不受按后缀封 `.zip` 的规则影响

三个 location 都要带 `add_header X-Content-Type-Options nosniff always;`；并且 location 里一旦有 `add_header` 就不再继承 server 级的 `add_header`，HSTS 要在这里再写一遍。直连 COS 的两个还要显式 `proxy_set_header Range $http_range;`，否则 Range 到不了 COS，断点续传和视频拖动进度条都不生效。

### 6. 启动服务
- 重启Web服务器
- 访问系统：http://example.com

## 注意事项
- 确保PHP 8.2+已安装
- 确保MySQL数据库可访问
- 确保ZeroTier API密钥正确配置
- 确保Web服务器有正确的文件权限

### 线上改代码的规矩（2026-12-03 的教训）

站点目录就是线上目录，PHP 文件一存就生效（opcache 3 秒内刷新；储存端、用户端、后台共用同一批服务文件）。在这个目录里干活要守三条：

1. **别让线上的 PHP 文件处在语法错误的状态，一秒钟都不要。** 2026-12-03 有一个服务文件带着语法错误存了上去，约一分钟后才改好：这期间所有加载它的接口都返回 500——储存端的扫描同步、用户端的「云端」、后台的「项目云端」，进行中的首次同步可能需要重新登记已经上传的记录。做法：先复制到临时文件（站点目录之外）改，`php -n -l` 通过，再 `cp` 到同目录的临时名、`mv` 覆盖（同目录的 `mv` 是原子的）。视图文件也一样。
2. **改了带建表语句的文件，过几秒要确认表真的建出来了。** `Schema::once()` 按文件内容算指纹决定跑不跑，而 opcache 里可能还是旧代码：一个请求在新文件存下后的 3 秒内进来，读到的是新指纹、执行的是旧代码，然后把新指纹存进 `settings`——以后就再也不会跑建表了（2026-12-03 的 `pm_cloud_dir_stats` 就是这样，到下一次改文件之前都不会自己建出来）。没建出来就在命令行里跑一遍 `new \App\Services\ProjectCloudService(\Connection::getInstance())`（命令行每次都用当前的代码），再看 `SHOW TABLES LIKE '…'`。
3. **客户首次同步期间，别在会锁 `pm_scan_entries`、`pm_cloud_files` 的语句里停留。** `INSERT … SELECT … FROM` 这两张表、或者带着 `FOR UPDATE` 的长事务，会让储存端的写入等锁超时（50 秒），这一轮同步作废，约 10 分钟后才重来。要统计就流着读普通 `SELECT`，在 PHP 里汇总（见 `xt-projects-cloud-design.md` 第 23.4 节）。

排查用的事实：储存端的同步请求在 `/www/wwwlogs/<站点>.log` 里（`/api/desktop/software/pmcloud/scan/*`），正常时每分钟有几百个 `scan/init`；PHP 的语法错误和警告在同目录的 `.error.log` 里，程序的错误在 `logs/<日期>.log` 里。

后台「云端文件」不用改 nginx：下载、查看、领取压缩包走已有的 `/_pmcloud_cos/`、`/_pmcloud_inl/`、`/_pmcloud_zip/` 三个 location；对账结果存在 `logs/cloud-reconcile/`。
