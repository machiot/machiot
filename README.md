<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/machiot-logo.svg">
    <img alt="Machiot" src="docs/brand/machiot-logo-light.svg" width="320">
  </picture>
</h1>

<p align="center">
  Self-hosted IoT orchestration: control and monitor microcontroller I/O from a web dashboard.
</p>

<p align="center">
  <a href="https://github.com/machiot/machiot/actions/workflows/go.yml"><img alt="go" src="https://github.com/machiot/machiot/actions/workflows/go.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/machiot/machiot/actions/workflows/firmware.yml"><img alt="firmware" src="https://github.com/machiot/machiot/actions/workflows/firmware.yml/badge.svg?branch=main"></a>
  <a href="https://codecov.io/gh/machiot/machiot"><img alt="coverage" src="https://codecov.io/gh/machiot/machiot/branch/main/graph/badge.svg"></a>
  <a href="https://github.com/machiot/machiot/releases/latest"><img alt="release" src="https://img.shields.io/github/v/release/machiot/machiot?sort=semver&filter=v*"></a>
  <img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/machiot/machiot">
  <a href="LICENSE"><img alt="licence" src="https://img.shields.io/badge/licence-AGPL--3.0%20%7C%20Apache--2.0-blue"></a>
</p>

> **Status:** pre-1.0 (v0.x). The web extension registry may change before 1.0, and the Go extension API is not published yet. See the [roadmap](docs/roadmap.md).

Draw what a board should do as a node graph. Machiot compiles it into the firmware and deploys it over Wi-Fi, and the board keeps running it with the network down. One self-hosted server watches and controls the whole fleet.

## What you get

- **Server and dashboard.** One Go binary, `machiotd`, with an embedded React dashboard. It needs only PostgreSQL.
- **Firmware.** Ready-made firmware for ESP32 and ESP8266, also usable as the `IotCore` library. It gives you:
  - digital I/O, ADC and PWM
  - I²C devices: SSD1306 and HD44780 displays, ADS1115, DS3231 and AT24C32
  - event push and telemetry
  - remote configuration
  - a device task manager (CPU, cycle time, latency, memory)
  - signed OTA updates
- **Loops.** Logic the board runs on its own, online or offline. You draw it as a node graph, and the server compiles it into the firmware and deploys it over Wi-Fi. Start from 19 ready-made examples that between them use every node type, and export or import loops as JSON files ([Loops](docs/loop.md)).
- **Three transports.** MQTT, WebSocket and HTTP polling, with one protocol over all of them ([spec](docs/protocol.md)).
- **Panels.** Build pages of live widgets and controls across devices, and share them by public link with an optional password ([guide](docs/panels.md)).
- **Simulator.** `machiotsim` acts as one device or a fleet of thousands, for development, load and chaos tests.
- **Operations.** Prometheus metrics, Grafana dashboards, an audit log, roles and 2FA.

```mermaid
flowchart LR
  dev["ESP32 / ESP8266<br/>(IotCore)"] <-- "MQTT · WebSocket · HTTP" --> srv["machiotd"]
  srv --> db[("PostgreSQL")]
  srv --> out["dashboard · REST API · /metrics"]
```

## Get started

If you're new to this, follow [Getting started](docs/getting-started.md) to install Machiot on your computer, flash an ESP32 over USB from the browser and switch an LED from the dashboard. About 15 minutes, no programming and no terminal.

Other ways to run it:

| | |
|---|---|
| **Installers** for Windows, macOS and Linux | On the [releases page](https://github.com/machiot/machiot/releases/latest). The easiest start: see [Getting started](docs/getting-started.md) and [Installers](docs/server/installers.md) |
| **Docker** (`linux/amd64`, `linux/arm64`) | `docker pull ghcr.io/machiot/machiotd:0.1.0` |
| **Production server** with PostgreSQL and TLS | [`deploy/compose.yaml`](deploy/compose.yaml), see [Deployment](docs/server/deployment.md) and [Configuration](docs/server/configuration.md) |
| **Binaries** for Linux, macOS and Windows | On the [releases page](https://github.com/machiot/machiot/releases/latest) |
| **Firmware images** for every board, signed | In each [firmware release](https://github.com/machiot/machiot/releases?q=firmware). To build your own, see [Porting a board](docs/firmware/porting-a-board.md) |
| **From source**, for contributors (Go and Docker) | [Running from source](docs/development.md) |

## Screenshots

| | |
|---|---|
| ![The fleet: each device's presence, board, firmware and when it was last seen](docs/img/devices.png) | ![Live pin grid with the board's pinout](docs/img/pins.png) |
| **Devices.** Every board, online or not, with its firmware. | **Pins.** Switch outputs and read inputs, on the board's pinout. |
| ![Loop editor: a digital input wired to a digital output](docs/img/loop.png) | ![Add device: flash a board over USB and set its Wi-Fi in one go](docs/img/add-device.png) |
| **Loop.** Draw what the board does on its own, or start from an example, then deploy it over Wi-Fi. | **Add device.** Flash a board from the browser and set its Wi-Fi. |

## Compared with other tools

Where another tool may suit you better:

| If you want | Use | Where Machiot differs |
|---|---|---|
| Sensors and switches inside Home Assistant, with a huge library of supported parts | **ESPHome** | Machiot has its own server and dashboard and doesn't need Home Assistant. Logic is drawn as a graph instead of written in YAML, and the fleet tools (signed OTA jobs with rollback, roles, audit log) are built in. ESPHome supports far more chips and sensors. |
| One hub for commercial smart-home devices | **Home Assistant** | Machiot doesn't integrate commercial devices. It's for ESP32 and ESP8266 boards you flash yourself. |
| Flow logic that ties many services together | **Node-RED** | Node-RED flows run on the server, so they stop when the server or the network does. Machiot compiles the graph into the board's firmware, and it keeps running offline. Node-RED connects to far more services. |
| A hosted service with phone apps | **Blynk** | Machiot is self-hosted and open source, and your data stays on your server. There is no phone app yet, only the web dashboard and shareable panels. |

Machiot is pre-1.0 and supports two board families today. See the [roadmap](docs/roadmap.md).

## Supported hardware

| Board | Firmware envs |
|---|---|
| ESP32 DevKit | `esp32-minimal`, `esp32-standard`, `esp32-loop` and variants |
| ESP8266 NodeMCU | `esp8266-minimal`, `esp8266-standard`, `esp8266-loop` and variants |

There are ten envs in all; [`firmware/platformio.ini`](firmware/platformio.ini) lists them. To add a board, see [Porting a board](docs/firmware/porting-a-board.md).

## Benchmarks

Measured on a real ESP32 DevKit and ESP8266 NodeMCU over 2.4 GHz home Wi-Fi against `machiotd --desktop`. The test sent a `ping` command twice a second for 10 minutes per transport and timed each one from the REST call to the board's ack.

| Board | Transport | p50 | p95 | p99 | Lost |
|---|---|---|---|---|---|
| ESP32 | MQTT | 48 ms | 481 ms | 1.016 s | 0 of 1200 |
| ESP32 | WebSocket | 28 ms | 286 ms | 624 ms | 0 of 1200 |
| ESP32 | HTTP polling (2 s poll) | 1.261 s | 4.244 s | 8.295 s | 0 of 1200 |
| ESP8266 | MQTT | 115 ms | 133 ms | 158 ms | 0 of 1200 |
| ESP8266 | WebSocket | 12 ms | 24 ms | 51 ms | 0 of 1200 |
| ESP8266 | HTTP polling (2 s poll) | 1.047 s | 1.686 s | 2.774 s | 0 of 1200 |

The ESP32 boots and reaches the server in 10.7 s (median of 3), and is back online 6.2 s after the server restarts. The ESP8266 takes 5.8 s (median of 3) and 1.1 s. Setup, board CPU and memory, and the raw reports are in [Benchmarks](docs/benchmarks.md).

With the server stopped for 5 minutes, a loop on the ESP32 kept running. Its seconds counter missed none of 326 counts, and every 50 ms scan finished on time. The board was back online 3.4 s after the server returned. A button wired to an output on the board reacts within about 80 ms (10 ms sampling, 20 ms debounce and a 50 ms scan; calculated, not timed on the board), with or without the network. Events raised during an outage are not kept: the board holds the first 8 and drops the rest. On the ESP8266 the same loop missed none of 373 counts through a 5 minute outage: its scheduler runs at every yield, including inside blocking TLS calls. Reconnecting there took 2.9 s and 41 s in two runs, because reconnects back off up to 60 s.

Firmware size and memory, for the standard MQTT build and the range across all five builds per board:

| Board | Flash used | Static RAM | Image | Free heap when connected |
|---|---|---|---|---|
| ESP32 DevKit | 56.3% (54.5 to 56.6%) | 34.2% (33.5 to 35.5%) | 1.11 MB (1.08 to 1.12 MB) | 118 KB (117 to 127 KB over the four builds run) |
| ESP8266 NodeMCU | 52.7% (51.3 to 53.5%) | 80.4% (79.0 to 83.2%) | 554 KB (540 to 563 KB) | 13.8 KB (MQTT, with a TLS session) |

Per-build sizes and heap figures are in [Benchmarks](docs/benchmarks.md#firmware-size).

## How it's built

Machiot is written with AI coding assistants, and the maintainer reviews every change against the [engineering standards](docs/engineering-standards.md). Every pull request runs unit tests, integration tests against a real PostgreSQL, firmware builds with flash and RAM size gates, and a 30-device load test. A nightly job runs 10,000 simulated devices for 10 minutes. Each firmware release candidate is tested on real boards against a [hardware checklist](docs/testing.md), and release images are signed. See [Testing](docs/testing.md).

## Repository layout

| Path | What |
|---|---|
| [`server/`](server) | `machiotd` server, `machiotsim` simulator, `machiotsign` OTA signer |
| [`web/`](web) | React dashboard, embedded in the server binary |
| [`firmware/`](firmware) | `IotCore` library and board firmware (PlatformIO) |
| [`spec/`](spec) | Protocol specification and test vectors |
| [`loopfmt/`](loopfmt) | Device logic ("loops") format and C++ generator |
| [`profiles/`](profiles) | Board profiles shared by server and firmware |
| [`fwbuild/`](fwbuild) | Firmware build service |
| [`deploy/`](deploy) · [`grafana/`](grafana) | Production Compose stack and dashboards |
| [`docs/`](docs) | Documentation and decision records |

## Documentation

| | |
|---|---|
| [Getting started](docs/getting-started.md) | Install, flash a board, switch an LED |
| [Architecture](docs/architecture.md) | System overview and design principles |
| [Protocol](docs/protocol.md) | Device ↔ server protocol (normative) |
| [Security](docs/security.md) | Threat model and controls |
| [Roadmap](docs/roadmap.md) | v1 and v2 scope |
| [Server configuration](docs/server/configuration.md) · [Deployment](docs/server/deployment.md) · [Installers](docs/server/installers.md) · [API](docs/server/api.md) · [MCP](docs/server/mcp.md) | Running the server |
| [Frontend](docs/frontend.md) | Dashboard |
| [I²C](docs/i2c.md) | Wiring, the I²C tab, adding a chip driver |
| [Firmware coding standard](docs/firmware/coding-standard.md) · [Size and performance](docs/firmware/size-and-performance.md) · [Task manager](docs/firmware/task-manager.md) · [Porting a board](docs/firmware/porting-a-board.md) · [Deviations](docs/firmware/deviations.md) | Firmware |
| [Adding a transport](docs/extending/adding-a-transport.md) | Extending |
| [Running from source](docs/development.md) · [Testing](docs/testing.md) · [Benchmarks](docs/benchmarks.md) · [Engineering standards](docs/engineering-standards.md) | Development, test strategy and review rules |
| [Decision records](docs/adr/) | Why things are the way they are |

## Editions

- **Community:** open source (this repository), self-hosted.
- **Enterprise:** multi-tenant, with enterprise features. See [editions](docs/editions.md).

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; every commit needs a DCO sign-off (`git commit -s`). To report a vulnerability, see [SECURITY.md](SECURITY.md); don't open a public issue.

## Licence

Machiot is licensed under AGPL-3.0-only ([LICENSE](LICENSE)). The firmware (`firmware/`), the protocol spec and vectors (`spec/`) and the loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](docs/adr/0023-license-agpl-apache.md).
