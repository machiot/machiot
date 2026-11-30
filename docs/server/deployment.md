# Deployment (Community Edition)

The server is a single binary (`machiotd`) with the dashboard embedded. It needs one PostgreSQL database (version 15 or newer). Docker Compose is the recommended way to run it.

## Ports

| Port | Purpose |
|---|---|
| `8443/tcp` | HTTPS: dashboard, REST API, device WebSocket, HTTP polling, provisioning |
| `8883/tcp` | MQTTS: device MQTT |
| `9090/tcp` | Prometheus metrics (keep private) |

## Docker Compose

The stack is [`deploy/compose.yaml`](../../deploy/compose.yaml): PostgreSQL 16 and the `machiotd` image from GHCR (`ghcr.io/<owner>/machiotd`, set in `MACHIOT_IMAGE`; for `linux/amd64` and `linux/arm64`). Image tags are `<version>` (for example `1.2.3`), `<major>.<minor>` and `latest`. Always pin a full version.

Lay out a directory like this. `deploy/` itself works, because these paths are git-ignored there.

```
compose.yaml          copied from deploy/compose.yaml
machiot.yaml             copied from deploy/machiot.example.yaml, then edited
.env                  MACHIOT_IMAGE=ghcr.io/<owner>/machiotd and MACHIOT_VERSION=1.2.3
tls/fullchain.pem
tls/privkey.pem
secrets/db_password   the PostgreSQL password, no trailing newline
secrets/db_url        postgres://machiotd:<password>@db:5432/machiotd
```

The container runs as uid `65532` and reads `tls/privkey.pem` and `secrets/db_url` through bind mounts. Make them readable by that uid only:

```sh
sudo chown 65532:65532 tls/privkey.pem secrets/db_url
sudo chmod 0400 tls/privkey.pem secrets/db_url
```

First start:

```sh
docker compose up -d
docker compose exec machiotd machiotd user add --email you@example.com --role owner
```

`machiotd user add` asks for the password twice and never echoes it.

What the stack does:
- `machiotd` waits for the database health check, then applies pending migrations (`db.auto_migrate`).
- `8443` and `8883` are published on every interface. Metrics (`9090`) are published only on the host's `127.0.0.1`. Scrape them from the host, or change the mapping to a private address. Never publish them publicly.
- OTA images are stored in the `firmware` volume (`/data/firmware`, set by the image as `ota.storage_dir`). To enable OTA, put the public key in `tls/` and set `ota.public_key_file` in `machiot.yaml` (see the example file).
- The image has no shell. Run commands with `docker compose exec machiotd machiotd <command>`; `machiotd --version` prints the running version.

## fwbuild

`fwbuild` builds the firmware for loop deploys. It has no ports and sits only on the internal `build` network, so it has no internet access; only `machiotd` reaches it, with the shared token.

Two more files go in `secrets/`, both readable by uid `10001` (the fwbuild user):

- `secrets/fwbuild_token`: `openssl rand -hex 32`. `machiotd` reads the same file.
- `secrets/ota.pub.pem`: the release OTA public key from `machiotsign keygen`. Builds compile it into the firmware.

Set `FWBUILD_IMAGE` in `.env` (for example `ghcr.io/<owner>/fwbuild`). Its tag must equal `MACHIOT_VERSION`: machiotd refuses to build while the two versions differ.

The `fwbuild-cache` volume keeps PlatformIO's cache. The first build per board is cold (about 5 minutes); later builds take 30–60 s.

A failed build shows its log tail in the UI. An image over the board's size budget fails the build.

## TLS

TLS is required for every transport in production. Devices **pin the CA** that signed the server certificate, so:

- Use a certificate from a public CA (for example Let's Encrypt) or from your own CA.
- Build the firmware with that CA's root certificate (`firmware/certs/ca.pem`).
- Renewing the leaf certificate does not affect devices. **Changing CA** requires an OTA update that includes the new CA, delivered while the old one is still valid.
- `machiotd` reads the certificate at startup. Restart it after a renewal (for example from the certbot deploy hook).

## Firmware signing key

OTA needs an ECDSA P-256 key pair.

```sh
go run ./server/cmd/machiotsign keygen -out ota-signing
```

This writes `ota-signing.pem` (private, PKCS#8) and `ota-signing.pub.pem` (public).

- Keep `ota-signing.pem` **offline** (or in a KMS). It never goes on the server.
- Give the server only the public key (`ota.public_key_file`), and compile the same public key into the firmware.
- Sign images before uploading: `go run ./server/cmd/machiotsign sign -key ota-signing.pem <image.bin>`, which writes `<image.bin>.sig`.

## Backups

- Back up PostgreSQL with `pg_dump` (`docker compose exec db pg_dump -U machiotd machiotd > machiotd.sql`) or continuous archiving. It holds all state, including queued commands.
- Back up the `firmware` volume (uploaded images).
- Configuration and TLS files are your own; keep them in your secrets management.

## Upgrades

1. Read the release notes for protocol or migration changes.
2. Back up the database.
3. Set `MACHIOT_VERSION` in `.env` to the new version, then `docker compose pull machiotd && docker compose up -d`. Migrations run automatically (`db.auto_migrate`).

The server supports protocol versions N and N−1, so devices can be upgraded after the server, over time.

## Health and monitoring

- `GET /healthz`: `200` when the server and database are reachable.
- `/metrics` on `metrics.addr` (default `127.0.0.1:9090`): Prometheus metrics. Besides the Go runtime and process metrics (`process_cpu_seconds_total`, `process_resident_memory_bytes`), `machiotd_devices_connected`, `machiotd_device_messages_total{type}` (`hello`, `state`, `event`, `ack`, `telem`, `stats`, `i2c`, `other`) and `machiotd_device_messages_dropped_total{reason}` (`rate_limited`, `duplicate`), `machiotd_i2c_samples_dropped_total{reason}`, `machiotd_telemetry_rows_total`, `machiotd_alerts_raised_total{kind}` (`task_overrun`, `low_memory`, `watchdog`, `assertion`). No label names a device or an organisation.

## Running without Docker

Each release on GitHub has archives for Linux, macOS and Windows (amd64 and arm64) and a `checksums.txt`. Every archive holds:
- `machiotd`: the server, with the dashboard embedded;
- `machiotsim`: a simulated device for testing;
- `machiotsign`: the OTA signing tool, for the offline signing machine only;
- `LICENSE`, `README.md`, `deploy/compose.yaml` and `deploy/machiot.example.yaml`.

Check the archive with `sha256sum -c checksums.txt --ignore-missing`. Provide `machiot.yaml` and the environment variables as above, and run `machiotd serve` under a service manager (systemd, for example). Set `ota.storage_dir` to a persistent directory.

## Database roles

`machiotd` connects as one role, which runs the migrations and owns the tables. The first migration creates a second role, `iotd_rls` (`NOLOGIN`), and grants it to the connecting role. Every request scoped to an organisation runs `SET LOCAL ROLE iotd_rls`, so PostgreSQL Row-Level Security limits it to that organisation's rows. RLS is also forced on the owner: outside the server's cross-organisation lookups (which set `app.system`), the owner sees no tenant rows either.

So the connecting role needs to create `iotd_rls` and grant it to itself. Choose one:

- **The role has `CREATEROLE`.** This is the default for the admin user on managed PostgreSQL (`rds_superuser` on Amazon RDS, `cloudsqlsuperuser` on Cloud SQL, `azure_pg_admin` on Azure). Nothing else to do.
- **An administrator creates `iotd_rls` first.** Then `machiotd` needs no `CREATEROLE`. Run this once, as an administrator, before the first start:
  ```sql
  CREATE ROLE iotd_rls NOLOGIN;
  GRANT iotd_rls TO machiotd WITH ADMIN OPTION;
  CREATE ROLE iotd_reader NOLOGIN;  -- Grafana's read-only role
  GRANT iotd_reader TO machiotd WITH ADMIN OPTION;
  ```
  The migrations find the roles and re-grant them, which needs `ADMIN OPTION`.

Superusers and roles with `BYPASSRLS` ignore RLS, forced or not. The Compose stack connects as `POSTGRES_USER`, which is a superuser. Requests scoped to an organisation are still bound, because they switch to `iotd_rls`. For the owner to be bound too, connect as a role without `SUPERUSER` and `BYPASSRLS`, as managed PostgreSQL does.

Backups with a non-superuser owner: `pg_dump` sees only the rows RLS lets it see, so run it as `PGOPTIONS='-c app.system=on' pg_dump --enable-row-security ...`. Restore as a superuser or with the provider's snapshot restore: PostgreSQL refuses `COPY FROM` into a table whose RLS applies to the restoring role.

Your own SQL that changes rows of a tenant table (a data fix, a migration) starts with `SELECT set_config('app.system', 'on', true);` in the same transaction.

### Grafana's reader role (`iotd_reader`)

`iotd_reader` is the Grafana datasource role. It can read only `telemetry`, `pins` and `devices`, and only one organisation: the RLS policy `reader_org` holds it to the organisation that `iotd_bind_reader` binds it to. The admin block above creates the role. Set it up as the database owner:

```sql
CALL iotd_bind_reader('<org id>');
ALTER ROLE iotd_reader LOGIN PASSWORD '<password>';
```

When machiotd has no `CREATEROLE`, the administrator runs the `CALL iotd_bind_reader(...)` and the `ALTER ROLE iotd_reader LOGIN PASSWORD ...` too.

Give Grafana the same password as `MACHIOT_GRAFANA_DB_PASSWORD` (its datasource reads that env var), and set `MACHIOT_GRAFANA_URL` on machiotd ([configuration](configuration.md#grafana)).

Dev: the compose service `grafana-db-init` does both steps for the default org.

Limits: Grafana must not publish a port, because its auth proxy trusts the `X-WEBAUTH-USER` header from anyone who can reach it. Only machiotd may reach Grafana. The compose Grafana service therefore has no admin user (`GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION`) and publishes no port. One reader role serves one org; several orgs need one role, datasource and Grafana org each. Grafana is served on the machiotd origin (`/grafana/`), so its pages run with the signed-in user's machiotd session: treat a Grafana security advisory as an machiotd one and keep the image up to date.
