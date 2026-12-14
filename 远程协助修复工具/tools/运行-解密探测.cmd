@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo ============================================
echo  品茗解密探测 probe-decrypt.ps1
echo  日志会实时写到桌面 pm_decrypt_probe.txt
echo ============================================
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0probe-decrypt.ps1"
echo.
echo ============================================
echo  脚本已结束（若上面窗口一闪而过是发生了原生崩溃，
echo  请查看桌面 pm_decrypt_probe.txt 停在了哪一步）。
echo ============================================
pause
