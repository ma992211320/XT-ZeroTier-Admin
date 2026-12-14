CREATE TABLE IF NOT EXISTS router_devices (
 id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
 user_id INT NOT NULL,
 address CHAR(10) NOT NULL,
 name VARCHAR(100) NOT NULL,
 token_hash CHAR(64) NOT NULL,
 config_json TEXT NOT NULL,
 config_rev INT NOT NULL DEFAULT 1,
 applied_rev INT NOT NULL DEFAULT 0,
 status_json MEDIUMTEXT NOT NULL,
 update_requested INT NOT NULL DEFAULT 0,
 revoked_at DATETIME DEFAULT NULL,
 last_seen_at DATETIME DEFAULT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE KEY uk_router_address(address),
 UNIQUE KEY uk_router_token(token_hash),
 KEY idx_router_owner(user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS router_network_access (
 router_id INT NOT NULL,
 network_id CHAR(16) NOT NULL,
 authorized TINYINT NOT NULL DEFAULT 0,
 PRIMARY KEY(router_id,network_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS router_traffic_streams (
 router_id INT NOT NULL,
 stream_id CHAR(32) NOT NULL,
 last_sequence BIGINT NOT NULL DEFAULT 0,
 PRIMARY KEY(router_id,stream_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS router_console_requests (
 id CHAR(32) NOT NULL PRIMARY KEY,
 router_id INT NOT NULL,
 request_json MEDIUMTEXT NOT NULL,
 response_json MEDIUMTEXT DEFAULT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 KEY idx_router_requests(router_id,created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS router_console_sessions (
 token_hash CHAR(64) NOT NULL PRIMARY KEY,
 router_id INT NOT NULL,
 cookies_json TEXT NOT NULL,
 expires_at DATETIME NOT NULL,
 used_at DATETIME DEFAULT NULL,
 KEY idx_console_expiry(expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
