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
- **Three transports.** MQTT, WebSocket and HTTP polling, with one protocol over all of them ([spec](docs/protocol.md)).
- **Simulator.** `machiotsim` acts as one device or a fleet of thousands, for development, load and chaos tests.
- **Operations.** Prometheus metrics, Grafana dashboards, an audit log, roles and 2FA.

```mermaid
flowchart LR
  dev["ESP32 / ESP8266<br/>(IotCore)"] <-- "MQTT · WebSocket · HTTP" --> srv["machiotd"]
  srv --> db[("PostgreSQL")]
  srv --> out["dashboard · REST API · /metrics"]
```

## Screenshots

A simulated ESP32 DevKitC (`machiotsim`) connected to a local server:

| | |
|---|---|
| ![The fleet: each device's presence, board, firmware and when it was last seen](docs/img/devices.png) | ![Live pin grid with the board's pinout](docs/img/pins.png) |
| **Devices.** The fleet, live. | **Pins.** Live state of every pin, on the board's pinout. |
| ![Loop editor: a digital input wired to a digital output, ready to build and deploy](docs/img/loop.png) | ![Add device: flash a board over USB and set its Wi-Fi in one go](docs/img/add-device.png) |
| **Loop.** Wire inputs to outputs, then build and deploy over the air. | **Add device.** Flash over USB from the browser and set the Wi-Fi. |

## Install

**Docker image** (`linux/amd64`, `linux/arm64`):

```sh
docker pull ghcr.io/machiot/machiotd:0.1.0
```

**Installers** for desktop mode, the easiest start: the Windows setup `.exe`, the macOS `.pkg`, and Linux `.deb` and `.rpm` packages are on the [releases page](https://github.com/machiot/machiot/releases/latest). Install, then start **Machiot** from the Start menu, Applications or your app menu. The browser opens, shows the one-time downloads with progress bars, and asks you to create your account. See [Installers](docs/server/installers.md).

**Binaries** for Linux, macOS and Windows are on the [releases page](https://github.com/machiot/machiot/releases/latest).

**Production:** [`deploy/compose.yaml`](deploy/compose.yaml) runs `machiotd` with PostgreSQL and TLS. See [Deployment](docs/server/deployment.md) and [Configuration](docs/server/configuration.md).

**Desktop (no Docker, no database setup):** `machiotd --desktop serve` runs its own private PostgreSQL. The first start downloads PostgreSQL 16 into `<user config dir>/machiot` (change it with `--data-dir`), and data and the database password stay there. The browser shows its progress, then asks you to create the owner account (or add it from a second terminal with `machiotd --desktop user add --email you@example.com --role owner`). The dashboard opens in your browser at http://localhost:8444 (`--no-browser` to skip).

In desktop mode, devices connect over TLS to this computer's LAN address (`https://<LAN IP>:8443`, MQTTS on 8883). machiotd makes its own certificate authority in `<data dir>/tls`. To set up a board, use **Add device → Flash over USB** in Chrome or Edge. It builds the firmware on this computer (see below), or, while the builder is not available, downloads the latest firmware release (once; it is then cached). It then flashes the board, gives it the Wi-Fi details, the server address and the CA, and adds it. Allow machiotd through the firewall when your OS asks. Give this computer a fixed LAN address (a DHCP reservation in your router): if the address changes, boards set up earlier can no longer reach it.

Loop deploys and the Firmware tab build firmware. In desktop mode, machiotd runs the firmware builder itself. On the first start it installs, in the background and with progress bars in the dashboard: a private Python (when the computer has no Python 3.9 or newer), PlatformIO into `<data dir>/fwbuild`, and the ESP toolchains (about 1 GB). That takes several minutes once. The builder signs with its own build key in `<data dir>/fwbuild`. Boards flashed over USB from the dashboard accept it; boards flashed with a release image do not, so flash those over USB once. Deploys need a release build of machiotd, not a `dev` one.

**Firmware:** each [firmware release](https://github.com/machiot/machiot/releases?q=firmware) has signed images for every board. To build your own firmware on the library, see [Porting a board](docs/firmware/porting-a-board.md).

## Quick start (from source)

Requires Go 1.26 and Docker.

```sh
docker compose -f docker-compose.dev.yml up -d
export MACHIOT_DB_URL='postgres://machiotd:machiotd@localhost:5432/machiotd?sslmode=disable'
export MACHIOT_SERVER_PUBLIC_URL='http://localhost:8443'
export MACHIOT_SERVER_DEV_MODE=true     # dev mode for every machiotd command below (or pass --dev to each)
# run these three exports in every terminal below

go run ./server/cmd/machiotd serve       # terminal 1: HTTP on :8443, plaintext MQTT on 127.0.0.1:1883

go run ./server/cmd/machiotd device add --board esp32-devkit --name lab-1   # terminal 2: prints a token
go run ./server/cmd/machiotsim --token <token>   # provisions, saves ./machiotsim.json, connects, prints the device ID

go run ./server/cmd/machiotd cmd send <device-id> pin.mode '{"p":2,"m":"output"}'   # terminal 3
go run ./server/cmd/machiotd cmd send <device-id> pin.write '{"p":2,"v":1}'
# command 01J... queued (expires ...)
# ack: ok result {"v":1}
# pin 2: output 1 (reported)
```

Add `--transport ws` or `--transport http` to connect over WebSocket or HTTP polling instead of MQTT.

Restart `machiotsim` without `--token` and it reconnects as the same device from `machiotsim.json` (keep that file private: it holds the device secret). Ctrl+C stops any command; `serve` shuts down gracefully. Without `machiotsim`, a device can provision by hand with `curl -s -X POST http://localhost:8443/v1/device/provision -d '{"token":"<token>","board":"esp32-devkit","fw":"1.0.0"}'`.

Create the owner account, then sign in to the dashboard at http://localhost:8443:

```sh
go run ./server/cmd/machiotd user add --email you@example.com --role owner   # asks for a password (12+ characters)
# user 01J... added: you@example.com (owner)
```

In a script, pipe the password instead: `printf '%s\n' "$PW" | machiotd user add --email you@example.com --role owner`.

The same login works from the REST API:

```sh
curl -s -c cookies.txt -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"<password>"}' http://localhost:8443/api/v1/auth/login
curl -s -b cookies.txt http://localhost:8443/api/v1/auth/me
```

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
| [Architecture](docs/architecture.md) | System overview and design principles |
| [Protocol](docs/protocol.md) | Device ↔ server protocol (normative) |
| [Security](docs/security.md) | Threat model and controls |
| [Roadmap](docs/roadmap.md) | v1 and v2 scope |
| [Server configuration](docs/server/configuration.md) · [Deployment](docs/server/deployment.md) · [Installers](docs/server/installers.md) · [API](docs/server/api.md) | Running the server |
| [Frontend](docs/frontend.md) | Dashboard |
| [I²C](docs/i2c.md) | Wiring, the I²C tab, adding a chip driver |
| [Firmware coding standard](docs/firmware/coding-standard.md) · [Size and performance](docs/firmware/size-and-performance.md) · [Task manager](docs/firmware/task-manager.md) · [Porting a board](docs/firmware/porting-a-board.md) · [Deviations](docs/firmware/deviations.md) | Firmware |
| [Adding a transport](docs/extending/adding-a-transport.md) | Extending |
| [Testing](docs/testing.md) | Test strategy |
| [Decision records](docs/adr/) | Why things are the way they are |

## Editions

- **Community:** open source (this repository), self-hosted.
- **Enterprise:** multi-tenant, with enterprise features. See [editions](docs/editions.md).

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; every commit needs a DCO sign-off (`git commit -s`). To report a vulnerability, see [SECURITY.md](SECURITY.md); don't open a public issue.

## Licence

Machiot is licensed under AGPL-3.0-only ([LICENSE](LICENSE)). The firmware (`firmware/`), the protocol spec and vectors (`spec/`) and the loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](docs/adr/0023-license-agpl-apache.md).
