# 计划任务

站点拦截 `/app/scripts/`，不要再用设置页里的旧脚本 URL（会 404）。

正确入口：`GET /cron/run`（系统设置里可复制，带密钥）。

宝塔「访问 URL」建议两条：

1. 每 5 分钟：`/cron/run?job=frequent&token=...`  
   商城节点补授权；未配置企业微信时通知段会跳过。
2. 每小时：`/cron/run?job=hourly&token=...`  
   单节点到期取消授权；整网到期停权，宽限 7 天未续费则注销。

本机已按上述方式写入宝塔。旧的 `/app/scripts/check_authorization_expiry.php` 和每分钟 `/admin/cron-notification` 应停用。

## 品茗协助端客户到期

`frequent` 已包含客户设备到期撤权。需要按分钟处理时，在“品茗激活授权”页面复制专用 `job=assist` URL，新增每分钟访问任务。它只撤销客户激活记录授予的节点，员工设备、原手动授权不在其处理范围。控制器不可用会重试；现有每 5 分钟的任务只能提供相应周期的到期检查。
