package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/users"
)

var liveEvery = 30 * time.Second

const maxFollow = panels.MaxFollow

func liveEvents(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := session(r)
		devs := slices.DeleteFunc(r.URL.Query()["device"], func(id string) bool { return id == "" })
		if len(devs) > maxFollow {
			httpserver.WriteError(w, http.StatusBadRequest, "too_many_devices", fmt.Sprintf("follow at most %d devices", maxFollow))
			return
		}
		if len(devs) > 0 && !s.HasScope(users.ScopeTelemetryRead) {
			httpserver.WriteError(w, http.StatusForbidden, "insufficient_scope", "following a device needs telemetry:read")
			return
		}
		events, stop := d.Hub.Follow(s.User.OrgID, devs...)
		defer stop()
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := c.CloseRead(r.Context())
		tick := time.NewTicker(liveEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-d.Draining:
				c.Close(websocket.StatusGoingAway, "server shutting down")
				return
			case e, ok := <-events:
				if !ok {
					c.Close(websocket.StatusTryAgainLater, "too slow: reconnect and refetch")
					return
				}
				if err := writeEvent(ctx, c, e); err != nil {
					return
				}
			case <-tick.C:
				if !stillAllowed(d, r.WithContext(ctx)) {
					c.Close(websocket.StatusPolicyViolation, "unauthorised")
					return
				}
				pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					return
				}
			}
		}
	})
}

func writeEvent(ctx context.Context, c *websocket.Conn, e live.Event) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c, e)
}

func stillAllowed(d Deps, r *http.Request) bool {
	ok := false
	d.Users.Allow(users.Viewer, users.ScopeDevicesRead, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		ok = true
	})).ServeHTTP(discard{}, r)
	return ok
}

type discard struct{}

func (discard) Header() http.Header         { return http.Header{} }
func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) WriteHeader(int)             {}
