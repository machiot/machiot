# Firmware Size and Performance

Microcontrollers have little flash and RAM. ESP8266 in particular has about 80 KB of usable RAM and must still hold a TLS session. Size is therefore treated as a tested property: every pull request is measured, and growth must be a deliberate decision.

## Build flags

Shared across all environments in `platformio.ini`:

| Flag | Purpose |
|---|---|
| `-Os` | Optimise for size |
| `-ffunction-sections -fdata-sections` + `-Wl,--gc-sections` | Let the linker drop unused functions and data |
| `-fno-exceptions -fno-rtti` | Remove exception tables and type info (also required by the coding standard) |
| `-DIOT_LOG_LEVEL=0` | Compile all log strings out (set by the `minimal` preset only) |

## Compile-time features

Every transport and optional capability is a build flag. Code for a disabled feature is not compiled or linked.

| Flag | Enables |
|---|---|
| `IOT_TRANSPORT_MQTT` | MQTT transport |
| `IOT_TRANSPORT_WS` | WebSocket transport |
| `IOT_TRANSPORT_HTTP` | HTTP polling transport |
| `IOT_HTTP_POLL_MS` | HTTP transport: downlink poll period in ms (default 2000, range 500–20000) |
| `IOT_FEATURE_PINS` | Pin commands, `pwm.set`; caps `gpio`, `adc`, `pwm` |
| `IOT_FEATURE_TELEM` | Telemetry task and `telem` messages |
| `IOT_FEATURE_TASKMAN` | Task manager stats |
| `IOT_FEATURE_I2C` | I²C commands and jobs |
| `IOT_FEATURE_LOOP` | Loop runtime |
| `IOT_MDNS` | mDNS (default 1) |
| `IOT_LOG_LEVEL` | `0` compiles log strings out (default 1) |
| `IOT_ALLOW_PLAINTEXT` | Accept `mqtt://` and `http://`; dev-mode servers only, never in a release |
| `IOT_INBOX_SLOTS` | Inbound envelopes held between loop passes, `kMaxEnvelopeBytes` each; default 4, 1 on ESP8266 |

Exactly one transport must be enabled per build in v1.

### Presets

| Preset | Contents | Envs |
|---|---|---|
| `standard` | MQTT; everything except the loop runtime | `esp32-standard`, `esp8266-standard` |
| `ws` | `standard` with the WebSocket transport | `esp32-standard-ws`, `esp8266-standard-ws` |
| `http` | `standard` with the HTTP polling transport | `esp32-standard-http`, `esp8266-standard-http` |
| `loop` | MQTT and the loop runtime, without pin commands | `esp32-loop`, `esp8266-loop` |
| `minimal` | MQTT and pins only: no telemetry, task manager, I²C, loop, mDNS or logs | `esp32-minimal`, `esp8266-minimal` |

A transport variant shares its preset's budget in the table below. `esp8266-standard-http` has the thinnest RAM margin: 86.49% of its 86.5% budget, because its POST body and reply splitter share one buffer (`scratch_`, see D-004).

CI builds all ten envs and checks each against its size budget.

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
| ESP8266 | `minimal` | 52% (measured 51.3%) | 79% (measured 78.9%; was 78% until the 835-byte server CA buffer for serial setup) |
| ESP8266 | `standard` | 60% | 86.5% |
| ESP32 | `standard` | 58% | 50% |
| ESP32 | `loop` | 58% (measured 54.9%) | 50% (measured 33.4%) |
| ESP8266 | `loop` | 60% (measured 52.9%) | 86.5% (measured 81.2%) |

Loop envs share the standard ceiling; fwbuild gates every recipe against its board's standard row.

Minimal envs drop the loop runner and the i2c batch (docs/firmware/features.md).

Percentages are of the application partition (flash) and of usable RAM as reported by PlatformIO. Static RAM excludes the heap headroom needed at runtime. TLS on ESP8266 uses 1 KB BearSSL buffers when the server accepts MFLN. When it does not (`machiotd` itself, Go `crypto/tls`), the receive buffer is the largest reply the caller takes plus 512 bytes (1.5 KB for both messages and provisioning), not the full 16 KB record, which never fits next to BearSSL's 6.2 KB stack and 6.5 KB of contexts. Go keeps records that small for small writes; a large download from `machiotd` (OTA) sends bigger records and drops the connection, so OTA over TLS needs an MFLN-capable TLS terminator in front. The ESP8266 envs set `IOT_MAX_ENVELOPE_BYTES=1024` (the profile's `max_envelope`, so the server refuses larger commands), `IOT_JSON_POOL_BYTES=3072`, `IOT_INBOX_SLOTS=1` and `IOT_MAX_PINS=18` (the NodeMCU profile; pin tables are sized by it) to leave that heap free; provisioning's JSON documents use the heap, which is free again after its restart, and the built-in CA is DER read from flash (`scripts/embed_ca.py`), so neither holds static RAM for the device's life, and `Board` and `Runtime` are created on the heap after provisioning so the provisioning handshake can use that RAM first. Each envelope byte is held five times (runtime output, inbox, MQTT read and write buffers, TLS receive), so 2048 left 3.9 KB free and the MQTT handshake ran out of memory; with 1024 a connected device shows 6.4 KB free (`mqtt: connected heap=`, measured against `machiotd`), and at least 6 KB is the floor. The ESP8266 RAM budget (86.5%) is the measured 86.49% (`esp8266-standard-http`, the largest of the three: 70848 of 81920 bytes, after the offline boot) rounded up to the next half point, the hard cap. The loop runner added 5932 bytes (about 5.8 KB) to `-http`, from 64844 bytes, and a connected device must still show at least 6 KB free (`mem.min`, `-http`); that is checked on hardware (see `docs/testing.md`), not by this gate. It was 80.2% (measured 79.2%, 64844 bytes) before the loop runner, 76.8% (measured 75.8%) before the I²C bus (a 1084-byte ack detail buffer, a 255-byte transfer buffer and Wire), 74.8% (measured 73.8%) before the OTA buffers, and 73% (measured 70.2% plus 3) until the transport task added its task table. The margin is thin: the measured build is within half a point of the cap, so any further ESP8266 RAM growth needs a measured reason before the budget moves again. The budgets are starting points and will be tightened once real numbers exist.

Static RAM on ESP8266 was cut from 43,028 to 36,640 bytes (`esp8266-standard`): the heap provisioning pool and DER CA above, pin tables sized by `IOT_MAX_PINS`, the I²C read cap derived from the envelope (an ack that fits it, 388 bytes with 1024, shrinks the ack detail from 1084 to 836 bytes), the stored-CA buffer moved to the heap and freed when the built-in CA is used, and the OTA copy buffer moved to the stack of the boot-time paths that use it. On the heap, dedupe ids are stored as 16 decoded bytes instead of 27 characters and the scheduler has 8 slots (7 tasks used) instead of 16. `IOT_JSON_POOL_BYTES` stays 3072: a full 1024-byte desired config needs about 2.5 KB of it on 32-bit.

`esp8266-standard-iram` is experimental: it builds `-standard` with `MMU_CACHE16_IRAM48_SECHEAP_SHARED`, which halves the flash cache and turns the unused ~18 KB of the 48 KB IRAM bank into a second heap, where `Runtime` (about 7 KB) is allocated, so that much DRAM stays free. IRAM takes 32-bit access only; byte access is emulated by a trap handler and is slow. On a NodeMCU against `machiotd` it connects with 16.6 KB free (`mqtt: connected heap=16592`, against 6.4 KB on `-standard`) and stayed connected for 4 minutes. It is not in the CI size gate, and timing still needs a check (the sampler's near misses, ack round-trip time with commands flowing) before it replaces `-standard`.

## Finding what is large

`firmware/scripts/size-report <env>` prints:
- total flash and RAM for the environment,
- the **top 20 symbols** by size, from `nm --size-sort --print-size` on the ELF,
- the difference from `main` for those symbols (not yet: CI posts the totals only).

Use it to trace a size regression to a specific function or table.

## Runtime performance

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
