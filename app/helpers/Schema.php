<?php
namespace App\Helpers;

class Schema {
    private static $ensured = false;

    private const FINGERPRINT_KEY = 'schema_fingerprint';

    /**
     * 建表、加列只在本文件内容变了之后跑一次：DDL 即使是 IF NOT EXISTS 也会写进 binlog，
     * 每个请求都跑会让 binlog 一天涨好几 G。
     *
     * @param mixed $db
     * @param bool $force 忽略指纹，完整跑一遍
     * @return void
     */
    public static function ensure($db, $force = false) {
        if (self::$ensured && !$force) {
            return;
        }

        $fingerprint = (string) @sha1_file(__FILE__);
        if ($force || $fingerprint === '' || self::storedFingerprint($db) !== $fingerprint) {
            self::ensureStructure($db);
            if ($fingerprint !== '') {
                $db->execute(
                    'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
                    [self::FINGERPRINT_KEY, $fingerprint]
                );
            }
        }

        self::backfillUserZerotierNodes($db);
        self::backfillProductTiers($db);

        self::$ensured = true;
    }

    /**
     * 各模块自带的建表逻辑：$files（模块代码、迁移 SQL）内容不变就不再跑，理由同 ensure()。
     *
     * @param mixed $db
     * @param string $name 模块名，和 FINGERPRINT_KEY 拼成 settings 的键，总长不超过 64
     * @param string[] $files
     * @param callable $migrate
     * @return void
     */
    public static function once($db, $name, array $files, callable $migrate) {
        $hashes = '';
        foreach ($files as $file) {
            $hashes .= (string) @sha1_file($file);
        }
        $fingerprint = sha1($hashes);
        $key = self::FINGERPRINT_KEY . ':' . $name;
        if (self::storedFingerprint($db, $key) === $fingerprint) {
            return;
        }
        $migrate();
        try {
            $db->execute(
                'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
                [$key, $fingerprint]
            );
        } catch (\Exception $e) {
            // settings 表还没建出来，下次请求再记
        }
    }

    private static function storedFingerprint($db, $key = self::FINGERPRINT_KEY) {
        try {
            $row = $db->fetchOne('SELECT `value` FROM `settings` WHERE `key` = ?', [$key]);
        } catch (\Exception $e) {
            return '';
        }
        return $row ? (string) ($row['value'] ?? '') : '';
    }

    private static function ensureStructure($db) {
        // 储存端版本、远程更新（2026-10-28）
        self::addColumnIfMissing($db, 'storaged_licenses', 'storage_version', "VARCHAR(32) NOT NULL DEFAULT '' COMMENT '储存端最近上报的版本'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'update_note', "VARCHAR(200) NOT NULL DEFAULT '' COMMENT '最近一次远程更新的结果'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'update_requested_at', "DATETIME DEFAULT NULL COMMENT '网站点了远程更新，下次同步下发后清空'");
        // 独立服务启动结果：项目库打不开时仍可上报，不代表业务心跳在线。
        self::addColumnIfMissing($db, 'storaged_licenses', 'startup_state', "VARCHAR(16) NOT NULL DEFAULT '' COMMENT '最近启动结果 failed/running/recovered'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'startup_stage', "VARCHAR(16) NOT NULL DEFAULT '' COMMENT '最近启动结果对应阶段'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'startup_reason', "TEXT NULL COMMENT '最近启动失败或自动恢复说明'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'startup_reported_at', "DATETIME DEFAULT NULL COMMENT '服务器收到最近启动结果的时间'");
        // 网站管共享与项目、长连接秒级下发（2026-10-29）
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_wake', "BIGINT NOT NULL DEFAULT 0 COMMENT '网站有新指令时加一，叫醒储存端长连接'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_wait_at', "DATETIME DEFAULT NULL COMMENT '储存端长连接最近一次挂上来的时间'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_projects_json', "MEDIUMTEXT NULL COMMENT '储存端上报的项目清单'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_projects_hash', "VARCHAR(40) NOT NULL DEFAULT '' COMMENT '项目清单摘要'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_owner_account', "INT(11) NOT NULL DEFAULT 0 COMMENT '储存端上的机主账号'");
        self::addColumnIfMissing($db, 'storaged_licenses', 'acl_deputy_ids', "VARCHAR(500) NOT NULL DEFAULT '' COMMENT '储存端上的副管理员账号，逗号分隔'");
        self::addColumnIfMissing($db, 'storaged_acl_shares', 'detail_json', "TEXT NULL COMMENT '分类、业务类型、保留版本等'");
        self::addColumnIfMissing($db, 'storaged_acl_devices', 'client_version', "VARCHAR(32) NOT NULL DEFAULT '' COMMENT '用户端版本'");
        self::addColumnIfMissing($db, 'users', 'parent_id', 'INT(11) DEFAULT NULL COMMENT \'上级子管理员ID\'');
        self::addColumnIfMissing($db, 'users', 'invite_code', 'VARCHAR(32) DEFAULT NULL COMMENT \'子管理员邀请码\'');
        self::addColumnIfMissing($db, 'users', 'account_type', "VARCHAR(16) NOT NULL DEFAULT 'personal' COMMENT 'personal/company'");
        self::addColumnIfMissing($db, 'users', 'company_name', "VARCHAR(80) DEFAULT NULL COMMENT '公司名称'");

        self::addColumnIfMissing($db, 'networks', 'lifecycle_status', "VARCHAR(20) NOT NULL DEFAULT 'active' COMMENT '生命周期状态'");
        self::addColumnIfMissing($db, 'networks', 'seat_limit', "INT(11) DEFAULT NULL COMMENT '购买档位授权上限，空=不限'");
        self::addColumnIfMissing($db, 'networks', 'expired_at', 'DATETIME DEFAULT NULL COMMENT \'过期时间\'');
        self::addColumnIfMissing($db, 'networks', 'grace_until', 'DATETIME DEFAULT NULL COMMENT \'宽限期截止\'');
        self::addColumnIfMissing($db, 'networks', 'deleted_at', 'DATETIME DEFAULT NULL COMMENT \'注销时间\'');
        self::addColumnIfMissing($db, 'network_members', 'expiry_suspended', "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '因网络到期被停授权，续费后恢复'");
        self::addColumnIfMissing($db, 'network_members', 'expiry_reminded_at', "DATETIME DEFAULT NULL COMMENT '已提醒过的到期时间，续期后不同就再提醒'");
        self::addColumnIfMissing($db, 'network_notifications', 'notify_on_router', "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '路由器离线/恢复'");
        self::addColumnIfMissing($db, 'network_notifications', 'notify_on_expiry', "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '成员到期提醒'");

        self::addColumnIfMissing($db, 'transactions', 'operator_id', 'INT(11) DEFAULT NULL COMMENT \'操作者用户ID\'');

        try {
            $db->execute('ALTER TABLE users ADD UNIQUE KEY uk_invite_code (invite_code)');
        } catch (\Exception $e) {
            // 索引已存在
        }

        try {
            $db->execute('ALTER TABLE users ADD KEY idx_parent_id (parent_id)');
        } catch (\Exception $e) {
            // 索引已存在
        }

        self::ensurePlatformMallTables($db);
        self::ensureSettingsAndEnrollTables($db);
        self::ensureAssistTokenTable($db);
        self::ensureDesktopAuthTables($db);
        self::ensureDesktopWebTicketTable($db);
        self::ensureZerotierIdNullable($db);
        self::ensureUserZerotierNodesTable($db);
        self::addColumnIfMissing($db, 'user_zerotier_nodes', 'source', "VARCHAR(16) NOT NULL DEFAULT 'manual' COMMENT 'manual 手动填写 / auto 客户端登录自动绑定'");
        self::ensureDeviceSeenTable($db);
        self::ensureStoragedLicenseTables($db);
        self::ensureStoragedAclTables($db);
        self::ensureRechargeCodeTable($db);
        self::ensureServerMetricsTable($db);
    }

    /**
     * 充值卡密：库中只存哈希，无有效期，一码一次。
     *
     * @param mixed $db
     * @return void
     */
    /**
     * 服务器监控：每台一行，只存最近一次上报；采集密钥只存哈希。
     *
     * @param mixed $db
     * @return void
     */
    private static function ensureServerMetricsTable($db)
    {
        self::addColumnIfMissing($db, 'servers', 'bandwidth_mbps', "INT(11) DEFAULT NULL COMMENT '公网带宽上限 Mbps，空=未填'");
        // 出口服务器：只加入网络当出口转发，不当控制器，不能用来开网络
        self::addColumnIfMissing($db, 'servers', 'role', "VARCHAR(16) NOT NULL DEFAULT 'controller' COMMENT 'controller 控制器 / exit 出口服务器'");
        self::addColumnIfMissing($db, 'servers', 'zt_node', "CHAR(10) DEFAULT NULL COMMENT '出口服务器的 ZeroTier 节点地址'");
        // 控制器的 Moon：代理按中转入口重签后上传，网站随路由器心跳下发
        self::addColumnIfMissing($db, 'servers', 'moon_id', "CHAR(10) DEFAULT NULL COMMENT '控制器 Moon 世界 ID'");
        self::addColumnIfMissing($db, 'servers', 'moon_world', "TEXT DEFAULT NULL COMMENT '控制器 Moon 文件 base64'");
        self::addColumnIfMissing($db, 'servers', 'moon_sha', "CHAR(64) DEFAULT NULL COMMENT 'Moon 文件 sha256'");
        try {
            // 设备报告的服务器连通情况：同一设备对同一 IP 只留最新一条，用来剔除被多地挡住的中转
            $db->execute("CREATE TABLE IF NOT EXISTS `relay_reports` (
                `reporter` VARCHAR(40) NOT NULL,
                `target_ip` VARCHAR(15) NOT NULL,
                `origin` VARCHAR(40) NOT NULL,
                `ok` TINYINT(1) NOT NULL,
                `updated_at` DATETIME NOT NULL,
                PRIMARY KEY (`reporter`, `target_ip`),
                KEY `idx_target` (`target_ip`, `updated_at`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `server_metrics` (
                `server_id` INT(11) NOT NULL,
                `agent_key_hash` CHAR(64) NOT NULL,
                `key_created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `mem_total` BIGINT UNSIGNED DEFAULT NULL,
                `mem_avail` BIGINT UNSIGNED DEFAULT NULL,
                `disk_total` BIGINT UNSIGNED DEFAULT NULL,
                `disk_used` BIGINT UNSIGNED DEFAULT NULL,
                `disk_avail` BIGINT UNSIGNED DEFAULT NULL,
                `net_iface` VARCHAR(32) DEFAULT NULL,
                `net_rx_bps` BIGINT UNSIGNED DEFAULT NULL,
                `net_tx_bps` BIGINT UNSIGNED DEFAULT NULL,
                `load1` DECIMAL(8,2) DEFAULT NULL,
                `cpus` SMALLINT UNSIGNED DEFAULT NULL,
                `agent_version` VARCHAR(16) DEFAULT NULL,
                `reported_at` DATETIME DEFAULT NULL,
                PRIMARY KEY (`server_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
        self::addColumnIfMissing($db, 'server_metrics', 'clashctl_json', 'MEDIUMTEXT DEFAULT NULL');
        self::addColumnIfMissing($db, 'server_metrics', 'clashctl_reported_at', 'DATETIME DEFAULT NULL');
        self::addColumnIfMissing($db, 'server_metrics', 'clashctl_seen_at', 'DATETIME DEFAULT NULL');
        $db->execute("CREATE TABLE IF NOT EXISTS server_clashctl_commands (
            id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
            server_id INT NOT NULL,
            action VARCHAR(32) NOT NULL,
            params_json TEXT NOT NULL,
            created_by INT NOT NULL,
            state VARCHAR(16) NOT NULL DEFAULT 'pending',
            ok TINYINT DEFAULT NULL,
            output MEDIUMTEXT DEFAULT NULL,
            created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            sent_at DATETIME DEFAULT NULL,
            done_at DATETIME DEFAULT NULL,
            KEY idx_server_state (server_id, state, id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        self::addColumnIfMissing($db, 'server_clashctl_commands', 'phase', "VARCHAR(16) NOT NULL DEFAULT ''");
        self::addColumnIfMissing($db, 'server_clashctl_commands', 'progress_seq', 'INT UNSIGNED NOT NULL DEFAULT 0');
        self::addColumnIfMissing($db, 'server_clashctl_commands', 'progress_at', 'DATETIME DEFAULT NULL');
    }

    private static function ensureRechargeCodeTable($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `recharge_codes` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `code_hash` CHAR(64) NOT NULL,
                `code_plain` VARCHAR(48) DEFAULT NULL COMMENT '未使用时供后台再复制，兑后清空',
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
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        self::addColumnIfMissing(
            $db,
            'recharge_codes',
            'code_plain',
            "VARCHAR(48) DEFAULT NULL COMMENT '未使用时供后台再复制，兑后清空'"
        );
    }

    private static function ensureAssistTokenTable($db) {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `assist_tokens` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `network_id` VARCHAR(32) NOT NULL COMMENT 'ZeroTier 网络ID(16位hex)',
                `token_hash` CHAR(64) NOT NULL,
                `name` VARCHAR(80) NOT NULL DEFAULT '' COMMENT '备注：发给谁/哪台协助端',
                `status` TINYINT(1) NOT NULL DEFAULT 1 COMMENT '1=有效 0=已吊销',
                `last_used_at` DATETIME DEFAULT NULL,
                `last_used_ip` VARCHAR(45) DEFAULT NULL,
                `use_count` INT(11) NOT NULL DEFAULT 0,
                `created_by` INT(11) DEFAULT NULL,
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_token_hash` (`token_hash`),
                KEY `idx_network_id` (`network_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    private static function ensureSettingsAndEnrollTables($db) {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `settings` (
                `key` VARCHAR(64) NOT NULL,
                `value` TEXT DEFAULT NULL,
                PRIMARY KEY (`key`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `server_enroll_tokens` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `token_hash` CHAR(64) NOT NULL,
                `name` VARCHAR(80) NOT NULL DEFAULT '',
                `expires_at` DATETIME NOT NULL,
                `used_at` DATETIME DEFAULT NULL,
                `server_id` INT(11) DEFAULT NULL,
                `created_by` INT(11) DEFAULT NULL,
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_token_hash` (`token_hash`),
                KEY `idx_expires_at` (`expires_at`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
        // 出口服务器一键添加：装好控制器后要给哪些网络做出口（networks.id，逗号分隔；空表示只做控制器）
        self::addColumnIfMissing($db, 'server_enroll_tokens', 'exit_networks', "VARCHAR(500) DEFAULT NULL COMMENT '出口网络 networks.id 列表'");
    }

    private static function ensurePlatformMallTables($db) {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `platform_products` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `product_type` ENUM('network','node','storaged') NOT NULL COMMENT 'network=网络, node=节点, storaged=储存端使用权',
                `name` VARCHAR(255) NOT NULL,
                `description` TEXT DEFAULT NULL,
                `price` DECIMAL(10,2) NOT NULL DEFAULT '0.00',
                `duration_days` INT(11) NOT NULL DEFAULT 30,
                `server_id` INT(11) DEFAULT NULL COMMENT '网络商品：创建网络的服务器',
                `network_id` INT(11) DEFAULT NULL COMMENT '节点商品：目标网络 networks.id',
                `is_active` TINYINT(1) NOT NULL DEFAULT 1,
                `sort_order` INT(11) NOT NULL DEFAULT 0,
                `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                KEY `idx_product_type` (`product_type`),
                KEY `idx_is_active` (`is_active`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `platform_orders` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `user_id` INT(11) NOT NULL,
                `product_id` INT(11) NOT NULL,
                `amount` DECIMAL(10,2) NOT NULL,
                `status` ENUM('pending','completed','failed') NOT NULL DEFAULT 'pending',
                `order_action` ENUM('create','renew') NOT NULL DEFAULT 'create',
                `renew_network_id` INT(11) DEFAULT NULL COMMENT '续费目标 networks.id',
                `network_name` VARCHAR(100) DEFAULT NULL,
                `member_address` VARCHAR(32) DEFAULT NULL,
                `result_network_id` INT(11) DEFAULT NULL COMMENT '购买后本地 networks.id',
                `expiry_at` DATETIME DEFAULT NULL,
                `fail_reason` VARCHAR(255) DEFAULT NULL,
                `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                KEY `idx_user_id` (`user_id`),
                KEY `idx_product_id` (`product_id`),
                KEY `idx_status` (`status`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        self::addColumnIfMissing($db, 'platform_orders', 'order_action', "ENUM('create','renew') NOT NULL DEFAULT 'create'");
        self::addColumnIfMissing($db, 'platform_orders', 'renew_network_id', 'INT(11) DEFAULT NULL COMMENT \'续费目标 networks.id\'');
        self::addColumnIfMissing($db, 'platform_orders', 'client_request_id', "CHAR(36) DEFAULT NULL COMMENT '桌面下单幂等键'");
        self::addColumnIfMissing($db, 'platform_orders', 'tier_id', 'INT(11) DEFAULT NULL COMMENT \'网络商品档位\'');
        self::addColumnIfMissing($db, 'platform_orders', 'seat_count', 'INT(11) DEFAULT NULL COMMENT \'购买时授权数\'');
        self::addColumnIfMissing($db, 'platform_products', 'owner_user_id', 'INT(11) DEFAULT NULL COMMENT \'子管理员创建的节点商品所有者\'');
        self::addColumnIfMissing($db, 'platform_orders', 'result_license_id', 'INT(11) DEFAULT NULL COMMENT \'储存端授权 storaged_licenses.id\'');

        try {
            $db->execute("ALTER TABLE `platform_products` MODIFY `product_type` ENUM('network','node','storaged','exit_traffic','print_share') NOT NULL COMMENT 'network=网络, node=节点, storaged=储存端使用权, exit_traffic=出口流量, print_share=收费打印共享端使用权'");
        } catch (\Exception $e) {
            // 已是最新取值或无权限
        }

        self::ensureProductTiersTable($db);

        try {
            $db->execute('ALTER TABLE platform_orders ADD UNIQUE KEY uk_client_request_id (client_request_id)');
        } catch (\Exception $e) {
            // 索引已存在
        }
    }

    /**
     * 网络商品授权档位；已有单价格网络商品补一档 50 授权。
     */
    private static function ensureProductTiersTable($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `platform_product_tiers` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `product_id` INT(11) NOT NULL,
                `seats` INT(11) NOT NULL COMMENT '授权上限',
                `price` DECIMAL(10,2) NOT NULL DEFAULT '0.00',
                `sort_order` INT(11) NOT NULL DEFAULT 0,
                `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_product_seats` (`product_id`, `seats`),
                KEY `idx_product_id` (`product_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    /**
     * 先只读查一遍，确实缺档位才写，避免空写入也进 binlog。
     */
    private static function backfillProductTiers($db)
    {
        $missing = "FROM platform_products p
                 WHERE p.product_type = 'network'
                   AND NOT EXISTS (
                       SELECT 1 FROM platform_product_tiers t WHERE t.product_id = p.id
                   )";
        try {
            if (!$db->fetchOne("SELECT 1 $missing LIMIT 1")) {
                return;
            }
            $db->execute(
                "INSERT INTO platform_product_tiers (product_id, seats, price, sort_order)
                 SELECT p.id, 50, p.price, 0 $missing"
            );
        } catch (\Exception $e) {
            // 回填失败不挡启动
        }
    }

    /**
     * 储存端使用权：授权表、订单回填列、RSA 签票密钥与对码密钥。
     *
     * @param mixed $db
     * @return void
     */
    private static function ensureStoragedLicenseTables($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `storaged_licenses` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `user_id` INT(11) NOT NULL,
                `order_id` INT(11) DEFAULT NULL,
                `expires_at` DATETIME NOT NULL,
                `status` ENUM('active','disabled') NOT NULL DEFAULT 'active',
                `install_id` VARCHAR(64) DEFAULT NULL,
                `machine_name` VARCHAR(100) NOT NULL DEFAULT '',
                `bound_at` DATETIME DEFAULT NULL,
                `refresh_token_hash` CHAR(64) DEFAULT NULL,
                `refresh_revoked_at` DATETIME DEFAULT NULL,
                `last_sync_at` DATETIME DEFAULT NULL,
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_user_id` (`user_id`),
                KEY `idx_install_id` (`install_id`),
                KEY `idx_refresh_hash` (`refresh_token_hash`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        self::ensureStoragedTicketKeys($db);
        self::addColumnIfMissing(
            $db,
            'storaged_licenses',
            'acl_synced_at',
            'DATETIME DEFAULT NULL COMMENT \'储存端最近一次用户授权同步\''
        );
        self::addColumnIfMissing($db, 'storaged_licenses', 'host_network_json', "TEXT NULL COMMENT '储存端当前安装身份的虚拟IP快照与服务器接收时间'");
    }

    /**
     * 储存端用户端设备观测快照与网站指令队列。
     *
     * @param mixed $db
     * @return void
     */
    private static function ensureStoragedAclTables($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `storaged_acl_shares` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `license_id` INT(11) NOT NULL,
                `share_id` VARCHAR(64) NOT NULL,
                `name` VARCHAR(120) NOT NULL DEFAULT '',
                `kind` VARCHAR(16) NOT NULL DEFAULT 'project',
                `sort` INT(11) NOT NULL DEFAULT 0,
                `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_license_share` (`license_id`, `share_id`),
                KEY `idx_license_id` (`license_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `storaged_acl_devices` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `license_id` INT(11) NOT NULL,
                `device_id` VARCHAR(64) NOT NULL,
                `machine` VARCHAR(120) NOT NULL DEFAULT '',
                `os_user` VARCHAR(80) NOT NULL DEFAULT '',
                `ip` VARCHAR(64) NOT NULL DEFAULT '',
                `account_id` INT(11) NOT NULL DEFAULT 0,
                `account_name` VARCHAR(32) NOT NULL DEFAULT '',
                `status` VARCHAR(16) NOT NULL DEFAULT 'pending',
                `perms_json` TEXT,
                `last_seen_at` DATETIME DEFAULT NULL,
                `remote_created_at` VARCHAR(32) NOT NULL DEFAULT '',
                `synced_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_license_device` (`license_id`, `device_id`),
                KEY `idx_license_status` (`license_id`, `status`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `storaged_acl_commands` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `license_id` INT(11) NOT NULL,
                `device_id` VARCHAR(64) NOT NULL,
                `action` VARCHAR(16) NOT NULL,
                `payload_json` TEXT,
                `status` VARCHAR(16) NOT NULL DEFAULT 'pending',
                `created_by` INT(11) NOT NULL DEFAULT 0,
                `reject_reason` VARCHAR(200) NOT NULL DEFAULT '',
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                `applied_at` DATETIME DEFAULT NULL,
                PRIMARY KEY (`id`),
                KEY `idx_license_pending` (`license_id`, `status`, `id`),
                KEY `idx_license_device` (`license_id`, `device_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    /**
     * 首次生成 RSA-2048 签票密钥和对码 HMAC 密钥，写入 settings。
     *
     * @param mixed $db
     * @return void
     */
    private static function ensureStoragedTicketKeys($db)
    {
        $priv = $db->fetchOne("SELECT `value` FROM `settings` WHERE `key` = 'storaged_ticket_private_key'");
        if ($priv && trim((string) ($priv['value'] ?? '')) !== '') {
            $hmac = $db->fetchOne("SELECT `value` FROM `settings` WHERE `key` = 'storaged_code_key'");
            if (!$hmac || trim((string) ($hmac['value'] ?? '')) === '') {
                $db->execute(
                    'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
                    ['storaged_code_key', bin2hex(random_bytes(32))]
                );
            }
            return;
        }
        if (!function_exists('openssl_pkey_new')) {
            return;
        }
        $res = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);
        if ($res === false) {
            return;
        }
        $pem = '';
        if (!openssl_pkey_export($res, $pem) || $pem === '') {
            return;
        }
        $details = openssl_pkey_get_details($res);
        $pub = is_array($details) ? (string) ($details['key'] ?? '') : '';
        if ($pub === '') {
            return;
        }
        $db->execute(
            'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
            ['storaged_ticket_private_key', $pem]
        );
        $db->execute(
            'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
            ['storaged_ticket_public_key', $pub]
        );
        $db->execute(
            'INSERT INTO `settings` (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)',
            ['storaged_code_key', bin2hex(random_bytes(32))]
        );
    }

    /**
     * 桌面登录令牌与失败限速表。
     */
    private static function ensureDesktopAuthTables($db) {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `desktop_tokens` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `user_id` INT(11) NOT NULL,
                `token_hash` CHAR(64) NOT NULL,
                `device_name` VARCHAR(100) NOT NULL DEFAULT '',
                `product` ENUM('storaged','client') NOT NULL DEFAULT 'storaged',
                `last_used_at` DATETIME DEFAULT NULL,
                `expires_at` DATETIME NOT NULL,
                `revoked_at` DATETIME DEFAULT NULL,
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_token_hash` (`token_hash`),
                KEY `idx_user_id` (`user_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }

        self::addColumnIfMissing($db, 'desktop_tokens', 'zerotier_address', "VARCHAR(10) DEFAULT NULL COMMENT '本机 ZeroTier 节点地址'");
        self::addColumnIfMissing($db, 'desktop_tokens', 'zerotier_nwids', "VARCHAR(255) DEFAULT NULL COMMENT '已加入网络 ID，逗号分隔'");
        // 远程后台最后一次真正访问的时间：只有最近在用才让路由器插件长轮询、暂停升级
        self::addColumnIfMissing($db, 'router_console_sessions', 'used_at', "DATETIME DEFAULT NULL COMMENT '最后访问时间'");

        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `login_attempts` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `key_hash` CHAR(64) NOT NULL,
                `attempts` INT(11) NOT NULL DEFAULT 0,
                `locked_until` DATETIME DEFAULT NULL,
                `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_key_hash` (`key_hash`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    /**
     * 桌面打开网站的一次性登录票。
     */
    private static function ensureDesktopWebTicketTable($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `desktop_web_tickets` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `user_id` INT(11) NOT NULL,
                `token_id` INT(11) NOT NULL DEFAULT 0,
                `ticket_hash` CHAR(64) NOT NULL,
                `expires_at` DATETIME NOT NULL,
                `used_at` DATETIME DEFAULT NULL,
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_ticket_hash` (`ticket_hash`),
                KEY `idx_user_unused` (`user_id`, `used_at`),
                KEY `idx_expires_at` (`expires_at`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    /**
     * 账号可绑多枚 ZeroTier 节点；并把旧的 users.zerotier_id 补进表。
     */
    private static function ensureUserZerotierNodesTable($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `user_zerotier_nodes` (
                `id` INT(11) NOT NULL AUTO_INCREMENT,
                `user_id` INT(11) NOT NULL,
                `address` CHAR(10) NOT NULL,
                `device_name` VARCHAR(120) NOT NULL DEFAULT '',
                `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
                PRIMARY KEY (`id`),
                UNIQUE KEY `uk_address` (`address`),
                KEY `idx_user_id` (`user_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    /**
     * 后台改用户时只写 users.zerotier_id，靠这里补进 user_zerotier_nodes，所以每个请求都要跑。
     */
    private static function backfillUserZerotierNodes($db)
    {
        try {
            $rows = $db->fetchAll(
                "SELECT id, zerotier_id FROM users WHERE zerotier_id IS NOT NULL AND zerotier_id <> ''"
            ) ?: [];
            foreach ($rows as $r) {
                $addr = strtolower(trim((string) (isset($r['zerotier_id']) ? $r['zerotier_id'] : '')));
                if (!preg_match('/^[0-9a-f]{10}$/', $addr)) {
                    continue;
                }
                $hit = $db->fetchOne('SELECT id FROM user_zerotier_nodes WHERE address = ?', [$addr]);
                if ($hit) {
                    continue;
                }
                $db->execute(
                    'INSERT INTO user_zerotier_nodes (user_id, address, device_name) VALUES (?, ?, ?)',
                    [(int) $r['id'], $addr, '']
                );
            }
        } catch (\Exception $e) {
            // 回填失败不挡启动
        }
    }

    /**
     * 桌面注册不填节点 ID，列必须允许 NULL（空串会和查重逻辑冲突）。
     */
    private static function ensureZerotierIdNullable($db) {
        try {
            $col = $db->fetchOne("SHOW COLUMNS FROM `users` LIKE 'zerotier_id'");
            if (!$col) {
                return;
            }
            if (strtoupper((string) ($col['Null'] ?? '')) === 'YES') {
                return;
            }
            $type = trim((string) ($col['Type'] ?? 'varchar(32)'));
            if ($type === '') {
                $type = 'varchar(32)';
            }
            $db->execute('ALTER TABLE `users` MODIFY `zerotier_id` ' . $type . ' DEFAULT NULL');
        } catch (\Exception $e) {
            // 列已是可空或无权限
        }
    }

    /**
     * 每分钟定时任务记下的设备在网情况，「我的设备」页面直接读，不用现查控制器。
     */
    private static function ensureDeviceSeenTable($db)
    {
        try {
            $db->execute("CREATE TABLE IF NOT EXISTS `zerotier_device_seen` (
                `address` CHAR(10) NOT NULL,
                `network_id` CHAR(16) NOT NULL,
                `authorized` TINYINT(1) NOT NULL DEFAULT 0,
                `online` TINYINT(1) NOT NULL DEFAULT 0,
                `ip` VARCHAR(200) NOT NULL DEFAULT '',
                `last_online_at` DATETIME DEFAULT NULL,
                `updated_at` DATETIME NOT NULL,
                PRIMARY KEY (`address`, `network_id`),
                KEY `idx_seen_network` (`network_id`)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        } catch (\Exception $e) {
            // 表已存在
        }
    }

    private static function addColumnIfMissing($db, $table, $column, $definition) {
        try {
            $db->execute("ALTER TABLE `$table` ADD COLUMN `$column` $definition");
        } catch (\Exception $e) {
            // 字段已存在
        }
    }
}
