-- Prepared migration; not automatically applied or exposed through routes.
CREATE TABLE IF NOT EXISTS remote_enrollment_challenges (
 nonce CHAR(64) NOT NULL PRIMARY KEY,
 user_id BIGINT NOT NULL,
 device_id VARCHAR(16) NOT NULL,
 public_key VARCHAR(44) NOT NULL,
 expires_at BIGINT NOT NULL,
 consumed_at BIGINT NULL,
 INDEX remote_enrollment_expiry (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS remote_account_devices (
 device_id VARCHAR(16) NOT NULL PRIMARY KEY,
 user_id BIGINT NOT NULL,
 public_key VARCHAR(44) NOT NULL,
 name VARCHAR(160) NOT NULL,
 created_at BIGINT NOT NULL,
 updated_at BIGINT NOT NULL,
 INDEX remote_account_owner (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
