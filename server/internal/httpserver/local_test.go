package httpserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocal(t *testing.T) {
	for _, c := range []struct {
		conn, host string
		want       bool
	}{
		{"127.0.0.1:8444", "localhost:8444", true},
		{"127.0.0.1:8444", "127.0.0.1:8444", true},
		{"127.0.0.1:8443", "localhost:8443", false},     // the device listener
		{"192.168.1.5:8444", "192.168.1.5:8444", false}, // LAN
		{"127.0.0.1:8444", "evil.example:8444", false},  // DNS rebinding
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = c.host
		a, _ := net.ResolveTCPAddr("tcp", c.conn)
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, a))
		if got := Local(r, "127.0.0.1:8444"); got != c.want {
			t.Errorf("%s via %s: %v", c.host, c.conn, got)
		}
	}
}
