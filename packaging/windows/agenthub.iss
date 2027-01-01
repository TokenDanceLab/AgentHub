; AgentHub native Windows installer script (Inno Setup 6).
;
; Defines supplied by scripts/release/build-windows-installer.py; every define has a
; default so the script can also be compiled directly with ISCC.exe:
;   MyAppVersion   workbench version (e.g. 0.1.0 or 0.1.0-rc.1)
;   MyVersionQuad  numeric four-part version for the Setup.exe version resource
;   MySourceDir    directory holding the built executables and license/notice files
;   MyOutputDir    directory that receives AgentHub-Setup-<version>-windows-amd64.exe
;   MyIconFile     optional .ico used for Setup.exe and shortcuts
;   MyChineseIsl   optional MessagesFile path enabling the Simplified Chinese UI

#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif
#ifndef MyVersionQuad
  #define MyVersionQuad "0.0.0.0"
#endif
#ifndef MySourceDir
  #define MySourceDir AddBackslash(SourcePath) + "..\..\dist"
#endif
#ifndef MyOutputDir
  #define MyOutputDir "..\..\dist"
#endif
#ifndef MyIconFile
  #define MyIconFile ""
#endif
#ifndef MyChineseIsl
  #define MyChineseIsl ""
#endif

#define MyAppName "AgentHub"
#define MyAppPublisher "TokenDanceLab"
#define MyAppURL "https://github.com/TokenDanceLab/agenthub"

[Setup]
; Fixed AppId keeps upgrades in place and avoids duplicate uninstall entries.
AppId={{A3E1B9C4-7F2D-4E8A-9C61-5D0B2F7A4E93}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}/issues
AppUpdatesURL={#MyAppURL}/releases
VersionInfoCompany={#MyAppPublisher}
VersionInfoDescription={#MyAppName} Setup
VersionInfoProductName={#MyAppName}
VersionInfoProductTextVersion={#MyAppVersion}
VersionInfoProductVersion={#MyVersionQuad}
VersionInfoTextVersion={#MyAppVersion}
VersionInfoVersion={#MyVersionQuad}
; Per-user install by default: {autopf} resolves to %LocalAppData%\Programs, so no UAC prompt.
; The optional dialog lets the user request an all-users (elevated) install instead.
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
DefaultDirName={autopf}\AgentHub
DisableDirPage=auto
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64
ArchitecturesInstallIn64BitMode=x64
OutputDir={#MyOutputDir}
OutputBaseFilename=AgentHub-Setup-{#MyAppVersion}-windows-amd64
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
LicenseFile={#MySourceDir}\LICENSE
CloseApplications=yes
RestartApplications=no
Uninstallable=yes
UninstallDisplayName={#MyAppName}
UninstallDisplayIcon={app}\agenthub-desktop.exe
#if Len(MyIconFile) > 0
SetupIconFile={#MyIconFile}
#endif

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
; Simplified Chinese UI is enabled when ChineseSimplified.isl is present (the build
; script detects it next to ISCC.exe or in packaging/windows/ and sets MyChineseIsl).
#if Len(MyChineseIsl) > 0
Name: "chinesesimplified"; MessagesFile: "{#MyChineseIsl}"
#endif

[CustomMessages]
AdditionalTasks=Additional tasks:
AddCliToPath=Add &agenthub CLI to the user PATH
chinesesimplified.AdditionalTasks=附加任务：
chinesesimplified.AddCliToPath=将 &agenthub 命令行添加到用户 PATH

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalTasks}"; Flags: unchecked
Name: "addpath"; Description: "{cm:AddCliToPath}"; GroupDescription: "{cm:AdditionalTasks}"; Flags: unchecked

[Files]
Source: "{#MySourceDir}\agenthub-desktop.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#MySourceDir}\agenthub.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#MySourceDir}\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
#if FileExists(AddBackslash(MySourceDir) + "THIRD_PARTY_NOTICES.md")
Source: "{#MySourceDir}\THIRD_PARTY_NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
#endif
#if FileExists(AddBackslash(MySourceDir) + "UI-LICENSES.txt")
Source: "{#MySourceDir}\UI-LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion
#endif

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\agenthub-desktop.exe"; WorkingDir: "{app}"; Comment: "{cm:LaunchProgram,{#MyAppName}}"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\agenthub-desktop.exe"; WorkingDir: "{app}"; Tasks: desktopicon; Comment: "{cm:LaunchProgram,{#MyAppName}}"

[Run]
Filename: "{app}\agenthub-desktop.exe"; Description: "{cm:LaunchProgram,{#MyAppName}}"; Flags: nowait postinstall skipifsilent

; No [UninstallDelete] section on purpose: user data lives in %APPDATA%\AgentHub and
; must survive uninstall and in-place upgrades.

[Code]
// PATH editing touches HKCU\Environment\Path directly so the CLI task never needs
// administrative rights, and preserves REG_EXPAND_SZ entries in the user PATH.
procedure SendMessageTimeout(hWnd: Integer; Msg: Cardinal; wParam: Integer; lParam: String; fuFlags: Cardinal; uTimeout: Cardinal; var lpdwResult: Int64);
  external 'SendMessageTimeoutW@user32.dll stdcall';

function NormalizePathDir(const Value: String): String;
var
  S: String;
  Done: Boolean;
begin
  S := Trim(Value);
  if Length(S) >= 2 then
  begin
    if (S[1] = '"') and (S[Length(S)] = '"') then
      S := Copy(S, 2, Length(S) - 2);
  end;
  S := Trim(S);
  Done := False;
  while (not Done) and (Length(S) > 3) do
  begin
    if S[Length(S)] = '\' then
      Delete(S, Length(S), 1)
    else
      Done := True;
  end;
  Result := S;
end;

function PathHasDir(const PathValue, Dir: String): Boolean;
var
  Rest, Entry: String;
  P: Integer;
begin
  Result := False;
  Rest := PathValue;
  while (Rest <> '') and (not Result) do
  begin
    P := Pos(';', Rest);
    if P = 0 then
    begin
      Entry := Rest;
      Rest := '';
    end
    else
    begin
      Entry := Copy(Rest, 1, P - 1);
      Rest := Copy(Rest, P + 1, Length(Rest) - P);
    end;
    if CompareText(NormalizePathDir(Entry), NormalizePathDir(Dir)) = 0 then
      Result := True;
  end;
end;

function AddDirToPath(const PathValue, Dir: String): String;
begin
  if PathHasDir(PathValue, Dir) then
    Result := PathValue
  else if Trim(PathValue) = '' then
    Result := Dir
  else if PathValue[Length(PathValue)] = ';' then
    Result := PathValue + Dir
  else
    Result := PathValue + ';' + Dir;
end;

function RemoveDirFromPath(const PathValue, Dir: String): String;
var
  Rest, Entry: String;
  P: Integer;
begin
  if not PathHasDir(PathValue, Dir) then
  begin
    Result := PathValue;
  end
  else
  begin
    Result := '';
    Rest := PathValue;
    while Rest <> '' do
    begin
      P := Pos(';', Rest);
      if P = 0 then
      begin
        Entry := Rest;
        Rest := '';
      end
      else
      begin
        Entry := Copy(Rest, 1, P - 1);
        Rest := Copy(Rest, P + 1, Length(Rest) - P);
      end;
      if CompareText(NormalizePathDir(Entry), NormalizePathDir(Dir)) <> 0 then
      begin
        if Entry <> '' then
        begin
          if Result <> '' then
            Result := Result + ';';
          Result := Result + Entry;
        end;
      end;
    end;
  end;
end;

procedure NotifyEnvironmentChanged;
var
  NotificationResult: Int64;
begin
  // WM_SETTINGCHANGE with lParam "Environment" tells Explorer to reload the user environment.
  SendMessageTimeout($FFFF, $001A, 0, 'Environment', $0002, 5000, NotificationResult);
end;

procedure AddCliToUserPath;
var
  PathValue, NewValue: String;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', PathValue) then
    PathValue := '';
  NewValue := AddDirToPath(PathValue, ExpandConstant('{app}'));
  if NewValue <> PathValue then
  begin
    if RegWriteExpandStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', NewValue) then
      NotifyEnvironmentChanged;
  end;
end;

procedure RemoveCliFromUserPath;
var
  PathValue, NewValue: String;
begin
  if RegQueryStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', PathValue) then
  begin
    NewValue := RemoveDirFromPath(PathValue, ExpandConstant('{app}'));
    if NewValue <> PathValue then
    begin
      if RegWriteExpandStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', NewValue) then
        NotifyEnvironmentChanged;
    end;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    if WizardIsTaskSelected('addpath') then
      AddCliToUserPath;
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    RemoveCliFromUserPath;
end;
