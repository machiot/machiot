# Loops

A loop is a node graph that runs on the device every scan, with or without the server. Use one when behaviour must keep working offline or react faster than a round trip: thermostats, interlocks, timers.

1. `loop_guide` once per conversation: node types, params, wiring rules.
2. `get_device`: `caps` must include `loop`. `get_pins` and the board decide which pins can be inputs, outputs or ADC.
3. `get_loop`: if one exists, show the user what it does now and confirm before replacing it (404 means none).
4. Build `{nodes, wires}`. Give every node a clear `label`, every output a `fail_safe`, and anything the user may tune a `PARAM` (then they change it with `set_loop_param`, no redeploy).
5. `check_loop` until it returns no errors. A 422 `compile_failed` lists `details.errors` with the node: fix that node, not the whole graph. Mention `warnings` to the user.
6. Explain the loop in one or two sentences and ask before `save_loop`.
7. `save_loop` stores it; the device runs nothing new until `deploy_device` with `loop: true` (ask first; it reflashes the board). Recipe: take `get_deploy`'s and drop `pins` from `features` (the loop owns the pins; the server refuses both together); keep `telem` if the loop emits telemetry (required then). With no earlier deploy (`get_deploy` 404), build it: `board` from `get_device`, `transport` one of `mqtt`, `ws`, `http`, `features` from `telem`, `taskman`, `i2c`, `log` 0 or 1.
8. Follow `get_deploy` until `done` or an error. Then `get_loop` should show it running.

Stopping: `stop_loop` puts outputs at fail-safe; `run_loop` starts again. Neither needs a deploy. `delete_loop` drops the stored loop.

Rules that trip models up: no wire cycles (hold state with `SR`, `CTU` or `HYST`); every required input wired exactly once; params use the names in the guide's table, not opcode p0/p1.
