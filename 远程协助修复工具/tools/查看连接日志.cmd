@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo Dumping CommonDll\LogFiles (candidate connection logs), please wait...
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0dump-connfiles.ps1"
echo.
echo Done. Result also saved to: dump-connfiles-result.txt
pause
