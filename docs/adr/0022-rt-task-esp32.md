# ADR 0022: A real-time task for inputs and the loop on ESP32

- **Status:** Accepted (amends [ADR 0016](0016-cooperative-scheduler-taskman.md))
- **Date:** 2026-11-30

## Context

ADR 0016 runs every built-in task on one cooperative scheduler. A send at MQTT QoS 1 blocks until PUBACK, and
with Wi-Fi modem sleep that took 70 ms to 1.3 s on the board. While it blocks, `sample_inputs` and `loop` don't
run, so an output lags its input by the same amount.

## Decision

- On ESP32, `sample_inputs` and `loop` move to a second scheduler. A FreeRTOS task `iot_rt` ticks it: core 1,
  priority 3, 4 KB stack. It feeds its own task-watchdog entry.
- The network side (`transport`, `ota`, `taskman`, `telemetry`, `i2c_jobs`) stays on the main scheduler in
  `loopTask`.
- One mutex guards all device state. `Runtime::loop()`, `Runtime::receive()` and `Runtime::rtTick()` hold it.
  It is released only around network I/O: `Link::send` and `Transport::poll`.
- `stats` lists the main scheduler's tasks, then the real-time ones, and resets both windows. `wdn` sums both.
- ESP8266 keeps one scheduler (null lock hooks) and publishes uplinks at QoS 0, so a send never waits on the
  network.

## Consequences

- Input sampling and the loop keep their period while the link reconnects or a publish waits.
- Anything that holds the lock must not block. A new network call goes through `send` or runs inside
  `Transport::poll`.
- Known limit: `i2c_jobs` holds the lock while it busy-waits up to `kI2cMaxJobWait` (50 ms) for a job's Wait op.
  On boards with I2C jobs, that delays `iot_rt` by the same amount. Releasing the lock around Wait ops would lift
  it; not done yet.
- A deadlock starves the real-time task's watchdog entry. Outputs freeze for up to the 30 s task-watchdog timeout
  (`kWatchdogSec`), then the board restarts. An OTA trial image that deadlocks never reaches `Ready` and rolls back.
- ESP8266 can lose an uplink on a bad link. The protocol already resends acks and state.

## Alternatives considered

- **QoS 0 on ESP32 too.** It shortens the stall, but reconnects and HTTP requests still block the scheduler.
- **A lock per component** (pins, loop, queues). Finer-grained, but each new path would need its own lock-order
  reasoning. One lock with two release points is easy to check in a test.
- **Running the network on its own task instead.** That moves more code, the MQTT and HTTP clients included,
  off `loopTask` for the same result.
