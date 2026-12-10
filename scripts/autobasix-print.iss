; Inno Setup installer script for Autobasix Print (Windows)
; Compile with: iscc /DMyAppVersion=2.0.0 scripts\autobasix-print.iss

#ifndef MyAppVersion
  #define MyAppVersion "2.0.0"
#endif

[Setup]
AppId={{7B2E6B3D-9E6E-49B2-9A9F-1C34D9E61F01}
AppName=Autobasix Print
AppVersion={#MyAppVersion}
AppPublisher=Autobasix
AppPublisherURL=https://autobasix.com
DefaultDirName={localappdata}\Autobasix\Print
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=dist
OutputBaseFilename=AutobasixPrintSetup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "autostart"; Description: "Iniciar automáticamente con Windows"; Flags: checkedonce

[Files]
Source: "..\autobasix-bridge-windows-amd64.exe"; DestDir: "{app}"; DestName: "autobasix-print.exe"; Flags: ignoreversion

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "AutobasixPrint"; ValueData: """{app}\autobasix-print.exe"""; Tasks: autostart; Flags: uninsdeletevalue

[Run]
Filename: "powershell.exe"; Parameters: "-NoProfile -Command ""try {{ Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8182/shutdown -TimeoutSec 2 }} catch {{}}"""; Flags: runhidden waituntilterminated
Filename: "{app}\autobasix-print.exe"; Description: "Iniciar Autobasix Print"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "powershell.exe"; Parameters: "-NoProfile -Command ""try {{ Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8182/shutdown -TimeoutSec 2 }} catch {{}}"""; Flags: runhidden waituntilterminated
