package api

import (
	"net/http"

	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/updater"
)

func getUpdates(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.Updater == nil {
			ver := d.Cfg.Version
			if ver == "" {
				ver = "dev"
			}
			httpserver.WriteJSON(w, http.StatusOK, updater.Status{
				Desktop:        d.Cfg.Server.LocalAddr != "",
				CurrentVersion: ver,
				State:          updater.StateIdle,
			})
			return
		}
		st := d.Updater.Status()
		// install is loopback-only, so don't offer the button to a LAN browser.
		st.CanInstall = st.CanInstall && httpserver.Local(r, d.Cfg.Server.LocalAddr)
		httpserver.WriteJSON(w, http.StatusOK, st)
	})
}

type updatePrefsRequest struct {
	AutoDownload *bool `json:"auto_download"`
}

func patchUpdates(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !updatesOn(d) {
			httpserver.WriteError(w, http.StatusConflict, "updates_off", "updates are turned off (updates.enabled)")
			return
		}
		var req updatePrefsRequest
		if !httpserver.ReadJSON(w, r, &req, 4096) {
			return
		}
		if req.AutoDownload == nil {
			httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", "auto_download is required")
			return
		}
		st, err := d.Updater.SetAutoDownload(*req.AutoDownload)
		if err != nil {
			internal(w, d.Log, "update preferences", err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, st)
	})
}

func checkUpdates(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !updatesOn(d) {
			httpserver.WriteError(w, http.StatusConflict, "updates_off", "updates are turned off (updates.enabled)")
			return
		}
		st, err := d.Updater.Check(r.Context())
		if err != nil {
			httpserver.WriteError(w, http.StatusBadGateway, "update_check_failed", err.Error())
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, st)
	})
}

func downloadUpdate(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !updatesOn(d) {
			httpserver.WriteError(w, http.StatusConflict, "updates_off", "updates are turned off (updates.enabled)")
			return
		}
		st := d.Updater.Status()
		// The last check may have found only the running version (or failed after
		// that), so require a strictly newer release before downloading anything.
		if !updater.IsNewer(st.CurrentVersion, st.LatestVersion) {
			httpserver.WriteError(w, http.StatusConflict, "no_update", "no newer release is available")
			return
		}
		if st.State == updater.StateDownloaded {
			httpserver.WriteJSON(w, http.StatusOK, st)
			return
		}
		d.Updater.StartDownload()
		httpserver.WriteJSON(w, http.StatusAccepted, d.Updater.Status())
	})
}

func installUpdate(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !httpserver.Local(r, d.Cfg.Server.LocalAddr) {
			httpserver.WriteError(w, http.StatusForbidden, "forbidden", "updates can only be installed from this computer in desktop mode")
			return
		}
		if !updatesOn(d) {
			httpserver.WriteError(w, http.StatusConflict, "updates_off", "updates are turned off (updates.enabled)")
			return
		}
		res, err := d.Updater.Install()
		if err != nil {
			httpserver.WriteError(w, http.StatusConflict, "update_not_ready", err.Error())
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, res)
	})
}

// updatesOn reports whether updates.enabled is on. When off, the updater is
// read-only: nothing may contact GitHub or write to updates.dir.
func updatesOn(d Deps) bool {
	return d.Updater != nil && d.Updater.Status().Enabled
}
