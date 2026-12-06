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

**New to this?** Follow [Getting started](docs/getting-started.md): install Machiot on your computer, flash an ESP32 over USB from the browser and switch an LED from the dashboard. About 15 minutes, no programming and no terminal.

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

## Supported hardware

| Board | Firmware envs |
|---|---|
| ESP32 DevKit | `esp32-minimal`, `esp32-standard`, `esp32-loop` and variants |
| ESP8266 NodeMCU | `esp8266-minimal`, `esp8266-standard`, `esp8266-loop` and variants |

There are ten envs in all; [`firmware/platformio.ini`](firmware/platformio.ini) lists them. To add a board, see [Porting a board](docs/firmware/porting-a-board.md).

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
| [Running from source](docs/development.md) · [Testing](docs/testing.md) | Development and test strategy |
| [Decision records](docs/adr/) | Why things are the way they are |

## Editions

- **Community:** open source (this repository), self-hosted.
- **Enterprise:** multi-tenant, with enterprise features. See [editions](docs/editions.md).

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; every commit needs a DCO sign-off (`git commit -s`). To report a vulnerability, see [SECURITY.md](SECURITY.md); don't open a public issue.

## Licence

Machiot is licensed under AGPL-3.0-only ([LICENSE](LICENSE)). The firmware (`firmware/`), the protocol spec and vectors (`spec/`) and the loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](docs/adr/0023-license-agpl-apache.md).
