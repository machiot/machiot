package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/loops"
)

// maxGraphBody bounds a loop graph: 64 nodes with labels and layout fit in a fraction of it.
const maxGraphBody = 256 << 10

type loopJSON struct {
	DeviceID      string          `json:"device_id"`
	Graph         json.RawMessage `json:"graph"`
	Run           bool            `json:"run"`
	Params        []loops.Value   `json:"params"`
	Slots         map[string]int  `json:"slots"`
	SourceID      string          `json:"source_id"`
	FirmwareID    *string         `json:"firmware_id"` // null: edited since the last deploy
	ReportedID    string          `json:"reported_id"`
	ReportedState string          `json:"reported_state"`
	ReportedR     string          `json:"reported_r,omitempty"`
	UpdatedBy     string          `json:"updated_by"`
	UpdatedAt     time.Time       `json:"updated_at"`
	Warnings      loops.Errors    `json:"warnings,omitempty"`
	Inputs        []loops.Input   `json:"inputs"` // pins loop.force can press
}

func toLoop(l loops.Loop) loopJSON {
	var g loops.Graph
	_ = json.Unmarshal(l.Graph, &g) // a stored graph parsed when it was saved
	return loopJSON{Inputs: loops.InputsOf(g), DeviceID: l.DeviceID, Graph: l.Graph, Run: l.Run, Params: l.Params, Slots: l.Slots,
		SourceID: l.SourceID, FirmwareID: l.FirmwareID, ReportedID: l.ReportedID, ReportedState: l.ReportedState,
		ReportedR: l.ReportedR, UpdatedBy: l.UpdatedBy, UpdatedAt: l.UpdatedAt, Warnings: l.Warnings}
}

// loopError answers a loops error: 422 with node errors, 409 feature_absent, 404, 400 or 500.
func loopError(w http.ResponseWriter, d Deps, err error) {
	var es loops.Errors
	switch {
	case errors.As(err, &es):
		httpserver.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": "compile_failed", "message": es.Error(), "details": map[string]any{"errors": es}})
	case errors.Is(err, commands.ErrFeatureAbsent):
		httpserver.WriteError(w, http.StatusConflict, "feature_absent", err.Error())
	case errors.Is(err, loops.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device or loop")
	case errors.Is(err, loops.ErrUnknownInput):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, loops.ErrUnknownParam):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such loop parameter")
	case errors.Is(err, loops.ErrOutOfRange):
		httpserver.WriteError(w, http.StatusBadRequest, "invalid_loop", err.Error())
	default:
		internal(w, d.Log, "loop", err)
	}
}

func getLoop(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l, err := d.Loops.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
		if err != nil {
			loopError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toLoop(l))
	})
}

// putLoop compiles and deploys; ?dry_run=1 compiles only.
func putLoop(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var g loops.Graph
		if !httpserver.ReadJSON(w, r, &g, maxGraphBody) {
			return
		}
		sess, id := session(r), chi.URLParam(r, "id")
		if r.URL.Query().Get("dry_run") == "1" {
			c, err := d.Loops.Check(r.Context(), sess.User.OrgID, id, g)
			if err != nil {
				loopError(w, d, err)
				return
			}
			out := map[string]any{"source_id": fmt.Sprintf("%08x", c.SourceID), "bytes": len(c.Source)}
			if len(c.Warnings) > 0 {
				out["warnings"] = c.Warnings
			}
			httpserver.WriteJSON(w, http.StatusOK, out)
			return
		}
		l, err := d.Loops.Save(r.Context(), sess.User.OrgID, id, g, actor(sess))
		if err != nil {
			loopError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toLoop(l))
	})
}

// setLoopRun answers POST /loop/run and /loop/stop.
func setLoopRun(d Deps, run bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := session(r)
		l, err := d.Loops.SetRun(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), run, actor(sess))
		if err != nil {
			loopError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toLoop(l))
	})
}

func putLoopParam(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Value *int32 `json:"value"`
		}
		if !httpserver.ReadJSON(w, r, &req, 1024) {
			return
		}
		if req.Value == nil {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_loop", "value is required")
			return
		}
		sess := session(r)
		l, err := d.Loops.SetParam(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), chi.URLParam(r, "name"), *req.Value, actor(sess))
		if err != nil {
			loopError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toLoop(l))
	})
}

// putLoopInput presses a loop input pin over MQTT (loop.force): {"value": n}, or null to let go.
func putLoopInput(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Value *int32 `json:"value"`
		}
		if !httpserver.ReadJSON(w, r, &req, 1024) {
			return
		}
		p, err := strconv.ParseInt(chi.URLParam(r, "pin"), 10, 32)
		if err != nil {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_loop", "pin must be a number")
			return
		}
		sess := session(r)
		if err := d.Loops.Force(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), int32(p), req.Value, actor(sess)); err != nil {
			loopError(w, d, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

func deleteLoop(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := session(r)
		if err := d.Loops.Delete(r.Context(), sess.User.OrgID, chi.URLParam(r, "id"), actor(sess)); err != nil {
			loopError(w, d, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
