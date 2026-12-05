package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/users"
)

// sendCommand creates the command, then waits up to s.wait for its ack on
// the live hub and returns the command as GET /commands/{id} has it. It
// subscribes before creating, so an instant ack cannot be missed.
func (s *server) sendCommand(t tool) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		method, target, body, err := t.request(req.Params.Arguments)
		if err != nil {
			return invalidArguments(err), nil
		}
		var events <-chan live.Event
		if sess, ok := users.FromContext(ctx); ok {
			ch, stop := s.hub.Subscribe(sess.User.OrgID)
			defer stop()
			events = ch
		}
		status, reply := s.x.do(ctx, authz(req), method, target, body)
		var c struct{ ID, Status string }
		if status != http.StatusCreated || json.Unmarshal(reply, &c) != nil || c.Status != string(commands.Pending) {
			return result(status, reply), nil
		}
		timer := time.NewTimer(s.wait)
		defer timer.Stop()
	wait:
		for {
			select {
			case e, open := <-events: // nil channel (no session) blocks: falls to the timer
				if !open {
					break wait // dropped as a slow subscriber: read the command now
				}
				// Create itself publishes the pending status: wait for a later one.
				if cs, ok := e.Data.(live.CommandStatus); ok && e.Type == live.TypeCommand && cs.ID == c.ID && cs.Status != commands.Pending {
					break wait
				}
			case <-timer.C:
				r := result(status, reply) // Content[0] stays the REST JSON
				r.Content = append(r.Content, &sdk.TextContent{Text: "The device has not acked within " + s.wait.String() + ". Check later with get_command; do not resend."})
				return r, nil
			case <-ctx.Done():
				return result(status, reply), nil
			}
		}
		return result(s.x.do(ctx, authz(req), http.MethodGet, "/api/v1/commands/"+c.ID, nil)), nil
	}
}
