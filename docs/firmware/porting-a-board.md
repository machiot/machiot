# Porting a Board

Adding a board takes two things: a **board profile** (JSON) and a **HAL** implementation. No changes to the core, transports or server code are needed.

## 1. Write the board profile

Create `profiles/<board-id>.json`. The ID is lowercase with hyphens, for example `esp32-devkit`.

```json
{
  "id": "esp32-devkit",
  "name": "ESP32 DevKitC",
  "mcu": "esp32",
  "hal": "esp32",
  "ram": 327680,
  "caps": ["gpio", "adc", "pwm", "ota", "taskman", "i2c", "loop"],
  "network": ["wifi"],
  "adc": { "bits": 12, "max": 4095 },
  "pwm": { "freq_min": 1, "freq_max": 40000 },
  "pins": [
    { "p": 2,  "label": "GPIO2 (LED)", "modes": ["input", "input_pullup", "input_pulldown", "output", "pwm"] },
    { "p": 6,  "label": "GPIO6", "reserved": "connected to SPI flash" },
    { "p": 34, "label": "GPIO34", "modes": ["input", "adc"], "input_only": true }
  ],
  "i2c": { "pins": [{ "sda": 21, "scl": 22 }], "hz": [100000, 400000], "max_xfer": 128 },
  "limits": {
    "max_envelope": 4096,
    "tasks": {
      "sample_inputs": { "min_ms": 5, "max_ms": 1000 },
      "telemetry": { "min_ms": 1000, "max_ms": 3600000 },
      "taskman": { "min_ms": 5000, "max_ms": 3600000 },
      "loop": { "min_ms": 10, "max_ms": 1000 }
    }
  }
}
```

| Field | Meaning |
|---|---|
| `ram` | The data RAM in bytes. The server raises a low-memory alert when the lowest free heap falls below 10% of it. |
| `caps` | Capabilities this board supports; must match what the HAL implements |
| `network` | `wifi`, `ethernet` |
| `pins[].modes` | Modes allowed on the pin. A pin with no `modes` cannot be used. |
| `pins[].reserved` | Reason the pin must never be touched. Shown in the dashboard. |
| `pins[].input_only` | Pin cannot drive output |
| `i2c` | The I²C bus, present exactly when `caps` lists `i2c`. `pins` lists the allowed SDA/SCL pairs (the first is the default; both pins need `output` and `input_pullup`). `hz` lists the allowed speeds. `max_xfer` is the most bytes in one write or read: the `Wire` buffer, 128 on the ESP32 and ESP8266 cores. |
| `limits` | Bounds the server and firmware both enforce. Task bounds are in milliseconds (`min_ms`, `max_ms`). |

The profile is the single source of truth for pin safety. The server embeds `profiles/` at build time. The firmware's profile table is generated from it:

```
go run ./profiles/cmd/profileheader -o firmware/lib/IotCore/include/iot_board_profiles.h
```

Validate the profile with `go test ./profiles/...`. It loads every profile strictly (unknown fields are errors), checks it, and fails if the generated header is out of date.

## 2. Implement the HAL

Create `firmware/lib/IotHal<Name>/` with a `library.json` that names the board's `platforms` and `frameworks` (so the `native` env skips it) and the strict flags (`-Werror -Wshadow -Wconversion -fno-exceptions -fno-rtti`). Include vendor headers through one `<name>_vendor.h` that silences their warnings, as `esp32_vendor.h` does. `lib/IotHalEsp32/` is the reference.

`lib/IotHalEsp8266/` is the same design on a smaller core: EEPROM emulation instead of NVS, RTC memory for the restart flag, BearSSL with SNTP time, and a pre-script (`scripts/embed_ca.py`) where the core cannot embed files. Compare the two to see what is board glue.

IotCore needs three structs of function pointers. Fill each one once and pass it to the constructor:

| Interface | Header | Functions |
|---|---|---|
| `PinHal` | `iot_device.h` | `setMode(ctx, pin, PinMode)`, `write(ctx, pin, level)`, `read(ctx, pin, PinMode)` (digital level or raw ADC), `pwm(ctx, pin, dutyPerMille, freqHz)` (`freqHz` 0 keeps the frequency) |
| `SysHal` | `iot_runtime.h` | `millis(ctx)`, `feedWatchdog(ctx)`, `restart(ctx)`, `randomBytes(ctx, out, n)` (hardware RNG), `rssi(ctx)` (Wi-Fi signal in dBm, 0 when not on Wi-Fi), and `lock(ctx)`/`unlock(ctx)`: both null for one scheduler, or a mutex plus a real-time `Scheduler` passed to `Device` and a task that calls `Runtime::rtTick()` (see `src/esp32/main.cpp`, [ADR 0022](../adr/0022-rt-task-esp32.md)) |
| `Link` | `iot_runtime.h` | `connected(ctx)`, `send(ctx, data, len)` (one encoded envelope; true once the transport accepted it) |

- `micros` → `micros()` (32-bit, wraps; only differences are used).
- `memory` → fill `MemReport`: free heap, lowest free heap since boot, largest free block, stack high-water mark in bytes (0 if the board cannot measure it).
- `watchdogMs` → the watchdog timeout that `feedWatchdog` resets; 0 if none. Used only for `health.wdn`.

The board library also provides, with no IotCore interface:

- `void iot::assertFailed(const char* file, uint32_t line)`: log when `kLog`, record the reason, restart. It must not return.
- The reset reason for `HelloInfo` (`ResetReason`), read once at boot.
- Credential storage: `loadCredentials`, `saveCredentials`, `clearCredentials` over `iot::Credentials`, refusing anything `checkCredentials` refuses.
- The transport: an object that owns its client, exposes `Link link()`, and has a `poll(nowMs, jitter)` that keeps the connection, reconnects with `iot::Backoff`, and hands inbound envelopes to `Runtime::receive` from the main loop through an `iot::Inbox`. MQTT topics come from `upTopic`, `downTopic` and `uplinkType` (`iot_mqtt.h`).
- Provisioning (`ensureProvisioned`): join the network, and on first boot get credentials with `encodeProvisionRequest` and `parseProvisionResponse` (`iot_provision.h`).
- The provision response must carry a `Content-Length` (a proxy must not chunk it). A save failure after a 200 spends the single-use token, so re-issue a token before retrying.
- `src/<board>/main.cpp`: board objects in function-local statics, `Device(kBoardProfile, pins.hal())`, `Runtime(device, sys.hal(), link, HelloInfo{fw, reset})`; `setup()` provisions, then `sys.begin()`, transport `begin`, `runtime().begin()`; `loop()` calls `runtime().loop()` only.

Register the built-in `transport` task before `Runtime::begin()`: `device.scheduler().addTask("transport", 0, 0, pollFn, &transport)`. `loop()` only calls `runtime.loop()`.

Rules:
- The HAL holds no protocol logic. `Device` checks pins, modes and ranges against the profile before it calls `PinHal`.
- No allocation after `begin()` in our code ([coding standard](coding-standard.md)). Vendor code that allocates needs a row in [deviations](deviations.md).
- A capability the HAL does not implement must not be in the profile's `caps`.

## OtaHal (boards with the `ota` cap)

Every pointer is set (`iot_ota.h`). `save` keeps the `OtaRecord` across power cuts. `begin`, `write` and
`end` stage an image, which boots only after `end()` returns true. `shaBegin`/`shaUpdate`/`shaEnd` hash
it; `verify` checks ECDSA P-256 (DER) over the digest. `confirm` marks the image good; `rollback` goes back
and restarts. In `setup()`: `boot(kFw)` first, roll back on `Rollback`; download on `Download` once WiFi is
up and before the transport; register `addTask("ota", 0, 0, otaStep, &agent)` before `Runtime::begin()`;
report `ResetReason::Ota` when `boot` returned `RolledBack`. A board without OTA leaves `ota` out of its caps.

## I2cHal (boards with the `i2c` cap)

`I2cHal` (`iot_device.h`) is a fourth, optional struct, passed as the third argument: `Device(kBoardProfile, pins.hal(), i2c.hal())`. Without it the default `kNoI2c` (all null) applies, and the profile must leave `i2c` out of its caps. The profile's `i2c` block is described in step 1.

| Function | Does |
|---|---|
| `begin(ctx, sda, scl, hz)` | Start the bus on that pair at that speed; false if it cannot. |
| `end(ctx)` | Stop the bus and release both pins (ESP32: `Wire.end()`; ESP8266: set SDA and SCL to `INPUT`). |
| `probe(ctx, addr)` | Empty write to `addr`. |
| `write(ctx, addr, data, len, stop)` | Write `len` bytes; `stop` false keeps the bus for a repeated start before a read. |
| `read(ctx, addr, out, len)` | Read `len` bytes into `out`. |

Each returns `I2cResult` `Ok`, `Nack` (address not acknowledged) or `BusError` (anything else). Map Arduino `Wire` with `i2cFromEndTransmission(code)` (0 Ok, 2 Nack, other BusError) and `i2cFromRequestFrom(got, want)` (equal Ok, 0 Nack, short BusError), both in `iot_device.h`. `Device` checks addresses, lengths and the profile before it calls the HAL, so the HAL holds no protocol logic. `max_xfer` in the profile must not exceed the core's `Wire` buffer. `lib/IotHalEsp32/src/esp32_i2c.cpp` and `lib/IotHalEsp8266/src/esp8266_i2c.cpp` are the references. Hardware check: `docs/testing.md`, "Per board", the I²C block.

## 3. Add PlatformIO environments

In `firmware/platformio.ini`, add one environment per preset:

```ini
[myboard]
platform = ...
custom_profile = myboard
board = ...
framework = arduino
build_src_filter = +<myboard/>
build_flags = ${env.build_flags} -Os -ffunction-sections -fdata-sections -Wl,--gc-sections -fno-exceptions
lib_deps = ${env.lib_deps} ...
check_tool = cppcheck
check_flags =
    cppcheck: --enable=warning,style,performance,portability --inline-suppr --suppress=missingIncludeSystem
check_src_filters = +<lib/IotHalMyboard/> +<src/myboard/>

[env:myboard-standard]
extends = myboard
build_flags = ${myboard.build_flags} ${preset_standard.build_flags}
```

Add `custom_profile = <profile id>` to the board section: the profile's file name in `profiles/`, without
`.json`. The release takes its board list from `platformio.ini`. Every env is built, and an env gets an OTA
signature when its profile has the `ota` cap. `python scripts/release.py check` fails in CI until the option
is set and `ENVS` in `firmware.yml` lists the env.

CI builds all ten envs and checks each against its size budget.

## 4. Add to CI

- Add the env to `ENVS` in `.github/workflows/firmware.yml`.
- Add the board's budgets to `BUDGETS` in `firmware/scripts/size_gate.py` and to [size and performance](size-and-performance.md).
- Add a `case` line for its toolchain to `firmware/scripts/size-report`.
- Add board-specific conformance vectors for the new profile (each vector names its `board`); `pio test -e native` runs every vector.

## 5. Hardware checklist

Before the board is listed as supported, run the per-board release checklist in [testing](../testing.md#hardware-in-the-loop) on real hardware:
- provisioning, connect on each supported transport, reconnect after link loss,
- every pin mode on a sample of pins, reserved-pin rejection,
- fail-safe outputs on link loss and on reboot,
- OTA and rollback, if supported,
- task manager metrics present and plausible.

## 6. Document

Add the board to the Boards list in the [roadmap](../roadmap.md) and the main README.

For the board diagram on the dashboard's Pins tab, add the header layout (each side top to bottom, antenna up)
to `web/src/features/pins/layouts.ts`; a board can list several variants (ESP32: 38 and 30 pins). Without one
the tab shows only the pin cards.

## Real boards on the dev stack

The Docker dev stack (`docker-compose.dev.yml`) speaks plain HTTP and MQTT, so a board for it needs a
firmware built with `IOT_ALLOW_PLAINTEXT=1`, and the stack has to be reachable from your LAN:

1. Next to `docker-compose.dev.yml`, create `.env` (git-ignored) with `MACHIOT_PUBLIC_URL=http://<this PC's LAN IP>:8443`
   and `MACHIOT_MQTT_BIND=0.0.0.0`, then `docker compose -p machiotd-demo -f docker-compose.dev.yml --profile app up -d`.
   Allow inbound TCP 8443 and 1883 in the host firewall.
   On an ESP32 you can use the PC's mDNS name instead of its IP, `http://<pc-name>.local:8443`, so a DHCP
   move of the PC needs no re-provisioning: the board looks the name up before each connect (cached 60 s).
   Plaintext URLs only; the `esp32-minimal` preset leaves it out (`IOT_MDNS=0`), and the ESP8266 has none.
2. Build and flash over USB with PlatformIO (it finds the serial port itself; add `--upload-port COM5` to pick one).
   The build needs the OTA public key (`firmware/certs/ota.pub.pem` or `$IOT_OTA_PUBKEY`, see [OTA](ota.md)):

   ```sh
   cd firmware
   PLATFORMIO_BUILD_FLAGS=-DIOT_ALLOW_PLAINTEXT=1 pio run -e esp32-standard -t upload     # or esp8266-standard
   pio device monitor -b 115200                                                          # serial log
   ```

   Never ship such an image: it accepts unencrypted servers.
3. In the dashboard, **Add device** gives a one-time token. Join the board's `machiot-setup-XXXXXX` Wi-Fi from a phone,
   pick your Wi-Fi, set Server to `MACHIOT_PUBLIC_URL` and Token to the token. The board joins the fleet.

   Or set it up over USB: an unprovisioned board waits 5 s at boot for `s` on the serial console, then asks for
   the Wi-Fi name, the Wi-Fi password (empty for an open network), the server URL, the token and the server's CA
   (one line of base64 DER, at most 768 characters, so an EC P-256 CA; empty keeps the built-in ISRG Root X1),
   one line each. A CA given here is stored with the credentials and replaces the built-in one for this device.
   Values are not echoed; a line with a control character (a backspace too) is refused and asked again, three
   tries each. If the Wi-Fi join or any answer fails, the portal starts as usual.

   ```sh
   pio device monitor -b 115200 --echo    # reset the board (EN/RST), type s and Enter within 5 s
   ```

   Or do steps 2 and 3 in one go: `python scripts/setup_device.py --ssid <Wi-Fi> --name <name>` (from
   `firmware/`; add `--env esp8266-standard`, `--port COM5`, `--erase` for a board set up before). It builds and
   uploads (adding `IOT_ALLOW_PLAINTEXT=1` for an `http://` server), takes a token from the API, answers the
   serial setup and waits until the device is online. It signs in with `MACHIOT_API_TOKEN` (Admin, `devices:write` and `devices:read`)
   or `--email` and a password prompt; the Wi-Fi name and password come from `IOT_WIFI_SSID` and `IOT_WIFI_PASS`
   (else a prompt), the OTA key from `IOT_OTA_PUBKEY`. Put them in `firmware/device.env` (copy
   `device.env.example`; git-ignored) to set them once. `--server`
   defaults to `MACHIOT_PUBLIC_URL`, else `http://<this PC's LAN IP>:8443`.

   The dashboard does the same from the browser: **Add device → Flash over USB** (Chrome or Edge) flashes the
   release's `.factory.bin` and answers the serial setup, including `machiotd --desktop`'s own CA.

   If the board took a wrong setup, hold BOOT (NodeMCU: FLASH) from within 1 s of reset for 3 s: it forgets its
   credentials and asks again.

   The PC needs the USB-serial driver for the board's bridge chip (CP210x or CH340), and the serial port must
   be free (close the Arduino IDE). If the upload reports "Wrong boot mode", hold BOOT while it connects.
