# Coding Standard Deviations Register

Every place where firmware code, or a third-party library we link, breaks a rule of the [coding standard](coding-standard.md) is recorded here. A deviation is acceptable only if it is contained, justified and reviewed.

## Rules for this register

- Every entry names the rule, the scope, the reason and the containment.
- An entry in a **steady-state path** (code that runs after `begin()` during normal operation) must have a removal plan.
- New entries need approval in the pull request that introduces them.
- Entries are reviewed at every minor release.

## Entries

| ID | Component | Rule | Scope | Reason | Containment | Plan |
|---|---|---|---|---|---|---|
| D-001 | Core: command and task tables | 9 (no function pointers) | Steady state | Handlers and tasks need callbacks | Fixed-size tables, filled only in `begin()`, frozen after; registration after `begin()` asserts | Permanent, accepted |
| D-002 | WiFiManager and the provisioning request (`HTTPClient`, `WiFiClientSecure`) | 3 (no allocation after init) | Provisioning only | Mature captive-portal implementation; allocates and uses `String` | Run only in `ensureProvisioned`, before `Runtime::begin()`, in objects local to that function. First-boot provisioning restarts the device after saving the credentials; on later boots WiFiManager only joins WiFi and is destroyed before the runtime starts | Permanent while provisioning-only |
| D-003 | links2004/arduinoWebSockets | 3 (allocation), Arduino `String` | Steady state (WebSocket transport) | Most widely used Arduino WebSocket client with TLS on ESP32/ESP8266 | Isolated behind `Ws` in `IotHalEsp32` and `IotHalEsp8266`, built only with `IOT_TRANSPORT_WS=1` (one transport per build); `ws: connected heap=` logged on every connect; heap monitored by the task manager; excluded from `minimal` preset | **Replace** with an in-house client that uses fixed buffers. First replacement target. |
| D-004 | Platform HTTP clients (`HTTPClient` on ESP cores; also the OTA download) | 3 (allocation), Arduino `String` | Steady state (HTTP transport) | Platform-provided, handles TLS | Isolated behind `Http` in `IotHalEsp32` and `IotHalEsp8266`, built only with `IOT_TRANSPORT_HTTP=1`; one keep-alive connection; replies streamed into fixed buffers, never held as a `String`; the POST body and the reply splitter share `scratch_`; heap monitored | Evaluate a fixed-buffer client after D-003 |
| D-005 | Vendor cores (ESP-IDF, ESP8266 core, STM32duino, network stacks; also `Update`/`Updater` (ESP8266 `Updater` allocates 4 KB), mbedTLS `mbedtls_pk_*` (the parsed key), and the ESP8266 `EEPROM` sector copy, now 1 KB) | 1–10 | Everywhere | Not our code; unavoidable | Called only through the HAL | Permanent, accepted |
| D-006 | 256dpi/arduino-mqtt | — | Steady state (MQTT transport) | Uses fixed buffers set at construction; review found no allocation after init | None needed | Re-verify on each library upgrade |
| D-007 | bblanchon/ArduinoJson 7 | 1 (recursion), 9 and C++ subset (virtual calls) | Steady state (codec) | Mature, small JSON library (ADR 0014); recursive-descent parser; allocator is a virtual interface | Input capped at `kMaxEnvelopeBytes` and the default nesting limit of 10 bound the recursion; runs only on `iot::FixedPool`, so no heap | Permanent, accepted; re-verify on each upgrade |
| D-008 | ESP32 build (`[env:esp32-*]`) | Size policy: shared `-flto` flag | Build only | Arduino-ESP32 core objects fail to link under the LTO plugin ("plugin needed to handle lto object", undefined `app_main`) | `-flto` removed for ESP32 envs only; `-ffunction-sections -fdata-sections` + `--gc-sections` still drop unused code; size measured per PR | Retry `-flto` on each arduino-esp32 core upgrade |
| D-009 | Core: inbox on ESP8266 (`IOT_INBOX_SLOTS=1`) | — (behaviour, not a coding rule) | Steady state (all ESP8266 envs) | Heap headroom on ESP8266 (see size-and-performance.md) | A burst of commands in one poll response can drop all but one; dropped commands time out on the server | Accepted for ESP8266; revisit when RAM allows |
| D-010 | ESP8266 loop record (`esp8266_store.cpp`) | — (behaviour, not a coding rule) | Steady state (`loop.run`, `loop.stop`) | Was: a loop record in one flash sector, written by `loop.put` and `loop.mode`. A loop now ships compiled into the firmware image by a deploy. `loop.put` and `loop.mode` are gone. The file remains for one 3-byte stop record in one flash sector (`LS` and a flag), written only by `loop.run` and `loop.stop` | A torn write reads back as no record, so the loop runs | Active: one record, one sector |

## Adding an entry

Copy this row and fill every column:

```
| D-NNN | <component> | <rule number and name> | <provisioning / init / steady state> | <why> | <how it is contained> | <plan or "Permanent, accepted"> |
```
