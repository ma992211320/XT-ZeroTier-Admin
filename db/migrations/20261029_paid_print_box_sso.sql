-- 与收费打印服务端、用户端 1.1.2 同时上线，两端均已适配盒子自动登录。
UPDATE box_apps SET sso = 1, updated_at = NOW()
WHERE app_key IN ('printer-paid', 'printer-paid-client');
