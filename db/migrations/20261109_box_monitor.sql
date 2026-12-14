-- Publish after the first Windows installer is present in downloads/.
INSERT IGNORE INTO box_apps
(app_key, name, summary, icon, os_note, category, file_kind, file_prefix, access, reg_key, exe_name, sso, sort_order, is_active)
VALUES
('monitor', 'XT监控助手', 'ONVIF 摄像机发现、实时预览、录像与回放', '/public/images/box/monitor.svg',
 'Windows 10 / 11 64 位', 'client', 'setup', 'XTMonitor-Setup-', 'public', 'XTMonitor_is1', 'XTMonitor.exe', 1, 80, 1);
