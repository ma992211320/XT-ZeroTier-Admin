CREATE TABLE IF NOT EXISTS project_connection_diagnostic_batches (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id INT UNSIGNED NOT NULL,
    desktop_token_id INT UNSIGNED NOT NULL,
    batch_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    first_started_at BIGINT UNSIGNED NOT NULL,
    received_at BIGINT UNSIGNED NOT NULL,
    expires_at BIGINT UNSIGNED NOT NULL,
    payload MEDIUMBLOB NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_project_connection_batch (desktop_token_id, batch_hash),
    KEY idx_project_connection_expiry (expires_at),
    KEY idx_project_connection_token_received (desktop_token_id, received_at),
    KEY idx_project_connection_user_time (user_id, first_started_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
