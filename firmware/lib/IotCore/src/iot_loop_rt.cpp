#include "iot_loop_rt.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_profile.h"

namespace iot {
namespace {

using loop::Op;
using loop::Reason;
using loop::gen::kMeta;

constexpr uint8_t code(Op op) { return static_cast<uint8_t>(op); }

void hex8(uint32_t v, char* out) {
    for (uint8_t i = 0; i < 8U; ++i) {
        out[i] = "0123456789abcdef"[(v >> (28U - 4U * i)) & 0xFU];
    }
    out[8] = '\0';
}

constexpr Ack kInvalid = Ack::rejected(AckReason::Invalid);

template <Ack (LoopRuntime::*M)(ArduinoJson::JsonObjectConst)>
Ack call(ArduinoJson::JsonObjectConst a, void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return (static_cast<LoopRuntime*>(ctx)->*M)(a);
}

bool intArg(ArduinoJson::JsonObjectConst a, const char* k, int64_t lo, int64_t hi, int64_t& out) {
    const ArduinoJson::JsonVariantConst v = a[k];
    if (!v.is<int64_t>()) {
        return false;
    }
    out = v.as<int64_t>();
    return out >= lo && out <= hi;
}

}  // namespace

LoopRuntime::LoopRuntime(Device& device, Sampler& sampler, const LoopStore& store)
    : device_(device), sampler_(sampler), store_(store), i2c_(device, kMeta) {
    device_.setLoopOwner(this);  // pin.write, pin.mode, pwm.set ack busy while running
    IOT_ASSERT(store.load != nullptr && store.save != nullptr);
    memset(watcher_, -1, sizeof watcher_);
    memset(pinIdx_, -1, sizeof pinIdx_);
}

Result LoopRuntime::registerCommands(Dispatcher& d) {
    if (!device_.profile().hasCap(kCapLoop)) {
        return Result::Ok;
    }
    const struct {
        const char* name;
        CommandFn fn;
    } cmds[] = {{"loop.stop", call<&LoopRuntime::stopCmd>},
                {"loop.run", call<&LoopRuntime::runCmd>},
                {"loop.param", call<&LoopRuntime::param>},
                {"loop.in", call<&LoopRuntime::in>},
                {"loop.force", call<&LoopRuntime::force>},
                {"loop.tune", call<&LoopRuntime::tune>}};
    for (const auto& c : cmds) {
        const Result r = d.add(c.name, c.fn, this);
        if (r != Result::Ok) {
            return r;
        }
    }
    return Result::Ok;
}

const char* LoopRuntime::state() const {
    switch (state_) {
        case State::Run:
            return "run";
        case State::Fault:
            return "fault";
        default:
            return "stop";
    }
}

const char* LoopRuntime::reason() const { return state_ == State::Fault ? reason_ : nullptr; }

LoopHello LoopRuntime::hello() const {
    LoopHello h{};
    hex8(kMeta.id, h.id);
    h.state = state();
    h.r = reason();
    return h;
}

bool LoopRuntime::saveStop(bool stopped) {
    uint8_t rec[kStopRecordBytes] = {};
    const size_t n = encodeStop(stopped, rec);
    return store_.save(store_.ctx, rec, n);
}

void LoopRuntime::boot() {
    if (!loopStopped(store_)) {
        enter();  // the caller's failSafe() came first
    }
}

Ack LoopRuntime::run() {
    // Only a stopped loop has its flag set, so a running or faulted one skips the flash write.
    if (state_ == State::Stop && !saveStop(false)) {
        return Ack::failed(AckReason::Storage);  // nothing changed
    }
    device_.failSafe();
    enter();
    return Ack::ok();
}

Ack LoopRuntime::stop() {
    if (state_ == State::Stop) {
        return Ack::ok();
    }
    if (!saveStop(true)) {
        return Ack::failed(AckReason::Storage);  // nothing changed
    }
    device_.failSafe();
    sampler_.clearWatchers();
    sampler_.releaseAll();
    state_ = State::Stop;
    return Ack::ok();
}

bool LoopRuntime::setDesired(bool run) {
    if (run && state_ == State::Stop) {
        return this->run().status == AckStatus::Ok;
    }
    if (!run && state_ != State::Stop) {
        return stop().status == AckStatus::Ok;
    }
    return true;
}

Ack LoopRuntime::param(ArduinoJson::JsonObjectConst a) {
    int64_t i = 0;
    int64_t v = 0;
    if (!intArg(a, "i", 0, loop::kMaxNodes - 1, i) || !intArg(a, "v", INT32_MIN, INT32_MAX, v)) {
        return kInvalid;
    }
    if (setParam(static_cast<uint8_t>(i), static_cast<int32_t>(v)) != Reason::Ok) {
        return Ack::rejected(AckReason::OutOfRange);
    }
    return Ack::okValue(static_cast<int32_t>(v));
}

Ack LoopRuntime::in(ArduinoJson::JsonObjectConst a) {
    int64_t i = 0;
    int64_t v = 0;
    int64_t ok = 0;
    if (!intArg(a, "i", 0, loop::kMaxNodes - 1, i) || !intArg(a, "v", INT32_MIN, INT32_MAX, v) ||
        !intArg(a, "ok", 0, 1, ok)) {
        return kInvalid;
    }
    if (loop::setRemote(c_, kMeta, static_cast<uint8_t>(i), static_cast<int32_t>(v), ok == 1) != Reason::Ok) {
        return Ack::rejected(AckReason::OutOfRange);
    }
    return Ack::ok();
}

// A virtual press: {p, v} reads v in place of loop input pin p; {p} hands it back.
Ack LoopRuntime::force(ArduinoJson::JsonObjectConst a) {
    int64_t p = 0;
    if (!intArg(a, "p", 0, 255, p) || state_ != State::Run) {
        return kInvalid;
    }
    for (uint8_t i = 0; i < kMeta.count; ++i) {
        const loop::Node& nd = kMeta.nodes[i];
        if (pinIdx_[i] < 0 || nd.p[0] != p || nd.op >= loop::kOpCount) {
            continue;
        }
        const loop::PinUse u = loop::kOps[nd.op].pin;
        if (u != loop::PinUse::DigitalIn && u != loop::PinUse::AnalogIn) {
            continue;
        }
        const uint8_t idx = static_cast<uint8_t>(pinIdx_[i]);
        if (a["v"].isNull()) {
            sampler_.release(idx);
            return Ack::ok();
        }
        int64_t v = 0;
        if (!intArg(a, "v", 0, u == loop::PinUse::AnalogIn ? 4095 : 1, v)) {
            return Ack::rejected(AckReason::OutOfRange);
        }
        sampler_.force(idx, static_cast<int32_t>(v));
        return Ack::okValue(static_cast<int32_t>(v));
    }
    return Ack::rejected(AckReason::OutOfRange);  // not a pin this loop reads
}

// {id, t: [[n, p0, p1], ...]}: the built loop id the server tuned, then each node's new params.
// All are checked before any applies; they hold until reboot or the next loop.tune.
Ack LoopRuntime::tune(ArduinoJson::JsonObjectConst a) {
    char id[9];
    hex8(kMeta.id, id);
    const char* want = a["id"] | "";
    const ArduinoJson::JsonArrayConst t = a["t"];
    if (strcmp(want, id) != 0 || t.isNull()) {
        return kInvalid;  // built from another source: tuning it would set the wrong nodes
    }
    for (ArduinoJson::JsonVariantConst e : t) {
        const ArduinoJson::JsonArrayConst x = e;
        if (x.size() != 3U || !x[0].is<int32_t>() || !x[1].is<int32_t>() || !x[2].is<int32_t>()) {
            return kInvalid;
        }
        if (!loop::checkTune(kMeta, x[0].as<int32_t>(), x[1].as<int32_t>(), x[2].as<int32_t>())) {
            return Ack::rejected(AckReason::OutOfRange);
        }
    }
    for (ArduinoJson::JsonVariantConst e : t) {
        loop::tune(c_, kMeta, e[0].as<uint8_t>(), e[1].as<int32_t>(), e[2].as<int32_t>());
    }
    return Ack::ok();
}

bool LoopRuntime::startPins() {
    sampler_.clearWatchers();
    memset(watcher_, -1, sizeof watcher_);
    memset(pinIdx_, -1, sizeof pinIdx_);
    bool ok = true;
    for (uint8_t i = 0; i < kMeta.count; ++i) {
        const loop::Node& nd = kMeta.nodes[i];
        PinMode m = PinMode::Input;
        if (!loop::pinModeOf(nd, m)) {
            continue;
        }
        const uint8_t p = static_cast<uint8_t>(nd.p[0]);
        const bool dout = nd.op == code(Op::Dout);
        const PinState s{true, m, 0, dout, static_cast<uint8_t>(dout ? nd.p[1] : 0)};
        if (device_.setPin(p, s) != Result::Ok) {
            ok = false;  // a bus runs on a loop pin
            continue;
        }
        const int16_t idx = device_.profile().pinIndex(p);
        pinIdx_[i] = static_cast<int8_t>(idx);
        if (nd.op == code(Op::Pwm)) {
            device_.loopOut(p, 0, static_cast<uint32_t>(nd.p[1]));
        } else if (nd.op == code(Op::TEdge)) {
            watcher_[i] = sampler_.watchEdge(static_cast<uint8_t>(idx));
        } else if (nd.op == code(Op::TThresh)) {
            watcher_[i] = sampler_.watchLevel(static_cast<uint8_t>(idx), nd.p[1]);
        }
    }
    return ok;
}

void LoopRuntime::enter() {
    loop::gen::restart(c_);
    loop::start(c_, kMeta);
    sampler_.releaseAll();  // a virtual press does not outlive a restart
    seenOverruns_ = sched_ != nullptr ? sched_->report(taskIdx_).overruns : 0U;
    state_ = State::Run;
    reason_ = nullptr;
    if (!startPins()) {
        fault("assert");
    }
    i2c_.start();
}

void LoopRuntime::task(void* ctx, uint32_t nowMs) {
    IOT_ASSERT(ctx != nullptr);
    static_cast<LoopRuntime*>(ctx)->scan(nowMs);
}

void LoopRuntime::scan(uint32_t nowMs) {
    if (state_ != State::Run) {
        return;
    }
    if (sched_ != nullptr) {
        const uint32_t o = sched_->report(taskIdx_).overruns;
        // ponytail: a window reset (taskman report) drops the count; an overrun right before it is missed
        if (o > seenOverruns_) {
            seenOverruns_ = o;
            fault("budget");
            return;
        }
        seenOverruns_ = o;
    }
    in_.nowMs = nowMs;
    for (uint8_t i = 0; i < kMeta.count; ++i) {
        int32_t v = 0;
        in_.value[i] = (pinIdx_[i] >= 0 && sampler_.level(static_cast<uint8_t>(pinIdx_[i]), v)) ? v : 0;
        in_.fired[i] = watcher_[i] >= 0 ? sampler_.take(watcher_[i]) : 0U;
    }
    i2c_.service(nowMs, in_);  // the bus work: last scan's writes, then due reads into in_
    loop::gen::run(in_, c_);
    const loop::ScanResult& r = c_.out;
    for (uint8_t i = 0; i < r.writeCount; ++i) {
        device_.loopOut(r.writes[i].pin, r.writes[i].v, 0U);
    }
    i2c_.queue(r);
    for (uint8_t i = 0; i < r.eventCount; ++i) {
        const uint8_t node = r.events[i].node;
        push(LoopEvent{LoopEventKind::Emit, node, r.events[i].v, nullptr, loop::nameOf(kMeta, node)}, nowMs, true);
    }
}

void LoopRuntime::fault(const char* r) {
    device_.failSafe();
    state_ = State::Fault;
    reason_ = r;
    push(LoopEvent{LoopEventKind::Fault, 0, 0, r, nullptr}, 0, false);
}

// ponytail: one 1 s window for all loop emits against events.max_rate; per-node limits if one node floods
void LoopRuntime::push(const LoopEvent& e, uint32_t nowMs, bool limited) {
    if (limited) {
        if (static_cast<uint32_t>(nowMs - windowMs_) >= 1000U) {
            windowMs_ = nowMs;
            windowCount_ = 0;
        }
        if (windowCount_ >= static_cast<uint32_t>(device_.config().maxRate)) {
            ++dropped_;
            return;
        }
        ++windowCount_;
    }
    if (count_ == kLoopEventQueue) {
        ++dropped_;
        return;
    }
    queue_[(head_ + count_) % kLoopEventQueue] = e;
    ++count_;
}

bool LoopRuntime::pop(LoopEvent& e) {
    if (count_ == 0U) {
        return false;
    }
    e = queue_[head_];
    head_ = static_cast<uint8_t>((head_ + 1U) % kLoopEventQueue);
    --count_;
    return true;
}

uint8_t LoopRuntime::telemetry(LoopReading* out, uint8_t cap) const {
    IOT_ASSERT(out != nullptr);
    if (state_ != State::Run) {
        return 0;
    }
    uint8_t n = 0;
    for (uint8_t k = 0; k < loop::kMaxEmits && n < cap; ++k) {
        const int16_t node = loop::nth(kMeta, Op::EmitTelem, k);
        if (node < 0) {
            break;
        }
        const uint8_t i = static_cast<uint8_t>(node);
        out[n++] = LoopReading{i, c_.telem[k], loop::nameOf(kMeta, i)};
    }
    return n;
}

}  // namespace iot
