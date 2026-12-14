; XT远程打印 —— Inno Setup 安装脚本
; 打印机电脑和外面的电脑装同一个包：注册 Windows 服务（LocalSystem、开机自启）+ 设置界面。
; 包里带三份程序，安装时按系统选一份，统一装成 XTRemotePrint.exe：
;   Win10 及以上 64 位：普通版（共享 + 使用远程打印机，WebView2 界面，缺 WebView2 时静默安装）
;   Win7/8/8.1 64 位：Win7 版 x64（只有共享端，设置界面在浏览器里）
;   32 位系统：Win7 版 x86
; 新版 Go 和 WebView2 都不支持 Win7/8，所以 Win7 版用 Go 1.20 单独编译（build-print7.sh）。
; 编译：ISCC.exe print-setup.iss（先构建好 bin\XTRemotePrint.exe 和 bin\XTRemotePrint7-x64/x86.exe）

#define MyAppName "XT远程打印"
; 测试版由 publish-print-beta.sh 用 /DMyAppVersion=CS1.0.x 传入，这里只是正式版的缺省值
#ifndef MyAppVersion
#define MyAppVersion "1.0.0"
#endif
#define MyAppExeName "XTRemotePrint.exe"
#define MyServiceName "XTRemotePrint"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{8B4E2C71-5D93-4F0A-A6E8-3C1F9B72D405}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
DefaultDirName={autopf}\XTRemotePrint
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
OutputDir=Output
OutputBaseFilename=XT远程打印-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\print-icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=6.1
PrivilegesRequired=admin
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Files]
Source: "{#RepoRoot}\bin\XTRemotePrint.exe"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion; Check: IsNewWindows
Source: "{#RepoRoot}\bin\XTRemotePrint7-x64.exe"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion; Check: IsLegacy64
Source: "{#RepoRoot}\bin\XTRemotePrint7-x86.exe"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion; Check: IsLegacy32
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall
; PDF 模式：Mac 等没有打印机驱动的使用端发 PDF 来，用 SumatraPDF 静默打印（GPLv3，原样附带）
Source: "redist\sumatra\x64\SumatraPDF.exe"; DestDir: "{app}\pdf"; Flags: ignoreversion; Check: Is64BitInstallMode
Source: "redist\sumatra\x86\SumatraPDF.exe"; DestDir: "{app}\pdf"; Flags: ignoreversion; Check: not Is64BitInstallMode
Source: "redist\sumatra\README.txt"; DestDir: "{app}\pdf"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon
Name: "{group}\卸载 {#MyAppName}"; Filename: "{uninstallexe}"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装 WebView2 运行时（设置界面依赖，约1分钟）..."; \
  Check: WebView2NeedsInstall; Flags: waituntilterminated
; -install 已存在时只更新路径并启动，升级和全新安装走同一条路径
Filename: "{app}\{#MyAppExeName}"; Parameters: "-install"; \
  StatusMsg: "正在注册后台服务（开机自启）..."; Flags: runhidden waituntilterminated
; 界面要管理员，安装程序本身已是管理员，直接拉起即可
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开 XT远程打印"; \
  Flags: nowait postinstall; Check: OpenUIAfterInstall

[UninstallRun]
; 先停服务，再收掉界面，最后让程序删服务登记、远程打印机和防火墙规则。
Filename: "{cmd}"; Parameters: "/C net stop {#MyServiceName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "StopService"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im {#MyAppExeName}"; \
  Flags: runhidden waituntilterminated; RunOnceId: "KillUI"
Filename: "{app}\{#MyAppExeName}"; Parameters: "-uninstall"; \
  Flags: runhidden waituntilterminated; RunOnceId: "RemoveService"

[Code]
// 清空目录，只留 Keep 这一个文件（本机设备身份：购买的授权按它认电脑，删了重装会被当成换电脑）。
procedure ClearDirExcept(const Dir, Keep: String);
var R: TFindRec; P: String;
begin
  if not DirExists(Dir) then Exit;
  if not FileExists(AddBackslash(Dir) + Keep) then begin DelTree(Dir, True, True, True); Exit; end;
  if FindFirst(AddBackslash(Dir) + '*', R) then
  try
    repeat
      if (R.Name <> '.') and (R.Name <> '..') and (CompareText(R.Name, Keep) <> 0) then begin
        P := AddBackslash(Dir) + R.Name;
        if R.Attributes and FILE_ATTRIBUTE_DIRECTORY <> 0 then DelTree(P, True, True, True) else DeleteFile(P);
      end;
    until not FindNext(R);
  finally
    FindClose(R);
  end;
end;

// 卸载干净：设置、登录、日志、驱动缓存都在这个目录（每个版本各用各的），只留本机设备身份 install-id。
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then ClearDirExcept(ExpandConstant('{commonappdata}\XTRemotePrint'), 'install-id');
end;
// Win10 及以上的 64 位系统装普通版，其余（Win7/8/8.1、32 位系统）装 Win7 版。
function IsNewWindows: Boolean;
begin
  Result := (GetWindowsVersion >= $0A000000) and Is64BitInstallMode;
end;

function IsLegacy64: Boolean;
begin
  Result := (not IsNewWindows) and Is64BitInstallMode;
end;

function IsLegacy32: Boolean;
begin
  Result := not Is64BitInstallMode;
end;

// 服务自动更新（/autoupdate=1）以 SYSTEM 身份在后台跑安装包，这时不开界面。
function OpenUIAfterInstall: Boolean;
begin
  Result := ExpandConstant('{param:autoupdate|0}') <> '1';
end;

function WebView2NeedsInstall: Boolean;
var
  Ver: string;
begin
  // Win7 版不用 WebView2（设置界面在浏览器里），微软的 WebView2 也装不上 Win7
  if not IsNewWindows then
  begin
    Result := False;
    Exit;
  end;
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

// 服务正在跑时 exe 被占用，复制文件前先停服务和界面，升级不用重启机器。
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  Exec(ExpandConstant('{cmd}'), '/C net stop {#MyServiceName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '',
       SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1500);
end;
