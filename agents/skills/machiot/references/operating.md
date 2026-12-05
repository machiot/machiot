# Operating devices

## Pins

- `get_pins` shows desired (`mode`, `value`, `fail_safe`) and reported (`reported_mode`, `reported_value`) state. `pending: true` means the device has not caught up yet.
- To drive an output: `send_command` `pin.mode` `{p, m: "output", fs: 0}` once, then `pin.write` `{p, v: 1}`. `pin.write` on a pin that is not in output mode is rejected.
- PWM: `pin.mode` `{p, m: "pwm"}`, then `pwm.set` `{p, duty: 0-1000}` (per mille, 500 = half; optional `freq`).
- Inputs: `pin.mode` `{p, m: "input_pullup"}` (also `input`, `input_pulldown`) and `pin.read` `{p}`. Analog: `m: "adc"`.
- `fs` is the fail-safe value the pin takes when the device loses the server or the loop faults. Set it for anything that should be off when things go wrong.
- A device running a loop build refuses pin commands with 409 `feature_absent`: the loop owns the pins. Redeploy without the loop, with `pins` in features, to drive pins by hand.

## Commands

- `send_command` returns after the ack or 10 s. `pending` means no ack yet (a second content block says so): `get_command` later, never resend (a resent write runs twice).
- `rejected` comes with a reason, e.g. `invalid` (bad args) or `unsupported` (board can't). Explain it, don't retry blindly.
- `ping` checks the round trip; `reboot` restarts the board (ask first).
- `list_commands` shows the newest 50 commands of a device.

## I²C

1. `get_i2c_bus`; if off, `set_i2c_bus` `{sda, scl}` (ESP32 DevKit usually 21/22, NodeMCU 4/5). The pins become reserved. `disable_i2c_bus` frees them.
2. `send_command` `i2c.scan` lists answering addresses, e.g. `[60]` = 0x3C, a typical SSD1306. Addresses are decimal (8-119).
3. `attach_i2c_device` `{addr, driver}`: `ssd1306` or `hd44780` displays, `ads1115` ADC, `ds3231` clock, `at24c32` EEPROM. `list_i2c_devices` shows what is attached; `detach_i2c_device` removes one.
4. Displays: `write_display_text` `{addr, lines: ["Hello", "22.5 C"]}`.
5. ADS1115: `configure_i2c_device` `{addr, stream_ms: 1000}` streams into telemetry (`stream_ms: null` stops it); `range` is the gain index 0-5.

## Firmware rollouts

1. `list_firmware` (optionally `{board}`) to find the image: `id`, `board`, `version`.
2. Confirm with the user which image and which devices (`list_devices`, same board). Leaving out `devices` targets every active device of the image's board.
3. `create_rollout` `{firmware_id, devices?}` (ask first: it updates real devices).
4. Follow it with `get_rollout` (`status` running, done or cancelled; `jobs` counts per status) and `list_rollout_jobs` (per device: queued, sent, succeeded, rolled_back, failed, cancelled; `reason` on failure).
5. `cancel_rollout` stops queued jobs if needed (ask first); jobs already sent finish.
