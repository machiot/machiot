package devices

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/httpserver"
)

// maxProvisionBody bounds the provisioning request body.
const maxProvisionBody = 4096

// Endpoints lists the device transports a newly provisioned device can use,
// matching the listeners the server starts: plaintext MQTT on
// transport.mqtt.plain_addr (dev_mode only) when set, otherwise MQTTS on
// transport.mqtt.addr when server.tls is configured. The ws and http
// transports share the public HTTP listener, so their URLs come from
// server.public_url.
func Endpoints(cfg config.Config) (map[string]string, error) {
	pub, err := url.Parse(cfg.Server.PublicURL)
	if err != nil {
		return nil, fmt.Errorf("server.public_url: %w", err)
	}
	eps := map[string]string{}
	if m := cfg.Transport.MQTT; m.Enabled {
		scheme, addr := "", ""
		switch {
		case m.PlainAddr != "":
			scheme, addr = "mqtt", m.PlainAddr
		case cfg.Server.TLS.CertFile != "" && cfg.Server.TLS.KeyFile != "":
			scheme, addr = "mqtts", m.Addr
		}
		if scheme != "" {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("transport.mqtt: %w", err)
			}
			eps["mqtt"] = scheme + "://" + net.JoinHostPort(pub.Hostname(), port)
		}
	}
	if cfg.Transport.WS.Enabled {
		// The ws endpoint shares the public listener, so its scheme follows public_url.
		if scheme, ok := map[string]string{"https": "wss", "http": "ws"}[pub.Scheme]; ok {
			w := *pub
			w.Scheme = scheme
			w.Path = "/v1/device/ws"
			eps["ws"] = w.String()
		}
	}
	if cfg.Transport.HTTPPoll.Enabled {
		h := *pub
		h.Path = "/v1/device"
		eps["http"] = h.String()
	}
	return eps, nil
}

type provisionRequest struct {
	Token string `json:"token"`
	Board string `json:"board"`
	FW    string `json:"fw"`
}

type provisionResponse struct {
	DeviceID  string            `json:"device_id"`
	Secret    string            `json:"secret"`
	Endpoints map[string]string `json:"endpoints"`
}

// ProvisionHandler serves POST /v1/device/provision (protocol §8).
func ProvisionHandler(svc *Service, endpoints map[string]string, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req provisionRequest
		if !httpserver.DecodeJSON(w, r, &req, maxProvisionBody) {
			return
		}
		if req.Token == "" || req.Board == "" {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", `body must be {"token": ..., "board": ..., "fw": ...}`)
			return
		}
		p, err := svc.Provision(r.Context(), req.Token, req.Board, req.FW)
		switch {
		case errors.Is(err, ErrInvalidToken):
			httpserver.WriteError(w, http.StatusUnauthorized, "invalid_token", ErrInvalidToken.Error())
		case errors.Is(err, ErrUnknownBoard):
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "unknown_board", ErrUnknownBoard.Error())
		case errors.Is(err, ErrBoardMismatch):
			httpserver.WriteError(w, http.StatusUnprocessableEntity, "board_mismatch", ErrBoardMismatch.Error())
		case err != nil:
			log.Error("provisioning failed", "err", err)
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "provisioning failed")
		default:
			log.Info("device provisioned", "device_id", p.DeviceID, "org_id", p.OrgID, "board", req.Board)
			httpserver.WriteJSON(w, http.StatusOK, provisionResponse{DeviceID: p.DeviceID, Secret: p.Secret, Endpoints: endpoints})
		}
	})
}
