#include "iot_device.h"

#include <cstring>
#include <string.h>

#include "iot_assert.h"
#include "iot_loop_rt.h"

namespace iot {

namespace {

// Integer argument k: absent or null → has = false. False when present but not an integer.
bool optInt(ArduinoJson::JsonObjectConst a, const char* k, bool& has, int64_t& out) {
    IOT_ASSERT(k != nullptr);
    const ArduinoJson::JsonVariantConst v = a[k];
    has = !v.isNull();
    if (has && v.is<int64_t>()) {
        out = v.as<int64_t>();
    }
    return !has || v.is<int64_t>();
}

constexpr Ack kInvalid = Ack::rejected(AckReason::Invalid);
constexpr Ack kUnsupported = Ack::rejected(AckReason::Unsupported);
constexpr Ack kLoopOwned = Ack::rejected(AckReason::Busy);  // the running loop owns the pins

bool isInput(const PinState& s) { return s.used && s.mode != PinMode::Output && s.mode != PinMode::Pwm; }

// Keys compare by length and bytes: a JSON string may hold a NUL that strcmp would stop at.
bool keyIs(ArduinoJson::JsonString k, const char* lit) {
    const size_t n = strlen(lit);
    return k.size() == n && memcmp(k.c_str(), lit, n) == 0;
}
bool keyStarts(ArduinoJson::JsonString k, const char* lit) {
    const size_t n = strlen(lit);
    return k.size() >= n && memcmp(k.c_str(), lit, n) == 0;
}

// commands.go inRange: an integer in [lo, hi] is stored in field and echoed.
Ack setInt(ArduinoJson::JsonVariantConst v, int64_t lo, int64_t hi, int32_t& field) {
    IOT_ASSERT(lo <= hi && hi <= INT32_MAX);
    if (!v.is<int64_t>()) {
        return kInvalid;
    }
    const int64_t n = v.as<int64_t>();
    if (n < lo || n > hi) {
        return Ack::rejected(AckReason::OutOfRange);
    }
    field = static_cast<int32_t>(n);
    return Ack::okValue(field);
}

// Index into kMetricGroups, or -1.
int8_t groupIndex(ArduinoJson::JsonVariantConst e) {
    if (!e.is<const char*>()) {
        return -1;
    }
    const ArduinoJson::JsonString s = e.as<ArduinoJson::JsonString>();
    for (uint8_t g = 0; g < kMetricGroupCount; ++g) {
        if (keyIs(s, kMetricGroups[g])) {
            return static_cast<int8_t>(g);
        }
    }
    return -1;
}

// strconv.Atoi on the adc.threshold suffix: optional sign, one or more digits.
// -1 when it is not a number or is negative; past 255 it stays at 256 (no such pin, as in Go).
int64_t pinNumber(const char* s, size_t len) {
    IOT_ASSERT(s != nullptr);
    const bool neg = len > 0U && s[0] == '-';
    size_t i = (len > 0U && (neg || s[0] == '+')) ? 1U : 0U;
    if (i == len) {
        return -1;
    }
    int64_t n = 0;
    for (; i < len && i < kMaxEnvelopeBytes; ++i) {
        if (s[i] < '0' || s[i] > '9') {
            return -1;
        }
        n = n * 10 + (s[i] - '0');
        n = n > 255 ? 256 : n;
    }
    return (neg && n != 0) ? -1 : n;
}

// String argument k: absent or null leaves out empty (Go's zero value). False when present but not a string.
bool optStr(ArduinoJson::JsonObjectConst a, const char* k, ArduinoJson::JsonString& out) {
    const ArduinoJson::JsonVariantConst v = a[k];
    if (v.is<const char*>()) {
        out = v.as<ArduinoJson::JsonString>();
    }
    return v.isNull() || v.is<const char*>();
}

// CommandFn for a Device member: ctx is the Device.
template <Ack (Device::*M)(ArduinoJson::JsonObjectConst)>
Ack call(ArduinoJson::JsonObjectConst a, void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return (static_cast<Device*>(ctx)->*M)(a);
}

Ack ping(ArduinoJson::JsonObjectConst, void*) {
    return Ack::ok();
}

struct Command {
    const char* name;
    CommandFn fn;
};

// Entries for a feature the build left out are not compiled, so their handlers are not linked;
// the dispatcher acks an unregistered name unsupported.
constexpr Command kCommands[] = {
#if IOT_FEATURE_PINS
    {"pin.mode", call<&Device::pinMode>},     {"pin.write", call<&Device::pinWrite>},
    {"pin.read", call<&Device::pinRead>},     {"pwm.set", call<&Device::pwmSet>},
#endif
    {"config.set", call<&Device::configSet>}, {"ota.start", call<&Device::otaStart>},
    {"reboot", call<&Device::reboot>},        {"ping", ping},
#if IOT_FEATURE_I2C
    {"i2c.scan", call<&Device::i2cScan>},     {"i2c.xfer", call<&Device::i2cXfer>},
#endif
};
static_assert(sizeof kCommands / sizeof kCommands[0] <= kMaxCommands, "dispatcher table too small");

void copyStr(ArduinoJson::JsonString s, char* out, size_t cap) {
    IOT_ASSERT(out != nullptr); IOT_ASSERT(s.size() < cap);
    std::memcpy(out, s.c_str(), s.size());
    out[s.size()] = '\0';
}

bool isSha256(ArduinoJson::JsonString s) {
    if (s.size() != 64U) {
        return false;
    }
    for (size_t i = 0; i < 64U; ++i) {
        const char c = s.c_str()[i];
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))) {
            return false;
        }
    }
    return true;
}

}  // namespace

Device::Device(const BoardProfile& profile, const PinHal& hal, const I2cHal& i2c, Scheduler* rt)
    : profile_(profile), hal_(hal), i2c_(i2c), hasI2c_(i2c.begin != nullptr), tasks_(profile), rt_(rt) {
    IOT_ASSERT(hal.setMode != nullptr && hal.write != nullptr && hal.read != nullptr && hal.pwm != nullptr);
    IOT_ASSERT(!hasI2c_ || (i2c.end != nullptr && i2c.probe != nullptr && i2c.write != nullptr && i2c.read != nullptr));
    IOT_ASSERT(profile.pinCount <= kMaxPins);
    for (uint8_t i = 0; i < kMaxPins; ++i) {
        config_.adcThreshold[i] = -1;
    }
}

AckReason Device::usablePin(bool has, int64_t p, int16_t& idx) const {
    idx = has ? profile_.pinIndex(p) : static_cast<int16_t>(-1);
    if (idx < 0) {
        return AckReason::Invalid;
    }
    IOT_ASSERT(idx < profile_.pinCount);
    return (profile_.pins[idx].reserved || onBus(p)) ? AckReason::ReservedPin : AckReason::None;
}

void Device::apply(int16_t idx, const PinState& s) {
    IOT_ASSERT(idx >= 0 && idx < profile_.pinCount);
    const uint8_t p = profile_.pins[idx].p;
    pins_[idx] = s;
    if (s.mode == PinMode::Output) {
        // Write before setMode: the HAL drives a new output to its last written level, which would glitch it.
        hal_.write(hal_.ctx, p, static_cast<uint8_t>(s.value != 0 ? 1 : 0));
        hal_.setMode(hal_.ctx, p, s.mode);
        return;
    }
    hal_.setMode(hal_.ctx, p, s.mode);
    if (s.mode == PinMode::Pwm) {
        hal_.pwm(hal_.ctx, p, static_cast<uint16_t>(s.value), 0U);
    }
}

bool Device::loopRunning() const { return loopOwner_ != nullptr && loopOwner_->running(); }

Ack Device::pinMode(ArduinoJson::JsonObjectConst a) {
    if (loopRunning()) {
        return kLoopOwned;
    }
    bool hasP = false;
    bool hasFs = false;
    int64_t p = 0;
    int64_t fs = 0;
    const ArduinoJson::JsonVariantConst m = a["m"];
    if (!optInt(a, "p", hasP, p) || !optInt(a, "fs", hasFs, fs) || (!m.isNull() && !m.is<const char*>())) {
        return kInvalid;
    }
    int16_t i = -1;
    const AckReason r = usablePin(hasP, p, i);
    if (r != AckReason::None) {
        return Ack::rejected(r);
    }
    if (m.isNull()) {
        return kInvalid;
    }
    IOT_ASSERT(m.is<const char*>());
    PinMode mode = PinMode::Input;
    if (!parsePinMode(m.as<const char*>(), mode)) {
        return kInvalid;
    }
    const PinInfo& info = profile_.pins[i];
    const bool drives = mode == PinMode::Output || mode == PinMode::Pwm;
    if (info.inputOnly && drives) {
        return Ack::rejected(AckReason::InputOnly);
    }
    if ((info.modes & modeBit(mode)) == 0) {
        return Ack::rejected(AckReason::Unsupported);
    }
    if (hasFs && (mode != PinMode::Output || (fs != 0 && fs != 1))) {
        return kInvalid;
    }
    const bool out = mode == PinMode::Output;
    const uint8_t level = static_cast<uint8_t>(out && fs == 1 ? 1 : 0);
    apply(i, PinState{true, mode, level, out, level});
    int32_t raw = 0;
    PinMode sampled = PinMode::Input;
    if (sampleInput(static_cast<uint8_t>(i), raw, sampled)) {
        storeInput(static_cast<uint8_t>(i), raw);  // an input starts at the level it reads now, not 0
    }
    return Ack::ok();
}

Ack Device::pinWrite(ArduinoJson::JsonObjectConst a) {
    if (loopRunning()) {
        return kLoopOwned;
    }
    bool hasP = false;
    bool hasV = false;
    int64_t p = 0;
    int64_t v = 0;
    if (!optInt(a, "p", hasP, p) || !optInt(a, "v", hasV, v)) {
        return kInvalid;
    }
    int16_t i = -1;
    const AckReason r = usablePin(hasP, p, i);
    if (r != AckReason::None) {
        return Ack::rejected(r);
    }
    if (profile_.pins[i].inputOnly) {
        return Ack::rejected(AckReason::InputOnly);
    }
    PinState& s = pins_[i];
    if (!hasV || (v != 0 && v != 1) || !s.used || s.mode != PinMode::Output) {
        return kInvalid;
    }
    s.value = static_cast<int32_t>(v);
    hal_.write(hal_.ctx, profile_.pins[i].p, static_cast<uint8_t>(v));
    return Ack::okValue(s.value);
}

Ack Device::pinRead(ArduinoJson::JsonObjectConst a) {
    bool hasP = false;
    int64_t p = 0;
    if (!optInt(a, "p", hasP, p)) {
        return kInvalid;
    }
    int16_t i = -1;
    const AckReason r = usablePin(hasP, p, i);
    if (r != AckReason::None) {
        return Ack::rejected(r);
    }
    PinState& s = pins_[i];
    if (!s.used) {
        return kInvalid;
    }
    if (s.mode != PinMode::Output && s.mode != PinMode::Pwm) {
        s.value = hal_.read(hal_.ctx, profile_.pins[i].p, s.mode);
    }
    return Ack::okValue(s.value);
}

Ack Device::pwmSet(ArduinoJson::JsonObjectConst a) {
    if (loopRunning()) {
        return kLoopOwned;
    }
    IOT_ASSERT(profile_.pinCount <= kMaxPins);
    return pwmWith(a, "duty");
}

Ack Device::pwmWith(ArduinoJson::JsonObjectConst a, const char* dutyKey) {
    bool hasP = false;
    bool hasDuty = false;
    bool hasFreq = false;
    int64_t p = 0;
    int64_t duty = 0;
    int64_t freq = 0;
    if (!optInt(a, "p", hasP, p) || !optInt(a, dutyKey, hasDuty, duty) || !optInt(a, "freq", hasFreq, freq)) {
        return kInvalid;
    }
    int16_t i = -1;
    const AckReason r = usablePin(hasP, p, i);
    if (r != AckReason::None) {
        return Ack::rejected(r);
    }
    PinState& s = pins_[i];
    if (!s.used || s.mode != PinMode::Pwm || !hasDuty) {
        return kInvalid;
    }
    if (duty < 0 || duty > 1000 || (hasFreq && (freq < profile_.pwmFreqMin || freq > profile_.pwmFreqMax))) {
        return Ack::rejected(AckReason::OutOfRange);
    }
    s.value = static_cast<int32_t>(duty);
    hal_.pwm(hal_.ctx, profile_.pins[i].p, static_cast<uint16_t>(duty), hasFreq ? static_cast<uint32_t>(freq) : 0U);
    return Ack::okValue(s.value);
}

void Device::loopOut(uint8_t p, int32_t v, uint32_t freqHz) {
    const int16_t idx = profile_.pinIndex(p);
    if (idx < 0 || !pins_[idx].used) {
        return;
    }
    PinState& s = pins_[idx];
    if (s.mode == PinMode::Output) {
        s.value = v != 0 ? 1 : 0;
        hal_.write(hal_.ctx, p, static_cast<uint8_t>(s.value));
    } else if (s.mode == PinMode::Pwm) {
        s.value = v < 0 ? 0 : (v > 1000 ? 1000 : v);
        hal_.pwm(hal_.ctx, p, static_cast<uint16_t>(s.value), freqHz);
    }
}

void Device::failSafe() {
    IOT_ASSERT(profile_.pinCount <= kMaxPins);
    IOT_ASSERT(profile_.pins != nullptr);
    for (uint8_t i = 0; i < profile_.pinCount && i < kMaxPins; ++i) {
        PinState& s = pins_[i];
        if (s.used && s.mode == PinMode::Output) {
            // ponytail: an output set by setPin without fs falls back to 0.
            s.value = s.hasFs ? s.fs : 0;
            hal_.write(hal_.ctx, profile_.pins[i].p, static_cast<uint8_t>(s.value));
        } else if (s.used && s.mode == PinMode::Pwm) {
            s.value = 0;
            hal_.pwm(hal_.ctx, profile_.pins[i].p, 0U, 0U);
        }
    }
}

bool Device::sampleInput(uint8_t i, int32_t& raw, PinMode& mode) {
    IOT_ASSERT(profile_.pinCount <= kMaxPins);
    IOT_ASSERT(profile_.pins != nullptr);
    if (i >= profile_.pinCount || i >= kMaxPins || !isInput(pins_[i])) {
        return false;
    }
    mode = pins_[i].mode;
    raw = hal_.read(hal_.ctx, profile_.pins[i].p, mode);
    return true;
}

void Device::storeInput(uint8_t i, int32_t v) {
    IOT_ASSERT(profile_.pinCount <= kMaxPins);
    IOT_ASSERT(i < kMaxPins);
    if (i < profile_.pinCount && i < kMaxPins && isInput(pins_[i])) {
        pins_[i].value = v;
    }
}

Result Device::setPin(uint8_t p, const PinState& s) {
    const int16_t i = profile_.pinIndex(p);
    if (i < 0 || !s.used || profile_.pins[i].reserved || onBus(p) || (profile_.pins[i].modes & modeBit(s.mode)) == 0) {
        return Result::Invalid;
    }
    apply(i, s);
    return Result::Ok;
}

bool Device::pin(uint8_t p, PinState& out) const {
    const int16_t i = profile_.pinIndex(p);
    IOT_ASSERT(i < profile_.pinCount);
    if (i < 0 || !pins_[i].used) {
        return false;
    }
    out = pins_[i];
    return true;
}

Ack Device::configSet(ArduinoJson::JsonObjectConst a) {
    const ArduinoJson::JsonVariantConst key = a["k"];
    IOT_ASSERT(profile_.pinCount <= kMaxPins);
    if (!key.is<const char*>()) {
        return kInvalid;
    }
    return setConfig(key.as<ArduinoJson::JsonString>(), a["v"]);
}

Ack Device::setConfig(ArduinoJson::JsonString k, ArduinoJson::JsonVariantConst v) {
    if (v.isNull()) {
        return kInvalid;
    }
    const size_t n = k.size();
    IOT_ASSERT(k.c_str() != nullptr);
    if (keyStarts(k, "taskman.") && !profile_.hasCap(kCapTaskman)) {
        return kUnsupported;
    }
    if (keyIs(k, "inputs.debounce")) {
        return setInt(v, 0, 500, config_.debounceMs);
    }
    if (keyIs(k, "events.max_rate")) {
        return setInt(v, 1, 50, config_.maxRate);
    }
    if (keyIs(k, "taskman.overrun_alert")) {
        return setInt(v, 1, 1000, config_.overrunAlert);
    }
    if (keyIs(k, "taskman.enabled")) {
        if (!v.is<bool>()) {
            return kInvalid;
        }
        config_.taskmanEnabled = v.as<bool>();
        return Ack::okBool(config_.taskmanEnabled);
    }
    if (keyIs(k, "taskman.groups")) {
        return setGroups(v);
    }
    if (keyStarts(k, "adc.threshold.")) {
        return setThreshold(k.c_str() + 14, n - 14U, v);
    }
    if (keyStarts(k, "task.") && n >= 12U && memcmp(k.c_str() + n - 7U, ".period", 7U) == 0) {
        return setTaskPeriod(k.c_str() + 5, n - 12U, v);
    }
    return kUnsupported;
}

Ack Device::setGroups(ArduinoJson::JsonVariantConst v) {
    if (!v.is<ArduinoJson::JsonArrayConst>()) {
        return kInvalid;
    }
    const ArduinoJson::JsonArrayConst list = v.as<ArduinoJson::JsonArrayConst>();
    // A valid list has at most five entries (no repeats); the length check only bounds the loop.
    if (list.size() > kMaxGroupEcho) {
        return kInvalid;
    }
    int32_t packed = 0;
    uint8_t mask = 0;
    for (uint8_t i = 0; i < list.size() && i < kMaxGroupEcho; ++i) {
        const int8_t g = groupIndex(list[i]);
        const uint8_t bit = static_cast<uint8_t>(g < 0 ? 0U : (1U << static_cast<uint8_t>(g)));
        if (g < 0 || (mask & bit) != 0U) {  // unknown or repeated, as commands.go
            return kInvalid;
        }
        packed = packGroup(packed, i, static_cast<uint8_t>(g));
        mask = static_cast<uint8_t>(mask | bit);
    }
    IOT_ASSERT(mask <= 0x1F);
    config_.groups = mask;
    return Ack::okGroups(packed);
}

Ack Device::setThreshold(const char* digits, size_t len, ArduinoJson::JsonVariantConst v) {
    const int16_t i = profile_.pinIndex(pinNumber(digits, len));
    if (i < 0 || profile_.pins[i].reserved || (profile_.pins[i].modes & modeBit(PinMode::Adc)) == 0) {
        return kUnsupported;
    }
    IOT_ASSERT(i < profile_.pinCount);
    return setInt(v, 0, profile_.adcMax, config_.adcThreshold[i]);
}

Ack Device::setTaskPeriod(const char* name, size_t len, ArduinoJson::JsonVariantConst v) {
    const int16_t b = profile_.taskIndex(name, len);
    if (b < 0) {
        return kUnsupported;
    }
    IOT_ASSERT(b < profile_.taskCount);
    int32_t ms = 0;
    const Ack ack = setInt(v, profile_.tasks[b].minMs, profile_.tasks[b].maxMs, ms);
    if (ack.status == AckStatus::Ok) {
        // false for a task that was never registered: the tables are frozen, so there is nothing to change.
        if (!tasks_.setPeriod(name, len, static_cast<uint32_t>(ms)) && rt_ != nullptr) {
            (void)rt_->setPeriod(name, len, static_cast<uint32_t>(ms));
        }
    }
    return ack;
}

Ack Device::otaStart(ArduinoJson::JsonObjectConst a) {
    if (!profile_.hasCap(kCapOta)) {
        return kUnsupported;
    }
    ArduinoJson::JsonString url;
    ArduinoJson::JsonString ver;
    ArduinoJson::JsonString sha;
    ArduinoJson::JsonString sig;
    bool hasSize = false;
    int64_t size = 0;
    const bool typed = optStr(a, "url", url) && optStr(a, "ver", ver) && optStr(a, "sha256", sha) &&
                       optStr(a, "sig", sig) && optInt(a, "size", hasSize, size);
    if (!typed || url.size() == 0U || ver.size() == 0U || sig.size() == 0U || size <= 0 || !isSha256(sha)) {
        return kInvalid;
    }
    if (url.size() > kMaxUrl || ver.size() > kMaxVer || sig.size() > kMaxSigB64 ||
        size > static_cast<int64_t>(kOtaMaxImage)) {
        return kInvalid;  // cannot be kept, so it cannot be installed
    }
    if (otaActive_) {
        return Ack::rejected(AckReason::Busy);
    }
    IOT_ASSERT(hasSize && size > 0);
    copyStr(url, otaJob_.url, sizeof otaJob_.url);
    copyStr(ver, otaJob_.ver, sizeof otaJob_.ver);
    copyStr(sha, otaJob_.sha256, sizeof otaJob_.sha256);
    copyStr(sig, otaJob_.sig, sizeof otaJob_.sig);
    otaJob_.size = static_cast<uint32_t>(size);
    otaActive_ = true;
    return Ack::ok();
}

Ack Device::reboot(ArduinoJson::JsonObjectConst) {
    rebootRequested_ = true;
    return Ack::ok();
}

Ack Device::applyDesiredPin(ArduinoJson::JsonObjectConst e) {
#if IOT_FEATURE_PINS
    const Ack m = pinMode(e);  // reads p, m, fs; v is an unknown argument to it
    if (m.status != AckStatus::Ok) {
        return m;
    }
    PinState s{};
    const bool known = pin(static_cast<uint8_t>(e["p"].as<int32_t>()), s);
    IOT_ASSERT(known);  // pin.mode accepted p
    if (known && s.mode == PinMode::Output) {
        return pinWrite(e);  // reads p, v
    }
    if (known && s.mode == PinMode::Pwm) {
        return pwmWith(e, "v");
    }
    return m;
#else
    (void)e;
    return Ack::rejected(AckReason::Unsupported);  // no pins in this build; the runtime never asks
#endif
}

Result Device::registerCommands(Dispatcher& d) {
    IOT_ASSERT(!d.frozen());
    for (const Command& c : kCommands) {
        const Result r = d.add(c.name, c.fn, this);
        if (r != Result::Ok) {
            return r;
        }
    }
    return Result::Ok;
}

}  // namespace iot
