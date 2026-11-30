# ADR 0023: Licence: AGPL-3.0 for the core, Apache-2.0 for device code

- **Status:** Accepted (supersedes [0018](0018-license-mit.md))
- **Date:** 2026-11-29

## Context

Machiot is open core with a hosted edition, Machiot Enterprise. Under MIT anyone can run the core as a competing hosted service without sharing changes. Device code (firmware, the protocol spec and vectors, the loop format) is built into other people's products, where a copyleft licence would stop adoption.

## Decision

- The repository is AGPL-3.0-only.
- `firmware/`, `spec/` and `loopfmt/` are Apache-2.0, each with its own `LICENSE`.
- Contributions are accepted under the Developer Certificate of Origin (`git commit -s`). No CLA for now.

## Consequences

- A hosted fork of the server or dashboard must publish its source.
- Device makers can ship the firmware and protocol in closed products, with a patent grant.
- Relicensing contributed AGPL code later needs every contributor's consent. Add a CLA before outside contributions grow if that matters.
