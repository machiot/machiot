//go:build !race

package mqtt

import (
	"net"
	"testing"
	"time"
)

func TestSilentSocketDoesNotStallClose(t *testing.T) {
	old := connectTimeout
	connectTimeout = 200 * time.Millisecond
	t.Cleanup(func() { connectTimeout = old })
	b := start(t, testConfig(), nil)
	c, err := net.Dial("tcp", b.PlainAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(100 * time.Millisecond)
	done := make(chan struct{})
	go func() { b.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close stalled on a socket that never sent CONNECT")
	}
}
