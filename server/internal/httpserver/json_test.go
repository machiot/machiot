package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := []struct {
		name, in string
		status   int
		code     string
	}{
		{"ok", `{"name":"a"}`, http.StatusOK, ""},
		{"trailing whitespace", "{\"name\":\"a\"}\r\n ", http.StatusOK, ""},
		{"empty", ``, http.StatusBadRequest, "invalid_request"},
		{"malformed", `{"name":`, http.StatusBadRequest, "invalid_request"},
		{"unknown field", `{"name":"a","extra":1}`, http.StatusBadRequest, "invalid_request"},
		{"two values", `{"name":"a"}{"name":"b"}`, http.StatusBadRequest, "invalid_request"},
		{"trailing garbage", `{"name":"a"} x`, http.StatusBadRequest, "invalid_request"},
		{"too large", `{"name":"` + strings.Repeat("x", 100) + `"}`, http.StatusRequestEntityTooLarge, "body_too_large"},
		{"too large after the value", `{"name":"a"}` + strings.Repeat(" ", 100) + `{}`, http.StatusRequestEntityTooLarge, "body_too_large"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b body
				if DecodeJSON(w, r, &b, 64) {
					WriteJSON(w, http.StatusOK, b)
				}
			})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader(c.in)))
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d (%s)", rec.Code, c.status, rec.Body)
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("reply is not JSON: %q", rec.Body)
			}
			if c.code == "" {
				if got["name"] != "a" {
					t.Fatalf("decoded %v", got)
				}
				return
			}
			if got["code"] != c.code || got["message"] == "" || got["details"] == nil {
				t.Fatalf("error body %v, want code %q with message and details", got, c.code)
			}
		})
	}
}

func TestReadJSONRequiresJSONContentType(t *testing.T) {
	var b struct {
		Name string `json:"name"`
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ReadJSON(w, r, &b, 64) {
			WriteJSON(w, http.StatusOK, b)
		}
	})
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"a"}`))
		req.Header.Set("Content-Type", ct)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type %q: status %d, want 415", ct, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"a"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("application/json: status %d, want 200 (%s)", rec.Code, rec.Body)
	}
}
