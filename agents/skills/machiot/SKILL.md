---
name: machiot
description: Operate Machiot IoT devices (ESP32, ESP8266) through the machiot MCP tools - check and switch pins, write, check and deploy on-device loops, attach I2C chips and displays, read telemetry, run firmware rollouts, and troubleshoot offline or failing devices. Use when the user mentions Machiot, their devices, boards, pins, sensors, loops or firmware.
---

# Machiot

Machiot runs on the user's server. You reach it through the `machiot` MCP tools; if they are missing, tell the user to connect the server (docs/server/mcp.md) and stop.

## Always

1. Start with `list_devices` to map names to ids. Never guess an id.
2. Before acting on a device, `get_device`: `online` must be true and `caps` must have the feature (`gpio`, `i2c`, `loop`, `ota`).
3. Before any tool that changes state, say exactly what will happen and wait for a yes. That is every tool except `get_*`, `list_*`, `check_loop` and `loop_guide`: pin writes and modes, PWM, config, reboots, I²C transfers; loop save, run, stop, delete and parameter changes; deploys; I²C bus changes, chip attach, detach and configure, display text; rollouts and their cancellation; provisioning tokens; alert acks; deletes. Only `pin.read`, `ping` and `i2c.scan` commands need no yes.
4. After a change, verify it: `get_pins` for pins, `get_loop` for loops, `get_deploy` for deploys.
5. Report results in the user's words ("the lamp is on"), not raw JSON.

## Workflows

| Task | Read |
|---|---|
| Pins, commands, I²C, displays, firmware rollouts | [operating.md](references/operating.md) |
| Writing or changing a loop | [loops.md](references/loops.md) |
| Something does not work | [troubleshooting.md](references/troubleshooting.md) |
| Charts, history, health | [telemetry.md](references/telemetry.md) |
