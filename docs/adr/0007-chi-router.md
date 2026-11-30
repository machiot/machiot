# ADR 0007: chi as the HTTP router

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The server needs routing and middleware. Transports and SaaS middleware (tenancy, SSO, audit) must plug in cleanly.

## Decision

Use **chi**.

## Consequences

- Handlers are plain `net/http`, so standard-library-compatible packages (WebSocket, OpenTelemetry, SSO libraries) work unchanged.
- Middleware groups make per-edition composition straightforward.
- No framework-specific context type leaks into domain code.

## Alternatives considered

- **Gin / Echo:** popular, but their own context types tie code to the framework.
- **Fiber:** built on fasthttp, incompatible with `net/http` libraries.
- **Standard library only:** viable since Go 1.22, but lacks chi's middleware grouping.
