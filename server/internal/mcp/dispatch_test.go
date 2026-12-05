package mcp

import (
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestResult(t *testing.T) {
	cases := []struct {
		status  int
		body    string
		isError bool
		text    string
	}{
		{200, `{"devices":[]}`, false, `{"devices":[]}`},
		{204, ``, false, `{"ok":true}`},
		{403, `{"error":{"code":"insufficient_scope"}}`, true, `HTTP 403: {"error":{"code":"insufficient_scope"}}`},
	}
	for _, c := range cases {
		r := result(c.status, []byte(c.body))
		if r.IsError != c.isError {
			t.Errorf("%d: IsError %v", c.status, r.IsError)
		}
		if got := r.Content[0].(*sdk.TextContent).Text; got != c.text {
			t.Errorf("%d: text %q, want %q", c.status, got, c.text)
		}
	}
}

func TestDispatchListDevices(t *testing.T) {
	f := newFixture(t)
	tok := f.token(t, "viewer", "devices:read")
	f.device(t, "kitchen")
	status, body := f.x.do(ctx, tok, http.MethodGet, "/api/v1/devices", nil)
	if status != 200 || !strings.Contains(string(body), `"kitchen"`) {
		t.Fatalf("%d %s", status, body)
	}
	status, _ = f.x.do(ctx, "", http.MethodGet, "/api/v1/devices", nil)
	if status != 401 {
		t.Fatalf("no token: %d", status)
	}
}
