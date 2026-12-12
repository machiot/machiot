package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

func TestFetchFactoryCachesAndWorksOffline(t *testing.T) {
	downloads := 0
	sumOf := "TAMPERED"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/img":
			downloads++
			fmt.Fprint(w, "IMAGE")
			return
		case "/sums":
			fmt.Fprintf(w, "%x  iot-firmware-0.2.0-esp32-standard.factory.bin\n%x  other.bin\n", sha256.Sum256([]byte(sumOf)), sha256.Sum256(nil))
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"firmware/v0.3.0-rc1","prerelease":true,"assets":[]},
			{"tag_name":"v0.2.0","assets":[]},
			{"tag_name":"firmware/v0.2.0","assets":[{"name":"iot-firmware-0.2.0-esp32-standard.factory.bin","browser_download_url":"%s/img"},
				{"name":"checksums.txt","browser_download_url":"%s/sums"}]}]`, srv.URL, srv.URL)
	}))
	dir := t.TempDir()
	if _, _, err := fetchFactory(context.Background(), srv.URL, dir, "esp32-standard"); err == nil {
		t.Fatal("an image that does not match checksums.txt must be refused")
	}
	sumOf, downloads = "IMAGE", 0
	for range 2 {
		path, ver, err := fetchFactory(context.Background(), srv.URL, dir, "esp32-standard")
		if err != nil || ver != "0.2.0" {
			t.Fatalf("ver %q, err %v", ver, err)
		}
		if b, _ := os.ReadFile(path); string(b) != "IMAGE" {
			t.Fatalf("image = %q", b)
		}
	}
	if downloads != 1 {
		t.Fatalf("downloads = %d, want 1", downloads)
	}
	srv.Close()
	if _, ver, err := fetchFactory(context.Background(), srv.URL, dir, "esp32-standard"); err != nil || ver != "0.2.0" {
		t.Fatalf("offline: ver %q, err %v", ver, err)
	}
	if _, _, err := fetchFactory(context.Background(), srv.URL, dir, "esp8266-standard"); err == nil {
		t.Fatal("offline with nothing cached must fail")
	}
}

func TestParseSSIDs(t *testing.T) {
	netsh := "Interface name : Wi-Fi\r\nThere are 3 networks currently visible.\r\n\r\nSSID 1 : Home Net\r\n    Network type            : Infrastructure\r\n    Authentication          : WPA2-Personal\r\nSSID 2 : \r\nSSID 3 : Lab : 2.4\r\nSSID 4 : Home Net\r\n"
	if got := parseSSIDs(netsh, true); !slices.Equal(got, []string{"Home Net", "Lab : 2.4"}) {
		t.Errorf("netsh: %q", got)
	}
	if got := parseSSIDs("Home Net\n\nLab:2.4\nHome Net\n", false); !slices.Equal(got, []string{"Home Net", "Lab:2.4"}) {
		t.Errorf("nmcli: %q", got)
	}
}
