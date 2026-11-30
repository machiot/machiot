package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/httpserver"
)

type commandJSON struct {
	ID        string          `json:"id"`
	DeviceID  string          `json:"device_id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	Status    string          `json:"status"`
	Reason    string          `json:"reason"`
	Result    json.RawMessage `json:"result"`
	Exp       time.Time       `json:"exp"`
	CreatedBy string          `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
	AckedAt   *time.Time      `json:"acked_at"`
	Attempts  int             `json:"attempts"`
}

func toCommand(c commands.Command) commandJSON {
	return commandJSON{ID: c.ID, DeviceID: c.DeviceID, Name: c.Name, Args: c.Args, Status: string(c.Status),
		Reason: string(c.Reason), Result: c.Result, Exp: c.Exp, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt,
		AckedAt: c.AckedAt, Attempts: c.Attempts}
}

type sendRequest struct {
	Name       string          `json:"name"`
	Args       json.RawMessage `json:"args"`
	TTLSeconds int             `json:"ttl_seconds"`
}

// maxTTLSeconds is 366 days. It bounds ttl_seconds before the multiplication
// to time.Duration, which would otherwise overflow and could wrap into range.
const maxTTLSeconds = 86400 * 366

// commandError answers a commands error: 404, 400, 409 or 500.
func commandError(w http.ResponseWriter, d Deps, err error) {
	switch {
	case errors.Is(err, commands.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device or command")
	case errors.Is(err, commands.ErrInvalid):
		// The text names the bad name, key or TTL; it never holds a secret.
		httpserver.WriteError(w, http.StatusBadRequest, "invalid_command", err.Error())
	case errors.Is(err, commands.ErrDevice):
		// Well formed, but the board, its bus or max_envelope forbids it.
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "device_mismatch", err.Error())
	case errors.Is(err, commands.ErrFeatureAbsent):
		httpserver.WriteError(w, http.StatusConflict, "feature_absent", err.Error())
	default:
		internal(w, d.Log, "command", err)
	}
}

func sendCommand(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req sendRequest
		if !httpserver.ReadJSON(w, r, &req, 8192) {
			return
		}
		if req.TTLSeconds < 0 || req.TTLSeconds > maxTTLSeconds {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_command", "ttl_seconds must be between 0 and 31622400")
			return
		}
		sess := session(r)
		c, err := d.Commands.Create(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), commands.New{
			Name: req.Name, Args: req.Args, TTL: time.Duration(req.TTLSeconds) * time.Second, CreatedBy: actor(sess),
		})
		if err != nil {
			commandError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusCreated, toCommand(c))
	})
}

func listCommands(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cs, err := d.Commands.List(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			commandError(w, d, err)
			return
		}
		out := make([]commandJSON, 0, len(cs))
		for _, c := range cs {
			out = append(out, toCommand(c))
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"commands": out})
	})
}

func getCommand(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := d.Commands.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			commandError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toCommand(c))
	})
}
