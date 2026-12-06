; Windows setup for Machiot desktop mode. Built by .github/workflows/installers.yml:
;   iscc /DAppVersion=1.2.3 /DSrc=<folder with machiotd.exe, machiotsim.exe, LICENSE> machiot.iss
; The shortcut runs "machiotd --desktop serve" in a console window: the dashboard opens in the browser, and
; closing the window stops Machiot. Data stays in %APPDATA%\machiot on uninstall.

#ifndef AppVersion
  #define AppVersion "0.0.0-dev"
#endif
#ifndef Src
  #define Src "."
#endif

[Setup]
AppId={{6C1E2F4A-9B7D-4E35-8C2A-5D0F1B3A7E91}
AppName=Machiot
AppVersion={#AppVersion}
AppPublisher=Machiot
AppPublisherURL=https://github.com/machiot/machiot
DefaultDirName={autopf}\Machiot
DefaultGroupName=Machiot
DisableProgramGroupPage=yes
LicenseFile={#Src}\LICENSE
; Admin: Program Files, and the firewall rule that lets boards on the network reach ports 8443 (HTTPS) and 8883 (MQTTS).
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputBaseFilename=machiot-{#AppVersion}-windows-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
; The setup file's own icon. The shortcuts take machiotd.exe's, embedded from server/cmd/machiotd/machiotd.rc.
SetupIconFile=machiot.ico
; Side panel of the Welcome and Finish pages, and the header icon of the others. Setup picks the size for the screen's scaling.
WizardImageFile=wizard-side.bmp,wizard-side-2x.bmp
WizardSmallImageFile=wizard-small.bmp,wizard-small-2x.bmp
UninstallDisplayIcon={app}\machiotd.exe

[Files]
Source: "{#Src}\machiotd.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Src}\machiotsim.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Src}\LICENSE"; DestDir: "{app}"; DestName: "LICENSE.txt"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[Icons]
Name: "{group}\Machiot"; Filename: "{app}\machiotd.exe"; Parameters: "--desktop serve"; Comment: "Start Machiot and open the dashboard"
Name: "{group}\Uninstall Machiot"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Machiot"; Filename: "{app}\machiotd.exe"; Parameters: "--desktop serve"; Comment: "Start Machiot and open the dashboard"; Tasks: desktopicon

[Run]
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""Machiot"""; Flags: runhidden
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall add rule name=""Machiot"" dir=in action=allow protocol=TCP localport=8443,8883 program=""{app}\machiotd.exe"" enable=yes"; Flags: runhidden; StatusMsg: "Allowing boards on your network to connect…"
Filename: "{app}\machiotd.exe"; Parameters: "--desktop serve"; Description: "Start Machiot now"; Flags: postinstall nowait skipifsilent runasoriginaluser

[UninstallRun]
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""Machiot"""; Flags: runhidden; RunOnceId: "DelFirewallRule"
