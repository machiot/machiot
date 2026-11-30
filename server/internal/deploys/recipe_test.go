package deploys

import (
	"errors"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/loops"
)

func TestRecipeCheck(t *testing.T) {
	ok := Recipe{Board: "esp32-devkit", Transport: "mqtt", Features: []string{"telem", "i2c"}, Log: 1}
	if err := ok.Check(false); err != nil || strings.Join(ok.Features, ",") != "i2c,telem" {
		t.Fatalf("Check: %v, features %v (want sorted)", err, ok.Features)
	}
	for want, r := range map[string]Recipe{
		"transport": {Board: "esp32-devkit", Transport: "lora", Features: []string{}},
		"features":  {Board: "esp32-devkit", Transport: "mqtt", Features: []string{"pins", "pins"}},
		"feature":   {Board: "esp32-devkit", Transport: "mqtt", Features: []string{"wifi"}},
		"log":       {Board: "esp32-devkit", Transport: "mqtt", Features: []string{}, Log: 2},
		"board":     {Board: "rp2040", Transport: "mqtt", Features: []string{}},
	} {
		var ie *InvalidError
		if err := r.Check(false); !errors.As(err, &ie) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	pins := Recipe{Board: "esp32-devkit", Transport: "mqtt", Features: []string{"pins"}}
	if err := pins.Check(true); err == nil || !strings.Contains(err.Error(), "loop owns the pins") {
		t.Fatalf("pins with a loop: %v", err)
	}
}

func TestCheckEmits(t *testing.T) {
	telem := loops.Compiled{Emits: []loops.Emit{{Node: "e", Telem: true}}}
	evt := loops.Compiled{Emits: []loops.Emit{{Node: "e", Telem: false}}}
	on := Recipe{Features: []string{"telem"}}
	off := Recipe{Features: []string{"i2c"}}
	if err := checkEmits(on, telem); err != nil {
		t.Fatalf("telem on: %v", err)
	}
	if err := checkEmits(off, evt); err != nil {
		t.Fatalf("event emit with telem off: %v", err)
	}
	var ie *InvalidError
	if err := checkEmits(off, telem); !errors.As(err, &ie) || !strings.Contains(err.Error(), "telem") {
		t.Fatalf("telem emit with telem off: %v", err)
	}
}

func TestVersion(t *testing.T) {
	r := Recipe{Board: "esp32-devkit", Transport: "mqtt", Features: []string{}, Log: 1}
	a, err := Version("1.2.0", r, "", nil)
	if err != nil || len(a) != len("1.2.0+")+8 || !strings.HasPrefix(a, "1.2.0+") {
		t.Fatalf("Version: %q %v", a, err)
	}
	b, _ := Version("1.2.0", r, "// gen", nil)
	r2 := r
	r2.AcceptBuildKey = true
	c, _ := Version("1.2.0", r2, "", []byte("key one"))
	d, _ := Version("1.2.0", r2, "", []byte("key two"))
	if a == b || a == c || c == d {
		t.Fatalf("hash ignores an input: %s %s %s %s", a, b, c, d)
	}
	// The build key counts even when the recipe does not accept it: a rotated key
	// must not reuse a cached image signed by the old one.
	if k, _ := Version("1.2.0", r, "", []byte("key one")); k == a {
		t.Fatal("a build key that is not accepted left the version unchanged")
	}
	if _, err := Version("dev", r, "", nil); !errors.Is(err, ErrDevVersion) {
		t.Fatalf("dev: %v", err)
	}
	var ie *InvalidError
	if _, err := Version("1.2.0-rc."+strings.Repeat("a", 20), r, "", nil); !errors.As(err, &ie) {
		t.Fatalf("over 31 characters: %v, want InvalidError", err)
	}
}
