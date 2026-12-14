@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Scanning CommonDll\error.log for the real authorization line, please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0scan-authline.ps1"
echo.
echo Done. Result also saved to: scan-authline-result.txt
pause
