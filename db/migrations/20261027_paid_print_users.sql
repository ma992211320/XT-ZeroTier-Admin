CREATE TABLE IF NOT EXISTS print_printer_users (
    printer_id CHAR(32) NOT NULL,
    user_id INT NOT NULL,
    owner_id INT NOT NULL,
    added_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (printer_id, user_id),
    KEY idx_print_users_owner (owner_id, last_seen_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO print_printer_users (printer_id, user_id, owner_id, added_at, last_seen_at)
    SELECT printer_id, payer_id, owner_id, MIN(created_at), MAX(created_at) FROM print_jobs GROUP BY printer_id, payer_id, owner_id
