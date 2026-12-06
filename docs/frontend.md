# Frontend

The dashboard is a React single-page app in `web/`. Its production build is embedded in the server binary.

## Stack

| Area | Choice |
|---|---|
| Language | TypeScript, `strict` mode |
| Build | Vite |
| UI components | shadcn/ui-style components on Tailwind CSS and Base UI (components copied into the repo and owned) |
| Server state | TanStack Query |
| Routing | TanStack Router (type-safe routes, loaders prefetch queries) |
| Forms | Plain controlled forms |
| Charts | In-house components: `components/LineChart.tsx` and `features/telemetry/Chart.tsx` |
| Node editor | `@xyflow/react` (React Flow) for the Loop tab |
| API client | Generated from the server's OpenAPI spec with `openapi-typescript`; requests through `openapi-fetch` |
| Tests | Vitest + Testing Library |

## Layout

```
web/
  src/
    app/            Router, providers, layout shell, navigation
    api/            Generated client and query hooks, one file per domain
    live/           The single live WebSocket and its cache updates; follow.ts asks it for the telemetry of extra devices
    features/
      auth/         Login page
      devices/      Fleet list, device detail shell
      pins/         Pin grid and controls
      i2c/          Bus, scan, console and the chip cards
      loop/         Loop editor: canvas, inspector, deploy, live values
      deploys/      Firmware builds and flashing
      health/       Vitals, task table, events timeline
      telemetry/    Telemetry chart
      charts/       Grafana charts page
      panels/       Panels: shared pages of widgets and controls, builder with save conflicts ([Panels](panels.md))
      commands/     Command history
      ota/          Firmware upload and rollouts
      provisioning/ Add-device wizard
      users/        Users, roles, API tokens
      settings/     2FA, extension settings panels, security log
    components/     Shared components, LineChart
    components/ui/  shadcn-style components
    extensions.ts   Extension registry
```

Feature folders mirror the server's domain modules.

## Pages

| Route | Page | Roles |
|---|---|---|
| `/login` | Password, then TOTP if enabled. On a first desktop start with no user: "Create your account" | — |
| `/devices` | Fleet: live presence, board, firmware, last seen; search, filters, bulk actions | all |
| `/devices/$id/pins` | Live pin grid with modes, values and controls. Reserved pins greyed out with the reason from the board profile, or "I2C bus" while the bus is on. Read-only on an image without the `gpio` cap (a loop build) | view: all; control: operator+ |
| `/devices/$id/i2c` | Boards with the `i2c` cap. Bus on/off with pins and speed; scan with likely chips and attach; raw transfer console with a history for the visit; a card per attached chip: SSD1306 (8 lines, a 128×64 preview, Show, Clear display), HD44780, ADS1115, DS3231 clock and AT24C32 EEPROM, each with Detach. See [I²C](i2c.md) | view: all; change: operator+ |
| `/devices/$id/loop` | Boards with the `loop` cap. Node editor with palette, inspector and pin picker; Validate, Save and Deploy with problems outlined on their nodes; Stop and Run and status badge; live values while the loop runs; parameters; `REMOTE` source picker. See [Loops](loop.md#user-guide) | view: all; edit, save, deploy, stop and run, params: operator+ |
| `/devices/$id/firmware` | Boards with the `ota` cap. Recipe (board, transport, features, log, build key) and Build and flash, with the stages and the build log; the Loop tab builds its saved loop in the same way. See [OTA](firmware/ota.md#build-key) | view: all; build and flash: operator+ |
| `/devices/$id/health` | Vitals tiles (CPU, free memory, Wi-Fi signal, uptime); task table (avg/max time, overruns highlighted) with period controls within the board's bounds; events timeline with Acknowledge; without Grafana, charts with a time-range picker. `/telemetry` and `/tasks` redirect here | view: all; configure, acknowledge: operator+ |
| `/devices/$id/charts` | Grafana's IoT pins dashboard for the device, framed, with "Open in Grafana". Shown only when the server serves Grafana. See [Telemetry charts](telemetry-charts.md) | all |
| `/devices/$id/commands` | Command history: status, latency, failure reasons | all |
| `/devices/new` | Wizard: choose board → one-time token and QR code → connection instructions → Done returns to the fleet, where the device appears when it connects (presence event) | admin+ |
| `/panels/$id` | A panel: live widgets and controls across devices. Edit (md screens and up) adds, moves and configures widgets, with save conflicts and an unsaved-changes guard. See [Panels](panels.md) | view: all; build and control: operator+ |
| `/p/$token` | A shared panel for visitors, outside the signed-in layout: the allowed widgets, live values by opaque ref, an unlock form when something is behind the password, and "This link no longer works" for a revoked link. See [Panels](panels.md#sharing) | anyone with the link |
| `/ota` | Firmware images (upload a signed image: admin+) and rollouts with progress | view: all; upload: admin+ |
| `/ota/firmware/$id` | One image and the active devices of its board; roll out to all or a selection, with a confirmation | view: all; roll out: operator+ |
| `/ota/rollouts/$id` | Rollout progress, per-device jobs, rollback and failure reasons, live; cancel | view: all; cancel: operator+ |
| `/users` | Users: add one with a first password and a role, change roles, transfer ownership, delete (with confirmations) | admin+ |
| `/tokens` | Your API tokens: create with scopes and a lifetime of 1 to 365 days, the secret shown once; revoke | all (a token never exceeds its user's role) |
| `/settings` | Two-factor sign-in on and off; panels registered by extensions. With `auth.require_2fa`, a user without 2FA is sent here first | all |
| `/security` | Security event log, newest first, with paging | admin+ |

Device tabs follow the caps the running image reports (`hello.caps`), or the board profile's caps before the first hello (`capsOf`). Loop and Firmware follow the profile: they are where a new image is built.

## Data flow

### Queries

Every read goes through TanStack Query hooks in `api/`, built on the generated client. Query keys follow the shape `[domain, orgId, ...params]`, for example `['devices', orgId, deviceId, 'pins']`.

### Live updates

- Each browser tab opens **one** WebSocket to `/api/v1/live`.
- The server pushes org-scoped events: presence, pin changes, command acks, telemetry, stats, alerts, OTA job changes, loop status and deploy progress.
- `live/` maps each event to a cache update with `queryClient.setQueryData`, so open views update without polling.
- On reconnect, `live/` invalidates the affected queries to refetch anything missed.

### Writes: desired vs reported

The UI follows the protocol's state model:

1. The user toggles an output. The UI shows the new **desired** value with a **pending** badge.
2. The command is sent with `POST /api/v1/devices/{id}/commands`.
3. When the live socket delivers the device's `ack` and the reported value, the badge clears.
4. If the command is rejected or errors, the UI rolls back to the reported value and shows the reason. If it expires, the desired value stays with its pending badge and applies when the device reconnects.

The UI never shows a value as current unless the device reported it.

### Confirmation

Reboot, OTA and revoke require a confirmation dialog. Secret rotation and critical outputs are planned ([roadmap](roadmap.md)).

## Roles

The UI hides controls the current role cannot use. This is a usability measure only; the server enforces every permission.

## Extension registry

`extensions.ts` exports:

```ts
registerRoutes(routes: AnyRoute[]): void              // children of authedRoute (getParentRoute: () => authedRoute)
registerNavItems(items: NavItem[]): void
registerSettingsPanels(panels: SettingsPanel[]): void
```

The core app uses no edition conditionals. Call them before `createApp`. Extension routes are not in the typed route tree, so links to them use plain strings. The SaaS frontend imports `web/` as a package, registers its additions (organisation switcher, SSO settings, audit log, billing, theming) and then mounts the app. See [editions](editions.md).

## Theming and accessibility

- Light and dark themes through CSS variables (shadcn convention); per-organisation themes are a SaaS extension.
- Responsive down to phone width.
- Long steps (downloads, installs, builds, flashing, rollouts) show `components/ui/progress.tsx`: a `role="progressbar"` bar with a label, a percent or size when known, and a sliding bar when not (a faint full bar under reduced motion).
- Keyboard navigation and ARIA come from the Base UI primitives under the components. Charts have text alternatives (current values in tables).

## Development

Node 24 (`web/.nvmrc`).

```sh
cd web
npm ci
npm run gen:api     # regenerate src/api/schema.d.ts from server/internal/openapi/openapi.json
npm run dev         # Vite on :5173, proxies /api (and the live socket) to machiotd serve --dev on :8443
npm test            # Vitest; also fails when schema.d.ts is stale
npm run build       # type-check, then write web/dist
```

`machiotd` embeds `web/dist` (`web/embed.go`) and serves it for every path that no route matches, except `/api/`, `/v1/`, `/healthz` and `/metrics`, which keep their JSON 404. Run `npm run build` before `go build` to ship the current dashboard; without it, `machiotd` answers "dashboard not built".

## Not included in v1

Internationalisation. Add it when a translation is actually needed.
