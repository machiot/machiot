package mcp

import (
	"strings"

	"github.com/machiot/machiot"
)

// guidePreface comes before the sections cut from docs/loop.md.
const guidePreface = "# Writing a Machiot loop\n\n" +
	"A loop is a graph of nodes compiled by the server and run on the device every scan, online or offline. " +
	"Send it as {nodes, wires} to check_loop, fix every error it lists, then save_loop and deploy_device with loop true. " +
	"Pins come from get_pins and the board; a DOUT pin must be able to be an output, an AIN pin must be an ADC pin.\n\n" +
	"Example: turn a fan on pin 2 on while the analog reading on pin 34 is above a tunable limit.\n\n" +
	"```json\n" +
	`{"nodes": [` + "\n" +
	`  {"id": "temp", "type": "AIN", "params": {"pin": 34}, "label": "Temp"},` + "\n" +
	`  {"id": "limit", "type": "PARAM", "params": {"name": "limit", "default": 2000, "min": 0, "max": 4095}, "label": "Limit"},` + "\n" +
	`  {"id": "hot", "type": "GT", "params": {}, "label": "Hot"},` + "\n" +
	`  {"id": "fan", "type": "DOUT", "params": {"pin": 2, "fail_safe": 0}, "label": "Fan"}` + "\n" +
	`], "wires": [` + "\n" +
	`  {"from": "temp", "to": "hot", "port": 0},` + "\n" +
	`  {"from": "limit", "to": "hot", "port": 1},` + "\n" +
	`  {"from": "hot", "to": "fan", "port": 0}` + "\n" +
	`]}` + "\n" +
	"```\n\n" +
	"After deploy, set_loop_param changes limit without a redeploy. Saving a graph that changes only numbers " +
	"(timer times, constants, CLAMP/MAP/HYST bounds, PARAM defaults and ranges, I2C_RD periods) or labels " +
	"also needs no redeploy: the server tunes the running loop (docs/loop.md, Tuning).\n\n"

// loopGuideText is the preface plus docs/loop.md's Opcodes and Graph sections.
func loopGuideText() string {
	doc := strings.ReplaceAll(machiot.LoopDoc, "\r\n", "\n") // a Windows checkout has CRLF
	return guidePreface + section(doc, "### Opcodes", "### Validation") + "\n" +
		section(doc, "## Graph", "## How a loop reaches a device")
}

// section returns doc from the line starting with from up to the line
// starting with to, or "" if from is missing.
func section(doc, from, to string) string {
	i := strings.Index(doc, "\n"+from+"\n")
	if i < 0 {
		return ""
	}
	rest := doc[i+1:]
	if j := strings.Index(rest, "\n"+to+"\n"); j >= 0 {
		rest = rest[:j+1]
	}
	return rest
}
