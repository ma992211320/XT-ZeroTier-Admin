; XT远程打印收费版服务端 —— Inno Setup 安装脚本（接打印机的电脑装：共享打印机、收款、用户列表）
; 与免费版、收费版用户端独立：AppId、安装目录、服务名 XTPaidPrint、数据目录都不同，可以装在同一台电脑。
; AppId、服务名沿用收费版 1.0.0，旧版直接覆盖升级。
; 只支持 Win10/11 64 位。程序自身不自动更新，由 XT盒子 检查并安装新版。
; 编译：publish-print-paid-beta.sh（先构建 bin\XTPaidPrint.exe）

#define MyAppName "XT远程打印收费版服务端"
; 测试版由 publish-print-paid-beta.sh 用 /DMyAppVersion=CS1.0.x 传入
#ifndef MyAppVersion
#error "MyAppVersion must be supplied by the candidate build script"
#endif
#define MyAppExeName "XTPaidPrint.exe"
#define MyServiceName "XTPaidPrint"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{6D2A9F43-8C15-4E7B-B3A0-5F18C6E2D947}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
DefaultDirName={autopf}\XTPaidPrint
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
OutputDir=Output
OutputBaseFilename=XT远程打印收费版服务端-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\print-icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
PrivilegesRequired=admin
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Files]
Source: "{#RepoRoot}\bin\XTPaidPrint.exe"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Check: WebView2NeedsInstall
; 共享端用 SumatraPDF 渲染收费任务的 XPS（GPLv3，原样附带）
Source: "redist\sumatra\x64\SumatraPDF.exe"; DestDir: "{app}\pdf"; Flags: ignoreversion
Source: "redist\sumatra\README.txt"; DestDir: "{app}\pdf"; Flags: ignoreversion
Source: "paid-print-instructions.txt"; DestDir: "{app}"; DestName: "使用说明.txt"; Flags: ignoreversion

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
Filename: "{app}\{#MyAppExeName}"; Description: "立即打开 {#MyAppName}"; \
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
  if CurUninstallStep = usPostUninstall then ClearDirExcept(ExpandConstant('{commonappdata}\XTPaidPrint'), 'install-id');
end;
// 带 /autoupdate=1 静默升级时不开界面。
function OpenUIAfterInstall: Boolean;
begin
  Result := ExpandConstant('{param:autoupdate|0}') <> '1';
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
