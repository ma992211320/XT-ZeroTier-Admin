; XT盒子 —— Inno Setup 安装脚本（标准安装向导）
; 选择安装位置 → 安装（显示进度）→ 完成页勾选「立即打开」。
; 只支持 Windows 10/11 64 位：其他系统一打开就提示原因并退出。
; 盒子内自动更新用 /SILENT 运行本安装包：不再询问，沿用原安装位置，装完自动重新打开。
; 编译：publish-xtbox.sh（传入 /DMyAppVersion=x.y.z，先构建好 bin\XTBox.exe）

#define MyAppName "XT盒子"
#ifndef MyAppVersion
#error "MyAppVersion must be supplied by the candidate build script"
#endif
#define MyAppExeName "XTBox.exe"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{50D71CBD-3C22-4B81-B02D-A7BD5BF23C07}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher=XT
DefaultDirName={autopf}\XTBox
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
DisableDirPage=no
DisableReadyPage=yes
OutputDir=OutputXTBox
OutputBaseFilename=XT盒子-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\xtbox-icon.ico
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
#ifdef XTEmbeddedEngine
Source: "xt-engine\*"; DestDir: "{pf64}\XTRemoteEngine"; Flags: ignoreversion recursesubdirs createallsubdirs
#endif
Source: "{#RepoRoot}\bin\XTBox.exe"; DestDir: "{app}"; Flags: ignoreversion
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
; 以普通用户身份打开，登录状态存在该用户目录下；静默更新时也会自动重新打开
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开 {#MyAppName}"; \
  Flags: nowait postinstall runasoriginaluser

[UninstallRun]
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillApp"

[UninstallDelete]
; 下载缓存；登录状态在用户目录，留着重装后不用再登录
Type: filesandordirs; Name: "{localappdata}\XTBox\downloads"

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

// 正在运行的盒子会占用 exe，复制前先关掉（自动更新时盒子已自己退出）。
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(800);
end;
