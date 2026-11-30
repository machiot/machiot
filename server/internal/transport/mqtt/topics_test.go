package mqtt

import "testing"

func TestTopics(t *testing.T) {
	if got := UpTopic("dev-a", "state"); got != "d/dev-a/up/state" {
		t.Errorf("UpTopic = %q", got)
	}
	if got := DownTopic("dev-a"); got != "d/dev-a/down" {
		t.Errorf("DownTopic = %q", got)
	}
}

func TestParseUp(t *testing.T) {
	for _, tc := range []struct {
		topic, id, typ string
		ok             bool
	}{
		{"d/dev-a/up/state", "dev-a", "state", true},
		{"d/dev-a/up/lwt", "dev-a", "lwt", true},
		{"d/dev-a/up", "", "", false},
		{"d/dev-a/up/", "", "", false},
		{"d//up/state", "", "", false},
		{"d/dev-a/up/state/x", "", "", false},
		{"d/dev-a/down", "", "", false},
		{"x/dev-a/up/state", "", "", false},
		{"d/+/up/state", "", "", false},
		{"d/dev-a/up/#", "", "", false},
		{"/d/dev-a/up/state", "", "", false},
	} {
		id, typ, ok := parseUp(tc.topic)
		if id != tc.id || typ != tc.typ || ok != tc.ok {
			t.Errorf("parseUp(%q) = %q, %q, %v; want %q, %q, %v", tc.topic, id, typ, ok, tc.id, tc.typ, tc.ok)
		}
	}
}

func TestAllowed(t *testing.T) {
	for _, tc := range []struct {
		topic string
		write bool
		want  bool
	}{
		{"d/dev-a/up/state", true, true},
		{"d/dev-a/up/ack", true, true},
		{"d/dev-a/up/lwt", true, true},
		{"d/dev-b/up/state", true, false},
		{"d/dev-a/down", true, false}, // only the server publishes downlink
		{"d/dev-a/down", false, true},
		{"d/dev-b/down", false, false},
		{"d/dev-a/up/state", false, false}, // devices never read uplink
		{"d/dev-a/#", false, false},
		{"d/+/down", false, false},
		{"#", false, false},
		{"$share/g/d/dev-a/down", false, false},
		{"$SYS/broker/clients", false, false},
	} {
		if got := allowed("dev-a", tc.topic, tc.write); got != tc.want {
			t.Errorf("allowed(dev-a, %q, write=%v) = %v, want %v", tc.topic, tc.write, got, tc.want)
		}
	}
	if allowed("", "d//down", false) {
		t.Error("an empty device ID must not be allowed anything")
	}
}
