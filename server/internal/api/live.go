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

// liveEvery is how often a live socket pings its client and re-checks the
// client's credentials. A variable so tests can shorten it.
var liveEvery = 30 * time.Second

const maxFollow = panels.MaxFollow // one panel's devices; more is a client bug

// liveEvents streams the caller's organisation's events as JSON text
// messages. It never reads from the client.
func liveEvents(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := session(r)
		devs := slices.DeleteFunc(r.URL.Query()["device"], func(id string) bool { return id == "" }) // an empty id follows nothing
		if len(devs) > maxFollow {
			httpserver.WriteError(w, http.StatusBadRequest, "too_many_devices", fmt.Sprintf("follow at most %d devices", maxFollow))
			return
		}
		if len(devs) > 0 && !s.HasScope(users.ScopeTelemetryRead) {
			httpserver.WriteError(w, http.StatusForbidden, "insufficient_scope", "following a device needs telemetry:read")
			return
		}
		// Subscribe before the upgrade, so an event published once the
		// client's handshake has completed is never missed. No device lookup:
		// the hub only carries this organisation's events, so following another
		// organisation's device ID yields nothing.
		events, stop := d.Hub.Follow(s.User.OrgID, devs...)
		defer stop()
		// nil options: only same-origin browsers may upgrade, which stops
		// another site from opening a socket with the user's cookie.
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return // Accept has written the 403 or 426 reply
		}
		defer c.CloseNow()
		ctx := c.CloseRead(r.Context()) // handles pongs; done when the client goes away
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
					// 1008 also means rate-limited: the re-check spends the same budget as any request.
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

// stillAllowed replays the upgrade request's cookie or token through Allow,
// so an ended session, a revoked token or a removed user loses the stream
// within liveEvery.
func stillAllowed(d Deps, r *http.Request) bool {
	ok := false
	d.Users.Allow(users.Viewer, users.ScopeDevicesRead, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		ok = true
	})).ServeHTTP(discard{}, r)
	return ok
}

// discard is a ResponseWriter that throws the reply away.
type discard struct{}

func (discard) Header() http.Header         { return http.Header{} }
func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) WriteHeader(int)             {}
