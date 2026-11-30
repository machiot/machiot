# ADR 0004: Two editions on an open core with a tenant-aware model

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The project will be released as open source and also offered as a multi-tenant SaaS with enterprise features.

## Decision

Two editions share one core. **Community** (open source) is self-hosted with one organisation. **SaaS** is multi-tenant and adds SSO, SCIM, audit, IP allowlists, mTLS device certificates, billing and theming. The core data model is tenant-aware from the start: every row has `org_id`, and Community runs a single default organisation.

## Consequences

- No data model rewrite is needed to support SaaS.
- Community carries a small amount of multi-tenant structure it does not strictly need.
- Device features are never edition-gated. See [editions](../editions.md).

## Alternatives considered

- **Single edition:** no commercial path.
- **Add tenancy later:** retrofitting `org_id` and isolation across every table and query is costly and risky.
