# OTA updates

Images are signed with ECDSA P-256 over SHA-256 ([security](../security.md#ota-integrity)).

## Keys

    go run ./server/cmd/machiotsign keygen -out ota-signing

- `ota-signing.pem` is the private key. Keep it offline (or in a KMS). Anyone holding it can push code to every device.
- `ota-signing.pub.pem` is the public key. Set `ota.public_key_file` to it on the server. Firmware builds compile the same key in.

## Signing and uploading

    go run ./server/cmd/machiotsign sign -key ota-signing.pem .pio/build/esp32-standard/firmware.bin
    curl -H "Authorization: Bearer $TOKEN" -H "X-Signature: $(cat firmware.bin.sig)" \
      --data-binary @firmware.bin "https://iot.example.com/api/v1/firmware?board=esp32-devkit&version=1.2.0"

The server refuses an image whose signature does not verify, a board without the `ota` capability, a version it already has for that board, and anything over 4 MiB. Versions look like `1.2.0` or `1.2.0-rc.1`, at most 31 characters.

The signature covers the image bytes only. It does not cover the board or the version. `version` is advisory: the server and devices must not trust it for downgrade checks. Downgrades are not blocked: any user with `ota:write` can roll out an older signed image.

Devices download images from `GET /v1/device/firmware/{id}` with their device credentials. A dropped download restarts on the next `ota.start`; there is no Range resume yet.

### One command (dev)

`firmware/scripts/ota_publish.py` builds, signs and uploads in one step, and with `--rollout` starts a rollout:

    cd firmware
    python scripts/ota_publish.py -e esp32-standard --rollout

It reads `MACHIOT_TOKEN` (an API token with `ota:write`), `MACHIOT_PUBLIC_URL` (the server) and `IOT_OTA_KEY` (the path to `ota-signing.pem`) from the repo-root `.env`; a non-empty exported variable, `--server` or `--key` wins. The version defaults to `0.0.0-dev.<UTC time>`. An `http://` server adds `-DIOT_ALLOW_PLAINTEXT=1` to the build. With the dev compose stack, copy `ota-signing.pub.pem` to `firmware/certs/ota.pub.pem` and set `MACHIOT_OTA_PUBLIC_KEY_FILE=/run/certs/ota.pub.pem` in the root `.env`, then recreate `machiotd`. Without that key the server refuses uploads with `ota_disabled`.

## Rollouts

An operator starts a rollout with `POST /api/v1/rollouts` (`{"firmware_id": "…"}`; see the server API). The server sends `ota.start` to at most `ota.max_concurrent` online devices of the organisation at a time. Its `url` is `server.public_url` + `/v1/device/firmware/<id>`.

The server records each device's result from its next `hello`. The verdict counts only if the device booted after the job was sent, which the server works out from `hello.up` (seconds since boot). A reconnect without a reboot leaves the job `sent`.
- the new version: `succeeded`;
- the old version with `reset: "ota"` after an `ok` ack: `rolled_back`;
- a refused or expired `ota.start`, or no check-in within 10 minutes plus `ota.rollback_window`: `failed`. A job failed by an expired `ota.start` becomes `succeeded` if the device later boots the new version.

```mermaid
sequenceDiagram
  participant Op as Operator
  participant S as machiotd
  participant D as Device
  Op->>S: POST /api/v1/rollouts
  S->>D: ota.start (url, ver, size, sha256, sig), at most ota.max_concurrent at a time
  D->>S: ack ok
  D->>D: save job, restart
  D->>S: GET /v1/device/firmware/{id}
  D->>D: check size, SHA-256, signature, then boot new image as a trial
  alt reaches Ready within the window
    D->>S: hello (new version)
    Note over S: succeeded
  else not Ready, or two unconfirmed boots
    D->>D: revert to previous image
    D->>S: hello (old version, reset "ota")
    Note over S: rolled_back
  end
```

```mermaid
stateDiagram-v2
  [*] --> sent: ota.start sent
  sent --> sent: reconnect without reboot
  sent --> succeeded: boots new version
  sent --> rolled_back: old version, reset "ota", after ok ack
  sent --> failed: refused or expired ota.start, or no check-in in time
  failed --> succeeded: expired ota.start, later boots new version
```

To see a rollback without hardware, run `machiotsim --count 10 --ota-rollback 1 …` and roll an image out to the fleet. The first device reverts.

## On the device

Builds embed the public key with `scripts/embed_ota_key.py`, from `firmware/certs/ota.pub.pem` (ignored by
git) or `$IOT_OTA_PUBKEY`; a build without a key fails. On `ota.start` the device acks `ok`, saves the job
and restarts. The next boot downloads before the transport starts, hashing while it writes, and activates
the image only if size, SHA-256 and signature match; otherwise the server fails the job at its deadline.
The image boots as a trial and must reach `Ready` within `IOT_OTA_WINDOW_MS` (120 s; keep it equal to
`ota.rollback_window`). If it does not, or boots twice unconfirmed, the device goes back to the previous
image and its hello reports `reset: "ota"` (`rolled_back`).

Set the version with `IOT_FW_VERSION`, never by editing `kFw`: `PLATFORMIO_BUILD_FLAGS="'-DIOT_FW_VERSION=\"1.2.3\"'" pio run -e esp32-standard`, or `python scripts/release.py build <tag> <out>` for a release. It must equal the uploaded `version` (at most 31 characters); a mismatch reads as a rollback. ESP32 uses
the two `min_spiffs.csv` app slots. ESP8266 copies its sketch to free flash first, so on a 4 MB board each
image and backup must fit before the filesystem, about 1 MB max. nodemcuv2 uses `eagle.flash.4m2m.ld`; current images are about 525-535 KB.

## Release images

Each firmware GitHub release has one `iot-firmware-<version>-<env>.bin` per board env. Images for boards with the `ota` cap have a `.sig` made with the production key. The notes table gives the `board=` value for each image.

- Upload with `POST /api/v1/firmware?board=<profile>&version=<version>`, using the version exactly as the release names it and the `.sig` as `X-Signature` (see [Signing and uploading](#signing-and-uploading)). The image reports the version in hello `fw`; a rollout job becomes `succeeded` only when they match.
- Release images trust ISRG Root X1 (`firmware/certs/ca.pem`) and the production OTA public key. If your server uses another CA or key, build from source.
- Dev builds report `0.0.0-dev`. To stamp a version by hand: `PLATFORMIO_BUILD_FLAGS="'-DIOT_FW_VERSION=\"1.2.3-mine\"'" pio run -e <env>`. At most 31 characters.
- Release builds keep `IOT_OTA_WINDOW_MS` at 120000. Keep the server's `ota.rollback_window` at `120s`.

## Build key

- machiotd signs the images it builds (Firmware tab, loop deploys) with the build key from `ota.build_key_file`.
  Release CI keeps signing with the release key. See [ADR 0021](../adr/0021-separate-build-key.md).
- An image built with `accept_build_key: true` embeds the release key and the build key, and accepts an
  update signed by either. `embed_ota_key.py` embeds `certs/ota.build.pub.pem` when that file is present, or
  the PEM named by `IOT_OTA_BUILD_PUBKEY`. An empty `IOT_OTA_BUILD_PUBKEY` embeds none.
- Release builds (`scripts/release.py`) set `IOT_OTA_BUILD_PUBKEY=""`, so release images never embed the build key.
- `accept_build_key: false` embeds only the release key: that device then takes release-signed updates only.
- **First flash over USB.** A device running a release-CI image, or one from before the build key existed, knows only the
  release key and refuses machiotd builds. Flash it once over USB with `certs/ota.build.pub.pem` in place
  (`pio run -e <env> -t upload`). Every deploy after that goes over the air.
