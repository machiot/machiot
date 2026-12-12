package cli

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/store/storetest"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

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
	cancel()

	root := NewRoot(&Desktop{})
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
