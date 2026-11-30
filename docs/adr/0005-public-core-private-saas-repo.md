# ADR 0005: Public core repository plus private SaaS repository

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The SaaS edition's code must not be published, while the core stays fully open.

## Decision

The core lives in this public repository. The SaaS edition lives in a private repository that imports the core Go module and `web/` package and adds its own Fx modules and frontend extensions. The core contains no edition conditionals; the frontend extension registry is the public extension API today, and a public Go package for the server side is planned (it does not exist yet).

## Consequences

- The boundary between editions is enforced by the compiler.
- Some changes need coordinated releases across two repositories.
- SaaS needs are met by adding generic extension points to the core.

## Alternatives considered

- **`ee/` folder in the public repo** (GitLab/Grafana model): simpler workflow, but SaaS code becomes readable by competitors and licensing is muddier.
- **Private monorepo with public mirror:** fragile sync tooling; community contributions are awkward to merge.
