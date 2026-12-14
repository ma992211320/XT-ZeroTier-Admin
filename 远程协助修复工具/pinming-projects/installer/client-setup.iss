; XT项目管理 · 用户端 —— Inno Setup 安装脚本
; 装在成员电脑上：普通桌面程序，开机自启可选。
; 依赖 WebView2 Evergreen 运行时：安装时检测，缺失则静默安装内置引导器。
; 编译：ISCC.exe client-setup.iss（先在仓库根目录构建好 bin\ 下的 exe）

#define MyAppName "XT项目管理 用户端"
; 测试版由 publish-beta.sh 用 /DMyAppVersion=CS1.0.x 传入，这里只是正式版的缺省值
#ifndef MyAppVersion
#define MyAppVersion "1.0.78"
#endif
#define MyAppExeName "PinmingProjectsClient.exe"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{5A9E4C17-2D83-4F6B-8E10-7C3B9A5D2E48}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
DefaultDirName={autopf}\PinmingProjectsClient
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
OutputDir=Output
OutputBaseFilename=XT项目管理-用户端-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
; 用户端不碰服务和 ACL，装到 Program Files 需要管理员，
; 但自动更新时是当前用户静默升级，所以降级为 lowest + 用户目录会更顺。
; 这里仍选 admin：多人共用一台机器时装一份大家都能用。
PrivilegesRequired=admin
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Files]
Source: "{#RepoRoot}\bin\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon
Name: "{group}\一键卸载 {#MyAppName}"; Filename: "{uninstallexe}"; Parameters: "/SILENT"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"
Name: "autostart"; Description: "开机自动启动"; Flags: unchecked

[Registry]
Root: HKLM; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; \
  ValueType: string; ValueName: "PinmingProjectsClient"; \
  ValueData: """{app}\{#MyAppExeName}"""; \
  Flags: uninsdeletevalue; Tasks: autostart
; 没勾自启时要把上一次装留下的自启项清掉，否则取消勾选不生效
Root: HKLM; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; \
  ValueType: none; ValueName: "PinmingProjectsClient"; \
  Flags: deletevalue uninsdeletevalue; Check: NoAutostart
; Windows WebDAV 默认约 50MB，工程文件经常更大
Root: HKLM; Subkey: "SYSTEM\CurrentControlSet\Services\WebClient\Parameters"; \
  ValueType: dword; ValueName: "FileSizeLimitInBytes"; ValueData: "4294967295"; \
  Flags: uninsdeletevalue
; 给大目录的属性列表留出空间，保留管理员已配置的上限。
Root: HKLM; Subkey: "SYSTEM\CurrentControlSet\Services\WebClient\Parameters"; \
  ValueType: dword; ValueName: "FileAttributesLimitInBytes"; ValueData: "16777216"; \
  Flags: createvalueifdoesntexist

[Run]
Filename: "{sys}\sc.exe"; Parameters: "config WebClient start= auto"; Flags: runhidden skipifdoesntexist
Filename: "{sys}\sc.exe"; Parameters: "start WebClient"; Flags: runhidden skipifdoesntexist
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装 WebView2 运行时（界面依赖，约1分钟）..."; \
  Check: WebView2NeedsInstall; Flags: waituntilterminated
Filename: "{app}\{#MyAppExeName}"; Description: "立即运行 {#MyAppName}"; \
  Flags: nowait runasoriginaluser

[UninstallRun]
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillClient"
; 删掉「此电脑 → 网络位置」里本程序建的 XT- 入口（只动带标记的），WebClient 恢复 Windows 默认的手动启动
Filename: "{app}\{#MyAppExeName}"; Parameters: "--uninstall-cleanup"; \
  Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "RemovePlaces"
Filename: "{sys}\sc.exe"; Parameters: "config WebClient start= demand"; \
  Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "WebClientDefault"

[Code]

// 另一个 Inno 安装的软件是否还装着（看它的卸载登记）。
function OtherInstalled(const AppGuid: String): Boolean;
var Key: String;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + AppGuid + '_is1';
  Result := RegKeyExists(HKLM64, Key) or RegKeyExists(HKLM32, Key) or RegKeyExists(HKCU, Key);
end;

// 卸载干净：本程序的配置、日志、网络位置占位目录。和储存端共用的登录、界面日志目录，储存端还装着就留给它。
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep <> usPostUninstall then Exit;
  DelTree(ExpandConstant('{userappdata}\PinmingProjects'), True, True, True);
  DelTree(ExpandConstant('{localappdata}\PinmingProjects\places'), True, True, True);
  DeleteFile(ExpandConstant('{localappdata}\PinmingProjects\place.json'));
  if not OtherInstalled('{3F7C1D92-6B48-4E1A-9C55-8D2E4A7B0F63}') then begin
    DelTree(ExpandConstant('{localappdata}\PinmingProjects'), True, True, True);
    DelTree(ExpandConstant('{userappdata}\XT项目管理'), True, True, True);
  end;
end;
// 检测 WebView2 Evergreen 运行时是否已安装（机器级或用户级）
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

function NoAutostart: Boolean;
begin
  Result := not WizardIsTaskSelected('autostart');
end;

// 升级时程序可能开着，exe 被占用会导致覆盖失败
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(800);
end;
