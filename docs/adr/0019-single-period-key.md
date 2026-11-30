# ADR 0019: One configuration key per task period

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Protocol v1 originally had two keys for each built-in task period: a short key (`telem.period` in seconds, `inputs.period`, `taskman.period`) with bounds hard-coded in the protocol, and `task.<name>.period` in milliseconds with bounds from the board profile. Both keys were accepted and stored independently, so they could contradict each other. A profile change to a task's bounds would also leave the short key's old bounds in force.

## Decision

Every task period, built-in or user-defined, is set only through `task.<name>.period` (milliseconds). Its bounds come only from `limits.tasks.<name>` in the board profile. `telem.period`, `inputs.period` and `taskman.period` are removed; devices ack them `rejected` / `unsupported`.

## Consequences

- The board profile is the single source of truth for every period bound, on the server and the device alike.
- One unit (milliseconds) for every period.
- Configuration keys are slightly longer (`task.telemetry.period` instead of `telem.period`).

## Alternatives considered

- **Keep the short keys for built-in tasks and use `task.*` only for user tasks:** two mechanisms remain, and built-in bounds stay outside the profile.
- **Keep both, with the short keys reading their bounds from the profile and converting units:** removes the bound drift but keeps two keys that can disagree.
