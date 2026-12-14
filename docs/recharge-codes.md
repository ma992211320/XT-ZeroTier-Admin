# 充值卡密

最高管理员按面额批量生成一次性卡密，导入发卡网售卖。用户登录后在网页兑换，余额立即到账。不绑邮箱，无有效期。

未使用的卡密在库中同时保存哈希与明文，后台可再次复制。兑换或作废后清空明文。日志与流水不写明文。

## 使用

- 后台「业务管理 → 充值卡密」：填面额、张数（1～50）、可选备注。生成后可复制，之后仍可在列表里复制未使用的码。
- 早期只存哈希、没有明文的未使用卡密：点「补出缺失明文」换发新码后再复制（旧码作废，须尚未导入发卡网）。
- 未使用的码可作废；已兑换的不能改、不能退余额（退款走后台给用户充值）。
- 用户「账户 → 卡密充值」粘贴卡密兑换。管理员不能兑自己的码，请在用户管理里给指定账号充值。
- 流水类型为充值，说明为「卡密充值 #编号」。

## 行为与限制

- 每张独立、一次性；生成几张就能兑几次。
- 失败约 10 分钟内 5 次后锁定约 15 分钟，对外统一「无效或已使用」或「尝试次数过多」。
- 本期不做发卡网取卡接口、桌面端兑换。

## 表结构

首次打开上述页面时由 `Schema::ensure` 创建 `recharge_codes`，并补 `code_plain` 列。若自动建表失败，可在库中执行：

```sql
CREATE TABLE IF NOT EXISTS `recharge_codes` (
  `id` INT(11) NOT NULL AUTO_INCREMENT,
  `code_hash` CHAR(64) NOT NULL,
  `code_plain` VARCHAR(48) DEFAULT NULL,
  `amount` DECIMAL(10,2) NOT NULL,
  `status` ENUM('unused','used','revoked') NOT NULL DEFAULT 'unused',
  `batch_id` CHAR(16) NOT NULL,
  `note` VARCHAR(80) NOT NULL DEFAULT '',
  `created_by` INT(11) DEFAULT NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `used_by` INT(11) DEFAULT NULL,
  `used_at` DATETIME DEFAULT NULL,
  `revoked_at` DATETIME DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code_hash` (`code_hash`),
  KEY `idx_batch_id` (`batch_id`),
  KEY `idx_status` (`status`),
  KEY `idx_used_by` (`used_by`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

已有表缺列时：

```sql
ALTER TABLE `recharge_codes`
  ADD COLUMN `code_plain` VARCHAR(48) DEFAULT NULL COMMENT '未使用时供后台再复制，兑后清空';
```

## 验收

1. 后台生成 2 张，离开再进仍能复制未使用明文。
2. 用户兑 1 张，余额与订单流水正确；同码再兑失败；该行不再显示明文。
3. 未用码可作废，作废后不能兑、明文清空。
4. 无明文的未使用码点「补出」后出现新码，旧码不能兑。
5. 连续乱猜触发限速。
6. 未登录访问兑换页跳转登录；管理员打开兑换页转到后台卡密页。
