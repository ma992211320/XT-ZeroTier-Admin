@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Probing local 7800 endpoints, please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0probe-7800-live.ps1"
echo.
echo Done. Result also saved to: probe-7800-result.txt
pause
