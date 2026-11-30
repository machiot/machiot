# ADR 0017: CI-enforced firmware size budget

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Flash and RAM are scarce, especially on ESP8266, and size tends to grow unnoticed.

## Decision

Every PR builds every board and preset and reports sizes. Growth over 2% versus `main`, or exceeding a per-board absolute budget, fails the build unless approved with a label. Features are compile-time flags. See [size and performance](../firmware/size-and-performance.md).

## Consequences

- Size growth is always a deliberate, reviewed decision.
- CI time increases with the build matrix.

## Alternatives considered

- **Manual checks before release:** regressions are found late and are hard to trace.
