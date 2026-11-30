// Package mqtt is the MQTT device transport: the embedded mochi-mqtt broker
// (ADR 0012) and its adapter to the gateway (docs/protocol.md §7.1).
package mqtt

import (
	"strings"

	"github.com/machiot/machiot/server/internal/msg"
)

// lwt is the Last Will type segment (d/{id}/up/lwt). The server ignores the
// will message; the disconnect itself is the offline signal.
const lwt = "lwt"

// UpTopic is where a device publishes envelopes of type t.
func UpTopic(deviceID string, t msg.Type) string { return "d/" + deviceID + "/up/" + string(t) }

// DownTopic is where the server publishes envelopes for a device.
func DownTopic(deviceID string) string { return "d/" + deviceID + "/down" }

// parseUp splits d/{id}/up/{t}. ok is false for any other shape, an empty
// segment or a wildcard.
func parseUp(topic string) (deviceID, t string, ok bool) {
	p := strings.Split(topic, "/")
	if len(p) != 4 || p[0] != "d" || p[2] != "up" || !segment(p[1]) || !segment(p[3]) {
		return "", "", false
	}
	return p[1], p[3], true
}

func segment(s string) bool { return s != "" && !strings.ContainsAny(s, "+#") }

// allowed is the topic ACL: a device publishes only to its own up
// topics and subscribes only to its own down topic, without wildcards.
func allowed(deviceID, topic string, write bool) bool {
	if !segment(deviceID) {
		return false
	}
	if write {
		id, _, ok := parseUp(topic)
		return ok && id == deviceID
	}
	return topic == DownTopic(deviceID)
}
