; XT网络锁助手 —— Inno Setup 安装脚本（标准安装向导）
; 选择安装位置 → 安装（显示进度）→ 完成页勾选「立即打开」。
; 只支持 Windows 10/11 64 位：其他系统一打开就提示原因并退出。
; 软件内自动更新用 /SILENT 运行本安装包：不再询问，沿用原安装位置，装完自动重新打开。
; 编译：publish-lockhelper.sh（传入 /DMyAppVersion=x.y.z，先构建好 bin\XTLockHelper.exe）

#define MyAppName "XT网络锁助手"
#ifndef MyAppVersion
#error "MyAppVersion must be supplied by the candidate build script"
#endif
#define MyAppExeName "XTLockHelper.exe"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{5C2E8F14-7A39-4B6D-9E21-0D84F3A6B7C9}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher=XT
DefaultDirName={autopf}\XTLockHelper
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
DisableDirPage=no
DisableReadyPage=yes
OutputDir=OutputLockHelper
OutputBaseFilename=XT网络锁助手-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\lockhelper-icon.ico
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
Source: "{#RepoRoot}\bin\XTLockHelper.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装界面运行环境 WebView2（约 1 分钟）..."; \
  Check: WebView2NeedsInstall; Flags: waituntilterminated
; 后台检查：登录时以最高权限运行（不弹管理员确认），到期或账号换到别的电脑时自动恢复配置
Filename: "{sys}\schtasks.exe"; \
  Parameters: "/Create /F /TN XTLockHelperWatch /SC ONLOGON /RL HIGHEST /TR ""\""{app}\{#MyAppExeName}\"" --watch"""; \
  Flags: runhidden waituntilterminated
Filename: "{sys}\schtasks.exe"; Parameters: "/Run /TN XTLockHelperWatch"; Flags: runhidden waituntilterminated
; 以普通用户身份打开，登录状态存在该用户目录下；静默更新时也会自动重新打开
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开 {#MyAppName}"; \
  Flags: nowait postinstall runasoriginaluser

[UninstallRun]
Filename: "{sys}\schtasks.exe"; Parameters: "/Delete /F /TN XTLockHelperWatch"; \
  Flags: runhidden waituntilterminated; RunOnceId: "DelWatch"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillApp"
; 卸载干净：改过的锁配置还原、删下载的配置程序、退出网络锁网络、卸载本助手装的品茗盒子，再删本助手数据。ZeroTier 保留。
Filename: "{app}\{#MyAppExeName}"; Parameters: "--uninstall-cleanup"; \
  Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "Restore"

[Code]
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
      '{#MyAppName}只支持 Windows 10 / 11（64 位）。' + #13#10 +
      '其他系统请联系客服人工配置。', mbError, MB_OK, IDOK);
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

// 正在运行的助手会占用 exe，复制前先关掉。
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1000);
  // 1.0.0–1.0.2 用的是简易安装器：它的 unins000.exe 不是 Inno 的，先删掉，免得占用卸载程序名
  if FileExists(ExpandConstant('{app}\unins000.exe')) and not FileExists(ExpandConstant('{app}\unins000.dat')) then
    DeleteFile(ExpandConstant('{app}\unins000.exe'));
end;

// 清理简易安装器留下的卸载项（快捷方式与新的同名，已被覆盖）。
procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    RegDeleteKeyIncludingSubkeys(HKLM64, 'Software\Microsoft\Windows\CurrentVersion\Uninstall\XTLockHelper');
  end;
end;
