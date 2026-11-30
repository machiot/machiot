package profiles

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

const headerPath = "../firmware/lib/IotCore/include/iot_board_profiles.h"

func TestCHeaderIsCurrent(t *testing.T) {
	want, err := CHeader()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(headerPath)
	if err != nil {
		t.Fatal(err)
	}
	lf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
	if !bytes.Equal(lf(got), lf(want)) {
		t.Fatal("iot_board_profiles.h is stale: run go run ./profiles/cmd/profileheader -o firmware/lib/IotCore/include/iot_board_profiles.h")
	}
}

func TestCName(t *testing.T) {
	for id, want := range map[string]string{"esp32-devkit": "kEsp32Devkit", "esp8266-nodemcu": "kEsp8266Nodemcu"} {
		if got := cName(id); got != want {
			t.Errorf("cName(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestCHeaderEmitsI2C(t *testing.T) {
	h, err := CHeader()
	if err != nil {
		t.Fatal(err)
	}
	text := string(bytes.ReplaceAll(h, []byte("\r\n"), []byte("\n")))
	for _, want := range []string{
		"inline constexpr I2cPins kEsp32DevkitI2cPins[] = {\n    {21, 22},\n};\n",
		"inline constexpr uint32_t kEsp32DevkitI2cHz[] = {100000U, 400000U};\n",
		"kEsp32DevkitTasks, 4U, kEsp32DevkitI2cPins, 1U, kEsp32DevkitI2cHz, 2U, 128U};\n",
		"inline constexpr I2cPins kEsp8266NodemcuI2cPins[] = {\n    {4, 5},\n};\n",
		"kEsp8266NodemcuTasks, 4U, kEsp8266NodemcuI2cPins, 1U, kEsp8266NodemcuI2cHz, 2U, 128U};\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("header lacks %q", want)
		}
	}
	var b bytes.Buffer
	if got := writeI2C(&b, "kX", nil); got != "nullptr, 0U, nullptr, 0U, 0U" || b.Len() != 0 {
		t.Errorf("no bus: fields %q, wrote %q", got, b.String())
	}
}
