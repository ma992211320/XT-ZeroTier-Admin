@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Collecting lock log samples, please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0dump-loglines.ps1"
echo.
echo Done. Result also saved to: dump-loglines-result.txt
pause
