@echo off
chcp 65001 >nul
cd /d "%~dp0"
start "" powershell.exe -STA -NoProfile -ExecutionPolicy Bypass -File "%~dp0RemoteAssist.ps1"
