# ADR 0009: Viper for configuration

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The server needs configuration from files, environment variables (for containers) and flags.

## Decision

Use **Viper**. Configuration is decoded once into a typed `Config` struct provided through Fx; modules never call Viper directly. See [configuration](../server/configuration.md).

## Consequences

- Supports YAML files, `MACHIOT_` environment variables and flags with clear precedence.
- Keeping Viper at the edge keeps modules testable with plain structs.

## Alternatives considered

- **envconfig:** environment only.
- **koanf:** lighter, but less familiar to contributors.
