package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/users"
)

func TestPanelsRoles(t *testing.T) {
	f := testAPI(t)
	viewer := f.token(t, users.Viewer, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)

	if r := do(t, f.srv, http.MethodPost, "/api/v1/panels", viewer, `{"name":"P"}`); r.status != http.StatusForbidden {
		t.Fatalf("viewer create = %d", r.status)
	}
	r := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"Greenhouse","icon":"sprout"}`)
	if r.status != http.StatusCreated || r.body["version"] != float64(1) {
		t.Fatalf("create = %d %v", r.status, r.body)
	}
	id := r.body["id"].(string)

	if r := do(t, f.srv, http.MethodGet, "/api/v1/panels", viewer, ""); r.status != http.StatusOK || len(r.body["panels"].([]any)) != 1 {
		t.Fatalf("viewer list = %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, http.MethodGet, "/api/v1/panels/"+id, viewer, ""); r.status != http.StatusOK {
		t.Fatalf("viewer get = %d", r.status)
	}
	if r := do(t, f.srv, http.MethodDelete, "/api/v1/panels/"+id, viewer, ""); r.status != http.StatusForbidden {
		t.Fatalf("viewer delete = %d", r.status)
	}
	if r := do(t, f.srv, http.MethodDelete, "/api/v1/panels/"+id, op, ""); r.status != http.StatusNoContent {
		t.Fatalf("delete = %d", r.status)
	}
	if r := do(t, f.srv, http.MethodGet, "/api/v1/panels/"+id, viewer, ""); r.status != http.StatusNotFound {
		t.Fatalf("get deleted = %d", r.status)
	}
}

func TestPanelSaveErrors(t *testing.T) {
	f := testAPI(t)
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	dev := f.device(t, "a")
	id := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"P"}`).body["id"].(string)
	doc := fmt.Sprintf(`{"widgets":[{"id":"w1","type":"switch","title":"Pump","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[{"device":%q,"pin":4}]}]}`, dev)

	r := do(t, f.srv, http.MethodPut, "/api/v1/panels/"+id, op, `{"name":"P","icon":"","version":1,"doc":`+doc+`}`)
	if r.status != http.StatusOK || r.body["version"] != float64(2) {
		t.Fatalf("save = %d %v", r.status, r.body)
	}
	r = do(t, f.srv, http.MethodPut, "/api/v1/panels/"+id, op, `{"name":"P","icon":"","version":1,"doc":`+doc+`}`)
	if r.status != http.StatusConflict || r.body["code"] != "version_conflict" || r.body["details"].(map[string]any)["version"] != float64(2) {
		t.Fatalf("stale = %d %v", r.status, r.body)
	}
	r = do(t, f.srv, http.MethodPut, "/api/v1/panels/"+id, op, `{"name":"P","icon":"","version":2,"doc":{"widgets":[{"id":"w1","type":"radar","layout":{"x":0,"y":0,"w":3,"h":2},"targets":[]}]}}`)
	errs, _ := r.body["details"].(map[string]any)["errors"].([]any)
	if r.status != http.StatusUnprocessableEntity || r.body["code"] != "invalid_panel" || len(errs) != 1 || errs[0].(map[string]any)["widget"] != "w1" {
		t.Fatalf("invalid = %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, http.MethodPut, "/api/v1/panels/"+id, op, `{"name":"P","version":2,"doc":{"widgets":[]},"extra":1}`); r.status != http.StatusBadRequest {
		t.Fatalf("unknown key = %d", r.status)
	}
	if r := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":""}`); r.status != http.StatusUnprocessableEntity || r.body["code"] != "invalid_panel" {
		t.Fatalf("empty name = %d %v", r.status, r.body)
	}
}

func TestPanelSaveBodyLimit(t *testing.T) {
	f := testAPI(t)
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	id := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"P"}`).body["id"].(string)
	body := `{"name":"` + strings.Repeat("x", 256<<10) + `","version":1,"doc":{"widgets":[]}}`
	if r := do(t, f.srv, http.MethodPut, "/api/v1/panels/"+id, op, body); r.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("256 KiB+ save = %d %v, want 413", r.status, r.body)
	}
}

func TestPanelsOrder(t *testing.T) {
	f := testAPI(t)
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	a := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"A"}`).body["id"].(string)
	b := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"B"}`).body["id"].(string)
	if r := do(t, f.srv, http.MethodPut, "/api/v1/panels/order", op, fmt.Sprintf(`{"ids":[%q,%q]}`, b, a)); r.status != http.StatusNoContent {
		t.Fatalf("order = %d %v", r.status, r.body)
	}
	list := do(t, f.srv, http.MethodGet, "/api/v1/panels", op, "").body["panels"].([]any)
	if list[0].(map[string]any)["id"] != b {
		t.Fatalf("list = %v", list)
	}
	if r := do(t, f.srv, http.MethodPut, "/api/v1/panels/order", op, fmt.Sprintf(`{"ids":[%q]}`, a)); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("partial order = %d", r.status)
	}
}

func TestPanelSharingAdmin(t *testing.T) {
	f := testAPI(t)
	admin := f.token(t, users.Admin, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	op := f.token(t, users.Operator, users.ScopeDevicesRead, users.ScopeDevicesWrite)
	id := do(t, f.srv, http.MethodPost, "/api/v1/panels", op, `{"name":"Greenhouse"}`).body["id"].(string)
	path := "/api/v1/panels/" + id + "/sharing"
	on := `{"link":true,"display":"everyone","controls":"hidden"}`

	if r := do(t, f.srv, http.MethodPut, path, op, on); r.status != http.StatusForbidden {
		t.Fatalf("operator put = %d", r.status)
	}
	if r := do(t, f.srv, http.MethodGet, path, admin, ""); r.status != http.StatusOK || r.body["link"] != false || r.body["cap"] != "off" {
		t.Fatalf("get = %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, http.MethodPut, path, admin, on); r.status != http.StatusUnprocessableEntity || r.body["code"] != "invalid_sharing" {
		t.Fatalf("cap off put = %d %v", r.status, r.body)
	}
	f.deps.Panels.PublicSharing = "full"
	r := do(t, f.srv, http.MethodPut, path, admin, on)
	if r.status != http.StatusOK || r.body["link"] != true || r.body["token"] == "" || r.body["display"] != "everyone" {
		t.Fatalf("put = %d %v", r.status, r.body)
	}
	tok := r.body["token"]
	if r := do(t, f.srv, http.MethodPost, path+"/regenerate", admin, ""); r.status != http.StatusOK || r.body["token"] == tok {
		t.Fatalf("regenerate = %d %v", r.status, r.body)
	}
	if r := do(t, f.srv, http.MethodGet, "/api/v1/panels/"+id, op, ""); r.body["public"] != true || r.body["public_controls"] != false {
		t.Fatalf("panel badges = %v", r.body)
	}
	if r := do(t, f.srv, http.MethodGet, "/api/v1/panels/nope/sharing", admin, ""); r.status != http.StatusNotFound {
		t.Fatalf("unknown = %d", r.status)
	}
}
