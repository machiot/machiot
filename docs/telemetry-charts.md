# Telemetry charts

Every device gets a Grafana dashboard of its pins and health. The dashboard is provisioned with the server, so it appears with no setup on the device. The device page shows it in the **Charts** tab, and you can open it in Grafana to edit.

The keys and the reader role are described in [the server configuration](server/configuration.md) and [deployment](server/deployment.md).

## What gets a chart

Each pin in `input`, `input_pullup`, `input_pulldown` or `adc` mode gets a chart:

- `pin.<p>` holds the events the device sends when the pin changes.
- `adc.<p>` holds the samples. The device sends one every `task.telemetry.period` (default 30 s).

Pins in other modes have no chart. The charts read the same telemetry that the Telemetry tab shows.

## Health

A health row shows five panels: CPU load (`sys.loop.cpu`), memory (`sys.mem.free` and `sys.mem.min`), network latency, Wi-Fi signal (`sys.net.rssi`) and uptime (`sys.health.up`). The server stores them from the device's stats under `sys.` keys, so they need no configuration.

## Where charts appear

- **Charts tab** on the device page. It frames the dashboard for that device, in light or dark theme to match the app.
- **Open in Grafana** above the frame, for editing.

Grafana roles follow the dashboard roles in machiotd. Owners and admins get the Editor role; operators and viewers get Viewer. The provisioned dashboard is read-only, so to change it, save a copy and edit that.

## How sign-in works

You do not sign in to Grafana. machiotd serves Grafana under `/grafana/` behind your dashboard session and passes your identity and role to Grafana. There is no second login and no API token to create or share.

## Turning it on

Charts need Grafana running next to machiotd, a reader role for the database, and `grafana.url` set on machiotd. The development Compose stack does all of this with `docker compose -f docker-compose.dev.yml --profile app up -d --build`. For a real deployment, follow [deployment](server/deployment.md#grafanas-reader-role-iotd_reader). The key is listed in [configuration](server/configuration.md#grafana).

Without `grafana.url`, `/grafana/` answers 404 and the Charts tab is hidden.
