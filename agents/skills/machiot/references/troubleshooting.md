# Troubleshooting

Tool errors read `HTTP <status>: <body>`, where the body is `{"code", "message", "details"}`.

| Symptom | Check | Likely fix |
|---|---|---|
| Command stays `pending`, then `expired` | `get_device`: `online`, `last_seen` | Device offline: power, Wi-Fi, server URL. Commands are not queued forever |
| 409 `feature_absent` | `caps`, `get_loop` | Build lacks the feature; a loop build has no pin commands. Deploy a recipe with it |
| 403 `insufficient_scope` / `forbidden` | The error message names the scope or role | Ask the user for a token with that scope or a higher role; don't work around it |
| 429 `rate_limited` | - | Slow down; batch reads. Every tool call counts against the same API rate limit as REST |
| `rejected` `invalid` | The command's args | Wrong pin for the mode, value out of range |
| Pin `pending` stays true | `get_pins` | Device has not reported; check online, then the pin mode |
| Loop faulted | `list_alerts` `{device, open: true}` | Read the fault reason; fix the graph, `check_loop`, redeploy; `run_loop` restarts it |
| Deploy failed | `get_deploy` error and log | Read the log's last lines; `compile_failed` names the node |
| Rollout stuck | `list_rollout_jobs` | Offline devices wait; `cancel_rollout` stops queued jobs |
| I²C scan finds nothing | `get_i2c_bus` | Bus off, wrong sda/scl, wiring or power to the chip |

Open alerts are the fastest overview: `list_alerts` `{open: true}`. Acknowledge with `ack_alert` only after the user has seen them.
