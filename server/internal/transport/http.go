package transport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
)

type Authenticator func(ctx context.Context, deviceID, secret string) (devices.Device, error)

func DeviceCredentials(r *http.Request) (id, secret string, ok bool) {
	v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok {
		return "", "", false
	}
	id, secret, ok = strings.Cut(v, ":")
	return id, secret, ok && id != "" && secret != ""
}

func AuthenticateHTTP(w http.ResponseWriter, r *http.Request, auth Authenticator, fails *httpserver.Limiter, log *slog.Logger) (devices.Device, bool) {
	ip := httpserver.ClientIP(r.Context())
	if fails != nil && fails.Empty(ip, time.Now()) {
		fails.Refuse(w)
		return devices.Device{}, false
	}
	id, secret, ok := DeviceCredentials(r)
	var d devices.Device
	err := devices.ErrUnauthorized
	if ok {
		d, err = auth(r.Context(), id, secret)
	}
	switch {
	case errors.Is(err, devices.ErrUnauthorized):
		if fails != nil {
			fails.Take(ip, time.Now())
		}
		httpserver.WriteError(w, http.StatusUnauthorized, "unauthorized", "device credentials are invalid")
		return d, false
	case err != nil:
		log.Error("authenticate device", "err", err)
		httpserver.WriteError(w, http.StatusServiceUnavailable, "unavailable", "try again later")
		return d, false
	}
	return d, true
}
