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

}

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
    (void)store;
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
    if (device_.profile().pinCount > kSamplerPins) {
        return Result::Invalid;
    }
    if (kFeatureSampler) {
        const Result si =
            rs.addTask("sample_inputs", kSampleInputsPeriodMs, kSampleInputsBudgetUs, &Sampler::task, &sampler_);
        if (si != Result::Ok) {
            return si;
        }
    }
    if (device_.profile().hasCap(kCapTaskman)) {
        const Result t = s.addTask("taskman", kTaskmanPeriodMs, 0, &Runtime::taskman, this);
        if (t != Result::Ok) {
            return t;
        }
    }
    if (kFeatureTelem) {
        const Result tl = s.addTask("telemetry", kTelemetryPeriodMs, 0, &Runtime::telemetry, this);
        if (tl != Result::Ok) {
            return tl;
        }
    }
#if IOT_FEATURE_LOOP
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
    device_.failSafe();
#if IOT_FEATURE_LOOP
    loop_.boot();
#endif
    lastMs_ = sys_.millis(sys_.ctx);
    begun_ = true;
    return Result::Ok;
}

void Runtime::tickClock() {
    IOT_ASSERT(begun_);
    const uint32_t m = sys_.millis(sys_.ctx);
    uptimeMs_ += static_cast<uint32_t>(m - lastMs_);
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
    seq_ = 0;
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
        sys_.restart(sys_.ctx);
        return;
    }
    const bool up = link_.connected(link_.ctx);
    if (!up && state_ != LinkState::Down) {
        state_ = LinkState::Down;
#if IOT_FEATURE_LOOP
        if (loop_.running()) {
            loop_.unlink();
        } else {
            device_.failSafe();
        }
#else
        device_.failSafe();
#endif
    } else if (up && state_ == LinkState::Down) {
        state_ = sendHello() ? LinkState::AwaitHello : LinkState::Down;
        connects_ += state_ == LinkState::AwaitHello ? 1U : 0U;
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
    sys_.feedWatchdog(sys_.ctx);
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
            break;
    }
}

void Runtime::onHello(const Envelope& e) {
    IOT_ASSERT(e.type == MsgType::Hello);
    IOT_ASSERT(state_ != LinkState::Down);
    if (state_ != LinkState::AwaitHello) {
        return;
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
        state_ = LinkState::Rejected;
        return;
    }
    offsetMs_ = serverTime.as<int64_t>() * 1000 - static_cast<int64_t>(uptimeMs_);
    state_ = LinkState::Ready;
    sendState();
    if (!desired.isNull()) {
        applyDesired(desired.as<ArduinoJson::JsonObjectConst>());
        sendState();
    }
}

void Runtime::applyDesired(ArduinoJson::JsonObjectConst desired) {
    IOT_ASSERT(!desired.isNull());
    IOT_ASSERT(state_ == LinkState::Ready);
    if (device_.applyDesiredI2c(desired["i2c"]) != AckReason::None) {
        ++stats_.desiredRejected;
    }
#if IOT_FEATURE_LOOP
    applyDesiredLoop(desired["loop"]);
#endif
#if IOT_FEATURE_PINS && IOT_FEATURE_LOOP
    const ArduinoJson::JsonVariantConst pinsV = loop_.running() ? ArduinoJson::JsonVariantConst() : desired["pins"];
#elif IOT_FEATURE_PINS
    const ArduinoJson::JsonVariantConst pinsV = desired["pins"];
#else
    const ArduinoJson::JsonVariantConst pinsV = ArduinoJson::JsonVariantConst();
#endif
    const ArduinoJson::JsonVariantConst configV = desired["config"];
    if (!pinsV.isNull() && !pinsV.is<ArduinoJson::JsonArrayConst>()) {
        ++stats_.desiredRejected;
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
        ++stats_.desiredRejected;
    }
    if (c != config.end()) {
        ++stats_.desiredRejected;
    }
}

#if IOT_FEATURE_LOOP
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
        state_ = LinkState::Rejected;
    }
}

void Runtime::onCmd(const Envelope& e) {
    IOT_ASSERT(e.type == MsgType::Cmd);
    IOT_ASSERT(dispatcher_.frozen());
    const uint32_t receivedMs = lastMs_;
    if (state_ != LinkState::Ready) {
        return;
    }
    const Ack a = dispatcher_.dispatch(e, nowSec());
    const OutHeader h = nextHeader();
    size_t n = 0;
    const Result r = codec_.encodeAck(h, e.id, a, out_, cap_, n);
    if (send(r, n)) {
        clatSumMs_ += sys_.millis(sys_.ctx) - receivedMs;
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
        st.nearMisses = s.nearMisses() + (rs != nullptr ? rs->nearMisses() : 0U);
        // ponytail: asr is 1 for the boot after an assertion restart, because assertFailed restarts at once.
        st.asserts = info_.reset == ResetReason::Assert ? 1U : 0U;
        const OutHeader h = nextHeader();
        size_t n = 0;
        const Result r = encodeStats(h, s, st, c.groups, out_, cap_, n);
        (void)send(r, n);
    }
    const uint32_t nowUs = sys_.micros(sys_.ctx);
    s.resetWindow(nowUs);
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
        sampler_.clearQueue();
        return;
    }
    InputEvent e{};
    for (uint8_t i = 0; i < kEventQueue && sampler_.peek(e); ++i) {
        size_t n = 0;
        const Result r = encodeEvent(nextHeader(), e, out_, cap_, n);
        const bool sent = send(r, n);
        if (!sent && r == Result::Ok) {
            break;
        }
        (void)sampler_.pop(e);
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
            break;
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
        return;
    }
    const BoardProfile& b = device_.profile();
    IOT_ASSERT(b.pinCount <= kMaxPins);
    TelemReading r[kMaxPins] = {};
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
        (void)send(e, len);
    }
#if IOT_FEATURE_LOOP
    LoopReading lr[loop::kMaxEmits] = {};
    const uint8_t m = loop_.telemetry(lr, loop::kMaxEmits);
    if (m > 0U) {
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
    const bool ran = device_.runDueJob(nowMs, unixMs, sys_.micros, sys_.ctx, s);
    if (state_ != LinkState::Ready) {
        batch_.clear();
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
    return rt.send(r, len) || r != Result::Ok;
}
#endif

}
