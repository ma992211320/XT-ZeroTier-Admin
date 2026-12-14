-- 用户层级与网络生命周期字段
-- 执行一次即可，代码中 Schema::ensure 也会自动尝试添加

ALTER TABLE `users` ADD COLUMN `parent_id` INT(11) DEFAULT NULL COMMENT '上级子管理员ID';
ALTER TABLE `users` ADD COLUMN `invite_code` VARCHAR(32) DEFAULT NULL COMMENT '子管理员邀请码';
ALTER TABLE `users` ADD UNIQUE KEY `uk_invite_code` (`invite_code`);
ALTER TABLE `users` ADD KEY `idx_parent_id` (`parent_id`);

ALTER TABLE `networks` ADD COLUMN `lifecycle_status` VARCHAR(20) NOT NULL DEFAULT 'active' COMMENT 'active/expired/deleted';
ALTER TABLE `networks` ADD COLUMN `expired_at` DATETIME DEFAULT NULL COMMENT '过期时间';
ALTER TABLE `networks` ADD COLUMN `grace_until` DATETIME DEFAULT NULL COMMENT '宽限期截止';
ALTER TABLE `networks` ADD COLUMN `deleted_at` DATETIME DEFAULT NULL COMMENT '注销时间';

ALTER TABLE `transactions` ADD COLUMN `operator_id` INT(11) DEFAULT NULL COMMENT '操作者用户ID';
