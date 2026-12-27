; ServerHub Agent — Inno Setup Script for Windows
; Compile with Inno Setup 6 (ISCC.exe):
;   iscc agent\setup.iss
;
; Interactive install:
;   Run ServerHubAgentSetup.exe and enter ServerHub URL + Agent Token.
;
; Silent / automated install:
;   ServerHubAgentSetup.exe /VERYSILENT /URL="https://imagesoft.in" /TOKEN="<AGENT_TOKEN>"

#define MyAppName "ServerHub Agent"
#define MyAppVersion "2.0.0"
#define MyAppPublisher "ServerHub"
#define MyAppExeName "serverhub-agent.exe"
#define MyTaskName "ServerHubAgent"

[Setup]
AppId={{8D4E2B6E-7B2C-4F1A-9A3D-5E8C1F4A9D20}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
OutputDir=dist
OutputBaseFilename=ServerHubAgentSetup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\{#MyAppExeName}

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Files]
Source: "{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion; AfterInstall: WriteEnvFile

[Run]
; Register and start the background Scheduled Task as SYSTEM (survives logoff and reboots)
Filename: "powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -Command ""$action = New-ScheduledTaskAction -Execute '{app}\{#MyAppExeName}' -WorkingDirectory '{app}'; $trigger = New-ScheduledTaskTrigger -AtStartup; $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1); $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest; Register-ScheduledTask -TaskName '{#MyTaskName}' -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force; Start-ScheduledTask -TaskName '{#MyTaskName}'"""; Flags: runhidden waituntilterminated; StatusMsg: "Registering and starting ServerHub Agent service..."

[UninstallRun]
Filename: "powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -Command ""Stop-ScheduledTask -TaskName '{#MyTaskName}' -ErrorAction SilentlyContinue; Unregister-ScheduledTask -TaskName '{#MyTaskName}' -Confirm:$false -ErrorAction SilentlyContinue; Stop-Process -Name 'serverhub-agent' -Force -ErrorAction SilentlyContinue"""; Flags: runhidden waituntilterminated; RunOnceId: "RemoveServerHubAgentTask"

[UninstallDelete]
Type: files; Name: "{app}\.env"

[Code]
var
  ConfigPage: TInputQueryWizardPage;

procedure InitializeWizard();
begin
  ConfigPage := CreateInputQueryPage(
    wpSelectDir,
    'Agent Configuration',
    'Connect this machine to your ServerHub instance.',
    'Enter the ServerHub URL and the Agent Token generated in the Servers tab.'
  );
  ConfigPage.Add('ServerHub URL:', False);
  ConfigPage.Add('Agent Token:', False);

  ConfigPage.Values[0] := ExpandConstant('{param:URL|https://imagesoft.in}');
  ConfigPage.Values[1] := ExpandConstant('{param:TOKEN|}');
end;

function NextButtonClick(CurPageID: Integer): Boolean;
begin
  Result := True;
  if CurPageID = ConfigPage.ID then
  begin
    if Trim(ConfigPage.Values[0]) = '' then
    begin
      MsgBox('Please enter the ServerHub URL (for example, https://imagesoft.in).', mbError, MB_OK);
      Result := False;
      Exit;
    end;
    if Trim(ConfigPage.Values[1]) = '' then
    begin
      MsgBox('Please enter the Agent Token from your ServerHub dashboard.', mbError, MB_OK);
      Result := False;
      Exit;
    end;
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  // Stop any running agent before overwriting serverhub-agent.exe
  Exec(
    'powershell.exe',
    '-NoProfile -ExecutionPolicy Bypass -Command "Stop-ScheduledTask -TaskName ''{#MyTaskName}'' -ErrorAction SilentlyContinue; Stop-Process -Name ''serverhub-agent'' -Force -ErrorAction SilentlyContinue"',
    '',
    SW_HIDE,
    ewWaitUntilTerminated,
    ResultCode
  );
end;

procedure WriteEnvFile();
var
  EnvContent: String;
  ServerUrl: String;
  AgentToken: String;
begin
  ServerUrl := Trim(ConfigPage.Values[0]);
  AgentToken := Trim(ConfigPage.Values[1]);
  EnvContent := 'SERVERHUB_URL=' + ServerUrl + #13#10 + 'AGENT_TOKEN=' + AgentToken + #13#10;
  SaveStringToFile(ExpandConstant('{app}\.env'), EnvContent, False);
end;
