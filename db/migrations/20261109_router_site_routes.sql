CREATE TABLE IF NOT EXISTS router_site_routes (
    router_id INT NOT NULL,
    network_id CHAR(16) NOT NULL,
    lan VARCHAR(18) NOT NULL,
    target VARCHAR(18) NOT NULL,
    gateway VARCHAR(15) NOT NULL,
    managed TINYINT NOT NULL DEFAULT 1,
    published TINYINT NOT NULL DEFAULT 0,
    PRIMARY KEY (router_id, network_id),
    UNIQUE KEY site_route_target (network_id, target)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
