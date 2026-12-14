@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo 请在【锁主机】上以管理员身份运行本脚本。
echo 启动后不要关闭窗口。
echo.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0PinmingLockAgent.ps1"
echo.
pause
