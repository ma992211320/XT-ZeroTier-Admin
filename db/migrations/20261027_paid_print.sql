CREATE TABLE IF NOT EXISTS print_printers (
    id CHAR(32) PRIMARY KEY,
    owner_id INT NOT NULL,
    install_id CHAR(32) NOT NULL,
    printer_name VARCHAR(200) NOT NULL,
    unit_cents INT NOT NULL,
    active TINYINT NOT NULL DEFAULT 1,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE KEY uq_print_host (owner_id, install_id, printer_name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS print_jobs (
    id CHAR(32) PRIMARY KEY,
    payer_id INT NOT NULL,
    payer_token_id INT NOT NULL,
    owner_id INT NOT NULL,
    printer_id CHAR(32) NOT NULL,
    printer_name VARCHAR(200) NOT NULL,
    request_id CHAR(64) NOT NULL,
    digest CHAR(64) NOT NULL,
    pages INT NOT NULL,
    unit_cents INT NOT NULL,
    gross_cents BIGINT NOT NULL,
    fee_bps INT NOT NULL,
    fee_units BIGINT NOT NULL,
    income_units BIGINT NOT NULL,
    grant_hash CHAR(64) NOT NULL,
    expires_at DATETIME NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'authorized',
    document_name VARCHAR(200) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    resolved_by INT DEFAULT NULL,
    resolution_note VARCHAR(200) NOT NULL DEFAULT '',
    UNIQUE KEY uq_print_request (payer_id, request_id),
    KEY idx_print_owner (owner_id, created_at),
    KEY idx_print_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS print_income_remainders (
    user_id INT PRIMARY KEY,
    units INT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO settings (`key`, `value`) VALUES ('print_fee', '{"enabled":true,"bps":600}');
