; MeshSend Windows Installer (Inno Setup 6)
; Compile on Windows with: iscc deploy\windows\meshsend.iss

#define MyAppName "MeshSend"
#define MyAppVersion "0.1.14"
#define MyAppPublisher "MeshSend"
#define MyAppExeName "meshsend_app.exe"

[Setup]
AppId={{7B4E2D9A-5E31-4A1D-9C64-8F2E3B10A4D7}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={localappdata}\Programs\{#MyAppName}
DefaultGroupName={#MyAppName}
PrivilegesRequired=lowest
OutputDir=..\..\dist
OutputBaseFilename=MeshSend-Setup-{#MyAppVersion}-x64
SetupIconFile=meshsend.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes

[Tasks]
Name: "desktopicon"; Description: "Create a &desktop shortcut"; GroupDescription: "Additional shortcuts:"
Name: "addtopath"; Description: "Add MeshSend CLI (meshsend.exe) to user PATH"; GroupDescription: "CLI & Shell Integration:"
Name: "contextmenu"; Description: "Add 'Send with MeshSend' to Explorer right-click menu"; GroupDescription: "CLI & Shell Integration:"

[Files]
; CLI binary
Source: "..\..\dist\meshsend-windows-amd64.exe"; DestDir: "{app}"; DestName: "meshsend.exe"; Flags: ignoreversion
; Native Go C-ABI DLL + Flutter Windows GUI bundle (produced on Windows runner)
Source: "..\..\dist\windows\libmeshsend.dll"; DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist
Source: "..\..\app\build\windows\x64\runner\Release\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs skipifsourcedoesntexist

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Check: FileExists(ExpandConstant('{app}\{#MyAppExeName}'))
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon; Check: FileExists(ExpandConstant('{app}\{#MyAppExeName}'))
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[Registry]
; Explorer right-click file context menu -> launches meshsend send-prompt directly (no cmd.exe shell interpolation)
Root: HKCU; Subkey: "Software\Classes\*\shell\MeshSend"; ValueType: string; ValueName: ""; ValueData: "Send with MeshSend"; Tasks: contextmenu; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\*\shell\MeshSend\command"; ValueType: string; ValueName: ""; ValueData: """{app}\meshsend.exe"" send-prompt ""%1"""; Tasks: contextmenu

[Code]
procedure CurStepChanged(CurStep: TSetupStep);
var
  Path: string;
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
  begin
    if RegQueryStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', Path) then
    begin
      if Pos(LowerCase(ExpandConstant('{app}')), LowerCase(Path)) = 0 then
      begin
        if (Length(Path) > 0) and (Path[Length(Path)] <> ';') then
          Path := Path + ';';
        Path := Path + ExpandConstant('{app}');
        RegWriteExpandStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', Path);
      end;
    end
    else
      RegWriteExpandStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', ExpandConstant('{app}'));
  end;
end;
