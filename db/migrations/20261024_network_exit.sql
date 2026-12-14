CREATE TABLE IF NOT EXISTS network_exits (
 id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
 network_id CHAR(16) NOT NULL,
 member_id CHAR(10) NOT NULL,
 kind VARCHAR(16) NOT NULL,
 ref_id INT NOT NULL,
 label VARCHAR(120) NOT NULL DEFAULT '',
 zt_ip VARCHAR(45) NOT NULL,
 subnet VARCHAR(50) NOT NULL,
 state VARCHAR(16) NOT NULL DEFAULT 'pending',
 message VARCHAR(250) NOT NULL DEFAULT '',
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE KEY uk_exit_member(network_id,member_id),
 KEY idx_exit_ref(kind,ref_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS network_exit_choices (
 network_id CHAR(16) NOT NULL,
 member_id CHAR(10) NOT NULL,
 exit_id INT NOT NULL,
 zt_ip VARCHAR(45) NOT NULL DEFAULT '',
 state VARCHAR(16) NOT NULL DEFAULT 'pending',
 message VARCHAR(250) NOT NULL DEFAULT '',
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(network_id,member_id),
 KEY idx_choice_exit(exit_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS exit_enroll_tokens (
 id INT NOT NULL AUTO_INCREMENT PRIMARY KEY,
 token_hash CHAR(64) NOT NULL,
 network_id INT NOT NULL,
 name VARCHAR(80) NOT NULL,
 expires_at DATETIME NOT NULL,
 used_at DATETIME DEFAULT NULL,
 server_id INT DEFAULT NULL,
 created_by INT DEFAULT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE KEY uk_exit_enroll_token(token_hash),
 KEY idx_exit_enroll_server(server_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
;
CREATE TABLE IF NOT EXISTS network_exit_traffic (
 month CHAR(7) NOT NULL,
 network_id CHAR(16) NOT NULL,
 member_id CHAR(10) NOT NULL,
 exit_id INT NOT NULL,
 up_bytes BIGINT UNSIGNED NOT NULL DEFAULT 0,
 down_bytes BIGINT UNSIGNED NOT NULL DEFAULT 0,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(month,network_id,member_id,exit_id),
 KEY idx_exit_traffic_member(member_id,month)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4
