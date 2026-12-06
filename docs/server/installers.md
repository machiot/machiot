# Installers

Each `vX.Y.Z` release has desktop-mode installers next to the archives:

| File | Installs | Start Machiot |
|---|---|---|
| `machiot-<version>-windows-setup.exe` | `machiotd.exe` and `machiotsim.exe` in Program Files, a firewall rule for ports 8443 and 8883 | **Machiot** in the Start menu or on the desktop |
| `machiot-<version>-macos.pkg` | `machiotd` and `machiotsim` (universal) in `/usr/local/bin`, and `Machiot.app` | **Machiot** in Applications |
| `machiot_<version>_amd64.deb`, `.rpm` (and `arm64`) | `machiotd` and `machiotsim` in `/usr/bin`, a menu entry | **Machiot** in the applications menu |

Each shortcut runs `machiotd --desktop serve` in a terminal window. Closing that window stops Machiot. The first start shows a setup page in the browser while it downloads the database. Then it asks you to create the owner account. In the background it installs the firmware builder: a private Python if the computer has none, PlatformIO, and the ESP toolchains (about 1 GB). The dashboard shows each download with a progress bar. Data stays in `<user config dir>/machiot`, also after an uninstall.

Desktop mode also checks GitHub releases for newer `machiotd` versions (on startup and every 6 hours) and downloads the platform installer to `<data dir>/updates` (or asks first if **Download updates automatically** is turned off in **Settings → Updates**). When ready, the dashboard notifies admins with an **Install update** action that launches the Windows setup or macOS `.pkg` (or shows the `apt`/`dnf` command on Linux). You can also run `machiotd update check`, `download`, or `install` from the command line.

The Linux packages come from GoReleaser (`nfpms` in [`.goreleaser.yaml`](../../.goreleaser.yaml)). The Windows setup ([Inno Setup](../../deploy/installer/windows/machiot.iss)) and the macOS package ([build.sh](../../deploy/installer/macos/build.sh)) come from [`installers.yml`](../../.github/workflows/installers.yml). `release.yml` calls that workflow after GoReleaser. You can also run it by hand for an existing tag. On a pull request that changes the installers, it builds them from a snapshot and keeps them as workflow artifacts.

## Desktop mode

`machiotd --desktop serve` runs its own private PostgreSQL. The first start downloads PostgreSQL 16 into `<user config dir>/machiot` (change it with `--data-dir`), and data and the database password stay there. The browser shows its progress, then asks you to create the owner account (or add it from a second terminal with `machiotd --desktop user add --email you@example.com --role owner`). The dashboard opens in your browser at http://localhost:8444 (`--no-browser` to skip).

In desktop mode, devices connect over TLS to this computer's LAN address (`https://<LAN IP>:8443`, MQTTS on 8883). machiotd makes its own certificate authority in `<data dir>/tls`. To set up a board, use **Add device → Flash over USB** in Chrome or Edge. It builds the firmware on this computer (next paragraph), or, while the builder is not available, downloads the latest firmware release (once; it is then cached). It then flashes the board, gives it the Wi-Fi details, the server address and the CA, and adds it. Allow machiotd through the firewall when your OS asks. Give this computer a fixed LAN address (a DHCP reservation in your router): if the address changes, boards set up earlier can no longer reach it.

Loop deploys and the Firmware tab build firmware. In desktop mode, machiotd runs the firmware builder itself. On the first start it installs, in the background and with progress bars in the dashboard: a private Python (when the computer has no Python 3.9 or newer), PlatformIO into `<data dir>/fwbuild`, and the ESP toolchains (about 1 GB). That takes several minutes once. The builder signs with its own build key in `<data dir>/fwbuild`. Boards flashed over USB from the dashboard accept it; boards flashed with a release image do not, so flash those over USB once. Deploys need a release build of machiotd, not a `dev` one.

## Signing

The installers are unsigned unless these repository secrets exist. Unsigned, Windows SmartScreen shows "Windows protected your PC" (**More info → Run anyway**). macOS refuses to open the package; right-click it and choose **Open**, or allow it in **System Settings → Privacy & Security**.

| Secret | What it is |
|---|---|
| `WINDOWS_CERT_PFX` | A code signing certificate and key, as a base64 `.pfx` |
| `WINDOWS_CERT_PASSWORD` | The `.pfx` password |
| `MAC_APP_P12` | The "Developer ID Application" certificate and key, as a base64 `.p12` |
| `MAC_INSTALLER_P12` | The "Developer ID Installer" certificate and key, as a base64 `.p12` |
| `MAC_P12_PASSWORD` | The password of both `.p12` files |
| `MAC_NOTARY_KEY` | An App Store Connect API key (the `.p8` text) for notarization |
| `MAC_NOTARY_KEY_ID`, `MAC_NOTARY_ISSUER` | That key's ID and issuer ID |

**Windows:** buy an OV or EV code signing certificate from a certificate authority (DigiCert, Sectigo, SSL.com). SmartScreen trusts a new certificate after it has seen enough downloads. Certificates issued since June 2023 come on a hardware token or in a cloud HSM, not as a `.pfx`. For those, swap the `signtool /f` steps for the vendor's signing tool, or use [Azure Trusted Signing](https://learn.microsoft.com/azure/trusted-signing/) (`azure/trusted-signing-action`).

**macOS:** join the Apple Developer Program. In Certificates, create a "Developer ID Application" and a "Developer ID Installer" certificate, and export each with its key from Keychain Access as `.p12`. In App Store Connect → Users and Access → Integrations, create an API key for notarization. The workflow signs the binaries with the hardened runtime, signs the package, notarizes it with `notarytool`, and staples the ticket.

Encode a file for a secret with `base64 -i cert.p12 | pbcopy` (macOS) or `[Convert]::ToBase64String([IO.File]::ReadAllBytes("cert.pfx"))` (PowerShell).
