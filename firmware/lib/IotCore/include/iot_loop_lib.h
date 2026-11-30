// The loop op library: each op's behaviour as an inline function. A generated loop
// (loopfmt.Generate) calls these in node order. Semantics: docs/loop.md "Scan", spec/loop/scan-*.json.
#pragma once

#include <stdint.h>

#include "iot_assert.h"
#include "iot_config.h"
#include "iot_loop.h"

namespace iot {
namespace loop {

// What one scan reads, latched by the caller. Indexed by node.
struct Inputs {
    uint32_t nowMs;            // monotonic ms; may roll over
    int32_t value[kMaxNodes];  // DIN: debounced level; AIN: raw reading of the node's pin
    uint8_t fired[kMaxNodes];  // T_EDGE, T_THRESH: the sampler's kFiredUp | kFiredDown since the last scan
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
};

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
            c.params[np++] = nd.p[0];
        }
        if (nd.op == static_cast<uint8_t>(Op::Remote) && nr < kMaxRemotes) {
            c.remotes[nr++] = Remote{nd.p[0], false};
        }
    }
}

// loop.param: OutOfRange for a bad index or a value outside the PARAM's min and max.
inline Reason setParam(Ctx& c, const Meta& m, uint8_t i, int32_t v) {
    const int16_t n = nth(m, Op::Param, i);
    if (n < 0 || i >= kMaxParams) {
        return Reason::OutOfRange;
    }
    const int32_t range = m.nodes[n].p[1];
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
