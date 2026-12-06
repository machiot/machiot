#include "iot_messages.h"

#include <string.h>

#include "iot_assert.h"

namespace iot {
namespace {

constexpr const char* kResetNames[] = {"power_on", "watchdog", "brownout", "software", "assert", "ota", "unknown"};
constexpr uint8_t kResetCount = sizeof kResetNames / sizeof kResetNames[0];

struct CapName {
    uint8_t bit;
    const char* name;
};
constexpr CapName kCaps[] = {{kCapGpio, "gpio"}, {kCapAdc, "adc"},         {kCapPwm, "pwm"},
                             {kCapOta, "ota"},   {kCapTaskman, "taskman"}, {kCapI2c, "i2c"},
                             {kCapLoop, "loop"}};

// Bounded JSON text writer. Strings go out unescaped, so only text that needs no escaping is allowed.
class Out {
public:
    Out(char* buf, size_t cap) : buf_(buf), cap_(buf == nullptr ? 0U : cap) { IOT_ASSERT(buf != nullptr); }

    void raw(const char* s) {
        IOT_ASSERT(s != nullptr);
        for (size_t i = 0; s != nullptr && s[i] != '\0' && i < kMaxEnvelopeBytes; ++i) {
            put(s[i]);
        }
    }
    void str(const char* s) {
        IOT_ASSERT(s != nullptr);
        put('"');
        for (size_t i = 0; s != nullptr && s[i] != '\0' && i < kMaxEnvelopeBytes; ++i) {
            const char c = s[i];
            if (c < 0x20 || c == '"' || c == '\\') {  // char is signed: non-ASCII bytes are negative too
                bad_ = true;
            }
            put(c);
        }
        put('"');
    }
    void num(int64_t v) {
        char digits[20];
        uint8_t n = 0;
        uint64_t u = v < 0 ? 0U - static_cast<uint64_t>(v) : static_cast<uint64_t>(v);
        if (v < 0) {
            put('-');
        }
        do {
            digits[n++] = static_cast<char>('0' + static_cast<int>(u % 10U));
            u /= 10U;
        } while (u != 0U && n < sizeof digits);
        while (n > 0U) {
            put(digits[--n]);
        }
    }
    void sep(bool& first) {
        if (!first) {
            put(',');
        }
        first = false;
    }
    Result finish(size_t& written) const {
        IOT_ASSERT(!bad_);
        IOT_ASSERT(n_ <= cap_);
        if (bad_) {
            return Result::Invalid;
        }
        if (full_) {
            return Result::NoSpace;
        }
        written = n_;
        return Result::Ok;
    }

private:
    void put(char c) {
        if (n_ < cap_) {
            buf_[n_++] = c;
        } else {
            full_ = true;
        }
    }

    char* buf_;
    size_t cap_;
    size_t n_ = 0;
    bool full_ = false;
    bool bad_ = false;
};

void header(Out& o, const OutHeader& h, MsgType t) {
    IOT_ASSERT(h.id != nullptr);
    IOT_ASSERT(t == MsgType::Hello || t == MsgType::State || t == MsgType::Stats || t == MsgType::Event ||
               t == MsgType::Telem || t == MsgType::I2c);
    o.raw("{\"v\":");
    o.num(kProtoVersion);
    o.raw(",\"id\":");
    o.str(h.id);
    o.raw(",\"t\":");
    o.str(toString(t));
    o.raw(",\"ts\":");
    o.num(h.ts);
    o.raw(",\"seq\":");
    o.num(h.seq);
    o.raw(",\"b\":{");
}

void statePins(Out& o, const Device& d) {
    const BoardProfile& p = d.profile();
    IOT_ASSERT(p.pinCount <= kMaxPins);
    bool first = true;
    for (uint8_t i = 0; i < p.pinCount && i < kMaxPins; ++i) {
        PinState s{};
        if (!d.pin(p.pins[i].p, s)) {
            continue;
        }
        o.sep(first);
        o.raw("{\"p\":");
        o.num(p.pins[i].p);
        o.raw(",\"m\":");
        o.str(toString(s.mode));
        o.raw(",\"v\":");
        o.num(s.value);
        if (s.hasFs) {
            o.raw(",\"fs\":");
            o.num(s.fs);
        }
        o.raw("}");
    }
}

// Protocol §3.3: the running bus, or the refused setting plus err. Nothing when the bus is off.
void stateI2c(Out& o, const Device& d) {
    const I2cBus& b = d.i2cBus();
    if (!b.set) {
        return;
    }
    o.raw(",\"i2c\":{\"sda\":");
    o.num(b.sda);
    o.raw(",\"scl\":");
    o.num(b.scl);
    o.raw(",\"hz\":");
    o.num(b.hz);
    if (b.err != AckReason::None) {
        o.raw(",\"err\":");
        o.str(toString(b.err));
    }
    if (b.jobsErr != AckReason::None) {
        o.raw(",\"jobs_err\":");
        o.str(toString(b.jobsErr));
    }
    o.raw("}");
}

void stateConfig(Out& o, const Device& d) {
    const BoardProfile& p = d.profile();
    const DeviceConfig& c = d.config();
    IOT_ASSERT(p.taskCount <= kMaxProfileTasks);
    for (uint8_t i = 0; i < p.taskCount && i < kMaxProfileTasks; ++i) {
        uint32_t per = 0;
        if (d.scheduler().period(p.tasks[i].name, per) ||
            (d.hasRtScheduler() && d.rtScheduler().period(p.tasks[i].name, per))) {
            o.raw("\"task.");
            o.raw(p.tasks[i].name);  // generated from profiles/: [a-z_] only
            o.raw(".period\":");
            o.num(per);
            o.raw(",");
        }
    }
    o.raw("\"inputs.debounce\":");
    o.num(c.debounceMs);
    o.raw(",\"events.max_rate\":");
    o.num(c.maxRate);
    for (uint8_t i = 0; i < p.pinCount && i < kMaxPins; ++i) {
        if (c.adcThreshold[i] >= 0) {
            o.raw(",\"adc.threshold.");
            o.num(p.pins[i].p);
            o.raw("\":");
            o.num(c.adcThreshold[i]);
        }
    }
    if (!p.hasCap(kCapTaskman)) {
        return;
    }
    o.raw(c.taskmanEnabled ? ",\"taskman.enabled\":true" : ",\"taskman.enabled\":false");
    o.raw(",\"taskman.groups\":[");
    bool first = true;
    for (uint8_t g = 0; g < kMetricGroupCount; ++g) {
        if ((c.groups & (1U << g)) != 0U) {
            o.sep(first);
            o.str(kMetricGroups[g]);
        }
    }
    o.raw("],\"taskman.overrun_alert\":");
    o.num(c.overrunAlert);
}

void field(Out& o, const char* key, int64_t v) {
    o.raw(key);
    o.num(v);
}

void taskRows(Out& o, const Scheduler& s, bool& first) {
    IOT_ASSERT(s.size() <= kMaxTasks);
    for (uint8_t i = 0; i < s.size() && i < kMaxTasks; ++i) {
        const TaskReport t = s.report(i);
        o.sep(first);
        o.raw("{\"n\":");
        o.str(t.name);  // a literal from addTask: [a-z_] in practice; a quote fails finish()
        field(o, ",\"c\":", static_cast<int64_t>(t.runs));
        field(o, ",\"avg\":", t.avgUs);
        field(o, ",\"max\":", t.maxUs);
        field(o, ",\"ovr\":", t.overruns);
        field(o, ",\"jit\":", t.jitterUs);
        field(o, ",\"per\":", t.periodMs);
        o.raw("}");
    }
}

// The main scheduler's tasks, then the real-time ones. The server keys rows by name
// (sys.task.<n>.*) and keeps at most kMaxTasks of them.
void statsTasks(Out& o, const Scheduler& s, const StatsInfo& st) {
    IOT_ASSERT(st.rt != &s);
    IOT_ASSERT(st.rt == nullptr || s.size() + st.rt->size() <= kMaxTasks);
    o.raw("\"tasks\":[");
    bool first = true;
    taskRows(o, s, first);
    if (st.rt != nullptr) {
        taskRows(o, *st.rt, first);
    }
    IOT_ASSERT(!first || s.size() + (st.rt != nullptr ? st.rt->size() : 0U) == 0U);
    o.raw("]");
}

void statsLoop(Out& o, const Scheduler&, const StatsInfo& st) {
    IOT_ASSERT(st.loop.cpu <= 100U);
    IOT_ASSERT(st.loop.minUs <= st.loop.maxUs);
    field(o, "\"loop\":{\"min\":", st.loop.minUs);
    field(o, ",\"avg\":", st.loop.avgUs);
    field(o, ",\"max\":", st.loop.maxUs);
    field(o, ",\"cpu\":", st.loop.cpu);
    o.raw("}");
}

void statsMem(Out& o, const Scheduler&, const StatsInfo& st) {
    IOT_ASSERT(st.mem.min <= st.mem.free || st.mem.min == 0U);
    field(o, "\"mem\":{\"free\":", st.mem.free);
    field(o, ",\"min\":", st.mem.min);
    field(o, ",\"blk\":", st.mem.blk);
    if (st.mem.stack != 0U) {
        field(o, ",\"stack\":", st.mem.stack);
    }
    o.raw("}");
}

void statsNet(Out& o, const Scheduler&, const StatsInfo& st) {
    // ponytail: rtt is 0 (the server sends ping and times it); q is 0 because every transport drains its
    // inbox on each poll, so the depth at report time is always 0. Add Inbox::size() if a queue appears.
    field(o, "\"net\":{\"rtt\":0,\"clat\":", st.clatMs);
    field(o, ",\"q\":0,\"rc\":", st.reconnects);
    if (st.rssi != 0) {
        field(o, ",\"rssi\":", st.rssi);
    }
    o.raw("}");
}

void statsHealth(Out& o, const Scheduler&, const StatsInfo& st) {
    field(o, "\"health\":{\"up\":", st.upSec);
    o.raw(",\"reset\":");
    o.str(toString(st.reset));
    field(o, ",\"wdn\":", st.nearMisses);
    field(o, ",\"asr\":", st.asserts);
    o.raw("}");
}

using GroupFn = void (*)(Out&, const Scheduler&, const StatsInfo&);
constexpr GroupFn kGroupFns[] = {&statsTasks, &statsLoop, &statsMem, &statsNet, &statsHealth};
static_assert(sizeof kGroupFns / sizeof kGroupFns[0] == kMetricGroupCount, "one writer per kMetricGroups entry");

}  // namespace

const char* toString(ResetReason r) {
    const uint8_t i = static_cast<uint8_t>(r);
    IOT_ASSERT(i < kResetCount);
    return i < kResetCount ? kResetNames[i] : "unknown";
}

Result encodeHello(const OutHeader& h, const BoardProfile& p, const HelloInfo& info, uint32_t upSec, char* out,
                   size_t cap, size_t& written, const LoopHello* loop) {
    IOT_ASSERT(info.fw != nullptr);
    IOT_ASSERT(p.id != nullptr);
    Out o(out, cap);
    header(o, h, MsgType::Hello);
    o.raw("\"fw\":");
    o.str(info.fw == nullptr ? "" : info.fw);
    o.raw(",\"proto\":");
    o.num(kProtoVersion);
    o.raw(",\"board\":");
    o.str(p.id);
    o.raw(",\"caps\":[");
    bool first = true;
    for (const CapName& c : kCaps) {
        if (p.hasCap(c.bit)) {
            o.sep(first);
            o.str(c.name);
        }
    }
    o.raw("],\"metrics\":[");
    first = true;
    for (uint8_t g = 0; g < kMetricGroupCount && p.hasCap(kCapTaskman); ++g) {
        o.sep(first);
        o.str(kMetricGroups[g]);
    }
    o.raw("],\"max\":");
    const size_t maxBytes = static_cast<size_t>(p.maxEnvelope);
    o.num(static_cast<int64_t>(maxBytes < kMaxEnvelopeBytes ? maxBytes : kMaxEnvelopeBytes));
    o.raw(",\"reset\":");
    o.str(toString(info.reset));
    o.raw(",\"up\":");
    o.num(upSec);
    if (loop != nullptr) {
        o.raw(",\"loop\":{\"id\":\"");
        o.raw(loop->id);
        o.raw("\",\"state\":\"");
        o.raw(loop->state);
        o.raw("\"");
        if (loop->r != nullptr) {
            o.raw(",\"r\":\"");
            o.raw(loop->r);
            o.raw("\"");
        }
        o.raw("}");
    }
    o.raw("}}");
    return o.finish(written);
}

Result encodeState(const OutHeader& h, const Device& d, char* out, size_t cap, size_t& written) {
    Out o(out, cap);
    header(o, h, MsgType::State);
    o.raw("\"pins\":[");
    statePins(o, d);
    o.raw("],\"config\":{");
    stateConfig(o, d);
    o.raw("}");  // config
    stateI2c(o, d);
    o.raw("}}");
    return o.finish(written);
}

Result encodeStats(const OutHeader& h, const Scheduler& s, const StatsInfo& st, uint8_t groups, char* out,
                   size_t cap, size_t& written) {
    IOT_ASSERT(groups < (1U << kMetricGroupCount));
    IOT_ASSERT(s.frozen());
    Out o(out, cap);
    header(o, h, MsgType::Stats);
    bool first = true;
    for (uint8_t g = 0; g < kMetricGroupCount; ++g) {
        if ((groups & (1U << g)) != 0U) {
            o.sep(first);
            kGroupFns[g](o, s, st);
        }
    }
    o.raw("}}");
    return o.finish(written);
}

Result encodeEvent(const OutHeader& h, const InputEvent& e, char* out, size_t cap, size_t& written) {
    IOT_ASSERT(e.k == EventKind::Change || e.k == EventKind::Threshold);
    IOT_ASSERT(e.k != EventKind::Change || e.v == 0 || e.v == 1);
    Out o(out, cap);
    header(o, h, MsgType::Event);
    o.raw("\"p\":");
    o.num(e.p);
    o.raw(",\"v\":");
    o.num(e.v);
    o.raw(",\"k\":");
    o.str(e.k == EventKind::Change ? "change" : "threshold");
    o.raw("}}");
    return o.finish(written);
}

Result encodeTelem(const OutHeader& h, const TelemReading* r, uint8_t n, char* out, size_t cap, size_t& written) {
    IOT_ASSERT(r != nullptr);
    IOT_ASSERT(n >= 1U && n <= kMaxPins);
    Out o(out, cap);
    header(o, h, MsgType::Telem);
    o.raw("\"r\":[");
    for (uint8_t i = 0; i < n && i < kMaxPins; ++i) {
        o.raw(i == 0U ? "{\"k\":\"adc." : ",{\"k\":\"adc.");
        o.num(r[i].p);
        o.raw("\",\"v\":");
        o.num(r[i].v);
        o.raw("}");
    }
    o.raw("]}}");
    return o.finish(written);
}

Result encodeLoopEvent(const OutHeader& h, const LoopEvent& e, char* out, size_t cap, size_t& written) {
    Out o(out, cap);
    header(o, h, MsgType::Event);
    if (e.kind == LoopEventKind::Emit) {
        o.raw("\"k\":\"loop\",\"n\":");
        o.num(static_cast<uint32_t>(e.node));
        if (e.name != nullptr) {  // a-z, 0-9 and _ only (loops.Compile): nothing to escape
            o.raw(",\"name\":\"");
            o.raw(e.name);
            o.raw("\"");
        }
        o.raw(",\"v\":");
        o.num(e.v);
    } else if (e.kind == LoopEventKind::Fault) {
        IOT_ASSERT(e.r != nullptr);
        o.raw("\"k\":\"loop_fault\",\"r\":\"");
        o.raw(e.r);
        o.raw("\"");
    }
    o.raw("}}");
    return o.finish(written);
}

Result encodeTelem(const OutHeader& h, const LoopReading* r, uint8_t n, char* out, size_t cap, size_t& written) {
    IOT_ASSERT(r != nullptr || n == 0U);
    Out o(out, cap);
    header(o, h, MsgType::Telem);
    o.raw("\"r\":[");
    for (uint8_t i = 0; i < n; ++i) {
        o.raw(i == 0U ? "{\"k\":\"" : ",{\"k\":\"");
        if (r[i].name != nullptr) {
            o.raw(r[i].name);
        } else {
            o.raw("loop.");
            o.num(static_cast<uint32_t>(r[i].node));
        }
        o.raw("\",\"v\":");
        o.num(r[i].v);
        o.raw("}");
    }
    o.raw("]}}");
    return o.finish(written);
}

namespace {

size_t decDigits(int64_t v) {
    uint64_t u = v < 0 ? 0U - static_cast<uint64_t>(v) : static_cast<uint64_t>(v);
    size_t n = v < 0 ? 2U : 1U;
    while (u >= 10U) {
        u /= 10U;
        ++n;
    }
    return n;
}

void i2cSample(Out& o, const I2cSample& s, bool first) {
    static const char kHex[] = "0123456789ABCDEF";
    o.raw(first ? "{\"j\":" : ",{\"j\":");
    o.num(s.j);
    o.raw(",\"t\":");
    o.num(s.t);
    if (s.e != AckReason::None) {
        o.raw(",\"e\":");
        o.str(toString(s.e));
    } else if (s.n > 0U) {
        o.raw(",\"r\":[\"");
        for (uint8_t i = 0; i < s.n && i < kI2cMaxJobRead; ++i) {
            const char hex[3] = {kHex[s.data[i] >> 4], kHex[s.data[i] & 0x0FU], '\0'};
            o.raw(hex);
            if (((s.ends >> i) & 1U) != 0U) {
                o.raw(i + 1 == s.n ? "\"]" : "\",\"");
            }
        }
    }
    o.raw("}");
}

}  // namespace

size_t i2cSampleBytes(const I2cSample& s) {
    const size_t base = 11U + decDigits(s.j) + decDigits(s.t);  // {"j": ,"t": }
    if (s.e != AckReason::None) {
        return base + 7U + strlen(toString(s.e));  // ,"e":"…"
    }
    if (s.n == 0U) {
        return base;
    }
    size_t k = 0;  // read ops
    for (uint8_t i = 0; i < kI2cMaxJobRead; ++i) {
        k += (s.ends >> i) & 1U;
    }
    return base + 6U + 2U * s.n + 3U * k;  // ,"r":[ ] plus two hex digits a byte, quotes and commas
}

Result encodeI2c(const OutHeader& h, const I2cSample* s, uint8_t n, char* out, size_t cap, size_t& written) {
    IOT_ASSERT(s != nullptr);
    IOT_ASSERT(n >= 1U && n <= kI2cMaxSamples);
    Out o(out, cap);
    header(o, h, MsgType::I2c);
    o.raw("\"s\":[");
    for (uint8_t i = 0; s != nullptr && i < n && i < kI2cMaxSamples; ++i) {
        i2cSample(o, s[i], i == 0U);
    }
    o.raw("]}}");
    return o.finish(written);
}

void I2cBatch::add(const I2cSample& s, I2cFlushFn f, void* ctx) {
    IOT_ASSERT(n_ <= kI2cMaxSamples);
    size_t body = 8U + i2cSampleBytes(s);  // {"s":[ ]} around s
    for (uint8_t i = 0; i < n_ && i < kI2cMaxSamples; ++i) {
        body += i2cSampleBytes(buf_[i]) + 1U;  // and a comma
    }
    if (n_ > 0U && body + kI2cEnvelopeOverhead > max_) {
        drain(f, ctx);
    }
    if (n_ >= kI2cMaxSamples) {  // a failed flush kept them: the oldest goes
        memmove(buf_, buf_ + 1, sizeof buf_[0] * (kI2cMaxSamples - 1U));
        n_ = static_cast<uint8_t>(kI2cMaxSamples - 1U);
    }
    buf_[n_] = s;
    ++n_;
    if (n_ == kI2cMaxSamples) {
        drain(f, ctx);
    }
}

void I2cBatch::flushIfOld(int64_t nowMs, I2cFlushFn f, void* ctx) {
    if (n_ > 0U && nowMs - buf_[0].t >= kI2cBatchAgeMs) {
        drain(f, ctx);
    }
}

void I2cBatch::drain(I2cFlushFn f, void* ctx) {
    IOT_ASSERT(f != nullptr);
    if (f != nullptr && f(ctx, buf_, n_)) {
        n_ = 0;
    }
}

}  // namespace iot
