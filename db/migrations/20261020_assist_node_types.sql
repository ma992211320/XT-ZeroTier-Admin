CREATE TABLE IF NOT EXISTS assist_node_types (
 node_id CHAR(10) NOT NULL PRIMARY KEY,
 node_type VARCHAR(16) NOT NULL DEFAULT 'customer',
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO assist_node_types (node_id,node_type)
 SELECT DISTINCT node_id,'employee' FROM assist_devices WHERE access_type='employee';
