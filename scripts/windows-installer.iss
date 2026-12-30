#ifndef Version
#define Version "1.0.3"
#endif
[Setup]
AppId=lanNet.Desktop
AppName=lanNet
AppVersion={#Version}
DefaultDirName={localappdata}\Programs\lanNet
DefaultGroupName=lanNet
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible arm64
ArchitecturesInstallIn64BitMode=x64compatible arm64
OutputDir=..\release-files
OutputBaseFilename=tg-tunnel-setup-windows-universal
SetupIconFile=..\icons\icon.ico
UninstallDisplayIcon={app}\lanNet.exe
DisableProgramGroupPage=yes
DisableDirPage=no
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "russian"; MessagesFile: "compiler:Languages\Russian.isl"
[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked
[Files]
Source: "..\payload\tg-tunnel-windows-amd64.exe"; DestDir: "{app}"; DestName: "lanNet.exe"; Check: not IsArm64; Flags: ignoreversion
Source: "..\payload\tg-tunnel-windows-arm64.exe"; DestDir: "{app}"; DestName: "lanNet.exe"; Check: IsArm64; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
[Icons]
Name: "{autoprograms}\lanNet"; Filename: "{app}\lanNet.exe"
Name: "{autodesktop}\lanNet"; Filename: "{app}\lanNet.exe"; Tasks: desktopicon
[Run]
Filename: "{app}\lanNet.exe"; Description: "{cm:LaunchProgram,lanNet}"; Flags: nowait postinstall skipifsilent
[Code]
var
  OptionsPage: TInputOptionWizardPage;
procedure InitializeWizard;
begin
  OptionsPage := CreateInputOptionPage(wpWelcome, 'Installation options', 'lanNet',
    'Standard installation uses the recommended user folder.', True, False);
  OptionsPage.Add('Standard installation');
  OptionsPage.Add('Advanced: choose installation directory');
  OptionsPage.SelectedValueIndex := 0;
end;
function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := (PageID = wpSelectDir) and (OptionsPage.SelectedValueIndex = 0);
end;
