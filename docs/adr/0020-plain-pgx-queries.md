# ADR 0020: Plain pgx queries instead of sqlc

- **Status:** Accepted
- **Date:** 2026-11-08
- **Amends:** [ADR 0011](0011-postgresql-only.md)

## Context

ADR 0011 chose pgx plus sqlc for database access. sqlc parses SQL with pg_query, which needs cgo and a C compiler. The primary development machine has neither, and generated code adds a build step that every contributor must run.

## Decision

Use pgx directly. Each domain package keeps its SQL next to the code that runs it. Queries run inside `store.InOrg` or `store.System`.

## Consequences

- No code generation step, and no cgo.
- Column lists are kept in sync by hand; integration tests against real PostgreSQL catch mismatches.
- sqlc can be reintroduced later, behind the same packages, if query volume makes hand-written scanning costly.

## Alternatives considered

- **sqlc through Docker:** works without cgo, but makes Docker a requirement for building, not just for testing.
- **An ORM:** contrary to ADR 0003 (plain SQL, no ORM).
