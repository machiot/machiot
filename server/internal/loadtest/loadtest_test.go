package loadtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScrape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "# HELP x\n# TYPE x counter\nprocess_cpu_seconds_total 12.5\nmachiotd_device_messages_total{type=\"hello\"} 3\n")
	}))
	defer srv.Close()
	m, err := Scrape(t.Context(), srv.URL)
	if err != nil || m["process_cpu_seconds_total"] != 12.5 || m[`machiotd_device_messages_total{type="hello"}`] != 3 || len(m) != 2 {
		t.Fatalf("got %v, %v", m, err)
	}
}

func TestPercentiles(t *testing.T) {
	var ds []time.Duration
	for i := 1; i <= 100; i++ {
		ds = append(ds, time.Duration(i)*time.Millisecond)
	}
	r := Report{}
	r.setLatencies(ds)
	if r.P50 != 50*time.Millisecond || r.P99 != 99*time.Millisecond || r.Max != 100*time.Millisecond {
		t.Fatalf("got p50 %v p99 %v max %v", r.P50, r.P99, r.Max)
	}
	if md := r.Markdown(); !strings.Contains(md, "p99 99ms") {
		t.Fatalf("markdown:\n%s", md)
	}
}
