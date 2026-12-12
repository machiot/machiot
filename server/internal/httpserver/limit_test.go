package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := NewLimiter(60, 3)
	t0 := time.Unix(1_700_000_000, 0)
	for i := range 3 {
		if !l.Take("a", t0) {
			t.Fatalf("take %d refused inside the burst", i)
		}
	}
	if !l.Empty("a", t0) || l.Take("a", t0) {
		t.Fatal("fourth take allowed")
	}
	if l.Empty("b", t0) || !l.Take("b", t0) {
		t.Fatal("keys share a bucket")
	}
	if l.Take("a", t0.Add(500*time.Millisecond)) {
		t.Fatal("half a token spent")
	}
	if !l.Take("a", t0.Add(time.Second)) {
		t.Fatal("no refill after a second")
	}
	t1 := t0.Add(time.Hour)
	for i := range 3 {
		if !l.Take("a", t1) {
			t.Fatalf("take %d after rest refused", i)
		}
	}
	if l.Take("a", t1) {
		t.Fatal("bucket grew past the burst")
	}
}

func TestLimiterForgetsFullBuckets(t *testing.T) {
	l := NewLimiter(60, 2)
	t0 := time.Unix(1_700_000_000, 0)
	l.Take("a", t0)
	l.Take("b", t0.Add(2*time.Minute))
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.buckets["a"]; ok || len(l.buckets) != 1 {
		t.Fatalf("buckets after sweep: %v", l.buckets)
	}
}

func TestLimit(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := WithClientIP(Limit(NewLimiter(1, 2), ok))
	send := func(addr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/login", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := range 2 {
		if rec := send("192.0.2.1:1000"); rec.Code != http.StatusNoContent {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := send("192.0.2.1:2000")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("third request: %d Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := send("192.0.2.2:1000"); rec.Code != http.StatusNoContent {
		t.Fatalf("other client: %d", rec.Code)
	}
}

func peerKey(addr string) string {
	var got string
	h := WithClientIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r.Context()) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = addr
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIPv6PerPrefix(t *testing.T) {
	a := peerKey("[2001:db8:1:2::1]:80")
	if b := peerKey("[2001:db8:1:2:ffff::9]:80"); a != b || a != "2001:db8:1:2::/64" {
		t.Errorf("same /64 keys %q and %q, want one key 2001:db8:1:2::/64", a, b)
	}
	if b := peerKey("[2001:db8:1:3::1]:80"); a == b {
		t.Errorf("different /64s share key %q", a)
	}
	if got := peerKey("[::ffff:1.2.3.4]:80"); got != "1.2.3.4" {
		t.Errorf("v4-mapped key = %q, want 1.2.3.4", got)
	}
	if got := peerKey("192.0.2.1:1000"); got != "192.0.2.1" {
		t.Errorf("IPv4 key = %q, want 192.0.2.1", got)
	}
}

func TestClientIP(t *testing.T) {
	for addr, want := range map[string]string{
		"192.0.2.1:1000":   "192.0.2.1",
		"[2001:db8::1]:80": "2001:db8::/64",
		"pipe":             "pipe",
	} {
		var got string
		h := WithClientIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r.Context()) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = addr
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got != want {
			t.Errorf("ClientIP for %q = %q, want %q", addr, got, want)
		}
	}
	if ip := ClientIP(context.Background()); ip != "" {
		t.Errorf("ClientIP outside a request = %q", ip)
	}
}

func TestClientIPBehindProxy(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	var got string
	h := ClientIPBehind(trusted)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r.Context()) }))
	for _, c := range []struct{ peer, xff, want string }{
		{"10.0.0.1:1", "6.6.6.6, 203.0.113.7", "203.0.113.7"},
		{"10.0.0.1:1", "203.0.113.7, 10.0.0.2", "203.0.113.7"},
		{"10.0.0.1:1", "", "10.0.0.1"},
		{"10.0.0.1:1", "junk", "10.0.0.1"},
		{"198.51.100.1:1", "203.0.113.7", "198.51.100.1"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got != c.want {
			t.Errorf("peer %s xff %q: client %q, want %q", c.peer, c.xff, got, c.want)
		}
	}
}
