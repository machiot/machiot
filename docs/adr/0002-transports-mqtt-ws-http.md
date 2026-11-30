# ADR 0002: Transports are MQTT, WebSocket and HTTP polling

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Devices should connect using whichever protocol suits the deployment. Each transport adds firmware size and server code. QUIC was initially requested.

## Decision

v1 supports **MQTT**, **WebSocket** and **HTTP polling** (with long-poll). QUIC is deferred.

## Consequences

- All three fit every v1 board, including ESP8266.
- HTTP polling covers networks that block MQTT or long-lived connections.
- Each firmware build includes exactly one transport, chosen at compile time, to keep size down.
- QUIC can be added later as an adapter ([adding a transport](../extending/adding-a-transport.md)).

## Alternatives considered

- **MQTT only:** smallest scope, but excludes restrictive networks.
- **QUIC:** no maintained client for ESP8266 (about 80 KB RAM); experimental and heavy on ESP32.
