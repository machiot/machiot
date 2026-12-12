# Security policy

## Reporting a vulnerability

Please **do not** open a public issue for security problems.

Report privately through GitHub's **Security → Report a vulnerability** (private vulnerability reporting) on this repository.

Include:
- the affected component (server, dashboard, firmware, protocol) and version,
- steps to reproduce or a proof of concept,
- the impact you expect.

## What to expect

- Acknowledgement within **3 business days**.
- An initial assessment within **10 business days**.
- A fix or mitigation plan agreed with you, then coordinated disclosure. We aim to release fixes for critical issues within 30 days.
- Credit in the release notes, unless you prefer to stay anonymous.

## Supported versions

| Component | Supported |
|---|---|
| Server and dashboard | Latest minor release |
| Firmware | Latest minor release |
| Protocol | Current version N and N−1 |

## Scope

In scope: the server, dashboard, firmware, protocol and official Docker images.

Of particular interest: cross-tenant access, device impersonation, command injection or replay, bypass of pin-safety checks, and OTA signature bypass.

For the threat model and controls, see [docs/security.md](docs/security.md).
