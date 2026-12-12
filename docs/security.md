# Security

This document describes the threat model and the controls in place. To report a vulnerability, see [SECURITY.md](../SECURITY.md).

## Assets

| Asset | Why it matters |
|---|---|
| Physical outputs (relays, motors, valves) | Wrong state can damage equipment or hurt people. |
| Device credentials | Allow impersonating a device or injecting false data. |
| User accounts and API tokens | Allow controlling a fleet. |
| Tenant data (SaaS) | One organisation must never see or control another's devices. |
| Firmware signing key | Allows pushing arbitrary code to every device. |
| Telemetry | May reveal occupancy, process or business information. |

## Threats and controls

| Threat | Controls |
|---|---|
| Eavesdropping or tampering on the network | Mandatory TLS on every transport; CA pinning on devices |
| Device impersonation | Per-device secrets; secrets hashed at rest; revocation; optional mTLS (SaaS) |
| One compromised device attacking others | Broker ACLs scope each device to its own topics; no shared fleet key |
| Replayed or delayed commands | Command `id` dedupe ring, `exp` expiry, per-connection `seq` |
| Commands that damage hardware | Pin-safety checks on server and firmware from the same board profile; fail-safe output states |
| Malicious firmware | ECDSA-signed OTA images; verification before flashing; rollback |
| Account takeover | argon2id password hashing, TOTP 2FA, secure session cookies, CSRF protection, scoped API tokens |
| Cross-tenant access | `org_id` required by the store layer; Postgres Row-Level Security; isolation test suite in CI |
| Flooding and resource exhaustion | Rate limits and payload limits per device and IP; telemetry flood protection |
| Secrets leaking through logs | Secrets never logged; the firmware's `minimal` preset compiles logs out and other builds keep only error logs |

## Device identity and provisioning

- Every device has its **own secret**. There is no shared fleet key.
- **Claim flow:**
  1. An admin clicks **Add device** in the dashboard and chooses a board.
  2. The server issues a **one-time provisioning token**, valid for **15 minutes**, shown as text and a QR code.
  3. On first boot, the device starts setup: a WiFiManager captive portal on ESP boards, or serial setup over USB (the dashboard's **Flash over USB** answers it). The user enters network details, the server URL and the token. Serial setup can also give a CA for a server whose certificate the built-in CA does not cover (`machiotd --desktop` makes its own); the device then trusts that CA instead.
  4. The device calls `POST /v1/device/provision` over HTTPS and receives its device ID and secret ([protocol §8](protocol.md#8-provisioning)).
- The server stores only a **hash** of the device secret. The secret is high-entropy (256 bits), so a fast hash (SHA-256) is sufficient.
- **Revocation** from the dashboard terminates the device's active MQTT and WebSocket sessions immediately and rejects it on every transport.
- **Rotation** (planned): the dashboard will issue a new secret. The device will receive it over its authenticated connection, store it, reconnect with it, and only then will the server invalidate the old one. Today a device is revoked and added again.

## Transport security

- **TLS is mandatory** in production: MQTTS, WSS and HTTPS.
- Plaintext requires `server.dev_mode: true` (the `--dev` flag). The HTTP server logs `http listening` with `tls=false`. When dev mode has no MQTT listener, the server also logs a warning and serves plaintext MQTT on loopback. The dashboard shows no banner.
- Devices **pin the CA certificate**, not the server's leaf certificate, so routine certificate renewal (for example Let's Encrypt) does not cut off the fleet. The CA bundle is updated through OTA.
- ESP8266 uses BearSSL. It asks for Maximum Fragment Length Negotiation (MFLN) to keep TLS buffers small, and otherwise sizes the receive buffer to the largest reply it accepts, since Go's TLS (used by `machiotd`) has no MFLN but sends small records for small writes. BearSSL checks certificate dates, so the device sets its clock with SNTP before the first TLS connection. The RAM budget per board is documented in [size and performance](firmware/size-and-performance.md).

## Authorization

### Devices

- The embedded broker enforces ACLs in mochi-mqtt hooks: a device may publish and subscribe only under `d/{its_id}/`.
- WebSocket and HTTP polling sessions are bound to the authenticated device ID; envelopes are routed only for that device.

### Commands

- Every command carries `id`, `exp` and `seq`. Devices execute each `id` at most once and never execute expired commands.
- **Pin safety** is enforced twice: by the server before queuing and by the firmware before acting. Both use the same board profile. Reserved pins (for example ESP32 GPIO 6 to 11, connected to flash) and input-only pins are rejected.
- **Fail-safe states:** every output has a configured fail-safe value. The firmware applies it on boot, on link loss and on assertion failure (not on the OTA download boot; see below).
- Marking outputs as **critical**, with a confirmation for every change, is planned ([roadmap](roadmap.md)).

### Users

| Role | Can |
|---|---|
| owner | Everything, including transferring ownership |
| admin | Manage users, devices, firmware, tokens and settings |
| operator | View everything; control devices (commands, config, OTA on existing firmware) |
| viewer | View only |

- Owners and admins manage users at `/api/v1/users` (browser session only). Nobody changes or deletes themselves; the owner is never deleted or demoted directly. Ownership moves only when the owner gives another user the `owner` role, which makes the old owner an admin in the same transaction. Deleting a user ends their sessions and revokes their API tokens.
- A user who lost their authenticator is helped with `machiotd user reset-2fa --email <email>` on the server, which turns 2FA off for them (event `totp_disabled`, detail `reset`).
- Users change their own password with the current one and, while 2FA is on, a current code (`POST /api/v1/auth/password` with `{"current", "code", "new"}`). It signs out their other sessions and gives this session a new cookie token. Attempts have their own limit per IP, the same size as sign-in's. A forgotten password is reset by an administrator on the server (`machiotd user add` for a new account); there is no e-mail reset.
- Passwords are hashed with **argon2id** (19 MiB memory, 2 iterations, parallelism 1; the parameters are stored in each hash). Passwords are 12 to 1,024 bytes.
- Each organisation has exactly one **owner**. Create it with `machiotd user add --email <e> --role owner`; later users default to `viewer`. A second owner is refused.
- Sign in with `POST /api/v1/auth/login` and `{"email","password"}`. The reply sets the session cookie `machiotd_session` (`HttpOnly`, `SameSite=Lax`, `Secure` outside `dev_mode`) and returns a `csrf_token`. `GET /api/v1/auth/me` returns the same session, so a reloaded page gets its token back.
- Sessions last `auth.session_ttl` (default `12h`) from sign-in and are not extended by use. Only the SHA-256 of the session token is stored. `POST /api/v1/auth/logout` ends the current session.
- Every request that changes state (anything but `GET`, `HEAD` and `OPTIONS`) must send the session's CSRF token in the `X-CSRF-Token` header.
- **Two-factor sign-in (TOTP, RFC 6238):** 6 digits, 30-second steps, one step of clock drift either way. Turn it on with `POST /api/v1/auth/2fa/setup` (returns `secret` and an `otpauth_url` for a QR code; nothing changes yet), then `POST /api/v1/auth/2fa/enable` with `{"code"}`. From then on, sign-in needs `"totp"` in the login body: without it the reply is `401 totp_required`, and a wrong code is `401 invalid_credentials`, like a wrong password. Each code works once. `POST /api/v1/auth/2fa/disable` needs both `{"password","code"}`, so a stolen session cannot turn 2FA off. Other errors: `400 invalid_totp` (enable with a wrong code) and `409 totp_conflict` (2FA already on, or setup not started).
- With `auth.require_2fa: true`, a user without 2FA can still sign in, but the session reports `"totp_setup_required": true`. The API refuses such sessions with `403 totp_setup_required`, except sign-out, `/auth/me` and the 2FA routes.
- The TOTP secret is stored unencrypted in `users.totp_secret`. Anyone who can read the database can generate codes, so protect the database and its backups like the password hashes.
- There are no recovery codes yet: a user who loses their authenticator needs the `reset-2fa` command above.
- Errors are JSON `{code, message, details}`: `401 invalid_credentials` (wrong email or password; the reply does not say which), `401 unauthenticated` (no session, or it expired), `403 csrf_failed` and `403 forbidden` (role too low).
- Unknown emails cost the same argon2id work as known ones, so the response time does not reveal which emails have accounts.
- **TOTP 2FA** is available in all editions. The operator can require it for every user with the server key `auth.require_2fa`.
- **Password re-check:** `POST /api/v1/auth/2fa/setup` and `POST /api/v1/tokens` need the account's password in the body (`{"password"}`), so a stolen session cookie cannot enroll 2FA or mint an API token. A wrong or missing password is `401 invalid_credentials` and spends the account's wrong-code budget, so repeated guesses end in `429 rate_limited`.
- **API tokens** let scripts call the API without a password: send `Authorization: Bearer iot_...`. Create one while signed in with `POST /api/v1/tokens` and `{"name", "scopes": [...], "expires_in_days"}` (1 to 365, default 90). The reply holds the secret once; only its SHA-256 is stored. List your tokens with `GET /api/v1/tokens` (with `last_used_at`) and revoke one with `DELETE /api/v1/tokens/{id}`.
- Scopes: `devices:read`, `devices:write`, `commands:write`, `telemetry:read`, `ota:write`. A token acts as its user with the user's **current** role, limited further by its scopes: a viewer's token cannot send commands whatever its scopes, and demoting a user demotes their tokens.
- Token requests need no CSRF header. Tokens cannot create, list or revoke tokens, change 2FA or sign out: those routes take only the session cookie.
- Errors: `401 unauthenticated` (unknown, expired or revoked token, or a header that is not `Bearer`), `403 insufficient_scope` and `403 forbidden` (role too low). With `auth.require_2fa`, tokens of users without 2FA are refused with `403 totp_setup_required`, like their sessions.
- Deleting a user deletes their tokens.

## OTA integrity

- Firmware images are signed with **ECDSA P-256 over SHA-256**.
- The signature covers the **image bytes only**, not the board or the version. The `version` field is advisory and must not be trusted for downgrade checks. Downgrades are not blocked: any user with `ota:write` can roll out an older signed image.
- The signing key is kept **offline** or in a KMS. It is never stored in the database or on the server. The server holds only the public key, to validate uploads.
- **Rollback:** after booting a new image, the device must complete a `hello` handshake with the server within the rollback window (default **120 s**). Otherwise it reverts to the previous image and reports `reset: "ota"`.
- Before switching to the new image, the device verifies the signature with the public key compiled in by `scripts/embed_ota_key.py` (mbedTLS on ESP32, BearSSL on ESP8266). It hashes the image while writing it and activates it only after size, hash and signature match. No key is committed; CI builds with a throwaway key.
- On the download boot, outputs are at their power-on reset state: the fail-safe values have not run yet.
- **Optional hardening (ESP32):** Secure Boot v2 and flash encryption. They are not enabled by default, because they are irreversible on the chip.

## Tenant isolation

- The store layer takes `org_id` from the authenticated context, never from client input, and every query requires it.
- Every tenant table has **Postgres Row-Level Security** policies keyed on a per-transaction `app.org_id` setting, as defence in depth against a missing filter.
- RLS is **forced**, so the role that owns the tables is bound too. It reads across organisations only inside the server's system transactions (device authentication, token claims, sweeps), which set `app.system`. Superusers bypass RLS; production should connect as a non-superuser owner ([database roles](server/deployment.md#database-roles)).
- Devices never see `org_id`; the server maps device to organisation.
- CI runs an **isolation suite** (see [testing](testing.md)) that attempts cross-organisation access on every tenant table, every REST endpoint, the live dashboard feed, and the WebSocket, HTTP polling and MQTT device transports. Tables and routes are discovered, not listed, so a new one without a test fails the build. Any success fails the build. `/v1/device/provision` is not in the suite: it is pre-auth and takes a provisioning token.

## Abuse limits

- Per-device and per-IP rate limits on all transports and on the REST API.
- Maximum envelope size of 4096 bytes (configurable lower).
- Telemetry flood protection: messages beyond the device's rate limit are dropped, logged and counted in the `machiotd_device_messages_dropped_total` metric (reason `rate_limited`).
- Login and provisioning endpoints have stricter per-IP limits to slow brute-force attempts.
- Public panel links (when `panels.public_sharing` allows them): 10 wrong unlock passwords lock a link and IP out for 15 minutes; public actions, live and series are limited per IP, and actions also per link; tokens carry 128 random bits, and regenerating one, or changing the password, ends every earlier link and unlock cookie at once. Lockouts and limits are in memory per server process. Behind a reverse proxy, set `server.trusted_proxies`, or all visitors share the proxy's IP and one person's wrong guesses can lock everyone out of a link for 15 minutes ([Panels](panels.md#limits-behind-a-proxy)).

Every sign-in and provisioning request counts against the per-IP limit (`limits.login_attempts_per_min`, default 10), right or wrong. For API tokens only failed lookups count, so busy scripts are not slowed; an IP that has used up its failures is refused before any lookup. The client IP is the TCP peer address. When that peer is listed in `server.trusted_proxies` (addresses or CIDRs, e.g. `10.0.0.0/8`), it is the rightmost `X-Forwarded-For` entry that is not itself a trusted proxy; entries further left are client-supplied and ignored. Leave the list empty unless a proxy sits in front, and make sure the proxy appends to `X-Forwarded-For`: with it empty behind a proxy, all clients share the proxy's limit. IPv6 clients are limited per /64, so one site cannot get a fresh limit by changing addresses within its prefix; IPv4-mapped IPv6 addresses count as their IPv4 address. Device authentication takes the same time for unknown device IDs as for wrong secrets. Each device transport (WebSocket, HTTP polling) has its own failed-authentication limiter; one shared limiter is a later hardening item. Every REST call behind an API token or a session also counts against `limits.api_requests_per_min` (default 600), per token or per user. Errors from every endpoint, including unknown paths, wrong methods and server faults, use `{code, message, details}`. Request bodies must be exactly one JSON object with no unknown fields; bodies over the endpoint's limit (4 KiB for sign-in, 2FA, tokens and provisioning) get `413 body_too_large`.

## SaaS edition additions

- SSO via OIDC and SAML, and SCIM user provisioning.
- An exportable audit log with configurable retention.
- IP allowlists per organisation.
- Optional mTLS device certificates on ESP32.

## Security event log (all editions)

The server records security-relevant events: logins and failures, 2FA changes, role changes, token creation and revocation, device provisioning and revocation. OTA uploads and rollouts are logged too (`firmware_uploaded`, `ota_rollout_started`, `ota_rollout_cancelled`). In Community this is a basic log visible to owners and admins; SaaS adds export and retention controls.

In Community, owners and admins read the log with `GET /api/v1/security-events` (newest first; `?limit=1..100`, `?before=<id>` for the next page, which the reply gives as `next`). Each event has `id`, `kind`, `actor_id` (the user who acted; empty for the CLI and for devices), `subject_id` (the device or token acted on), `ip`, `detail` and `created_at`. Kinds so far: `login_succeeded`, `login_failed` (`detail` is `password` or `totp`), `totp_enabled`, `totp_disabled` (`detail` is `reset` when done with `machiotd user reset-2fa`), `password_changed`, `password_change_failed` (`detail` is `password` or `totp`), `token_created` (`detail` is the token name), `token_revoked`, `device_provisioned`, `device_revoked`, `device_renamed` (`detail` is `old->new`), `user_added` (`detail` is the role), `role_changed` (`detail` is `old->new`), `user_deleted` (`detail` is the role it had), `firmware_uploaded` (`detail` is the board and version), `ota_rollout_started` (`detail` is the board, the version, the number of devices and the creator), `ota_rollout_cancelled` (`detail` is `by` followed by who cancelled it), `loop_saved` (`detail` is the source id), `loop_run_set` (`detail` is `run` or `stop`), `loop_param_set` (`detail` is `name=value`), `loop_deleted`, `deploy_started` (`detail` is the image version), `i2c_bus_set` (`subject_id` is the device; `detail` is the bus, such as `sda 21 scl 22 400000 Hz`), `i2c_bus_off`, `i2c_device_attached` and `i2c_device_detached` (`detail` is the driver and address, such as `ssd1306 at 60`), `i2c_stream_set` (`detail` is the driver, address, period and range, such as `ads1115 at 72: every 500 ms, range 2`, or `off` in place of the period), `panel_created` (`subject_id` is the panel; `detail` is its name), `panel_saved` (`detail` is the new version, such as `v3`), `panel_deleted`, `panels_ordered`, `panel_sharing_set` (`detail` lists the link state, both levels and whether the password is set or changed), `panel_link_regenerated` and `panel_public_act` (`actor_id` is `panel:<id>/public`; `detail` is the widget and the action). Sign-in attempts with an unknown email, and attempts with a password longer than the limit, belong to no organisation and are not recorded. Events never hold passwords, codes, tokens or submitted emails. The table is append-only for the server's tenant role, and nothing is pruned yet.
