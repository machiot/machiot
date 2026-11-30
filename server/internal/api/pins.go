package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/pins"
)

type pinJSON struct {
	Pin           int       `json:"pin"`
	Mode          string    `json:"mode"`
	Value         *int      `json:"value"`
	FailSafe      *int      `json:"fail_safe"`
	ReportedMode  string    `json:"reported_mode"`
	ReportedValue *int      `json:"reported_value"`
	Pending       bool      `json:"pending"`
	UpdatedAt     time.Time `json:"updated_at"`
	// Reserved names what holds the pin, such as "I2C bus"; pin commands on it
	// answer 422 device_mismatch.
	Reserved string `json:"reserved,omitempty"`
}

const reservedBus = "I2C bus"

func toPin(p pins.Pin) pinJSON {
	return pinJSON{Pin: p.Pin, Mode: string(p.Mode), Value: p.Value, FailSafe: p.FailSafe,
		ReportedMode: string(p.ReportedMode), ReportedValue: p.ReportedValue, Pending: p.Pending(), UpdatedAt: p.UpdatedAt}
}

func listPins(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// pins.List answers an empty list for an unknown device, so check first.
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		list, err := d.Pins.List(r.Context(), dev.OrgID, dev.ID)
		if err != nil {
			internal(w, d.Log, "list pins", err)
			return
		}
		bus, err := d.Pins.Bus(r.Context(), dev.OrgID, dev.ID)
		if err != nil {
			internal(w, d.Log, "get bus", err)
			return
		}
		out := make([]pinJSON, 0, len(list)+2)
		for _, p := range list {
			out = append(out, toPin(p))
		}
		if b := bus.Desired; b != nil {
			for _, n := range []int{b.SDA, b.SCL} {
				i := slices.IndexFunc(out, func(p pinJSON) bool { return p.Pin == n })
				if i < 0 {
					out = append(out, pinJSON{Pin: n, UpdatedAt: bus.UpdatedAt})
					i = len(out) - 1
				}
				out[i].Reserved = reservedBus
			}
			slices.SortFunc(out, func(a, b pinJSON) int { return a.Pin - b.Pin })
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"pins": out})
	})
}
