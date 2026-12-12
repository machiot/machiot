# Engineering standards

Every change to Machiot is checked against this list before it merges. If a rule has to be broken, the code says so in a comment that names the limit and how to lift it.

Machiot is built with AI assistance. These rules, the review of every change, and the tests in CI are how it stays code that a person understands and maintains. See [Testing](testing.md) for what CI runs.

## Reliability

- Never hold a lock across a network write or a database query. Copy what you need under the lock, release it, then do the I/O.
- A callback that runs inside a fan-out loop (LISTEN/NOTIFY handlers, periodic sweeps, pub/sub) must not block on any one peer. Per-peer work goes to that peer's goroutine or queue, so one slow client cannot stall the rest.
- A `Send` that drops a message returns an error, never `nil`.
- Every sleep, retry wait and restart back-off can be cancelled: `select { case <-ctx.Done(): case <-time.After(d): }`, never a bare `time.Sleep`.
- Long-lived goroutines take their context from the app's shutdown context, not `context.Background()`.
- Decode errors on stored data are logged, never discarded: a corrupt row must not silently become an empty value.
- No "find a free port" by binding, closing and handing out the number. Pass the open listener on, or bind `:0` in the process that uses it.
- Outbound HTTP uses a client with a timeout, never a bare `http.DefaultClient` or `http.Get`.

## Performance

- Keep database round trips per hot-path message to a minimum: merge setup statements into one `Exec`, and batch inserts.
- To read the latest value, query exactly that (`ORDER BY ts DESC LIMIT 1`, `DISTINCT ON`). Never scan a time window and keep the last row.
- Unauthenticated and public endpoints do bounded, cheap work per request or socket. Results are cached or shared across viewers, not queried per connection on every tick.
- Expensive work that concurrent requests can trigger (builds, downloads) is deduplicated, with `singleflight` or an equivalent.
- A global mutex shared by all tenants is a throughput ceiling. If one is chosen on purpose, a comment says so.
- Firmware size is a tested property: see [Size and performance](firmware/size-and-performance.md).

## Security

- Rate limits and lockouts keyed by client IP honour a `trusted_proxies` setting, so one attacker behind a reverse proxy cannot lock out every user.
- Every artifact that ends up on a device or gets executed has its signature or checksum verified. HTTPS alone is not verification.
- Passwords use argon2id. Secrets are compared in constant time. Every query runs under row-level security. Forms carry CSRF tokens. TLS is 1.2 or newer. Devices pin their CA, and OTA images are signed with rollback.

See [Security](security.md) for the threat model.

## Architecture

- Single-instance assumptions (in-memory lockouts, hubs, connection maps) are enforced in one place, or the code is designed for replicas, and the choice is documented.
- Domain rules (state machines, planners, auth and lockout logic, signing) live in the domain package. HTTP handlers parse the request, call the domain and write the response.
- Each handler takes only the services it uses: no god struct of dependencies.
- No mutable package-level state. State lives in a struct that its owner creates.
- One source of truth for config: no hand-kept defaults map that duplicates the struct, and no code that reads environment variables around the config loader.

## Design (CUPID)

- **Composable:** small units with explicit, minimal dependencies.
- **Unix philosophy:** one job per package or file.
- **Predictable:** GET has no side effects and never blocks on long jobs (POST, then poll). Functions don't silently ignore their inputs.
- **Idiomatic:** follow the language's conventions. Test hooks are injected dependencies, not mutable package variables.
- **Domain-based:** code is named and arranged by the domain, not by technical layer.
