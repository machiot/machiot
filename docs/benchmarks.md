# Benchmarks on real hardware

These numbers come from ESP32 and ESP8266 boards on a home Wi-Fi network; the simulator is not involved. Every run states its setup and keeps its raw data, so you can rerun it and compare.

For server load with thousands of simulated devices, see the nightly load test in [Testing](testing.md). For flash and RAM per build, see [Size and performance](firmware/size-and-performance.md).

## Setup

Fill this in for every run.

| | |
|---|---|
| Boards | e.g. ESP32 DevKit V1 (ESP32-WROOM-32), NodeMCU v3 (ESP-12E) |
| Firmware | release version and env, e.g. `0.1.4`, `esp32-standard` |
| Server | `machiotd` version, host CPU and RAM, OS, PostgreSQL version |
| Network | access point model, band, RSSI at the board (`sys.rssi`), distance |
| Date | |

## What is measured

| Metric | How |
|---|---|
| Command round trip, REST to ack (p50, p95, p99, max) | `machiotsim --devices` (below) sends `ping` commands and times each one until its ack arrives on `/api/v1/live` |
| Boot to connected | power the board on; time from power-on to the `hello` in the device's events |
| Reconnect after server restart | restart `machiotd`; time until the device is online again |
| Free heap when connected (`mem.free`, `mem.min`) | task manager `stats`, Device → Health |
| Task timing and CPU load | task manager `stats`: `avg`, `max`, `cpu` per task |
| Loop scan, 64-node loop (`maxUs`) | deploy a 64-node loop, run 10 minutes, read the `loop` row's `max` |
| OTA update time | OTA job start to the device's new `hello.fw` |
| Firmware size (flash, static RAM, image) | `pio run -e <env>`: PlatformIO's `RAM:` and `Flash:` lines, and the size of `firmware.bin` |
| Heap and stack when connected | `sys.mem.free`, `sys.mem.min`, `sys.mem.blk` (largest free block), `sys.mem.stack` (ESP32 only) over the whole run |
| 24-hour soak | `mem.min` trend and reconnect count over 24 h |

## Command round trip

Provision the boards, note their device IDs, and create an API token. Then, for each board and transport:

```sh
machiotsim --server https://machiot.local:8443 --api-token "$TOKEN" \
  --devices 01JC...,01JD... --load 10m --rate 2 \
  --metrics https://machiot.local:8443/metrics --report esp32-mqtt.md
```

Keep the rate at 1 to 5 commands per second per board, so the test measures latency without overloading the board. Save the report next to the results below.

## Results

Each row links to its raw report. Empty rows are not measured yet.

### Run of 2026-12-11

| | |
|---|---|
| Boards | ESP32 DevKit (ESP32-WROOM-32, CP210x USB bridge) |
| Firmware | `0.1.4+15436830`, `esp32-standard`, flashed with the dashboard's **Flash over USB** |
| Server | `machiotd --desktop` 0.1.4, PostgreSQL 16.9, Windows 11 Pro, AMD Ryzen 7 7800X3D, 32 GB RAM, wired 100 Mbit/s Ethernet |
| Network | 2.4 GHz home Wi-Fi, RSSI at the board −56 to −67 dBm (average −61) |
| Load | 1 board, `ping` at 2 per second for 10 minutes, MQTT over TLS (port 8883), then WebSocket over TLS (port 8443), then HTTP polling over TLS (port 8443) |
| WebSocket firmware | `esp32-standard-ws` built from the working tree (reports `0.0.0-dev`), set up with `scripts/setup_device.py --no-flash` |
| HTTP polling firmware | `esp32-standard-http` built from the working tree (`0.0.0-dev.20261211114937`), default 2 s poll, set up the same way |
| Loop firmware | `esp32-loop` (MQTT, no pin commands) built from the working tree with the test loop compiled in, set up the same way |

### Command round trip (REST to ack)

| Board | Transport | p50 | p95 | p99 | max | Lost | Report |
|---|---|---|---|---|---|---|---|
| ESP32 DevKit | MQTT | 48 ms | 481 ms | 1.016 s | 1.876 s | 0 of 1200 | [2026-12-11](benchmarks/2026-12-11-esp32-mqtt.md) |
| ESP32 DevKit | WebSocket | 28 ms | 286 ms | 624 ms | 4.801 s | 0 of 1200 | [2026-12-11](benchmarks/2026-12-11-esp32-ws.md) |
| ESP32 DevKit | HTTP polling | 1.261 s | 4.244 s | 8.295 s | 17.544 s | 0 of 1200 (2 not ok) | [2026-12-11](benchmarks/2026-12-11-esp32-http.md) |
| ESP8266 NodeMCU | MQTT | | | | | | |
| ESP8266 NodeMCU | WebSocket | | | | | | |
| ESP8266 NodeMCU | HTTP polling | | | | | | |

HTTP polling adds up to one poll period (`IOT_HTTP_POLL_MS`, default 2000 ms) to every command, by design.

On the board:

- MQTT run: CPU load 63 to 65%, average loop 316 to 350 µs, transport task 185 µs average, command handling (`clat`, received → acked) 17 to 29 ms, no reconnects, no watchdog near-misses.
- WebSocket run: free heap 124,748 to 126,700 B, `mem.min` 114,152 B, CPU load 81%, average loop 127 to 141 µs, transport task 101 µs average, `clat` 5 ms, RSSI −55 to −66 dBm, no reconnects, no watchdog near-misses.
- HTTP polling run: free heap 122,672 B, `mem.min` 109,908 B, CPU load 49% average (up to 58%), average loop 42 to 51 µs, transport task 2.0 ms average (up to 44 ms while a request is in flight), `clat` up to 73 ms, RSSI −52 to −60 dBm, no reconnects. 2 commands came back with a status other than ok; none were lost.

The tail (p95 and above) comes from Wi-Fi and TLS: the board itself handles each command in under 30 ms. These are numbers from one board and one run each, so rerun them before comparing.

### Firmware size

Built from the working tree on top of `ed9bfc9`, PlatformIO 6.1, on 2026-12-11. Flash is the application partition (1,966,080 B on ESP32, 1,044,464 B on ESP8266). Static RAM is what the linker reserves before the heap; ESP32 usable RAM is 327,680 B and ESP8266 is 81,920 B. The image is the `firmware.bin` that is flashed or sent over OTA. CI holds every env to the budgets in [Size and performance](firmware/size-and-performance.md).

| Board | Env | Flash | Static RAM | Image |
|---|---|---|---|---|
| ESP32 DevKit | `esp32-minimal` | 1,071,125 B (54.5%) | 109,660 B (33.5%) | 1,077,696 B |
| ESP32 DevKit | `esp32-standard` | 1,106,105 B (56.3%) | 112,188 B (34.2%) | 1,112,688 B |
| ESP32 DevKit | `esp32-standard-ws` | 1,110,801 B (56.5%) | 112,052 B (34.2%) | 1,117,376 B |
| ESP32 DevKit | `esp32-standard-http` | 1,100,461 B (56.0%) | 116,236 B (35.5%) | 1,107,040 B |
| ESP32 DevKit | `esp32-loop` | 1,113,305 B (56.6%) | 113,884 B (34.8%) | 1,119,888 B |
| ESP8266 NodeMCU | `esp8266-minimal` | 536,255 B (51.3%) | 64,704 B (79.0%) | 540,400 B |
| ESP8266 NodeMCU | `esp8266-standard` | 550,103 B (52.7%) | 65,884 B (80.4%) | 554,256 B |
| ESP8266 NodeMCU | `esp8266-standard-ws` | 545,771 B (52.3%) | 66,124 B (80.7%) | 549,920 B |
| ESP8266 NodeMCU | `esp8266-standard-http` | 540,115 B (51.7%) | 67,852 B (82.8%) | 544,272 B |
| ESP8266 NodeMCU | `esp8266-loop` | 558,379 B (53.5%) | 68,136 B (83.2%) | 562,528 B |

Every ESP32 build leaves over 43% of its partition free for OTA growth. The ESP8266 is the tight one: static RAM is 79 to 83% before the heap, which must still hold a TLS session.

### Memory when connected

Read on the board from the task manager's reports over each run above, all on the ESP32 DevKit. Lowest and highest value over the run.

| Env | Reports | Free heap (`mem.free`) | Lowest free heap since boot (`mem.min`) | Largest free block (`mem.blk`) | Free stack, lowest (`mem.stack`) |
|---|---|---|---|---|---|
| `esp32-standard` (MQTT) | 34 | 118,220 to 118,736 B | 107,312 B | 65,524 to 69,620 B | 10,876 B |
| `esp32-standard-ws` | 54 | 124,748 to 126,700 B | 114,152 B | 77,812 B | 10,956 B |
| `esp32-standard-http` | 67 | 122,648 to 122,672 B | 109,908 B | 69,620 B | 10,604 B |
| `esp32-loop` (MQTT + loop) | 67 | 116,752 to 116,760 B | 105,796 B | 65,524 B | 10,876 B |

Free heap stayed flat through each 10-minute run, with no sign of a leak. A slow leak would only show in the 24-hour soak below. The WebSocket build has about 6 KB more free than MQTT, and the loop runtime costs about 1.5 KB of heap on top of MQTT. ESP8266 figures are still to come.

### Device

Boot to connected is timed from a reset over the USB serial line (EN) to the server recording the device's `hello`. Reconnect is timed from the restarted server listening again to the device's `hello`; the board stays powered and on Wi-Fi.

| Board | Env | Boot to connected | Reconnect | Free heap connected | `mem.min` | Loop scan `maxUs` (64 nodes) | OTA time |
|---|---|---|---|---|---|---|---|
| ESP32 DevKit | `esp32-standard` | 10.7 s (median of 3; Wi-Fi joined at 4.4 s) | 6.2 s (1 run) | 118,220 B | 107,312 B | not run | |
| ESP32 DevKit | `esp32-loop` | | 3.4 s (1 run, after a 5 min outage) | 116,760 B | 105,796 B | not run (10-node test loop: 326 µs) | |
| ESP8266 NodeMCU | `esp8266-standard` | | | | | not run | |
| ESP8266 NodeMCU | `esp8266-loop` | | | | | | |

### Loop with the server down

This test checks that a loop keeps running while the server is down. The test loop ([2026-12-11-esp32-offline-loop.json](benchmarks/2026-12-11-esp32-offline-loop.json), importable on the Loop tab) blinks the LED once a second, lights it while BOOT is held, and counts seconds. It reports the count as telemetry (`loop_seconds`) and as an event on every tick (`loop_beat`). It ran on `esp32-loop` (MQTT) built from the working tree. The test stopped `machiotd` for 5 min 8 s and started it again; the board stayed powered and on Wi-Fi.

| | Result |
|---|---|
| Loop kept running | Yes. `loop_seconds` went from 23 (12:38:32) to 349 (12:43:58): 326 counts in 326 s, none missed. Uptime went 150 → 475 s, so the board did not restart |
| Scan | Every 50 ms. Longest scan 326 µs, average start lateness 9 to 24 µs, 0 overruns, before, during and after the outage |
| Back online | 3.4 s after the server answered again (1 reconnect) |
| Events sent while offline | 8 of 315 delivered. The board keeps the first 8 loop events of an outage (`kLoopEventQueue`) and drops the rest; beats 29 to 36 arrived on reconnect, 37 to 343 were lost, live beats resumed at 344 |

A button press on the board reaches its output within one sample, the debounce and one scan: 10 + 20 + 50 ms, so at most about 80 ms. It does not depend on the network. Through the server, the same press-to-output path would add a command round trip, which in the runs above had a p99 of 0.6 to 1 s and a worst case of 1.9 to 4.8 s, and no answer at all while the server is down.

Board stats from 48 reports before and after the outage (none are sent while offline): free heap 116,760 B, `mem.min` 105,796 B, CPU 59 to 65% (average 63%), `loop` task average 51 µs, RSSI −53 to −74 dBm (average −63), no watchdog warnings.

Outputs, timers and counters keep working through an outage, and the counter's telemetry is correct as soon as the board is back. Only the first 8 loop events of an outage survive, so use telemetry (`EMIT_TELEM`) for values you need to read after a gap.

### 24-hour soak

| Board | Env | `mem.min` start → end | Reconnects | Notes |
|---|---|---|---|---|
| ESP32 DevKit | `esp32-standard` | | | |
| ESP8266 NodeMCU | `esp8266-standard` | | | |
