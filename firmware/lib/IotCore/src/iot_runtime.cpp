#include "iot_runtime.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_ulid.h"

namespace iot {
namespace {

constexpr uint64_t kUlidMaxMs = (uint64_t{1} << 48) - 1U;
constexpr int64_t kMaxServerTime = static_cast<int64_t>(kUlidMaxMs / 1000U);

bool halOk(const SysHal& s, const Link& l) {
    return s.millis != nullptr && s.feedWatchdog != nullptr && s.restart != nullptr && s.randomBytes != nullptr &&
           s.micros != nullptr && s.memory != nullptr && l.connected != nullptr && l.send != nullptr &&
           (s.lock == nullptr) == (s.unlock == nullptr);
}

// Holds the device-state lock for one scope. Null hooks: a single-task board.
class Held {
public:
    explicit Held(const SysHal& s) : s_(s) {
        if (s_.lock != nullptr) {
            s_.lock(s_.ctx);
        }
    }
    ~Held() {
        if (s_.unlock != nullptr) {
            s_.unlock(s_.ctx);
        }
    }
    Held(const Held&) = delete;
    Held& operator=(const Held&) = delete;

private:
    const SysHal& s_;
};

size_t envelopeCap(const Device& d) {
    const size_t limit = static_cast<size_t>(d.profile().maxEnvelope);
    return limit < kMaxEnvelopeBytes ? limit : kMaxEnvelopeBytes;
}

}  // namespace

Runtime::Runtime(Device& device, const SysHal& sys, const Link& link, const HelloInfo& info, const LoopStore& store)
    : device_(device), sampler_(device),
#if IOT_FEATURE_LOOP
      loop_(device, sampler_, store),
#endif
      sys_(sys), link_(link), info_(info), out_{}, cap_(envelopeCap(device)), id_{}, helloId_{}
#if IOT_FEATURE_I2C
      , batch_(envelopeCap(device))
#endif
{
#if !IOT_FEATURE_LOOP
    (void)store;  // a build without the loop keeps the constructor, so main.cpp does not change
#endif
    IOT_ASSERT(halOk(sys, link));
    IOT_ASSERT(info.fw != nullptr);
}

// NOLINTNEXTLINE(readability-function-size): start-up steps in order; splitting hides the sequence
Result Runtime::begin() {
    IOT_ASSERT(!begun_);
    IOT_ASSERT(halOk(sys_, link_));
    if (begun_) {
        return Result::Frozen;
    }
    if (!halOk(sys_, link_)) {
        return Result::Invalid;
    }
    const Result r = device_.registerCommands(dispatcher_);
    if (r != Result::Ok) {
        return r;
    }
#if IOT_FEATURE_LOOP
    const Result lr = loop_.registerCommands(dispatcher_);
    if (lr != Result::Ok) {
        return lr;
    }
#endif
    dispatcher_.freeze();
    Scheduler& s = device_.scheduler();
    Scheduler& rs = device_.rtScheduler();
    if (device_.profile().pinCount > kSamplerPins) {  // the build's IOT_SAMPLER_PINS is too small for this profile
        return Result::Invalid;
    }
    if (kFeatureSampler) {
        // The task only reads pins; loop() sends the events, so the budget never covers a network call.
        const Result si =
            rs.addTask("sample_inputs", kSampleInputsPeriodMs, kSampleInputsBudgetUs, &Sampler::task, &sampler_);
        if (si != Result::Ok) {
            return si;
        }
    }
    if (device_.profile().hasCap(kCapTaskman)) {
        // Budget 0: the report goes out through Link::send, which blocks on the network (10b).
        const Result t = s.addTask("taskman", kTaskmanPeriodMs, 0, &Runtime::taskman, this);
        if (t != Result::Ok) {
            return t;
        }
    }
    if (kFeatureTelem) {
        // Budget 0: telem goes out through Link::send, like the taskman report.
        const Result tl = s.addTask("telemetry", kTelemetryPeriodMs, 0, &Runtime::telemetry, this);
        if (tl != Result::Ok) {
            return tl;
        }
    }
#if IOT_FEATURE_LOOP
    // Registered after telemetry. Stats rows follow registration order; on ESP32 loop runs on the real-time scheduler.
    if (device_.profile().hasCap(kCapLoop)) {
        const uint8_t loopIdx = rs.size();
        const Result lp = rs.addTask("loop", kLoopPeriodMs, kLoopBudgetUs, LoopRuntime::task, &loop_);
        if (lp != Result::Ok) {
            return lp;
        }
        loop_.setTaskIndex(rs, loopIdx);
    }
#endif
#if IOT_FEATURE_I2C
    if (device_.profile().hasCap(kCapI2c)) {
        // Period 0: due every loop; each job keeps its own every. Budget 0: a batch goes out through Link::send.
        const Result ij = s.addTask("i2c_jobs", 0, 0, &Runtime::i2cJobs, this);
        if (ij != Result::Ok) {
            return ij;
        }
    }
#endif
    s.setClock(sys_.micros, sys_.ctx, sys_.watchdogMs);
    s.freeze();
    if (device_.hasRtScheduler()) {
        rs.setClock(sys_.micros, sys_.ctx, sys_.watchdogMs);
        rs.freeze();
    }
    device_.failSafe();  // protocol §6.1: nothing desired is driven before a server hello
#if IOT_FEATURE_LOOP
    loop_.boot();        // The stored loop runs before the network
#endif
    lastMs_ = sys_.millis(sys_.ctx);
    begun_ = true;
    return Result::Ok;
}

void Runtime::tickClock() {
    IOT_ASSERT(begun_);
    const uint32_t m = sys_.millis(sys_.ctx);
    uptimeMs_ += static_cast<uint32_t>(m - lastMs_);  // rollover-safe (protocol §6.3)
    lastMs_ = m;
    IOT_ASSERT(uptimeMs_ < kUlidMaxMs);
}

OutHeader Runtime::nextHeader() {
    uint8_t rnd[10] = {};
    sys_.randomBytes(sys_.ctx, rnd, sizeof rnd);
    const int64_t ms = static_cast<int64_t>(uptimeMs_) + offsetMs_;
    uint64_t u = ms < 0 ? 0U : static_cast<uint64_t>(ms);
    u = u > kUlidMaxMs ? kUlidMaxMs : u;
    ulid::encode(u, rnd, id_);
    ++seq_;
    IOT_ASSERT(ulid::isValid(id_, kIdLen));
    IOT_ASSERT(seq_ != 0U);
    return OutHeader{id_, nowSec(), seq_};
}

bool Runtime::send(Result r, size_t n) {
    IOT_ASSERT(n <= cap_);
    IOT_ASSERT(r == Result::Ok || r == Result::NoSpace);
    // Never hold the lock across network I/O. Only the network side uses out_, and
    // a peeked input event stays at the queue's front while the real-time task pushes behind it.
    if (r != Result::Ok || n > cap_) {
        ++stats_.sendFailures;
        return false;
    }
    if (sys_.unlock != nullptr) {
        sys_.unlock(sys_.ctx);
    }
    const bool ok = link_.send(link_.ctx, out_, n);
    if (sys_.lock != nullptr) {
        sys_.lock(sys_.ctx);
    }
    if (!ok) {
        ++stats_.sendFailures;
        return false;
    }
    return true;
}

bool Runtime::sendHello() {
    seq_ = 0;  // seq starts at 1 on each connection (protocol §2)
    const OutHeader h = nextHeader();
    memcpy(helloId_, id_, sizeof helloId_);
    const int64_t upSecs = static_cast<int64_t>(uptimeMs_ / 1000U);
    const uint32_t upSec = upSecs > UINT32_MAX ? UINT32_MAX : static_cast<uint32_t>(upSecs);
#if IOT_FEATURE_LOOP
    const LoopHello lh = loop_.hello();
    const LoopHello* lp = device_.profile().hasCap(kCapLoop) ? &lh : nullptr;
#else
    const LoopHello* lp = nullptr;
#endif
    size_t n = 0;
    const Result r = encodeHello(h, device_.profile(), info_, upSec, out_, cap_, n, lp);
    return send(r, n);
}

void Runtime::sendState() {
    IOT_ASSERT(state_ == LinkState::Ready);
    const OutHeader h = nextHeader();
    size_t n = 0;
    const Result r = encodeState(h, device_, out_, cap_, n);
    send(r, n);
}

void Runtime::loop() {
    const Held held(sys_);
    IOT_ASSERT(begun_);
    if (!begun_) {
        return;
    }
    tickClock();
    sys_.feedWatchdog(sys_.ctx);
    if (device_.rebootRequested()) {
        sys_.restart(sys_.ctx);  // the reboot ack went out in receive()
        return;
    }
    const bool up = link_.connected(link_.ctx);
    if (!up && state_ != LinkState::Down) {
        state_ = LinkState::Down;
#if IOT_FEATURE_LOOP
        if (loop_.running()) {
            loop_.unlink();  // a running loop keeps its outputs
        } else {
            device_.failSafe();  // protocol §6.1: fail-safe until the next server hello
        }
#else
        device_.failSafe();  // protocol §6.1: fail-safe until the next server hello
#endif
    } else if (up && state_ == LinkState::Down) {
        state_ = sendHello() ? LinkState::AwaitHello : LinkState::Down;
        connects_ += state_ == LinkState::AwaitHello ? 1U : 0U;  // net.rc = connects_ - 1
    }
    device_.scheduler().tick(lastMs_);
    sendEvents();
#if IOT_FEATURE_LOOP
    sendLoopEvents();
#endif
}

void Runtime::rtTick() {
    IOT_ASSERT(begun_);
    if (!begun_ || !device_.hasRtScheduler()) {
        return;
    }
    {
        const Held held(sys_);
        (void)device_.rtScheduler().tick(sys_.millis(sys_.ctx));
    }
    sys_.feedWatchdog(sys_.ctx);  // the calling task's watchdog entry, outside the lock
}

void Runtime::receive(const char* data, size_t len) {
    const Held held(sys_);
    IOT_ASSERT(begun_);
    IOT_ASSERT(data != nullptr || len == 0U);
    if (!begun_ || data == nullptr || state_ == LinkState::Down || state_ == LinkState::Rejected) {
        return;
    }
    tickClock();
    Envelope e{};
    if (codec_.decode(data, len, e) != DecodeStatus::Ok || e.version != kProtoVersion) {
        ++stats_.badInput;
        return;
    }
    switch (e.type) {
        case MsgType::Hello:
            onHello(e);
            break;
        case MsgType::Ack:
            onAck(e);
            break;
        case MsgType::Cmd:
            onCmd(e);
            break;
        default:
            break;  // other types from the server are ignored (protocol §6.5)
    }
}

void Runtime::onHello(const Envelope& e) {
    IOT_ASSERT(e.type == MsgType::Hello);
    IOT_ASSERT(state_ != LinkState::Down);
    if (state_ != LinkState::AwaitHello) {
        return;  // a repeated server hello on the same connection changes nothing
    }
    const ArduinoJson::JsonVariantConst serverTime = e.body["time"];
    const ArduinoJson::JsonVariantConst desired = e.body["desired"];
    const ArduinoJson::JsonVariantConst proto = e.body["proto"];
    if (!serverTime.is<int64_t>() || serverTime.as<int64_t>() < 0 || serverTime.as<int64_t>() > kMaxServerTime ||
        (!desired.isNull() && !desired.is<ArduinoJson::JsonObjectConst>()) || !proto.is<int32_t>()) {
        ++stats_.badInput;
        return;
    }
    if (proto.as<int32_t>() != kProtoVersion) {
        state_ = LinkState::Rejected;  // the server picked a version this firmware does not speak
        return;
    }
    offsetMs_ = serverTime.as<int64_t>() * 1000 - static_cast<int64_t>(uptimeMs_);
    state_ = LinkState::Ready;
    sendState();  // protocol §6.1: state first, then desired; e.body stays valid (no Codec use)
    if (!desired.isNull()) {
        applyDesired(desired.as<ArduinoJson::JsonObjectConst>());
        sendState();  // the state again: it reports what desired applied, the pin levels included
    }
}

void Runtime::applyDesired(ArduinoJson::JsonObjectConst desired) {
    IOT_ASSERT(!desired.isNull());
    IOT_ASSERT(state_ == LinkState::Ready);
    // The bus first: it takes SDA and SCL, so a desired pin on either is then refused reserved_pin.
    if (device_.applyDesiredI2c(desired["i2c"]) != AckReason::None) {
        ++stats_.desiredRejected;
    }
#if IOT_FEATURE_LOOP
    applyDesiredLoop(desired["loop"]);
#endif
    // While the loop runs it owns the pins: desired.pins is not applied. Pins compiled out: ignored too.
#if IOT_FEATURE_PINS && IOT_FEATURE_LOOP
    const ArduinoJson::JsonVariantConst pinsV = loop_.running() ? ArduinoJson::JsonVariantConst() : desired["pins"];
#elif IOT_FEATURE_PINS
    const ArduinoJson::JsonVariantConst pinsV = desired["pins"];
#else
    const ArduinoJson::JsonVariantConst pinsV = ArduinoJson::JsonVariantConst();
#endif
    const ArduinoJson::JsonVariantConst configV = desired["config"];
    if (!pinsV.isNull() && !pinsV.is<ArduinoJson::JsonArrayConst>()) {
        ++stats_.desiredRejected;  // a part of the wrong type applies nothing
    }
    if (!configV.isNull() && !configV.is<ArduinoJson::JsonObjectConst>()) {
        ++stats_.desiredRejected;
    }
    const ArduinoJson::JsonArrayConst pins = pinsV.as<ArduinoJson::JsonArrayConst>();
    auto p = pins.begin();
    for (uint8_t i = 0; i < kMaxPins && p != pins.end(); ++i, ++p) {
        const ArduinoJson::JsonVariantConst entry = *p;
        if (!entry.is<ArduinoJson::JsonObjectConst>() ||
            device_.applyDesiredPin(entry.as<ArduinoJson::JsonObjectConst>()).status != AckStatus::Ok) {
            ++stats_.desiredRejected;
        }
    }
    const ArduinoJson::JsonObjectConst config = configV.as<ArduinoJson::JsonObjectConst>();
    auto c = config.begin();
    for (uint8_t i = 0; i < kMaxDesiredConfig && c != config.end(); ++i, ++c) {
        if (device_.setConfig((*c).key(), (*c).value()).status != AckStatus::Ok) {
            ++stats_.desiredRejected;
        }
    }
    if (p != pins.end()) {
        ++stats_.desiredRejected;  // entries past the bound are not applied
    }
    if (c != config.end()) {
        ++stats_.desiredRejected;
    }
}

#if IOT_FEATURE_LOOP
// desired.loop: run first, then tune, then params by index. A stopped loop that starts
// begins at the compiled defaults, so the rest follow run; a tune can move a PARAM's range.
void Runtime::applyDesiredLoop(ArduinoJson::JsonVariantConst v) {
    if (v.isNull()) {
        return;
    }
    const ArduinoJson::JsonVariantConst run = v["run"];
    const ArduinoJson::JsonVariantConst params = v["params"];
    if (!v.is<ArduinoJson::JsonObjectConst>() || !run.is<bool>() ||
        (!params.isNull() && !params.is<ArduinoJson::JsonArrayConst>())) {
        ++stats_.desiredRejected;
        return;
    }
    if (!loop_.setDesired(run.as<bool>())) {
        ++stats_.desiredRejected;
    }
    const ArduinoJson::JsonVariantConst tune = v["tune"];
    if (!tune.isNull() && loop_.tune(tune.as<ArduinoJson::JsonObjectConst>()).status != AckStatus::Ok) {
        ++stats_.desiredRejected;
    }
    const ArduinoJson::JsonArrayConst ps = params.as<ArduinoJson::JsonArrayConst>();
    auto p = ps.begin();
    for (uint8_t i = 0; i < loop::kMaxParams && p != ps.end(); ++i, ++p) {
        if (!(*p).is<int32_t>() || loop_.setParam(i, (*p).as<int32_t>()) != loop::Reason::Ok) {
            ++stats_.desiredRejected;
        }
    }
    if (p != ps.end()) {
        ++stats_.desiredRejected;
    }
}
#endif

void Runtime::onAck(const Envelope& e) {
    IOT_ASSERT(e.type == MsgType::Ack);
    IOT_ASSERT(state_ != LinkState::Down);
    const bool versionRejected = e.body["ref"] == static_cast<const char*>(helloId_) &&
                                 e.body["s"] == toString(AckStatus::Rejected) &&
                                 e.body["r"] == toString(AckReason::UnsupportedVersion);
    if (state_ == LinkState::AwaitHello && versionRejected) {
        state_ = LinkState::Rejected;  // protocol §3.2: the server closes the link next
    }
}

void Runtime::onCmd(const Envelope& e) {
    IOT_ASSERT(e.type == MsgType::Cmd);
    IOT_ASSERT(dispatcher_.frozen());
    const uint32_t receivedMs = lastMs_;  // receive() ran tickClock when the envelope arrived
    if (state_ != LinkState::Ready) {
        return;  // protocol §3.1: nothing but hello before the server hello; the server retries
    }
    const Ack a = dispatcher_.dispatch(e, nowSec());
    const OutHeader h = nextHeader();
    size_t n = 0;
    const Result r = codec_.encodeAck(h, e.id, a, out_, cap_, n);
    if (send(r, n)) {
        clatSumMs_ += sys_.millis(sys_.ctx) - receivedMs;  // net.clat: received, executed, acked
        ++clatN_;
    }
}

void Runtime::taskman(void* ctx, uint32_t) {
    IOT_ASSERT(ctx != nullptr);
    static_cast<Runtime*>(ctx)->sendStats();
}

void Runtime::sendStats() {
    IOT_ASSERT(begun_);
    Scheduler& s = device_.scheduler();
    Scheduler* rs = device_.hasRtScheduler() ? &device_.rtScheduler() : nullptr;
    const DeviceConfig& c = device_.config();
    if (state_ == LinkState::Ready && c.taskmanEnabled) {
        StatsInfo st{};
        st.rt = rs;
        st.loop = s.loopReport(sys_.micros(sys_.ctx));
        sys_.memory(sys_.ctx, st.mem);
        st.clatMs = clatN_ == 0U ? 0U : clatSumMs_ / clatN_;
        st.reconnects = connects_ > 0U ? connects_ - 1U : 0U;
        st.rssi = sys_.rssi(sys_.ctx);
        st.upSec = static_cast<uint32_t>(uptimeMs_ / 1000U);
        st.reset = info_.reset;
        st.nearMisses = s.nearMisses() + (rs != nullptr ? rs->nearMisses() : 0U);  // wdn covers both tasks
        // ponytail: asr is 1 for the boot after an assertion restart, because assertFailed restarts at once.
        // Persist a counter beside the restart flag if the dashboard needs a lifetime total.
        st.asserts = info_.reset == ResetReason::Assert ? 1U : 0U;
        const OutHeader h = nextHeader();
        size_t n = 0;
        const Result r = encodeStats(h, s, st, c.groups, out_, cap_, n);
        (void)send(r, n);  // a failure counts in stats_.sendFailures
    }
    const uint32_t nowUs = sys_.micros(sys_.ctx);
    s.resetWindow(nowUs);  // sent or not: a window never spans an outage
    if (rs != nullptr) {
        rs->resetWindow(nowUs);
    }
    clatSumMs_ = 0;
    clatN_ = 0;
}

void Runtime::sendEvents() {
    IOT_ASSERT(begun_);
    IOT_ASSERT(cap_ <= kMaxEnvelopeBytes);
    if (state_ != LinkState::Ready) {
        sampler_.clearQueue();  // state after the next server hello carries the levels
        return;
    }
    InputEvent e{};
    for (uint8_t i = 0; i < kEventQueue && sampler_.peek(e); ++i) {
        size_t n = 0;
        const Result r = encodeEvent(nextHeader(), e, out_, cap_, n);
        const bool sent = send(r, n);  // a failure is counted in sendFailures
        if (!sent && r == Result::Ok) {
            break;  // the link refused it: it stays queued, and the rest wait for the next pass
        }
        (void)sampler_.pop(e);  // sent, or it can never be encoded: either way it leaves the queue
    }
}

#if IOT_FEATURE_LOOP
void Runtime::sendLoopEvents() {
    IOT_ASSERT(begun_);
    if (state_ != LinkState::Ready) {
        return;  // ponytail: offline emits keep the 8 oldest; clear on reconnect if stale events confuse the UI
    }
    LoopEvent e{};
    for (uint8_t i = 0; i < kLoopEventQueue && loop_.pop(e); ++i) {
        size_t n = 0;
        const Result r = encodeLoopEvent(nextHeader(), e, out_, cap_, n);
        if (!send(r, n)) {
            break;  // counted in sendFailures; the event is lost
        }
    }
}
#endif

void Runtime::telemetry(void* ctx, uint32_t) {
    IOT_ASSERT(ctx != nullptr);
    static_cast<Runtime*>(ctx)->sendTelem();
}

void Runtime::sendTelem() {
    IOT_ASSERT(begun_);
    if (state_ != LinkState::Ready) {
        return;  // a reading is a sample, not a change: nothing to catch up after the hello
    }
    const BoardProfile& b = device_.profile();
    IOT_ASSERT(b.pinCount <= kMaxPins);
    TelemReading r[kMaxPins] = {};  // 384 bytes
    uint8_t n = 0;
    for (uint8_t i = 0; i < b.pinCount && i < kMaxPins; ++i) {
        int32_t raw = 0;
        PinMode mode = PinMode::Input;
        if (device_.sampleInput(i, raw, mode) && mode == PinMode::Adc) {
            r[n] = TelemReading{b.pins[i].p, raw};
            ++n;
        }
    }
    if (n > 0U) {
        size_t len = 0;
        const Result e = encodeTelem(nextHeader(), r, n, out_, cap_, len);
        (void)send(e, len);  // a failure counts in stats_.sendFailures
    }
#if IOT_FEATURE_LOOP
    // The loop's EMIT_TELEM values: a second telem envelope, since LoopReading is not a TelemReading.
    LoopReading lr[loop::kMaxEmits] = {};
    const uint8_t m = loop_.telemetry(lr, loop::kMaxEmits);
    if (m > 0U) {  // encodeTelem needs n >= 1
        size_t len = 0;
        const Result e = encodeTelem(nextHeader(), lr, m, out_, cap_, len);
        (void)send(e, len);
    }
#endif
}

#if IOT_FEATURE_I2C
void Runtime::i2cJobs(void* ctx, uint32_t nowMs) {
    IOT_ASSERT(ctx != nullptr);
    static_cast<Runtime*>(ctx)->runI2cJobs(nowMs);
}

void Runtime::runI2cJobs(uint32_t nowMs) {
    IOT_ASSERT(begun_);
    const int64_t unixMs = static_cast<int64_t>(uptimeMs_) + offsetMs_;
    I2cSample s{};
    // One job per loop, so one loop never holds several jobs' waits (at most kI2cMaxJobWait ms each).
    const bool ran = device_.runDueJob(nowMs, unixMs, sys_.micros, sys_.ctx, s);
    if (state_ != LinkState::Ready) {
        batch_.clear();  // a sample is a reading, not a change: nothing to catch up after the hello
        return;
    }
    if (ran) {
        batch_.add(s, &Runtime::flushI2c, this);
    }
    batch_.flushIfOld(unixMs, &Runtime::flushI2c, this);
}

bool Runtime::flushI2c(void* ctx, const I2cSample* s, uint8_t n) {
    IOT_ASSERT(ctx != nullptr);
    Runtime& rt = *static_cast<Runtime*>(ctx);
    size_t len = 0;
    const Result r = encodeI2c(rt.nextHeader(), s, n, rt.out_, rt.cap_, len);
    // A send failure keeps the samples for the next try; a batch that never encodes is dropped.
    return rt.send(r, len) || r != Result::Ok;
}
#endif

}  // namespace iot
