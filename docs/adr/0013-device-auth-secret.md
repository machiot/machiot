# ADR 0013: Per-device secrets over TLS; mTLS optional in SaaS

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Devices must authenticate individually. ESP8266 has limited RAM for TLS.

## Decision

Each device has its own high-entropy secret, issued through a one-time provisioning token and stored hashed on the server. TLS is mandatory and devices pin the CA. mTLS client certificates are offered for ESP32 in the SaaS edition.

## Consequences

- Works on every v1 board, including ESP8266.
- No certificate authority to run for Community users.
- A stolen secret allows impersonating one device until revoked; revocation is immediate.

## Alternatives considered

- **mTLS everywhere:** stronger, but heavy on ESP8266 and requires PKI even for Community.
