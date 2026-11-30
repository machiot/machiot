# ADR 0016: Cooperative scheduler and configurable task manager

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Users need visibility into device CPU, cycle time and latency, and the ability to tune behaviour remotely.

## Decision

All firmware work runs as tasks in a fixed-size cooperative scheduler. The scheduler measures each task and reports metrics in `stats` messages. Metric groups, report interval and task periods (within firmware-defined bounds) are configurable through `config.set`. See [task manager](../firmware/task-manager.md).

## Consequences

- Built-in and user tasks are measured the same way.
- Satisfies the coding standard's bounded-work rules.
- Tasks must cooperate: long work is split into steps.

## Alternatives considered

- **Ad-hoc `loop()` code:** nothing to measure consistently.
- **FreeRTOS tasks everywhere:** not available on every v1 board.
