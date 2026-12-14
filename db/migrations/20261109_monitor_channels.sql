CREATE TABLE IF NOT EXISTS monitor_channels (
    id CHAR(32) NOT NULL PRIMARY KEY,
    user_id INT NOT NULL,
    router_id INT NOT NULL,
    network_id CHAR(16) NOT NULL,
    address VARCHAR(15) NOT NULL,
    port INT NOT NULL,
    UNIQUE KEY monitor_camera_scope (user_id,router_id,network_id,address,port)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
