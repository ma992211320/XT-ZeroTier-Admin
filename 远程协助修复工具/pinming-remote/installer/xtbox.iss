; XT盒子 —— Inno Setup 安装脚本（标准安装向导）
; 选择安装位置 → 安装（显示进度）→ 完成页勾选「立即打开」。
; 只支持 Windows 10/11 64 位：其他系统一打开就提示原因并退出。
; 盒子内自动更新用 /SILENT 运行本安装包，装完自动重新打开。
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

#ifdef XTBoxBeta
#define DisplayVersionPrefix "cs-v"
#else
#define DisplayVersionPrefix "v"
#endif

[Setup]
VersionInfoVersion={#MyFileVersion}
AppCopyright=© 2026 XT团队 版权所有，禁止破解
AppId={{50D71CBD-3C22-4B81-B02D-A7BD5BF23C07}
SetupMutex=Global\XTBoxRelayInstaller_50D71CBD
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#DisplayVersionPrefix}{#MyAppVersion}
AppPublisher=XT
DefaultDirName={autopf}\XTBox
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
DisableDirPage=no
DisableReadyPage=yes
OutputDir=OutputXTBox
#ifdef XTBoxBeta
OutputBaseFilename=测试版-XT盒子-Setup-{#MyAppVersion}
#else
OutputBaseFilename=XT盒子-Setup-{#MyAppVersion}
#endif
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
SetupLogging=yes
; Discard earlier unconditional relay-directory deletes from the 2.2.8 uninstall log.
UninstallLogMode=overwrite
ShowLanguageDialog=no

[Languages]
Name: "chinesesimplified"; MessagesFile: ".\ChineseSimplified.isl"

[Messages]
#ifdef XTEmbeddedEngine
chinesesimplified.SelectDirLabel3=此位置用于安装 XT盒子主程序。远程组件安装到系统盘的 Program Files\XTRemoteEngine。
#else
chinesesimplified.SelectDirLabel3=此位置用于安装 XT盒子主程序。Windows 运行组件和用户数据仍使用系统目录。
#endif

[Dirs]
Name: "{app}\downloads"; Permissions: users-modify

[Files]
#ifdef XTEmbeddedEngine
Source: "xt-engine\*"; DestDir: "{pf64}\XTRemoteEngine"; Flags: ignoreversion recursesubdirs createallsubdirs
#endif
Source: "{#RepoRoot}\bin\XTBox.exe"; DestDir: "{app}"; Flags: ignoreversion
; 组网分流内核随盒子安装。单独的 Windows 组网助手不再作为日常入口。
Source: "redist\meshcore\*"; DestDir: "{app}\core"; Flags: ignoreversion recursesubdirs
Source: "{#RepoRoot}\bin\XTBoxIdentityRepair.exe"; DestDir: "{pf64}\XTBoxIdentityRepair"; Flags: ignoreversion
Source: "{#RepoRoot}\bin\XTBoxRelay.exe"; DestName: "XTBoxRelaySetup.exe"; Flags: dontcopy
Source: "{#RepoRoot}\internal\boxrelaydriver\redist\WinDivert.dll"; Flags: dontcopy
Source: "{#RepoRoot}\internal\boxrelaydriver\redist\WinDivert64.sys"; Flags: dontcopy
Source: "{#RepoRoot}\internal\boxrelaydriver\redist\LICENSE"; DestName: "WinDivert-LICENSE.txt"; Flags: dontcopy
Source: "redist\MicrosoftEdgeWebview2Setup.exe"; Flags: dontcopy

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autoprograms}\{#MyAppName} - ZeroTier 身份权限"; Filename: "{pf64}\XTBoxIdentityRepair\XTBoxIdentityRepair.exe"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Registry]
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; Flags: uninsdeletekeyifempty
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "State"; ValueData: "{code:RelayValue|State}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Detail"; ValueData: "{code:RelayValue|Detail}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Version"; ValueData: "{#MyAppVersion}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Owned"; ValueData: "{code:RelayValue|Owned}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Hash0"; ValueData: "{code:RelayValue|0}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Hash1"; ValueData: "{code:RelayValue|1}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Hash2"; ValueData: "{code:RelayValue|2}"; Flags: uninsdeletevalue
Root: HKLM64; Subkey: "Software\XTBox\RelayInstall"; ValueType: string; ValueName: "Hash3"; ValueData: "{code:RelayValue|3}"; Flags: uninsdeletevalue

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Run]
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
const
  RelayKey = 'Software\XTBox\RelayInstall';
  ServiceKey = 'SYSTEM\CurrentControlSet\Services\XTBoxRelay';
var
  ReopenAfterFailure, BackupReady, InstallFinished, MainInstallStarted: Boolean;
  RelayPrepared, RelayActivated, RelayStartAttempted, RelayCreatedDir: Boolean;
  Replaced, StageOwned: array[0..3] of Boolean;
  RelayPrevious: Integer;
  RelayState, RelayDetail, RelayStage: String;
  RelayHashes: array[0..3] of String;
  ManagerLines, ManagerCode: Integer;

function RelayValue(Param: String): String;
begin
  if Param = 'State' then Result := RelayState
  else if Param = 'Detail' then Result := RelayDetail
  else if Param = 'Owned' then
  begin
    if RelayActivated then Result := '1' else Result := '0';
  end
  else if RelayActivated then Result := RelayHashes[StrToInt(Param)]
  else Result := '';
end;

function GetCurrentProcessId: Cardinal;
  external 'GetCurrentProcessId@kernel32.dll stdcall';
function ProcessIdToSessionId(ProcessId: Cardinal; var SessionId: Cardinal): Boolean;
  external 'ProcessIdToSessionId@kernel32.dll stdcall';

function MoveFileEx(Existing, Target: String; Flags: Cardinal): Boolean;
  external 'MoveFileExW@kernel32.dll stdcall';

function FileAttributes(Path: String): Cardinal;
  external 'GetFileAttributesW@kernel32.dll stdcall';

function IsReparse(Path: String): Boolean;
var
  Attributes: Cardinal;
begin
  Attributes := FileAttributes(Path);
  Result := (Attributes <> $FFFFFFFF) and ((Attributes and $400) <> 0);
end;

function IsBoxUpdate: Boolean;
var
  I: Integer;
begin
  Result := True;
  if ExpandConstant('{param:XTUPDATE|0}') = '1' then Exit;
  // 旧版盒子只传 /SILENT，且在安装器完成准备之前已经退出。
  for I := 1 to ParamCount do
    if CompareText(ParamStr(I), '/SILENT') = 0 then Exit;
  Result := False;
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
  if RegQueryStringValue(HKLM32,
      'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
      'pv', Ver) and (Ver <> '') and (Ver <> '0.0.0.0') then
    Result := False
  else if RegQueryStringValue(HKCU,
      'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
      'pv', Ver) and (Ver <> '') and (Ver <> '0.0.0.0') then
    Result := False;
end;

function FileIsNewer(FileName: String; Candidate: Int64): Boolean;
var
  Existing: Int64;
begin
  Result := GetPackedVersion(FileName, Existing) and (ComparePackedVersion(Existing, Candidate) > 0);
end;

function RegisteredBoxIsNewer(Root: Integer; Candidate: Int64): Boolean;
var
  Key, Text, Dir: String;
  Existing: Int64;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{50D71CBD-3C22-4B81-B02D-A7BD5BF23C07}_is1';
  Result := RegQueryStringValue(Root, Key, 'DisplayVersion', Text) and StrToVersion(Text, Existing)
    and (ComparePackedVersion(Existing, Candidate) > 0);
  if Result then Exit;
  if not RegQueryStringValue(Root, Key, 'Inno Setup: App Path', Dir) then
    RegQueryStringValue(Root, Key, 'InstallLocation', Dir);
  // Only look up metadata of a local drive path from the uninstall record.
  if (Length(Dir) >= 3) and (Copy(Dir, 2, 2) = ':\') then
    Result := FileIsNewer(AddBackslash(Dir) + '{#MyAppExeName}', Candidate);
end;

function ServiceDir: String;
begin
  Result := ExpandConstant('{pf64}\XTBoxRelay');
end;

function PayloadName(Index: Integer): String;
begin
  case Index of
    0: Result := 'XTBoxRelay.exe';
    1: Result := 'WinDivert.dll';
    2: Result := 'WinDivert64.sys';
    3: Result := 'WinDivert-LICENSE.txt';
  end;
end;

function PayloadSource(Index: Integer): String;
begin
  if Index = 0 then Result := 'XTBoxRelaySetup.exe'
  else Result := PayloadName(Index);
end;

function RelayPath(Index: Integer): String;
begin
  Result := ServiceDir + '\' + PayloadName(Index);
end;

function StagePath(Index: Integer): String;
begin
  Result := RelayPath(Index) + '.install-' + IntToStr(GetCurrentProcessId);
end;

function BackupPath(Index: Integer): String;
begin
  Result := ExpandConstant('{tmp}\previous-') + PayloadName(Index);
end;

procedure ManagerOutput(const Line: String; const IsError, FirstLine: Boolean);
begin
  if ManagerLines < 8 then Log('XTBoxRelay: ' + Copy(Line, 1, 240));
  ManagerLines := ManagerLines + 1;
end;

function RelayControl(Action: String): Integer;
var
  Code: Integer;
begin
  Result := -1;
  ManagerLines := 0;
  if ExecAndLogOutput(ExpandConstant('{tmp}\XTBoxRelaySetup.exe'), Action, '', SW_HIDE,
      ewWaitUntilTerminated, Code, @ManagerOutput) then Result := Code;
  ManagerCode := Result;
  Log('XTBoxRelay ' + Action + ': ' + IntToStr(Result));
end;

function DirectoryEmpty(Dir: String): Boolean;
var
  Entry: TFindRec;
begin
  Result := True;
  if FindFirst(Dir + '\*', Entry) then
  try
    repeat
      if (Entry.Name <> '.') and (Entry.Name <> '..') then
      begin
        Result := False;
        Break;
      end;
    until not FindNext(Entry);
  finally
    FindClose(Entry);
  end;
end;

function RegisteredAtOurPath: Boolean;
var
  ImagePath: String;
begin
  Result := RegQueryStringValue(HKLM64, ServiceKey, 'ImagePath', ImagePath) and
    (CompareText(RemoveQuotes(Trim(ImagePath)), RelayPath(0)) = 0);
end;

function LegacyHash(Index: Integer): String;
begin
  // 2.2.8 shipped before the per-file ownership record was introduced.
  case Index of
    0: Result := 'cfdfd65427c13add3c4b4ec1a6d15652116d4033f6464b06e99e52168d878af4';
    1: Result := 'c1e060ee19444a259b2162f8af0f3fe8c4428a1c6f694dce20de194ac8d7d9a2';
    2: Result := '8da085332782708d8767bcace5327a6ec7283c17cfb85e40b03cd2323a90ddc2';
    3: Result := '14a0cb5214d536e4fdae6aa3f5696f981eeda106cd026e9794bba489ee79d628';
  end;
end;

function OwnedPayload(AllowLegacy: Boolean): Boolean;
var
  I: Integer;
  Value, Expected: String;
  Legacy: Boolean;
begin
  Result := False;
  if IsReparse(ServiceDir) or IsReparse(ServiceDir + '\journal') then Exit;
  Legacy := not RegQueryStringValue(HKLM64, RelayKey, 'Owned', Value);
  if Legacy then
  begin
    if not AllowLegacy then Exit;
    if not RegQueryStringValue(HKLM64, 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{50D71CBD-3C22-4B81-B02D-A7BD5BF23C07}_is1', 'DisplayVersion', Value) then Exit;
    if Value <> '2.2.8' then Exit;
  end
  else if Value <> '1' then Exit;
  for I := 0 to 3 do
  begin
    if Legacy then Expected := LegacyHash(I)
    else if not RegQueryStringValue(HKLM64, RelayKey, 'Hash' + IntToStr(I), Expected) then Exit;
    if not FileExists(RelayPath(I)) or IsReparse(RelayPath(I)) then Exit;
    if CompareText(Expected, GetSHA256OfFile(RelayPath(I))) <> 0 then Exit;
  end;
  Result := True;
end;

// First installs may create a journal. Delete only the files created by this
// product when reverting a directory that was empty before installation.
procedure CleanNewJournal;
var
  Dir: String;
begin
  Dir := ServiceDir + '\journal';
  DeleteFile(Dir + '\events.json');
  DeleteFile(Dir + '\events.json.tmp');
  DeleteFile(Dir + '\status.json');
  DeleteFile(Dir + '\status.json.tmp');
  RemoveDir(Dir);
end;

// A stopped service can still be releasing its mapped files. Only
// retry access/sharing/lock errors and keep the existing rollback on failure.
function ReplaceRelayFile(Source, Target: String; var ErrorCode: Integer): Boolean;
var
  Attempt: Integer;
begin
  for Attempt := 0 to 12 do
  begin
    Result := MoveFileEx(Source, Target, 9);
    if Result then
    begin
      ErrorCode := 0;
      Exit;
    end;
    ErrorCode := DLLGetLastError;
    if (Attempt = 12) or ((ErrorCode <> 5) and (ErrorCode <> 32) and (ErrorCode <> 33)) then Exit;
    Sleep(250);
  end;
end;

function UndoRelay: Boolean;
var
  I, Code, ReplaceError: Integer;
  Stopped: Boolean;
begin
  Result := True;
  if not RelayPrepared then Exit;
  Stopped := True;
  if RelayStartAttempted then
  begin
    if RelayPrevious = 3 then
    begin
      Code := RelayControl('remove');
      // Some systems report a firewall cleanup error even after the service
      // was successfully deleted. Confirm SCM ownership before removing files.
      Stopped := (Code = 0) or (RelayControl('prepare') = 3);
    end
    else begin
      Code := RelayControl('prepare');
      Stopped := (Code = 0) or (Code = 2);
    end;
  end;
  Result := Stopped;
  for I := 0 to 3 do
  begin
    if StageOwned[I] then
    begin
      if FileExists(StagePath(I)) then
        if not DeleteFile(StagePath(I)) then Result := False;
      StageOwned[I] := FileExists(StagePath(I));
    end;
    if Stopped and Replaced[I] then
    begin
      if RelayPrevious = 3 then
      begin
        if FileExists(RelayPath(I)) then
          if not DeleteFile(RelayPath(I)) then Result := False;
        Replaced[I] := FileExists(RelayPath(I));
      end
      else if CopyFile(BackupPath(I), StagePath(I), True) then
      begin
        StageOwned[I] := True;
        if ReplaceRelayFile(StagePath(I), RelayPath(I), ReplaceError) then
        begin
          StageOwned[I] := False;
          Replaced[I] := False;
        end
        else Result := False;
      end
      else Result := False;
    end;
  end;
  if Result and (RelayPrevious = 0) then
    Result := RelayControl('start') = 0;
  if Result and (RelayPrevious = 3) then
  begin
    if RelayStartAttempted then CleanNewJournal;
    if RelayCreatedDir then Result := RemoveDir(ServiceDir);
  end;
  RelayPrepared := not Result;
  RelayActivated := False;
  if Result then
  begin
    RelayStartAttempted := False;
    RelayCreatedDir := False;
  end;
end;

function InstallRelay: String;
var
  I, FailedCode, ReplaceError: Integer;
  StartMode: Cardinal;
  Tmp, Failure: String;
  HadService, AnyChanged: Boolean;
  Changed: array[0..3] of Boolean;
begin
  Result := '';
  if RelayActivated or (RelayState = 'failed') or (RelayState = 'conflict') then Exit;
  if RelayPrepared then
  begin
    Result := '上一次中转回滚未完成。请查看安装日志。';
    Exit;
  end;
  HadService := RegKeyExists(HKLM64, ServiceKey);
  RelayStage := '检查已有组件';
  ManagerCode := 0;
  try
    if IsReparse(ServiceDir) or (HadService and (not RegisteredAtOurPath or not OwnedPayload(True))) or
       (not HadService and DirExists(ServiceDir) and not DirectoryEmpty(ServiceDir)) then
    begin
      RelayState := 'conflict';
      RelayDetail := '同名服务或目录属于其他组件，已保留原内容。解决冲突后可重新运行安装包启用本机自动中转。';
      Log('XTBoxRelay held an ownership conflict; only the application will be installed.');
      Exit;
    end;
    RelayStage := '提取和比对组件';
    AnyChanged := False;
    for I := 0 to 3 do
    begin
      ExtractTemporaryFile(PayloadSource(I));
      Tmp := ExpandConstant('{tmp}\') + PayloadSource(I);
      RelayHashes[I] := GetSHA256OfFile(Tmp);
      Changed[I] := True;
      if HadService then
        Changed[I] := CompareText(GetSHA256OfFile(RelayPath(I)), RelayHashes[I]) <> 0;
      if Changed[I] then AnyChanged := True;
    end;
    // OwnedPayload and the registered image path are already checked above.
    // Matching payloads can stay mapped by the running service or its driver.
    if not AnyChanged then
    begin
      RelayActivated := True;
      RelayState := 'ready';
      if RegQueryDWordValue(HKLM64, ServiceKey, 'Start', StartMode) and (StartMode = 4) then
        RelayState := 'disabled';
      Log('XTBoxRelay payload unchanged; keeping existing files and service state.');
      Exit;
    end;
    RelayStage := '准备服务';
    RelayPrevious := RelayControl('prepare');
    if (HadService and (RelayPrevious <> 0) and (RelayPrevious <> 2)) or
       (not HadService and (RelayPrevious <> 3)) then
      RaiseException('无法安全准备当前中转服务。');
    RelayPrepared := True;
    RelayStage := '准备服务目录';
    if RelayPrevious = 3 then
    begin
      if DirExists(ServiceDir) then
      begin
        if not DirectoryEmpty(ServiceDir) then
          RaiseException('同名目录包含未注册的文件，已保留原内容。');
      end
      else begin
        if not CreateDir(ServiceDir) then RaiseException('无法创建中转服务目录。');
        RelayCreatedDir := True;
      end;
    end;
    for I := 0 to 3 do
    begin
      if not Changed[I] then Continue;
      RelayStage := '备份和校验组件';
      if (RelayPrevious <> 3) and not CopyFile(RelayPath(I), BackupPath(I), False) then
        RaiseException('无法备份现有中转文件。');
      Tmp := ExpandConstant('{tmp}\') + PayloadSource(I);
      if FileExists(StagePath(I)) then RaiseException('中转暂存路径已被占用。');
      StageOwned[I] := True;
      if not CopyFile(Tmp, StagePath(I), True) then RaiseException('无法暂存中转文件。');
      if RelayHashes[I] <> GetSHA256OfFile(StagePath(I)) then
        RaiseException('中转暂存文件校验失败。');
    end;
    for I := 0 to 3 do
    begin
      if not Changed[I] then Continue;
      RelayStage := '更新组件';
      if not ReplaceRelayFile(StagePath(I), RelayPath(I), ReplaceError) then
      begin
        Log('XTBoxRelay could not replace ' + PayloadName(I) + ': Win32 ' + IntToStr(ReplaceError));
        RaiseException('无法替换中转文件 ' + PayloadName(I) + '（系统错误 ' + IntToStr(ReplaceError) + '）。');
      end;
      Replaced[I] := True;
      StageOwned[I] := False;
    end;
    if RelayPrevious <> 2 then
    begin
      RelayStage := '安装或启动服务';
      RelayStartAttempted := True;
      if RelayPrevious = 3 then
      begin
        if RelayControl('install') <> 0 then RaiseException('自动中转服务未能安装或启动。');
      end
      else if RelayControl('start') <> 0 then RaiseException('自动中转服务未能重新启动。');
    end;
    RelayActivated := True;
    if RelayPrevious = 2 then RelayState := 'disabled' else RelayState := 'ready';
  except
    Failure := GetExceptionMessage;
    FailedCode := ManagerCode;
    Log('XTBoxRelay pre-installation failed: ' + Failure);
    if not UndoRelay then
      Result := Failure + ' 恢复原中转状态失败，请查看本地安装日志。'
    else if HadService or RegKeyExists(HKLM64, ServiceKey) then
      Result := Failure + ' 已保留原有安装，可重新运行安装包重试。'
    else begin
      RelayState := 'failed';
      RelayDetail := '本机自动中转未启用，重新运行安装包可以重试。失败步骤：' + RelayStage + '。';
      if FailedCode <> 0 then RelayDetail := RelayDetail + ' 管理器退出码 ' + IntToStr(FailedCode) + '。';
      Log('XTBoxRelay clean optional fallback; application installation continues.');
    end;
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  AppExe: String;
  ResultCode: Integer;
  Candidate: Int64;
begin
  Result := '';
  AppExe := ExpandConstant('{app}\{#MyAppExeName}');
  if not StrToVersion('{#MyFileVersion}', Candidate) then
  begin
    Result := '无法读取安装包版本。';
    Exit;
  end;
  if RegisteredBoxIsNewer(HKLM64,Candidate) or RegisteredBoxIsNewer(HKLM32,Candidate)
    or RegisteredBoxIsNewer(HKCU64,Candidate) or RegisteredBoxIsNewer(HKCU32,Candidate)
    or FileIsNewer(AppExe,Candidate) then
  begin
    Result := '当前 XT盒子版本高于此安装包。已保留现有版本。';
    Exit;
  end;
  ReopenAfterFailure := IsBoxUpdate and FileExists(AppExe);
  if ReopenAfterFailure and not BackupReady then
  begin
    BackupReady := CopyFile(AppExe, ExpandConstant('{tmp}\XTBox.previous.exe'), False);
    if not BackupReady then
    begin
      Result := '无法备份当前 XT盒子。安装日志：' + ExpandConstant('{log}');
      Exit;
    end;
  end;
  if not WebView2NeedsInstall then
  begin
    Result := InstallRelay;
    Exit;
  end;
  WizardForm.PreparingLabel.Caption := '正在安装 WebView2 运行环境，请稍候…';
  WizardForm.Update;
  ExtractTemporaryFile('MicrosoftEdgeWebview2Setup.exe');
  ResultCode := -1;
  if not Exec(ExpandConstant('{tmp}\MicrosoftEdgeWebview2Setup.exe'), '/silent /install', '',
      SW_HIDE, ewWaitUntilTerminated, ResultCode) or WebView2NeedsInstall then
  begin
    Log('WebView2 installation failed. Exit code: ' + IntToStr(ResultCode));
    Result := 'WebView2 运行环境安装失败（代码 ' + IntToStr(ResultCode) +
      '）。安装日志：' + ExpandConstant('{log}');
  end;
  if Result = '' then Result := InstallRelay;
end;

function StandaloneMeshInstalled: Boolean;
var
  Key: String;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{9B3D7E52-4C18-4F6A-8D2E-61A7C0F59E34}_is1';
  Result := RegKeyExists(HKLM64, Key) or RegKeyExists(HKLM32, Key) or
    RegKeyExists(HKCU64, Key) or RegKeyExists(HKCU32, Key);
end;

procedure StopBoxMeshCore;
var
  CorePath, Params: String;
  ResultCode: Integer;
begin
  CorePath := ExpandConstant('{app}\core\XTMeshCore.exe');
  StringChangeEx(CorePath, '''', '''''', True);
  Params := '-NoLogo -NoProfile -NonInteractive -Command "' +
    '$ErrorActionPreference = ''Stop''; ' +
    '$target = ''' + CorePath + '''; ' +
    'Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -eq $target } | ' +
    'ForEach-Object { Stop-Process -Id $_.ProcessId -Force }"';
  if not Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'), Params, '',
      SW_HIDE, ewWaitUntilTerminated, ResultCode) or (ResultCode <> 0) then
    Log('Unable to stop the XTBox-owned mesh core. Exit code: ' + IntToStr(ResultCode));
end;

procedure ConfigureMeshWatch;
var
  Params: String;
  ResultCode: Integer;
begin
  Params := '-NoLogo -NoProfile -NonInteractive -Command "' +
    '$ErrorActionPreference = ''Stop''; ' +
    '$task = Get-ScheduledTask -TaskName ''XTBoxMeshWatch'' -TaskPath ''\''; ' +
    '$settings = $task.Settings; ' +
    '$settings.ExecutionTimeLimit = ''PT0S''; ' +
    '$settings.DisallowStartIfOnBatteries = $false; ' +
    '$settings.StopIfGoingOnBatteries = $false; ' +
    '$settings.RestartCount = 3; ' +
    '$settings.RestartInterval = ''PT1M''; ' +
    'Set-ScheduledTask -TaskName $task.TaskName -TaskPath $task.TaskPath -Settings $settings | Out-Null"';
  if not Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'), Params, '',
      SW_HIDE, ewWaitUntilTerminated, ResultCode) then
    Log('Unable to start PowerShell to configure XTBoxMeshWatch recovery: ' + IntToStr(ResultCode))
  else if ResultCode <> 0 then
    Log('Unable to configure XTBoxMeshWatch recovery: PowerShell exit ' + IntToStr(ResultCode));
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  ResultCode: Integer;
  SessionId: Cardinal;
begin
  if CurStep = ssInstall then MainInstallStarted := True;
  if (CurStep = ssInstall) and ProcessIdToSessionId(GetCurrentProcessId, SessionId) then
  begin
    Exec(ExpandConstant('{sys}\schtasks.exe'), '/End /TN XTBoxMeshWatch', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    StopBoxMeshCore;
    // 只在即将复制时关闭当前 Windows 会话中的盒子。
    Exec(ExpandConstant('{sys}\taskkill.exe'),
      '/f /im {#MyAppExeName} /fi "SESSION eq ' + IntToStr(SessionId) + '"',
      '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    Log('Closing XTBox before copying files. Exit code: ' + IntToStr(ResultCode));
  end;
  if CurStep = ssPostInstall then
  begin
    if not Exec(ExpandConstant('{sys}\schtasks.exe'),
        '/Create /F /TN XTBoxMeshWatch /SC ONLOGON /RL HIGHEST /TR "\"' +
        ExpandConstant('{app}\{#MyAppExeName}') + '\" --watch"',
        '', SW_HIDE, ewWaitUntilTerminated, ResultCode) or (ResultCode <> 0) then
      Log('Unable to register XTBoxMeshWatch. Exit code: ' + IntToStr(ResultCode))
    else
    begin
      ConfigureMeshWatch;
      if StandaloneMeshInstalled then
        Log('Standalone XT Mesh Helper is installed; leaving XTBoxMeshWatch stopped.')
      else
        Exec(ExpandConstant('{sys}\schtasks.exe'), '/Run /TN XTBoxMeshWatch', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    end;
    // 盒子不再提供远程协助。已启用过的后台服务停掉，避免升级后仍接受远程连接。
    Exec(ExpandConstant('{sys}\sc.exe'), 'stop XTRemoteEngine', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    Exec(ExpandConstant('{sys}\sc.exe'), 'config XTRemoteEngine start= disabled', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  end;
  if CurStep = ssDone then
    InstallFinished := True;
end;

procedure DeinitializeSetup;
var
  AppExe, Backup, MessageText: String;
  ResultCode: Integer;
begin
  if RelayPrepared and not InstallFinished then
    if not UndoRelay then Log('Could not finish restoring prior relay state.');
  if not ReopenAfterFailure or InstallFinished then Exit;
  // The current updater keeps the window running until ssInstall. Legacy
  // /SILENT callers could already have exited before preparation.
  if not MainInstallStarted and (ExpandConstant('{param:XTUPDATE|0}') = '1') then Exit;
  AppExe := ExpandConstant('{app}\{#MyAppExeName}');
  Backup := ExpandConstant('{tmp}\XTBox.previous.exe');
  MessageText := 'XT盒子更新未完成。安装日志：' + ExpandConstant('{log}');
  if BackupReady then
    if not FileExists(AppExe) or (GetSHA256OfFile(AppExe) <> GetSHA256OfFile(Backup)) then
      if not CopyFile(Backup, AppExe, False) then
      begin
        Log('Could not restore XTBox from the pre-update backup.');
        SuppressibleMsgBox('无法恢复原有 XT盒子。' + #13#10 + MessageText, mbError, MB_OK, IDOK);
        Exit;
      end;
  SuppressibleMsgBox(MessageText, mbError, MB_OK, IDOK);
  if FileExists(AppExe) then
    if not ExecAsOriginalUser(AppExe, '', ExtractFileDir(AppExe), SW_SHOWNORMAL, ewNoWait, ResultCode) then
      Log('Could not reopen XTBox. Error: ' + IntToStr(ResultCode));
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  if (CurPageID = wpFinished) and (RelayDetail <> '') then
    WizardForm.FinishedLabel.Caption := '{#MyAppName}已安装。' + #13#10#13#10 + RelayDetail;
end;

procedure RecoverMeshOnUninstall;
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\schtasks.exe'), '/End /TN XTBoxMeshWatch', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{sys}\schtasks.exe'), '/Delete /F /TN XTBoxMeshWatch', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{cmd}'), '/C taskkill /f /im {#MyAppExeName}', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  StopBoxMeshCore;
  if StandaloneMeshInstalled then Exit;
  if not Exec(ExpandConstant('{app}\{#MyAppExeName}'), '--clear', '', SW_HIDE, ewWaitUntilTerminated, ResultCode) then
    RaiseException('无法启动组网恢复，卸载已停止。请保留安装目录后重试。');
  if ResultCode <> 0 then
    RaiseException('组网与 DNS 恢复失败，卸载已停止。请接回原网卡后重试。');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  I, ResultCode: Integer;
begin
  if CurUninstallStep <> usUninstall then Exit;
  RecoverMeshOnUninstall;
  if not OwnedPayload(False) then Exit;
  if RegKeyExists(HKLM64, ServiceKey) and not RegisteredAtOurPath then Exit;
  ManagerLines := 0;
  if not ExecAndLogOutput(RelayPath(0), 'remove', '', SW_HIDE, ewWaitUntilTerminated, ResultCode, @ManagerOutput) then Exit;
  if (ResultCode <> 0) or RegKeyExists(HKLM64, ServiceKey) then
  begin
    Log('XTBoxRelay removal incomplete; retaining service files.');
    Exit;
  end;
  for I := 0 to 3 do DeleteFile(RelayPath(I));
  CleanNewJournal;
  RemoveDir(ServiceDir);
end;
