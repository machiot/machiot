#pragma once

#include <stdint.h>

#include "iot_assert.h"
#include "iot_config.h"
#include "iot_loop.h"

namespace iot {
namespace loop {

constexpr uint8_t kMaxI2cRawBytes = 36;

struct I2cRawWrite {
    uint8_t addr;
    uint8_t len;
    uint8_t data[kMaxI2cRawBytes];
};

struct Inputs {
    uint32_t nowMs;
    int32_t value[kMaxNodes];
    uint8_t fired[kMaxNodes];
    bool ok[kMaxNodes];
    bool i2cReady;
    uint8_t i2cNack;
};

struct Write {
    uint8_t node;
    uint8_t pin;
    int32_t v;
};

struct Emit {
    uint8_t node;
    int32_t v;
};

struct ScanResult {
    Write writes[kMaxNodes];
    uint8_t writeCount;
    Emit events[kMaxEmits];
    uint8_t eventCount;
    Emit i2c[kMaxI2c];
    uint8_t i2cCount;
    I2cRawWrite raw;
};

struct Remote {
    int32_t v;
    bool ok;
};

struct Meta {
    uint32_t id;
    uint8_t count;
    const Node* nodes;
    const char* const* names;
    int32_t (*p)[2];
};

inline int32_t pv(const Meta& m, uint8_t i, uint8_t k) { return m.p != nullptr ? m.p[i][k] : m.nodes[i].p[k]; }

inline const char* nameOf(const Meta& m, uint8_t node) {
    return m.names != nullptr && node < m.count ? m.names[node] : nullptr;
}

inline uint8_t i2cAddr(const Node& n) { return static_cast<uint8_t>(n.p[0] & 0x7F); }
inline uint8_t i2cReg(const Node& n) { return static_cast<uint8_t>((n.p[0] >> 8) & 0xFF); }
inline uint8_t i2cFmt(const Node& n) { return static_cast<uint8_t>((n.p[0] >> 16) & 0x0F); }
inline uint8_t i2cWidth(uint8_t fmt) { return fmt < 2U ? 1U : 2U; }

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

struct Ctx {
    int32_t params[kMaxParams];
    Remote remotes[kMaxRemotes];
    int32_t telem[kMaxEmits];
    bool booted;
    ScanResult out;
    int32_t slot[kLoopTrace ? kMaxNodes : 1];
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

inline int16_t nth(const Meta& m, Op op, uint8_t k) {
    uint8_t seen = 0;
    for (uint8_t i = 0; i < m.count; ++i) {
        if (m.nodes[i].op == static_cast<uint8_t>(op) && seen++ == k) {
            return i;
        }
    }
    return -1;
}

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

struct Out {
    int32_t q;
    bool written;
};
struct Timer {
    uint32_t t;
    int32_t q;
    bool on;
    bool prev;
};
struct Count {
    int32_t q;
    bool prev;
};
struct Latch {
    int32_t q;
};
struct Edge {
    bool prev;
};
struct Tick {
    uint32_t t;
};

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

constexpr int32_t map(int32_t x, int32_t in, int32_t out) {
    return lo16(in) == hi16(in)
               ? lo16(out)
               : sat((static_cast<int64_t>(x) - lo16(in)) * (static_cast<int64_t>(hi16(out)) - lo16(out)) /
                         (static_cast<int64_t>(hi16(in)) - lo16(in)) +
                     lo16(out));
}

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

inline int32_t fired(const Inputs& in, uint8_t node, uint8_t mask) { return boolv((in.fired[node] & mask) != 0); }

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

inline int32_t remote(const Remote& r, int32_t fallback) { return r.ok ? r.v : fallback; }

inline int32_t out(Out& s, Ctx& c, uint8_t node, uint8_t pin, int32_t v) {
    if (!s.written || s.q != v) {
        IOT_ASSERT(c.out.writeCount < kMaxNodes);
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
        IOT_ASSERT(c.out.eventCount < kMaxEmits);
        if (c.out.eventCount < kMaxEmits) {
            c.out.events[c.out.eventCount++] = Emit{node, a};
        }
        s.q = a;
        s.written = true;
    }
    return a;
}

inline int32_t i2cw(Out& s, Ctx& c, uint8_t node, int32_t a, int32_t max) {
    const int32_t v = clamp(a, 0, max);
    if (!s.written || s.q != v) {
        IOT_ASSERT(c.out.i2cCount < kMaxI2c);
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

}

namespace gen {
extern const Meta kMeta;
void restart(Ctx& c);
void run(const Inputs& in, Ctx& c);
}

}
}
