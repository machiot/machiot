package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/pins"
)

type busJSON struct {
	Desired   *msg.I2CBus `json:"desired,omitempty"`
	Reported  *msg.I2CBus `json:"reported,omitempty"`
	Pending   bool        `json:"pending,omitempty"`
	UpdatedAt *time.Time  `json:"updated_at,omitempty"`
}

func toBus(b pins.Bus) busJSON {
	out := busJSON{Desired: b.Desired, Reported: b.Reported, Pending: b.Pending()}
	if !b.UpdatedAt.IsZero() {
		out.UpdatedAt = &b.UpdatedAt
	}
	return out
}

// findDevice answers 404 (or 500) and false unless {id} is a device of the
// caller's organisation.
func findDevice(w http.ResponseWriter, r *http.Request, d Deps) (devices.Device, bool) {
	dev, err := d.Devices.Get(r.Context(), session(r).User.OrgID, chi.URLParam(r, "id"))
	if errors.Is(err, devices.ErrNotFound) {
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
		return dev, false
	}
	if err != nil {
		internal(w, d.Log, "get device", err)
		return dev, false
	}
	return dev, true
}

// busError writes the reply for a PutBus or DeleteBus error.
func busError(w http.ResponseWriter, d Deps, err error) {
	switch {
	case errors.Is(err, pins.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device")
	case errors.Is(err, pins.ErrBusInvalid):
		// The text names the pins, the speed or the pin in the way.
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_bus", err.Error())
	default:
		internal(w, d.Log, "i2c bus", err)
	}
}

func getBus(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		b, err := d.Pins.Bus(r.Context(), dev.OrgID, dev.ID)
		if err != nil {
			internal(w, d.Log, "get bus", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toBus(b))
	})
}

type busRequest struct {
	SDA *int `json:"sda"`
	SCL *int `json:"scl"`
	HZ  *int `json:"hz"`
}

func putBus(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req busRequest
		if !httpserver.ReadJSON(w, r, &req, 256) {
			return
		}
		if req.SDA == nil || req.SCL == nil || req.HZ == nil {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_bus", "sda, scl and hz are required")
			return
		}
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		p, err := profiles.Load(dev.Board)
		if err != nil {
			internal(w, d.Log, "load board", err)
			return
		}
		b, err := d.Pins.PutBus(r.Context(), dev.OrgID, dev.ID, p, msg.I2CBus{SDA: *req.SDA, SCL: *req.SCL, HZ: *req.HZ})
		if err != nil {
			busError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toBus(b))
	})
}

func deleteBus(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		b, err := d.Pins.DeleteBus(r.Context(), dev.OrgID, dev.ID)
		if err != nil {
			busError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toBus(b))
	})
}
