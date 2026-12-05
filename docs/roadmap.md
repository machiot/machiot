# Roadmap

## v1

**Device capabilities**
- Digital I/O: read inputs, set outputs, pull-up and pull-down
- Analog input (ADC)
- PWM output
- I²C bus (ESP32, ESP8266): scan, raw transfers, SSD1306 and HD44780 text displays, ADS1115 streaming, DS3231 clock and AT24C32 EEPROM cards
- Event push for pin changes and threshold crossings
- Telemetry and health (RSSI, heap, uptime)
- Remote pin and device configuration without reflashing
- OTA firmware updates: ESP32 and ESP8266
- Device task manager: per-task timing, CPU load, memory, latency; remotely configurable
- On-device loops: a node graph drawn on the dashboard, compiled by the server and run by the device online or offline, with parameters, remote sources across devices and fail-safe outputs ([Loops](loop.md))

**Transports**: MQTT, WebSocket, HTTP polling

**Boards** (natively networked only)
- Ten envs on the ESP32 DevKit and ESP8266 NodeMCU

**Platform**
- Community edition: self-hosted single binary + PostgreSQL, Docker Compose
- Dashboard: fleet, pins, I2C, loops, telemetry, task manager, commands, provisioning, OTA, users and tokens
- MCP server at `/mcp` for AI agents, with a `machiot` agent skill ([MCP](server/mcp.md))
- Device simulator `machiotsim` for testing and demos

## Known limitations of 1.0

- `config.set` is a command with a TTL. If the device stays offline until it expires, the change is lost: send it again. A stored desired configuration, like desired pin state, is planned.
- An oversize command for a device (over its hello `max`) is not refused when it is sent; it stays pending and expires, and the server logs why.
- ESP32 over WebSocket: a server that accepts TCP but stalls the TLS handshake blocks the client until the 30 s watchdog restarts the board. The WebSocket library has no handshake timeout (D-003).
- No confirmation for critical outputs: profiles do not mark pins as critical yet. Reboot and revoke ask for confirmation.
- The dashboard has no device settings page and no organisation settings page. Devices cannot be renamed and their secrets cannot be rotated yet (`machiotd device` only adds, lists and revokes). The 2FA requirement is the `auth.require_2fa` key.
- There is no password reset. Users change their own password; an administrator can only reset 2FA (`machiotd user reset-2fa`).
- The command history shows the newest 50 commands per device.
- Loops: outputs a loop drives show on the dashboard when the device next reports its pins, not on every scan. A fault's reason shows only to a Loop tab that is open when the fault happens. A device rejection of a loop shows while it is among the newest 50 commands.
- No `IotDevice` facade: a sketch implements the HAL interfaces itself (`docs/firmware/porting-a-board.md`). A one-object facade with published per-board HALs is post-1.0.

## v2

- More sensor drivers (SPI, 1-Wire, more I²C chips: DHT22, DS18B20, BME280, …) through a plugin interface
- A public Go package for server extensions (the editions' extension API)
- Server-side automations across devices
- Gateway transport for boards without networking (Arduino Uno/Mega, plain STM32) over serial, RS485 or CAN
- OTA for Arduino and STM32 (needs dual-bank flash or a custom bootloader)
- Optional TimescaleDB for telemetry
- MQTT broker clustering (external broker behind a broker interface, to be added)

## Later

- MCP: OAuth sign-in, a stdio server for clients without remote MCP, and the dashboard's loop examples as a tool
- Fuzz tests for the envelope decoder and the transports' parsing
- End-to-end browser tests (Playwright) against a Compose stack
- Supply-chain scans in CI (govulncheck, gosec, npm audit, Dependabot)
- QUIC transport
- CBOR codec
- Automated hardware-in-the-loop test rig
- Dashboard internationalisation

## Designed for now, built later

These v2 items have extension points in the v1 design so they can be added without breaking v1 devices:

| Item | v1 provision |
|---|---|
| Sensor drivers | Capability list in `hello`; readings already use generic key/value `telem` |
| Gateway transport | Protocol is transport-agnostic; gateway is one more adapter |
| TimescaleDB | Telemetry tables use a Timescale-compatible layout |
| Broker clustering | None yet: the MQTT broker is a concrete type, to be put behind an interface |
| CBOR | Codec interface |
