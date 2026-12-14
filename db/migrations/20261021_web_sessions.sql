CREATE TABLE IF NOT EXISTS web_login_sessions (
 session_hash CHAR(64) NOT NULL PRIMARY KEY,
 user_id INT NOT NULL,
 ip_address VARCHAR(45) NOT NULL DEFAULT '',
 user_agent VARCHAR(255) NOT NULL DEFAULT '',
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 revoked_at DATETIME DEFAULT NULL,
 KEY user_sessions(user_id,revoked_at,last_seen_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
