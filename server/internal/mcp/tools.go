package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// tool is one MCP tool backed by one REST route.
type tool struct {
	name, method, path, desc string
	write                    bool     // changes state: destructiveHint, else readOnlyHint
	props                    string   // JSON Schema properties, without braces
	required                 []string // path params first
}

var paramRE = regexp.MustCompile(`\{(\w+)\}`)

// Shared property snippets.
const (
	pDevice  = `"device_id": {"type": "string", "description": "Device ID from list_devices"}`
	pAddr    = `"addr": {"type": "integer", "minimum": 8, "maximum": 119, "description": "7-bit I2C address in decimal, e.g. 60 for 0x3C"}`
	pGraph   = `"nodes": {"type": "array", "items": {"type": "object"}, "description": "Graph nodes {id, type, params, label, x, y}; see loop_guide"}, "wires": {"type": "array", "items": {"type": "object"}, "description": "Wires {from, to, port}; see loop_guide"}`
	pRollout = `"rollout_id": {"type": "string"}`
)

var tools = []tool{
	// Devices
	{name: "list_devices", method: "GET", path: "/api/v1/devices",
		desc: "List every device of the organisation, oldest first, revoked included. Each has id, name, board, fw_version, status (active or revoked), online, last_seen and caps (features such as gpio, i2c, loop, ota). Start here to find a device_id."},
	{name: "get_device", method: "GET", path: "/api/v1/devices/{device_id}", props: pDevice, required: []string{"device_id"},
		desc: "Get one device. Check online is true before sending it commands: commands to an offline device wait and expire."},
	{name: "create_provisioning_token", method: "POST", path: "/api/v1/provisioning-tokens", write: true,
		props:    `"board": {"type": "string", "description": "Board profile, e.g. esp32-devkit or esp8266-nodemcu"}, "name": {"type": "string", "description": "Name for the new device"}`,
		required: []string{"board", "name"},
		desc:     "Create a one-time provisioning token for a new device (admin). Returns {token, expires_at}; the user enters the token in the device's setup page. Shown once."},
	{name: "delete_device", method: "DELETE", path: "/api/v1/devices/{device_id}", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Revoke a device for good (admin): it is disconnected and can never connect again. Irreversible; ask the user first."},

	// Pins
	{name: "get_pins", method: "GET", path: "/api/v1/devices/{device_id}/pins", props: pDevice, required: []string{"device_id"},
		desc: "List a device's pins: pin, mode, value, fail_safe (desired), reported_mode, reported_value (last reported by the device) and pending (true while they differ). I2C bus pins show reserved."},

	// Commands
	{name: "send_command", method: "POST", path: "/api/v1/devices/{device_id}/commands", write: true,
		props: pDevice + `, "name": {"type": "string", "description": "pin.read, pin.write, pin.mode, pwm.set, config.set, reboot, ping, i2c.scan or i2c.xfer"}, ` +
			`"args": {"type": "object", "description": "pin.read {p}; pin.write {p, v: 0|1} (pin must be in output mode); pin.mode {p, m: input|input_pullup|input_pulldown|output|pwm|adc, fs?: 0|1}; pwm.set {p, duty: 0-1000, freq?}; config.set {k, v}; i2c.xfer {a, ops: [{w: hex}|{r: n}]}; others none"}, ` +
			`"ttl_seconds": {"type": "integer", "minimum": 0, "description": "Expiry; default from the server (30 s)"}`,
		required: []string{"device_id", "name"},
		desc:     "Send a command to a device and wait up to 10 s for its ack. Returns the command: status ok, rejected (with reason), error, expired, or pending if the device has not answered yet (then call get_command). Switching outputs moves real hardware: ask the user first."},
	{name: "list_commands", method: "GET", path: "/api/v1/devices/{device_id}/commands", props: pDevice, required: []string{"device_id"},
		desc: "List a device's newest 50 commands, newest first, with status, reason and result."},
	{name: "get_command", method: "GET", path: "/api/v1/commands/{command_id}", props: `"command_id": {"type": "string"}`, required: []string{"command_id"},
		desc: "Get one command by id, e.g. to see whether a pending command was acked."},

	// Telemetry
	{name: "list_telemetry_keys", method: "GET", path: "/api/v1/devices/{device_id}/telemetry/keys", props: pDevice, required: []string{"device_id"},
		desc: "List the telemetry keys a device has reported, sorted. Health values are sys.<name> (sys.rssi, sys.heap, sys.uptime); loop emits are their node's name (loop.<slot> from firmware built before emit names)."},
	{name: "get_telemetry", method: "GET", path: "/api/v1/devices/{device_id}/telemetry",
		props: pDevice + `, "key": {"type": "array", "items": {"type": "string"}, "minItems": 1, "maxItems": 10, "description": "Keys from list_telemetry_keys"}, ` +
			`"from": {"type": "string", "description": "RFC 3339 start; default 1 h ago"}, "to": {"type": "string", "description": "RFC 3339 end; default now"}, ` +
			`"step": {"type": "integer", "minimum": 1, "description": "Bucket size in seconds, e.g. 60 or 3600; averages per bucket"}`,
		required: []string{"device_id", "key"},
		desc:     "Read telemetry series. Returns {series: [{key, points}], truncated}. Use a step for long ranges so the reply stays small."},

	// Loops
	{name: "get_loop", method: "GET", path: "/api/v1/devices/{device_id}/loop", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's stored loop: its graph, run flag, params and deploy state. 404 when it has none."},
	{name: "check_loop", method: "PUT", path: "/api/v1/devices/{device_id}/loop?dry_run=1", props: pDevice + ", " + pGraph, required: []string{"device_id", "nodes", "wires"},
		desc: "Compile a loop graph without storing it. Returns {source_id, bytes, warnings?}, or 422 compile_failed with details.errors [{node, reason, msg}]. Call loop_guide first; fix every error before save_loop."},
	{name: "save_loop", method: "PUT", path: "/api/v1/devices/{device_id}/loop", write: true, props: pDevice + ", " + pGraph, required: []string{"device_id", "nodes", "wires"},
		desc: "Compile and store a device's loop. The device gets nothing until deploy_device. Run check_loop first and ask the user before saving over an existing loop."},
	{name: "run_loop", method: "POST", path: "/api/v1/devices/{device_id}/loop/run", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Start the loop built into the device's image (sends loop.run). Its outputs start driving hardware: ask the user first."},
	{name: "stop_loop", method: "POST", path: "/api/v1/devices/{device_id}/loop/stop", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Stop the device's loop and put its outputs at their fail-safe values (sends loop.stop)."},
	{name: "set_loop_param", method: "PUT", path: "/api/v1/devices/{device_id}/loop/params/{name}", write: true,
		props:    pDevice + `, "name": {"type": "string", "description": "PARAM name"}, "value": {"type": "integer", "description": "Within the PARAM's min and max"}`,
		required: []string{"device_id", "name", "value"},
		desc:     "Change a loop PARAM on the device at once, with no deploy. Kept across deploys and restarts."},
	{name: "delete_loop", method: "DELETE", path: "/api/v1/devices/{device_id}/loop", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Drop the device's stored loop and stop it. Ask the user first."},

	// Deploys
	{name: "deploy_device", method: "POST", path: "/api/v1/devices/{device_id}/deploys", write: true,
		props: pDevice + `, "recipe": {"type": "object", "description": "{board, transport, features, log, accept_build_key}: board from get_device; transport mqtt, ws or http; features any of pins, telem, taskman, i2c; log 0 or 1"}, ` +
			`"loop": {"type": "boolean", "description": "Build the saved loop in"}`,
		required: []string{"device_id", "recipe"},
		desc: "Build firmware for a device and flash it over the air. Start from get_deploy's recipe (if none, 404, build one from get_device's board). With loop true, drop pins from features (the loop owns the pins) and keep telem if the loop emits telemetry; without a loop, include pins to drive pins by hand. " +
			"Returns 202 with the deploy; follow it with get_deploy (stages queued, building, signing, flashing, verifying, done). Reflashes real hardware: ask the user first."},
	{name: "get_deploy", method: "GET", path: "/api/v1/devices/{device_id}/deploy", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's latest deploy: stage, version, error and build log. 404 when it has none."},

	// I2C
	{name: "get_i2c_bus", method: "GET", path: "/api/v1/devices/{device_id}/i2c", props: pDevice, required: []string{"device_id"},
		desc: "Get a device's I2C bus: whether it is on, its sda and scl pins, and hz."},
	{name: "set_i2c_bus", method: "PUT", path: "/api/v1/devices/{device_id}/i2c", write: true,
		props:    pDevice + `, "sda": {"type": "integer"}, "scl": {"type": "integer"}, "hz": {"type": "integer", "description": "100000 or 400000"}`,
		required: []string{"device_id", "sda", "scl"},
		desc:     "Turn a device's I2C bus on with these pins; they become reserved."},
	{name: "disable_i2c_bus", method: "DELETE", path: "/api/v1/devices/{device_id}/i2c", write: true, props: pDevice, required: []string{"device_id"},
		desc: "Turn a device's I2C bus off and free its pins."},
	{name: "list_i2c_devices", method: "GET", path: "/api/v1/devices/{device_id}/i2c/devices", props: pDevice, required: []string{"device_id"},
		desc: "List the I2C chips attached to a device, by address: addr, driver, inited, stream_ms, range."},
	{name: "attach_i2c_device", method: "POST", path: "/api/v1/devices/{device_id}/i2c/devices", write: true,
		props:    pDevice + ", " + pAddr + `, "driver": {"type": "string", "enum": ["ssd1306", "hd44780", "ads1115", "ds3231", "at24c32"]}`,
		required: []string{"device_id", "addr", "driver"},
		desc:     "Attach an I2C chip at an address with a driver. Run send_command i2c.scan first to find addresses."},
	{name: "detach_i2c_device", method: "DELETE", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}", write: true, props: pDevice + ", " + pAddr, required: []string{"device_id", "addr"},
		desc: "Detach the I2C chip at an address."},
	{name: "configure_i2c_device", method: "PATCH", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}", write: true,
		props:    pDevice + ", " + pAddr + `, "stream_ms": {"type": ["integer", "null"], "description": "ADS1115: sample period in ms; null stops the stream"}, "range": {"type": "integer", "minimum": 0, "maximum": 5, "description": "ADS1115 gain range index, 0-5"}`,
		required: []string{"device_id", "addr"},
		desc:     "Configure an attached chip, e.g. start an ADS1115 stream into telemetry. A field left out keeps its value."},
	{name: "write_display_text", method: "POST", path: "/api/v1/devices/{device_id}/i2c/devices/{addr}/text", write: true,
		props:    pDevice + ", " + pAddr + `, "lines": {"type": "array", "items": {"type": "string"}, "description": "One string per display line"}`,
		required: []string{"device_id", "addr", "lines"},
		desc:     "Show text on an attached SSD1306 or HD44780 display."},

	// Alerts
	{name: "list_alerts", method: "GET", path: "/api/v1/alerts",
		props: `"device": {"type": "string", "description": "Only this device_id"}, "open": {"type": "boolean", "description": "true: unacknowledged only"}, ` +
			`"before": {"type": "string", "description": "Page: alert id to list before"}, "limit": {"type": "integer", "minimum": 1, "maximum": 100}`,
		desc: "List alerts (loop faults, offline devices, rejected loops), newest first."},
	{name: "ack_alert", method: "POST", path: "/api/v1/alerts/{alert_id}/ack", write: true, props: `"alert_id": {"type": "string"}`, required: []string{"alert_id"},
		desc: "Acknowledge an alert."},

	// Firmware and rollouts
	{name: "list_firmware", method: "GET", path: "/api/v1/firmware", props: `"board": {"type": "string", "description": "Only this board"}`,
		desc: "List uploaded firmware images, newest first: id, board, version, size."},
	{name: "get_firmware", method: "GET", path: "/api/v1/firmware/{firmware_id}", props: `"firmware_id": {"type": "string"}`, required: []string{"firmware_id"},
		desc: "Get one firmware image."},
	{name: "create_rollout", method: "POST", path: "/api/v1/rollouts", write: true,
		props:    `"firmware_id": {"type": "string"}, "devices": {"type": "array", "items": {"type": "string"}, "description": "Device ids; omit for every active device of the image's board"}`,
		required: []string{"firmware_id"},
		desc:     "Start an OTA rollout of a firmware image. Updates real devices: ask the user first, naming the devices."},
	{name: "list_rollouts", method: "GET", path: "/api/v1/rollouts",
		desc: "List rollouts, newest first, at most 100."},
	{name: "get_rollout", method: "GET", path: "/api/v1/rollouts/{rollout_id}", props: pRollout, required: []string{"rollout_id"},
		desc: "Get a rollout with its job counts per status."},
	{name: "list_rollout_jobs", method: "GET", path: "/api/v1/rollouts/{rollout_id}/jobs", props: pRollout, required: []string{"rollout_id"},
		desc: "List a rollout's jobs, one per device, with status."},
	{name: "cancel_rollout", method: "POST", path: "/api/v1/rollouts/{rollout_id}/cancel", write: true, props: pRollout, required: []string{"rollout_id"},
		desc: "Cancel a rollout's queued jobs; jobs already sent finish."},
}

func (t tool) sdkTool() *sdk.Tool {
	req, _ := json.Marshal(t.required)
	if t.required == nil {
		req = []byte("[]")
	}
	schema := fmt.Sprintf(`{"type": "object", "properties": {%s}, "required": %s, "additionalProperties": false}`, t.props, req)
	destructive := t.write
	return &sdk.Tool{
		Name: t.name, Description: t.desc, InputSchema: json.RawMessage(schema),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: !t.write, DestructiveHint: &destructive},
	}
}

// request maps tool arguments to an API request (see the rules in the plan).
func (t tool) request(raw json.RawMessage) (method, target string, body []byte, err error) {
	args := map[string]any{}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return "", "", nil, fmt.Errorf("arguments: %w", err)
		}
	}
	// The SDK does not validate arguments: enforce additionalProperties
	// false here, so a misnamed filter is an error, not silently dropped.
	var known map[string]json.RawMessage
	if err := json.Unmarshal([]byte("{"+t.props+"}"), &known); err != nil {
		return "", "", nil, fmt.Errorf("tool %s: bad schema: %w", t.name, err)
	}
	var unknown []string
	for k := range args {
		if _, ok := known[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return "", "", nil, errors.New("unknown argument " + strings.Join(unknown, ", "))
	}
	var missing []string
	path := paramRE.ReplaceAllStringFunc(t.path, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := args[name]
		if !ok || v == nil || v == "" {
			missing = append(missing, name)
			return m
		}
		delete(args, name)
		return url.PathEscape(fmt.Sprint(v))
	})
	if len(missing) > 0 {
		return "", "", nil, errors.New("missing " + strings.Join(missing, ", "))
	}
	if t.method == http.MethodGet || t.method == http.MethodDelete {
		q := url.Values{}
		for k, v := range args {
			if list, ok := v.([]any); ok {
				for _, e := range list {
					if e != nil {
						q.Add(k, fmt.Sprint(e))
					}
				}
				continue
			}
			if v != nil { // null means "not given", not the text "<nil>"
				q.Set(k, fmt.Sprint(v))
			}
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		return t.method, path, nil, nil
	}
	body, err = json.Marshal(args)
	return t.method, path, body, err
}
