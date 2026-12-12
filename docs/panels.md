# Panels

## What a panel is

A panel is a page of live widgets and controls that your whole organisation shares. Each widget is bound to one or more targets (a pin, a telemetry key, a device's presence, a loop or a loop param) on any of your devices, so one panel can mix devices. Panels sit in the sidebar under **Panels**; operators and above build and change them, viewers only look. A panel is stored as one document and saved whole.

## Widgets

The registry is `server/internal/panels/widgets.json`; the web app reads the same file. Sizes are columns × rows on a 12-column grid.

| Widget | Kind | Sources | Targets | Default size | Min size |
|---|---|---|---|---|---|
| Value | display | pin, telemetry, param | 1 to 8 | 3×2 | 2×2 |
| LED | display | pin, presence, loop | 1 to 8 | 3×2 | 2×1 |
| Gauge | display | pin, telemetry, param | 1 to 4 | 3×3 | 2×2 |
| Line chart | display | telemetry | 1 to 8 (one series each) | 6×4 | 4×3 |
| Device status | display | presence | 1 to 16 | 4×3 | 3×2 |
| Switch | control | pin | 1 to 16 | 3×2 | 2×2 |
| Button | control | pin, param | 1 to 16 | 3×2 | 2×1 |
| Slider | control | pin, param | 1 to 16 | 4×2 | 3×2 |
| Number input | control | pin, param | 1 to 16 | 3×2 | 2×2 |
| Text | layout | none | 0 | 4×2 | 2×1 |

A panel holds at most 100 widgets and 1000 rows. A widget title is at most 64 characters. Widget ids are 1 to 32 letters, digits, `-` or `_`.

## Targets and sources

A target is a device plus exactly one source.

| Source | Shape | Meaning |
|---|---|---|
| pin | `"pin": 4` | The pin's reported value; for a control, the pin it drives |
| telemetry | `"telemetry": "temp"` | A telemetry key. Device stats are telemetry keys too, such as `sys.net.rssi` |
| presence | `"presence": true` | Online or offline |
| loop | `"loop": true` | The loop's state |
| param | `"param": "fan_speed"` | A loop `PARAM` |

A button target also carries what it sends: `"value": 1`, and `"pwm": true` to send a duty on a PWM pin. No other widget takes `value` or `pwm`.

The server checks that every target device exists in your organisation; the check relies on row-level security, so another organisation's device reads as missing. A revoked device is allowed as a target. A device that is deleted later stays in the panel and shows as unusable.

## Status dot

Every widget has one status dot. With several targets it shows the most severe state, and its popover lists each target's state. Partial states are also written in the widget body, such as "1 device offline" or "2 of 3 confirmed".

| Priority | State | Meaning | Clears when |
|---|---|---|---|
| 1 | Failed | A control's command was rejected or errored; the value rolls back to the reported one | The next send succeeds |
| 2 | Unusable | Device removed, pin in the wrong mode, no `gpio` cap (a loop build) on a pin its loop does not read, or param gone | The cause is fixed |
| 3 | Offline | A target device is disconnected; a control with a pending value says "queued" | The device reconnects |
| 4 | Pending | Sent, and no reported value yet | The device reports the value |
| 5 | Live | Every target online and, for controls, reported equals desired | |

## Controls

- **Desired versus reported.** A control shows the value you set as pending until the device reports it. If the command is rejected, the value rolls back and the dot turns failed. A command to an offline device is queued and applies when the device reconnects. See [Writes: desired vs reported](frontend.md#writes-desired-vs-reported).
- **Sliders and number inputs.** A slider sends once, on release, not while you drag. A number input sends on commit.
- **Button.** A scene: each target gets its own value. With the `momentary` option the button sends its value on press and the opposite on release: 0 for a PWM target, and the inverse (0 or 1) for a digital one or a param target. Momentary and confirm exclude each other, because a confirm dialog's blur would turn a press into a pulse. The release is sent on pointer up, pointer cancel, lost pointer capture, blur and Space or Enter keyup. It is also sent when the widget becomes blocked mid-hold (for example, you enter edit mode) or unmounts. It is sent exactly once per press, and only if the press itself went out. The release skips the confirm dialog, so an output never stays on.
- **Confirm.** A control with the `confirm` option asks before it sends.
- **Viewers** see controls disabled, with "operator role needed". Nothing is sent in edit mode.
- **Loop inputs are pressed, not written.** On a loop build a control may target a pin the loop reads (`DIN`, `AIN`). It sends `loop.force`, so the loop sees the level as if the real button were pressed. A switch holds 1 or 0; a momentary button presses on down and lets go on release. The picker marks these pins "(loop input)".
- **Pin modes are never changed.** A control on a pin in the wrong mode is unusable and says to set the mode on the Pins tab.

## Building

Operators see **Edit** on screens at least `md` wide. In edit mode:

- **Add widget** opens a sheet of the ten types.
- **Settings** on a widget sets its title, targets (a picker for device and source) and options (such as unit, decimals, min, max, step, range, label, momentary and confirm).
- **Drag and resize** on the 12-column grid. The widget menu has **Move** (up, down, left, right) and **Size** (S, M, L, Wide) for the keyboard.
- **Panel settings** rename the panel, change its icon, set its place in the sidebar or delete it.
- **Save** writes the whole panel against the version you loaded.
  - **409 `version_conflict`:** someone saved first. Your draft is kept, and an inline alert offers **Overwrite** (saves with `force`) or **Load theirs**. Load theirs asks first if the draft has changes.
  - **422 `invalid_panel`:** the problems appear under each widget they belong to, and the widget is outlined.
  - A network failure keeps your edits.
- **Unsaved guard.** Leaving edit mode, or the page, with unsaved changes asks "Discard your changes?".

If the panel is deleted while you view it, the page says "This panel was deleted".

## Sharing

An admin can share a panel through a public link, from **Panel settings** in edit mode. Sharing changes apply at once, not on Save, and always to the saved panel.

- **Public link:** on or off. On makes a link `/p/<token>` with 128 random bits. **Regenerate** replaces it, and the old link and every unlocked visitor stop working at once.
- **Password:** optional, at least 12 characters. Changing or removing it signs out every visitor who unlocked.
- **Display widgets** (with text) and **control widgets** each have their own level: **Everyone**, **Password** or **Hidden**. All nine combinations are allowed. Password levels need a password.

Saving with both levels Hidden asks to turn the link off instead. Setting controls to Everyone asks for confirmation and lists the exact targets, such as "Anyone with this link can operate: dev_a pin 4, dev_b PWM 5". A later Save that adds, removes or retargets a control widget, or changes its options, sets controls back to Hidden, so an admin confirms the new targets; moving or retitling one does not.

A visitor needs no account and gets:

- the widgets their level allows, packed with no holes. Hidden widgets, and widgets behind a password they have not entered, are never sent.
- an **Unlock** prompt, but only when something is behind the password. A right password gives a cookie for this link that lasts 12 hours.
- no device ids, device names or firmware. Targets become opaque refs with labels such as `pin 4`. A widget over several devices names them `Device 1`, `Device 2`.
- live values for those refs only, and chart data refreshed every 30 seconds.
- controls that send only that widget's own action:
  - a switch sends 0 or 1;
  - a button sends its scene, and the opposite on release when momentary;
  - a slider or number input sends a value within its range, always as `pwm.set`, so the pin must be in PWM mode.

  As in the app, a pin must already be in the right mode (output for a switch or button). Public controls never change pin modes.

Public actions are rate limited per IP and then per link, and audited as `panel:<id>/public`. The server setting [`panels.public_sharing`](server/configuration.md#panels) caps all of this:

- `off` (the default): no public links.
- `view`: control widgets can only be Hidden.
- `full`: anything is allowed.

Settings the cap does not allow are refused, and existing ones are served as Hidden.

A public panel has a globe badge in the sidebar and header. One with controls set to Everyone also shows **Public controls**. Badges follow what the server's `panels.public_sharing` cap allows: with it `off` no panel shows as public, and with `view` none shows public controls.

### Limits behind a proxy

The limits below are kept in memory by each server process: a restart clears them, and each replica counts on its own. The client IP is the TCP peer address unless `server.trusted_proxies` lists that peer (see [security](security.md#abuse-limits)). Behind a reverse proxy, set it to the proxy's address: otherwise every visitor shares the proxy's IP, one person's 10 wrong passwords lock **everyone** out of that link for 15 minutes, and the per-IP limits below apply to all visitors together. Lockouts end by themselves after 15 minutes.

## API

All under `/api/v1`; see [REST API](server/api.md#panels). Reads need Viewer and `devices:read`; writes need Operator and `devices:write`.

| Method and path | Role, scope | Does |
|---|---|---|
| `GET /panels` | Viewer, `devices:read` | List panels in sidebar order |
| `POST /panels` | Operator, `devices:write` | Create an empty panel |
| `PUT /panels/order` | Operator, `devices:write` | Set the sidebar order |
| `GET /panels/{id}` | Viewer, `devices:read` | One panel with its document |
| `PUT /panels/{id}` | Operator, `devices:write` | Save name, icon and document |
| `DELETE /panels/{id}` | Operator, `devices:write` | Delete a panel |
| `GET /panels/{id}/sharing` | Admin, `devices:write` | The link, whether a password is set, both levels and the server cap |
| `PUT /panels/{id}/sharing` | Admin, `devices:write` | Set link on/off, password and levels |
| `POST /panels/{id}/sharing/regenerate` | Admin, `devices:write` | New token; old link and cookies stop working |
| `GET /public/panels/{token}` | none | The name, `locked`, and the widgets the visitor may see |
| `POST /public/panels/{token}/unlock` | none | Password in, link-scoped cookie out |
| `GET /public/panels/{token}/live` | none | WebSocket of the visitor's values by ref |
| `GET /public/panels/{token}/widgets/{wid}/series` | none | One allowed chart's data |
| `POST /public/panels/{token}/widgets/{wid}/act` | none | Perform one allowed control's action |

Every change sends a `panel` event on `/api/v1/live` to every subscriber of the organisation: `{"id": "...", "op": "upsert" | "delete" | "order"}`. Open panels and the sidebar refetch.

Telemetry is only streamed to a socket that asks for it. A panel with telemetry targets opens the socket with `?device=<id>`, repeated once per such device (the web app's `live/follow.ts`), up to 32, and the socket needs `telemetry:read`. Other targets add nothing: pin values update through the `pins` event, which goes to every subscriber. A change in the followed set reopens the socket.

## Limits

| Limit | Value |
|---|---|
| Widgets per panel | 100 |
| Grid | 12 columns, 1000 rows |
| Save body | 256 KiB |
| Panel name | 1 to 64 characters |
| Followed devices on the live socket | 32 |
| Chart series | 8 |
| Public actions | Per IP 20 at once then 60 a minute, checked first; per link 30 at once then 120 a minute |
| Public page, unlock, live and series | Per IP 100 at once (one panel's widgets) then 60 a minute; at most 5 open live sockets per IP (`429 too_many_connections`) |
| Wrong public passwords | 10 per link and IP, then locked out for 15 minutes. Every attempt is counted before the password is checked |
| Public unlock cookie | 12 hours |
