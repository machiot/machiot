# Device Task Manager

The firmware runs all its work through a **cooperative scheduler**. Because every piece of work is a registered task, the firmware can measure each one, which gives a task manager for the device: per-task timing, CPU load, memory and network latency, viewable live in the dashboard and configurable remotely.

## Scheduler

- Tasks are registered during `begin()` into a fixed-size table (`kMaxTasks`, default 16). The table is frozen after `begin()`; this satisfies the coding standard's rules on bounded memory and restricted callbacks.
- Each task has a **name**, a **period**, a **time budget** and a function.
- On each `loop()` call, the scheduler runs every task whose period has elapsed, in registration order. Each run is timed with `micros()`. A run longer than its budget counts as an overrun in `ovr`; the scheduler cannot stop it, so long work is split into steps across ticks. A budget of 0 means no budget: the run is timed but never an overrun. The built-in tasks that block on the network use 0.
- The main loop calls `tick(millis())` and feeds the hardware watchdog after each full pass.
- On ESP32, `sample_inputs` and `loop` run on a second scheduler, in the real-time task `iot_rt` (core 1,
  priority 3). It calls `Runtime::rtTick()` every 1 ms tick and feeds its own watchdog entry
  ([ADR 0022](../adr/0022-rt-task-esp32.md)). ESP8266 runs every task on one scheduler.
- **The lock rule.** One mutex guards device state. `loop()`, `receive()` and `rtTick()` hold it. It is
  released only around network I/O: `Link::send` and `Transport::poll`. A task that holds it never blocks, except
  `i2c_jobs`, which busy-waits up to `kI2cMaxJobWait` (50 ms) for a job's Wait op ([ADR 0022](../adr/0022-rt-task-esp32.md)).

```cpp
// name, period in ms (0 = every tick), budget in µs, fn, ctx
device.scheduler().addTask("sample_inputs", 10, 500, &Sampler::task, &sampler);
```

### Built-in tasks

| Task | Period | Budget | Purpose |
|---|---|---|---|
| `transport` | every tick (fixed) | none (blocks on reconnects and HTTP requests) | Keep the connection alive, receive envelopes |
| `taskman` | 30 s (`task.taskman.period`) | none (sends through the transport) | Send `stats`, then start a new window |
| `sample_inputs` | 10 ms (`task.sample_inputs.period`) | 500 µs | Read inputs, debounce, queue events ([inputs.md](inputs.md)) |
| `loop` | 50 ms (`task.loop.period`, 10–1000) | 5000 µs; an overrun faults the loop | Latch inputs, scan the loop, write changed outputs (only with the `loop` cap) |
| `telemetry` | 30 s (`task.telemetry.period`) | none (sends through the transport) | Send `telem`: a fresh reading of each `adc` pin (none: nothing sent), plus the loop's `EMIT_TELEM` values while a loop runs (only with the `loop` cap) |
| `ota` | every tick (fixed) | none (a flash or NVS commit can exceed 500 µs) | Advance the OTA state machine |
| `i2c_jobs` | every tick | none (busy-waits up to 50 ms for a Wait op) | Run I2C jobs (only with the `i2c` cap) |

`ota`: period 0, budget 0 (a flash or NVS commit can exceed 500 µs), registered by `main.cpp`. It saves an accepted `ota.start` and restarts into the download; in a trial boot it confirms once the link is `Ready`, or rolls back after `IOT_OTA_WINDOW_MS`.

The board registers `transport` and `ota` in `main.cpp`; the runtime registers `sample_inputs`, then `taskman`, then `telemetry` in `begin()`, then `loop` and `i2c_jobs` where the caps allow. On ESP32, `sample_inputs` and `loop` go to the real-time scheduler instead. Rows in `stats` follow registration order: the main scheduler's tasks first, then the real-time ones.

User sketches register their own tasks with `addTask` and get the same measurements.

## Metrics

Measured with `micros()`. The overhead is a few microseconds per task run.

| Group (`hello.metrics`) | Field in `stats` | Meaning | Unit |
|---|---|---|---|
| `task` | `n` | Task name | — |
| | `c` | Run count since boot | count |
| | `avg` | Average execution time over the report window | µs |
| | `max` | Maximum execution time over the report window | µs |
| | `ovr` | Runs that exceeded the budget, in the window | count |
| | `jit` | Average start lateness relative to the scheduled time | µs |
| | `per` | Current period | ms |
| `loop` | `min`, `avg`, `max` | Loop cycle time | µs |
| | `cpu` | Busy time ÷ wall-clock time over the window | % |
| `mem` | `free` | Free heap now | bytes |
| | `min` | Lowest free heap since boot | bytes |
| | `blk` | Largest free block (fragmentation indicator) | bytes |
| | `stack` | Stack high-water mark (ESP32/FreeRTOS only) | bytes |
| `net` | `rtt` | Reserved, always 0 | ms |
| | `clat` | Command latency: received → executed → acked, average | ms |
| | `q` | Reserved, always 0 | envelopes |
| | `rc` | Reconnects since boot | count |
| | `rssi` | Wi-Fi signal strength; left out when not on Wi-Fi | dBm |
| `health` | `up` | Uptime | s |
| | `reset` | Last reset reason | — |
| | `wdn` | Watchdog near-misses (pass took > 80% of the watchdog timeout) | count |
| | `asr` | Assertion faults recorded | count |

- `jit` is the start of a run minus the start of the previous run minus the period, when positive. Tasks with period 0 report 0.
- A pass is the time from one scheduler tick to the next. `wdn` counts passes longer than 80% of the board's watchdog timeout: 30 s on ESP32, the 8 s hardware watchdog on ESP8266.
- `rtt` is always 0: the server times `ping` itself. `q` is always 0: every transport drains its inbox on each poll. `rc` counts reconnections since boot as the runtime sees them.
- `asr` is 1 in the reports of a boot that follows an assertion restart, else 0.
- On ESP8266, `mem.min` is the lowest of the samples taken at each report.
- `stats` is encoded into a 2048-byte buffer on ESP8266. `encodeStats` returns `NoSpace` above about 14 registered tasks (up to 7 are registered today).

Window metrics (`avg`, `max`, `ovr`, `jit`, loop times, `cpu`) reset after each `stats` report.

**Board differences:** `stack` is available only on ESP32. Each device lists the groups it supports in `hello.metrics`; the dashboard shows only those.

## Remote configuration

Configured through `config.set` commands. No reflashing.

| Key | Meaning | Default | Bounds |
|---|---|---|---|
| `taskman.enabled` | Turn metrics collection and reporting on or off | `true` | — |
| `taskman.groups` | Metric groups to report | all supported | subset of `hello.metrics`, no repeats |
| `taskman.overrun_alert` | Overruns per window that raise an alert | 5 | 1–1000 |
| `task.<name>.period` | Period of a built-in or user task, in ms (the report interval is `task.taskman.period`) | per task | from the board profile |

### Task period bounds

The board profile declares the period range of each configurable task (`limits.tasks`). The dashboard reads the bounds from the profile and the device enforces the same ones. A task name the profile does not list is acked `rejected` / `unsupported`.

| Task | Bounds |
|---|---|
| `sample_inputs` | 5–1000 ms |
| `loop` | 10–1000 ms |
| `telemetry` | 1000–3600000 ms |
| `taskman` | 5000–3600000 ms |
| User tasks | Fixed at `addTask`; configurable only when the board profile lists the task name |

`transport` and `ota` periods are fixed.

## Alerts

The server raises an alert in the dashboard when:
- a task's `ovr` in one window is at or above `taskman.overrun_alert`,
- `mem.min` falls below 10% of the board's RAM,
- `health.wdn` or `health.asr` increases.

The server compares `ovr` with 5, the default of `taskman.overrun_alert`; it does not yet read the configured value.

Alerts are listed at `GET /api/v1/alerts` (see the server API).

## Storage and display

- The server stores every `stats` field as telemetry under `sys.` keys, for example `sys.task.sample_inputs.max` or `sys.mem.free`. Retention follows `telemetry.retention`.
- The dashboard's **Device → Health** page shows the latest vitals, the task table (with overruns highlighted) and its configuration controls with their bounds, and the device's events. CPU, memory, latency and Wi-Fi graphs are on the Charts tab (Grafana), or on Health when Grafana is off.

## Compiling it out

Build with `-DIOT_FEATURE_TASKMAN=0` to compile the task manager out; the `minimal` preset does. At run time, turn measurement and `stats` reporting off with `taskman.enabled`.
