package loopfmt

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

const headerPath = "../firmware/lib/IotCore/include/iot_loop_ops.h"

func TestCHeaderIsCurrent(t *testing.T) {
	got, err := os.ReadFile(headerPath)
	if err != nil {
		t.Fatal(err)
	}
	lf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
	if !bytes.Equal(lf(got), lf(CHeader())) {
		t.Fatal("iot_loop_ops.h is stale: run go run ./loopfmt/cmd/loopheader -o firmware/lib/IotCore/include/iot_loop_ops.h")
	}
}

func TestCHeaderContent(t *testing.T) {
	h := string(CHeader())
	for _, want := range []string{
		"constexpr uint16_t kMagic = 0x504C;\r\n",
		"    TEdge = 27,\r\n",
		"    RemoteOk = 33,\r\n",
		"constexpr uint8_t kMaxI2c = 8;\r\n",
		"constexpr uint8_t kFlagRaw = 0x01;\r\n",
		"    I2cWr = 38,\r\n",
		"    I2cDisp = 39,\r\n",
		"inline constexpr OpInfo kOps[40] = {\r\n",
		"    {true, 2, 1, 0, 0x00, PinUse::None, Limit::None},  // AND\r\n",
		"    {true, 0, 0, 2, 0x01, PinUse::None, Limit::I2c},  // I2C_RD\r\n",
		"    {true, 0, 0, 1, 0x0F, PinUse::DigitalIn, Limit::Triggers},  // T_EDGE\r\n",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("header lacks %q", want)
		}
	}
}

func TestCamel(t *testing.T) {
	for in, want := range map[string]string{"CONST": "Const", "T_EDGE": "TEdge", "REMOTE_OK": "RemoteOk", "EMIT_TELEM": "EmitTelem"} {
		if got := camel(in); got != want {
			t.Errorf("camel(%q) = %q, want %q", in, got, want)
		}
	}
}
