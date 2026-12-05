# MCP

machiotd serves the [Model Context Protocol](https://modelcontextprotocol.io) at `POST /mcp` (Streamable HTTP, stateless). Any MCP client can then list your devices, switch pins, write and deploy loops, read telemetry and run rollouts. It is on by default; `mcp.enabled: false` turns it off ([configuration](configuration.md#mcp)).

## Access

Create an API token on the dashboard (**API tokens** page) and send it as `Authorization: Bearer iot_...`. The token's scopes and its user's role decide which tools work, exactly as for the [REST API](api.md). A tool the token may not use returns `HTTP 403: {"code": "insufficient_scope", ...}`.

| To let an agent… | Scopes | Role |
|---|---|---|
| Look only | `devices:read`, `telemetry:read` | Viewer |
| Switch pins, edit and run loops, use I²C | + `commands:write` | Operator |
| Deploy firmware, run rollouts | + `ota:write` | Operator |
| Acknowledge alerts | + `devices:write` | Operator |
| Provision and delete devices | + `devices:write` | Admin |

`/mcp` itself needs `devices:read`: a token without it gets HTTP 403 before any tool runs. `check_loop` only compiles, but needs Operator and `commands:write` (REST serves it as `PUT .../loop?dry_run=1`).

Give an agent the smallest token that does the job. Each tool call is served as a request to the matching REST route, so it counts against `limits.api_requests_per_min` and is in the audit log under the token's user, like a REST call (`send_command` makes a second request when it reads the command back after the ack). `/mcp` takes bearer tokens only, no cookie, and refuses cross-site browser requests. Its DNS-rebinding guard answers 403 to a request that arrives on a loopback address with a non-loopback `Host` header, so a reverse proxy that connects to machiotd over loopback and forwards the public `Host` cannot reach `/mcp`.

## Tools

| Area | Tools |
|---|---|
| Devices | `list_devices`, `get_device`, `create_provisioning_token`, `delete_device` |
| Pins and commands | `get_pins`, `send_command`, `list_commands`, `get_command` |
| Telemetry | `list_telemetry_keys`, `get_telemetry` |
| Loops | `loop_guide`, `get_loop`, `check_loop`, `save_loop`, `run_loop`, `stop_loop`, `set_loop_param`, `delete_loop` |
| Deploys | `deploy_device`, `get_deploy` |
| I²C | `get_i2c_bus`, `set_i2c_bus`, `disable_i2c_bus`, `list_i2c_devices`, `attach_i2c_device`, `detach_i2c_device`, `configure_i2c_device`, `write_display_text` |
| Alerts | `list_alerts`, `ack_alert` |
| Firmware and rollouts | `list_firmware`, `get_firmware`, `create_rollout`, `list_rollouts`, `get_rollout`, `list_rollout_jobs`, `cancel_rollout` |

Results are the REST API's JSON. Tools that change something are marked `destructiveHint`, so clients that ask before such calls will ask. `send_command` waits up to 10 s for the first status other than `pending`; if the device has not answered by then, it returns the command as `pending` with a note to check later with `get_command` (do not resend).

Not available over MCP: users, API tokens and 2FA (browser only), firmware upload, the USB flasher endpoints and the live socket.

## Clients

These are examples; any MCP client that supports Streamable HTTP and a bearer header works. Replace `https://iot.example.com` with your `server.public_url` (desktop mode: `http://localhost:8444`, the loopback plaintext listener `server.local_addr`; MCP clients reject the HTTPS listener's private-CA certificate) and keep the token in the `MACHIOT_TOKEN` environment variable.

**Claude Code**: install the plugin, which adds the server and the `machiot` skill:

    export MACHIOT_URL=https://iot.example.com MACHIOT_TOKEN=iot_...
    claude plugin marketplace add machiot/machiot
    claude plugin install machiot@machiot

Or add only the server:

    claude mcp add --transport http machiot https://iot.example.com/mcp --header "Authorization: Bearer $MACHIOT_TOKEN"

**Claude Desktop**: `claude_desktop_config.json`, through the `mcp-remote` bridge:

```json
{ "mcpServers": { "machiot": {
  "command": "npx",
  "args": ["-y", "mcp-remote", "https://iot.example.com/mcp", "--header", "Authorization: Bearer ${MACHIOT_TOKEN}"],
  "env": { "MACHIOT_TOKEN": "iot_..." } } } }
```

**Codex CLI**: `~/.codex/config.toml`, and copy the skill with `cp -r agents/skills/machiot ~/.agents/skills/`:

```toml
[mcp_servers.machiot]
url = "https://iot.example.com/mcp"
bearer_token_env_var = "MACHIOT_TOKEN"
```

**Gemini CLI**: `~/.gemini/settings.json`:

```json
{ "mcpServers": { "machiot": { "httpUrl": "https://iot.example.com/mcp",
  "headers": { "Authorization": "Bearer iot_..." } } } }
```

**Cursor**: `~/.cursor/mcp.json`:

```json
{ "mcpServers": { "machiot": { "url": "https://iot.example.com/mcp",
  "headers": { "Authorization": "Bearer ${env:MACHIOT_TOKEN}" } } } }
```

**OpenAI Responses API** (the server must be reachable from the internet):

```json
{ "type": "mcp", "server_label": "machiot", "server_url": "https://iot.example.com/mcp",
  "authorization": "iot_...", "require_approval": "always" }
```

**xAI API (Grok)**: remote MCP tool:

```json
{ "type": "mcp", "server_label": "machiot", "server_url": "https://iot.example.com/mcp",
  "authorization": "iot_..." }
```

**Claude API** (MCP connector, beta header `anthropic-beta: mcp-client-2025-11-20`): `"mcp_servers": [{"type": "url", "name": "machiot", "url": "https://iot.example.com/mcp", "authorization_token": "iot_..."}]` together with `"tools": [{"type": "mcp_toolset", "mcp_server_name": "machiot"}]`.

Clients without MCP can use the REST API and its OpenAPI document at `/api/v1/openapi.json`.

## The machiot skill

`agents/skills/machiot` teaches an agent the workflows: checking a device before acting, writing loops, troubleshooting, reading telemetry. It is in the open Agent Skills format: the Claude Code plugin installs it, and Codex reads it from `~/.agents/skills`.
