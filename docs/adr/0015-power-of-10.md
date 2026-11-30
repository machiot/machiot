# ADR 0015: JPL Power of 10 rules for firmware

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Firmware drives physical outputs, and faults can damage equipment. Behaviour must be bounded and analysable.

## Decision

Firmware follows an adaptation of NASA/JPL's **Power of 10** rules plus IoT practices. See [coding standard](../firmware/coding-standard.md). Deviations are tracked in the [deviations register](../firmware/deviations.md).

## Consequences

- No allocation after init, bounded loops, checked results, assertions that fail safe.
- Some popular Arduino libraries cannot be used in steady-state paths, or must be isolated and eventually replaced.
- Static analysis runs on every PR.

## Alternatives considered

- **Arduino conventions only:** easier for casual contributors, but behaviour is unbounded.
