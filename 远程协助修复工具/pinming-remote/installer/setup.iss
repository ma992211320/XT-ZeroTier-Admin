; XT远程修复助手（原品茗远程协助诊断）—— Inno Setup 安装脚本
; 打包内容：协助端 PinmingRemoteAssist.exe（默认）+ 锁主机 Agent（可选组件）
; 协助端依赖 WebView2 Evergreen 运行时：安装时检测，缺失则静默安装内置引导器。
; 编译：ISCC.exe setup.iss（先在仓库根目录构建好 bin\ 下两个 exe）
; 本文件与 ChineseSimplified.isl 必须带 UTF-8 BOM。Inno 6 无 BOM 时按系统 ANSI
; 读入，Wine/英文 Windows 下代码页是 1252，中文向导会全部乱码。

#define MyAppName "XT远程修复助手"
#define MyAppVersion "3.2.9"
#define MyAppExeName "PinmingRemoteAssist.exe"
#define MyAgentExeName "PinmingLockAgent.exe"
#define RepoRoot ".."

#ifndef MyFileVersion
#error "MyFileVersion must be supplied as a numeric x.y.z.0 by the candidate script"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{8E1B2A64-9C1F-4A57-B0D6-52A3E7C4F9D1}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
DefaultDirName={autopf}\PinmingRemoteAssist
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
OutputDir=Output
OutputBaseFilename=XT远程修复助手-Setup-{#MyAppVersion}
SetupIconFile={#RepoRoot}\build\icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Types]
Name: "assist"; Description: "协助端（在协助方电脑上装这个）"
Name: "agent"; Description: "锁主机 Agent（在插锁的机器上装这个）"
Name: "full"; Description: "全部安装"
Name: "custom"; Description: "自定义"; Flags: iscustom

[Components]
Name: "assist"; Description: "协助端诊断工具（需要 WebView2 运行时，缺失会自动安装）"; Types: assist full custom
Name: "agent"; Description: "锁主机只读 Agent（注册为开机自动运行的后台服务，只读不改品茗配置）"; Types: agent full

[Files]
Source: "{#RepoRoot}\bin\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion; Components: assist
Source: "{#RepoRoot}\bin\{#MyAgentExeName}"; DestDir: "{app}"; Flags: ignoreversion; Components: agent
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Components: assist; Check: WebView2NeedsInstall

[InstallDelete]
; 3.2.8 起改名 XT远程修复助手：删掉旧名字的快捷方式，免得出现两个图标（AppId 不变，原地升级）
Type: files; Name: "{autodesktop}\品茗远程协助诊断.lnk"
Type: files; Name: "{group}\品茗远程协助诊断.lnk"
Type: files; Name: "{group}\一键卸载 品茗远程协助诊断.lnk"

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Components: assist
Name: "{group}\品茗锁主机 Agent"; Filename: "{app}\{#MyAgentExeName}"; Components: agent
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Components: assist; Tasks: desktopicon
Name: "{autodesktop}\品茗锁主机 Agent"; Filename: "{app}\{#MyAgentExeName}"; Components: agent; Tasks: agentdesktopicon
Name: "{group}\一键卸载 {#MyAppName}"; Filename: "{uninstallexe}"; Parameters: "/SILENT"

[Tasks]
Name: "desktopicon"; Description: "创建协助端桌面快捷方式"; Components: assist
Name: "agentdesktopicon"; Description: "创建 Agent 桌面快捷方式"; Components: agent

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; \
  StatusMsg: "正在安装 WebView2 运行时（协助端界面依赖，约1分钟）..."; \
  Components: assist; Check: WebView2NeedsInstall; Flags: waituntilterminated
Filename: "{app}\{#MyAgentExeName}"; Parameters: "-install"; \
  StatusMsg: "正在注册锁主机 Agent 后台服务..."; \
  Components: agent; Flags: runhidden waituntilterminated
Filename: "{app}\{#MyAppExeName}"; Description: "立即运行 {#MyAppName}"; \
  Components: assist; Flags: nowait postinstall skipifsilent
; 协助端在线更新是 /SILENT 静默装，上面那条会被跳过：装完以原用户身份把协助端拉起来。
; Agent 服务自动更新带 /agentupdate=1（以 SYSTEM 在后台跑，不能弹界面），那时不拉。
Filename: "{app}\{#MyAppExeName}"; \
  Components: assist; Flags: nowait postinstall skipifnotsilent runasoriginaluser; Check: RelaunchAssistAfterUpdate

[UninstallRun]
; 一键卸载：先删 Agent 服务（按服务登记的端口清防火墙），再结束残留进程、清旧版规则
Filename: "{app}\{#MyAgentExeName}"; Parameters: "-uninstall"; \
  Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "DelAgentSvc"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im PinmingRemoteAssist.exe"; \
  Flags: runhidden; RunOnceId: "KillAssist"
Filename: "{cmd}"; Parameters: "/C taskkill /f /im PinmingLockAgent.exe"; \
  Flags: runhidden; RunOnceId: "KillAgent"
Filename: "{cmd}"; Parameters: "/C netsh advfirewall firewall delete rule name=""PinmingLockAgent 7810"""; \
  Flags: runhidden; RunOnceId: "DelAgentFw"
; 远程协助组件（开机在线的后台服务）跟着卸；测试版还装着就留给它
Filename: "{autopf}\PinmingRemote\PinmingRemote.exe"; Parameters: "--uninstall"; \
  Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "DelRemote"; Check: not BetaInstalled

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

// 测试版（独立安装器）还装着：共用的远程组件、工具缓存和日志留给它
function BetaInstalled(): Boolean;
var Key: String;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\PinmingRemoteAssistBeta';
  Result := RegKeyExists(HKLM64, Key) or RegKeyExists(HKLM32, Key);
end;

// 卸载干净：配置、工具缓存、日志，Agent 的日志和更新包。ZeroTier、品茗软件和本机设备身份保持原样。
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep <> usPostUninstall then Exit;
  DelTree(ExpandConstant('{commonappdata}\PinmingLockAgent'), True, True, True);
  // assist-session.dat 是本机设备身份（激活码授权按它认电脑），一律保留
  if BetaInstalled() then
    DeleteFile(ExpandConstant('{userappdata}\PinmingRemoteAssist\config.json'))
  else begin
    ClearDirExcept(ExpandConstant('{userappdata}\PinmingRemoteAssist'), 'assist-session.dat');
    DelTree(ExpandConstant('{autopf}\PinmingRemote'), True, True, True);
  end;
end;

// 升级覆盖前先停掉 Agent 服务和窗口进程，否则 exe 被占用复制失败
procedure CurStepChanged(CurStep: TSetupStep);
var
  Code: Integer;
begin
  if CurStep = ssInstall then
  begin
    Exec(ExpandConstant('{cmd}'), '/C sc stop PinmingLockAgent & taskkill /f /im PinmingLockAgent.exe', '',
      SW_HIDE, ewWaitUntilTerminated, Code);
    Sleep(1000);
  end;
end;

// 静默更新完是否重新打开协助端：Agent 自动更新触发的不打开
function RelaunchAssistAfterUpdate: Boolean;
begin
  Result := ExpandConstant('{param:agentupdate|0}') <> '1';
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
