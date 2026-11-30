# ADR 0003: CUPID as the design principle

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The project must be easy to extend with new protocols, boards and edition features without editing its core.

## Decision

The system follows **CUPID**: Composable, Unix philosophy, Predictable, Idiomatic, Domain-based. See [architecture](../architecture.md#design-principles-cupid).

## Consequences

- Transports, domains and edition features are self-contained modules composed at build or wiring time.
- Code is organised by domain on both server and frontend.
- Reviews check new code against these properties.

## Alternatives considered

- **SOLID** alone: class-level guidance that says less about module boundaries and composition.
