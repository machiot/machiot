package cli

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/store/storetest"
)

// freeAddr returns a 127.0.0.1 address that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// serveEnv sets a dev environment on a fresh database that `machiotd serve` can
// start in: HTTP on a random port, plaintext MQTT on a free port (returned).
func serveEnv(t *testing.T) string {
	t.Helper()
	devEnv(t, storetest.URL(t))
	broker := freeAddr(t)
	t.Setenv("MACHIOT_SERVER_ADDR", "127.0.0.1:0")
	t.Setenv("MACHIOT_TRANSPORT_MQTT_PLAIN_ADDR", broker)
	t.Setenv("MACHIOT_LOG_LEVEL", "error")
	return broker
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	serveEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already over: serve must start, notice, and shut down cleanly

	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"serve"})
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v\n%s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("serve ignored the end of its context")
	}
}
