# Compiled features

A build leaves a module out with `-DIOT_FEATURE_<NAME>=0` (default 1). What is left out is not linked, its RAM is not
reserved, its commands ack `unsupported`, and its cap is missing from `hello.caps`. OTA is always built.

| Macro | Leaves out | Cap removed |
|---|---|---|
| `IOT_FEATURE_PINS` | `pin.mode`, `pin.write`, `pin.read`, `pwm.set` | `gpio`, `adc`, `pwm` |
| `IOT_FEATURE_TELEM` | the `telemetry` task and `telem` messages | none |
| `IOT_FEATURE_TASKMAN` | the `taskman` stats task, `taskman.*` config | `taskman` |
| `IOT_FEATURE_I2C` | `i2c.scan`, `i2c.xfer`, the `i2c_jobs` task, the 512-byte batch | `i2c` |
| `IOT_FEATURE_LOOP` | the loop runtime and `loop.*` commands | `loop` |

The `sample_inputs` task is built when `PINS` or `LOOP` is. `task.<name>.period` config stays in every build.
`IOT_LOG_LEVEL=0` compiles log strings out.

## Presets

| Preset | Features | Envs |
|---|---|---|
| `standard` | all except `LOOP` | `esp32-standard[-ws\|-http]`, `esp8266-standard[-ws\|-http]` |
| `loop` | all except `PINS` | `esp32-loop`, `esp8266-loop` |
| `minimal` | `PINS` only; no mDNS, no logs | `esp32-minimal`, `esp8266-minimal` |

Any other combination is a recipe built by the `fwbuild` service.
