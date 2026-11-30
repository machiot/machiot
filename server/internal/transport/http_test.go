package transport

import (
	"net/http/httptest"
	"testing"
)

func TestDeviceCredentials(t *testing.T) {
	for h, want := range map[string]bool{
		"Device dev-1:s3cret": true, "Device dev-1:a:b": true,
		"": false, "Bearer dev-1:s3cret": false, "Device dev-1": false, "Device :s3cret": false, "Device dev-1:": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", h)
		if _, _, ok := DeviceCredentials(r); ok != want {
			t.Errorf("%q: ok = %v, want %v", h, ok, want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Device dev-1:a:b")
	if id, secret, _ := DeviceCredentials(r); id != "dev-1" || secret != "a:b" {
		t.Errorf("got %q %q", id, secret)
	}
}
