@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Running online-model unit tests (needs agent\PinmingLockAgent.ps1 next to tools\)...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0test-onlinemodel.ps1"
echo.
pause
