CREATE TABLE IF NOT EXISTS box_relay_events (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    network_id CHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    node_id CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    event_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    incident_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    occurred_at BIGINT UNSIGNED NOT NULL,
    received_at BIGINT UNSIGNED NOT NULL,
    kind VARCHAR(24) CHARACTER SET ascii NOT NULL,
    peer_id CHAR(10) CHARACTER SET ascii NOT NULL,
    relay_id CHAR(10) CHARACTER SET ascii DEFAULT NULL,
    reason VARCHAR(24) CHARACTER SET ascii DEFAULT NULL,
    latency_ms INT UNSIGNED DEFAULT NULL,
    UNIQUE KEY uq_box_relay_event(network_id,node_id,event_id),
    KEY idx_box_relay_timeline(network_id,id),
    KEY idx_box_relay_node_expiry(node_id,received_at),
    KEY idx_box_relay_incident(network_id,node_id,incident_id,id),
    KEY idx_box_relay_expiry(received_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS box_relay_event_days (
    network_id CHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    node_id CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    day_start BIGINT UNSIGNED NOT NULL,
    kind VARCHAR(24) CHARACTER SET ascii NOT NULL,
    event_count INT UNSIGNED NOT NULL DEFAULT 0,
    PRIMARY KEY(network_id,day_start,node_id,kind), KEY idx_box_relay_day_expiry(day_start)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS box_relay_diagnoses (
    network_id CHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    node_id CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    incident_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at BIGINT UNSIGNED NOT NULL,
    ready_at BIGINT UNSIGNED NOT NULL,
    claimed_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
    state VARCHAR(12) CHARACTER SET ascii NOT NULL DEFAULT 'pending',
    facts_json TEXT, result_json TEXT,
    PRIMARY KEY(network_id,node_id,incident_id),
    KEY idx_box_relay_diagnosis_queue(state,ready_at),
    KEY idx_box_relay_diagnosis_history(network_id,created_at), KEY idx_box_relay_diagnosis_expiry(created_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS box_relay_ai_budget (
    id TINYINT UNSIGNED PRIMARY KEY, day_start BIGINT UNSIGNED NOT NULL DEFAULT 0,
    calls SMALLINT UNSIGNED NOT NULL DEFAULT 0, lease_until BIGINT UNSIGNED NOT NULL DEFAULT 0
) ENGINE=InnoDB;
INSERT IGNORE INTO box_relay_ai_budget(id) VALUES(1);

CREATE TABLE IF NOT EXISTS box_relay_event_budgets (
    node_id CHAR(10) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
    day_start BIGINT UNSIGNED NOT NULL,
    accepted SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    minute_start BIGINT UNSIGNED NOT NULL DEFAULT 0,
    requests SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    KEY idx_box_relay_budget_expiry(day_start)
) ENGINE=InnoDB;
