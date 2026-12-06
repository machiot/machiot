# Telemetry

1. `list_telemetry_keys` for a device. `sys.*` are health values (`sys.rssi` Wi-Fi dBm, `sys.heap` free bytes, `sys.uptime` s); loop emits are their node's `name` (`loop.<slot>` from firmware built before emit names); ADS1115 streams add their own keys.
2. `get_telemetry` `{key: [...], from, to, step}`: up to 10 keys, times RFC 3339 (default: the last hour), `step` an integer number of seconds averaged per bucket. Pick `step` so a range gives about 100 points (1 h: 60, 1 day: 900, 1 week: 7200). `truncated: true` means too many points: raise the step.
3. Summarise: min, max, latest, trend, and anything abnormal (RSSI below -80 dBm is weak; heap falling over days suggests a leak; uptime resets mean reboots).

Draw a chart only if the user asks or the client renders one well; otherwise numbers and one sentence.
