# Build a sample PM service log (GBK/Default encoding) and run the agent in -TestLog mode.
# Chinese chars are composed from code points so this file stays pure ASCII.
$ErrorActionPreference = 'Stop'

$dir = Join-Path $env:TEMP 'pmtest'
$logDir = Join-Path $dir 'log'
$dllDir = Join-Path $dir 'CommonDll'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
New-Item -ItemType Directory -Force -Path $dllDir | Out-Null

# error.log 明文样本：softid 19 授权10到期2028-05-27；softid 1 授权10永久；softid 261 授权10到期2028
$authLine = '2026.8.27 12:37:39 xxx {"Msg":"ok","Success":true,"Code":0,"Item":"True||PMS-N00001|10000001|19,10,2028-05-27;1,10,9999-12-31;261,10,2028-05-27|1,51,1,4,10,3709,36135","TotalCount":0}'
[IO.File]::WriteAllText((Join-Path $dllDir 'error.log'), $authLine, [Text.Encoding]::Default)

$colon = [string][char]0xFF1A                     # full-width colon
$user = [string][char]0x7528 + [char]0x6237       # yong hu
$applyToken = ([string][char]0x7533 + [char]0x8BF7) + 'Token'  # shen qing Token
$firstLogin = $user + [char]0x9996 + [char]0x6B21 + [char]0x767B + [char]0x5F55   # yong hu shou ci deng lu
$notOnline = $user + [char]0x4E0D + [char]0x5728 + [char]0x7EBF + '(Session' + [char]0x4E0D + [char]0x5B58 + [char]0x5728 + ')'  # yong hu bu zai xian(Session bu cun zai)

$tk = ' PMSoft.NetServer.Bll.Controllers.TokenController - '
$sm = ' PMSoft.DogVerifyAPI.Lib.SessionManager - '

# 会话模型验证场景（窗口默认30分钟，最新事件=08:45，阈值=08:15）：
#  A DEMO-PC-03(softid19) 登录 08:24/08:40 -> 在线
#  B DEMO-PC-02(softid19) 登录 08:37       -> 在线
#  C DEMO-PC-04(softid19) 登录 08:20，08:45 判定不在线 -> 已下线（应排除）
#  D PC-OFFICE-02(softid51)   登录 08:30       -> 在线
# 期望：softid19 在线2台(DEMO0003,DEMO0004)，softid51 在线1台。
$lines = @(
    ('2026-08-27 08:24:19,189 [141] INFO ' + $tk + $user + ',DEMO-PC-03 ' + $applyToken + $colon + 'cccccccccccccccccccccccccccccccc@softid@19@pss_100'),
    ('2026-08-27 08:24:19,190 [141] INFO ' + $sm + $firstLogin + $colon + 'cccccccccccccccccccccccccccccccc@softid@19@pss_100'),
    '2026-08-27 08:24:19,232 [141] INFO  PMSoft.DogVerifyAPI.Lib.DogManager - LockCode: PMS-N00001',
    '2026-08-27 08:24:19,284 [141] INFO  PMSoft.DogVerifyAPI.Lib.DogManager - LockSerial: 10000001',
    ('2026-08-27 08:40:19,754 [141] INFO ' + $tk + $user + ',DEMO-PC-03 ' + $applyToken + $colon + 'cccccccccccccccccccccccccccccccc@softid@19@pss_100'),
    ('2026-08-27 08:37:00,000 [55] INFO ' + $tk + $user + ',DEMO-PC-02 ' + $applyToken + $colon + 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@19@pss_200'),
    ('2026-08-27 08:37:00,001 [55] INFO ' + $sm + $firstLogin + $colon + 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@softid@19@pss_200'),
    ('2026-08-27 08:20:00,000 [70] INFO ' + $tk + $user + ',DEMO-PC-04 ' + $applyToken + $colon + 'dddddddddddddddddddddddddddddddd@softid@19@pss_300'),
    ('2026-08-27 08:20:00,001 [70] INFO ' + $sm + $firstLogin + $colon + 'dddddddddddddddddddddddddddddddd@softid@19@pss_300'),
    ('2026-08-27 08:45:00,000 [70] WARN ' + $sm + $notOnline + $colon + 'dddddddddddddddddddddddddddddddd@softid@19@pss_300'),
    ('2026-08-27 08:30:01,100 [141] INFO ' + $tk + $user + ',PC-OFFICE-02 ' + $applyToken + $colon + 'aabbccdd@softid@51@pss_777'),
    ('2026-08-27 08:30:01,101 [141] INFO ' + $sm + $firstLogin + $colon + 'aabbccdd@softid@51@pss_777')
)
[IO.File]::WriteAllLines((Join-Path $logDir 'log_20260827.log'), $lines, [Text.Encoding]::Default)
Write-Host "sample log written to $logDir"

$agent = Join-Path (Split-Path $PSScriptRoot -Parent) 'agent\PinmingLockAgent.ps1'
& powershell -NoProfile -ExecutionPolicy Bypass -File $agent -InstallDir $dir -TestLog
