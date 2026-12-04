# Running from source

For contributors. To use Machiot, follow [Getting started](getting-started.md) instead.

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

Create the owner account, then sign in to the dashboard at http://localhost:8443:

```sh
go run ./server/cmd/machiotd user add --email you@example.com --role owner   # asks for a password (12+ characters)
# user 01J... added: you@example.com (owner)
```

In a script, pipe the password instead: `printf '%s\n' "$PW" | machiotd user add --email you@example.com --role owner`.

The same login works from the REST API:

```sh
curl -s -c cookies.txt -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"<password>"}' http://localhost:8443/api/v1/auth/login
curl -s -b cookies.txt http://localhost:8443/api/v1/auth/me
```
