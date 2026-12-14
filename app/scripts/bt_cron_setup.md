# 宝塔定时任务配置说明

## 功能说明
此脚本用于检查 ZeroTier 网络是否到期，并自动断开过期的网络连接。

## 脚本路径
`/www/wwwroot/xt.example.test/app/scripts/check_expired_networks.php`

## 配置步骤

1. **登录宝塔面板**
   - 打开浏览器，访问宝塔面板地址
   - 输入用户名和密码登录

2. **进入定时任务管理**
   - 在左侧菜单中找到 "计划任务"
   - 点击进入计划任务管理页面

3. **添加定时任务**
   - 点击 "添加任务" 按钮
   - 选择任务类型："Shell 脚本"
   - 输入任务名称："检查过期 ZeroTier 网络"
   - 输入执行周期：
     - 推荐设置为每小时执行一次
     - 分钟：0
     - 小时：*
     - 日：*
     - 月：*
     - 周：*
   - 输入脚本内容：
     ```bash
     cd /www/wwwroot/xt.example.test && php app/scripts/check_expired_networks.php
     ```
   - 点击 "保存" 按钮

4. **验证任务**
   - 在计划任务列表中找到刚添加的任务
   - 点击 "执行" 按钮手动执行一次
   - 检查执行结果，确保脚本正常运行

## 日志文件
- 执行日志：`/www/wwwroot/xt.example.test/logs/expired_networks.log`
- 错误日志：`/www/wwwroot/xt.example.test/logs/expired_networks_error.log`

## 注意事项
- 确保 PHP 环境已正确配置
- 确保脚本有执行权限
- 定期检查日志文件，确保脚本正常运行
- 如需调整执行频率，可根据实际需求修改定时任务的执行周期