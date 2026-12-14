@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Locating official connection log (IP + machine name), please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0find-online-source.ps1"
echo.
echo Done. Result also saved to: find-online-source-result.txt
pause
