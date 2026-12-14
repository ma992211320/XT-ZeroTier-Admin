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

### 6. 启动服务
- 重启Web服务器
- 访问系统：http://example.com

## 注意事项
- 确保PHP 8.2+已安装
- 确保MySQL数据库可访问
- 确保ZeroTier API密钥正确配置
- 确保Web服务器有正确的文件权限
