# Loops

A loop is a small program a device runs on its own, online or offline. It is drawn on the dashboard as a node
graph. The server checks the graph against the [format](#format) and compiles it to C++, which goes into the device's
firmware image (see [how a loop reaches a device](#how-a-loop-reaches-a-device)). The [user guide](#user-guide) shows how to build and run one.

## User guide

The **Loop** tab of a device with the `loop` cap (ESP32 DevKit, ESP8266 NodeMCU) holds its loop. The loop is compiled into the device's firmware and flashed over the air.

**Build it.** Operators and above get the palette on the left. Click a node type to add it, then drag from
an output to an input to wire them. A wire whose types do not fit is refused while you drag: a number
cannot feed a boolean input, a `REMOTE_OK` takes only a `REMOTE`, and an `I2C_OK` only an `I2C_RD`. Select
a node to edit its label and params in the inspector. A **Send event** or **Send telemetry** node needs a
`name` (`door_open`, `tank_level`): the device sends its values under that name, so the charts and
telemetry keys show it. Its pin picker greys out the pins that cannot take the
mode the node needs. **Delete node** in the inspector removes the selected node with its wires. Backspace or
Delete on the canvas does the same.

**Validate, save and deploy.**
- **Validate** compiles the canvas on the server without storing it, and answers `Valid: <bytes> bytes`
  (the size of the generated code).
- **Save** compiles and stores it, and answers `Saved`. The device gets nothing until a deploy.
- **Deploy** saves it, builds it into the device's firmware with the recipe of its last deploy (Pins left
  out: a loop build owns the pins), and flashes it over the air. The stages (queued, building, signing,
  flashing, verifying, done) and the build log show above the canvas. A failed deploy shows its error and
  leaves the device on its previous image. A deploy still unfinished 60 minutes after it started fails with
  `timeout`.
- All three first check that every required input is wired, and send nothing until it is. A missing input
  is listed as `input <name> is not wired`.
- Problems are listed above the canvas, and each named node is outlined in red. This covers the server's
  compile errors from a validate, a save or a deploy.
- Warnings, such as a cycle of `REMOTE` sources across devices, are listed after the result as
  `Warning: <node>: <msg>`. They do not stop a deploy.
- The device's recipe itself (features, transport, log, build key) is set on the **Firmware** tab, which
  can also build the saved loop in.

**Examples.** **Examples** (operators and above) lists 20 ready-made loops, from Blink to a proportional heater.
Between them they use every node type, and each card lists the nodes it uses. Each one is put on this device's board pins, on
the onboard LED where there is one and away from boot-strap and I2C pins. **Use** puts it on the canvas in place
of what is there, asking first if the canvas has unsaved changes. The result lists the pins it chose, so you can
check them against your wiring. Change a pin in the inspector, then save or deploy as usual. **Follow another device**
leaves its `REMOTE` source empty: pick the device and pin in the inspector before it compiles. The examples live in
`web/src/features/loop/examples.ts`.

**Export and import.** **Export** downloads the canvas as it stands, saved or not, as `<device>-loop.json`:
`{"format": "machiot-loop", "version": 1, "board": "<board id>", "graph": {…}}`, where `graph` is the
`PUT /loop` body. Viewers can export too. **Import** (operators and above) puts a loop file, or a bare graph,
on the canvas in place of what is there. It asks first if the canvas has unsaved changes. A file that is not a
loop is refused and the canvas stays as it was. A file from a newer version is refused with a note to update.
A file made for another board imports with a warning: validate it to see its pin problems. Nothing is stored
until **Save** or **Deploy**.

**Status.** The badge shows:

| Badge | Meaning |
|---|---|
| `running` | The device runs this loop |
| `stopped` | The device has this loop built in, stopped; its outputs are at their fail-safe values |
| `not deployed` | The graph was saved since the last deploy (banner: "Edited since last deploy") |
| `pending deploy` | Deployed, but the device has not reported the new image yet, for example while it is offline |
| `faulted: <r>` | The loop stopped with a fault and its outputs are at their fail-safe values |
| `redeploy needed` | The device runs the old loop VM firmware. The banner's **Rebuild and flash** builds the saved loop in |

**Stop and Run.** **Stop** stops the loop built into the image and puts its outputs at their fail-safe
values. **Run** starts it again. Neither needs a deploy. A loop image has no pin commands: the Pins tab
shows the pins read-only, and the server refuses pin commands with `409 feature_absent`. To drive pins by
hand again, deploy a recipe with Pins and without the loop from the Firmware tab. A loop saved for the first
time is stored with Run on, so it starts as soon as the device runs its image.

**Live values.** While the loop runs each I/O node shows its pin's value, each emit node its last value, and each
`PARAM` its current value. Pins that the loop drives update when the device reports them, which can lag
behind the loop.

**Parameters.** Each deployed `PARAM` gets a field above the canvas, bounded by its min and max. **Set** changes
it on the device at once, with no deploy, and the value is kept across deploys and restarts.

**Remote sources.** A `REMOTE` node reads another device of the organisation. In the inspector, choose
the device, then one of its pins or one of its loop's labelled `EMIT_EVT` nodes. A `REMOTE_OK` after it is
true while that value is fresh. While the source is stale, the `REMOTE` holds its last value or gives its
fallback. When the source device reconnects, the server sends its current pin values and last emitted
values again, so the `REMOTE` is fresh at once, even if nothing has changed.

**Roles.** Viewers see the graph, the status, the problems and the live values, read-only. Operators and
above edit, validate, save, deploy, stop and run, and set parameters. A revoked device is read-only for
everyone.

## Format

The opcode numbers and per-opcode shapes are defined once, in `spec/loop/opcodes.json`.
- The Go package `loopfmt` carries the same table, and a test fails if the two drift.
- The firmware header `firmware/lib/IotCore/include/iot_loop_ops.h` is generated from it with
  `go run ./loopfmt/cmd/loopheader -o firmware/lib/IotCore/include/iot_loop_ops.h`.

### Node table

A loop is a table of 1 to 64 nodes. Node *i* writes slot *i*. Each input index is less than the node's own index, so the table is acyclic and runs in order. Every slot holds an `int32`. Each node has an opcode, a flags byte, up to three input slots (`0xFF` = not connected) and two parameters. `MAP` ranges and `PARAM` min/max pack two `int16` into one parameter, with lo in the low 16 bits.

`loopfmt` packs the table into 16-byte node records (`blob.go`, which the loops service keeps). The device never decodes that form: the generated source carries the same table as `kMeta`, and the loop id comes from that source.

### Flags

| Bits | Opcodes | Meaning |
|---|---|---|
| `0x03` | `DIN`, `T_EDGE` | Pull: 0 none, 1 up, 2 down (3 is invalid) |
| `0x04` | `T_EDGE`, `T_THRESH` | Rising edge / upward crossing |
| `0x08` | `T_EDGE`, `T_THRESH` | Falling edge / downward crossing (at least one of `0x04`, `0x08`) |
| `0x01` | `REMOTE` | When not fresh: output p0 (fallback). Clear: hold the last value |
| `0x01` | `I2C_RD`, `I2C_WR` | Raw: no register byte, for chips without registers (PCF8574). reg must be 0 |
| `0x01` | `I2C_DISP` | Backlight on (HD44780 LCD) |

Every other opcode has flags 0.

### Opcodes

"In" is required inputs plus optional ones. Parameters an opcode does not use must be 0.

| Code | Op | In | Params | Pin (p0) |
|---|---|---|---|---|
| 1 | `CONST` | 0 | p0 value | |
| 2 | `DIN` | 0 | p0 pin | `input`, `input_pullup` or `input_pulldown`, from the pull flags |
| 3 | `AIN` | 0 | p0 pin | `adc` |
| 4 | `DOUT` | 1 | p0 pin, p1 fail-safe 0/1 | `output` |
| 5 | `PWM` | 1 | p0 pin, p1 Hz (0 = profile default) | `pwm` |
| 6–8 | `AND`, `OR`, `XOR` | 2 + 1 optional | | |
| 9 | `NOT` | 1 | | |
| 10–12 | `LT`, `GT`, `EQ` | 2 | | |
| 13–16 | `ADD`, `SUB`, `MUL`, `DIV` | 2 | | |
| 17 | `CLAMP` | 1 | p0 lo, p1 hi | |
| 18 | `MAP` | 1 | p0 in range, p1 out range (packed) | |
| 19–21 | `TON`, `TOF`, `TP` | 1 | p0 ms | |
| 22 | `CTU` | 1 + reset optional | p0 upper limit | |
| 23 | `SR` | 2 (set, reset) | | |
| 24–25 | `RISE`, `FALL` | 1 | | |
| 26 | `HYST` | 1 | p0 lo, p1 hi | |
| 27 | `T_EDGE` | 0 | p0 pin | as `DIN` |
| 28 | `T_THRESH` | 0 | p0 pin, p1 level | `adc` |
| 29 | `T_TICK` | 0 | p0 ms | |
| 30 | `T_BOOT` | 0 | | |
| 31 | `PARAM` | 0 | p0 default, p1 min/max (packed) | |
| 32 | `REMOTE` | 0 | p0 fallback | |
| 33 | `REMOTE_OK` | 1 (a `REMOTE` node) | | |
| 34 | `EMIT_EVT` | 1 | | |
| 35 | `EMIT_TELEM` | 1 | | |
| 36 | `I2C_RD` | 0 | p0 target, p1 read period ms (10..60000) | |
| 37 | `I2C_OK` | 1 (an `I2C_RD` node) | | |
| 38 | `I2C_WR` | 1 | p0 target | |
| 39 | `I2C_DISP` | 1 | p0 display target | |

An I2C target (p0) packs `addr | reg << 8 | fmt << 16`. addr is 0x08..0x77, reg is 0..255, and fmt is 0 `u8`,
1 `s8`, 2 `u16be`, 3 `s16be`, 4 `u16le` or 5 `s16le`. Bit 7 and bits 20–31 are 0. `I2C_WR` writes `u8`,
`u16be` or `u16le`.

An `I2C_DISP` target (p0) packs `addr | driver << 8 | line << 12`: `addr` is `0x08..0x77`, `driver` is `0` (`hd44780`) or `1` (`ssd1306`), and `line` is `0..3` (`hd44780`) or `0..7` (`ssd1306`). Bit 7 and bits 16–31 are 0.

The reference for each opcode's behaviour is the VM in `loopfmt/vm.go`.

### Validation

The server rejects a loop unless all of these hold:
- The table has 1–64 nodes, and every opcode is known.
- Required inputs are connected and optional ones are connected or `0xFF`. Every other input is `0xFF`, and
  every connected input comes from an earlier node. `REMOTE_OK`'s input is a `REMOTE` node. `I2C_OK`'s input is an `I2C_RD` node.
- Flags use only the bits listed for the opcode, as above.
- Unused parameters are 0.
  - `DOUT` fail-safe is 0 or 1.
  - `CLAMP` and `HYST` have lo ≤ hi.
  - Timer and tick times are at least 1 ms.
  - The `CTU` limit is at least 1.
  - `PARAM` min ≤ max, with its default between them.
  - `MAP` ranges may be reversed, to invert.
  - A `PWM` frequency is 0 or within the board's PWM range.
  - An I2C target has an address in 0x08..0x77, a format 0..5 (`I2C_WR`: `u8`, `u16be`, `u16le`), reg 0 when raw,
    and zero reserved bits. An `I2C_RD` period is 10..60000 ms. An `I2C_DISP` target has an address in `0x08..0x77`, driver `0..1`, line `0..3` (`hd44780`) or `0..7` (`ssd1306`), and zero reserved bits.
- Pins:
  - Each pin exists, is not reserved, and allows the mode the node needs.
  - Each pin has one mode across the program, so a pin is read or driven, never both.
  - Each output pin has one driver.
  - A loop with I2C nodes uses none of the board's SDA/SCL pins in a pin node (`reserved_pin`). On a board without
    the `i2c` cap, I2C nodes are `unsupported`.
- At most 8 `PARAM`, 8 `REMOTE`, 4 `EMIT_EVT` + `EMIT_TELEM`, 16 `T_EDGE` + `T_THRESH`, and 8 `I2C_RD` + `I2C_WR` + `I2C_DISP` nodes.

`loopfmt.Validate` reports every failure with the node index, for example
`node 3: input 0 must come from an earlier node, not node 5`.

## Scan

The reference interpreter is `loopfmt.VM`. The scan vectors in `spec/loop/scan-*.json` pin down its behaviour,
and the generated firmware and `machiotsim` must pass the same files.

Each scan evaluates nodes 0 to count−1 once, in order. A node reads the slots of earlier nodes, as they were
written in this scan.
- **Values:**
  - Any non-zero input counts as 1.
  - `ADD`, `SUB` and `MUL` saturate at the `int32` limits.
  - `DIV` truncates toward zero, gives 0 for a zero divisor, and saturates `MinInt32 / −1`.
  - `MAP` truncates and does not clamp; outside its input range it extrapolates.
  - `XOR` over three inputs is odd parity.
  - `PWM` duty is clamped to 0–1000.
- **Outputs:** `DOUT` and `PWM` write on the first scan and then only when the value changes. `EMIT_EVT` works
  the same way: it sends `{node, name, value}` on the first scan and on each change. `EMIT_TELEM` values are read
  when the device builds a telemetry report.
- **Time:** timers compare `uint32` milliseconds (`now − start ≥ p0`), so they work across a rollover and do not
  depend on the scan period.
  - `TON` is 1 once in0 has been 1 for p0 ms.
  - `TOF` is 0 once in0 has been 0 for p0 ms. It starts at 0.
  - `TP` gives a p0 ms pulse from a rising edge. It checks expiry before a new edge and ignores edges while it
    runs.
  - `T_TICK` starts its period on the first scan, is 0 there, and restarts the period from each scan that
    fires.
- **State:** all node state is zero when a loop starts, and the previous input starts at 0. So a high input on
  the first scan is a rising edge for `RISE`, `TP` and `CTU`.
  - `T_BOOT` is 1 on the first scan only.
  - `CTU` counts and then resets, so reset wins, and it saturates at p0.
  - `SR` sets and then resets, so reset wins.
  - `HYST` starts at 0.
- **Triggers:** each `T_EDGE` and `T_THRESH` node has its own sampler watcher. The node is 1 for the scan in
  which a fired bit matches its direction flags (`flags >> 2`).
- **Parameters:** `PARAM` starts at p0. `loop.param` changes it within min..max; a value outside is
  `out_of_range`.
- **Virtual press:** `loop.force` holds a pin the loop reads (`DIN`, `AIN`) at a value, like pressing the
  real button. The forced level goes through the sampler: debounce, change events, `T_EDGE` and `T_THRESH`
  all see it. `loop.force` without `v` lets go. Forces are not saved: a loop restart, `loop.stop` or a dropped
  link releases them all. Panels use it for a control whose pin the loop reads on a loop build.
- **Remote inputs:** a `REMOTE` starts not fresh, with p0 as its value.
  - `loop.in` with `ok: 1` sets the value and marks it fresh.
  - `ok: 0` keeps the value and marks it not fresh.
  - When the link drops, every `REMOTE` becomes not fresh.
  - While not fresh, a hold `REMOTE` outputs its last value, a fallback one (flag `0x01`) outputs p0, and
    `REMOTE_OK` is 0.
- **I2C:** the scan never waits on the bus. Reads are latched before it, like pin levels.
  - `I2C_RD` outputs its last good reading, 0 until the first. `I2C_OK` is 1 when that node's last read succeeded.
  - `I2C_WR` clamps in0 to 0..255 (`u8`) or 0..65535 and reports it on the first scan and on change, like
    `DOUT`. The device writes it before the next scan.
  - `I2C_DISP` outputs its input `in0` and emits raw I2C packets through the generic `ScanResult::raw` buffer when `i2cReady` is set; display initialization and formatting are generated per loop in `loop_gen.cpp` rather than shipped in `IotCore`.

### Scan vectors

A vector is one program and a list of scans:

```json
{
  "name": "what it shows",
  "board": "esp32-devkit",
  "nodes": [ { "op": "DIN", "flags": 1, "in": [], "p": [4, 0] } ],
  "scans": [
    { "t": 0, "levels": { "4": 1 }, "fired": {}, "params": [], "remote": [], "i2c": {}, "unlink": false,
      "expect": { "slots": { "0": 1 }, "writes": [], "events": [], "telem": [], "i2c": [] } }
  ]
}
```

- **Program:** the program must pass `Validate` for `board`.
- **Node fields:**
  - `op` is an `opcodes.json` name.
  - `flags` defaults to 0.
  - `in` lists the connected inputs from in0.
  - Each `p` entry is a number or a `[lo, hi]` pair packed into one parameter.
- **Before each scan the runner applies:**
  - `levels`, a pin → level or raw ADC map that persists;
  - `params`, as `[index, value]`;
  - `remote`, as `[index, value, ok]`;
  - `i2c`, a node → `[value, ok]` map for `I2C_RD` nodes that persists; `ok` 0 keeps the value;
  - `unlink`.
- **`fired`** holds a trigger node's fired bits for this scan only.
- **Expect fields:**
  - `slots` checks the listed slots.
  - `writes` (`[pin, value]`) and `events` (`[node, value]`) are the exact lists for the scan; missing means
    none.
  - `telem` (`[node, value]`) is checked only when present.
  - `i2c` (`[node, value]`) is the exact list of `I2C_WR` changes; missing means none.
- Unknown fields are an error.

## Graph

The editor saves a loop as a graph, and the server compiles it to the node table above
(`server/internal/loops`). Keys are case-sensitive, and unknown keys are rejected.

```json
{
  "nodes": [
    { "id": "door", "type": "DIN", "params": { "pin": 4, "pull": "up" }, "label": "Door", "x": 40, "y": 80 },
    { "id": "lamp", "type": "DOUT", "params": { "pin": 2, "fail_safe": 1 }, "label": "Lamp", "x": 240, "y": 80 }
  ],
  "wires": [ { "from": "door", "to": "lamp", "port": 0 } ]
}
```

- `type` is an opcode name from `spec/loop/opcodes.json`.
- `id` is any non-empty string, unique in the graph.
- `label`, `x` and `y` are for the editor only.
- A wire feeds `from`'s output into input `port` of `to`. Every required input is wired once; optional
  inputs (`AND`/`OR`/`XOR` in2, `CTU` reset) may stay unwired.
- Wires must not form a cycle. Hold state with `SR`, `CTU` or `HYST`.
- Names in `params` are checked by the compiler, not the decoder. An unknown name for the node's type is a
  compile error with reason `invalid`.

Params by type (required in **bold**, defaults in brackets):

| Type | Params |
|---|---|
| `CONST` | **`value`** |
| `DIN` | **`pin`**, `pull` `none`/`up`/`down` [none] |
| `AIN` | **`pin`** |
| `DOUT` | **`pin`**, `fail_safe` 0/1 [0] |
| `PWM` | **`pin`**, `freq` Hz [0 = board default] |
| `CLAMP`, `HYST` | **`lo`**, **`hi`** |
| `MAP` | **`in_lo`**, **`in_hi`**, **`out_lo`**, **`out_hi`**, each −32768..32767 |
| `TON`, `TOF`, `TP`, `T_TICK` | **`ms`** |
| `CTU` | **`limit`** |
| `T_EDGE` | **`pin`**, `edge` `rise`/`fall`/`both` [both], `pull` [none] |
| `T_THRESH` | **`pin`** (ADC), **`level`**, `edge` [both] |
| `PARAM` | **`name`** (`a-z`, `0-9`, `_`, starting with a letter, at most 32), **`default`**, **`min`**, **`max`** (−32768..32767) |
| `REMOTE` | **`source`** `{ "device": "<id>", "pin": 4 }` or `{ "device": "<id>", "emit": "<node id>" }`, `fallback` [0], `on_stale` `hold`/`fallback` [hold] |
| `I2C_RD` | **`addr`** 0x08..0x77, `reg` 0..255 [0], `format` `u8`/`s8`/`u16be`/`s16be`/`u16le`/`s16le` [u8], `every_ms` 10..60000 [100], `mode` `reg`/`raw` [reg] |
| `I2C_WR` | **`addr`**, `reg` [0], `format` `u8`/`u16be`/`u16le` [u8], `mode` `reg`/`raw` [reg] |
| `EMIT_EVT`, `EMIT_TELEM` | `name`, as `PARAM`'s and unique among the emits: the device sends the value under it as its telemetry key. The editor requires it; a graph without one (saved before names) sends `loop.<slot>` |
| `I2C_DISP` | **`addr`** 0x08..0x77, `driver` `hd44780`/`ssd1306` [hd44780], `line` 0..3 (`hd44780`) / 0..7 (`ssd1306`) [0], `prefix` up to 16 printable ASCII chars [""], `backlight` `on`/`off` [on] |
| others | none |

Compile errors are a list of `{ "node": "<id>", "reason": "...", "msg": "..." }`. `node` is absent for an
error in the whole graph. `reason` is the protocol §3.8 reason for the same fault, or `bus_off` for an I2C node while the device's bus is off.

A loop with `I2C_RD`, `I2C_WR` or `I2C_DISP` nodes needs the device's I2C bus on (I2C tab). Otherwise each of them gets
`bus_off`, "turn the device's I2C bus on first (I2C tab)". While the saved loop has such nodes, the bus cannot
be turned off. See [Using I2C in a loop](i2c.md#using-i2c-in-a-loop).

The compiler places nodes so that every wire runs forward, taking ties in graph order. The same graph always
compiles to the same source and id.
- A node's place is its slot. Loop events report it as `n`. An emit's value is stored under its `name`
  (firmware built before emit names sends none, and its values are stored as `loop.<slot>`).
- `PARAM` and `REMOTE` indices count their nodes in slot order.

## How a loop reaches a device

1. `loopfmt.Generate` compiles the validated loop to C++ over `iot_loop_lib.h` (see [Generated code](#generated-code)).
2. The source is built into a firmware image with the `loop` preset: `esp32-loop` and `esp8266-loop` in `firmware/platformio.ini`. That preset is MQTT with `IOT_FEATURE_PINS=0`, so the build has the `loop` cap and no `gpio`, `adc` or `pwm`.
3. The image is flashed over OTA.
4. The device runs the loop from boot. `hello.loop.id` is the first 32 bits of SHA-256 of the source generated with every tunable param 0 and no labels, with the id written as 0.

### Tuning

A loop's shape is built into firmware; its numbers are not. Saving a graph that changes only tunable params or
labels keeps the loop id, so the device needs no build: the server sends `loop.tune` at once when the device runs
that build, and `desired.loop.tune` in every hello after.

| Tunable without a build | Needs a build |
|---|---|
| `CONST` value; `TON`, `TOF`, `TP` time; `T_TICK` period; `CTU` limit | Wiring, node types, adding or removing nodes |
| `CLAMP`, `MAP`, `HYST` bounds | Pins, pulls, `DOUT` fail-safe, `PWM` frequency |
| `PARAM` default, min and max; `REMOTE` fallback value | `T_EDGE` and `T_THRESH` direction and threshold |
| `I2C_RD` read period | I2C targets, display setup and prefixes, emit names |

Tuned values live in RAM: they survive `loop.run` and `loop.stop` but not a reboot, after which the device runs
the built values until its next hello retunes it. A `PARAM` whose value falls outside a new range takes the new
default. `PARAM` values are still set with `loop.param`.

To try a loop without hardware, run `machiotsim --loop spec/loop/device-loop.json`: one simulated device, built as a loop device (`server/cmd/machiotsim`).

## Firmware

The firmware is `LoopRuntime` (see [Running on the device](#running-on-the-device)) plus the generated source for one loop.

### Generated code

`loopfmt.Generate` turns a validated loop into C++ over `firmware/lib/IotCore/include/iot_loop_lib.h`: one
statement per node in slot order (`const int32_t n3 = op::ton(s.n3, n2, static_cast<uint32_t>(gP[3][0]), in.nowMs);`), the node table as
`kMeta`, and the editor label as the line's comment. Stateful nodes keep a small struct each (`op::Timer`,
`op::Out`, …) in `State`. Tunable params (see [Tuning](#tuning)) are read from `gP`, which `loop.tune` writes,
not built in as literals. The loop id is the first 32 bits of SHA-256 of the source generated with tunable params 0
and no labels, with the id written as 0.
The entry points are `gen::restart()` and `gen::run(in, c)`; PARAM and REMOTE values live in `Ctx` and stay
settable at run time.

Every `spec/loop/scan-*.json` has a generated source in `firmware/test/test_native/loop_vectors/`, and the
native scan runner runs each vector on the generated code. After changing a vector or the
generator: `go test ./loopfmt -run TestVectorSources -update`. The golden for the generator itself is
`loopfmt/testdata/codegen/tank.cpp` (`-run TestGenerateGolden -update`).

### Running on the device

- `LoopRuntime` (`iot_loop_rt.h`) runs the generated loop. Its state is `run`, `stop` or `fault`, and `hello.loop` reports it.
- The stop flag is a 3-byte record (`'L'`, `'S'`, stopped) in the loop store (`iot_loop_store.h`). `loop.stop` and `loop.run` save it before they act. A failed save acks `error` with reason `storage` and changes nothing.
- Boot: the loop runs unless the stop flag is set. A fresh flash has no flag, so it runs.
- `loop.stop`: drives outputs to fail-safe, stops scanning and saves the flag. It is ok when already stopped.
- `loop.run`: clears the flag, restarts the loop at its compiled defaults and clears a fault. It restarts a loop that is already running.
- Faults (`budget`, `assert`): fail-safe, scanning stops, and state `fault` with `r` until `loop.run`. A `desired.loop` with `run: true` does not clear a fault.
- Link loss: a running loop keeps its outputs, and only its `REMOTE` inputs go stale. A stopped or faulted loop stays in fail-safe.
- While the loop runs it owns the pins. On a build with pins, `pin.write`, `pin.mode` and `pwm.set` are rejected `busy` (protocol §4).
- I2C (`LoopI2c`, `iot_loop_i2c.h`): before each scan it writes the last scan's `I2C_WR` changes, then reads the
  `I2C_RD` nodes that are due (first scan, then every p1 ms), round-robin, at most 4 transactions a scan.
  - A register read writes the register, then reads 1 or 2 bytes after a repeated start. A raw read only reads.
  - A failed read keeps the value and sets ok to 0. A failed write retries every scan until it succeeds or a
    newer value replaces it. A bus error ends that scan's bus work.
  - At loop start, if the loop has I2C nodes and the bus is off, the device starts it on the board's first
    SDA/SCL pair at 100 kHz. A later `desired.i2c` replaces that. With the bus off, every `I2C_OK` is 0.
  - On ESP32 the loop task holds the device mutex, so its bus traffic never interleaves with `i2c_jobs` or
    `i2c.xfer`.
