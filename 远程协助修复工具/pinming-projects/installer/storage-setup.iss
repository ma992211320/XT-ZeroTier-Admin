; XT项目管理 · 储存端 —— Inno Setup 安装脚本
; 装在存文件的专机上：注册 Windows 服务（LocalSystem、开机自启）+ 设置界面。
; 界面依赖 WebView2 Evergreen 运行时：安装时检测，缺失则静默安装内置引导器。
; 编译：ISCC.exe storage-setup.iss（先在仓库根目录构建好 bin\ 下的 exe）

#define MyAppName "XT项目管理 储存端"
; 测试版由 publish-beta.sh 用 /DMyAppVersion=CS1.0.x 传入，这里只是正式版的缺省值
#ifndef MyAppVersion
#define MyAppVersion "1.0.75"
#endif
#define MyAppExeName "PinmingProjectsStorage.exe"
#define MyServiceName "PinmingProjectsStorage"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{3F7C1D92-6B48-4E1A-9C55-8D2E4A7B0F63}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
DefaultDirName={autopf}\PinmingProjectsStorage
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
OutputDir=Output
OutputBaseFilename=XT项目管理-储存端-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
; 服务注册与 _系统 目录 ACL 都需要管理员
PrivilegesRequired=admin
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Files]
Source: "{#RepoRoot}\bin\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall

[Icons]
Name: "{group}\{#MyAppName}设置"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon
Name: "{group}\一键卸载 {#MyAppName}"; Filename: "{uninstallexe}"; Parameters: "/SILENT"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装 WebView2 运行时（设置界面依赖，约1分钟）..."; \
  Check: WebView2NeedsInstall; Flags: waituntilterminated
; 先清掉可能存在的旧服务登记（全新安装时会失败，Inno 忽略退出码），再注册。
; 这样升级和全新安装走同一条路径，不用分支判断。
Filename: "{app}\{#MyAppExeName}"; Parameters: "-uninstall"; \
  StatusMsg: "正在清理旧服务登记..."; Flags: runhidden waituntilterminated
Filename: "{app}\{#MyAppExeName}"; Parameters: "-install"; \
  StatusMsg: "正在注册储存端服务（开机自启）..."; Flags: runhidden waituntilterminated
; 向导安装和 /SILENT 自动更新都打开设置界面。
; runasoriginaluser：安装进程是管理员，界面仍以当前登录用户跑。
; 不要 skipifsilent：否则点「立即更新」后门面不会回来。
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开设置界面"; \
  Flags: nowait runasoriginaluser; Check: OpenUIAfterInstall

[UninstallRun]
; 顺序有讲究：服务和设置界面是同一个 exe，两边都占着文件。
; 先 net stop 干净地停服务（直接 taskkill 会触发服务的失败自动重启），
; 再 taskkill 收掉设置界面，最后让程序自己删服务登记和防火墙规则。
; 项目库目录是用户数据，一律不动。
Filename: "{cmd}"; Parameters: "/C net stop {#MyServiceName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "StopService"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillUI"
; -purge 只在这里加：[Run] 里升级前也会跑 -uninstall，那里不能删配置
Filename: "{app}\{#MyAppExeName}"; Parameters: "-uninstall -purge"; \
  Flags: runhidden waituntilterminated; RunOnceId: "RemoveService"

[Code]

// 另一个 Inno 安装的软件是否还装着（看它的卸载登记）。
function OtherInstalled(const AppGuid: String): Boolean;
var Key: String;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + AppGuid + '_is1';
  Result := RegKeyExists(HKLM64, Key) or RegKeyExists(HKLM32, Key) or RegKeyExists(HKCU, Key);
end;

// 卸载干净：ProgramData 里的配置和日志由程序 -uninstall 删（项目库永远保留）；这里删界面日志，
// 和用户端共用的登录、界面日志目录，用户端还装着就留给它。
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep <> usPostUninstall then Exit;
  DeleteFile(ExpandConstant('{localappdata}\PinmingProjects\ui.log'));
  if not OtherInstalled('{5A9E4C17-2D83-4F6B-8E10-7C3B9A5D2E48}') then begin
    DelTree(ExpandConstant('{localappdata}\PinmingProjects'), True, True, True);
    DelTree(ExpandConstant('{userappdata}\XT项目管理'), True, True, True);
  end;
end;
// 服务自动更新（/autoupdate=1）以 SYSTEM 身份在后台跑安装包：这时不能开界面，
// 原来开着的界面由新服务按 .reopen 标记在用户会话里重新打开。
function OpenUIAfterInstall: Boolean;
begin
  Result := ExpandConstant('{param:autoupdate|0}') <> '1';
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

// 服务正在跑的时候 exe 被占用，直接覆盖会失败并要求重启。
// 复制文件前先把服务和设置界面都停掉，升级就不用重启机器。
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{cmd}'), '/C net stop {#MyServiceName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  // 服务停止后句柄释放有延迟，等一下再复制文件
  Sleep(1500);
end;
