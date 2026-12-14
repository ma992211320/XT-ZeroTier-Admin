<?php
// 测试用：在 SQLite 内存库里建会员相关的表（结构同 db/migrations/20261027_membership.sql），并跳过 MySQL 建表。
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
function membership_test_tables($db) {
    $flag = new ReflectionProperty(App\Services\MembershipService::class, 'ensured');
    $flag->setAccessible(true);
    $flag->setValue(null, true);
    foreach ([
        "CREATE TABLE IF NOT EXISTS membership_tiers(tier TEXT PRIMARY KEY, name TEXT, month_price NUMERIC DEFAULT 0, year_price NUMERIC DEFAULT 0, network_seats INT, lock_days INT, lock_devices INT, exit_gb INT, exit_devices INT, network_server_id INT, is_active INT DEFAULT 0, updated_at TEXT)",
        "INSERT OR IGNORE INTO membership_tiers(tier, name, network_seats, lock_days, lock_devices, exit_gb, exit_devices) VALUES('pro', 'Pro', 10, 3, 3, 50, 5), ('ultra', 'Ultra', 60, 18, 3, 300, 5)",
        "CREATE TABLE IF NOT EXISTS memberships(user_id INTEGER PRIMARY KEY, tier TEXT, started_at TEXT, expires_at TEXT, network_db_id INT, lock_active_hash TEXT, lock_active_node TEXT, updated_at TEXT)",
        "CREATE TABLE IF NOT EXISTS membership_orders(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, tier TEXT, period TEXT, quantity INT, amount NUMERIC, action TEXT, expires_at TEXT, created_by INT, note TEXT DEFAULT '', created_at TEXT)",
        "CREATE TABLE IF NOT EXISTS membership_lock_devices(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, device_hash TEXT, node_id TEXT, device_name TEXT DEFAULT '', bound_at TEXT DEFAULT CURRENT_TIMESTAMP, last_seen_at TEXT DEFAULT CURRENT_TIMESTAMP, UNIQUE(user_id, device_hash))",
        "CREATE TABLE IF NOT EXISTS membership_lock_months(user_id INT, month TEXT, starts_at TEXT, ends_at TEXT, PRIMARY KEY(user_id, month))",
        "CREATE TABLE IF NOT EXISTS print_share_licenses(user_id INTEGER PRIMARY KEY, order_id INT, expires_at TEXT, updated_at TEXT)",
        "CREATE TABLE IF NOT EXISTS membership_exit_slots(member_id TEXT PRIMARY KEY, user_id INT, since TEXT, last_seen TEXT, kicked_at TEXT)",
    ] as $sql) {
        $db->execute($sql);
    }
}
