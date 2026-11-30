# Firmware Size and Performance

Microcontrollers have little flash and RAM. ESP8266 in particular has about 80 KB of usable RAM and must still hold a TLS session. Size is therefore treated as a tested property: every pull request is measured, and growth must be a deliberate decision.

## Build flags

Shared across all environments in `platformio.ini`:

| Flag | Purpose |
|---|---|
| `-Os` | Optimise for size |
| `-flto` | Link-time optimisation: cross-file inlining and dead-code removal (not on ESP32: the Arduino core fails to link under LTO, see deviation D-008) |
| `-ffunction-sections -fdata-sections` + `-Wl,--gc-sections` | Let the linker drop unused functions and data |
| `-fno-exceptions -fno-rtti` | Remove exception tables and type info (also required by the coding standard) |
| `-DIOT_LOG_LEVEL=0` (release) | Compile all log strings out |

Constant tables (board profile data, command name tables) are stored in flash with `PROGMEM` on ESP8266 and AVR, so they do not use RAM.

## Compile-time features

Every transport and optional capability is a build flag. Code for a disabled feature is not compiled or linked.

| Flag | Enables |
|---|---|
| `IOT_TRANSPORT_MQTT` | MQTT transport |
| `IOT_TRANSPORT_WS` | WebSocket transport |
| `IOT_TRANSPORT_HTTP` | HTTP polling transport |
| `IOT_HTTP_POLL_MS` | HTTP transport: downlink poll period in ms (default 2000, range 500–20000) |
| `IOT_FEATURE_ADC` | Analog input |
| `IOT_FEATURE_PWM` | PWM output |
| `IOT_FEATURE_OTA` | OTA updates (ESP32/ESP8266 only in v1) |
| `IOT_FEATURE_EVENTS` | Event push for inputs |
| `IOT_ALLOW_PLAINTEXT` | Accept `mqtt://` and `http://`; dev-mode servers only, never in a release |
| `IOT_INBOX_SLOTS` | Inbound envelopes held between loop passes, `kMaxEnvelopeBytes` each; default 4, 1 on ESP8266 |

Exactly one transport must be enabled per build in v1.

### Presets

| Preset | Contents | Intended use |
|---|---|---|
| `minimal` | MQTT, GPIO, events | Smallest footprint; tight boards |
| `standard` | `minimal` + ADC, PWM, OTA, task manager | Default stock firmware |
| `full` | `standard` with the transport of your choice (MQTT, WS or HTTP) | When WebSocket or HTTP is needed |

PlatformIO environments are named `<board>-<preset>[-<transport>]`, for example `esp8266-standard` or `esp32-full-ws`.

> Until the `full` preset exists, the WebSocket and HTTP builds are `<board>-standard-ws` and `<board>-standard-http`. A transport variant shares its preset's budget in the table below. `esp8266-standard-http` has the thinnest RAM margin: 86.49% of its 86.5% budget, because its POST body and reply splitter share one buffer (`scratch_`, see D-004).

Only `standard` is built so far (`esp32-standard`, `esp8266-standard`, and their `-ws` and `-http` variants). The `minimal` preset needs `Device` and `hello` to mask profile caps by the `IOT_FEATURE_*` flags first.

## Size budgets

### Relative gate

Every pull request builds every `<board> × <preset>` environment and compares flash and RAM use against `main`.

- CI posts a table of sizes and deltas as a PR comment.
- The build **fails** if flash or static RAM grows by more than **2%** in any environment, unless the PR carries the `size-increase-approved` label. The PR description must explain the increase.

`firmware/scripts/size_gate.py` runs the gate in the `boards` job of `.github/workflows/firmware.yml` and posts the table as a PR comment and in the job summary. Fork PRs get the summary only.

### Absolute budgets

| Board | Preset | Flash limit | Static RAM limit |
|---|---|---|---|
| ESP32 | `minimal` | 55% (measured 54.4%) | 34% (measured 33.2%; the real-time scheduler costs about 1 KB of static RAM) |
| ESP8266 | `minimal` | 52% (measured 51.3%) | 78% (measured 77.8%) |
| ESP8266 | `standard` | 60% | 86.5% |
| ESP32 | `standard` | 58% | 50% |
| ESP32 | `loop` | 58% (measured 54.9%) | 50% (measured 33.4%) |
| ESP8266 | `loop` | 60% (measured 52.9%) | 86.5% (measured 81.2%) |

Loop envs share the standard ceiling; fwbuild gates every recipe against its board's standard row.

Minimal envs drop the loop runner and the i2c batch (docs/firmware/features.md).

Percentages are of the application partition (flash) and of usable RAM as reported by PlatformIO. Static RAM excludes the heap headroom needed at runtime. TLS on ESP8266 uses 1 KB BearSSL buffers when the server accepts MFLN, and a 16 KB receive buffer when it does not. `machiotd` itself (Go `crypto/tls`) does not, so plan on the larger buffer, or put an OpenSSL TLS terminator in front. The ESP8266 envs set `IOT_MAX_ENVELOPE_BYTES=2048`, `IOT_JSON_POOL_BYTES=6144`, `IOT_PROVISION_POOL_BYTES=8192` and `IOT_INBOX_SLOTS=1` to leave that heap free; a connected device should show at least 6 KB free (`mqtt: connected heap=`). The ESP8266 RAM budget (86.5%) is the measured 86.49% (`esp8266-standard-http`, the largest of the three: 70848 of 81920 bytes, after the offline boot) rounded up to the next half point, the hard cap. The loop runner added 5932 bytes (about 5.8 KB) to `-http`, from 64844 bytes, and a connected device must still show at least 6 KB free (`mem.min`, `-http`); that is checked on hardware (see `docs/testing.md`), not by this gate. It was 80.2% (measured 79.2%, 64844 bytes) before the loop runner, 76.8% (measured 75.8%) before the I²C bus (a 1084-byte ack detail buffer, a 255-byte transfer buffer and Wire), 74.8% (measured 73.8%) before the OTA buffers, and 73% (measured 70.2% plus 3) until the transport task added its task table. The margin is thin: the measured build is within half a point of the cap, so any further ESP8266 RAM growth needs a measured reason before the budget moves again. The budgets are starting points and will be tightened once real numbers exist.

## Finding what is large

`firmware/scripts/size-report <env>` prints:
- total flash and RAM for the environment,
- the **top 20 symbols** by size, from `nm --size-sort --print-size` on the ELF,
- the difference from `main` for those symbols (not yet: CI posts the totals only).

Use it to trace a size regression to a specific function or table.

## Runtime performance

- **Host benchmarks:** the codec (encode/decode of each message type) and the dispatcher are benchmarked in PlatformIO's native environment. CI records results; a slowdown over 20% fails the job.
- **On device:** the [task manager](task-manager.md) reports execution time, cycle time and CPU load in the field, which catches regressions the host cannot see.
- **Loop scan:** the `loop` task (50 ms period, 5000 µs budget) scans at most 64 nodes. One overrun of the 5000 µs budget faults the loop (`loop_fault`, `reason: budget`). The HIL run records the worst `maxUs` for a 64-node loop per board in the table below.

| Board | 64-node scan `maxUs` | Measured in |
|---|---|---|
| ESP32 DevKit | not yet measured | — |
| ESP8266 NodeMCU | not yet measured | — |


## Practices

- Prefer fixed-size `std::array` and static buffers to anything sized at runtime.
- Avoid template instantiations that multiply code size per type; check the size report when adding templates.
- Avoid `printf`-family functions with floating point; they pull in large formatting code.
- Keep string literals short and in flash.
