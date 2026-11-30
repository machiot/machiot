# ADR 0014: JSON encoding behind a codec interface

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Envelopes need an encoding that is small enough for constrained devices and easy to debug.

## Decision

Use **JSON** in v1 with short field names. All encoding goes through a codec interface on both server and firmware.

## Consequences

- Messages can be inspected with any MQTT client or `curl`.
- ArduinoJson is small and mature.
- Messages are larger than a binary encoding; CBOR can be added later behind the codec interface.

## Alternatives considered

- **CBOR now:** about 30-50% smaller, but harder to debug and less approachable for contributors.
