# Machiot

A toolkit and complete solution for orchestrating IoT devices: control and monitor microcontroller I/O from a web dashboard.

> **Status:** pre-1.0 (v0.x). The web extension registry may change before 1.0, and the Go extension API is not published yet. See the [roadmap](docs/roadmap.md).

## Try it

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

Create the owner account and sign in:

```sh
go run ./server/cmd/machiotd user add --email you@example.com --role owner   # asks for a password (12+ characters)
# user 01J... added: you@example.com (owner)

curl -s -c cookies.txt -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"<password>"}' http://localhost:8443/api/v1/auth/login
# {"user":{...,"role":"owner"},"csrf_token":"...","expires_at":"..."}
curl -s -b cookies.txt http://localhost:8443/api/v1/auth/me
```

In a script, pipe the password instead: `printf '%s\n' "$PW" | machiotd user add --email you@example.com --role owner`.

## What it is

- **Server + dashboard.** A self-hostable Go server with an embedded React dashboard.
- **Firmware.** Ready-made firmware, also usable as a library, that connects devices to the server and exposes:
  - digital I/O, ADC and PWM,
  - event push and telemetry,
  - remote configuration,
  - a device task manager (CPU, cycle time, latency, memory),
  - signed OTA updates.

**Transports:** MQTT, WebSocket and HTTP polling.

**Boards (v1):** ten firmware envs on the ESP32 DevKit and ESP8266 NodeMCU.

## Editions

- **Community:** open source (this repository), self-hosted.
- **Enterprise:** multi-tenant, with enterprise features (Machiot Enterprise, see [editions](docs/editions.md)).

See [editions](docs/editions.md).

## Documentation

| | |
|---|---|
| [Architecture](docs/architecture.md) | System overview and design principles |
| [Protocol](docs/protocol.md) | Device ↔ server protocol (normative) |
| [Security](docs/security.md) | Threat model and controls |
| [Roadmap](docs/roadmap.md) | v1 and v2 scope |
| [Server configuration](docs/server/configuration.md) · [Deployment](docs/server/deployment.md) | Running the server |
| [Frontend](docs/frontend.md) | Dashboard |
| [I²C](docs/i2c.md) | Wiring, the I2C tab, adding a chip driver |
| [Firmware coding standard](docs/firmware/coding-standard.md) · [Size and performance](docs/firmware/size-and-performance.md) · [Task manager](docs/firmware/task-manager.md) · [Porting a board](docs/firmware/porting-a-board.md) · [Deviations](docs/firmware/deviations.md) | Firmware |
| [Adding a transport](docs/extending/adding-a-transport.md) | Extending |
| [Testing](docs/testing.md) | Test strategy |
| [Decision records](docs/adr/) | Why things are the way they are |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Licence

Machiot is licensed under AGPL-3.0-only ([LICENSE](LICENSE)). The firmware (`firmware/`), the protocol spec and vectors (`spec/`) and the loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](docs/adr/0023-license-agpl-apache.md).
