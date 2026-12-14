# ZeroTier 网络管理平台 - 数据库结构文档

> 数据库名: 43_136_78_238_88
> 生成时间: 2026-03-16

---

## 一、用户相关表

### 1. users (用户表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 用户ID（主键） |
| username | varchar(50) | NO | | 用户名 |
| email | varchar(100) | NO | | 邮箱（唯一） |
| password | varchar(255) | NO | | 密码哈希 |
| wechat_openid | varchar(100) | YES | NULL | 微信OpenID（唯一） |
| wechat_unionid | varchar(100) | YES | NULL | 微信UnionID（唯一） |
| access_token | varchar(255) | YES | NULL | 访问令牌 |
| token_expiry | datetime | YES | NULL | 令牌过期时间 |
| refresh_token | varchar(255) | YES | NULL | 刷新令牌 |
| role | enum('user','subadmin','admin') | NO | user | 角色：普通用户/子管理员/管理员 |
| branch_id | int(11) | YES | NULL | 分支ID |
| is_branch_admin | tinyint(1) | NO | 0 | 是否为分支管理员 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |
| last_login_at | datetime | YES | NULL | 最后登录时间 |
| name | varchar(255) | YES | NULL | 姓名 |
| phone | varchar(50) | YES | NULL | 手机号 |
| zerotier_id | varchar(255) | YES | NULL | ZeroTier ID |
| balance | decimal(10,2) | NO | 0.00 | 账户余额 |

**索引:**
- PRIMARY KEY (id)
- UNIQUE KEY (email)
- UNIQUE KEY (wechat_openid)
- UNIQUE KEY (wechat_unionid)

---

### 2. notifications (通知表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 通知ID（主键） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| type | enum('recharge','purchase','authorization','system') | NO | | 通知类型：充值/购买/授权/系统 |
| message | text | NO | | 通知内容 |
| is_read | tinyint(1) | NO | 0 | 是否已读 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)

---

## 二、网络相关表

### 3. networks (网络表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 网络ID（主键） |
| user_id | int(11) | NO | | 所属用户ID（外键→users.id） |
| network_id | varchar(50) | NO | | ZeroTier网络ID |
| api_key | varchar(255) | YES | NULL | API密钥 |
| api_url | varchar(255) | YES | NULL | API地址 |
| node_id | varchar(50) | YES | NULL | 节点ID |
| moon_id | varchar(50) | YES | NULL | Moon ID |
| start_time | datetime | YES | NULL | 开始时间 |
| name | varchar(100) | NO | | 网络名称 |
| status | enum('active','inactive') | NO | inactive | 状态：激活/未激活 |
| expiry_date | datetime | YES | NULL | 过期日期 |
| branch_id | int(11) | YES | NULL | 分支ID |
| package_id | int(11) | YES | NULL | 套餐ID（外键→packages.id） |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |
| server_id | int(11) | YES | NULL | 所属服务器ID（外键→servers.id） |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)
- KEY (package_id) → packages(id)
- KEY (server_id) → servers(id)

---

### 4. network_members (网络成员表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 成员ID（主键） |
| network_id | varchar(32) | NO | | ZeroTier网络ID |
| member_id | varchar(32) | NO | | ZeroTier成员ID |
| member_name | varchar(255) | NO | | 成员名称 |
| created_at | timestamp | YES | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | YES | CURRENT_TIMESTAMP | 更新时间 |
| authorized_at | datetime | YES | NULL | 授权时间 |
| expiry_at | datetime | YES | NULL | 过期时间 |
| authorization_status | tinyint(1) | YES | 0 | 授权状态：0=未授权, 1=已授权 |

**索引:**
- PRIMARY KEY (id)
- KEY (network_id)

---

### 5. network_status (网络状态表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | ID（主键） |
| network_id | int(11) | NO | | 网络ID（外键→networks.id） |
| status | text | NO | | 状态JSON数据 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (network_id) → networks(id)

---

### 6. network_users (网络用户关联表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | ID（主键） |
| network_id | int(11) | NO | | 网络ID（外键→networks.id） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| created_at | timestamp | YES | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | YES | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (network_id) → networks(id)
- KEY (user_id) → users(id)

---

### 7. network_notifications (网络通知表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | ID（主键） |
| network_id | int(11) | NO | | 网络ID（外键→networks.id） |
| type | varchar(50) | YES | NULL | 通知类型 |
| message | text | YES | NULL | 通知内容 |
| is_read | tinyint(1) | YES | 0 | 是否已读 |
| created_at | datetime | YES | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (network_id) → networks(id)

---

### 8. unassigned_networks (未分配网络表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | ID（主键） |
| network_id | varchar(255) | NO | | ZeroTier网络ID（唯一） |
| name | varchar(255) | NO | | 网络名称 |
| server_id | int(11) | NO | | 服务器ID（外键→servers.id） |
| created_at | datetime | YES | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)
- UNIQUE KEY (network_id)
- KEY (server_id) → servers(id)

---

## 三、订单与套餐相关表

### 9. orders (订单表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 订单ID（主键） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| network_id | int(11) | NO | | 网络ID（外键→networks.id） |
| package_id | int(11) | NO | | 套餐ID |
| amount | decimal(10,2) | NO | | 金额 |
| status | enum('pending','completed','failed') | NO | pending | 订单状态：待支付/已完成/已失败 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)
- KEY (network_id) → networks(id)

---

### 10. packages (套餐表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 套餐ID（主键） |
| name | varchar(100) | NO | | 套餐名称 |
| duration | int(11) | NO | | 时长（天） |
| price | decimal(10,2) | NO | | 价格 |
| branch_id | int(11) | YES | NULL | 分支ID |
| delete_deduct_days | int(11) | NO | 10 | 删除扣减天数 |
| rebind_deduct_days | int(11) | NO | 5 | 重新绑定扣减天数 |
| rule_source | enum('default','custom') | NO | default | 规则来源：默认/自定义 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)

---

### 11. products (产品表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(10) unsigned | NO | AUTO_INCREMENT | 产品ID（主键） |
| category_id | int(10) unsigned | NO | | 分类ID（外键→categories.id） |
| name | varchar(255) | NO | | 商品名称 |
| description | text | YES | NULL | 商品描述 |
| price | decimal(10,2) | NO | | 商品价格 |
| network_limit | int(10) unsigned | NO | | 网络限制 |
| duration | int(10) unsigned | NO | | 时长（天） |
| is_active | tinyint(3) unsigned | YES | 1 | 状态: 1=启用, 0=禁用 |
| image | varchar(255) | YES | NULL | 商品图片 |
| created_at | timestamp | YES | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | YES | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (category_id) → categories(id)
- KEY (is_active)

---

### 12. categories (分类表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(10) unsigned | NO | AUTO_INCREMENT | 分类ID（主键） |
| name | varchar(100) | NO | | 分类名称 |
| created_at | datetime | YES | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)

---

## 四、财务相关表

### 13. transactions (交易记录表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 交易ID（主键） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| type | enum('recharge','consume') | NO | | 交易类型：充值/消费 |
| amount | decimal(10,2) | NO | | 金额 |
| description | varchar(255) | YES | NULL | 描述 |
| created_at | timestamp | YES | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)

---

### 14. deduct_records (扣减记录表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | ID（主键） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| network_id | int(11) | YES | NULL | 网络ID（外键→networks.id） |
| deduct_days | int(11) | NO | | 扣减天数 |
| reason | varchar(255) | YES | NULL | 扣减原因 |
| created_at | datetime | YES | CURRENT_TIMESTAMP | 创建时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)
- KEY (network_id) → networks(id)

---

## 五、服务器相关表

### 15. servers (服务器表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 服务器ID（主键） |
| name | varchar(100) | NO | | 服务器名称 |
| ip | varchar(50) | NO | | 服务器IP |
| port | int(11) | NO | | 端口 |
| api_token | varchar(255) | NO | | API令牌 |
| status | enum('active','inactive') | NO | inactive | 状态：在线/离线 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |
| remark | text | YES | NULL | 备注 |

**索引:**
- PRIMARY KEY (id)

---

## 六、系统配置相关表

### 17. settings (系统设置表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 设置ID（主键） |
| key | varchar(255) | NO | | 设置键（唯一） |
| value | text | YES | NULL | 设置值 |
| created_at | timestamp | YES | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | YES | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- UNIQUE KEY (key)

---

### 18. node_mall_config (节点商城配置表)

| 字段名 | 类型 | 可空 | 默认值 | 备注 |
|--------|------|------|--------|------|
| id | int(11) | NO | AUTO_INCREMENT | 配置ID（主键） |
| user_id | int(11) | NO | | 用户ID（外键→users.id） |
| is_enabled | tinyint(1) | NO | 0 | 是否启用 |
| mall_link | varchar(255) | YES | NULL | 商城链接 |
| node_name | varchar(100) | YES | NULL | 节点名称 |
| node_network_id | varchar(50) | YES | NULL | 节点网络ID |
| total_nodes | int(11) | NO | 0 | 总节点数 |
| node_price | decimal(10,2) | NO | 0.00 | 节点价格 |
| price_unit | varchar(20) | NO | 元/月 | 价格单位 |
| created_at | timestamp | NO | CURRENT_TIMESTAMP | 创建时间 |
| updated_at | timestamp | NO | CURRENT_TIMESTAMP | 更新时间 |

**索引:**
- PRIMARY KEY (id)
- KEY (user_id) → users(id)

---

## 七、表关系图

```
users (用户)
  ├── notifications (通知) ← user_id
  ├── network_users (网络用户) ← user_id
  ├── transactions (交易) ← user_id
  ├── deduct_records (扣减记录) ← user_id
  ├── node_mall_config (商城配置) ← user_id
  └── networks (网络) ← user_id

networks (网络)
  ├── network_members (成员)
  ├── network_status (状态) ← network_id
  ├── network_users (用户关联) ← network_id
  ├── network_notifications (通知) ← network_id
  ├── deduct_records (扣减记录) ← network_id
  └── orders (订单) ← network_id

servers (服务器)
  ├── networks (网络) ← server_id
  └── unassigned_networks (未分配网络) ← server_id

packages (套餐)
  └── networks (网络) ← package_id

categories (分类)
  └── products (产品) ← category_id
```

---

## 八、总结

| 表名 | 说明 | 记录数 |
|------|------|--------|
| users | 用户表 | - |
| networks | 网络表 | - |
| network_members | 网络成员表 | - |
| network_status | 网络状态表 | - |
| network_users | 网络用户关联表 | - |
| network_notifications | 网络通知表 | - |
| unassigned_networks | 未分配网络表 | - |
| orders | 订单表 | - |
| packages | 套餐表 | - |
| products | 产品表 | - |
| categories | 分类表 | - |
| transactions | 交易记录表 | - |
| deduct_records | 扣减记录表 | - |
| servers | 服务器表 | - |
| settings | 系统设置表 | - |
| node_mall_config | 节点商城配置表 | - |
| notifications | 通知表 | - |
