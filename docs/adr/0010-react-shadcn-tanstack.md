# ADR 0010: React, Vite, shadcn/ui and TanStack Query for the dashboard

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

The dashboard needs a free, modern component kit with no licence risk for open source, themeable per organisation for SaaS, and good handling of live data.

## Decision

Use **React + TypeScript + Vite**, **shadcn/ui** on Tailwind, **TanStack Query** for server state and **TanStack Router** for routing. The API client is generated from OpenAPI.

## Consequences

- shadcn components are copied into the repo, so they are fully owned and restyleable.
- TanStack Query's cache is updated directly from the live WebSocket.
- Generated types keep frontend and server in sync.

## Alternatives considered

- **Mantine:** complete and fast to build with, harder to restyle deeply.
- **Ant Design Pro:** heavy, distinctive look.
- **MUI:** the best admin templates and data grid features are paid.
- **Refine:** may be useful later if CRUD screens become repetitive.
