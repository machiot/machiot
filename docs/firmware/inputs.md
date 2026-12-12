# Input sampling

The built-in `sample_inputs` task (period `task.sample_inputs.period`, default 10 ms, budget 500 µs) reads
every configured input pin through `Device`, with the same `PinHal.read` as `pin.read`.

The sampler tracks up to `IOT_SAMPLER_PINS` pins (build flag, default `IOT_MAX_PINS`, 48; the ESP8266 envs build with `IOT_MAX_PINS=18` to
fit RAM). `Runtime::begin` fails if the board profile has more pins than that.

- **Digital pins** (`input`, `input_pullup`, `input_pulldown`): any non-zero reading is 1. A new level must
  hold for `inputs.debounce` ms before it counts. Each debounced change is stored, so `state` shows it, and
  sent as `event {p, v, k: "change"}`.
- **ADC pins:** the reading is stored every scan. With `adc.threshold.<pin>` set, each debounced change of
  side (`reading >= threshold`) is sent as `event {p, v: reading, k: "threshold"}`.
- **First sample:** configuring a pin, or changing its mode, arms it without an event.
- **Rate limit:** at most `events.max_rate` events per pin per second. The limit can hold a change back, but
  it is not lost: when the second ends, the current level goes out if it differs from the last one sent. A
  held-back threshold event is dropped.
- **Sending:** events wait in a queue of 8 and go out after each scheduler pass while the link is ready. When
  the link is down they are discarded; `state` after the next hello carries the levels.

Besides threshold events, the `telemetry` task sends every ADC pin's reading every `task.telemetry.period` (default 30 s) as `telem` `adc.<pin>`. The pins page shows that value, and charts plot it next to the `pin.<pin>` events.

## Trigger watchers

The loop's `T_EDGE` and `T_THRESH` nodes use up to 16 watchers (`Sampler::watchEdge`, `watchLevel`).
- An edge watcher fires on each debounced change.
- A level watcher fires when a reading crosses its own level. That level is independent of
  `adc.threshold.<pin>`.

Fired flags are cleared when the loop reads them.
