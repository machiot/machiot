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

```mermaid
flowchart LR
  subgraph pub["Machiot (public)"]
    server["server/<br/>Go module<br/>public Go extension API (planned)"]
    web["web/<br/>npm package<br/>extension registry"]
    shared["firmware/, profiles/, spec/, docs/"]
  end
  subgraph ent["Machiot Enterprise (private)"]
    eserver["imports core, adds Fx modules:<br/>tenancy, SSO, SCIM, audit export, billing, allowlist"]
    eweb["imports core app shell, registers extensions:<br/>org switcher, SSO settings, audit, billing, theming"]
    eshared["unchanged: same firmware for both editions"]
  end
  server --> eserver
  web --> eweb
  shared -.-> eshared
```

### Rules

1. **No edition conditionals in the core.** There is no `if saas` anywhere. The edition is decided by which Fx modules and frontend extensions are composed.
2. **The core is tenant-aware.** Every table has `org_id` and Row-Level Security. Community creates one default organisation at first start and uses it for everything.
3. **Extension points are public API.** The frontend extension registry (`web/src/extensions.ts`) is the extension surface today. The Go side has none yet: the server composes its modules in `server/internal/app`, which another module cannot import. A public package for it is planned (see the [roadmap](roadmap.md)). Until it ships, the Go interfaces may change.
4. **SaaS needs are met by adding extension points, not by forking.** If the SaaS edition needs a hook the core lacks, the hook is added to the core in a generic form useful to any integrator.

### Server composition

The Community binary (`server/cmd/machiotd`) composes the core modules:

```go
fx.New(
    store.Module, orgs.Module, live.Module, devices.Module, pins.Module,
    commands.Module, telemetry.Module, alerts.Module, ota.Module, loops.Module,
    fwbuild.Module, deploys.Module, gateway.Module, metrics.Module,
    mqtt.Module, ws.Module, httppoll.Module, audit.Module, users.Module,
    api.Module, openapi.Module, httpserver.Module,
).Run()
```

(`server/internal/app/app.go` has the real list, with the config and logger wiring.) The SaaS binary is meant to compose the same list plus its own modules (for example `tenancy.Module`, `sso.Module`), which would register through interfaces exported from a public package: route registration, auth providers, event sinks and org resolvers. None of these interfaces exist yet.

### Frontend composition

The core `web/` has an extension registry (`registerRoutes`, `registerNavItems`, `registerSettingsPanels` in `web/src/extensions.ts`). The SaaS frontend is meant to import the core package and register its additions before mounting.

## Licence

The core is AGPL-3.0, so a hosted fork must publish its source. The firmware (`firmware/`), protocol spec (`spec/`) and loop format (`loopfmt/`) are Apache-2.0. See [ADR 0023](adr/0023-license-agpl-apache.md).
