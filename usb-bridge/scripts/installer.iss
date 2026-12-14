#ifndef BridgeRole
#define BridgeRole "HOST"
#endif
#if BridgeRole == "HOST"
#define RoleName "Host"
#define RoleTitle "服务端 A"
#define AppGuid "{BAA86EBF-8873-4AF1-BB40-1F460C9FB906}"
#define DependencyName "usbipd-win"
#else
#define RoleName "Client"
#define RoleTitle "用户端 B"
#define AppGuid "{295B5EC9-4C5D-46B8-85DC-66AE1D535D7A}"
#define DependencyName "USBip"
#endif
#define ExeName "UsbBridge-" + BridgeRole + ".exe"
#define ServiceName "UsbBridge" + RoleName
#ifndef MyAppVersion
#define MyAppVersion "CS0.2.2"
#endif
[Setup]
AppId={{#AppGuid}
AppName=USB 锁远程 {#RoleTitle} 测试版
AppVersion={#MyAppVersion}
AppVerName=USB 锁远程 {#RoleTitle} {#MyAppVersion} 测试版
VersionInfoVersion=0.2.2.0
DefaultDirName={autopf}\UsbBridge{#RoleName}
DefaultGroupName=USB 锁远程 {#RoleTitle}
DisableProgramGroupPage=yes
OutputDir=..\artifacts
OutputBaseFilename=UsbBridge-{#RoleName}-Setup-{#MyAppVersion}
Compression=lzma2/fast
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
PrivilegesRequired=admin
SetupLogging=yes
UninstallDisplayIcon={app}\{#ExeName}
[Languages]
Name: "chinesesimplified"; MessagesFile: "..\..\远程协助修复工具\pinming-projects\installer\ChineseSimplified.isl"
[Files]
Source: "..\publish\{#BridgeRole}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\README.zh-CN.md"; DestDir: "{app}"; DestName: "使用说明.md"; Flags: ignoreversion
Source: "..\THIRD-PARTY-NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\dependencies.lock.json"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\licenses\*"; DestDir: "{app}\licenses"; Flags: ignoreversion
[Icons]
Name: "{group}\USB 锁远程 {#RoleTitle}"; Filename: "{app}\{#ExeName}"
Name: "{autodesktop}\USB 锁远程 {#RoleTitle}"; Filename: "{app}\{#ExeName}"
[Run]
Filename: "{app}\{#ExeName}"; Description: "打开 USB 锁远程 {#RoleTitle}"; Flags: nowait postinstall skipifsilent runasoriginaluser
[UninstallRun]
Filename: "{sys}\sc.exe"; Parameters: "delete {#ServiceName}"; Flags: runhidden waituntilterminated; RunOnceId: "RemoveOwnService"
[UninstallDelete]
Type: filesandordirs; Name: "{userappdata}\UsbBridge{#RoleName}"
Type: filesandordirs; Name: "{commonappdata}\UsbBridge{#RoleName}"
[Code]
var RemoveRestart: Boolean;
function UninstallNeedRestart(): Boolean;
begin
  Result := RemoveRestart;
end;
function InitializeSetup(): Boolean;
var Version: TWindowsVersion;
begin
  Result := True;
#if BridgeRole == "CLIENT"
  { usbip-win2 0.9.8.1 (Microsoft-signed driver) needs Windows 10 1903 / build 18362; say so here instead of its English refusal later. }
  GetWindowsVersionEx(Version);
  if Version.Build < 18362 then begin
    MsgBox('这台电脑的 Windows 版本太老（内部版本 ' + IntToStr(Version.Build) + '）。' + #13#10#13#10 +
      'USB锁远程 用户端需要 Windows 10 1903 或更新版本，建议升级到 Windows 10 22H2 或 Windows 11 后再安装。' + #13#10 +
      '（Win10 1809 / LTSC 2019 只能用没有微软签名的旧驱动，要关闭安全保护，不适合签章电脑。）', mbError, MB_OK);
    Result := False;
  end;
#endif
end;
function PrepareToInstall(var NeedsRestart: Boolean): String;
var Code: Integer;
begin
  Result := '';
  if FileExists(ExpandConstant('{app}\{#ExeName}')) then begin
    if not Exec(ExpandConstant('{app}\{#ExeName}'), '--stop-service --quiet', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then Result := '旧后台服务未停止，安装已暂停。';
  end;
end;
procedure CurStepChanged(CurStep: TSetupStep);
var Code: Integer; Path: String;
begin
  if CurStep = ssPostInstall then begin
    if not Exec(ExpandConstant('{app}\{#ExeName}'), '--provision', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
      RaiseException('初始化失败。请查看错误提示并重新运行安装程序。');
    { USB/IP component: installed silently here so the user never has to click it. A failure is shown in the app instead. }
    WizardForm.StatusLabel.Caption := '正在安装 USB 共享组件，可能需要一两分钟…';
    Exec(ExpandConstant('{app}\{#ExeName}'), '--install-dependency --quiet', '', SW_HIDE, ewWaitUntilTerminated, Code);
    Path := '\"' + ExpandConstant('{app}\{#ExeName}') + '\" --service';
    Exec(ExpandConstant('{sys}\sc.exe'), 'create {#ServiceName} binPath= "' + Path + '" start= auto DisplayName= "USB 锁远程 {#RoleTitle}"', '', SW_HIDE, ewWaitUntilTerminated, Code);
    { Correct quoted path, including upgrade of an existing service. }
    if not Exec(ExpandConstant('{sys}\sc.exe'), 'config {#ServiceName} binPath= "' + Path + '" start= auto', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
      RaiseException('服务配置失败。');
    Exec(ExpandConstant('{sys}\sc.exe'), 'failure {#ServiceName} reset= 86400 actions= restart/5000', '', SW_HIDE, ewWaitUntilTerminated, Code);
    if not Exec(ExpandConstant('{sys}\sc.exe'), 'start {#ServiceName}', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
      RaiseException('后台服务未启动，请重启或检查 Windows 服务。');
  end;
end;
function InitializeUninstall(): Boolean;
var Code: Integer;
begin
  Result := False;
  if not UninstallSilent then
    if MsgBox('卸载会断开 USB 会话，并一起删除本程序的配置、证书、防火墙规则和 USB 共享组件（ZeroTier、XT盒子、CA 驱动不动）。请确认没有签名等业务操作正在执行。继续？', mbConfirmation, MB_YESNO) <> IDYES then Exit;
  if not Exec(ExpandConstant('{app}\{#ExeName}'), '--stop-service --quiet', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then begin
    if not UninstallSilent then MsgBox('后台服务尚未停止，卸载已暂停。', mbError, MB_OK); Exit;
  end;
  if not Exec(ExpandConstant('{app}\{#ExeName}'), '--cleanup --quiet', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then begin
    if not UninstallSilent then MsgBox('旧会话释放未确认，卸载已停止。请先在两端恢复连接并断开，或处理错误后重试。', mbError, MB_OK);
    Exec(ExpandConstant('{sys}\sc.exe'), 'start {#ServiceName}', '', SW_HIDE, ewWaitUntilTerminated, Code);
    Exit;
  end;
  { Full removal: also the USB/IP component installed with this program. The session is already released above. }
  if not Exec(ExpandConstant('{app}\{#ExeName}'), '--remove-dependency --quiet', '', SW_HIDE, ewWaitUntilTerminated, Code) or not ((Code = 0) or (Code = 3010)) then begin
    if not UninstallSilent then MsgBox('USB 共享组件没有卸载干净，稍后可在「设置 → 应用」里手动卸载 {#DependencyName}。', mbInformation, MB_OK);
  end else if Code = 3010 then RemoveRestart := True;
  Result := True;
end;
