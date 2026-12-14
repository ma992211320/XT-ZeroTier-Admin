; XT组网助手 —— Inno Setup 安装脚本（标准安装向导）
; 选择安装位置 → 安装（显示进度）→ 完成页勾选「立即打开」。
; 只支持 Windows 10/11 64 位：其他系统一打开就提示原因并退出。
; 软件内自动更新用 /SILENT 运行本安装包：不再询问，沿用原安装位置，装完自动重新打开。
; 编译：publish-meshhelper.sh（传入 /DMyAppVersion=x.y.z，先构建好 bin\XTMeshHelper.exe）

#ifdef MeshBeta
#define MyAppName "XT组网助手（测试版）"
#define PackagePrefix "测试版-"
#else
#define MyAppName "XT组网助手"
#define PackagePrefix ""
#endif
#ifndef MyAppVersion
#error "MyAppVersion must be supplied by the candidate build script"
#endif
#define MyAppExeName "XTMeshHelper.exe"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{9B3D7E52-4C18-4F6A-8D2E-61A7C0F59E34}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher=XT
DefaultDirName={autopf}\XTMeshHelper
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
DisableDirPage=no
DisableReadyPage=yes
OutputDir=OutputMeshHelper
OutputBaseFilename={#PackagePrefix}XT组网助手-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\meshhelper-icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
UninstallDisplayName={#MyAppName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=6.1
PrivilegesRequired=admin
CloseApplications=no
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Files]
Source: "{#RepoRoot}\bin\XTMeshHelper.exe"; DestDir: "{app}"; Flags: ignoreversion
; 智能分流内核（mihomo，GPL-3.0，说明和许可证随包附带）、地理数据和首次使用的规则集
Source: "redist\meshcore\*"; DestDir: "{app}\core"; Flags: ignoreversion recursesubdirs
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall
Source: "{#RepoRoot}\tools\windows-dns-candidate\Stop-Recover.cmd"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#RepoRoot}\tools\windows-dns-candidate\Stop-Recover.ps1"; DestDir: "{app}"; Flags: ignoreversion
#ifdef MeshBeta
Source: "{#RepoRoot}\tools\windows-dns-candidate\Beta-Readme.txt"; DestDir: "{app}"; Flags: ignoreversion
#endif

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装界面运行环境 WebView2（约 1 分钟）..."; \
  Check: WebView2NeedsInstall; Flags: waituntilterminated
; 后台：登录时以最高权限运行（不弹管理员确认），按网站上的选择切换出口路由
Filename: "{sys}\schtasks.exe"; \
  Parameters: "/Create /F /TN XTMeshHelperWatch /SC ONLOGON /RL HIGHEST /TR ""\""{app}\{#MyAppExeName}\"" --watch"""; \
  Flags: runhidden waituntilterminated; AfterInstall: ConfigureWatchRecovery
Filename: "{sys}\schtasks.exe"; Parameters: "/Run /TN XTMeshHelperWatch"; Flags: runhidden waituntilterminated
; 以普通用户身份打开，登录状态存在该用户目录下；静默更新时也会自动重新打开
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开 {#MyAppName}"; \
  Flags: nowait postinstall runasoriginaluser

[UninstallRun]
Filename: "{sys}\schtasks.exe"; Parameters: "/End /TN XTMeshHelperWatch"; \
  Flags: runhidden waituntilterminated; RunOnceId: "EndWatch"
Filename: "{sys}\schtasks.exe"; Parameters: "/Delete /F /TN XTMeshHelperWatch"; \
  Flags: runhidden waituntilterminated; RunOnceId: "DelWatch"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillApp"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im XTMeshCore.exe"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillCore"
; 撤掉本程序加过的出口路由，恢复直连
; Recovery runs in CurUninstallStepChanged and aborts uninstall on failure.

[UninstallDelete]
; 卸载干净：登录、设置、日志。ZeroTier 和它加入的网络保留。
Type: filesandordirs; Name: "{userappdata}\XTMeshHelper"; Check: CanDeleteMeshData

[Code]
procedure ConfigureWatchRecovery;
var
  Params: String;
  ResultCode: Integer;
begin
  Params := '-NoLogo -NoProfile -NonInteractive -Command "' +
    '$ErrorActionPreference = ''Stop''; ' +
    '$task = Get-ScheduledTask -TaskName ''XTMeshHelperWatch'' -TaskPath ''\''; ' +
    '$settings = $task.Settings; ' +
    '$settings.ExecutionTimeLimit = ''PT0S''; ' +
    '$settings.DisallowStartIfOnBatteries = $false; ' +
    '$settings.StopIfGoingOnBatteries = $false; ' +
    '$settings.RestartCount = 3; ' +
    '$settings.RestartInterval = ''PT1M''; ' +
    'Set-ScheduledTask -TaskName $task.TaskName -TaskPath $task.TaskPath -Settings $settings | Out-Null"';
  if not Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'), Params, '',
      SW_HIDE, ewWaitUntilTerminated, ResultCode) then
    Log('Unable to start PowerShell to configure XTMeshHelperWatch recovery: ' + IntToStr(ResultCode))
  else if ResultCode <> 0 then
    Log('Unable to configure XTMeshHelperWatch recovery: PowerShell exit ' + IntToStr(ResultCode));
end;

function CanDeleteMeshData: Boolean;
begin
  Result := not FileExists(ExpandConstant('{userappdata}\XTMeshHelper\dns-recovery.json'))
    and not FileExists(ExpandConstant('{userappdata}\XTMeshHelper\transport-routes.json'))
    and not FileExists(ExpandConstant('{userappdata}\XTMeshHelper\clash-recovery.json'))
    and not FileExists(ExpandConstant('{userappdata}\XTMeshHelper\timezone-recovery.json'));
end;
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  ResultCode: Integer;
begin
  if CurUninstallStep = usUninstall then
  begin
    Exec(ExpandConstant('{sys}\schtasks.exe'), '/End /TN XTMeshHelperWatch', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im XTMeshCore.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    if not Exec(ExpandConstant('{app}\{#MyAppExeName}'), '--clear', '', SW_HIDE, ewWaitUntilTerminated, ResultCode) then
      RaiseException('无法启动网络设置恢复，卸载已停止。请保留安装目录，右键以管理员身份运行 Stop-Recover.cmd 后重试。');
    if ResultCode <> 0 then
      RaiseException('DNS / 浏览器策略恢复失败，卸载已停止，恢复记录保留。请接回原网卡，右键以管理员身份运行 Stop-Recover.cmd 后重试。');
  end;
end;

// 安装包一打开就识别系统：只有 Windows 10/11 64 位才继续。
function InitializeSetup: Boolean;
var
  Sys: String;
begin
  Result := True;
  if GetWindowsVersion >= $0A000000 then
    Sys := 'Windows 10/11'
  else
    Sys := 'Windows 7/8';
  if IsWin64 then
    Sys := Sys + ' 64 位'
  else
    Sys := Sys + ' 32 位';
  if (GetWindowsVersion < $0A000000) or (not IsWin64) then
  begin
    SuppressibleMsgBox('当前系统：' + Sys + #13#10#13#10 +
      '{#MyAppName}只支持 Windows 10 / 11（64 位）。', mbError, MB_OK, IDOK);
    Result := False;
  end;
end;

function WebView2NeedsInstall: Boolean;
var
  Ver: string;
begin
  Result := True;
  if RegQueryStringValue(HKLM,
      'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
      'pv', Ver) and (Ver <> '') and (Ver <> '0.0.0.0') then
    Result := False
  else if RegQueryStringValue(HKLM,
      'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
      'pv', Ver) and (Ver <> '') and (Ver <> '0.0.0.0') then
    Result := False
  else if RegQueryStringValue(HKCU,
      'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
      'pv', Ver) and (Ver <> '') and (Ver <> '0.0.0.0') then
    Result := False;
end;

// 正在运行的窗口和后台会占用 exe，复制前先关掉；装完重新拉起的后台会按记录撤掉旧路由再重新应用。
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{sys}\schtasks.exe'), '/End /TN XTMeshHelperWatch', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im XTMeshCore.exe', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1000);
end;
