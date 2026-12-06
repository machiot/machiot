package loopfmt

import (
	"fmt"
	"strings"
)

type dispKey struct {
	driver uint8
	addr   uint8
}

type dispSpec struct {
	slot      int
	busIdx    int
	addr      uint8
	driver    uint8
	line      uint8
	backlight uint8
	prefix    string
}

var hd44780RowAddr = [4]uint8{0x00, 0x40, 0x14, 0x54}

// dispPlan collects all I2C_DISP nodes in p and assigns shared DispBus indices per (driver, addr).
func dispPlan(p Program) ([]dispSpec, []dispKey, bool, bool) {
	var specs []dispSpec
	var buses []dispKey
	busOf := map[dispKey]int{}
	var hasLCD, hasOLED bool
	for i, nd := range p.Nodes {
		if nd.Op != OpI2cDisp {
			continue
		}
		addr, drv, line := UnpackI2CDisp(nd.P[0])
		k := dispKey{driver: drv, addr: addr}
		bIdx, ok := busOf[k]
		if !ok {
			bIdx = len(buses)
			busOf[k] = bIdx
			buses = append(buses, k)
		}
		var pre string
		if i < len(p.Prefixes) {
			pre = clampPrefix(p.Prefixes[i])
		}
		var bl uint8
		if nd.Flags&FlagBacklight != 0 {
			bl = 0x08
		}
		if drv == I2CDispHD44780 {
			hasLCD = true
		} else {
			hasOLED = true
		}
		specs = append(specs, dispSpec{
			slot: i, busIdx: bIdx, addr: addr, driver: drv, line: line, backlight: bl, prefix: pre,
		})
	}
	return specs, buses, hasLCD, hasOLED
}

func clampPrefix(s string) string {
	var out []byte
	for i := 0; i < len(s) && len(out) < 16; i++ {
		c := s[i]
		if c < 0x20 || c > 0x7E {
			c = '?'
		}
		out = append(out, c)
	}
	return string(out)
}

func byteArray(name string, bs []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "constexpr uint8_t %s[%d] = {", name, max(len(bs), 1))
	if len(bs) == 0 {
		b.WriteString("0x00U")
	} else {
		for i, v := range bs {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "0x%02XU", v)
		}
	}
	b.WriteString("};\n")
	return b.String()
}

func emitDispHelpers(specs []dispSpec, hasLCD, hasOLED bool) string {
	if len(specs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(dispCommonHelpers)
	if hasLCD {
		b.WriteString(dispLcdHelpers)
	}
	if hasOLED {
		b.WriteString(dispOledHelpers)
	}
	for _, sp := range specs {
		if sp.driver == I2CDispHD44780 {
			b.WriteString(byteArray(fmt.Sprintf("kDispPre%d", sp.slot), []byte(sp.prefix)))
		} else {
			var cols []byte
			for i := 0; i < len(sp.prefix); i++ {
				g := glyph5x7(sp.prefix[i])
				cols = append(cols, g[0], g[1], g[2], g[3], g[4], 0x00)
			}
			b.WriteString(byteArray(fmt.Sprintf("kDispPre%d", sp.slot), cols))
		}
	}
	return b.String()
}

func emitDispStateFields(busCount int) string {
	if busCount == 0 {
		return ""
	}
	return fmt.Sprintf("    DispBus dispBus[%d];\n    uint8_t dispActive;\n    uint8_t dispYield;\n", busCount)
}

func dispNodeExpr(sp dispSpec) string {
	if sp.driver == I2CDispHD44780 {
		return fmt.Sprintf(
			"dispRun(s.n%d, s.dispBus[%d], s.dispActive, s.dispYield, %dU, 0x%02XU, in, c.out, %s, "+
				"[](DispBus& b, ScanResult& o) { lcdInit(b, o, 0x%02XU, 0x%02XU); }, "+
				"[](DispNode& d, ScanResult& o) { return lcdStep(d, o, 0x%02XU, 0x%02XU, 0x%02XU, kDispPre%d, %dU); })",
			sp.slot, sp.busIdx, sp.slot+1, sp.addr, "%s",
			sp.addr, sp.backlight,
			sp.addr, hd44780RowAddr[sp.line], sp.backlight, sp.slot, len(sp.prefix),
		)
	}
	return fmt.Sprintf(
		"dispRun(s.n%d, s.dispBus[%d], s.dispActive, s.dispYield, %dU, 0x%02XU, in, c.out, %s, "+
			"[](DispBus& b, ScanResult& o) { oledInit(b, o, 0x%02XU); }, "+
			"[](DispNode& d, ScanResult& o) { return oledStep(d, o, 0x%02XU, %dU, kDispPre%d, %dU); })",
		sp.slot, sp.busIdx, sp.slot+1, sp.addr, "%s",
		sp.addr,
		sp.addr, sp.line, sp.slot, len(sp.prefix),
	)
}

const dispCommonHelpers = `struct DispBus {
    uint8_t initStep;
    bool inited;
    bool armed;   // the power-up wait has started
    uint32_t at;  // when it was armed or last sent an init packet
};

// HD44780 needs >40 ms after power-up, >4.1 ms after the first init nibble and 1.52 ms after clear;
// the scan period may be shorter, so the waits are timed.
constexpr uint32_t kDispPowerUpMs = 50U;
constexpr uint32_t kDispGapMs = 5U;

struct DispNode {
    int32_t target;
    int32_t shown;
    int32_t snap;
    uint8_t step;
    uint8_t prevDigits;
    bool drawn;
    bool dirty;
};

uint8_t dispFmtInt(int32_t v, uint8_t* out) {
    uint8_t tmp[11] = {};
    uint8_t k = 0U;
    const bool neg = v < 0;
    uint32_t mag = neg ? (0U - static_cast<uint32_t>(v)) : static_cast<uint32_t>(v);
    do {
        tmp[k++] = static_cast<uint8_t>('0' + (mag % 10U));
        mag /= 10U;
    } while (mag != 0U && k < 10U);
    uint8_t n = 0U;
    if (neg) {
        out[n++] = '-';
    }
    while (k > 0U) {
        out[n++] = tmp[--k];
    }
    return n;
}

// active: the node drawing or starting a display (one packet sequence at a time); yield: the node that
// finished drawing last, which lets the others go first for one scan.
template <typename InitFn, typename StepFn>
int32_t dispRun(DispNode& d, DispBus& bus, uint8_t& active, uint8_t& yield, uint8_t id, uint8_t addr,
                const Inputs& in, ScanResult& out, int32_t val, InitFn initFn, StepFn stepFn) {
    if (in.i2cNack == addr) {  // the display did not answer: start it over when it is back
        bus = DispBus{};
        d.drawn = false;
        d.step = 0U;
        if (active == id) {
            active = 0U;
        }
    }
    if (!d.drawn || d.target != val) {
        d.target = val;
        d.dirty = (!d.drawn || d.target != d.shown || d.step > 0U);
    }
    if (!in.i2cReady || out.raw.len != 0U) {
        return val;
    }
    if (yield == id) {
        yield = 0U;
        if (active == 0U) {
            return val;
        }
    }
    if (!bus.inited) {
        if (active == 0U || active == id) {
            active = id;
            if (!bus.armed) {
                bus.armed = true;
                bus.at = in.nowMs;
                return val;
            }
            if (in.nowMs - bus.at < (bus.initStep == 0U ? kDispPowerUpMs : kDispGapMs)) {
                return val;
            }
            initFn(bus, out);
            bus.at = in.nowMs;
            if (bus.inited) {
                active = 0U;
            }
        }
        return val;
    }
    if (d.dirty && (active == 0U || active == id) && in.nowMs - bus.at >= kDispGapMs) {
        active = id;
        if (stepFn(d, out)) {
            active = 0U;
            yield = id;
        }
    }
    return val;
}
`

const dispLcdHelpers = `void lcdNib(I2cRawWrite& w, uint8_t nib, uint8_t fl) {
    const uint8_t d = static_cast<uint8_t>((nib << 4U) | fl);
    if (w.len + 3U <= kMaxI2cRawBytes) {
        w.data[w.len++] = d;
        w.data[w.len++] = static_cast<uint8_t>(d | 0x04U);
        w.data[w.len++] = d;
    }
}

void lcdByte(I2cRawWrite& w, uint8_t v, uint8_t fl) {
    lcdNib(w, static_cast<uint8_t>(v >> 4U), fl);
    lcdNib(w, static_cast<uint8_t>(v & 0x0FU), fl);
}

void lcdInit(DispBus& b, ScanResult& out, uint8_t addr, uint8_t bl) {
    out.raw.addr = addr;
    out.raw.len = 0U;
    if (b.initStep < 2U) {
        lcdNib(out.raw, 0x03U, bl);
        ++b.initStep;
        return;
    }
    lcdNib(out.raw, 0x03U, bl);
    lcdNib(out.raw, 0x02U, bl);
    static constexpr uint8_t kCmds[4] = {0x28U, 0x0CU, 0x06U, 0x01U};
    for (uint8_t k = 0U; k < 4U; ++k) {
        lcdByte(out.raw, kCmds[k], bl);
    }
    b.initStep = 3U;
    b.inited = true;
}

bool lcdStep(DispNode& d, ScanResult& out, uint8_t addr, uint8_t row, uint8_t bl,
             const uint8_t* pre, uint8_t preLen) {
    if (d.step == 0U) {
        d.snap = d.target;
    }
    uint8_t dig[11] = {};
    const uint8_t dLen = dispFmtInt(d.snap, dig);
    const uint8_t startCol = d.drawn ? preLen : 0U;
    const uint8_t endChars = d.drawn ? (dLen > d.prevDigits ? dLen : d.prevDigits) : dLen;
    uint8_t total = static_cast<uint8_t>(preLen + endChars);
    if (total > 20U) {
        total = 20U;
    }
    if (startCol >= total) {
        d.drawn = true;
        d.shown = d.snap;
        d.prevDigits = dLen;
        d.step = 0U;
        d.dirty = (d.target != d.shown);
        return true;
    }
    const uint8_t count = static_cast<uint8_t>(total - startCol);
    const uint8_t off = (d.step == 0U) ? 0U : static_cast<uint8_t>(4U + (d.step - 1U) * 5U);
    out.raw.addr = addr;
    out.raw.len = 0U;
    if (d.step == 0U) {
        lcdByte(out.raw, static_cast<uint8_t>(0x80U | (row + startCol)), bl);
    }
    const uint8_t chunk = (d.step == 0U) ? 4U : 5U;
    uint8_t sent = 0U;
    for (uint8_t k = 0U; k < chunk && (off + k) < count; ++k) {
        const uint8_t ci = static_cast<uint8_t>(startCol + off + k);
        uint8_t ch = ' ';
        if (ci < preLen) {
            ch = pre[ci];
        } else {
            const uint8_t di = static_cast<uint8_t>(ci - preLen);
            if (di < dLen) {
                ch = dig[di];
            }
        }
        lcdByte(out.raw, ch, static_cast<uint8_t>(bl | 0x01U));
        ++sent;
    }
    ++d.step;
    if (off + sent >= count) {
        d.drawn = true;
        d.shown = d.snap;
        d.prevDigits = dLen;
        d.step = 0U;
        d.dirty = (d.target != d.shown);
        return true;
    }
    return false;
}
`

const dispOledHelpers = `constexpr uint8_t kOledDig[12][5] = {
    {0x00, 0x00, 0x00, 0x00, 0x00}, {0x08, 0x08, 0x08, 0x08, 0x08},
    {0x3E, 0x51, 0x49, 0x45, 0x3E}, {0x00, 0x42, 0x7F, 0x40, 0x00},
    {0x42, 0x61, 0x51, 0x49, 0x46}, {0x21, 0x41, 0x45, 0x4B, 0x31},
    {0x18, 0x14, 0x12, 0x7F, 0x10}, {0x27, 0x45, 0x45, 0x45, 0x39},
    {0x3C, 0x4A, 0x49, 0x49, 0x30}, {0x01, 0x71, 0x09, 0x05, 0x03},
    {0x36, 0x49, 0x49, 0x49, 0x36}, {0x06, 0x49, 0x49, 0x29, 0x1E}};

uint8_t oledDigitIdx(uint8_t ch) {
    if (ch == '-') {
        return 1U;
    }
    if (ch >= '0' && ch <= '9') {
        return static_cast<uint8_t>(2U + (ch - '0'));
    }
    return 0U;
}

void oledInit(DispBus& b, ScanResult& out, uint8_t addr) {
    out.raw.addr = addr;
    if (b.initStep == 0U) {
        static constexpr uint8_t kInit[32] = {
            0x00U, 0xAEU, 0xD5U, 0x80U, 0xA8U, 0x3FU, 0xD3U, 0x00U, 0x40U, 0x8DU, 0x14U,
            0x20U, 0x00U, 0xA1U, 0xC8U, 0xDAU, 0x12U, 0x81U, 0xCFU, 0xD9U, 0xF1U, 0xDBU,
            0x40U, 0xA4U, 0xA6U, 0xAFU, 0x21U, 0x00U, 0x7FU, 0x22U, 0x00U, 0x07U};
        for (uint8_t i = 0U; i < 32U; ++i) {
            out.raw.data[i] = kInit[i];
        }
        out.raw.len = 32U;
        b.initStep = 1U;
        return;
    }
    out.raw.data[0] = 0x40U;
    for (uint8_t i = 1U; i <= 32U; ++i) {
        out.raw.data[i] = 0x00U;
    }
    out.raw.len = 33U;
    ++b.initStep;
    if (b.initStep >= 33U) {
        b.inited = true;
    }
}

bool oledStep(DispNode& d, ScanResult& out, uint8_t addr, uint8_t page,
              const uint8_t* preCols, uint8_t preLen) {
    if (d.step == 0U) {
        d.snap = d.target;
    }
    uint8_t dig[11] = {};
    const uint8_t dLen = dispFmtInt(d.snap, dig);
    const uint8_t startChar = d.drawn ? preLen : 0U;
    const uint8_t endDigits = d.drawn ? (dLen > d.prevDigits ? dLen : d.prevDigits) : dLen;
    uint8_t total = static_cast<uint8_t>(preLen + endDigits);
    if (total > 21U) {
        total = 21U;
    }
    if (startChar >= total) {
        d.drawn = true;
        d.shown = d.snap;
        d.prevDigits = dLen;
        d.step = 0U;
        d.dirty = (d.target != d.shown);
        return true;
    }
    const uint8_t count = static_cast<uint8_t>(total - startChar);
    out.raw.addr = addr;
    if (d.step == 0U) {
        const uint8_t col0 = static_cast<uint8_t>(startChar * 6U);
        const uint8_t col1 = static_cast<uint8_t>(col0 + count * 6U - 1U);
        const uint8_t win[7] = {0x00U, 0x21U, col0, col1, 0x22U, page, page};
        for (uint8_t i = 0U; i < 7U; ++i) {
            out.raw.data[i] = win[i];
        }
        out.raw.len = 7U;
        d.step = 1U;
        return false;
    }
    const uint8_t off = static_cast<uint8_t>((d.step - 1U) * 5U);
    out.raw.data[0] = 0x40U;
    uint8_t pos = 1U;
    uint8_t sent = 0U;
    for (uint8_t k = 0U; k < 5U && (off + k) < count; ++k) {
        const uint8_t ci = static_cast<uint8_t>(startChar + off + k);
        if (ci < preLen) {
            for (uint8_t c = 0U; c < 6U; ++c) {
                out.raw.data[pos++] = preCols[ci * 6U + c];
            }
        } else {
            const uint8_t di = static_cast<uint8_t>(ci - preLen);
            const uint8_t gi = oledDigitIdx(di < dLen ? dig[di] : ' ');
            for (uint8_t c = 0U; c < 5U; ++c) {
                out.raw.data[pos++] = kOledDig[gi][c];
            }
            out.raw.data[pos++] = 0x00U;
        }
        ++sent;
    }
    out.raw.len = pos;
    ++d.step;
    if (off + sent >= count) {
        d.drawn = true;
        d.shown = d.snap;
        d.prevDigits = dLen;
        d.step = 0U;
        d.dirty = (d.target != d.shown);
        return true;
    }
    return false;
}
`
