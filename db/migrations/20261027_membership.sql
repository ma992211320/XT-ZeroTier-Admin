CREATE TABLE IF NOT EXISTS membership_tiers (
    tier VARCHAR(10) PRIMARY KEY,
    name VARCHAR(20) NOT NULL,
    month_price DECIMAL(10,2) NOT NULL DEFAULT 0,
    year_price DECIMAL(10,2) NOT NULL DEFAULT 0,
    network_seats INT NOT NULL,
    lock_days INT NOT NULL,
    lock_devices INT NOT NULL,
    exit_gb INT NOT NULL,
    exit_devices INT NOT NULL,
    network_server_id INT DEFAULT NULL,
    is_active TINYINT NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO membership_tiers (tier, name, network_seats, lock_days, lock_devices, exit_gb, exit_devices) VALUES ('pro', 'Pro', 10, 3, 3, 50, 5), ('ultra', 'Ultra', 60, 18, 3, 300, 5);
CREATE TABLE IF NOT EXISTS memberships (
    user_id INT PRIMARY KEY,
    tier VARCHAR(10) NOT NULL,
    started_at DATETIME NOT NULL,
    expires_at DATETIME NOT NULL,
    network_db_id INT DEFAULT NULL,
    lock_active_hash CHAR(64) DEFAULT NULL,
    lock_active_node VARCHAR(10) DEFAULT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS membership_orders (
    id INT AUTO_INCREMENT PRIMARY KEY,
    user_id INT NOT NULL,
    tier VARCHAR(10) NOT NULL,
    period VARCHAR(10) NOT NULL,
    quantity INT NOT NULL DEFAULT 1,
    amount DECIMAL(10,2) NOT NULL DEFAULT 0,
    action VARCHAR(20) NOT NULL,
    expires_at DATETIME NOT NULL,
    created_by INT DEFAULT NULL,
    note VARCHAR(200) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    KEY idx_membership_orders_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS membership_lock_devices (
    id INT AUTO_INCREMENT PRIMARY KEY,
    user_id INT NOT NULL,
    device_hash CHAR(64) NOT NULL,
    node_id VARCHAR(10) DEFAULT NULL,
    device_name VARCHAR(100) NOT NULL DEFAULT '',
    bound_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE KEY uq_membership_lock_device (user_id, device_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS membership_lock_months (
    user_id INT NOT NULL,
    month CHAR(7) NOT NULL,
    starts_at DATETIME NOT NULL,
    ends_at DATETIME NOT NULL,
    PRIMARY KEY (user_id, month)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS membership_exit_slots (
    member_id VARCHAR(10) PRIMARY KEY,
    user_id INT NOT NULL,
    since DATETIME NOT NULL,
    last_seen DATETIME NOT NULL,
    kicked_at DATETIME DEFAULT NULL,
    KEY idx_membership_exit_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS print_share_licenses (
    user_id INT PRIMARY KEY,
    order_id INT DEFAULT NULL,
    expires_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4
