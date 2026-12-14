# Device Protocol — Version 1

This document is normative. The key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT** and **MAY** are to be interpreted as described in RFC 2119.

The conformance vectors in `spec/vectors/` are part of this specification. Server and firmware implementations MUST pass all of them.

## 1. Overview

Devices and the server exchange **envelopes**. The envelope format and semantics are identical on every transport; transports only define how envelopes are carried ([§7](#7-transport-bindings)).

Encoding in v1 is **JSON** (UTF-8). Implementations MUST access encoding through a codec interface so that other codecs (for example CBOR) can be added without changes to message handling.

## 2. Envelope

```json
{ "v": 1, "id": "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", "t": "cmd", "ts": 1731052800, "seq": 42, "exp": 1731052830, "b": {} }
```

| Field | Type | Required | Meaning |
|---|---|---|---|
| `v` | integer | yes | Protocol version. This document defines `1`. |
| `id` | string | yes | ULID, unique per message. Used for deduplication and for referencing commands in acks. |
| `t` | string | yes | Message type ([§3](#3-message-types)). |
| `ts` | integer | yes | Unix time in seconds. Devices MUST use server-corrected time ([§6.3](#63-time)). |
| `seq` | integer | yes | Monotonic counter per sender and direction, starting at 1 on each connection. |
| `exp` | integer | `cmd` only | Unix time in seconds after which the command MUST NOT be executed. |
| `b` | object | yes | Body, defined per message type. MAY be `{}`. |

- Receivers MUST reject envelopes with missing required fields or wrong types.
- Receivers MUST ignore unknown top-level fields (forward compatibility).
- Keys are case-sensitive and MUST match exactly. A key that differs only in case (for example `V`) is an unknown field. Duplicate keys within one object are undefined behaviour; senders MUST NOT produce them.
- An encoded envelope MUST NOT exceed **4096 bytes**. Servers MAY configure a lower limit per deployment, and devices MAY declare a lower limit in `hello`.
- Envelopes MUST NOT contain organisation identifiers. The server derives the organisation from the authenticated device.

## 3. Message types

| Direction | `t` | Purpose |
|---|---|---|
| device → server | `hello` | Identify, declare capabilities. First message on every connection. |
| server → device | `hello` | Reply: server time, accepted version, desired state. |
| device → server | `state` | Full snapshot of pins and config. |
| device → server | `event` | Pin change or threshold crossing. |
| device → server | `telem` | Readings and basic health. |
| device → server | `stats` | Task-manager metrics. |
| device → server | `i2c` | Batched samples of board-run I²C jobs. |
| server → device | `cmd` | Command to execute. |
| device → server | `ack` | Result of a command. |

### 3.1 `hello` (device → server)

```json
{
  "fw": "1.0.0",
  "proto": 1,
  "board": "esp32-devkit",
  "caps": ["gpio", "adc", "pwm", "ota", "taskman", "loop"],
  "metrics": ["task", "loop", "mem", "net", "health"],
  "max": 4096,
  "reset": "power_on",
  "up": 0
}
```

| Field | Meaning |
|---|---|
| `fw` | Firmware SemVer. |
| `proto` | Highest protocol version the device speaks. |
| `board` | Board profile ID; MUST match a file in `profiles/`. |
| `caps` | Supported capabilities. Values defined in v1: `gpio`, `adc`, `pwm`, `ota`, `taskman`, `i2c`, `loop`. |
| `metrics` | Task-manager metric groups the device can report (empty if `taskman` absent). |
| `max` | Maximum envelope size the device accepts, in bytes. |
| `reset` | Reason for the last reset: `power_on`, `watchdog`, `brownout`, `software`, `assert`, `ota`, `unknown`. |
| `up` | Seconds since the last boot. Lets the server tell a reboot from a reconnect that still reports an old reset reason. |
| `loop` | Capability `loop` only. The compiled loop: `{ "id": "9f3a1c2e", "state": "run" }`. `id` is the first 32 bits of the SHA-256 of the generated source with its tunable params blank, as 8 lowercase hex digits. `state` is `run`, `stop` or `fault`. `r` is present only for `fault`: `budget` or `assert` ([§3.4](#34-event)). A loop build sends `loop` and its `caps` have no `gpio`, `adc` or `pwm`. A direct build has no `loop` cap. |

The device MUST send `hello` first on every connection and MUST NOT send other messages until it receives the server's `hello` reply.

### 3.2 `hello` (server → device)

```json
{ "time": 1731052800, "proto": 1, "desired": { "pins": [ { "p": 4, "m": "output", "v": 1, "fs": 0 } ], "config": { "task.telemetry.period": 30000 }, "i2c": { "sda": 21, "scl": 22, "hz": 400000 } } }
```

| Field | Meaning |
|---|---|
| `time` | Server Unix time in seconds. |
| `proto` | Protocol version the server will use for this connection. |
| `desired` | Full desired state (not a diff, so the device needs no knowledge of what the server last saw). The device MUST first send its `state`, then apply `desired`. Results are reported through subsequent `event` and `state` messages. |

`desired.i2c` is the I²C bus (capability `i2c`). Absent means off. The device checks `sda`/`scl`/`hz` against the board profile's `i2c` block and applies the bus before `pins`. While the bus is on, both pins belong to it: their pin state is dropped, and `pin.*` and `pwm.set` on them, including a `desired.pins` entry, are rejected `reserved_pin`. Turning the bus off frees both pins; they have no pin state (physically `input`).

`desired.i2c.jobs` (optional) lists read jobs the device runs on its own, between commands, and reports in `i2c` messages ([§3.9](#39-i2c-device--server)):

```json
"jobs": [ { "j": 72, "a": 72, "every": 1000, "ops": [ { "w": "01C3E3" }, { "d": 2 }, { "w": "00" }, { "r": 2 } ] } ]
```

`j` is the job id the samples carry (the server uses the chip address), `a` the address the ops run against, `every` the period in ms. `ops` are `i2c.xfer` ops ([§4](#4-commands)) plus `{ "d": <ms> }`, a wait, valid only in jobs. Absent or empty means no jobs. A job first runs on the first scheduler pass after `desired` is applied, then every `every` ms after its last run; each apply restarts the timers. A failing op ends that run (the sample carries `e`). Turning the bus off removes all jobs. A refused bus (`err`) runs no jobs and reports no `jobs_err`.

The device checks the whole list before applying any of it. A list that breaks a rule is refused as a whole: no job runs, the bus stays on, and `state` reports the first broken rule as `jobs_err`. Rules are checked in this order: the job count; then each job in list order (`j` and `a`, `every`, op count, each op in order, total waits, total reads); then the total rate. An op's own `d` over 50 or `r` over 16 fails at that op.

| Rule | Value | `jobs_err` |
|---|---|---|
| Jobs per board | at most 4 | `too_many_jobs` |
| `j`, `a` | 0–255, 0x08–0x77 | `bad_op` |
| `every` (ms) | 100–60000 | `bad_period` |
| Ops per job | at most 16 (none is `bad_op`) | `too_many_ops` |
| An op | exactly one of `w`, `r`, `d`; `w` 1–`max_xfer` bytes as hex; `r` and `d` at least 1 | `bad_op` |
| Total `d` per job | at most 50 ms | `wait_too_long` |
| Total `r` per job | at most 16 bytes | `read_too_big` |
| `w` bytes of all jobs together | at most 128, counted op by op in job order; the first `w` op past it fails | `bad_op` |
| Job runs per board | Σ ⌊1 000 000 / `every`⌋ ≤ 10 000 (10 runs/s, in integers) | `rate_too_high` |

The server enforces the same rules before it sends `desired`, so a device refuses jobs only when the two disagree.

`desired.loop` says whether the loop runs, and gives its parameters (capability `loop`): `{ "run": true, "tune": { "id": "9f3a1c2e", "t": [[3, 500, 0]] }, "params": [22, 5] }`. `tune` is present only when the device reports the saved loop's id; it applies as `loop.tune` does, after `run` and before `params`. `run: true` starts a stopped loop from its compiled defaults and leaves a running or faulted one alone. `run: false` stops it, as `loop.stop` does. `params` is positional, in `PARAM` order, and applies after `run`. A `run` that is not a boolean, or a `params` that is not an array, rejects the whole `desired.loop`. The device applies it after the I²C bus and before `pins`. While the loop runs, the device ignores `desired.pins`.

If the device's `proto` is not supported (the server supports N and N−1), the server MUST close the connection. Over MQTT and WebSocket it SHOULD first send an `ack` with `s: "rejected"`, `r: "unsupported_version"` and `ref` set to the device `hello` ID.

### 3.3 `state`

Sent immediately after receiving the server `hello`, and whenever the device's configuration changes outside a command.

```json
{ "pins": [ { "p": 4, "m": "output", "v": 1 }, { "p": 34, "m": "adc", "v": 2048 } ], "config": { "task.telemetry.period": 30000 }, "i2c": { "sda": 21, "scl": 22, "hz": 400000 } }
```

Pin entry fields: `p` (pin number from the board profile), `m` (mode, [§5.1](#51-pin-modes)), `v` (current value).

`i2c` is the running bus, absent when off. A setting the device refused is reported as that setting plus `err`, and the bus stays off: `{ "sda": 21, "scl": 22, "hz": 1000000, "err": "invalid" }`. `err` is `unsupported` (no `i2c` capability), `invalid` (pair or speed not in the profile) or `bus_error` (the bus failed to start). `jobs_err` is set when the device refused `desired.i2c.jobs` ([§3.2](#32-hello-server--device)); the bus still runs. Accepted jobs are not echoed.

### 3.4 `event`

```json
{ "p": 13, "v": 1, "k": "change" }
```

`k` is `change` (digital level change) or `threshold` (analog value crossed a configured threshold). Devices MUST debounce digital inputs and MUST rate-limit events per pin ([§6.4](#64-rate-limits)).

Loop events: `{"k":"loop","n":<node>,"name":"<name>","v":<int>}` for an `EMIT_EVT` change, where `n` takes the place of `p` and `name` is the node's name, the telemetry key the server stores `v` under (a device MAY omit it; the server then stores `loop.<n>`); `{"k":"loop_fault","r":"budget"|"assert"}` when a scan overran its 5 ms budget or the loop hit an assertion. Loop emits count against `events.max_rate`; faults do not. Servers MUST read `k` before `p`.

### 3.5 `telem`

```json
{ "r": [ { "k": "adc.34", "v": 2048 } ], "h": { "rssi": -61, "heap": 31840, "up": 3600 } }
```

`r` holds readings as key/value pairs; `h` holds health values. Keys under `sys.` are reserved for the server.

An `EMIT_TELEM` node adds a reading keyed by its name to the regular report, or `loop.<node>` when it has none.

The reference firmware sends `r` only: `adc.<pin>` with a fresh raw reading of every pin in `adc` mode, every `task.telemetry.period`, while connected. A board with no ADC pins sends no `telem`. Heap and uptime come in `stats`.

The server stores each `event` as telemetry `pin.<p>` = `v` at the envelope `ts`, and reports every `adc.<p>` reading as that pin's value.

### 3.6 `stats`

Task-manager metrics. Only metric groups listed in `hello.metrics` and enabled by config are present. See [task manager](firmware/task-manager.md) for the meaning of each field.

```json
{
  "tasks": [ { "n": "sample_inputs", "c": 36000, "avg": 120, "max": 410, "ovr": 0, "jit": 35, "per": 10 } ],
  "loop":  { "min": 80, "avg": 950, "max": 4200, "cpu": 23 },
  "mem":   { "free": 31840, "min": 28012, "blk": 20480, "stack": 1460 },
  "net":   { "rtt": 48, "clat": 12, "q": 0, "rc": 1, "rssi": -61 },
  "health":{ "up": 3600, "reset": "power_on", "wdn": 0, "asr": 0 }
}
```

Times are microseconds except `per` (milliseconds), `rtt` and `clat` (milliseconds). `cpu` is a percentage. `rssi` is the Wi-Fi signal in dBm, left out when not known.

### 3.7 `cmd`

```json
{ "n": "pin.write", "a": { "p": 4, "v": 1 } }
```

`n` is the command name ([§4](#4-commands)); `a` holds its arguments. The envelope MUST carry `exp`.

### 3.8 `ack`

```json
{ "ref": "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", "s": "ok", "d": { "v": 1 } }
{ "ref": "01JC6Z7Q8M2W3X4Y5Z6A7B8C9E", "s": "rejected", "r": "reserved_pin" }
```

| Field | Meaning |
|---|---|
| `ref` | `id` of the command being acknowledged. |
| `s` | `ok`, `rejected`, `expired` or `error`. |
| `r` | Reason. Required when `s` is `rejected` or `error`. |
| `d` | Result data, command-specific. Optional. |

Rejection reasons defined in v1: `unsupported` (unknown command or capability; a loop build without pins acks `pin.write`, `pin.mode` and `pwm.set` this way), `reserved_pin`, `input_only`, `out_of_range`, `invalid` (malformed arguments), `busy` (for example an OTA already in progress, or `pin.write`, `pin.mode` or `pwm.set` while a running loop owns the pins), `unsupported_version`.

Error reasons defined in v1: `nack` (an I²C chip did not ACK its address) and `bus_error` (any other I²C failure: data NACK, timeout, lost arbitration). Their `d` is `{ "op": <index> }`, the index of the failing op, with 0 for `i2c.scan`. `storage`: the device could not save the stop flag (`loop.stop`, `loop.run`); the loop state stays as it was.

### 3.9 `i2c` (device → server)

```json
{ "s": [ { "j": 72, "t": 1795430400123, "r": [ "7FF0" ] }, { "j": 72, "t": 1795430400223, "e": "nack" } ] }
```

`s` is a batch of job samples in time order. `j` is the job id, `t` the sample time in Unix **ms** (`offset × 1000 +` the device's ms clock, [§6.3](#63-time)). `r` holds one uppercase hex string per read op of the job, in op order (absent if the job has no read op). A failed run has `e` (`nack` or `bus_error`) instead of `r`.

Batching: the device buffers at most 16 samples. Before buffering a sample it sends the buffer if the sample would push the encoded envelope past `max_envelope` (the body plus 128 bytes for the envelope). It sends as soon as the buffer holds 16. After each scheduler pass it sends the buffer if its oldest sample is at least 1000 ms old. Samples taken while disconnected are dropped, not queued. Older servers ignore this type ([§6.5](#65-versioning)).

## 4. Commands

| `n` | Arguments | Result `d` | Notes |
|---|---|---|---|
| `pin.read` | `p` | `{ "v": <value> }` | Reads digital or ADC value per current mode. |
| `pin.write` | `p`, `v` (0 or 1) | `{ "v": <value> }` | Pin MUST be in `output` mode. |
| `pin.mode` | `p`, `m`, optional `fs` (fail-safe value 0/1 for outputs) | — | See [§5.1](#51-pin-modes). |
| `pwm.set` | `p`, `duty` (0–1000, per mille), optional `freq` (Hz) | `{ "v": <duty> }` | Pin MUST be in `pwm` mode; `freq` limits come from the board profile. |
| `config.set` | `k`, `v` | `{ "v": <applied value> }` | Keys and bounds are declared by the firmware ([§5.2](#52-configuration-keys)). |
| `ota.start` | `url`, `ver`, `size`, `sha256`, `sig` | — | Ack `ok` means the download started. Requires capability `ota`. See [security](security.md#ota-integrity). `url` is `https://<server>/v1/device/firmware/<id>`, built from `server.public_url`; the device fetches it with the same `Authorization` header as HTTP polling and may resume with `Range`. |
| `reboot` | — | — | Device acks before rebooting. |
| `ping` | — | — | Used to measure round-trip time. |
| `i2c.scan` | — | `{ "found": [60, 118] }` | Requires capability `i2c` and the bus on. Probes 0x08–0x77 with an empty write and lists the addresses that ACKed, ascending. Stops at the first bus failure: `error`/`bus_error`. |
| `i2c.xfer` | `a` (address), `ops` | `{ "r": ["1F40"] }` | Requires capability `i2c` and the bus on. Runs `ops` in order. Each op is `{ "w": "<hex>" }` (write the bytes) or `{ "r": <n> }` (read n bytes). A write followed by a read uses a repeated start. `r` holds one uppercase hex string per read op, `[]` if none. Stops at the first failing op (`error`, `nack` or `bus_error`). Earlier writes are not undone. |
| `loop.run` | — | — | Requires capability `loop`. Clears the stop flag, restarts the loop at its compiled defaults and clears a fault. Acks `error` with reason `storage` when the flag cannot be saved; nothing changes. |
| `loop.stop` | — | — | Requires capability `loop`. Drives the loop's outputs to fail-safe, stops scanning and saves the stop flag. Ok when already stopped. Acks `error` with reason `storage` when the flag cannot be saved; nothing changes. |
| `loop.param` | `i` (`PARAM` index), `v` | `{ "v": <value> }` | Requires capability `loop`. An unknown index, or a value outside the `PARAM`'s min and max, is `out_of_range`. Works whether the loop runs or not. |
| `loop.in` | `i` (`REMOTE` index), `v`, `ok` (0 or 1) | — | Requires capability `loop`. Sets a relayed value; `ok: 0` marks it not fresh. An unknown index is `out_of_range`. The server sends it with `exp` 5 s after `ts`. |
| `loop.tune` | `id` (8 hex digits), `t` (`[[node, p0, p1], ...]`) | — | Requires capability `loop`. Sets the params of tunable nodes ([loop.md](loop.md#tuning)) without a build. `id` must be the running build's `hello.loop.id`, else `invalid`. A node that is not tunable, a changed param that needs a build, or a value `Validate` would refuse is `out_of_range`, and then nothing applies. Works whether the loop runs or not; values hold until reboot. |
| `loop.force` | `p` (pin), `v` (optional) | `{ "v": <value> }` | Requires capability `loop` and a running loop, else `invalid`. Holds a pin the loop reads as `DIN` (`v` 0 or 1) or `AIN` (`v` 0..4095) at `v`, as if the hardware read it. Without `v` the pin is released. A pin the loop does not read, or `v` out of range, is `out_of_range`. Forces are not saved; a loop restart, `loop.stop` or link loss releases them. |

The device MUST validate every command against its board profile and firmware limits before acting. A command that fails validation MUST be acked `rejected` with the matching reason and MUST NOT change device state.

I²C limits. A command that breaks one is rejected `invalid`. A board without capability `i2c`, or with the bus off, rejects both commands `unsupported`. That check comes before the arguments are read. A `w`, `r` or `d` that is `null` counts as absent. A `d` op is valid only in jobs ([§3.2](#32-hello-server--device)); in a command it is rejected `invalid`.

| Rule | Value |
|---|---|
| Address `a` | 0x08–0x77 |
| Ops per command | 1–16 |
| An op | exactly one of `w` or `r` |
| Write length (bytes), read `n` | 1–`max_xfer` from the board profile |
| Read bytes per command | at most 512, or what the ack can carry in `limits.max_envelope_bytes` (388 with 1024) |
| Hex | even length, `0-9a-fA-F`, no spaces |

Loop commands. A board without capability `loop` rejects every `loop.*` command `unsupported`, before reading the arguments. On a build with both pins and loop, `pin.write`, `pin.mode` and `pwm.set` are rejected `busy` while the loop runs, also before the arguments. A loop-only build has no pin commands, so they are `unsupported`. Every other command works in any loop state.

## 5. Data definitions

### 5.1 Pin modes

`input`, `input_pullup`, `input_pulldown`, `output`, `adc`, `pwm`. A mode is valid for a pin only if the board profile lists it for that pin.

### 5.2 Configuration keys

Configuration keys defined in v1.

| Key | Type | Default | Bounds |
|---|---|---|---|
| `task.<name>.period` | milliseconds | per task | `limits.tasks.<name>` in the board profile |
| `inputs.debounce` | milliseconds | 20 | 0–500 |
| `events.max_rate` | events/s per pin | 10 | 1–50 |
| `adc.threshold.<pin>` | raw ADC units | unset | 0 – board `adc.max` |
| `taskman.enabled` | bool | true | — |
| `taskman.groups` | list | all supported | subset of `hello.metrics`, no repeats |
| `taskman.overrun_alert` | overruns per report | 5 | 1–1000 |

**Task periods have exactly one key each.** Every scheduled task, built-in or user-defined, is configured only through `task.<name>.period`, and its bounds come only from the board profile. That makes the profile the single source of truth for those limits. The built-in tasks and their defaults:

| Key | Default | Typical profile bounds |
|---|---|---|
| `task.sample_inputs.period` | 10 | 5–1000 |
| `task.telemetry.period` | 30000 | 1000–3600000 |
| `task.taskman.period` | 30000 | 5000–3600000 |
| `task.loop.period` | 50 | 10–1000 |

Values outside bounds MUST be rejected with `out_of_range`.

## 6. Semantics

### 6.1 State reconciliation

- The server is the authority for **desired** state; the device is the authority for **reported** state.
- On every connection: device `hello` → server `hello` (with `desired`) → device `state` → device applies `desired` → subsequent `event`/`state` messages report the result.

```mermaid
sequenceDiagram
  participant D as Device
  participant S as Server
  D->>S: hello (identity, capabilities)
  S->>D: hello (server time, accepted version, desired)
  D->>S: state (full snapshot)
  D->>D: apply desired
  D->>S: event / state (the result)
```

- On link loss in direct mode, the device MUST drive every output to its fail-safe value. It MUST NOT restore desired values until it has received a server `hello`. A running loop keeps its outputs, and only its `REMOTE` inputs go stale. A stopped or faulted loop stays in fail-safe.

### 6.2 Delivery and execution

- **Server → device:** the server MUST retry a command until it receives an `ack` referencing it or until `exp` passes. Retries reuse the same `id`.
- The device MUST keep a ring buffer of at least the last **32** command IDs it has executed. A command whose `id` is in the buffer MUST NOT be executed again; the device MUST resend the original `ack`.
- A command received after `exp` MUST be acked `expired` and MUST NOT be executed.
- **Device → server:** the server MUST deduplicate envelopes by `id` within a window of at least 10 minutes.

```mermaid
sequenceDiagram
  participant S as Server
  participant D as Device
  S->>D: cmd (id, exp)
  Note over S,D: no ack received
  S->>D: cmd (same id), retried until ack or exp
  alt id already in the last-32 ring buffer
    D->>S: original ack, not executed again
  else received after exp
    D->>S: ack expired, not executed
  else new
    D->>D: execute
    D->>S: ack (result)
  end
```

### 6.3 Time

- The device computes `offset = server hello.time − local seconds` on receipt of the server `hello` and uses `local + offset` for `ts` and for checking `exp`.
- All interval measurements on the device MUST use rollover-safe monotonic arithmetic (`now - start >= interval`).

### 6.4 Rate limits

- Devices MUST NOT send more than `events.max_rate` events per second per pin.
- Servers MUST enforce per-device message rate limits and payload size limits on every transport. Messages beyond the limit are dropped. The server logs this and counts it in its `machiotd_device_messages_dropped_total` metric.
- I²C jobs are capped at 10 runs/s per board and their samples are batched ([§3.9](#39-i2c-device--server)), so a streaming board sends about one `i2c` message per second, well under the per-device message rate.

### 6.5 Versioning

- The server MUST accept protocol versions N and N−1.
- Adding message types, command names, config keys or optional body fields does not change `v`. Receivers handle unknown types and commands by acking `rejected` / `unsupported` (for commands) or ignoring them (for device → server types).
- Removing or changing the meaning of existing fields requires a new `v`.

## 7. Transport bindings

All transports MUST use TLS in production. Plaintext is allowed only when the server runs in `dev_mode` ([security](security.md)).

### 7.1 MQTT (v3.1.1 or v5)

| Item | Value |
|---|---|
| Authentication | Username = device ID, password = device secret |
| Client ID | Device ID; a connection whose client ID differs from the username is refused |
| Uplink topic | `d/{device_id}/up/{t}` (e.g. `d/01JC…/up/telem`), QoS 1; ESP8266 firmware publishes QoS 0, which never blocks its single scheduler |
| Downlink topic | `d/{device_id}/down`, QoS 1; device subscribes on connect |
| Last Will | Optional: topic `d/{device_id}/up/lwt`, payload `offline` (MUST be non-empty: MQTT-3.1.2-9, the broker refuses a will with an empty payload), QoS 1. The server treats every disconnect (clean, lost link, keep-alive timeout) as offline and ignores the will message |
| Keep-alive | 30 s recommended; 0 or more than the server's `transport.mqtt.keepalive_max` (default 120 s) is refused |
| QoS and retain | QoS 0 or 1 (QoS 2 is downgraded to 1); retained messages are not supported |
| Message size | One envelope per PUBLISH; a packet larger than `limits.max_envelope_bytes` + 512 bytes closes the connection |

A device may publish only to `d/{its_id}/up/{t}`, where `{t}` is one topic level equal to the envelope's `t`, and subscribe only to exactly `d/{its_id}/down` (no wildcards). The broker enforces this: a QoS 1 publish outside that scope closes the connection, and such a subscription is refused (SUBACK `0x80`). An envelope that fails to decode, or whose `t` differs from the topic, is acknowledged and dropped.

### 7.2 WebSocket

| Item | Value |
|---|---|
| URL | `wss://{host}/v1/device/ws` |
| Authentication | `Authorization: Device {device_id}:{secret}` header on the upgrade request |
| Framing | One text frame per envelope, both directions |
| Liveness | Server sends WebSocket pings every 30 s; a device that sends no pong within two intervals of a ping (about 90 s) is dropped |

### 7.3 HTTP polling

| Item | Value |
|---|---|
| Authentication | `Authorization: Device {device_id}:{secret}` on every request |
| Uplink | `POST /v1/device/messages` with a JSON array of envelopes (max 16 per request). Response `200` with a JSON array of zero or more downlink envelopes. An optional `?max=N` (1 to 64) caps how many it returns; the rest stay queued for the next response. |
| Downlink | `GET /v1/device/commands?wait=30`: long-poll. Returns as soon as envelopes are available (JSON array) or after `wait` seconds with `[]`. `wait` MUST be ≤ 60. `max=N` (1 to 64) caps the envelopes returned, as for the uplink. |
| Handshake | The first `POST` of a session MUST contain the device `hello`; its response contains the server `hello`. |
| Offline detection | A device is offline after the server's `devices.offline_after` (default 90 s) with no request. |

> The reference firmware polls `GET /v1/device/commands?wait=0` every `IOT_HTTP_POLL_MS` (2 s by default) on one keep-alive connection and sends one envelope per `POST`, both with `max` set to the number of messages it can hold (one on the ESP8266). Every `cmd` is acked in a `POST`, whose response brings the next queued one, so a queue drains without waiting for the next poll. A long-poll would block its only connection. Both forms are valid; servers MUST accept `wait=0`.

Errors use the standard `{code, message, details}` body. A device acts on the status and code:

| Status | Code | Meaning |
|---|---|---|
| 401 | `unauthorized` | Credentials are invalid. Failed attempts count against the per-IP login limit. |
| 409 | `hello_required` | No session yet; send the `hello` in a `POST`. |
| 409 | `session_closed` | The session ended. `message` is one of: `revoked`, `timed out`, `replaced by a new hello`, `server shutting down`, `refused`, `closed`. Send a new `hello`. |
| 400 | `invalid_request` | The body is not a JSON array of envelopes. |
| 400 | `too_many_envelopes` | More than `max_batch` envelopes in one `POST`. |
| 400 | `invalid_wait` | `wait` is not whole seconds from 0 to `max_wait`. |
| 400 | `invalid_max` | `max` is not a whole number from 1 to 64. |
| 413 | `body_too_large` | The body exceeds the batch size limit. |
| 429 | `rate_limited` | Too many failed authentications from this IP, or more than two polls open at once for one device. Back off. |
| 503 | `unavailable` | The server is shutting down or cannot check credentials. Retry later. |

## 8. Provisioning

Provisioning happens once per device, over HTTPS, before any transport connection.

```
POST /v1/device/provision
{ "token": "<one-time provisioning token>", "board": "esp32-devkit", "fw": "1.0.0" }

200 OK
{ "device_id": "01JC…", "secret": "<device secret>", "endpoints": { "mqtt": "mqtts://host:8883", "ws": "wss://host/v1/device/ws", "http": "https://host/v1/device" } }
```

- Tokens are single-use and expire 15 minutes after creation.
- The response is the only time the secret is ever transmitted. The device MUST store it in persistent storage; the server stores only a hash.
- Errors: `400 invalid_request` if the body is not exactly one JSON object `{token, board, fw}` (unknown fields, trailing data, or a missing `token`/`board`); `413 body_too_large` if the body is over 4 KiB; `401` for an invalid, used or expired token; `422` if `board` is unknown.

## 9. Conformance vectors

`spec/vectors/` contains one JSON file per case. Server and firmware test suites MUST run every file.

```json
{
  "name": "pin.write on reserved pin is rejected",
  "board": "esp32-devkit",
  "given": { "pins": [], "ota_active": false },
  "now": 1731052801,
  "steps": [
    { "v": 1, "id": "01JC6Z7Q8M2W3X4Y5Z6A7B8C01", "t": "cmd", "ts": 1731052800, "seq": 1, "exp": 1731052830, "b": { "n": "pin.write", "a": { "p": 6, "v": 1 } } }
  ],
  "expect": { "ack": { "s": "rejected", "r": "reserved_pin" } }
}
```

| Field | Meaning |
|---|---|
| `name` | Description of the case |
| `board` | Board profile ID. Required unless `expect.decode` is set |
| `given.pins` | Pin states to apply before the steps |
| `given.ota_active` | Whether an OTA is already in progress |
| `given.i2c` | A running I²C bus `{ "sda", "scl", "hz", "chips" }`, applied directly with no profile check. `chips` maps a decimal address to the hex bytes every read from it returns, followed by zeros. Absent means the bus is off |
| `given.loop` | `"run"` or `"stop"`: the device loop (`spec/loop/device-loop.json`) is started from its compiled defaults, and `"stop"` then stops it. Absent means no loop runs, as on a direct build |
| `now` | Device time (Unix seconds) used for expiry checks |
| `pad_bytes` | If greater than 0, a top-level `"_pad"` string of that many `x` characters is added to each step before decoding |
| `steps` | Envelopes to decode and handle, in order. A `hello` step (server → device) applies its `desired` as on connection; any other step is handled as a command |
| `ticks` | Device clock values in Unix ms. After the steps, the runner runs the job scheduler once at each, connected, and collects every `i2c` body sent |
| `expect.decode` | `ok`, `malformed` or `too_large`. Only the first step is decoded; nothing is executed |
| `expect.ack` | Expected `s`, `r` and (if present) `d` of the ack for the last step. Its `ref` must equal the last step's `id` |
| `expect.pins` | Expected pin states after all steps. If absent, pin states MUST equal `given.pins` |
| `expect.loop` | Expected `hello.loop` state after all steps: `{ "state", "r" }`, with `r` present only for `fault`. The `id` is not checked |
| `expect.i2c` | Expected reported `i2c` (as in `state`) after the steps and ticks |
| `expect.i2c_sent` | Expected `i2c` bodies sent during `ticks`, in order. `[]` means none |

Runners apply `given.pins` directly as the device's current state, without command validation, and MUST reject vector files that contain unknown fields.

Vectors MUST cover at least: every message type (valid and invalid envelopes), every command, every command rejection reason, expired commands, duplicate command IDs, oversize envelopes and unknown fields. The `unsupported_version` reason is part of the server handshake and is tested by the server's integration tests rather than by vectors. The `bus_error` reason needs a failing bus and is tested by the firmware's fake-HAL tests rather than by vectors.
