# ADR 0012: Embedded mochi-mqtt broker behind a Broker interface

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

MQTT needs a broker. Self-hosters prefer one process, and the server needs to see every message and authentication attempt.

## Decision

Embed **mochi-mqtt** (pure Go, MQTT v5) in the server behind a `Broker` interface. ACLs and authentication are implemented in mochi hooks. An external broker (for example EMQX) can be added later behind the same interface for clustering.

## Consequences

- Community deployment stays one binary plus PostgreSQL.
- No bridge between broker and server; lower latency.
- One node's broker capacity is the v1 ceiling (tens of thousands of connections).

## Alternatives considered

- **External Mosquitto/EMQX:** scales further, but more moving parts and authentication through plugins or webhooks.
