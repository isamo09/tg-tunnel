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
WizardImageFile=..\icons\wizard.bmp
WizardSmallImageFile=..\icons\wizard-small.bmp
WizardResizable=yes
DisableWelcomePage=no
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

[CustomMessages]
english.SetupOptions=Install or manage lanNet
russian.SetupOptions=Установка и управление lanNet
english.SetupDetails=Standard installation uses the recommended folder.
russian.SetupDetails=Стандартная установка использует рекомендуемый каталог.
english.AdvancedOptions=Additional settings (installation folder and shortcuts)
russian.AdvancedOptions=Дополнительные настройки (каталог и ярлыки)
english.RemoveExisting=Uninstall installed lanNet
russian.RemoveExisting=Удалить установленный lanNet
english.RemoveFailed=The existing uninstaller could not be started.
russian.RemoveFailed=Не удалось запустить установленный деинсталлятор.
english.RemoveDone=Uninstallation completed. You can now close the installer or install again.
russian.RemoveDone=Удаление завершено. Можно закрыть установщик или установить приложение снова.

[Code]
var
  OptionsPage: TInputOptionWizardPage;
  RemoveButton: TNewButton;
  UninstallPath: String;

function FindUninstaller(): Boolean;
var
  Key, Value: String;
begin
  Key := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\lanNet.Desktop_is1';
  Result := RegQueryStringValue(HKCU64, Key, 'UninstallString', Value);
  if not Result then
    Result := RegQueryStringValue(HKCU32, Key, 'UninstallString', Value);
  if Result then begin
    UninstallPath := RemoveQuotes(Value);
    Result := FileExists(UninstallPath);
  end;
end;

procedure RemoveInstalled(Sender: TObject);
var
  ResultCode: Integer;
begin
  if not FindUninstaller() then begin
    RemoveButton.Enabled := False;
    exit;
  end;
  if not Exec(UninstallPath, '', '', SW_SHOW, ewWaitUntilTerminated, ResultCode) then
    MsgBox(CustomMessage('RemoveFailed'), mbError, MB_OK)
  else if not FindUninstaller() then begin
    RemoveButton.Enabled := False;
    MsgBox(CustomMessage('RemoveDone'), mbInformation, MB_OK);
  end;
end;

procedure InitializeWizard();
begin
  OptionsPage := CreateInputOptionPage(wpWelcome, CustomMessage('SetupOptions'),
    CustomMessage('SetupDetails'), '', False, False);
  OptionsPage.Add(CustomMessage('AdvancedOptions'));
  OptionsPage.Values[0] := False;
  RemoveButton := TNewButton.Create(WizardForm);
  RemoveButton.Parent := OptionsPage.Surface;
  RemoveButton.Caption := CustomMessage('RemoveExisting');
  RemoveButton.Left := 0;
  RemoveButton.Top := OptionsPage.SurfaceHeight - ScaleY(38);
  RemoveButton.Width := ScaleX(245);
  RemoveButton.Height := ScaleY(30);
  RemoveButton.Enabled := FindUninstaller();
  RemoveButton.OnClick := @RemoveInstalled;
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := ((PageID = wpSelectDir) or (PageID = wpSelectTasks)) and
    not OptionsPage.Values[0];
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Value: String;
begin
  if CurUninstallStep = usUninstall then begin
    if RegQueryStringValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'lanNet', Value) then
      if CompareText(Value, '"' + ExpandConstant('{app}\lanNet.exe') + '"') = 0 then
        RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'lanNet');
  end;
end;
