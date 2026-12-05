# Architecture

Machiot orchestrates microcontroller devices from a web dashboard. It has two parts:

1. **Hostable part**: a Go server (`server/`) with an embedded React dashboard (`web/`).
2. **Device part**: firmware and library (`firmware/`) for the ESP32 DevKit and ESP8266 NodeMCU.

## System overview

```mermaid
flowchart LR
  subgraph dev["Device: ESP32 / ESP8266"]
    direction TB
    app["App: pins, telemetry, OTA, tasks"]
    core["Core: envelope, codec, dispatch"]
    dtr["Transport: mqtt | ws | http"]
    hal["HAL: per-board GPIO, ADC, PWM, OTA"]
    app ~~~ core ~~~ dtr ~~~ hal
  end

  subgraph srv["Server: machiotd, one Go binary"]
    direction TB
    subgraph adapters["Transport adapters (Fx modules)"]
      mqtt["mqtt<br/>embedded mochi-mqtt broker"]
      ws["ws<br/>coder/websocket on chi"]
      hp["httppoll<br/>polling + long-poll"]
    end
    gw["Device gateway"]
    dom["Domain services<br/>devices, pins, telemetry, commands, ota"]
    store["Store"]
    api["REST + live API (chi)"]
    mqtt & ws & hp -- "one internal Message type" --> gw
    gw <--> dom
    dom --> store
    api <--> dom
  end

  dtr <-- "MQTT" --> mqtt
  dtr <-- "WebSocket" --> ws
  dtr <-- "HTTP" --> hp
  store --> pg[("PostgreSQL")]
  api <-- "REST + WebSocket" --> ui["React dashboard"]
```

## Design principles: CUPID

| Property | Meaning in this project |
|---|---|
| **Composable** | Every transport, domain and edition feature is a self-contained unit: an Fx module on the server, a library on the firmware. Units are composed at build or wiring time. |
| **Unix philosophy** | Small packages that each do one thing. Plain SQL with no ORM. One internal message type. |
| **Predictable** | A desired-vs-reported state model. Bounded loops and fixed memory on devices. An explicit command lifecycle with expiry. |
| **Idiomatic** | Plain `net/http` through chi, standard Go and Arduino conventions, and no framework types leaking across boundaries. |
| **Domain-based** | Code is organised by domain (`devices`, `pins`, `commands`, `telemetry`, `ota`, `users`, `orgs`), the same way on server and frontend. |

## Key properties

- **One message contract, many transports.** Each transport adapter converts wire traffic to and from one internal `Message` ([protocol](protocol.md)). Domain code never knows which transport a device uses. Adding a transport means adding one adapter on each side ([guide](extending/adding-a-transport.md)).
- **Transport-agnostic by design.** A future gateway for boards without networking (serial, RS485, CAN) is just another transport.
- **Desired vs reported state.** The server stores what each device *should* be; devices report what they *are*. On reconnect the two are reconciled.
- **Tenant-aware core.** Every row carries `org_id`. The Community edition runs with one default org, and the SaaS edition runs many ([editions](editions.md)).
- **The dashboard uses only the public API.** REST plus one live WebSocket, with no private endpoints.
- **Single source of truth for hardware.** Board profiles in `profiles/` are embedded by the server and compiled into the firmware, so both sides enforce the same pin-safety rules.
- **Single source of truth for the protocol.** Conformance vectors in `spec/vectors/` are run by both the server and firmware test suites.

## Repository layout

```
go.mod           One Go module for the whole repository, so the server can embed profiles/ and web/
server/          Go server (see server/ docs)
web/             React dashboard
firmware/        PlatformIO project: libraries, HALs, stock firmware
profiles/        Board profiles (JSON), shared by server and firmware
spec/vectors/    Protocol conformance vectors, shared by server and firmware
docs/            This documentation
```

## Server

The server is one Go binary composed with **Uber Fx**. Each domain and transport package exports an `fx.Module`:

```
server/
  cmd/machiotd/              Community edition composition
  internal/
    msg/                 Envelope, Codec interface, JSON codec, type registry
    transport/
      mqtt/              Embedded mochi-mqtt broker
      ws/                Device WebSocket adapter
      httppoll/          HTTP polling + long-poll adapter
    gateway/             Message ⇄ domain routing; sessions and presence
    devices/             Registry, provisioning, revocation, board profiles
    pins/                Desired/reported state, reconciliation, pin safety
    commands/            Queue, retry until ack or expiry, dedupe
    telemetry/           Ingest, partitioned storage, queries
    ota/                 Firmware upload, signature verification, rollouts
    users/               Users, sessions, 2FA, API tokens, RBAC
    orgs/                Organisations
    api/                 REST handlers for devices, pins, commands (server/api.md); chi router + dashboard live WebSocket
    live/                In-process hub of org events for the live socket
    mcp/                 MCP endpoint (/mcp): tools dispatched to the REST routes
    store/               pgx pool, migrations, org-scoped query helpers
    config/              Viper → typed Config
    ...                  Also alerts, audit, deploys, loops, i2c, fwbuild, sim, loadtest and others
```

### Message flow: dashboard toggles a pin

1. The dashboard calls `POST /api/v1/devices/{id}/commands` with `pin.write`.
2. `commands` validates the request against the board profile (`pins`), stores the new desired value and queues a command with an expiry.
3. `gateway` finds the device's live session and hands the command to that session's transport adapter, which encodes and sends it.
4. The device executes the command, then sends `ack` and an `event`.
5. The adapter decodes them into `Message`s, and `gateway` routes them to `commands` (ack) and `pins` (reported value).
6. The service that stored the change publishes it to `live.Hub`, and the `api` live socket pushes it to every dashboard tab in the org.

```mermaid
sequenceDiagram
  participant UI as Dashboard
  participant API as api
  participant C as commands / pins
  participant GW as gateway + adapter
  participant D as Device
  UI->>API: POST /api/v1/devices/{id}/commands (pin.write)
  API->>C: validate against board profile
  C->>C: store desired value, queue command with expiry
  C->>GW: hand to the device's live session
  GW->>D: cmd
  D->>D: execute
  D->>GW: ack, event
  GW->>C: ack to commands, reported value to pins
  C-->>API: publish to live.Hub
  API-->>UI: live socket push to every tab in the org
```

If the device is offline, the command waits in Postgres until the device reconnects or the command expires.

### Technology

| Area | Choice |
|---|---|
| Router | chi |
| Composition / DI | Uber Fx |
| Configuration | Viper ([configuration](server/configuration.md)) |
| MQTT broker | mochi-mqtt, embedded |
| Database | PostgreSQL: pgx with hand-written SQL, goose migrations |
| WebSocket | coder/websocket |
| Observability | slog, Prometheus `/metrics` |

## Frontend

React + TypeScript + Vite, shadcn/ui, TanStack Query and TanStack Router. The API client is generated from the server's OpenAPI spec. The build is embedded in the server binary. See [frontend](frontend.md).

## Firmware

PlatformIO with the Arduino framework on every board, written in a restricted C++ subset that follows the JPL "Power of 10" rules ([coding standard](firmware/coding-standard.md)). It is layered:

```
App        stock firmware or the user's sketch
Core       envelope, codec, dispatcher, dedupe, reconcile, scheduler   (no hardware dependency)
Transport  mqtt | ws | http                                            (selected at compile time)
HAL        per-board GPIO, ADC, PWM, storage, network, OTA
```

A new board needs only a HAL and a profile ([porting a board](firmware/porting-a-board.md)). A cooperative scheduler runs all work and feeds the [task manager](firmware/task-manager.md).

## Related documents

- [Protocol](protocol.md) · [Security](security.md) · [Editions](editions.md) · [Roadmap](roadmap.md)
- [Testing](testing.md) · [Deployment](server/deployment.md) · [ADRs](adr/)
