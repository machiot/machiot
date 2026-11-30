# Firmware Coding Standard

The firmware follows an adaptation of NASA/JPL's **"The Power of 10: Rules for Developing Safety-Critical Code"** (G. J. Holzmann, 2006), plus IoT-specific practices. Devices drive physical outputs, so a firmware fault can damage equipment. These rules make the firmware's behaviour bounded and analysable.

The rules apply to all code in `firmware/lib/` and `firmware/src/`. Third-party libraries that break them are recorded in [deviations](deviations.md).

## The ten rules

### 1. Simple control flow

No `goto`, `setjmp`/`longjmp` or recursion, direct or indirect.

*Enforced by:* clang-tidy `misc-no-recursion` for recursion, and `firmware/scripts/check_banned.sh` (run in CI) for `goto` and `setjmp`/`longjmp`.

### 2. Every loop has a fixed upper bound

Every loop must have a bound a static checker or reviewer can see. Retry, parse and reconnect loops use explicit maximum counts. Work per scheduler tick is bounded; nothing in `loop()` waits indefinitely.

```cpp
// Good
for (uint8_t i = 0; i < kMaxRetries && !ok; ++i) { ok = tryConnect(); }

// Bad
while (!tryConnect()) {}
```

### 3. No dynamic memory allocation after initialisation

All memory is allocated before `Runtime::begin()` returns. After that, no allocation happens in our code.

- Banned in library code: `new`, `delete`, `malloc`, `free`, Arduino `String`, `std::vector`, `std::string`, `std::map` and any other allocating container.
- ArduinoJson 7 runs on a **fixed-pool custom allocator** sized at init.
- Buffers have compile-time sizes in `iot_config.h`.

*Enforced by:* a CI grep for banned identifiers in `firmware/lib/`, plus code review.

### 4. Short functions

No function longer than about **60 lines** (one printed page) of code.

*Enforced by:* clang-tidy `readability-function-size` (`LineThreshold: 60`).

### 5. Assertions: at least two per function on average

Assertions check preconditions, postconditions and invariants. They stay enabled in release builds.

`IOT_ASSERT(cond)` does **not** halt. On failure it:
1. logs the file and line (debug builds only),
2. drives every output to its **fail-safe** value,
3. writes the fault to persistent storage (reported as `asr` in `stats` and `reset: "assert"` in the next `hello`),
4. reboots.

```cpp
Result Pins::write(uint8_t pin, uint8_t value) {
    IOT_ASSERT(pin < kMaxPins);
    IOT_ASSERT(value <= 1);
    ...
}
```

### 6. Data at the smallest possible scope

No mutable global variables. The board objects and the device state are function-local statics in the board's `main.cpp`. Module state lives inside classes that `Device` and `Runtime` own.

### 7. Check every return value; validate every parameter

- HAL and transport calls return `Result` (a small enum or struct, never an exception). Callers must handle it. `Result` is marked `[[nodiscard]]`.
- Every value that came from the network is validated before use: type, range, pin validity against the board profile.
- Ignoring a return value requires an explicit `(void)` cast and a comment explaining why.

### 8. Limited preprocessor use

Macros are allowed only for:
- transport and feature selection (`IOT_TRANSPORT_*`, `IOT_FEATURE_*`), defaulted in one header, `iot_config.h` (the board comes from the PlatformIO env's `custom_profile` and the generated `iot_board_profiles.h`),
- `IOT_ASSERT` and logging macros, which need `__FILE__`/`__LINE__`.

No token pasting, no variadic macros other than logging, no macros that act as functions. Use `constexpr` and `inline` functions instead.

### 9. Restricted pointer use

- At most one level of dereference in an expression. No pointer arithmetic on non-buffer data.
- **Deviation from the original rule (no function pointers):** command handlers and scheduler tasks need callbacks. They are allowed only through **fixed-size tables** (`kMaxCommands`, `kMaxTasks`) that are filled during `begin()` and frozen afterwards. Registering after `begin()` fails with an assertion.

### 10. All warnings, zero tolerance, and static analysis

- Compile with `-Wall -Wextra -Werror` (plus `-Wshadow -Wconversion` on core code).
- **cppcheck** runs on every firmware env, and **clang-tidy** on the `native` env. Both run on every pull request. Findings block the merge.

## C++ subset

| Allowed | Not allowed |
|---|---|
| Classes, `constexpr`, `enum class`, templates for fixed-size containers | Exceptions (`-fno-exceptions`) |
| References, `const` by default | RTTI (`-fno-rtti`), `dynamic_cast` |
| Fixed-width integer types (`uint8_t`, `int32_t`, …) | `int`/`long` where size matters |
| Virtual functions at module boundaries (transport, HAL) | Virtual calls inside hot paths (per-tick loops, codec) |
| `std::array`, `std::optional`-like value types | Allocating STL containers |

## IoT practices

### Time

- Measure intervals with rollover-safe subtraction: `if (now - start >= interval)`. Never compare absolute `millis()` values; `millis()` wraps after about 49.7 days.
- Wall-clock time comes from the server clock offset in the `hello` reply. The firmware does not depend on NTP.

### Watchdog and brownout

- The hardware watchdog is enabled. It is fed from the main loop, the ESP32 real-time task and the OTA download pump, so a stuck task resets the device.
- The reset reason is reported in the next `hello`.

### Fail-safe by default

Outputs go to their fail-safe values on boot, on link loss, on assertion failure and during OTA. Desired values are restored only after the server handshake.

### Inputs

Digital inputs are debounced (`inputs.debounce`) and events are rate-limited per pin (`events.max_rate`), so a noisy line cannot flood the network.

### Secrets

- Credentials are never logged, at any level.
- The `minimal` preset compiles logging out. Other builds keep error logs (`IOT_LOG_LEVEL` 1).
- Secrets are stored in the platform's persistent store (NVS, LittleFS, flash emulation) and never in source code.

### Non-blocking

No `delay()` in library code. Long operations (connecting, OTA download) are state machines advanced by scheduler ticks.

## Naming and layout

- Types: `PascalCase`. Functions and variables: `camelCase`. Constants: `kPascalCase`. Macros: `IOT_UPPER_CASE`.
- One class per header where practical; headers in `include/`, sources in `src/` inside each library.
- Every public function has a one-line comment stating its preconditions if they are not obvious from the types.

## Review checklist

- [ ] No allocation after `Runtime::begin()`
- [ ] Every loop bounded
- [ ] Every `Result` handled
- [ ] Network input validated
- [ ] Assertions on preconditions
- [ ] No `delay()`, no blocking waits
- [ ] Outputs fail safe on every error path
- [ ] Size report within budget
