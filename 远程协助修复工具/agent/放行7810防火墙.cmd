@echo off
chcp 65001 >nul
echo 在锁主机上以管理员运行：放行 Agent 的 7810 入站（不影响已开着的 Agent 窗口）。
echo.
netsh advfirewall firewall delete rule name="PinmingLockAgent 7810" >nul 2>&1
netsh advfirewall firewall add rule name="PinmingLockAgent 7810" dir=in action=allow protocol=TCP localport=7810 profile=any
if errorlevel 1 (
  echo 添加失败，请确认本窗口是【管理员】。
) else (
  echo 已放行 TCP 7810。回到协助端点一次「开始检测」，不必重启 Agent。
)
echo.
pause
