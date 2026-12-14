@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0"
if errorlevel 1 (
    echo Cannot open the client directory. Extract the ZIP to a writable folder.
    pause
    exit /b 1
)
if not exist "%~dp0xt-build.exe" (
    echo Missing xt-build.exe. Extract the complete client package first.
    pause
    exit /b 1
)
if not exist "%~dp0agent.json" (
    echo Missing pairing file: agent.json
    echo Copy your private agent.json into this directory, then start again.
    echo Missing pairing file agent.json.>"%~dp0startup-error.log"
    pause
    exit /b 1
)
echo Starting XT Build Relay. Keep this window open.
echo The client will first check and prepare the Windows compiler environment.
echo After the compiler check, it will wait for build tasks.
"%~dp0xt-build.exe" agent --config "%~dp0agent.json"
set "XT_BUILD_EXIT_CODE=%ERRORLEVEL%"
echo Client exited with code %XT_BUILD_EXIT_CODE%. Keep any error messages above.
popd
pause
exit /b %XT_BUILD_EXIT_CODE%
