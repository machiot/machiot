# ADR 0011: PostgreSQL only

- **Status:** Accepted; query layer amended by [ADR 0020](0020-plain-pgx-queries.md)
- **Date:** 2026-11-08

## Context

The server stores relational records (organisations, users, devices) and time-series telemetry.

## Decision

Use **PostgreSQL** for everything. Telemetry goes in tables partitioned by month, laid out so TimescaleDB can be enabled later without schema changes. Access through pgx (see ADR 0020); migrations with goose.

## Consequences

- One database to run, back up and secure.
- Row-Level Security is available for tenant isolation.
- Very high telemetry volumes may later need TimescaleDB (planned as optional in v2).

## Alternatives considered

- **TimescaleDB now:** more capability than v1 needs.
- **SQLite for Community + PostgreSQL for SaaS:** two SQL dialects to maintain and test.
- **Dedicated time-series DB** (InfluxDB, VictoriaMetrics): more to operate.
