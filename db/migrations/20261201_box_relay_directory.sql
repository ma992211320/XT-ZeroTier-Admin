CREATE TABLE IF NOT EXISTS box_relay_devices (
    network_id CHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    node_id CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    ip VARCHAR(15) NOT NULL DEFAULT '',
    public_key CHAR(64) NOT NULL DEFAULT '',
    token_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin DEFAULT NULL,
    previous_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin DEFAULT NULL,
    issued_at BIGINT NOT NULL DEFAULT 0,
    expires_at BIGINT NOT NULL DEFAULT 0,
    previous_expiry BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY(network_id,node_id), KEY(token_hash), KEY(previous_hash), KEY(expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4
