# Editions

Machiot is **open core**: one core codebase, two editions.

| | Community | Enterprise |
|---|---|---|
| Source | Open source (AGPL-3.0), this repository | Private repository |
| Deployment | Self-hosted: one binary + PostgreSQL | Hosted, multi-tenant |
| Organisations | One default organisation | Many, fully isolated |
| Users, roles, 2FA, API tokens | ✅ | ✅ |
| All device features, transports, OTA, task manager | ✅ | ✅ |
| Security event log | Basic | Exportable, with retention controls |
| SSO (OIDC, SAML) and SCIM | — | ✅ |
| IP allowlists | — | ✅ |
| mTLS device certificates (ESP32) | — | ✅ |
| Quotas and billing | — | ✅ |
| Per-organisation theming / white-label | — | ✅ |

Device features are never edition-gated. A device behaves the same against either edition.

## How the code is split

```
Machiot (public)                         Machiot Enterprise (private)
  server/  ── Go module ────────────────►   imports core, adds Fx modules:
             server/pkg = extension API       tenancy, sso, scim, audit, billing, allowlist
  web/     ── npm package ──────────────►   imports core app shell, registers extensions:
             extension registry               org switcher, SSO settings, audit, billing, theming
  firmware/, profiles/, spec/, docs/        (unchanged — same firmware for both editions)
```

### Rules

1. **No edition conditionals in the core.** There is no `if saas` anywhere. The edition is decided by which Fx modules and frontend extensions are composed.
2. **The core is tenant-aware.** Every table has `org_id` and Row-Level Security. Community creates one default organisation at first start and uses it for everything.
3. **Extension points are public API.** `server/pkg/` and the frontend extension registry follow SemVer. Breaking them requires a major version.
4. **SaaS needs are met by adding extension points, not by forking.** If the SaaS edition needs a hook the core lacks, the hook is added to the core in a generic form useful to any integrator.

### Server composition

The Community binary (`server/cmd/machiotd`) composes the core modules:

```go
fx.New(
    config.Module, store.Module, orgs.Module, auth.Module,
    devices.Module, pins.Module, commands.Module, telemetry.Module, ota.Module,
    gateway.Module, broker.Module, ws.Module, httppoll.Module, api.Module,
).Run()
```

The SaaS binary composes the same list plus its own modules (for example `tenancy.Module`, `sso.Module`, `audit.Module`), which register through interfaces exported from `server/pkg`, such as route registration, auth providers, event sinks and org resolvers.

### Frontend composition

The core `web/` exports its app shell and an extension registry (`registerRoutes`, `registerNavItems`, `registerSettingsPanels`). The SaaS frontend imports the core package and registers its additions before mounting.

## Licence

The core is AGPL-3.0, so a hosted fork must publish its source. The firmware (`firmware/`), protocol spec (`spec/`) and loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](adr/0023-license-agpl-apache.md).
