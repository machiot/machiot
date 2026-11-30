# ADR 0008: Uber Fx for dependency injection and composition

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Two editions must be built from the same modules without conditional code. Modules need a consistent way to declare dependencies and lifecycle.

## Decision

Use **Uber Fx**. Each domain and transport package exports an `fx.Module`. Each edition's binary composes the modules it needs.

## Consequences

- The edition is decided at wiring time, not by flags scattered through code.
- Startup and shutdown hooks are uniform across modules.
- Fx wires dependencies with reflection, so wiring errors appear at startup rather than at compile time. CI starts the app as a smoke test to catch them.

## Alternatives considered

- **Manual wiring:** no dependency, but edition composition becomes hand-maintained.
- **google/wire:** compile-time, but less suited to lifecycle management.
