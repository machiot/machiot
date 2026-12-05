# ADR 0024: An MCP server in machiotd

- **Status:** Accepted
- **Date:** 2026-12-05

## Context

Users want AI agents (Claude, Codex, Grok, Gemini, Cursor) to operate their devices. Every major agent speaks the Model Context Protocol, and most take a remote server URL with a bearer token. The REST API already holds the rules: roles, token scopes, the rate limit, audit and validation.

## Decision

- machiotd serves MCP at `POST /mcp`, Streamable HTTP, stateless, with the official Go SDK. On by default (`mcp.enabled`).
- Auth is the existing API tokens. No cookies, and cross-origin browser requests are refused.
- Each tool is a row in a table mapping it to one REST route. The call is served in process through `api.Routes`, so MCP can't drift from REST in permissions or behaviour, and results are the REST JSON.
- Safety is the token's scopes plus the MCP tool annotations (`readOnlyHint`, `destructiveHint`) and the server instructions. There is no server-side confirmation step.
- The server is vendor-neutral. A separate agent skill (`agents/skills/machiot`, open Agent Skills format) carries the workflows.

## Consequences

- A new REST route is not a tool until it gets a row; a test checks that every row hits a real route.
- Each tool call is one API request against the rate limit and in the audit log.
- Agents on hosted platforms (OpenAI, xAI, the Claude API) need machiotd reachable from the internet; desktop installs work with local agents only.

## Alternatives considered

- **A stdio server wrapping the REST API**: one more binary to install and keep in sync. Kept on the roadmap for clients without remote MCP.
- **OAuth**: the MCP standard for remote servers, but more than token auth needs today. On the roadmap.
- **Generating tools from `openapi.json`**: the descriptions would be written for people, not models, and every route would become a tool, including ones agents must not use.
- **MCP resources and subscriptions for live data**: client support is uneven. Tools cover the need.
