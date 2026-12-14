# REST API

Everything is under `/api/v1` and speaks JSON. The organisation is always the caller's own; IDs from another organisation answer `404 not_found`, exactly like IDs that do not exist.

AI agents can use the same API through MCP ([MCP](mcp.md)).

## Calling the API

- **Browser:** sign in with `POST /api/v1/auth/login`. The session cookie authenticates; every request other than `GET` must also send the `X-CSRF-Token` header from the sign-in reply.
- **Scripts:** create an API token (`POST /api/v1/tokens`) and send `Authorization: Bearer <token>`. No CSRF header is needed. The token's scopes and its user's role both apply.
- Request bodies are exactly one JSON object with `Content-Type: application/json`; unknown fields are refused.
- Each token, and each signed-in user, may make `limits.api_requests_per_min` requests a minute (default 600).

## Errors

Every error is `{"code": "...", "message": "...", "details": null}`.

| Status | Code | When |
|---|---|---|
| 400 | `invalid_request` | Malformed body, unknown field, missing `board` |
| 400 | `invalid_loop` | A loop graph or param request the server cannot use, such as a missing param `value` |
| 400 | `invalid_command` | Unknown command name, bad arguments or TTL; `message` names what is wrong |
| 400 | `invalid_email` | Email is not a valid address |
| 400 | `invalid_role` | Role is not `owner`, `admin`, `operator` or `viewer` |
| 400 | `weak_password` | Password is outside the 12 to 1,024 byte limit |
| 400 | `too_many_devices` | `/api/v1/live` with more than 32 `device` parameters |
| 400 | `invalid_totp` | The two-factor code is wrong |
| 400 | `too_many_envelopes` | An HTTP poll sent more than `max_batch` envelopes |
| 400 | `invalid_wait` | An HTTP poll `wait` that is not whole seconds in range |
| 400 | `invalid_max` | An HTTP poll `max` that is not a whole number from 1 to 64 |
| 401 | `unauthenticated` | No or expired session or token |
| 401 | `invalid_token` | A device presented a provisioning token that is unknown, used or expired |
| 401 | `unauthorized` | A device's credentials are invalid (HTTP transport) |
| 403 | `forbidden` | User's role is too low, or a user-management rule (the message says which) |
| 403 | `insufficient_scope` | Token lacks the scope the endpoint needs |
| 403 | `csrf_failed` | Cookie session write without the `X-CSRF-Token` header |
| 403 | `totp_setup_required` | `auth.require_2fa` is on and your sign-in has no two-factor set up yet; set it up first |
| 404 | `not_found` | No such device, command, user or token in your organisation, or no such path |
| 405 | `method_not_allowed` | The path does not take that method |
| 409 | `email_taken` | The email is already in use |
| 409 | `owner_exists` | Adding a second owner; transfer ownership with `PATCH` instead |
| 409 | `addr_taken` | An I²C device is already attached at that address |
| 409 | `version_conflict` | A panel save on a stale `version`; `details.version` is the current one |
| 409 | `totp_conflict` | Two-factor is already on, or setup has not started |
| 409 | `hello_required` | An HTTP device session sent traffic before a hello |
| 409 | `session_closed` | The HTTP device session has ended; `message` says why |
| 413 | `body_too_large` | Body over the endpoint's limit |
| 415 | `unsupported_media_type` | Body not `application/json` |
| 422 | `invalid_panel` | A panel name, icon, order or document the server cannot use; `details.errors` lists `{widget, message}` |
| 422 | `unknown_board` | Board not in the board registry |
| 422 | `invalid_bus` | I²C bus pins or speed not offered by the board, a missing `sda`, `scl` or `hz`, a bus pin with a desired mode other than `input`, or (DELETE) the saved loop uses the bus; `message` names it |
| 422 | `device_mismatch` | A valid command the device cannot run: an `i2c.*` command with the bus off or on a board without one, a pin command on a bus pin, an `i2c.xfer` over the board's `max_xfer`, or a command envelope over its `max_envelope` |
| 422 | `invalid_device` | I²C device address outside 8 to 119, a driver other than `ssd1306`, `hd44780`, `ads1115`, `ds3231` or `at24c32`, or a board without an I²C bus; `message` names it |
| 422 | `invalid_text` | Too many lines, or a line too long: over 8 lines of 21 characters on an SSD1306, over 4 lines of 20 characters on an HD44780; `message` says which |
| 422 | `board_mismatch` | A device provisioning with a board other than the token's |
| 429 | `rate_limited` | Over the request limit; see `Retry-After` |
| 500 | `internal` | Server fault |
| 503 | `unavailable` | The server is shutting down or cannot take the request now |

## Devices

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices` | Viewer, `devices:read` | `200 {"devices": [Device]}`, oldest first, revoked included |
| `GET /api/v1/devices/{id}` | Viewer, `devices:read` | `200 Device` |
| `POST /api/v1/provisioning-tokens` `{"board", "name"}` | Admin, `devices:write` | `201 {"token", "expires_at"}`. The token is shown once; put it in the device's setup page |
| `GET /api/v1/device-setup` | Admin, `devices:write` | `200 {"server_url", "ca"}`: what the USB flasher gives a device. `ca` is `server.tls.device_ca_file` as base64 DER, or empty for the firmware's built-in CA |
| `GET /api/v1/wifi-networks` | Admin, `devices:write` | `200 {"networks": [...]}`: Wi-Fi names this computer sees (`netsh` on Windows, `nmcli` on Linux), offered in the USB flasher's Wi-Fi name field. Desktop mode only (`server.local_addr` set); otherwise, or when the scan fails, empty |
| `GET /api/v1/firmware-images/{board}` | Admin, `devices:write` | The board's full flash image (offset 0). When deploys work (fwbuild and a build key), fwbuild builds the standard recipe accepting the build key, so the device takes deploys; cached per version in `ota.storage_dir/factory`, and the first build takes minutes. Otherwise the latest `firmware/v*` release, downloaded from GitHub once and cached there; offline, the newest cached one. `X-Firmware-Version` names it. `502 firmware_unavailable` when neither works or the build fails |
| `PATCH /api/v1/devices/{id}` | Admin, `devices:write` | `{"name"}`, trimmed, 1 to 100 bytes, no control characters → `200 Device`; 400 `invalid_request` |
| `DELETE /api/v1/devices/{id}` | Admin, `devices:write` | `204`. The device is disconnected and can never connect again |

`Device`: `{"id", "name", "board", "fw_version", "status", "online", "last_seen", "created_at", "caps"}`. `caps` lists the features from the device's hello. `status` is `active` or `revoked`; `last_seen` is `null` until the first connection.

## Pins and commands

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices/{id}/pins` | Viewer, `devices:read` | `200 {"pins": [Pin]}` |
| `POST /api/v1/devices/{id}/commands` `{"name", "args", "ttl_seconds"}` | Operator, `commands:write` | `201 Command` with `status: "pending"` |
| `GET /api/v1/devices/{id}/commands` | Viewer, `devices:read` | `200 {commands: Command[]}`, the newest 50, newest first; 404 `not_found` |
| `GET /api/v1/commands/{id}` | Viewer, `devices:read` | `200 Command` |

`Pin`: `{"pin", "mode", "value", "fail_safe", "reported_mode", "reported_value", "pending", "updated_at"}`. `mode`, `value` and `fail_safe` are what you asked for; `reported_*` is what the device last said; `pending` is true while they differ.
While the I²C bus is on, its two pins are always in the list, with `"reserved": "I2C bus"`. Other pins have no `reserved` key.

`pin.write` and `pwm.set` reach the device, but they change the stored desired value only when the pin is already in `output` or `pwm` mode. Send `pin.mode` first.

A device whose build was made without a feature answers a command that needs it with 409 `feature_absent`. A loop build, for one, has no `gpio`, so `pin.write`, `pin.mode` and `pwm.set` get 409 until a build with the pins is deployed (see [Loops](#loops) and [Deploys](#deploys)).

`Command`: `{"id", "device_id", "name", "args", "status", "reason", "result", "exp", "created_by", "created_at", "acked_at", "attempts"}`. `status` moves from `pending` to `ok`, `rejected`, `error` or `expired`. `created_by` is `token:<id>`, `user:<id>` or `cli`. Command names and their `args` are in [the protocol](../protocol.md#4-commands) §4; `ttl_seconds` defaults to `commands.default_ttl` and may not exceed `commands.max_ttl`. `i2c.*` commands default to 10 s and may not exceed 10 s.

Example:

    curl -H "Authorization: Bearer $MACHIOT_TOKEN" -H 'Content-Type: application/json' \
      -d '{"name":"pin.mode","args":{"p":2,"m":"output"}}' \
      https://iot.example.com/api/v1/devices/01J.../commands
    curl -H "Authorization: Bearer $MACHIOT_TOKEN" -H 'Content-Type: application/json' \
      -d '{"name":"pin.write","args":{"p":2,"v":1}}' \
      https://iot.example.com/api/v1/devices/01J.../commands

## I²C bus

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices/{id}/i2c` | Viewer, `devices:read` | `200 Bus` |
| `PUT /api/v1/devices/{id}/i2c` `{"sda", "scl", "hz"}` | Operator, `commands:write` | `200 Bus`; 422 `invalid_bus` |
| `DELETE /api/v1/devices/{id}/i2c` | Operator, `commands:write` | `200 Bus`; 422 `invalid_bus` |

`Bus`: `{"desired", "reported", "pending", "updated_at"}`, each left out when empty; `{}` for a device that never had a bus. `desired` and `reported` are `{"sda", "scl", "hz"}`; `reported` may add `err` when the device could not start the bus. The board profile lists the pin pairs and speeds it allows.

A change closes the device's connection, and the device gets the new bus when it reconnects, within a few seconds. While it reconnects, its outputs go to their fail-safe values. A bus turned off keeps `reported` until the device next reports its state, so it shows `pending` until then. A desired `input` mode on a bus pin is cleared; any other desired mode must be changed to `input` first. While the bus is on, pin commands on its pins answer 422 `device_mismatch`. Bus changes are in the audit log as `i2c_bus_set` and `i2c_bus_off`.

`i2c.scan` and `i2c.xfer` are sent like any command (see [the protocol](../protocol.md#4-commands) §4) and need the bus on.

## I²C devices

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices/{id}/i2c/devices` | Viewer, `devices:read` | `200 {"devices": [I2CDevice]}`, by address |
| `POST /api/v1/devices/{id}/i2c/devices` `{"addr", "driver"}` | Operator, `commands:write` | `201 I2CDevice`; 422 `invalid_device`; 409 `addr_taken` |
| `DELETE /api/v1/devices/{id}/i2c/devices/{addr}` | Operator, `commands:write` | `204`; 404 when nothing is attached there |
| `PATCH /api/v1/devices/{id}/i2c/devices/{addr}` `{"stream_ms", "range"}` | Operator, `commands:write` | `200 I2CDevice`; 409 `bus_off`; 422 `invalid_stream`, `not_streamable` or `job_limit` |
| `POST /api/v1/devices/{id}/i2c/devices/{addr}/text` `{"lines": [string]}` | Operator, `commands:write` | `201 {"commands": [Command]}`; 422 `invalid_text` or `device_mismatch` |

`I2CDevice`: `{"addr", "driver", "inited", "stream_ms", "range", "created_at"}`. `addr` is the 7-bit address in decimal (an SSD1306 is usually 60, 0x3C). The `driver` is `ssd1306` (a 128×64 OLED), `hd44780` (a character LCD), `ads1115` (an ADC), `ds3231` (a clock) or `at24c32` (an EEPROM); [I²C](../i2c.md) describes each. `inited` is true once the display has acked its power-on sequence. It turns false whenever the device reconnects, because a reconnect may follow a power cycle.

Attaching needs a board with an I²C bus, but not a bus that is on. Detaching, or turning the bus off, leaves the display as it is. Attach and detach are in the audit log as `i2c_device_attached` and `i2c_device_detached`.

`PATCH` sets an ADS1115's stream. `stream_ms` is the sample period, 100–60000, or `null` to stop. `range` is the PGA code 0–5, for a full scale of 6.144, 4.096, 2.048, 1.024, 0.512 or 0.256 V; the default is 1. A field left out keeps its value. Turning a stream on needs the bus on (409 `bus_off`). A display gives 422 `not_streamable`, a bad value 422 `invalid_stream`, and streams that would break the board's job limits (protocol §3.2) 422 `job_limit`. Turning the bus off, or detaching the chip, stops its stream. The board then sends the four channels, which are stored as telemetry `ads1115.0x48.a0` … `a3` in volts (0x48 is the address in hex). A failed read raises an `i2c_read` alert. Changes are in the audit log as `i2c_stream_set`.

`text` works on an `ssd1306` and an `hd44780`; any other driver is 422 `invalid_text`. On an SSD1306 it draws up to 8 lines of up to 21 characters in a 5×7 font, line 1 at the top. On an HD44780 it writes up to 4 lines of up to 20 characters, and the optional `"backlight"` (a boolean, default `true`) turns the backlight on or off. Characters outside printable ASCII draw as `?`. An empty or missing `lines` clears the display. The frame is sent as `i2c.xfer` commands, so the bus must be on (422 `device_mismatch` otherwise). An SSD1306 frame is one command on the ESP32 and two on the ESP8266, whose envelope limit is smaller; an HD44780 text is one command. While `inited` is false, each command starts with the display's power-on sequence. If a later command cannot be created, the earlier ones stay queued and the error is returned.

## Loops

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices/{id}/loop` | Viewer, `devices:read` | `200 Loop`; 404 when the device has none |
| `PUT /api/v1/devices/{id}/loop` (the graph, see [loop.md](../loop.md)) | Operator, `commands:write` | `200 Loop`; 422 `compile_failed` with `details.errors: [{node, reason, msg}]`, where `node` is the graph id |
| `PUT /api/v1/devices/{id}/loop?dry_run=1` (the graph) | Operator, `commands:write` | `200 {"source_id", "bytes", "warnings"?}`; compiles only and stores nothing |
| `POST /api/v1/devices/{id}/loop/run` | Operator, `commands:write` | `200 Loop`; stores `run` and sends `loop.run` |
| `POST /api/v1/devices/{id}/loop/stop` | Operator, `commands:write` | `200 Loop`; stores `run` false and sends `loop.stop` |
| `PUT /api/v1/devices/{id}/loop/params/{name}` `{"value"}` | Operator, `commands:write` | `200 Loop`; 404 for an unknown name, 400 outside its `min`..`max` |
| `PUT /api/v1/devices/{id}/loop/inputs/{pin}` `{"value": n or null}` | Operator, `commands:write` | `202`; 404 for a pin the loop does not read, 400 out of range; `null` releases (`loop.force`) |
| `DELETE /api/v1/devices/{id}/loop` | Operator, `commands:write` | `204`; drops the stored loop and sends `loop.stop`, unless the device's build has no loop feature |
The loop run, stop and param routes, like the commands, answer 409 `feature_absent` when the device's build was made without the loop feature. Its hello `caps` say which features it has.

`Loop`: `{"device_id", "graph", "run", "params", "slots", "source_id", "firmware_id", "reported_id", "reported_state", "reported_r", "updated_by", "updated_at", "warnings"?}`. `run` is what you asked for (a first save leaves it true); `reported_*` is what the device last said. `params` lists each PARAM node as `{"name", "value", "default", "min", "max"}` in PARAM order. A deploy keeps a value when a PARAM of the same name is still in range, and otherwise takes the new default.

## Deploys

| Method and path | Role and scope | Reply |
|---|---|---|
| `POST /api/v1/devices/{id}/deploys` `{"recipe", "loop"?}` | Operator, `ota:write` | `202 Deploy`; builds and flashes the device; 400 `invalid_recipe`, 409 `deploy_running`, `dev_version` or `no_loop`, 422 `compile_failed`, 503 `deploys_off` |
| `GET /api/v1/devices/{id}/deploy` | Viewer, `devices:read` | `200 Deploy`, the device's latest; 404 when it has none |

`Deploy`: `{"id", "device_id", "recipe", "loop", "version", "stage", "log_tail", "error"?, "created_by", "created_at", "updated_at"}`. `stage` moves through `queued`, `building`, `signing`, `flashing`, `verifying` to `done`, or ends at `failed` with `error`. A deploy that is still unfinished 60 minutes after it was created fails with `error` `timeout`, and a rollout it started is cancelled. Only one deploy per device runs at a time.

## Panels

Org-shared pages of widgets. See [Panels](../panels.md) for the widget rules.

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/panels` | Viewer, `devices:read` | `200 {"panels": [PanelSummary]}` in sidebar order |
| `POST /api/v1/panels` `{"name", "icon"}` | Operator, `devices:write` | `201 Panel`, empty; sends a `panel` `upsert` event |
| `PUT /api/v1/panels/order` `{"ids": [...]}` | Operator, `devices:write` | `204`. `ids` must list every panel once, else `422 invalid_panel` |
| `GET /api/v1/panels/{id}` | Viewer, `devices:read` | `200 Panel` |
| `PUT /api/v1/panels/{id}` `{"name", "icon", "doc", "version", "force"}` | Operator, `devices:write` | `200 Panel` with the new `version`. The body is at most 256 KiB |
| `DELETE /api/v1/panels/{id}` | Operator, `devices:write` | `204` |
| `GET /api/v1/panels/{id}/sharing` | Admin, `devices:write` | `200 {"link", "token", "has_password", "display", "controls", "cap"}` |
| `PUT /api/v1/panels/{id}/sharing` `{"link", "password"?, "display", "controls"}` | Admin, `devices:write` | `200` sharing. Leave out `password` to keep it; `""` removes it. `422 invalid_sharing` when the cap forbids a level, a password level has no password, or the password is not 12 to 1024 characters. Recorded as `panel_sharing_set` |
| `POST /api/v1/panels/{id}/sharing/regenerate` | Admin, `devices:write` | `200` sharing with a new `token`; `422 invalid_sharing` while the link is off. Recorded as `panel_link_regenerated` |
| `GET /api/v1/public/panels/{token}` | none | `200 {"name", "locked", "widgets": [PublicWidget]}`; `404 link_gone` "This link no longer works" |
| `POST /api/v1/public/panels/{token}/unlock` `{"password"}` | none | `204` with an HttpOnly, SameSite=Strict cookie (Secure unless `server.dev_mode`) scoped to the link, valid 12 hours. `401 wrong_password`; `429 too_many_attempts` with `Retry-After` after 10 attempts per link and IP; `422 no_password` |
| `GET /api/v1/public/panels/{token}/live` | none | WebSocket. Text frames `{"values": {"<ref>": {"v", "online"}}}`; the first and one every 30 s hold every ref. Closes `1008` when the link, its sharing, the visitor's unlock or the widgets change. `429 too_many_connections` past 5 open sockets per IP |
| `GET /api/v1/public/panels/{token}/widgets/{wid}/series` | none | `200 {"series": [{"ref", "points"}]}` over the chart's own range |
| `POST /api/v1/public/panels/{token}/widgets/{wid}/act` `{"value"?, "release"?}` | none | `200 {"failed": [{"ref", "message"}]}`; `404 not_found` for a widget that is not an allowed control; `422 invalid_value`; `429 rate_limited`. Commands are created by `panel:<id>/public` |

`Panel`: `{"id", "name", "icon", "position", "doc", "version", "updated_by", "updated_at", "public", "public_controls"}`. `PanelSummary` is the same without `doc`, `version`, `updated_by` and `updated_at`. `doc` is `{"widgets": [{"id", "type", "title", "layout": {"x", "y", "w", "h"}, "targets", "options"}]}`.

A save sends the `version` you loaded. If another save came first, the reply is `409 version_conflict` with `details.version` set to the current version, unless `force` is true. The name is 1 to 64 characters. A bad document is `422 invalid_panel` with `details.errors: [{"widget", "message"}]`: an unknown type, a layout off the 12-column grid or under the minimum size, a wrong target count or source, more than 100 widgets, or a device that is not in your organisation. Unknown panel: `404 not_found`. Each save, delete and reorder sends a `panel` live event.

## Telemetry

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/devices/{id}/telemetry?key=…&from=…&to=…&step=…` | Viewer, `telemetry:read` | `200 {"series": [{"key", "points"}], "truncated"}` |
| `GET /api/v1/devices/{id}/telemetry/keys` | Viewer, `telemetry:read` | `200 {"keys": [...]}`, sorted. Health values appear as `sys.<name>` |

`key` is 1 to 10 parameters, repeated; each series comes back sorted by key. `from` defaults to one hour ago and `to` (exclusive) to now, both RFC 3339. The range may be at most 31 days; a longer range is `400 invalid_request`. Without `step` the points are raw values. With `step` (whole seconds) each point is one bucket aligned to the Unix epoch: `v` is the average and `min` and `max` are the bucket's extremes. The range divided by `step` may not exceed 10,000 buckets; more is `400 invalid_request`. A reply holds at most 10,000 points; `truncated: true` means more matched, so narrow the range or add a step.

`Point`: `{"ts", "v", "min", "max"}`; `min` and `max` appear only with `step`.

A device stores at most `telemetry.max_keys_per_device` distinct keys; values under further keys are not stored.

## Alerts

| Method and path | Role and scope | Reply |
|---|---|---|
| `GET /api/v1/alerts?device=…&open=true&before=…&limit=…` | Viewer, `devices:read` | `200 {"alerts": [Alert]}`, newest first |
| `POST /api/v1/alerts/{id}/ack` | Operator, `devices:write` | `200 Alert`; `404 not_found` if the organisation has no such alert |

`open=true` lists only unacknowledged alerts. `before` is an alert ID: the next page starts below the last ID of the previous one. `limit` is 1 to 100; without it, or outside that range, you get 100. `open` other than `true` or `false`, or a `limit` that is not a number, is `400 invalid_request`. The first acknowledgement is kept; repeating it changes nothing.

`Alert`: `{"id", "device_id", "kind", "subject", "value", "message", "created_at", "acked_at", "acked_by"}`. `subject` (the task name) appears only for `task_overrun`; `acked_at` and `acked_by` only once acknowledged.

The server raises an alert from a device's `stats` report when:

- a task overruns its time budget 5 or more times in one window (`task_overrun`; `subject` is the task). At most the first 16 tasks of a report count;
- the lowest free heap is under 10% of the board's RAM (`low_memory`);
- the watchdog near-miss or assertion counter rises (`watchdog`, `assertion`). A reboot resets the counter, which is not an increase.

While an alert is open, the same condition raises no other alert.

## Firmware

| Method and path | Role and scope | Reply |
|---|---|---|
| `POST /api/v1/firmware?board=…&version=…` | Admin, `ota:write` | `201 Firmware` |
| `GET /api/v1/firmware?board=…` | Viewer, `devices:read` | `200 {"firmware": [Firmware]}`, newest first |
| `GET /api/v1/firmware/{id}` | Viewer, `devices:read` | `200 Firmware`; `404 not_found` if the organisation has no such image |

The upload body is the raw image, at most 4 MiB. The `X-Signature` header is the base64 (standard) DER ECDSA P-256 signature over the image's SHA-256. The signing is described in [the OTA guide](../firmware/ota.md).

Upload errors:

| Error | Status, code |
|---|---|
| no `ota.public_key_file` configured | `409 ota_disabled` |
| `X-Signature` not base64, or the signature does not verify | `422 bad_signature` |
| image larger than 4 MiB | `413 body_too_large` |
| empty image, unknown board or board without OTA, bad version | `400 invalid_request` |
| the board already has that version | `409 already_exists` |

`Firmware`: `{"id", "board", "version", "sha256", "signature", "size", "created_at", "recipe"?}`. `recipe` is present only on images built by the server. `sha256` is hex; `signature` is base64. The signature covers the image bytes only, not `board` or `version`.

## OTA rollouts

| Method and path | Role and scope | Reply |
|---|---|---|
| `POST /api/v1/rollouts` | Operator, `ota:write` | `201 Rollout`. Body `{"firmware_id", "devices"}`; without `devices`, every active device of the image's board. `409 no_devices` when every device already runs the version or has an update in progress |
| `GET /api/v1/rollouts` | Viewer, `devices:read` | `200 {"rollouts": [Rollout]}`, newest first, at most 100 |
| `GET /api/v1/rollouts/{id}` | Viewer, `devices:read` | `200 Rollout`; `jobs` counts jobs per status |
| `GET /api/v1/rollouts/{id}/jobs` | Viewer, `devices:read` | `200 {"jobs": [OtaJob]}`, one per device, oldest first |
| `POST /api/v1/rollouts/{id}/cancel` | Operator, `ota:write` | `200 Rollout`. Cancels queued jobs; sent jobs finish |

Unknown image or rollout: `404 not_found`. Bad body or a device that is not an active device on the image's board: `400 invalid_request`.

At most `ota.max_concurrent` devices of an organisation update at once; the rest wait as `queued`, and only online devices start. A job ends as `succeeded` (the device said hello on the new version), `rolled_back` (it came back on its old version with `reset: "ota"`), `failed` (the device refused `ota.start`, the command expired, or no check-in within 10 minutes plus `ota.rollback_window`) or `cancelled`. A rollout is `done` when no job is queued or sent. Failures do not stop a rollout; cancel it.

`Rollout`: `{"id", "firmware_id", "board", "version", "status", "created_by", "created_at", "finished_at", "jobs"}`. `status` is `running`, `done` or `cancelled`.
`OtaJob`: `{"id", "rollout_id", "device_id", "status", "from_version", "command_id", "reason", "started_at", "finished_at"}`.

## Live events

`GET /api/v1/live` upgrades to a WebSocket (Viewer, `devices:read`; cookie or token). The server sends one JSON text message per event of your organisation and reads nothing. Browsers must connect from the dashboard's own origin; other origins get `403`.

| `type` | `data` | When | Dashboard does |
|---|---|---|---|
| `presence` | `{"online": true\|false}` | A device completes its hello, or its connection ends | updates the device's `online` |
| `pins` | none | A device reports state, or a pin command is created, acked or expires | refetches `GET /api/v1/devices/{id}/pins` |
| `command` | `{"id", "status", "reason"}` | A command is created (`pending`), acked (`ok`, `rejected`, `error`) or expires (`expired`) | updates the command; clears or rolls back the pending badge |
| `telemetry` | `{"ts", "values"}` | A device sends a telem message | appends to the device's charts |
| `alert` | an `Alert` (see Alerts) | An alert is raised, or acknowledged | adds the alert, or marks it acknowledged |
| `ota` | an `OtaJob` | A job is sent or ends | updates the rollout's row |
| `loop` | `{"id", "state", "r"}`, or none for a param change | A device reports its loop state, or a param is set | updates the loop's state; refetches the loop |
| `deploy` | `{"id", "stage", "version", "error"}` | A deploy changes stage | updates the deploy's row |
| `device` | none | A device is renamed | refetches the device and the fleet list |
| `panel` | `{"id", "op"}`, `op` is `upsert`, `delete` or `order` | A panel is saved, deleted or reordered | refetches the panel and the sidebar list |
| `stats` | like `telemetry` | A device sends a task and memory report | updates the device's stats; followers only |

Telemetry is bulky, so only a socket opened with `?device=<id>` receives it, and only for that device: `GET /api/v1/live?device=<id>` needs `telemetry:read` too, and answers `403` `insufficient_scope` without it. Plain sockets never get telemetry. `device` may be repeated, up to 32 times (a panel follows each device with a telemetry target); more is `400 too_many_devices`. `stats` events (a device's task and memory report) are followers-only too: as built, only a socket opened with `?device=<id>` receives them, and they need `telemetry:read` like telemetry.

Every event also has `device_id`. Events are not stored or replayed: after a reconnect, refetch what you show.

Close codes: `1001` with reason `server shutting down` means the server is restarting, so reconnect later. `1013` means you fell 64 events behind, so reconnect and refetch. `1008` with reason `unauthorised` means the session ended, the token was revoked or lost `devices:read`; credentials are re-checked every 30 s. `1008` can also mean rate-limited: each re-check spends your API budget, like any request. The server pings every 30 s.

Example: `websocat -H "Authorization: Bearer $MACHIOT_TOKEN" wss://iot.example.com/api/v1/live`

## Users

Owners and admins only, and only with a browser session: API tokens cannot manage users.

| Method and path | Reply |
|---|---|
| `GET /api/v1/users` | `200 {"users": [User]}`, oldest first |
| `POST /api/v1/users` `{"email", "password", "role"}` | `201 User` |
| `PATCH /api/v1/users/{id}` `{"role"}` | `200 User` |
| `DELETE /api/v1/users/{id}` | `204`; the user's sessions and API tokens stop working at once |

`User`: `{"id", "org_id", "email", "role", "totp_enabled", "created_at"}`. Rules: you cannot change or delete yourself; the owner cannot be changed or deleted; setting someone's role to `owner` transfers ownership, which only the owner can do, and makes the old owner an admin.

## Sessions and health

| Method and path | Reply |
|---|---|
| `POST /api/v1/auth/login` | Signs in; sets the session cookie |
| `GET /api/v1/setup/owner` | `200 {"needed"}`: whether no user exists yet. Desktop mode on `localhost:8444` only, otherwise `404` |
| `POST /api/v1/setup/owner` | Creates the first user as owner and signs it in, like login. `409 owner_exists` once a user exists. Same restriction |
| `GET /api/v1/desktop/status` | `200 {"ready", "tasks": [{"id", "label", "done", "total", "state", "error"}]}`: the downloads and installs in progress; `total` 0 means unknown. Same restriction |
| `GET /api/v1/updates` | Admin, browser session only. `200 UpdateStatus`: current version, latest GitHub release and download state |
| `PATCH /api/v1/updates` `{"auto_download"}` | Admin, browser session only. `200 UpdateStatus`: toggles automatic downloads; `409 updates_off` while `updates.enabled` is false |
| `POST /api/v1/updates/check` | Admin, browser session only. `200 UpdateStatus`: checks GitHub releases immediately; `409 updates_off` while `updates.enabled` is false |
| `POST /api/v1/updates/download` | Admin, browser session only. `202 UpdateStatus` (or `200` if cached): downloads the release asset (refused unless it has a published SHA-256); `409 updates_off` while `updates.enabled` is false |
| `POST /api/v1/updates/install` | Admin, browser session on `localhost:8444` only. `200 {"launched", "restarting", "path", "command"?}`: runs the downloaded installer |
| `POST /api/v1/auth/logout` | `204`; ends the session |
| `GET /api/v1/auth/me` | `200`, the current session and user |
| `GET /api/v1/security-events?before=…&limit=…` | Admin, browser session only. `200 {"events": [...], "next"}`; `limit` is 1 to 100 |
| `GET /healthz` | `200 ok` when the database answers, otherwise `503`. No sign-in |

`/grafana/*` proxies to `grafana.url` for signed-in users and answers `404` when that key is empty.

## Two-factor and API tokens

These routes need a browser session. Setup, token creation, disabling 2FA and the password change re-check the caller's password, so a stolen session cookie cannot enroll 2FA, mint a token or change the password.

| Method and path | Reply |
|---|---|
| `POST /api/v1/auth/2fa/setup` `{"password"}` | `200 {"secret", "otpauth_url"}`; 2FA is not on until `POST /api/v1/auth/2fa/enable` |
| `POST /api/v1/auth/2fa/enable` `{"code"}` | `204`; turns 2FA on after a valid code from the authenticator |
| `POST /api/v1/auth/2fa/disable` `{"password", "code"}` | `204`; turns 2FA off |
| `GET /api/v1/tokens` | `200 {"tokens": [...]}` (browser session only; no password) |
| `DELETE /api/v1/tokens/{id}` | `204`; revokes the token (browser session only; no password) |
| `POST /api/v1/tokens` `{"name", "scopes", "expires_in_days", "password"}` | `201 {"token", "secret"}` |
| `POST /api/v1/auth/password` `{"current", "code", "new"}` | `204` and a new session cookie; signs out your other sessions, keeps API tokens; `code` is required while 2FA is on; 400 `weak_password`; 401 `totp_required` or `invalid_credentials`; 429 `rate_limited` (its own limit, the same size as sign-in's) |

A wrong or missing `password` is `401 invalid_credentials` and spends the account's wrong-code budget; once that budget is empty these routes answer `429 rate_limited`.

## OpenAPI

`GET /api/v1/openapi.json` (no sign-in needed) is the OpenAPI 3.1 document of every route on this page. The server's tests fail if it and the router disagree.
