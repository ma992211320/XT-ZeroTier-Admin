-- 子管理员自建节点商品：platform_products.owner_user_id 指向子管理员 users.id

ALTER TABLE `platform_products`
  ADD COLUMN `owner_user_id` INT(11) DEFAULT NULL COMMENT '子管理员创建的节点商品所有者' AFTER `network_id`;
