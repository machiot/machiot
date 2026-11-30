# Adding a Transport

A transport carries [protocol](../protocol.md) envelopes between devices and the server. Envelopes and their meaning never change between transports, so adding one means writing an adapter on each side and nothing else.

## What a transport must provide

Write a **binding** section for the protocol document first, covering the same items as the existing bindings ([protocol §7](../protocol.md#7-transport-bindings)):

- how a device authenticates (device ID and secret, over TLS),
- how envelopes are framed in each direction,
- how the handshake (`hello` exchange) happens,
- how liveness and offline detection work,
- maximum message size and batching rules, if any.

The transport must preserve the protocol's guarantees: commands may be delivered more than once (the device dedupes by `id`), and the device must be scoped to its own messages only.

## Server side

Create `server/internal/transport/<name>/` and export an `fx.Module`. The adapter:

1. Accepts connections or requests and authenticates the device through the `devices` service.
2. Decodes wire data with the configured `msg.Codec` into `msg.Message` values.
3. Hands each message to the gateway and registers a session for outbound delivery.

The interfaces it works with (`server/internal/transport`):

```go
// Implemented by the adapter: one per connected device.
type Session interface {
    Device() devices.Device                         // as authenticated at connect
    Send(ctx context.Context, e msg.Envelope) error // encode and deliver downlink; ErrClosed once gone
    Close(reason string) error                      // used for revocation; Disconnect follows
}

// Provided by the gateway. Per session: Connect, then Receive serially, then
// Disconnect exactly once (only if Connect returned nil). An error from
// Connect or Receive closes the connection.
type Gateway interface {
    Connect(ctx context.Context, s Session) error
    Receive(ctx context.Context, s Session, e msg.Envelope) error
    Disconnect(s Session, reason string)
}
```

The gateway gets the organisation from `s.Device().OrgID`. A reconnecting device's new session can connect before the old one's `Disconnect`, so the gateway compares sessions, not device IDs. The MQTT adapter (`server/internal/transport/mqtt`) is the reference implementation.

Rules:
- No domain logic in the adapter. It moves envelopes; the gateway and domain modules decide what they mean.
- Enforce the size limit (`limits.max_envelope_bytes`) before decoding. The gateway applies the per-device rate limit to every transport.
- Add a `transport.<name>.enabled` key and any settings to [configuration](../server/configuration.md).
- Wire it into `machiotd serve` by adding its module to `app.Options` (`server/internal/app/app.go`) after `gateway.Module`. Take `transport.Gateway` from Fx and register the listener in an `fx.Invoke` with an `OnStart`/`OnStop` hook, as `transport/mqtt/module.go` does; that order makes the transport start after the gateway and stop before it, so every `Disconnect` reaches the gateway while the database is open. Do nothing when `transport.<name>.enabled` is false.

`server/internal/transport/ws` is the smallest complete example: authentication on the upgrade, `msg.Codec` decode, `transport.Session` with `Send`/`Close`, liveness pings, and a `Close` that ends every connection on stop. An adapter that rides the HTTP server, as `ws` does, must close its upgraded connections itself, because `http.Server.Shutdown` does not track them.

`server/internal/transport/httppoll` shows a transport without a connection: it keeps a virtual `transport.Session` per device from `hello` until `devices.offline_after` passes without a request, queues downlinks for the next poll, and uses `transport.AuthenticateHTTP` like `ws`. Its stop hook runs before the HTTP server's `Shutdown`, because a waiting long-poll would hold `Shutdown` for its whole `wait`.

## What the gateway does

The adapter only moves envelopes; `server/internal/gateway` decides what they mean, the same way for every transport:

- **Handshake.** The first message on a connection must be `hello`. The reply (`seq` 1 of the connection) carries the server time, the accepted protocol version and the full desired state, followed by every pending command. An unsupported `v` or `hello.proto` gets an `ack` with `rejected`/`unsupported_version`, then the connection is closed.
- **One session per device.** `Connect` makes the new session the device's current one. The older session's next `Receive` returns an error (close it) and its `Disconnect` is ignored. Online is set by `hello`, offline by the current session's `Disconnect`.
- **`Receive` returns an error, and the adapter closes the connection,** for: a replaced session; a non-`hello` before the hello reply; an unsupported version; a malformed `hello`; a database error.
- **`Receive` returns nil and drops the message** for: over the per-device rate limit (`limits.device_msgs_per_sec`, `limits.device_burst`); a duplicate envelope ID within 10 minutes (every type except `hello` and `ack`); a malformed body of any other type; an `ack` for an unknown, already acked or invalid command; unknown types ([protocol §6.5](../protocol.md#65-versioning)). Valid `telem`, `stats` and `i2c` messages are stored, not dropped.
- **Downlink.** Commands go out after the hello reply, when a command is created, and from a 5 s retry sweep until acked or expired. Every downlink envelope has `ts` = server time and the connection's next `seq`. Revoking a device calls `Session.Close("revoked")`.

## Firmware side

A transport is a class in the board's HAL library (`firmware/lib/IotHal<Board>/`). It is not a separate library. `Mqtt`, `Ws` and `Http` in `iot_hal_esp32.h` are the references; [porting a board](../firmware/porting-a-board.md) describes how `main.cpp` uses one.

| Member | Responsibility |
|---|---|
| `begin(creds, caPem, deliver, ctx)` | Store the credentials and the callback; returns `Result` (`Ok`, `Invalid`, `NoSpace` or `Frozen`). No allocation afterwards. |
| `poll(nowMs, jitter)` | Called once per main-loop pass, before `Runtime::loop()`. Keep the connection, reconnect with `iot::Backoff`, and hand each inbound envelope to `deliver` (which calls `Runtime::receive`) through an `iot::Inbox`. Never block. |
| `link()` | Returns the `Link` struct from `iot_runtime.h`: `connected(ctx)` and `send(ctx, data, len)`. `send` returns false when the envelope was not queued, and must not call `receive`. |

Select the transport with an `IOT_TRANSPORT_<NAME>` flag in `iot_config.h` (the board's `main.cpp` checks that exactly one is 1), and add a PlatformIO env that sets it.

Rules:
- Follow the [coding standard](../firmware/coding-standard.md): bounded loops, no allocation after `begin()`, every `Result` checked.
- Reconnect with exponential backoff and jitter; `iot::Backoff` (`iot_mqtt.h`) is the helper.
- Add the flag to [size and performance](../firmware/size-and-performance.md).
- Any third-party library that breaks the coding standard needs an entry in the [deviations register](../firmware/deviations.md).

## Tests

- Add the transport to `machiotsim`, so end-to-end, load and chaos tests cover it.
- Add server integration tests for authentication, ACL scoping, handshake and offline detection.
- Add the transport to the firmware build matrix and record its size cost.
- The conformance vectors need no changes: they test envelopes, not transports.

## Document

- Add the binding to [protocol §7](../protocol.md#7-transport-bindings).
- Add an ADR explaining why the transport was added.
- Update the transports and boards lists in the [roadmap](../roadmap.md).
