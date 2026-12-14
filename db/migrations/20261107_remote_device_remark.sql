-- Account-set remark for a bound remote device. Enrollment refreshes `name`
-- (the Windows hostname) and never touches `remark`.
ALTER TABLE remote_account_devices ADD COLUMN remark VARCHAR(160) NULL AFTER name;
