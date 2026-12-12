package mqtt

import (
	"strings"

	"github.com/machiot/machiot/server/internal/msg"
)

const lwt = "lwt"

func UpTopic(deviceID string, t msg.Type) string { return "d/" + deviceID + "/up/" + string(t) }

func DownTopic(deviceID string) string { return "d/" + deviceID + "/down" }

func parseUp(topic string) (deviceID, t string, ok bool) {
	p := strings.Split(topic, "/")
	if len(p) != 4 || p[0] != "d" || p[2] != "up" || !segment(p[1]) || !segment(p[3]) {
		return "", "", false
	}
	return p[1], p[3], true
}

func segment(s string) bool { return s != "" && !strings.ContainsAny(s, "+#") }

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
