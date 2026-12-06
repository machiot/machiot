package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/telemetry"
	"github.com/machiot/machiot/server/internal/transport/mqtt"
	"github.com/machiot/machiot/server/internal/users"
)

// isoApp is a running machiotd with two organisations: a (the default) and b.
type isoApp struct {
	cfg    config.Config
	pool   *pgxpool.Pool
	srv    *httptest.Server
	routes []httpserver.Route
	tel    *telemetry.Service
	devs   *devices.Service
	a, b   *tenant
}

// tenant is one organisation's data and its owner's credentials.
type tenant struct {
	org, owner, viewer, email, viewerEmail string
	device, deviceSecret, command, token   string
	alert, firmware, rollout, panel        string
	bearer                                 string       // "Bearer iot_...", every scope
	csrf                                   string       // of the owner's session
	client                                 *http.Client // carries the owner's session cookie
}

// leaks are the strings no reply to another organisation may contain.
func (tn *tenant) leaks() []string {
	return []string{tn.org, tn.owner, tn.viewer, tn.email, tn.viewerEmail, tn.device, tn.command, tn.token, tn.alert, tn.firmware, tn.rollout, tn.panel}
}

func startIsolation(t *testing.T) *isoApp { return startIsolationWith(t, nil) }

// startIsolationWith is startIsolation with the configuration adjusted by tweak.
func startIsolationWith(t *testing.T, tweak func(*config.Config)) *isoApp {
	t.Helper()
	ia := &isoApp{cfg: serveConfig(t)}
	if tweak != nil {
		tweak(&ia.cfg)
	}
	ia.cfg.Auth.SessionTTL = time.Hour // serveConfig leaves it 0, so sessions would expire at once
	var svc *users.Service
	var devs *devices.Service
	var cmds *commands.Service
	var def orgs.Default
	var h http.Handler
	app := fxtest.New(t, Options(ia.cfg),
		fx.Invoke(fx.Annotate(func(rs []httpserver.Route) { ia.routes = rs }, fx.ParamTags(`group:"routes"`))),
		fx.Populate(&svc, &devs, &cmds, &def, &h, &ia.pool, &ia.tel))
	app.RequireStart()
	ia.devs = devs
	t.Cleanup(app.RequireStop)
	ia.srv = httptest.NewServer(h)
	t.Cleanup(ia.srv.Close) // runs before RequireStop

	ctx := context.Background()
	second := ulid.Make().String()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO orgs (id, name) VALUES ($1, 'Second')`, second)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ia.a = ia.tenant(t, svc, devs, cmds, def.ID, "a")
	ia.b = ia.tenant(t, svc, devs, cmds, second, "b")
	return ia
}

// tenant fills organisation org with an owner, a viewer, a device with one
// command, and signs the owner in with a cookie and an all-scope API token.
func (ia *isoApp) tenant(t *testing.T, svc *users.Service, devs *devices.Service, cmds *commands.Service, org, p string) *tenant {
	t.Helper()
	ctx := context.Background()
	tn := &tenant{org: org, email: p + "-owner@example.com", viewerEmail: p + "-viewer@example.com"}
	owner, err := svc.Add(ctx, org, tn.email, authPW, users.Owner)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := svc.Add(ctx, org, tn.viewerEmail, authPW, users.Viewer)
	if err != nil {
		t.Fatal(err)
	}
	tn.owner, tn.viewer = owner.ID, viewer.ID

	pt, err := devs.CreateToken(ctx, org, "esp32-devkit", p+"-device")
	if err != nil {
		t.Fatal(err)
	}
	prov, err := devs.Provision(ctx, pt.Value, "esp32-devkit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	tn.device, tn.deviceSecret = prov.DeviceID, prov.Secret
	// An hour, so the sweeper does not expire it (and change a's rows) mid-test.
	c, err := cmds.Create(ctx, org, tn.device, commands.New{Name: "ping", Args: json.RawMessage(`{}`), TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	tn.command = c.ID

	tn.alert = ulid.Make().String()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO alerts (id, org_id, device_id, kind, value, message)
			SELECT $1, org_id, id, 'watchdog', 1, 'isolation seed' FROM devices WHERE id = $2`, tn.alert, tn.device)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	tn.firmware = ulid.Make().String()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO firmware (id, org_id, board, version, sha256, signature, size)
			SELECT $1, org_id, 'esp32-devkit', '9.9.9', 'aa', '\x30', 1 FROM devices WHERE id = $2`, tn.firmware, tn.device)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Done with no jobs, so the 5 s Tick cannot change it while a's rows are fingerprinted.
	tn.rollout = ulid.Make().String()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ota_rollouts (id, org_id, firmware_id, status, created_by, finished_at)
			SELECT $1, org_id, id, 'done', 'isolation seed', now() FROM firmware WHERE id = $2`, tn.rollout, tn.firmware)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	tn.panel = ulid.Make().String()
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO panels (id, org_id, name, doc) VALUES ($1, $2, 'isolation seed', '{"widgets":[]}')`, tn.panel, tn.org)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// One deployed loop, so a GET of it by a answers 200 (the positive control).
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO loops (device_id, org_id, graph, source_id, updated_by, desired_run)
			SELECT id, org_id, '{"nodes":[],"wires":[]}', 'isolation', 'isolation seed', false FROM devices WHERE id = $1`, tn.device)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// One attached display, so a DELETE of it by b would change a's rows. At
	// 61, not 60: TestSSD1306OnMachiotsim attaches its own at machiotsim's 0x3C.
	if err := store.System(ctx, ia.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO device_i2c_devices (org_id, device_id, addr, driver)
			SELECT org_id, id, 61, 'ssd1306' FROM devices WHERE id = $1`, tn.device)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	jar, _ := cookiejar.New(nil)
	tn.client = &http.Client{Jar: jar}
	st, body := ia.send(t, tn, "cookie", "POST", "/api/v1/auth/login", `{"email":"`+tn.email+`","password":"`+authPW+`"}`)
	var sess struct {
		CSRF string `json:"csrf_token"`
	}
	if st != http.StatusOK || json.Unmarshal([]byte(body), &sess) != nil || sess.CSRF == "" {
		t.Fatalf("%s login: %d %s", p, st, body)
	}
	tn.csrf = sess.CSRF

	scopes, _ := json.Marshal(users.Scopes)
	st, body = ia.send(t, tn, "cookie", "POST", "/api/v1/tokens", `{"name":"all","password":"`+authPW+`","scopes":`+string(scopes)+`}`)
	var tok struct {
		Token  struct{ ID string } `json:"token"`
		Secret string              `json:"secret"`
	}
	if st != http.StatusCreated || json.Unmarshal([]byte(body), &tok) != nil || tok.Secret == "" {
		t.Fatalf("%s token: %d", p, st)
	}
	tn.token, tn.bearer = tok.Token.ID, "Bearer "+tok.Secret
	return tn
}

// send makes one request as tn's owner: with the session cookie and CSRF
// header (auth "cookie") or with the API token (auth "token").
func (ia *isoApp) send(t *testing.T, tn *tenant, auth, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, ia.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c := http.DefaultClient
	if auth == "token" {
		req.Header.Set("Authorization", tn.bearer)
	} else {
		c = tn.client
		if tn.csrf != "" {
			req.Header.Set("X-CSRF-Token", tn.csrf)
		}
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// isoCase is how the suite attacks one route: b's owner calls path, which
// holds a's IDs, once with a token and once with a cookie.
type isoCase struct {
	path       string
	body       string
	want       int    // status for b; a token gets 401 instead when cookieOnly
	cookieOnly bool   // the route does not accept API tokens
	skip       string // why the route needs no attack; it still counts as covered
}

// isoCases has one entry per mounted /api/v1 route. A route without one
// fails TestTenantIsolationHTTP: add the case in the commit that adds the
// route.
func isoCases(a *tenant) map[string]isoCase {
	own := "acts only on the caller's own account"
	return map[string]isoCase{
		"GET /api/v1/openapi.json":                               {skip: "public document with no organisation data"},
		"GET /api/v1/public/panels/{token}":                      {skip: "no session: the share token picks the panel and its organisation (api/public_panels_test.go)"},
		"POST /api/v1/public/panels/{token}/unlock":              {skip: "no session: the share token picks the panel and its organisation (api/public_panels_test.go)"},
		"POST /api/v1/public/panels/{token}/widgets/{wid}/act":   {skip: "no session: the share token picks the panel and its organisation (api/public_panels_test.go)"},
		"GET /api/v1/public/panels/{token}/live":                 {skip: "no session: the share token picks the panel and its organisation (api/public_panels_test.go)"},
		"GET /api/v1/public/panels/{token}/widgets/{wid}/series": {skip: "no session: the share token picks the panel and its organisation (api/public_panels_test.go)"},
		"POST /api/v1/auth/login":                                {skip: "takes an email and password, not IDs; the organisation comes from the account"},
		"POST /api/v1/auth/logout":                               {skip: own},
		"POST /api/v1/auth/2fa/setup":                            {skip: own},
		"POST /api/v1/auth/2fa/enable":                           {skip: own},
		"POST /api/v1/auth/2fa/disable":                          {skip: own},
		"POST /api/v1/auth/password":                             {skip: own},
		"GET /api/v1/auth/me":                                    {path: "/api/v1/auth/me", want: 200, cookieOnly: true},
		"GET /api/v1/setup/owner":                                {skip: "loopback listener only; says whether any user exists, no organisation data"},
		"POST /api/v1/setup/owner":                               {skip: "loopback listener only; creates the first user, 409 once any user exists"},
		"GET /api/v1/desktop/status":                             {skip: "loopback listener only; this process's download progress, no organisation data"},
		"GET /api/v1/updates":                                    {path: "/api/v1/updates", want: 200, cookieOnly: true},
		"PATCH /api/v1/updates":                                  {path: "/api/v1/updates", body: `{"auto_download":false}`, want: 200, cookieOnly: true},
		"POST /api/v1/updates/check":                             {skip: "queries external GitHub releases; host-wide, no organisation data"},
		"POST /api/v1/updates/download":                          {path: "/api/v1/updates/download", want: 409, cookieOnly: true},
		"POST /api/v1/updates/install":                           {path: "/api/v1/updates/install", want: 403, cookieOnly: true},

		"GET /api/v1/device-setup":            {skip: "server URL and CA only, the same for every organisation"},
		"GET /api/v1/wifi-networks":           {skip: "the host's Wi-Fi scan, no organisation data"},
		"GET /api/v1/firmware-images/{board}": {skip: "a board's release firmware image, the same for every organisation"},

		"GET /api/v1/tokens":          {path: "/api/v1/tokens", want: 200, cookieOnly: true},
		"POST /api/v1/tokens":         {path: "/api/v1/tokens", body: `{"name":"b2","password":"` + authPW + `","scopes":["devices:read"]}`, want: 201, cookieOnly: true},
		"DELETE /api/v1/tokens/{id}":  {path: "/api/v1/tokens/" + a.token, want: 404, cookieOnly: true},
		"GET /api/v1/security-events": {path: "/api/v1/security-events", want: 200, cookieOnly: true},

		"GET /api/v1/users":         {path: "/api/v1/users", want: 200, cookieOnly: true},
		"POST /api/v1/users":        {path: "/api/v1/users", body: `{"email":"b-added@example.com","password":"` + authPW + `","role":"viewer"}`, want: 201, cookieOnly: true},
		"PATCH /api/v1/users/{id}":  {path: "/api/v1/users/" + a.viewer, body: `{"role":"admin"}`, want: 404, cookieOnly: true},
		"DELETE /api/v1/users/{id}": {path: "/api/v1/users/" + a.viewer, want: 404, cookieOnly: true},

		"GET /api/v1/devices":                               {path: "/api/v1/devices", want: 200},
		"GET /api/v1/devices/{id}":                          {path: "/api/v1/devices/" + a.device, want: 404},
		"PATCH /api/v1/devices/{id}":                        {path: "/api/v1/devices/" + a.device, body: `{"name":"x"}`, want: 404},
		"DELETE /api/v1/devices/{id}":                       {path: "/api/v1/devices/" + a.device, want: 404},
		"POST /api/v1/provisioning-tokens":                  {path: "/api/v1/provisioning-tokens", body: `{"board":"esp32-devkit","name":"b-more"}`, want: 201},
		"GET /api/v1/devices/{id}/pins":                     {path: "/api/v1/devices/" + a.device + "/pins", want: 404},
		"GET /api/v1/devices/{id}/loop":                     {path: "/api/v1/devices/" + a.device + "/loop", want: 404},
		"PUT /api/v1/devices/{id}/loop":                     {path: "/api/v1/devices/" + a.device + "/loop", body: `{"nodes":[{"id":"lamp","type":"DOUT","params":{"pin":2,"fail_safe":1}},{"id":"door","type":"DIN","params":{"pin":4}}],"wires":[{"from":"door","to":"lamp","port":0}]}`, want: 404},
		"DELETE /api/v1/devices/{id}/loop":                  {path: "/api/v1/devices/" + a.device + "/loop", want: 404},
		"POST /api/v1/devices/{id}/loop/run":                {path: "/api/v1/devices/" + a.device + "/loop/run", want: 404},
		"POST /api/v1/devices/{id}/loop/stop":               {path: "/api/v1/devices/" + a.device + "/loop/stop", want: 404},
		"PUT /api/v1/devices/{id}/loop/params/{name}":       {path: "/api/v1/devices/" + a.device + "/loop/params/setpoint", body: `{"value":1}`, want: 404},
		"PUT /api/v1/devices/{id}/loop/inputs/{pin}":        {path: "/api/v1/devices/" + a.device + "/loop/inputs/4", body: `{"value":1}`, want: 404},
		"GET /api/v1/devices/{id}/i2c":                      {path: "/api/v1/devices/" + a.device + "/i2c", want: 404},
		"PUT /api/v1/devices/{id}/i2c":                      {path: "/api/v1/devices/" + a.device + "/i2c", body: `{"sda":21,"scl":22,"hz":400000}`, want: 404},
		"DELETE /api/v1/devices/{id}/i2c":                   {path: "/api/v1/devices/" + a.device + "/i2c", want: 404},
		"GET /api/v1/devices/{id}/i2c/devices":              {path: "/api/v1/devices/" + a.device + "/i2c/devices", want: 404},
		"POST /api/v1/devices/{id}/i2c/devices":             {path: "/api/v1/devices/" + a.device + "/i2c/devices", body: `{"addr":62,"driver":"ssd1306"}`, want: 404},
		"DELETE /api/v1/devices/{id}/i2c/devices/{addr}":    {path: "/api/v1/devices/" + a.device + "/i2c/devices/61", want: 404},
		"PATCH /api/v1/devices/{id}/i2c/devices/{addr}":     {path: "/api/v1/devices/" + a.device + "/i2c/devices/61", body: `{"range":2}`, want: 404},
		"POST /api/v1/devices/{id}/i2c/devices/{addr}/text": {path: "/api/v1/devices/" + a.device + "/i2c/devices/61/text", body: `{"lines":["b was here"]}`, want: 404},
		"POST /api/v1/devices/{id}/commands":                {path: "/api/v1/devices/" + a.device + "/commands", body: `{"name":"ping"}`, want: 404},
		"GET /api/v1/devices/{id}/commands":                 {path: "/api/v1/devices/" + a.device + "/commands", want: 404},
		"GET /api/v1/commands/{id}":                         {path: "/api/v1/commands/" + a.command, want: 404},
		"GET /api/v1/devices/{id}/telemetry":                {path: "/api/v1/devices/" + a.device + "/telemetry?key=adc.34", want: 404},
		"GET /api/v1/devices/{id}/telemetry/keys":           {path: "/api/v1/devices/" + a.device + "/telemetry/keys", want: 404},

		"GET /api/v1/alerts":           {path: "/api/v1/alerts?device=" + a.device, want: 200},
		"POST /api/v1/alerts/{id}/ack": {path: "/api/v1/alerts/" + a.alert + "/ack", want: 404},

		"POST /api/v1/firmware":     {path: "/api/v1/firmware?board=esp32-devkit&version=1.0.0", body: "x", want: 409},
		"GET /api/v1/firmware":      {path: "/api/v1/firmware", want: 200},
		"GET /api/v1/firmware/{id}": {path: "/api/v1/firmware/" + a.firmware, want: 404},
		// A plain GET passes Allow and is refused by the upgrade: b is let in
		// only to its own stream, which TestTenantIsolationLive checks.
		"GET /api/v1/live": {path: "/api/v1/live", want: http.StatusUpgradeRequired},

		"POST /api/v1/rollouts":             {path: "/api/v1/rollouts", body: `{"firmware_id":"` + a.firmware + `"}`, want: 404},
		"GET /api/v1/rollouts":              {path: "/api/v1/rollouts", want: 200},
		"GET /api/v1/rollouts/{id}":         {path: "/api/v1/rollouts/" + a.rollout, want: 404},
		"GET /api/v1/rollouts/{id}/jobs":    {path: "/api/v1/rollouts/" + a.rollout + "/jobs", want: 404},
		"POST /api/v1/rollouts/{id}/cancel": {path: "/api/v1/rollouts/" + a.rollout + "/cancel", want: 404},

		"GET /api/v1/panels":                          {path: "/api/v1/panels", want: 200},
		"POST /api/v1/panels":                         {path: "/api/v1/panels", body: `{"name":"x"}`, want: 201},
		"PUT /api/v1/panels/order":                    {path: "/api/v1/panels/order", body: `{"ids":["` + a.panel + `"]}`, want: 422},
		"GET /api/v1/panels/{id}":                     {path: "/api/v1/panels/" + a.panel, want: 404},
		"PUT /api/v1/panels/{id}":                     {path: "/api/v1/panels/" + a.panel, body: `{"name":"x","version":1,"doc":{"widgets":[]}}`, want: 404},
		"DELETE /api/v1/panels/{id}":                  {path: "/api/v1/panels/" + a.panel, want: 404},
		"GET /api/v1/panels/{id}/sharing":             {path: "/api/v1/panels/" + a.panel + "/sharing", want: 404},
		"PUT /api/v1/panels/{id}/sharing":             {path: "/api/v1/panels/" + a.panel + "/sharing", body: `{"link":false,"display":"hidden","controls":"hidden"}`, want: 404},
		"POST /api/v1/panels/{id}/sharing/regenerate": {path: "/api/v1/panels/" + a.panel + "/sharing/regenerate", want: 404},

		// deploys are off in this config (no fwbuild.url), so Start answers 503 before the org check
		"POST /api/v1/devices/{id}/deploys": {path: "/api/v1/devices/" + a.device + "/deploys", body: `{"recipe":{"board":"esp32-devkit","transport":"ws","features":["pins"],"log":0}}`, want: 503},
		"GET /api/v1/devices/{id}/deploy":   {skip: "a has no deploy in this suite; TestDeployEndToEnd checks another org gets 404 for a real one"},
	}
}

// TestTenantIsolationHTTP calls every /api/v1 route as organisation b's
// owner, by token and by cookie, aimed at organisation a's IDs. No reply may
// mention a, and none of a's rows may change.
func TestTenantIsolationHTTP(t *testing.T) {
	ia := startIsolation(t)
	a, b := ia.a, ia.b
	cases := isoCases(a)

	mounted := map[string]bool{}
	for _, rt := range ia.routes {
		if key := rt.Method + " " + rt.Pattern; strings.HasPrefix(rt.Pattern, "/api/v1/") {
			mounted[key] = true
			if _, ok := cases[key]; !ok {
				t.Errorf("%s has no case in isoCases: add one", key)
			}
		}
	}
	for key := range cases {
		if !mounted[key] {
			t.Errorf("isoCases has %s, which is not mounted", key)
		}
	}

	if err := ia.tel.Ingest(context.Background(), a.org, a.device, time.Now(), msg.Telem{R: []msg.Reading{{K: "adc.34", V: 7}}}); err != nil {
		t.Fatal(err)
	}
	before := storetest.Fingerprint(t, ia.pool, a.org)
	for key, c := range cases {
		if c.skip != "" {
			continue
		}
		method, _, _ := strings.Cut(key, " ")
		for _, auth := range []string{"token", "cookie"} {
			want := c.want
			if auth == "token" && c.cookieOnly {
				want = http.StatusUnauthorized
			}
			st, body := ia.send(t, b, auth, method, c.path, c.body)
			if st != want {
				t.Errorf("%s as b by %s: status %d, want %d (%s)", key, auth, st, want, body)
			}
			for _, s := range a.leaks() {
				if strings.Contains(body, s) {
					t.Errorf("%s as b by %s: reply contains a's %q", key, auth, s)
				}
			}
		}
	}
	after := storetest.Fingerprint(t, ia.pool, a.org)
	for tbl, h := range before {
		if after[tbl] != h {
			t.Errorf("table %s: organisation a's rows changed", tbl)
		}
	}

	// a lists its alert for its device and acknowledges it, so b's 404 for the
	// same alert is not caused by a wrong ID.
	if st, body := ia.send(t, a, "cookie", "GET", "/api/v1/alerts?device="+a.device, ""); st != http.StatusOK || !strings.Contains(body, a.alert) {
		t.Errorf("alerts as a: %d %s, want 200 listing %s", st, body, a.alert)
	}
	if st, body := ia.send(t, a, "cookie", "POST", "/api/v1/alerts/"+a.alert+"/ack", ""); st != http.StatusOK {
		t.Errorf("ack as a: %d %s, want 200", st, body)
	}

	// Positive controls: a reaches every ID used above, so b's 404s were not
	// caused by wrong IDs.
	for key, c := range cases {
		if c.want == http.StatusNotFound && strings.HasPrefix(key, "GET ") {
			if st, body := ia.send(t, a, "cookie", "GET", c.path, ""); st != http.StatusOK {
				t.Errorf("%s as a: %d %s, want 200", key, st, body)
			}
		}
	}
	// a's own telemetry comes back with points, so b's 404 is not an empty result.
	if st, body := ia.send(t, a, "cookie", "GET", "/api/v1/devices/"+a.device+"/telemetry?key=adc.34", ""); st != http.StatusOK || !strings.Contains(body, `"v":7`) {
		t.Errorf("telemetry as a: %d %s, want 200 with points", st, body)
	}
	for path, id := range map[string]string{"/api/v1/users": a.viewer, "/api/v1/tokens": a.token, "/api/v1/firmware": a.firmware, "/api/v1/rollouts": a.rollout} {
		if st, body := ia.send(t, a, "cookie", "GET", path, ""); st != http.StatusOK || !strings.Contains(body, id) {
			t.Errorf("GET %s as a: %d, want 200 listing %s", path, st, id)
		}
	}
}

// TestTenantIsolationLive: organisation b's sockets, opened by token and by
// cookie, receive nothing of organisation a's activity while a's own socket
// does, and receive b's own events.
func TestTenantIsolationLive(t *testing.T) {
	ia := startIsolation(t)
	a, b := ia.a, ia.b
	own := dialLive(t, ia.srv.URL, a, "cookie")
	theirs := []*websocket.Conn{dialLive(t, ia.srv.URL, b, "token"), dialLive(t, ia.srv.URL, b, "cookie")}

	if st, _ := ia.send(t, a, "cookie", "POST", "/api/v1/devices/"+a.device+"/commands", `{"name":"ping"}`); st != http.StatusCreated {
		t.Fatalf("a's command: %d", st)
	}
	if e := readEvent(t, own); e["device_id"] != a.device {
		t.Fatalf("a's socket: %v", e) // positive control: the event was published
	}
	// Publish is synchronous and reached every subscriber before a's POST
	// returned, so b's sockets would already hold a's event if they got it.
	// b's own command comes next; its event must be the first one they read.
	if st, _ := ia.send(t, b, "cookie", "POST", "/api/v1/devices/"+b.device+"/commands", `{"name":"ping"}`); st != http.StatusCreated {
		t.Fatalf("b's command: %d", st)
	}
	for i, c := range theirs {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var e map[string]any
		err := wsjson.Read(ctx, c, &e)
		cancel()
		if err != nil {
			t.Fatalf("b's socket %d: %v", i, err)
		}
		if e["device_id"] != b.device {
			t.Errorf("b's socket %d: first event %v, want b's device %s (a's event leaked?)", i, e, b.device)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, data, err := c.Read(ctx)
		cancel()
		if err == nil {
			t.Errorf("b's socket %d received more: %s", i, data)
		}
	}

	// b follows a's device by ID: the hub is keyed by organisation, so a's
	// telemetry never reaches b. a's own follower is the positive control.
	follower := dialLiveQuery(t, ia.srv.URL, b, "cookie", "?device="+a.device)
	ownFollower := dialLiveQuery(t, ia.srv.URL, a, "cookie", "?device="+a.device)
	if err := ia.tel.Ingest(context.Background(), a.org, a.device, time.Now(), msg.Telem{R: []msg.Reading{{K: "k", V: 1}}}); err != nil {
		t.Fatal(err)
	}
	if e := readEvent(t, ownFollower); e["type"] != "telemetry" || e["device_id"] != a.device {
		t.Fatalf("a's follower: %v", e) // positive control: the event was published
	}
	rctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, data, err := follower.Read(rctx); err == nil {
		t.Errorf("b's follower received %s", data)
	}
}

// TestTenantIsolationWS: over the WebSocket transport a device's credentials
// name the device, so no secret of organisation b opens a session as a's
// device, and b's device speaking freely changes none of a's rows.
func TestTenantIsolationWS(t *testing.T) {
	ia := startIsolation(t)
	a, b := ia.a, ia.b
	url := "ws" + strings.TrimPrefix(ia.srv.URL, "http") + "/v1/device/ws"
	dialAs := func(id, secret string) (*websocket.Conn, *http.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Device " + id + ":" + secret}}})
	}
	before := storetest.Fingerprint(t, ia.pool, a.org)

	for _, creds := range [][2]string{{a.device, b.deviceSecret}, {b.device, a.deviceSecret}} {
		if c, res, err := dialAs(creds[0], creds[1]); err == nil {
			c.CloseNow()
			t.Errorf("device %s with the other organisation's secret upgraded", creds[0])
		} else if res == nil || res.StatusCode != http.StatusUnauthorized {
			t.Errorf("device %s with the other organisation's secret: %v, want 401", creds[0], res)
		}
	}

	c, _, err := dialAs(b.device, b.deviceSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// A valid state body for b's own pins; the device ID comes from the credentials only.
	st, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeState, TS: time.Now().Unix(), Seq: 1},
		msg.State{Pins: []msg.PinState{{P: 2, M: msg.ModeOutput, V: 1}}})
	hello, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeHello, TS: time.Now().Unix(), Seq: 2},
		msg.Hello{FW: "1.0.0", Proto: 1, Board: "esp32-devkit", Caps: []string{"gpio"}, Metrics: []string{}, Max: 4096, Reset: "power_on"})
	for _, e := range []msg.Envelope{hello, st} {
		raw, _ := msg.JSONCodec{MaxBytes: 4096}.Encode(e)
		if err := c.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := c.Read(ctx); err != nil { // the hello reply: b's session is established
		t.Fatal(err)
	}
	c.Close(websocket.StatusNormalClosure, "")

	after := storetest.Fingerprint(t, ia.pool, a.org)
	for tbl, h := range before {
		if after[tbl] != h {
			t.Errorf("table %s: organisation a's rows changed", tbl)
		}
	}
}

// TestTenantIsolationHTTPPoll: over HTTP polling no secret of organisation b
// acts as a's device, b's polls never carry a's commands, and b's device
// speaking freely changes none of a's rows.
func TestTenantIsolationHTTPPoll(t *testing.T) {
	ia := startIsolation(t)
	a, b := ia.a, ia.b
	before := storetest.Fingerprint(t, ia.pool, a.org)

	for _, creds := range [][2]string{{a.device, b.deviceSecret}, {b.device, a.deviceSecret}} {
		if st, _ := devicePost(t, ia.srv.URL, creds[0], creds[1], helloEnvelope(t, 1)); st != http.StatusUnauthorized {
			t.Errorf("POST as %s with the other organisation's secret: %d, want 401", creds[0], st)
		}
		if st, _ := deviceDo(t, "GET", ia.srv.URL+"/v1/device/commands?wait=0", creds[0], creds[1], nil); st != http.StatusUnauthorized {
			t.Errorf("GET as %s with the other organisation's secret: %d, want 401", creds[0], st)
		}
	}

	st, _ := msg.WithBody(msg.Envelope{V: msg.Version, ID: ulid.Make().String(), T: msg.TypeState, TS: time.Now().Unix(), Seq: 2},
		map[string]any{"device_id": a.device, "pins": []any{}})
	code, reply := devicePost(t, ia.srv.URL, b.device, b.deviceSecret, helloEnvelope(t, 1), st)
	if code != http.StatusOK {
		t.Fatalf("b's hello: %d %s", code, reply)
	}
	_, polled := deviceDo(t, "GET", ia.srv.URL+"/v1/device/commands?wait=0", b.device, b.deviceSecret, nil)
	for _, got := range [][]byte{reply, polled} {
		if bytes.Contains(got, []byte(a.command)) {
			t.Fatalf("b's device received a's command: %s", got)
		}
	}

	after := storetest.Fingerprint(t, ia.pool, a.org)
	for tbl, h := range before {
		if after[tbl] != h {
			t.Errorf("table %s: organisation a's rows changed", tbl)
		}
	}
}

// TestTenantIsolationMQTT aims organisation b's device at organisation a's
// device topics: a's ID with b's secret does not connect, subscriptions to
// a's topics are refused, a publish into them drops the connection, and none
// of a's rows change.
func TestTenantIsolationMQTT(t *testing.T) {
	ia := startIsolation(t)
	a, b := ia.a, ia.b
	broker := "tcp://" + ia.cfg.Transport.MQTT.PlainAddr
	opts := func(id, secret string) *paho.ClientOptions {
		return paho.NewClientOptions().AddBroker(broker).
			SetClientID(id).SetUsername(id).SetPassword(secret).
			SetKeepAlive(30 * time.Second).SetAutoReconnect(false).SetConnectRetry(false)
	}
	before := storetest.Fingerprint(t, ia.pool, a.org)

	if tk := paho.NewClient(opts(a.device, b.deviceSecret)).Connect(); tk.WaitTimeout(5*time.Second) && tk.Error() == nil {
		t.Fatal("a's device ID with b's secret connected")
	}

	c := paho.NewClient(opts(b.device, b.deviceSecret))
	wait(t, "connect as b", c.Connect())
	defer c.Disconnect(100)
	for _, topic := range []string{mqtt.DownTopic(a.device), "d/" + a.device + "/#", "d/+/down", "#"} {
		tk := c.Subscribe(topic, 1, nil)
		wait(t, "subscribe "+topic, tk)
		if code := tk.(*paho.SubscribeToken).Result()[topic]; code < 0x80 {
			t.Errorf("subscribe %q as b: granted (code %#x), want refused", topic, code)
		}
	}

	// The broker answers a publish outside b's own topics by closing the
	// connection; the token may never complete, so it is not waited on.
	c.Publish(mqtt.UpTopic(a.device, msg.TypeState), 1, false, []byte(`{}`))
	for end := time.Now().Add(5 * time.Second); c.IsConnectionOpen() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if c.IsConnectionOpen() {
		t.Error("publish to a's up topic as b: connection still open")
	}

	after := storetest.Fingerprint(t, ia.pool, a.org)
	for tbl, h := range before {
		if after[tbl] != h {
			t.Errorf("table %s: organisation a's rows changed", tbl)
		}
	}
}
