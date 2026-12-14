#define AppVersion "1.0.13"

[Setup]
AppId=XTMonitor
AppName=XT 监控助手
AppVersion={#AppVersion}
AppPublisher=XT
DefaultDirName={autopf}\XTMonitor
DefaultGroupName=XT 监控助手
DisableProgramGroupPage=yes
UninstallDisplayIcon={app}\XTMonitor.exe
UninstallDisplayName=XT 监控助手
SetupIconFile=monitor.ico
OutputDir=output
OutputBaseFilename=XTMonitor-Setup-{#AppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
PrivilegesRequired=admin
CloseApplications=no
RestartApplications=no
ShowLanguageDialog=no
VersionInfoVersion=1.0.13.0

[Languages]
Name: "chinesesimplified"; MessagesFile: "ChineseSimplified.isl"

[Files]
Source: "dist\XTMonitor\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"

[Icons]
Name: "{autoprograms}\XT 监控助手"; Filename: "{app}\XTMonitor.exe"
Name: "{autodesktop}\XT 监控助手"; Filename: "{app}\XTMonitor.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\XTMonitor.exe"; Check: IsUpgrade; Flags: nowait runasoriginaluser
Filename: "{app}\XTMonitor.exe"; Description: "立即打开 XT 监控助手"; Check: IsFirstInstall; Flags: nowait postinstall skipifsilent runasoriginaluser

[Code]
const
  MonitorTitle = 'XT 监控助手';
  ExitTitle = '退出 XT 监控助手';
  WmClose = $0010;
  WmGetText = $000D;
  WmCommand = $0111;
  ConfirmYes = 6;
  ConfirmNo = 7;
  ProcessExited = 0;
  ProcessStillRunning = 258;
  ProcessQueryAndWait = $101000;
  EventModifyState = $0002;

var
  Upgrading: Boolean;

function FindNamedWindow(Parent, After, ClassName: HWND; Name: String): HWND;
  external 'FindWindowExW@user32.dll stdcall';
function FindTypedWindow(Parent, After: HWND; ClassName: String; Name: Integer): HWND;
  external 'FindWindowExW@user32.dll stdcall';
function FindTitledDialog(Parent, After: HWND; ClassName, Name: String): HWND;
  external 'FindWindowExW@user32.dll stdcall';
function GetWindowThreadProcessId(Window: HWND; var ProcessId: Cardinal): Cardinal;
  external 'GetWindowThreadProcessId@user32.dll stdcall';
function ReadDialogText(Window: HWND; MessageId: Cardinal; Capacity: Integer; Text: String;
  Flags, Timeout: Cardinal; var Count: Integer): Integer;
  external 'SendMessageTimeoutW@user32.dll stdcall';
function GetDlgItem(Dialog: HWND; ControlId: Integer): HWND;
  external 'GetDlgItem@user32.dll stdcall';
function PostMessage(Window: HWND; MessageId: Cardinal; Param, Extra: Integer): Boolean;
  external 'PostMessageW@user32.dll stdcall';
function OpenProcess(Access: Cardinal; Inherit: Boolean; ProcessId: Cardinal): THandle;
  external 'OpenProcess@kernel32.dll stdcall';
function QueryFullProcessImageName(ProcessHandle: THandle; Flags: Cardinal; FileName: String; var Size: Cardinal): Boolean;
  external 'QueryFullProcessImageNameW@kernel32.dll stdcall';
function OpenEvent(Access: Cardinal; Inherit: Boolean; Name: String): THandle;
  external 'OpenEventW@kernel32.dll stdcall';
function SetEvent(Event: THandle): Boolean;
  external 'SetEvent@kernel32.dll stdcall';
function ResetEvent(Event: THandle): Boolean;
  external 'ResetEvent@kernel32.dll stdcall';
function CloseHandle(Handle: THandle): Boolean;
  external 'CloseHandle@kernel32.dll stdcall';
function WaitForSingleObject(Handle: THandle; Milliseconds: Cardinal): Cardinal;
  external 'WaitForSingleObject@kernel32.dll stdcall';

function IsUpgrade: Boolean;
begin
  Result := Upgrading;
end;

function IsFirstInstall: Boolean;
begin
  Result := not Upgrading;
end;

function InstalledMonitor(ExePath: String; var ProcessId: Cardinal; var Window: HWND): THandle;
var
  Size: Cardinal;
  ProcessHandle: THandle;
  ImagePath: String;
begin
  Result := 0;
  Window := 0;
  repeat
    Window := FindNamedWindow(0, Window, 0, MonitorTitle);
    if Window = 0 then Exit;
    ProcessId := 0;
    GetWindowThreadProcessId(Window, ProcessId);
    if ProcessId <> 0 then
    begin
      ProcessHandle := OpenProcess(ProcessQueryAndWait, False, ProcessId);
      if ProcessHandle <> 0 then
      begin
        Size := 32768;
        SetLength(ImagePath, Size);
        if QueryFullProcessImageName(ProcessHandle, 0, ImagePath, Size) then
        begin
          SetLength(ImagePath, Size);
          if CompareText(ImagePath, ExePath) = 0 then
          begin
            Result := ProcessHandle;
            Exit;
          end;
        end;
        CloseHandle(ProcessHandle);
      end;
    end;
  until False;
end;

function AnswerLegacyMonitor(ProcessId: Cardinal): Integer;
var
  Dialog, LabelWindow, Button: HWND;
  Owner: Cardinal;
  Body: String;
  Size: Integer;
  Answer: Integer;
begin
  Result := 0;
  Dialog := 0;
  repeat
    Dialog := FindTitledDialog(0, Dialog, '#32770', ExitTitle);
    if Dialog = 0 then Exit;
    Owner := 0;
    GetWindowThreadProcessId(Dialog, Owner);
    if Owner = ProcessId then
    begin
      LabelWindow := 0;
      repeat
        LabelWindow := FindTypedWindow(Dialog, LabelWindow, 'Static', 0);
        if LabelWindow = 0 then Break;
        SetLength(Body, 1024);
        Size := 0;
        if ReadDialogText(LabelWindow, WmGetText, Length(Body), Body, 2, 200, Size) = 0 then Continue;
        SetLength(Body, Size);
        Answer := 0;
        if Pos('退出会停止本机录像。', Body) = 1 then Answer := ConfirmYes;
        if Pos('片段仍在导出。', Body) = 1 then Answer := ConfirmNo;
        if Answer <> 0 then
        begin
          Button := GetDlgItem(Dialog, Answer);
          if (Button <> 0) and PostMessage(Dialog, WmCommand, Answer, Button) then Result := Answer;
          Exit;
        end;
      until False;
    end;
  until False;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ExePath: String;
  Window: HWND;
  ProcessId, WaitResult: Cardinal;
  ProcessHandle, UpgradeEvent: THandle;
  Attempt, NextClose, Answer: Integer;
  SentClose, ConfirmedClose: Boolean;
begin
  Result := '';
  ExePath := ExpandConstant('{app}\XTMonitor.exe');
  Upgrading := FileExists(ExePath);
  if not Upgrading then Exit;
  ProcessHandle := InstalledMonitor(ExePath, ProcessId, Window);
  if ProcessHandle = 0 then Exit;
  Log('Waiting for installed XTMonitor to close, PID ' + IntToStr(ProcessId));
  UpgradeEvent := OpenEvent(EventModifyState, False, 'Local\XTMonitor.Upgrade.' + IntToStr(ProcessId));
  try
    if UpgradeEvent <> 0 then
      if not SetEvent(UpgradeEvent) then
      begin
        CloseHandle(UpgradeEvent);
        UpgradeEvent := 0;
      end;
    if UpgradeEvent <> 0 then Log('Requested graceful shutdown through the XTMonitor upgrade event');
    SentClose := False;
    ConfirmedClose := False;
    NextClose := 0;
    for Attempt := 0 to 899 do
    begin
      WaitResult := WaitForSingleObject(ProcessHandle, 0);
      if WaitResult = ProcessExited then Exit;
      if WaitResult <> ProcessStillRunning then Break;
      if not ConfirmedClose and (Attempt >= NextClose) then
      begin
        Answer := AnswerLegacyMonitor(ProcessId);
        if Answer = ConfirmNo then
        begin
          SentClose := False;
          NextClose := Attempt + 30;
        end
        else if Answer = ConfirmYes then
        begin
          Log('Confirmed the installed XTMonitor recording shutdown');
          ConfirmedClose := True;
        end
        else if (UpgradeEvent = 0) and not SentClose then
          SentClose := PostMessage(Window, WmClose, 0, 0);
      end;
      Sleep(100);
    end;
    if UpgradeEvent <> 0 then ResetEvent(UpgradeEvent);
    Result := '监控助手仍在处理录像或导出。请稍后重试更新。';
  finally
    if UpgradeEvent <> 0 then CloseHandle(UpgradeEvent);
    CloseHandle(ProcessHandle);
  end;
end;
