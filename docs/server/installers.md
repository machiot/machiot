# Installers

Each `vX.Y.Z` release has desktop-mode installers next to the archives:

| File | Installs | Start Machiot |
|---|---|---|
| `machiot-<version>-windows-setup.exe` | `machiotd.exe` and `machiotsim.exe` in Program Files, a firewall rule for port 8443 | **Machiot** in the Start menu or on the desktop |
| `machiot-<version>-macos.pkg` | `machiotd` and `machiotsim` (universal) in `/usr/local/bin`, and `Machiot.app` | **Machiot** in Applications |
| `machiot_<version>_amd64.deb`, `.rpm` (and `arm64`) | `machiotd` and `machiotsim` in `/usr/bin`, a menu entry | **Machiot** in the applications menu |

Each shortcut runs `machiotd --desktop serve` in a terminal window. Closing that window stops Machiot. The first start shows a setup page in the browser while it downloads the database. Then it asks you to create the owner account. In the background it installs the firmware builder: a private Python if the computer has none, PlatformIO, and the ESP toolchains (about 1 GB). The dashboard shows each download with a progress bar. Data stays in `<user config dir>/machiot`, also after an uninstall.

The Linux packages come from GoReleaser (`nfpms` in [`.goreleaser.yaml`](../../.goreleaser.yaml)). The Windows setup ([Inno Setup](../../deploy/installer/windows/machiot.iss)) and the macOS package ([build.sh](../../deploy/installer/macos/build.sh)) come from [`installers.yml`](../../.github/workflows/installers.yml). `release.yml` calls that workflow after GoReleaser. You can also run it by hand for an existing tag. On a pull request that changes the installers, it builds them from a snapshot and keeps them as workflow artifacts.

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
