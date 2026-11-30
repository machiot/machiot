package api

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/users"
)

func TestTelemetryRoutes(t *testing.T) {
	f := testAPI(t)
	dev := f.device(t, "tel")
	now := time.Now().Truncate(time.Second)
	if err := f.deps.Telemetry.Ingest(ctx, f.org, dev, now.Add(-time.Minute), msg.Telem{R: []msg.Reading{{K: "adc.34", V: 7}}}); err != nil {
		t.Fatal(err)
	}
	viewer := f.token(t, users.Viewer, users.ScopeTelemetryRead)
	base := "/api/v1/devices/" + dev + "/telemetry"

	r := do(t, f.srv, "GET", base+"?key=adc.34", viewer, "")
	if r.status != http.StatusOK {
		t.Fatalf("query: %d %v", r.status, r.body)
	}
	series := r.body["series"].([]any)
	pts := series[0].(map[string]any)["points"].([]any)
	if len(pts) != 1 || pts[0].(map[string]any)["v"] != 7.0 || r.body["truncated"] != false {
		t.Fatalf("body = %v", r.body)
	}

	q := url.Values{"key": {"adc.34"}, "step": {"3600"},
		"from": {now.Add(-2 * time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}}
	if r := do(t, f.srv, "GET", base+"?"+q.Encode(), viewer, ""); r.status != http.StatusOK {
		t.Fatalf("bucketed: %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, "GET", base+"/keys", viewer, ""); r.status != http.StatusOK || len(r.body["keys"].([]any)) != 1 {
		t.Fatalf("keys: %d %v", r.status, r.body)
	}

	// Both caps: 3 hours of 1 s buckets is 10800 points; 32 days is over the range cap.
	past := now.Add(-3 * time.Hour).Format(time.RFC3339)
	long := now.Add(-32 * 24 * time.Hour).Format(time.RFC3339)
	for name, c := range map[string]struct {
		path, bearer string
		status       int
		code         string
	}{
		"no key":         {base, viewer, 400, "invalid_request"},
		"bad key":        {base + "?key=a%20b", viewer, 400, "invalid_request"},
		"eleven keys":    {base + "?key=a&key=b&key=c&key=d&key=e&key=f&key=g&key=h&key=i&key=j&key=k", viewer, 400, "invalid_request"},
		"bad from":       {base + "?key=a&from=yesterday", viewer, 400, "invalid_request"},
		"from after to":  {base + "?key=a&from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", viewer, 400, "invalid_request"},
		"bad step":       {base + "?key=a&step=0", viewer, 400, "invalid_request"},
		"step overflows": {base + "?key=a&step=36028797018963968", viewer, 400, "invalid_request"},
		"step over 31d":  {base + "?key=a&step=2678401", viewer, 400, "invalid_request"},
		"too many steps": {base + "?key=a&step=1&from=" + past, viewer, 400, "invalid_request"},
		"range over 31d": {base + "?key=a&step=3600&from=" + long, viewer, 400, "invalid_request"},
		"unknown device": {"/api/v1/devices/nope/telemetry?key=a", viewer, 404, "not_found"},
		"keys unknown":   {"/api/v1/devices/nope/telemetry/keys", viewer, 404, "not_found"},
		"no scope":       {base + "?key=a", f.token(t, users.Viewer, users.ScopeDevicesRead), 403, "insufficient_scope"},
	} {
		r := do(t, f.srv, "GET", c.path, c.bearer, "")
		if r.status != c.status || r.body["code"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, r.status, r.body, c.status, c.code)
		}
	}
}
