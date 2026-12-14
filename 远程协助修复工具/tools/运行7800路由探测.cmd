@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Probing 7800 API routes, please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0probe-7800-routes.ps1"
echo.
echo Done. Result also saved to: probe-7800-routes-result.txt
pause
