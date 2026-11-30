# ADR 0006: Go for the server

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The server must hold many long-lived device connections and be easy for open-source users to self-host.

## Decision

The server is written in **Go**.

## Consequences

- Ships as one static binary with the dashboard embedded.
- Good concurrency for MQTT and WebSocket connections at low memory cost.
- The frontend uses a different language (TypeScript).

## Alternatives considered

- **Node.js/TypeScript:** one language across the stack, but heavier at runtime.
- **Python (FastAPI):** fast to write, weaker for many long-lived connections.
- **Rust:** best performance and safety, slowest to develop.
