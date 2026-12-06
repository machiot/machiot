// Package api serves the REST API under /api/v1 for devices, pins, loops and
// commands. Auth and users live in package users. The organisation of
// every call comes from the session, never from the request.
package api

import (
	"log/slog"
	"net/http"
	"time"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/alerts"
	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/deploys"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/live"
	"github.com/machiot/machiot/server/internal/loops"
	"github.com/machiot/machiot/server/internal/ota"
	"github.com/machiot/machiot/server/internal/panels"
	"github.com/machiot/machiot/server/internal/pins"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/updater"
	"github.com/machiot/machiot/server/internal/users"
)

// Deps are the services the API serves.
type Deps struct {
	fx.In
	Users     *users.Service
	Devices   *devices.Service
	Pins      *pins.Service
	Commands  *commands.Service
	Telemetry *telemetry.Service
	Alerts    *alerts.Service
	Firmware  *ota.Service
	Rollouts  *ota.Rollouts
	Loops     *loops.Service
	Panels    *panels.Service
	Deploys   *deploys.Service
	Hub       *live.Hub
	Draining  httpserver.Draining
	Log       *slog.Logger
	Cfg       config.Config
	Updater   *updater.Service `optional:"true"`
}

// Routes returns every /api/v1 route of this package.
func Routes(d Deps) []httpserver.Route {
	u := d.Users
	locks := &lockout{fails: map[string]*strike{}}
	perLink, perIP := httpserver.NewLimiter(120, 30), httpserver.NewLimiter(60, 20) // public act
	reads, conns := httpserver.NewLimiter(60, panels.MaxWidgets), &connCap{} // public live and series, per IP
	return []httpserver.Route{
		{Method: http.MethodGet, Pattern: "/api/v1/devices", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listDevices(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getDevice(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/provisioning-tokens", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, createProvisioningToken(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/device-setup", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, deviceSetup(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/wifi-networks", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, wifiNetworks(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/firmware-images/{board}", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, factoryImage(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/desktop/status", Handler: desktopStatus(d)},
		{Method: http.MethodGet, Pattern: "/api/v1/updates", Handler: u.Require(users.Admin, users.Ready(getUpdates(d)))},
		{Method: http.MethodPatch, Pattern: "/api/v1/updates", Handler: u.Require(users.Admin, users.Ready(patchUpdates(d)))},
		{Method: http.MethodPost, Pattern: "/api/v1/updates/check", Handler: u.Require(users.Admin, users.Ready(checkUpdates(d)))},
		{Method: http.MethodPost, Pattern: "/api/v1/updates/download", Handler: u.Require(users.Admin, users.Ready(downloadUpdate(d)))},
		{Method: http.MethodPost, Pattern: "/api/v1/updates/install", Handler: u.Require(users.Admin, users.Ready(installUpdate(d)))},
		{Method: http.MethodPatch, Pattern: "/api/v1/devices/{id}", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, renameDevice(d))},
		{Method: http.MethodDelete, Pattern: "/api/v1/devices/{id}", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, revokeDevice(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/pins", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listPins(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/loop", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getLoop(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/devices/{id}/loop", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, putLoop(d))},
		{Method: http.MethodDelete, Pattern: "/api/v1/devices/{id}/loop", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, deleteLoop(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/loop/run", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, setLoopRun(d, true))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/loop/stop", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, setLoopRun(d, false))},
		{Method: http.MethodPut, Pattern: "/api/v1/devices/{id}/loop/params/{name}", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, putLoopParam(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/devices/{id}/loop/inputs/{pin}", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, putLoopInput(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/deploys", Handler: u.Allow(users.Operator, users.ScopeOTAWrite, startDeploy(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/deploy", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getDeploy(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/i2c", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getBus(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/devices/{id}/i2c", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, putBus(d))},
		{Method: http.MethodDelete, Pattern: "/api/v1/devices/{id}/i2c", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, deleteBus(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/i2c/devices", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listI2CDevices(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/i2c/devices", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, attachI2CDevice(d))},
		{Method: http.MethodDelete, Pattern: "/api/v1/devices/{id}/i2c/devices/{addr}", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, detachI2CDevice(d))},
		{Method: http.MethodPatch, Pattern: "/api/v1/devices/{id}/i2c/devices/{addr}", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, patchI2CDevice(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/i2c/devices/{addr}/text", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, sendI2CText(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/telemetry", Handler: u.Allow(users.Viewer, users.ScopeTelemetryRead, queryTelemetry(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/telemetry/keys", Handler: u.Allow(users.Viewer, users.ScopeTelemetryRead, listTelemetryKeys(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/alerts", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listAlerts(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/alerts/{id}/ack", Handler: u.Allow(users.Operator, users.ScopeDevicesWrite, ackAlert(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/firmware", Handler: u.Allow(users.Admin, users.ScopeOTAWrite, uploadFirmware(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/firmware", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listFirmware(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/firmware/{id}", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getFirmware(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/rollouts", Handler: u.Allow(users.Operator, users.ScopeOTAWrite, createRollout(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/rollouts", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listRollouts(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/rollouts/{id}", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getRollout(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/rollouts/{id}/jobs", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, rolloutJobs(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/rollouts/{id}/cancel", Handler: u.Allow(users.Operator, users.ScopeOTAWrite, cancelRollout(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/devices/{id}/commands", Handler: u.Allow(users.Operator, users.ScopeCommandsWrite, sendCommand(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/devices/{id}/commands", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listCommands(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/commands/{id}", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getCommand(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/panels", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, listPanels(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/panels", Handler: u.Allow(users.Operator, users.ScopeDevicesWrite, createPanel(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/panels/order", Handler: u.Allow(users.Operator, users.ScopeDevicesWrite, orderPanels(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/panels/{id}", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, getPanel(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/panels/{id}", Handler: u.Allow(users.Operator, users.ScopeDevicesWrite, savePanel(d))},
		{Method: http.MethodDelete, Pattern: "/api/v1/panels/{id}", Handler: u.Allow(users.Operator, users.ScopeDevicesWrite, deletePanel(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/panels/{id}/sharing", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, getSharing(d))},
		{Method: http.MethodPut, Pattern: "/api/v1/panels/{id}/sharing", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, putSharing(d))},
		{Method: http.MethodPost, Pattern: "/api/v1/panels/{id}/sharing/regenerate", Handler: u.Allow(users.Admin, users.ScopeDevicesWrite, regenerateLink(d))},
		{Method: http.MethodGet, Pattern: "/api/v1/live", Handler: u.Allow(users.Viewer, users.ScopeDevicesRead, liveEvents(d))},
		// Public panel links: no session; the token picks the panel (docs/panels.md#sharing).
		{Method: http.MethodGet, Pattern: "/api/v1/public/panels/{token}", Handler: getPublicPanel(d, reads)},
		{Method: http.MethodPost, Pattern: "/api/v1/public/panels/{token}/unlock", Handler: unlockPublicPanel(d, locks, reads)},
		{Method: http.MethodPost, Pattern: "/api/v1/public/panels/{token}/widgets/{wid}/act", Handler: actPublicPanel(d, perLink, perIP)},
		{Method: http.MethodGet, Pattern: "/api/v1/public/panels/{token}/live", Handler: livePublicPanel(d, reads, conns)},
		{Method: http.MethodGet, Pattern: "/api/v1/public/panels/{token}/widgets/{wid}/series", Handler: seriesPublicPanel(d, reads)},
	}
}

// session is the caller's session; Allow guarantees there is one.
func session(r *http.Request) users.Session {
	s, _ := users.FromContext(r.Context())
	return s
}

// actor is the audit name of the caller: the token when a token made the request.
func actor(s users.Session) string {
	if s.TokenID != "" {
		return "token:" + s.TokenID
	}
	return "user:" + s.User.ID
}

// internal logs err and answers 500.
func internal(w http.ResponseWriter, log *slog.Logger, what string, err error) {
	log.Error(what, "err", err)
	httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
}

type deviceJSON struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Board     string     `json:"board"`
	FWVersion string     `json:"fw_version"`
	Status    string     `json:"status"`
	Online    bool       `json:"online"`
	LastSeen  *time.Time `json:"last_seen"`
	CreatedAt time.Time  `json:"created_at"`
	Caps      []string   `json:"caps"`
}

func toDevice(d devices.Device) deviceJSON {
	return deviceJSON{ID: d.ID, Name: d.Name, Board: d.Board, FWVersion: d.FWVersion, Status: d.Status,
		Online: d.Online, LastSeen: d.LastSeen, CreatedAt: d.CreatedAt, Caps: d.Caps}
}

// Module contributes every route of this package.
var Module = fx.Module("api",
	fx.Provide(fx.Annotate(Routes, fx.ResultTags(`group:"routes,flatten"`))),
)
