// The loop op library: each op's behaviour as an inline function. A generated loop
// (loopfmt.Generate) calls these in node order. Semantics: docs/loop.md "Scan", spec/loop/scan-*.json.
#pragma once

#include <stdint.h>

#include "iot_assert.h"
#include "iot_config.h"
#include "iot_loop.h"

namespace iot {
namespace loop {

constexpr uint8_t kMaxI2cRawBytes = 36;  // max bytes in one raw loop I2C write (~3.3 ms at 100 kHz)

// A raw multi-byte I2C write emitted by generated code (len == 0 when empty).
struct I2cRawWrite {
    uint8_t addr;
    uint8_t len;
    uint8_t data[kMaxI2cRawBytes];
};

// What one scan reads, latched by the caller. Indexed by node.
struct Inputs {
    uint32_t nowMs;            // monotonic ms; may roll over
    int32_t value[kMaxNodes];  // DIN: debounced level; AIN: raw reading of the node's pin
    uint8_t fired[kMaxNodes];  // T_EDGE, T_THRESH: the sampler's kFiredUp | kFiredDown since the last scan
    bool ok[kMaxNodes];        // I2C_RD: its last read succeeded (value[] holds the last good reading)
    bool i2cReady;             // LoopI2c can accept one raw I2C write (bus running and none pending)
    uint8_t i2cNack;           // the address whose raw write nacked in this service and was dropped; 0 when none
};

// An output change for the caller to apply through Device.
struct Write {
    uint8_t node;
    uint8_t pin;
    int32_t v;  // level 0/1, or duty 0..1000
};

// An EMIT_EVT change.
struct Emit {
    uint8_t node;
    int32_t v;
};

// What one scan did, in node order.
struct ScanResult {
    Write writes[kMaxNodes];
    uint8_t writeCount;
    Emit events[kMaxEmits];
    uint8_t eventCount;
    Emit i2c[kMaxI2c];  // I2C_WR changes, for LoopI2c to write before the next scan
    uint8_t i2cCount;
    I2cRawWrite raw;    // optional raw multi-byte I2C write (len == 0 when none)
};

struct Remote {
    int32_t v;
    bool ok;  // fresh
};

// A compiled loop. nodes is its node table: pins, triggers, PARAM defaults and ranges, emits.
struct Meta {
    uint32_t id;  // hello.loop.id: the first 32 bits of SHA-256 of the generated source
    uint8_t count;
    const Node* nodes;
    const char* const* names;  // by node: an EMIT_EVT/EMIT_TELEM's name, sent as its key; nullptr when none has one
    int32_t (*p)[2];           // by node: the params the scan reads, which loop.tune writes; nullptr: nodes' p
};

// Node i's param k as the loop runs it: loop.tune's, else the built one.
inline int32_t pv(const Meta& m, uint8_t i, uint8_t k) { return m.p != nullptr ? m.p[i][k] : m.nodes[i].p[k]; }

// nameOf is node's name, or nullptr: the node is then sent as loop.<node>.
inline const char* nameOf(const Meta& m, uint8_t node) {
    return m.names != nullptr && node < m.count ? m.names[node] : nullptr;
}

// An I2C node's target p0: addr | reg << 8 | fmt << 16 (docs/loop.md, Opcodes). loopfmt.Validate checked it.
inline uint8_t i2cAddr(const Node& n) { return static_cast<uint8_t>(n.p[0] & 0x7F); }
inline uint8_t i2cReg(const Node& n) { return static_cast<uint8_t>((n.p[0] >> 8) & 0xFF); }
inline uint8_t i2cFmt(const Node& n) { return static_cast<uint8_t>((n.p[0] >> 16) & 0x0F); }
inline uint8_t i2cWidth(uint8_t fmt) { return fmt < 2U ? 1U : 2U; }  // u8, s8: 1 byte; the rest: 2

// The value in b for format fmt: u8, s8, u16be, s16be, u16le, s16le.
inline int32_t i2cDecode(uint8_t fmt, const uint8_t* b) {
    const uint16_t be = static_cast<uint16_t>((b[0] << 8) | b[1]);
    const uint16_t le = static_cast<uint16_t>(b[0] | (b[1] << 8));
    switch (fmt) {
        case 0: return b[0];
        case 1: return static_cast<int8_t>(b[0]);
        case 2: return be;
        case 3: return static_cast<int16_t>(be);
        case 4: return le;
        default: return static_cast<int16_t>(le);
    }
}

// The bytes I2C_WR sends: the register (unless raw), then v in the node's width and byte order. out holds 3.
inline uint8_t i2cEncode(const Node& n, int32_t v, uint8_t* out) {
    uint8_t k = 0;
    if ((n.flags & kFlagRaw) == 0U) {
        out[k++] = i2cReg(n);
    }
    const uint8_t fmt = i2cFmt(n);
    const uint8_t lo = static_cast<uint8_t>(v & 0xFF);
    const uint8_t hi = static_cast<uint8_t>((v >> 8) & 0xFF);
    if (i2cWidth(fmt) == 1U) {
        out[k++] = lo;
    } else if (fmt == 4U || fmt == 5U) {
        out[k++] = lo;
        out[k++] = hi;
    } else {
        out[k++] = hi;
        out[k++] = lo;
    }
    return k;
}

// What a scan reads besides Inputs, and what it reports. Zeroed by start().
struct Ctx {
    int32_t params[kMaxParams];
    Remote remotes[kMaxRemotes];
    int32_t telem[kMaxEmits];  // EMIT_TELEM values, in emit order
    bool booted;               // a scan has run (T_BOOT, T_TICK)
    ScanResult out;            // this scan's writes and events
    int32_t slot[kLoopTrace ? kMaxNodes : 1];  // every node's value, IOT_LOOP_TRACE builds only
};

inline void trace(Ctx& c, uint8_t i, int32_t v) {
    if constexpr (kLoopTrace) {
        c.slot[kLoopTrace ? i : 0] = v;
    } else {
        (void)c;
        (void)i;
        (void)v;
    }
}

// The node index of the k-th node with op, or -1.
inline int16_t nth(const Meta& m, Op op, uint8_t k) {
    uint8_t seen = 0;
    for (uint8_t i = 0; i < m.count; ++i) {
        if (m.nodes[i].op == static_cast<uint8_t>(op) && seen++ == k) {
            return i;
        }
    }
    return -1;
}

// PARAMs start at their defaults (p[0]); REMOTEs at p[0], not fresh.
inline void start(Ctx& c, const Meta& m) {
    c = Ctx{};
    uint8_t np = 0;
    uint8_t nr = 0;
    for (uint8_t i = 0; i < m.count; ++i) {
        const Node& nd = m.nodes[i];
        if (nd.op == static_cast<uint8_t>(Op::Param) && np < kMaxParams) {
            c.params[np++] = pv(m, i, 0);
        }
        if (nd.op == static_cast<uint8_t>(Op::Remote) && nr < kMaxRemotes) {
            c.remotes[nr++] = Remote{pv(m, i, 0), false};
        }
    }
}

// loop.param: OutOfRange for a bad index or a value outside the PARAM's min and max.
inline Reason setParam(Ctx& c, const Meta& m, uint8_t i, int32_t v) {
    const int16_t n = nth(m, Op::Param, i);
    if (n < 0 || i >= kMaxParams) {
        return Reason::OutOfRange;
    }
    const int32_t range = pv(m, static_cast<uint8_t>(n), 1);
    if (v < lo16(range) || v > hi16(range)) {
        return Reason::OutOfRange;
    }
    c.params[i] = v;
    return Reason::Ok;
}

// loop.in: v is kept only when ok; ok false marks the input not fresh.
inline Reason setRemote(Ctx& c, const Meta& m, uint8_t i, int32_t v, bool ok) {
    if (nth(m, Op::Remote, i) < 0 || i >= kMaxRemotes) {
        return Reason::OutOfRange;
    }
    if (ok) {
        c.remotes[i].v = v;
    }
    c.remotes[i].ok = ok;
    return Reason::Ok;
}

// Which params of op loop.tune may change: bit 0 p0, bit 1 p1. Mirrors loopfmt.Tunable.
inline uint8_t tunable(uint8_t op) {
    switch (static_cast<Op>(op)) {
        case Op::Const: case Op::Ton: case Op::Tof: case Op::Tp: case Op::Ctu: case Op::TTick: case Op::Remote:
            return 1;
        case Op::Clamp: case Op::Map: case Op::Hyst: case Op::Param:
            return 3;
        case Op::I2cRd:
            return 2;
        default:
            return 0;
    }
}

// Whether node n may run with p0, p1: the checks of loopfmt.CheckTune.
inline bool checkTune(const Meta& m, int32_t n, int32_t p0, int32_t p1) {
    if (n < 0 || n >= m.count || m.p == nullptr) {
        return false;
    }
    const Node& nd = m.nodes[n];
    const uint8_t t = tunable(nd.op);
    if (t == 0 || ((t & 1U) == 0 && p0 != nd.p[0]) || ((t & 2U) == 0 && p1 != nd.p[1])) {
        return false;
    }
    switch (static_cast<Op>(nd.op)) {
        case Op::Clamp: case Op::Hyst:
            return p0 <= p1;
        case Op::Ton: case Op::Tof: case Op::Tp: case Op::TTick: case Op::Ctu:
            return p0 >= 1;
        case Op::I2cRd:
            return p1 >= 10 && p1 <= 60000;
        case Op::Param:
            return lo16(p1) <= hi16(p1) && p0 >= lo16(p1) && p0 <= hi16(p1);
        default:
            return true;
    }
}

// loop.tune, after checkTune: node n runs with p0, p1 from the next scan. A PARAM keeps its value
// while it is in the new range, else takes the new default.
inline void tune(Ctx& c, const Meta& m, uint8_t n, int32_t p0, int32_t p1) {
    m.p[n][0] = p0;
    m.p[n][1] = p1;
    if (m.nodes[n].op != static_cast<uint8_t>(Op::Param)) {
        return;
    }
    uint8_t k = 0;
    while (nth(m, Op::Param, k) != n) {
        ++k;
    }
    if (k < kMaxParams && (c.params[k] < lo16(p1) || c.params[k] > hi16(p1))) {
        c.params[k] = p0;
    }
}

// Link loss: every REMOTE not fresh.
inline void unlink(Ctx& c) {
    for (Remote& r : c.remotes) {
        r.ok = false;
    }
}

namespace op {

constexpr int32_t truth(int32_t x) { return x != 0 ? 1 : 0; }
constexpr int32_t boolv(bool b) { return b ? 1 : 0; }
constexpr int32_t sat(int64_t x) {
    return x > INT32_MAX ? INT32_MAX : (x < INT32_MIN ? INT32_MIN : static_cast<int32_t>(x));
}

// Per-node state; a generated State holds one per stateful node, zeroed at restart.
struct Out {  // DOUT, PWM, EMIT_EVT: the last value sent
    int32_t q;
    bool written;
};
struct Timer {  // TON, TOF, TP
    uint32_t t;
    int32_t q;
    bool on;
    bool prev;
};
struct Count {  // CTU
    int32_t q;
    bool prev;
};
struct Latch {  // SR, HYST
    int32_t q;
};
struct Edge {  // RISE, FALL
    bool prev;
};
struct Tick {  // T_TICK
    uint32_t t;
};

// Whether x rose or fell since the last call. prev starts at 0.
inline void edges(bool& prev, int32_t x, bool& up, bool& down) {
    const bool now = x != 0;
    up = now && !prev;
    down = !now && prev;
    prev = now;
}

constexpr int32_t land(int32_t a, int32_t b) { return truth(a) & truth(b); }
constexpr int32_t land(int32_t a, int32_t b, int32_t c) { return truth(a) & truth(b) & truth(c); }
constexpr int32_t lor(int32_t a, int32_t b) { return truth(a) | truth(b); }
constexpr int32_t lor(int32_t a, int32_t b, int32_t c) { return truth(a) | truth(b) | truth(c); }
constexpr int32_t lxor(int32_t a, int32_t b) { return truth(a) ^ truth(b); }
constexpr int32_t lxor(int32_t a, int32_t b, int32_t c) { return truth(a) ^ truth(b) ^ truth(c); }
constexpr int32_t lnot(int32_t a) { return 1 - truth(a); }
constexpr int32_t lt(int32_t a, int32_t b) { return boolv(a < b); }
constexpr int32_t gt(int32_t a, int32_t b) { return boolv(a > b); }
constexpr int32_t eq(int32_t a, int32_t b) { return boolv(a == b); }
constexpr int32_t add(int32_t a, int32_t b) { return sat(static_cast<int64_t>(a) + b); }
constexpr int32_t sub(int32_t a, int32_t b) { return sat(static_cast<int64_t>(a) - b); }
constexpr int32_t mul(int32_t a, int32_t b) { return sat(static_cast<int64_t>(a) * b); }
constexpr int32_t div(int32_t a, int32_t b) { return b == 0 ? 0 : sat(static_cast<int64_t>(a) / b); }
constexpr int32_t clamp(int32_t a, int32_t lo, int32_t hi) { return a < lo ? lo : (a > hi ? hi : a); }

// MAP: (x-a)*(d-c)/(b-a)+c, truncating, b = a giving c; no clamp. in and out are packed int16 pairs.
constexpr int32_t map(int32_t x, int32_t in, int32_t out) {
    return lo16(in) == hi16(in)
               ? lo16(out)
               : sat((static_cast<int64_t>(x) - lo16(in)) * (static_cast<int64_t>(hi16(out)) - lo16(out)) /
                         (static_cast<int64_t>(hi16(in)) - lo16(in)) +
                     lo16(out));
}

// Timers use rollover-safe uint32 ms: now - start >= interval.
inline int32_t ton(Timer& s, int32_t a, uint32_t ms, uint32_t now) {
    if (a == 0) {
        s.on = false;
        return 0;
    }
    if (!s.on) {
        s.on = true;
        s.t = now;
    }
    return boolv(now - s.t >= ms);
}

inline int32_t tof(Timer& s, int32_t a, uint32_t ms, uint32_t now) {
    if (a != 0) {
        s.q = 1;
        s.on = false;
        return 1;
    }
    if (s.q == 1 && !s.on) {
        s.on = true;
        s.t = now;
    }
    if (s.on && now - s.t >= ms) {
        s.q = 0;
        s.on = false;
    }
    return s.q;
}

inline int32_t tp(Timer& s, int32_t a, uint32_t ms, uint32_t now) {
    if (s.on && now - s.t >= ms) {
        s.on = false;
    }
    bool up = false;
    bool down = false;
    edges(s.prev, a, up, down);
    if (up && !s.on) {
        s.on = true;
        s.t = now;
    }
    return boolv(s.on);
}

inline int32_t ctu(Count& s, int32_t a, int32_t reset, int32_t max) {
    bool up = false;
    bool down = false;
    edges(s.prev, a, up, down);
    if (up && s.q < max) {
        ++s.q;
    }
    if (reset != 0) {
        s.q = 0;
    }
    return s.q;
}

inline int32_t sr(Latch& s, int32_t set, int32_t reset) {
    if (set != 0) {
        s.q = 1;
    }
    if (reset != 0) {
        s.q = 0;
    }
    return s.q;
}

inline int32_t hyst(Latch& s, int32_t a, int32_t lo, int32_t hi) {
    if (a > hi) {
        s.q = 1;
    } else if (a < lo) {
        s.q = 0;
    }
    return s.q;
}

inline int32_t rise(Edge& s, int32_t a) {
    bool up = false;
    bool down = false;
    edges(s.prev, a, up, down);
    return boolv(up);
}

inline int32_t fall(Edge& s, int32_t a) {
    bool up = false;
    bool down = false;
    edges(s.prev, a, up, down);
    return boolv(down);
}

// T_EDGE, T_THRESH: mask is the node's flags >> 2 (kFiredUp | kFiredDown).
inline int32_t fired(const Inputs& in, uint8_t node, uint8_t mask) { return boolv((in.fired[node] & mask) != 0); }

// T_TICK: 1 once every ms, counted from the first scan.
inline int32_t tick(Tick& s, const Ctx& c, uint32_t now, uint32_t ms) {
    if (!c.booted) {
        s.t = now;
        return 0;
    }
    if (now - s.t < ms) {
        return 0;
    }
    s.t = now;
    return 1;
}

inline int32_t boot(const Ctx& c) { return boolv(!c.booted); }

// REMOTE with the fallback flag; without it the generated code reads r.v (hold).
inline int32_t remote(const Remote& r, int32_t fallback) { return r.ok ? r.v : fallback; }

// An output change; the first scan always writes.
inline int32_t out(Out& s, Ctx& c, uint8_t node, uint8_t pin, int32_t v) {
    if (!s.written || s.q != v) {
        IOT_ASSERT(c.out.writeCount < kMaxNodes);  // one write per node at most
        if (c.out.writeCount < kMaxNodes) {
            c.out.writes[c.out.writeCount++] = Write{node, pin, v};
        }
        s.q = v;
        s.written = true;
    }
    return v;
}

inline int32_t dout(Out& s, Ctx& c, uint8_t node, uint8_t pin, int32_t a) { return out(s, c, node, pin, truth(a)); }
inline int32_t pwm(Out& s, Ctx& c, uint8_t node, uint8_t pin, int32_t a) {
    return out(s, c, node, pin, clamp(a, 0, 1000));
}

inline int32_t emit(Out& s, Ctx& c, uint8_t node, int32_t a) {
    if (!s.written || s.q != a) {
        IOT_ASSERT(c.out.eventCount < kMaxEmits);  // loopfmt.Validate allows kMaxEmits emits
        if (c.out.eventCount < kMaxEmits) {
            c.out.events[c.out.eventCount++] = Emit{node, a};
        }
        s.q = a;
        s.written = true;
    }
    return a;
}

// I2C_WR: in0 clamped to 0..max (255 or 65535), reported on the first scan and on change.
inline int32_t i2cw(Out& s, Ctx& c, uint8_t node, int32_t a, int32_t max) {
    const int32_t v = clamp(a, 0, max);
    if (!s.written || s.q != v) {
        IOT_ASSERT(c.out.i2cCount < kMaxI2c);  // loopfmt.Validate allows kMaxI2c I2C nodes
        if (c.out.i2cCount < kMaxI2c) {
            c.out.i2c[c.out.i2cCount++] = Emit{node, v};
        }
        s.q = v;
        s.written = true;
    }
    return v;
}

inline int32_t telem(Ctx& c, uint8_t k, int32_t a) {
    IOT_ASSERT(k < kMaxEmits);
    if (k < kMaxEmits) {
        c.telem[k] = a;
    }
    return a;
}

}  // namespace op

// The compiled loop: firmware/loop_gen/loop_gen.cpp, written by fwbuild. Linked only in a loop build.
namespace gen {
extern const Meta kMeta;
void restart(Ctx& c);                // zero every node's state; c.booted = false (T_BOOT fires again)
void run(const Inputs& in, Ctx& c);  // one scan: clears c.out, scans, sets c.booted
}  // namespace gen

}  // namespace loop
}  // namespace iot
