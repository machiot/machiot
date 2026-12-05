package mcp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/httpserver"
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
		{403, `{"code":"insufficient_scope"}`, true, `HTTP 403: {"code":"insufficient_scope"}`},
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

// A panicking route, an unknown path, a wrong method and a bad path all get
// a flat {code, message, details} error instead of crashing or plain text.
func TestDispatchErrorsAreFlatJSON(t *testing.T) {
	x := routesDispatcher([]httpserver.Route{
		{Method: http.MethodGet, Pattern: "/boom", Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })},
	})
	cases := []struct {
		method, target string
		status         int
		code           string
	}{
		{"GET", "/boom", 500, "internal"},
		{"GET", "/nope", 404, "not_found"},
		{"POST", "/boom", 405, "method_not_allowed"},
		{"GET", "/a b\x7f", 400, "invalid_request"},
	}
	for _, c := range cases {
		status, body := x.do(ctx, "", c.method, c.target, nil)
		var e struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		}
		if err := json.Unmarshal(body, &e); err != nil || status != c.status || e.Code != c.code || e.Message == "" || e.Details == nil {
			t.Errorf("%s %q: %d %s", c.method, c.target, status, body)
		}
	}
	got := text(invalidArguments(errors.New("missing device_id")))
	if got != `HTTP 400: {"code":"invalid_arguments","details":{},"message":"missing device_id"}` {
		t.Errorf("invalidArguments: %s", got)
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
