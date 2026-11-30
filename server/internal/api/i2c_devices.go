package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/i2c/hd44780"
	"github.com/machiot/machiot/server/internal/i2c/ssd1306"
	"github.com/machiot/machiot/server/internal/pins"
)

// i2cDeviceJSON is a device attached to a board's I2C bus.
// StreamMS is null when the chip does not stream.
type i2cDeviceJSON struct {
	Addr      int       `json:"addr"`
	Driver    string    `json:"driver"`
	Inited    bool      `json:"inited"`
	StreamMS  *int      `json:"stream_ms"`
	Range     int       `json:"range"`
	CreatedAt time.Time `json:"created_at"`
}

func toI2CDevice(a pins.Attached) i2cDeviceJSON {
	return i2cDeviceJSON{Addr: a.Addr, Driver: a.Driver, Inited: a.Inited, StreamMS: a.StreamMS, Range: a.Range, CreatedAt: a.CreatedAt}
}

// attachedError writes the reply for an Attach, Detach or AttachedAt error.
func attachedError(w http.ResponseWriter, d Deps, err error) {
	switch {
	case errors.Is(err, pins.ErrNotFound):
		httpserver.WriteError(w, http.StatusNotFound, "not_found", "no such device or I2C device")
	case errors.Is(err, pins.ErrAttachInvalid):
		// The text names the bad address or driver.
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_device", err.Error())
	case errors.Is(err, pins.ErrAddrTaken):
		httpserver.WriteError(w, http.StatusConflict, "addr_taken", "an I2C device is already attached at that address")
	default:
		internal(w, d.Log, "i2c device", err)
	}
}

func listI2CDevices(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		list, err := d.Pins.ListAttached(r.Context(), dev.OrgID, dev.ID)
		if err != nil {
			internal(w, d.Log, "list i2c devices", err)
			return
		}
		out := make([]i2cDeviceJSON, 0, len(list))
		for _, a := range list {
			out = append(out, toI2CDevice(a))
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"devices": out})
	})
}

type attachRequest struct {
	Addr   int    `json:"addr"`
	Driver string `json:"driver"`
}

func attachI2CDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req attachRequest
		if !httpserver.ReadJSON(w, r, &req, 256) {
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
		if !p.HasCap("i2c") {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_device", "board "+dev.Board+" has no I2C bus")
			return
		}
		// A missing addr or driver is 0 or "", which Attach refuses as invalid.
		a, err := d.Pins.Attach(r.Context(), dev.OrgID, dev.ID, req.Addr, req.Driver)
		if err != nil {
			attachedError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusCreated, toI2CDevice(a))
	})
}

// addrParam is the {addr} path value; false when it is not a number.
func addrParam(r *http.Request) (int, bool) {
	addr, err := strconv.Atoi(chi.URLParam(r, "addr"))
	return addr, err == nil
}

func detachI2CDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dev, ok := findDevice(w, r, d)
		if !ok {
			return
		}
		addr, ok := addrParam(r)
		if !ok {
			attachedError(w, d, pins.ErrNotFound)
			return
		}
		if err := d.Pins.Detach(r.Context(), dev.OrgID, dev.ID, addr); err != nil {
			attachedError(w, d, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// streamRequest changes a stream. A field left out keeps its value; a null
// stream_ms stops the stream, so stream_ms stays raw to tell null from absent.
type streamRequest struct {
	StreamMS json.RawMessage `json:"stream_ms"`
	Range    *int            `json:"range"`
}

func patchI2CDevice(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req streamRequest
		if !httpserver.ReadJSON(w, r, &req, 256) {
			return
		}
		dev, a, ok := findAttached(w, r, d)
		if !ok {
			return
		}
		var ms *int
		setMS := req.StreamMS != nil
		if setMS {
			if string(req.StreamMS) != "null" {
				var v int
				if err := json.Unmarshal(req.StreamMS, &v); err != nil {
					httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_stream", "stream_ms must be null or a whole number of milliseconds")
					return
				}
				ms = &v
			}
		}
		p, err := profiles.Load(dev.Board)
		if err != nil {
			internal(w, d.Log, "load board", err)
			return
		}
		maxXfer := 0 // a board without a bus cannot turn one on, so it never streams
		if p.I2C != nil {
			maxXfer = p.I2C.MaxXfer
		}
		a, err = d.Pins.SetStream(r.Context(), dev.OrgID, dev.ID, maxXfer, a.Addr, ms, setMS, req.Range)
		if err != nil {
			streamError(w, d, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, toI2CDevice(a))
	})
}

// streamError writes the reply for a SetStream error.
func streamError(w http.ResponseWriter, d Deps, err error) {
	switch {
	case errors.Is(err, pins.ErrStreamInvalid):
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_stream", err.Error())
	case errors.Is(err, pins.ErrNotStreamable):
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "not_streamable", "only an ADS1115 can stream")
	case errors.Is(err, pins.ErrBusOff):
		httpserver.WriteError(w, http.StatusConflict, "bus_off", "turn the I2C bus on first")
	case errors.Is(err, pins.ErrJobLimit):
		// The text names the limit, such as rate.
		httpserver.WriteError(w, http.StatusUnprocessableEntity, "job_limit", err.Error())
	default:
		attachedError(w, d, err)
	}
}

// findAttached answers 404 (or 500) and false unless {id} is a device of the
// caller's organisation with a device attached at {addr}.
func findAttached(w http.ResponseWriter, r *http.Request, d Deps) (devices.Device, pins.Attached, bool) {
	dev, ok := findDevice(w, r, d)
	if !ok {
		return dev, pins.Attached{}, false
	}
	addr, ok := addrParam(r)
	if !ok {
		attachedError(w, d, pins.ErrNotFound)
		return dev, pins.Attached{}, false
	}
	a, err := d.Pins.AttachedAt(r.Context(), dev.OrgID, dev.ID, addr)
	if err != nil {
		attachedError(w, d, err)
		return dev, a, false
	}
	return dev, a, true
}

type textRequest struct {
	Lines     []string `json:"lines"`
	Backlight *bool    `json:"backlight"` // LCD only; nil is on
}

// sendI2CText draws lines on an attached SSD1306 or HD44780 LCD (docs/i2c.md).
// An LCD text is one command; it re-inits the LCD first until an init
// has acked, and always when lines is empty (Clear). An SSD1306 frame
// becomes one i2c.xfer command, or more when one would exceed the board's
// max_envelope. Each goes through commands.Create, so the bus and size checks
// apply. If a later Create fails, the earlier commands stay queued.
func sendI2CText(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req textRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		dev, a, ok := findAttached(w, r, d)
		if !ok {
			return
		}
		p, err := profiles.Load(dev.Board)
		if err != nil {
			internal(w, d.Log, "load board", err)
			return
		}
		if p.I2C == nil {
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "device_mismatch", "board has no I2C bus")
			return
		}
		var args []json.RawMessage
		switch a.Driver {
		case "hd44780":
			var arg json.RawMessage
			arg, err = hd44780.Command(a.Addr, req.Lines, !a.Inited || len(req.Lines) == 0, req.Backlight == nil || *req.Backlight, p.I2C.MaxXfer)
			args = []json.RawMessage{arg}
		case "ssd1306":
			args, err = ssd1306.Commands(a.Addr, req.Lines, !a.Inited, p.I2C.MaxXfer, p.Limits.MaxEnvelope)
		default:
			err = errors.New("the device at that address is not a display")
		}
		if err != nil {
			// The text says which line or how many lines.
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "invalid_text", err.Error())
			return
		}
		sess := session(r)
		out := make([]commandJSON, 0, len(args))
		for _, arg := range args {
			c, err := d.Commands.Create(r.Context(), dev.OrgID, dev.ID, commands.New{Name: "i2c.xfer", Args: arg, CreatedBy: actor(sess)})
			if err != nil {
				commandError(w, d, err)
				return
			}
			out = append(out, toCommand(c))
		}
		httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"commands": out})
	})
}
