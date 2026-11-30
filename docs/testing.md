# Testing

## Overview

| Layer | Tooling | Runs |
|---|---|---|
| Protocol conformance | `spec/vectors/*.json` | Every PR (server and firmware) |
| Server unit | Go `testing`, table-driven | Every PR |
| Server integration | testcontainers-go + PostgreSQL | Every PR |
| Tenant isolation | Go integration suite | Every PR, blocks merge |
| Fuzzing | Go native fuzzing | Every PR (short), nightly (long) |
| Firmware unit | PlatformIO native env + Unity | Every PR |
| Firmware static analysis | cppcheck, clang-tidy | Every PR, blocks merge |
| Firmware build + size | PlatformIO matrix, size gate | Every PR, blocks merge |
| Frontend unit | Vitest + Testing Library | Every PR |
| End-to-end | Playwright + Docker Compose + `machiotsim` | Every PR |
| Load and chaos | `machiotsim` | Nightly and before releases |
| Hardware-in-the-loop | Per-board checklist | Before each firmware release |
| Supply chain | govulncheck, gosec, npm audit, Dependabot | Every PR and weekly |

## Protocol conformance vectors

`spec/vectors/` holds one JSON file per case ([format](protocol.md#9-conformance-vectors)). The same files are run by:

- the Go test suite, against the server's message handling,
- the firmware native tests, against `IotCore` with each board profile.

If both pass, the server and firmware agree on the protocol. Every protocol change must add or update vectors in the same pull request.

Required coverage: every message type (valid and invalid), every command, every rejection reason, expired commands, duplicate command IDs, oversize envelopes and unknown fields.

## Server

- **Unit tests:** table-driven, one `_test.go` per package. Domain modules are tested through their public API.
- **Integration tests:** use a real PostgreSQL started by testcontainers-go. The database is never mocked, because Row-Level Security, partitioning and constraint behaviour must be tested for real.
- **Tenant isolation suite:** creates two organisations, each with an owner, a viewer, a device, a command and an API token, then attacks one from the other. CI runs it as its own step, `tenant isolation`; any success fails the build.
  - `TestTenantTablesHaveRLS` and `TestRLSCrossOrg` (`server/internal/store/rls_test.go`): every table with an `org_id` column (found in the catalog) has the `org_isolation` policy and a SELECT grant to `iotd_rls`, and inside `store.InOrg` another organisation's rows cannot be read, updated, deleted or written. A new tenant table needs a seed row in `seeds`.
  - `TestTenantIsolationHTTP` (`server/internal/app/isolation_test.go`): every `/api/v1` route in the router is called by the other organisation's owner, by cookie and by token, with the first organisation's IDs. ID routes answer 404, no reply mentions the first organisation, and its rows are unchanged. A route without an entry in `isoCases` fails the test, so add the case in the commit that adds the route.
  - `TestTenantIsolationMQTT`: the other organisation's device cannot connect with the first one's ID, subscribe to its topics or publish into them.
  - Run it alone with `go test -race -run 'TestTenantIsolation|TestRLSCrossOrg|TestTenantTablesHaveRLS' ./server/internal/app/ ./server/internal/store/`.
- **Fuzzing:** Go native fuzz targets for the envelope decoder and for each transport's parsing. Seed corpora come from the conformance vectors.

```sh
cd server
go test ./...                                   # unit + integration (needs Docker)
go test ./internal/msg -fuzz=FuzzDecode -fuzztime=60s
```

## Device simulator: `machiotsim`

A Go program that behaves like a real device on any transport, using the same board profiles.

```sh
go run ./server/cmd/machiotsim --token <token>          # first run: provision and save machiotsim.json
go run ./server/cmd/machiotsim                          # later runs: reconnect as the same device
go run ./server/cmd/machiotsim --token <token> --transport http --chaos drop-link,clock-skew  # one device over HTTP, with chaos
MACHIOTSIM_API_TOKEN=iot_... go run ./server/cmd/machiotsim --count 100 --transport mqtt,ws,http  # fleet of 100 across three transports
MACHIOTSIM_API_TOKEN=iot_... go run ./server/cmd/machiotsim --count 10000 --transport mqtt,ws,http \
  --load 10m --rate 50 --metrics http://127.0.0.1:9090/metrics --report load-report.md
```

Fleet mode keeps every device's credentials in `machiotsim-fleet.json` (mode `0600`) and creates missing devices with the API token (Admin, `devices:write`; `--load` also needs `commands:write`). One machine provisioning thousands of devices needs `limits.login_attempts_per_min` and `limits.api_requests_per_min` raised on the server for the run, and `ulimit -n` above twice the device count.

Flags: `--server` (provisioning URL, default `http://localhost:8443`), `--token`, `--board` (default `esp32-devkit`), `--fw` (default `0.0.0-sim`), `--creds` (default `machiotsim.json`), `--count` (default 1; above 1 runs a fleet from `--creds`, default `machiotsim-fleet.json`), `--api-token` (fleet mode; or `MACHIOTSIM_API_TOKEN`, never printed), `--transport` (`mqtt`, `ws` or `http`, a comma-separated list in fleet mode, default `mqtt`), `--url` (default: the endpoint for `--transport` from provisioning), `--chaos` (see below), `--telemetry` (default `0`: never; a duration such as `30s`, each device sends a telem message this often), `--stats` (default `0`: never; a duration such as `30s`, each device sends a task-manager stats report this often), `--ota-rollback N` (default `0`: never; the first N devices download each OTA update, then come back on their old version with `reset` `ota`), `--load` (fleet mode: send ping commands for this long, then write the report and exit), `--rate` (default 20, with `--load`), `--metrics` (with `--load`: the server's `/metrics` URL, for CPU and memory), `--report` (with `--load`: the Markdown report file, default stdout). Each device sends `hello`, then `state` before and after applying the desired state, and acks every command through the reference device model (`server/internal/devicemodel`). A board with the `i2c` cap carries two simulated chips: an SSD1306 at `0x3C` and a BME280 at `0x76` whose chip-ID read returns `0x60`, so with the bus on `i2c.scan` finds `[60, 118]`; they survive reconnects and OTA resets. The end-to-end test `server/internal/cli/e2e_test.go` runs the server, one simulated device and `machiotd cmd send` in one process.

Uses:
- **End-to-end tests:** the Playwright suite drives the dashboard against simulated devices.
- **Load test:** `TestLoad` runs 30 devices on every PR. The nightly workflow runs it with `MACHIOT_LOAD_DEVICES=10000` for 10 minutes and publishes the report (devices connected, command latency percentiles from REST to ack, server CPU and peak memory from `/metrics`). Each device also sends telemetry (every 1 s on PRs, every 30 s nightly); the report adds telemetry values stored per second.
- **Chaos modes** (`--chaos`, comma-separated, each optionally `=value`): `drop-link[=30s]` drops and reopens the link (±50 %), `clock-skew[=10m]` shifts every `ts` (may be negative), `replay` resends an earlier uplink every 10th message, `duplicate` sends every uplink twice, `slow-link[=2s]` delays every uplink, `flood[=100]` adds state messages per second. `TestChaos*` in `server/internal/app` checks that the server dedupes, throttles without disconnecting, redelivers after link loss and keeps its own clock.
- **Demos:** try the platform without hardware.

## Firmware

- **Unit tests:** `IotCore` has no hardware dependency, so it is tested on the host with PlatformIO's native environment and Unity. A fake HAL records pin operations for assertions.
- **Static analysis:** cppcheck and clang-tidy with the rule set from the [coding standard](firmware/coding-standard.md).
- **Build matrix:** every `<board> × <preset>` environment builds with `-Werror`.
- **Size gate:** see [size and performance](firmware/size-and-performance.md).
- **Benchmarks:** codec and dispatcher in the native environment.

```sh
cd firmware
pio test -e native
pio run                       # all environments
scripts/size-report esp8266-standard
```

## Hardware-in-the-loop

Each firmware release candidate runs this checklist on every supported board, flashed with the candidate's release image, against a staging server running the matching server release candidate:

- [ ] Provisioning: captive portal, token exchange, credentials persisted across reboot
- [ ] Connects on each transport the board supports; TLS with CA pinning
- [ ] Reconnects after server restart and after network loss, with backoff
- [ ] Outputs go to fail-safe on link loss and on boot; desired state restored after handshake
- [ ] Each pin mode on a sample of pins; reserved and input-only pins rejected
- [ ] ADC reading and threshold events; PWM duty and frequency
- [ ] Input debounce and event rate limit
- [ ] `config.set` within and outside bounds
- [ ] Task manager metrics present and plausible
- [ ] OTA success, OTA with a bad signature (rejected), OTA with a bad image (rolled back) — ESP only in v1
- [ ] Watchdog reset is reported in `hello.reset`
- [ ] Loop (both boards): deploy a loop and switch to loop mode. It survives a reboot, and it runs with the WiFi access point switched off from power-up (outputs follow inputs within a scan). It reconnects when the access point returns, and `hello.loop` reports the same id.
- [ ] Loop (ESP8266): power-cycle the board with the WiFi access point off and check that the stored loop runs (outputs follow inputs), then switch the access point on and check that it reconnects.
- [ ] Loop: a 64-node loop runs for 10 minutes without a `budget` fault. Record the `loop` row's `maxUs` from `stats` in `size-and-performance.md` ("Loop scan").
- [ ] Loop: holding the factory-reset button at boot clears the credentials and the stored loop. After provisioning again, `hello.loop` reports none.
- [ ] Loop (ESP8266): connected heap with a loop running stays at or above 6144 bytes (`mem.min`), on all three transports.
- [ ] 24-hour soak: no heap decline (`mem.min` stable), no reconnect storms

### Per board

Run these on top of the list above. "Env" is the PlatformIO environment, and its release image is `iot-firmware-<version>-<env>.bin`.

Six envs, on the ESP32 DevKit and ESP8266 NodeMCU:

**ESP32 DevKit** (`esp32-standard`, `esp32-standard-ws`, `esp32-standard-http`) and **ESP8266 NodeMCU** (`esp8266-standard`, `esp8266-standard-ws`, `esp8266-standard-http`):
- [ ] Flash the release `.bin` over USB. Hello `fw` is exactly the candidate's version.
- [ ] Upload the same image with its `.sig` under that version (`POST /api/v1/firmware?board=&version=`), and run one OTA job to it from the previous release: success.
- [ ] With the server's `ota.rollback_window: 120s`, start an OTA job and block the device's link (firewall the server) before it confirms: the device rolls back and reports the old `fw`, and the job ends as rolled back.
- [ ] An image with a broken `.sig` is refused.
- [ ] Each of the three transports: provision, connect, toggle a pin, reconnect after a server restart.

**I²C** (both boards, an SSD1306 module at 0x3C on 3.3 V: ESP32 on GPIO21/22, NodeMCU on D2/D1):
- [ ] Enable the bus on the I2C tab: pending clears, and the Pins tab shows both bus pins as "I2C bus".
- [ ] Scan shows `0x3C` (SSD1306). With the module unplugged, it says "No device answered: check wiring, power and pull-ups."
- [ ] Attach as SSD1306, type a line, Show: the text appears and matches the preview.
- [ ] Console to `3C`: write `00AE` turns the display off, `00AF` turns it on.
- [ ] Disable the bus: the Pins tab frees both pins, and a pin command on one of them works.

**Server, once per run:**
- [ ] The staging stack is `deploy/compose.yaml` with the candidate image; `deploy/smoke.sh <image> <version>` prints `PASS`.
- [ ] Dashboard: sign in with 2FA, provision a board with the wizard, toggle a pin, read the Commands tab, change a password.
- [ ] Back up and restore staging as `docs/server/deployment.md` describes; devices reconnect.

### Recording a run

Open an issue titled `HIL <version>`, paste this section and the list above into it, and tick each box per board. Note the board revision and anything unexpected. A failed box blocks the release: fix it, tag the next `-rc.N`, and run the failed board's list again. An automated hardware rig is planned for later.

## Frontend

- **Unit and component tests:** Vitest with Testing Library, focusing on the pin controls, the desired/reported pending state, and role-based visibility.
- **End-to-end:** Playwright against Docker Compose with `machiotsim` devices. Covers login with 2FA, provisioning, toggling pins, rejected commands, telemetry and task manager views, and OTA rollout against simulated devices.
- **Generated font:** `go test ./server/internal/i2c/ssd1306/ -run TestWebFont` fails when `web/src/features/i2c/font.ts` differs from `ssd1306.Glyph`. Regenerate it with `-update-web-font` after a font change.

## Coverage

Coverage is reported for `server/internal/msg`, `gateway`, `commands`, `pins` and firmware `IotCore`. It is watched for drops but is not a target in itself; the conformance vectors and isolation suite matter more.
