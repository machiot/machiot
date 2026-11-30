package users

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/machiot/machiot/server/internal/httpserver"
)

// GrafanaHandler serves /grafana/*: it forwards a signed-in dashboard user to
// Grafana's auth proxy as X-WEBAUTH-USER (email) and X-WEBAUTH-ROLE (Editor for
// owner and admin, Viewer otherwise). It checks the cookie itself instead of
// Require, because Grafana's own requests never carry X-CSRF-Token: the cookie
// is SameSite=Lax, and unsafe cross-site requests are refused here. API tokens
// are not accepted; Grafana is for people.
//
// ponytail: Grafana shares the machiotd origin, so a Grafana XSS could call
// /api/v1 as the signed-in user. Accepted for one org with first-party Grafana;
// the upgrade path is serving Grafana from its own origin.
func GrafanaHandler(s *Service, target *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.Host = pr.In.Host // Grafana checks Origin against the host it is served as
		pr.SetXForwarded()
		// The identity headers are set here, on the outgoing request, because the
		// proxy drops every header the client names in Connection before Rewrite.
		for k := range pr.Out.Header {
			if strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Webauth-") {
				delete(pr.Out.Header, k)
			}
		}
		id := pr.In.Context().Value(grafanaIdentity{}).([2]string)
		pr.Out.Header.Set("X-WEBAUTH-USER", id[0])
		pr.Out.Header.Set("X-WEBAUTH-ROLE", id[1])
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "API tokens are not accepted here; sign in")
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && !safeMethod(r.Method) {
			httpserver.WriteError(w, http.StatusForbidden, "csrf_failed", "cross-site request refused")
			return
		}
		c, err := r.Cookie(CookieName)
		if err != nil {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
			return
		}
		sess, err := s.Lookup(r.Context(), c.Value)
		if errors.Is(err, ErrNoSession) {
			httpserver.WriteError(w, http.StatusUnauthorized, "unauthenticated", "session expired or unknown")
			return
		}
		if err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		if sess.SetupRequired {
			httpserver.WriteError(w, http.StatusForbidden, "totp_setup_required", "set up two-factor sign-in first")
			return
		}
		role := "Viewer"
		if sess.User.Role.AtLeast(Admin) {
			role = "Editor"
		}
		r = r.Clone(context.WithValue(r.Context(), grafanaIdentity{}, [2]string{sess.User.Email, role}))
		cookies := r.Cookies()
		r.Header.Del("Cookie")
		for _, ck := range cookies {
			if ck.Name != CookieName {
				r.AddCookie(ck)
			}
		}
		proxy.ServeHTTP(w, r)
	})
}

// grafanaIdentity is the context key for the [email, role] Rewrite sends.
type grafanaIdentity struct{}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}
