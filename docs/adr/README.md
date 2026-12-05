# Architecture Decision Records

Each significant decision is recorded here. To change a decision, add a new ADR that supersedes the old one.

| ADR | Decision |
|---|---|
| [0001](0001-transport-agnostic-protocol.md) | Transport-agnostic protocol; v1 targets natively networked boards |
| [0002](0002-transports-mqtt-ws-http.md) | Transports are MQTT, WebSocket and HTTP polling |
| [0003](0003-cupid.md) | CUPID as the design principle |
| [0004](0004-open-core-editions.md) | Two editions on an open core with a tenant-aware model |
| [0005](0005-public-core-private-saas-repo.md) | Public core repository plus private SaaS repository |
| [0006](0006-go-server.md) | Go for the server |
| [0007](0007-chi-router.md) | chi as the HTTP router |
| [0008](0008-uber-fx.md) | Uber Fx for dependency injection and composition |
| [0009](0009-viper-config.md) | Viper for configuration |
| [0010](0010-react-shadcn-tanstack.md) | React, Vite, shadcn/ui and TanStack Query for the dashboard |
| [0011](0011-postgresql-only.md) | PostgreSQL only |
| [0012](0012-embedded-mochi-broker.md) | Embedded mochi-mqtt broker behind a Broker interface |
| [0013](0013-device-auth-secret.md) | Per-device secrets over TLS; mTLS optional in SaaS |
| [0014](0014-json-codec.md) | JSON encoding behind a codec interface |
| [0015](0015-power-of-10.md) | JPL Power of 10 rules for firmware |
| [0016](0016-cooperative-scheduler-taskman.md) | Cooperative scheduler and configurable task manager |
| [0017](0017-firmware-size-gate.md) | CI-enforced firmware size budget |
| [0018](0018-license-mit.md) | Licence for the core (superseded by 0023) |
| [0019](0019-single-period-key.md) | One configuration key per task period |
| [0020](0020-plain-pgx-queries.md) | Plain pgx queries instead of sqlc |
| [0021](0021-separate-build-key.md) | A separate build key signs machiotd-built images |
| [0022](0022-rt-task-esp32.md) | A real-time task for inputs and the loop on ESP32 |
| [0023](0023-license-agpl-apache.md) | AGPL-3.0 for the core, Apache-2.0 for device code |
| [0024](0024-mcp-server.md) | An MCP server in machiotd for AI agents |

## Template

```markdown
# ADR NNNN: <decision>

- **Status:** Proposed | Accepted | Superseded by NNNN
- **Date:** YYYY-MM-DD

## Context
## Decision
## Consequences
## Alternatives considered
```
