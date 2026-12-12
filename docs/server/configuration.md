# Server Configuration

The server (`machiotd`) is configured with **Viper**. Sources, in increasing precedence:

1. Built-in defaults
2. Config file: `machiot.yaml` in the working directory, `/etc/machiotd/`, or the path given by `--config`
3. Environment variables: prefix `MACHIOT_`, with dots replaced by underscores (`db.url` → `MACHIOT_DB_URL`)
4. Command-line flags

Configuration is loaded once at startup into a typed `Config` struct and provided to all modules through Fx. Modules never read Viper directly. Invalid configuration stops the server at startup with a message naming the key.

**Secrets** (database URL with password, TLS keys) must come from environment variables or files, never from a committed config file. Keys ending in `_file` read their value from the named file, which works with Docker and Kubernetes secrets.

`machiotd config print` lists the keys the running version knows.

## Commands

| Command | Purpose |
|---|---|
| `machiotd serve` | Run the server |
| `machiotd migrate up` / `down` | Apply or roll back database migrations (`serve` applies pending migrations automatically unless `db.auto_migrate: false`) |
| `machiotd config print` | Print the merged configuration with secrets redacted |
| `machiotd config validate` | Validate configuration and exit |
| `machiotd device add --board <id> [--name <n>]` | Issue a one-time provisioning token |
| `machiotd device list` / `machiotd device revoke <id>` | List devices / revoke a device |
| `machiotd cmd send <device-id> <command> [args-json] [--ttl <d>] [--wait 10s]` | Send a command (`pin.read`, `pin.write`, `pin.mode`, `pwm.set`, `config.set`, `reboot`, `ping`, `i2c.scan`, `i2c.xfer`) and print the ack and, for a pin, its reported state. `--ttl` defaults to `commands.default_ttl`. Exits 1 on a non-`ok` ack or no ack within `--wait`; `--wait 0` only queues it |
| `machiotd user add --email <e> [--role viewer]` | Add a user to the default organisation (`owner`, `admin`, `operator` or `viewer`). On a terminal it asks for the password twice without echo; otherwise it reads the first line of stdin. There is no `--password` flag, so the password never lands in shell history |
| `machiotd user reset-2fa --email <e>` | Turns 2FA off for that user in the default organisation and records `totp_disabled`. Prints `2FA reset for user <id> (<email>); they sign in with their password and can set it up again`; exit 1 for an unknown email |
| `machiotd update check` / `download` / `install` | Check GitHub releases for a newer `machiotd`, download the platform installer/archive, or launch it (`--yes` skips the confirmation prompt) |
| `machiotd --version` | Print the version |

`machiotd serve` shuts down gracefully on Ctrl+C or SIGTERM. `machiotd cmd send` stops waiting on Ctrl+C; the command stays queued until its expiry.

## Keys

### Server

| Key | Default | Description |
|---|---|---|
| `server.addr` | `:8443` | HTTPS listen address (dashboard, REST, device WebSocket and HTTP polling) |
| `server.public_url` | — (required) | External URL, used in provisioning responses and links. Devices download OTA images from `<public_url>/v1/device/firmware/<id>`, so it must be reachable from the devices. |
| `server.tls.cert_file` | — | TLS certificate (PEM). Required unless `dev_mode`; set both TLS files or neither |
| `server.tls.key_file` | — | TLS private key (PEM). Required unless `dev_mode`; set both TLS files or neither |
| `server.tls.device_ca_file` | — | A private CA (PEM) that the dashboard's USB flasher gives devices, for a certificate the firmware's built-in CA does not cover. `--desktop` sets it |
| `server.local_addr` | — | Extra plaintext listener for a browser on this machine; loopback only (`127.0.0.1:8444`). The USB flasher needs a secure origin, and `http://localhost` is one. `--desktop` sets it |
| `server.trusted_proxies` | — | Reverse proxies (IPs or CIDRs, comma-separated in `MACHIOT_SERVER_TRUSTED_PROXIES`) whose `X-Forwarded-For` names the client for rate limits and lockouts. Empty: the TCP peer is the client |
| `server.dev_mode` | `false` | Allow plaintext and relaxed cookies. Never use in production; the dashboard shows a warning banner |
| `server.shutdown_timeout` | `30s` | Time to drain connections on shutdown |

### Database

| Key | Default | Description |
|---|---|---|
| `db.url` | — (required) | PostgreSQL connection URL |
| `db.url_file` | — | Read `db.url` from a file |
| `db.max_conns` | `20` | Connection pool size |
| `db.auto_migrate` | `true` | Apply pending migrations at startup |

### Transports

| Key | Default | Description |
|---|---|---|
| `transport.mqtt.enabled` | `true` | Run the embedded MQTT broker with `machiotd serve`. It needs a listener (see below) |
| `transport.mqtt.addr` | `:8883` | MQTTS listen address; opened only when `server.tls` is set |
| `transport.mqtt.plain_addr` | — (`127.0.0.1:1883` in `dev_mode` when no listener is set) | Plaintext MQTT address; only allowed with `dev_mode` |
| `transport.mqtt.keepalive_max` | `120s` | Maximum keep-alive a client may request; larger values and 0 are refused |
| `transport.ws.enabled` | `true` | Device WebSocket at `GET /v1/device/ws` on the HTTP listener (`wss://` with `server.tls`, `ws://` only in `dev_mode`). The server pings every 30 s, a fixed interval with no setting; a device that sends no pong within two intervals of a ping (about 90 s) is dropped. Failed device authentications count against `limits.login_attempts_per_min` per IP |
| `transport.httppoll.enabled` | `true` | HTTP polling at `POST /v1/device/messages` and `GET /v1/device/commands` on the HTTP listener. Failed device authentications count against `limits.login_attempts_per_min` per IP. |
| `transport.httppoll.max_wait` | `60s` | Longest long-poll a device may ask for (`?wait=`, whole seconds); 1s–60s |
| `transport.httppoll.max_batch` | `16` | Most envelopes per uplink request; 1–16 |

**MQTT listeners.** The broker opens MQTTS on `transport.mqtt.addr` when `server.tls` is set, and plaintext MQTT on `transport.mqtt.plain_addr` when that is set (only in `dev_mode`). With `transport.mqtt.enabled: true` (the default), at least one must be configured:

- Outside `dev_mode`, `machiotd serve` refuses to start without a listener (`no listener`). Configuration validation already requires `server.tls` there, so in practice the TLS listener is always present; set `transport.mqtt.enabled: false` to run without MQTT.
- In `dev_mode`, if neither `server.tls` nor `plain_addr` is set, `plain_addr` defaults to `127.0.0.1:1883` (loopback only) and the server logs a warning, so `machiotd serve --dev` accepts devices and `machiotsim` on the same machine without further keys. `machiotd config print` shows the configured value, not this default. Set `plain_addr` explicitly (for example `:1883`) to accept devices from the network.

### Devices and commands

| Key | Default | Description |
|---|---|---|
| `devices.provisioning_token_ttl` | `15m` | Provisioning token lifetime |
| `devices.offline_after` | `90s` | An HTTP-polling device with no request (and no long-poll waiting) for this long is marked offline; at least 3s. MQTT and WebSocket use their connection state instead. |
| `commands.default_ttl` | `30s` | Default `exp` for commands that don't set one |
| `commands.max_ttl` | `24h` | Maximum allowed `exp` |

### Telemetry

| Key | Default | Description |
|---|---|---|
| `telemetry.retention` | `90d` | Drop telemetry partitions older than this |
| `telemetry.max_keys_per_device` | `256` | Limit on distinct telemetry keys per device |

Durations take Go units (`s`, `m`, `h`) or whole days (`90d`). Telemetry is kept for at least `telemetry.retention` and at most one month more, because whole monthly partitions are dropped. Deleting a device does not delete its telemetry: those rows have no foreign key to devices and stay until retention drops them.

### OTA

| Key | Default | Description |
|---|---|---|
| `ota.public_key_file` | — | ECDSA P-256 public key (PEM) used to validate uploaded images. Required to enable OTA |
| `ota.build_key_file` | — | machiotd's ECDSA P-256 private key (PKCS #8 PEM) for images it builds and flashes (deploys). Empty: deploys answer 503 `deploys_off`. Needs `fwbuild.url` too. `--desktop` creates one in `<data dir>/fwbuild` |
| `ota.rollback_window` | `120s` | Time a device has to check in after an update. The server fails a job that has not checked in on the new image within 10 minutes plus this window. |
| `ota.storage_dir` | `./data/firmware` | Where uploaded images are stored |
| `ota.max_concurrent` | `50` | Maximum devices updating at once per organisation |

`ota.public_key_file` is read at start-up; an unreadable file or a key that is not ECDSA P-256 stops the server. Create the key pair with `machiotsign keygen` ([OTA](../firmware/ota.md)).

Create the build key with `machiotsign keygen -out ota-build`. `ota-build.pem` goes to `ota.build_key_file`. Copy `ota-build.pub.pem` to `firmware/certs/ota.build.pub.pem` before you USB-flash a device, so its image accepts deploys: an image only accepts keys it was built with ([OTA](../firmware/ota.md)).

### Grafana

| Key | Default | Description |
|---|---|---|
| `grafana.url` | — | Where machiotd reaches Grafana (e.g. `http://grafana:3000`). Empty: `/grafana/` answers 404 and the Charts tab is hidden. |

### Firmware builds

| Key | Default | Description |
|---|---|---|
| `fwbuild.url` | — | Where machiotd reaches the fwbuild service (e.g. `http://fwbuild:8080`). Empty: loop deploys are off. `--desktop serve` runs fwbuild itself on loopback when Python 3.9+ is installed (PlatformIO in `<data dir>/fwbuild`), unless this is set |
| `fwbuild.token_file` | — | File holding the token fwbuild expects. Required when `fwbuild.url` is set. `--desktop` creates it |

machiotd and fwbuild must come from the same release. machiotd compares the two versions before each build and refuses to build while they differ; at start it logs a warning if they differ or fwbuild is unreachable.


### Auth

| Key | Default | Description |
|---|---|---|
| `auth.session_ttl` | `12h` | Session lifetime from sign-in. Sessions are not extended by use |
| `auth.require_2fa` | `false` | Users without 2FA get sessions marked `totp_setup_required`; the API refuses those sessions with `403 totp_setup_required` until the user sets up 2FA |

### Limits

| Key | Default | Description |
|---|---|---|
| `limits.device_msgs_per_sec` | `20` | Per-device uplink rate limit, applied by the gateway to each connection on every transport; messages over it are dropped (one warning per burst). Must be at least 1; the limit cannot be disabled, so set a high value instead |
| `limits.device_burst` | `40` | Burst allowance for the same limit; must be at least 1 |
| `limits.max_envelope_bytes` | `4096` | Maximum envelope size; may only be lowered |
| `limits.api_requests_per_min` | `600` | REST limit per API token, and per signed-in user across their browser sessions: this many at once, then this many a minute. Over it: `429 rate_limited` with `Retry-After`. Sign-in, 2FA and token management are limited by `login_attempts_per_min` only |
| `limits.login_attempts_per_min` | `10` | Per-IP limit on sign-in and device provisioning attempts, and on failed API tokens: this many at once, then this many a minute. Over it: `429 rate_limited` with `Retry-After` |

### Panels

| Key | Default | Description |
|---|---|---|
| `panels.public_sharing` | `off` | Caps public panel links ([Panels](../panels.md#sharing)). `off`: no public links. `view`: links may show display widgets, and control widgets can only be Hidden. `full`: no cap. Settings the cap does not allow are refused, and existing ones are served as Hidden |

### MCP

| Key | Default | Description |
|---|---|---|
| `mcp.enabled` | `true` | Serves the MCP endpoint `POST /mcp` for AI agents ([MCP](mcp.md)). It takes API tokens only, with the same roles, scopes and rate limit as the REST API |

### Updates

| Key | Default | Description |
|---|---|---|
| `updates.enabled` | `false` (`true` in `--desktop`) | Check GitHub releases (`v*`) on startup and periodically for newer `machiotd` installers |
| `updates.auto_download` | `false` (`true` in `--desktop`) | Download new release installers automatically when found; when `false`, the dashboard asks first. Can be toggled in **Settings → Updates** |
| `updates.check_every` | `6h` | Interval between automatic GitHub release checks (minimum `1m`) |
| `updates.dir` | `./data/updates` (`<data dir>/updates` in `--desktop`) | Where downloaded installers and update preferences (`prefs.json`) are stored |

### Observability

| Key | Default | Description |
|---|---|---|
| `log.level` | `info` | `debug`, `info`, `warn`, `error` |
| `log.format` | `json` | `json` or `text` |
| `metrics.enabled` | `true` | Serve Prometheus metrics at `/metrics` on `metrics.addr` |
| `metrics.addr` | `127.0.0.1:9090` | Listener for metrics only; required while enabled. Metrics are never served on the public listener, because they count every organisation's devices. |

## Example

```yaml
# machiot.yaml — no secrets here
server:
  public_url: https://iot.example.com
  tls:
    cert_file: /etc/machiotd/tls/fullchain.pem
    key_file: /etc/machiotd/tls/privkey.pem
transport:
  mqtt:
    addr: ":8883"
telemetry:
  retention: 180d
ota:
  public_key_file: /etc/machiotd/ota-signing.pub.pem
metrics:
  addr: "127.0.0.1:9090"
```

```sh
export MACHIOT_DB_URL_FILE=/run/secrets/machiotd_db_url
machiotd serve
```
