package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/i2c/ssd1306"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/sim"
)

// TestSSD1306OnMachiotsim drives machiotsim's SSD1306 at 0x3C on a's esp32-devkit.
// The first text has the init write, and its ok ack marks the display
// inited. The next text has no init. A bus change (a resync, so a new hello)
// clears inited, and the text after it has the init write again.
func TestSSD1306OnMachiotsim(t *testing.T) {
	ia := startIsolation(t)
	chaosSim(t, ia, sim.Chaos{})
	base := "/api/v1/devices/" + ia.a.device + "/i2c"
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		st, b := ia.send(t, ia.a, "token", method, path, body)
		if st != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, st, b, want)
		}
		return []byte(b)
	}
	// busOn sets the bus and waits until the device, back from its resync,
	// reports it.
	busOn := func(hz int) {
		t.Helper()
		call("PUT", base, fmt.Sprintf(`{"sda":21,"scl":22,"hz":%d}`, hz), http.StatusOK)
		until(t, fmt.Sprintf("bus at %d Hz reported", hz), func() bool {
			var b struct {
				Reported *struct {
					HZ int `json:"hz"`
				} `json:"reported"`
				Pending bool `json:"pending"`
			}
			_ = json.Unmarshal(call("GET", base, "", http.StatusOK), &b)
			return !b.Pending && b.Reported != nil && b.Reported.HZ == hz
		})
	}
	inited := func() bool {
		t.Helper()
		var l struct {
			Devices []struct {
				Addr   int  `json:"addr"`
				Inited bool `json:"inited"`
			} `json:"devices"`
		}
		_ = json.Unmarshal(call("GET", base+"/devices", "", http.StatusOK), &l)
		for _, d := range l.Devices {
			if d.Addr == 60 {
				return d.Inited
			}
		}
		t.Fatalf("no display at 60 in %+v", l)
		return false
	}
	// text draws one line, waits for its single command to ack ok, and says
	// whether the command started with the init write.
	text := func(line string) bool {
		t.Helper()
		var out struct {
			Commands []struct {
				ID   string `json:"id"`
				Args struct {
					Ops []msg.I2COp `json:"ops"`
				} `json:"args"`
			} `json:"commands"`
		}
		b := call("POST", base+"/devices/60/text", `{"lines":["`+line+`"]}`, http.StatusCreated)
		if err := json.Unmarshal(b, &out); err != nil || len(out.Commands) != 1 || len(out.Commands[0].Args.Ops) == 0 {
			t.Fatalf("text %q: %v %s, want one command", line, err, b)
		}
		allOK(t, ia, []string{out.Commands[0].ID}, 20*time.Second)
		return ssd1306.IsInit(out.Commands[0].Args.Ops[0])
	}

	busOn(400000)
	call("POST", base+"/devices", `{"addr":60,"driver":"ssd1306"}`, http.StatusCreated)
	if inited() {
		t.Fatal("inited before any text")
	}
	if !text("hello") {
		t.Fatal("first text has no init write")
	}
	if !inited() {
		t.Fatal("not inited after the init write acked ok")
	}
	if text("again") {
		t.Fatal("second text has the init write, but the display is inited")
	}

	busOn(100000) // the resync closes the session; the reconnect's hello clears inited
	// The hello's writes can land after busOn returns, so wait for the clear.
	until(t, "inited cleared", func() bool { return !inited() })
	if !text("back") {
		t.Fatal("text after the reconnect has no init write")
	}
	if !inited() {
		t.Fatal("not inited again after the reconnect's init write acked ok")
	}
}
