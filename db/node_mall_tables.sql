-- 创建节点商城配置表
CREATE TABLE IF NOT EXISTS `node_mall_config` (
  `id` INT(11) NOT NULL AUTO_INCREMENT,
  `user_id` INT(11) NOT NULL,
  `is_enabled` TINYINT(1) NOT NULL DEFAULT 0,
  `mall_link` VARCHAR(255) NULL,
  `node_name` VARCHAR(100) NULL,
  `node_network_id` VARCHAR(50) NULL,
  `total_nodes` INT(11) NOT NULL DEFAULT 0,
  `node_price` DECIMAL(10,2) NOT NULL DEFAULT 0.00,
  `price_unit` VARCHAR(20) NOT NULL DEFAULT '元/月',
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 创建站内通知表
CREATE TABLE IF NOT EXISTS `notifications` (
  `id` INT(11) NOT NULL AUTO_INCREMENT,
  `user_id` INT(11) NOT NULL,
  `type` ENUM('recharge', 'purchase', 'authorization', 'system') NOT NULL,
  `message` TEXT NOT NULL,
  `is_read` TINYINT(1) NOT NULL DEFAULT 0,
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  FOREIGN KEY (`user_id`) REFERENCES `users`(`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;