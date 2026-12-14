@echo off
setlocal
chcp 65001 >nul
cd /d "%~dp0"
where py.exe >nul 2>nul
if errorlevel 1 goto no_python
py -3 -X utf8 launch.py
if errorlevel 1 pause
exit /b
:no_python
echo Python 3.10+ is required. Install the Python launcher, then start again.
pause
exit /b 1
