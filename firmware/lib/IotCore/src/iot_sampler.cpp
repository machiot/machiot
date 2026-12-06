#include "iot_sampler.h"

#include "iot_assert.h"

namespace iot {
namespace {
constexpr uint32_t kRateWindowMs = 1000;  // events.max_rate is per second (protocol §6.4)
}  // namespace

void Sampler::task(void* ctx, uint32_t nowMs) {
    IOT_ASSERT(ctx != nullptr);
    if (ctx != nullptr) {
        static_cast<Sampler*>(ctx)->scan(nowMs);
    }
}

void Sampler::scan(uint32_t nowMs) {
    const uint8_t n = device_.profile().pinCount;
    IOT_ASSERT(n <= kSamplerPins);
    IOT_ASSERT(n_ <= kEventQueue);
    for (uint8_t i = 0; i < n && i < kSamplerPins; ++i) {
        sampleOne(i, nowMs);
    }
}

void Sampler::sampleOne(uint8_t i, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    Input& s = in_[i];
    int32_t raw = 0;
    PinMode mode = PinMode::Input;
    if (!device_.sampleInput(i, raw, mode)) {
        s.armed = false;
        return;
    }
    if (force_[i] != kNoForce) {
        raw = force_[i];
    }
    IOT_ASSERT(raw >= INT16_MIN && raw <= INT16_MAX);  // readings are stored as int16 (ADC max 4095)
    if (!s.armed || s.mode != mode) {
        arm(i, raw, mode, nowMs);
        return;
    }
    IOT_ASSERT(s.armed);
    if (mode == PinMode::Adc) {
        analog(i, raw, nowMs);
    } else {
        digital(i, raw, nowMs);
        flush(i, nowMs);
    }
}

void Sampler::arm(uint8_t i, int32_t raw, PinMode mode, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    const bool adc = mode == PinMode::Adc;
    const int32_t thr = device_.config().adcThreshold[i];
    const int32_t lv = adc ? raw : (raw != 0 ? 1 : 0);
    Input s{};
    s.armed = true;
    s.mode = mode;
    s.stable = static_cast<int16_t>(lv);
    s.above = adc && thr >= 0 && raw >= thr;
    s.cand = static_cast<int16_t>(adc ? (s.above ? 1 : 0) : lv);
    s.candMs = nowMs;
    s.winMs = nowMs;
    s.sentLevel = static_cast<int16_t>(lv);
    in_[i] = s;
    IOT_ASSERT(in_[i].armed);
    device_.storeInput(i, lv);
}

uint32_t Sampler::debounceMs() const {
    const int32_t d = device_.config().debounceMs;
    IOT_ASSERT(d >= 0 && d <= 500);
    return d < 0 ? 0U : static_cast<uint32_t>(d);
}

void Sampler::digital(uint8_t i, int32_t raw, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    Input& s = in_[i];
    const int32_t lv = raw != 0 ? 1 : 0;
    if (lv == s.stable) {
        s.cand = static_cast<int16_t>(lv);  // a bounce back cancels the candidate
        return;
    }
    if (lv != s.cand) {
        s.cand = static_cast<int16_t>(lv);
        s.candMs = nowMs;
    }
    if (nowMs - s.candMs < debounceMs()) {  // rollover-safe (protocol §6.3)
        return;
    }
    s.stable = static_cast<int16_t>(lv);
    IOT_ASSERT(s.stable == 0 || s.stable == 1);
    device_.storeInput(i, lv);
    watch(i, lv, lv == 1 ? kFiredUp : kFiredDown);
    emit(i, lv, EventKind::Change, nowMs);
}

void Sampler::analog(uint8_t i, int32_t raw, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    Input& s = in_[i];
    s.stable = static_cast<int16_t>(raw);
    device_.storeInput(i, raw);
    watch(i, raw, 0U);
    const int32_t thr = device_.config().adcThreshold[i];
    if (thr < 0) {
        return;
    }
    const bool up = raw >= thr;
    const int32_t c = up ? 1 : 0;
    if (up == s.above) {
        s.cand = static_cast<int16_t>(c);
        return;
    }
    if (c != s.cand) {
        s.cand = static_cast<int16_t>(c);
        s.candMs = nowMs;
    }
    if (nowMs - s.candMs < debounceMs()) {
        return;
    }
    s.above = up;
    IOT_ASSERT(s.cand == c);
    emit(i, raw, EventKind::Threshold, nowMs);
}

void Sampler::flush(uint8_t i, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    Input& s = in_[i];
    if (!s.pending || nowMs - s.winMs < kRateWindowMs) {
        return;
    }
    s.pending = false;
    if (s.stable != s.sentLevel) {
        emit(i, s.stable, EventKind::Change, nowMs);
    }
}

void Sampler::emit(uint8_t i, int32_t v, EventKind k, uint32_t nowMs) {
    IOT_ASSERT(i < kSamplerPins);
    Input& s = in_[i];
    if (nowMs - s.winMs >= kRateWindowMs) {
        s.winMs = nowMs;
        s.winN = 0;
    }
    const int32_t rate = device_.config().maxRate;
    IOT_ASSERT(rate >= 1 && rate <= 50);
    if (static_cast<int32_t>(s.winN) >= rate) {
        s.pending = s.pending || k == EventKind::Change;  // ponytail: a held-back threshold event is dropped
        return;
    }
    if (!push(InputEvent{device_.profile().pins[i].p, v, k})) {
        s.pending = s.pending || k == EventKind::Change;  // not sent: flush retries when the window reopens
        return;
    }
    ++s.winN;
    if (k == EventKind::Change) {
        s.sentLevel = static_cast<int16_t>(v);
        s.pending = false;
    }
}

bool Sampler::push(const InputEvent& e) {
    IOT_ASSERT(n_ <= kEventQueue);
    IOT_ASSERT(head_ < kEventQueue);
    if (n_ >= kEventQueue) {
        ++dropped_;
        return false;
    }
    q_[(head_ + n_) % kEventQueue] = e;
    ++n_;
    return true;
}

bool Sampler::peek(InputEvent& out) const {
    IOT_ASSERT(n_ <= kEventQueue);
    IOT_ASSERT(head_ < kEventQueue);
    if (n_ == 0U) {
        return false;
    }
    out = q_[head_];
    return true;
}

bool Sampler::pop(InputEvent& out) {
    IOT_ASSERT(n_ <= kEventQueue);
    IOT_ASSERT(head_ < kEventQueue);
    if (n_ == 0U) {
        return false;
    }
    out = q_[head_];
    head_ = static_cast<uint8_t>((head_ + 1U) % kEventQueue);
    --n_;
    return true;
}

void Sampler::watch(uint8_t i, int32_t v, uint8_t edge) {
    IOT_ASSERT(i < kSamplerPins);
    IOT_ASSERT((edge & ~(kFiredUp | kFiredDown)) == 0);
    for (uint8_t k = 0; k < kMaxWatchers; ++k) {
        Watcher& x = w_[k];
        if (!x.used || x.i != i) {
            continue;
        }
        if (x.edge) {
            x.fired = static_cast<uint8_t>(x.fired | edge);
            continue;
        }
        const bool above = v >= x.level;
        if (x.armed && above != x.above) {
            x.fired = static_cast<uint8_t>(x.fired | (above ? kFiredUp : kFiredDown));
        }
        x.above = above;
        x.armed = true;
    }
}

int8_t Sampler::add(const Watcher& x) {
    IOT_ASSERT(x.used);
    IOT_ASSERT(x.i < kSamplerPins);
    for (uint8_t k = 0; k < kMaxWatchers; ++k) {
        if (!w_[k].used) {
            w_[k] = x;
            return static_cast<int8_t>(k);
        }
    }
    return -1;
}

int8_t Sampler::watchEdge(uint8_t i) {
    IOT_ASSERT(i < kSamplerPins);
    if (i >= device_.profile().pinCount) {
        return -1;  // the scan never reads a pin past pinCount, so a watcher there could not fire
    }
    return add(Watcher{true, true, i, 0, false, false, 0U});
}

int8_t Sampler::watchLevel(uint8_t i, int32_t lvl) {
    IOT_ASSERT(i < kSamplerPins);
    if (i >= device_.profile().pinCount) {
        return -1;
    }
    return add(Watcher{true, false, i, lvl, false, false, 0U});
}

void Sampler::clearWatchers() {
    IOT_ASSERT(kMaxWatchers > 0U);
    for (uint8_t k = 0; k < kMaxWatchers; ++k) {
        w_[k] = Watcher{};
    }
}

uint8_t Sampler::take(int8_t w) {
    IOT_ASSERT(w >= 0 && w < static_cast<int8_t>(kMaxWatchers));
    if (w < 0 || w >= static_cast<int8_t>(kMaxWatchers)) {
        return 0U;
    }
    const uint8_t f = w_[w].fired;
    w_[w].fired = 0U;
    return f;
}

bool Sampler::level(uint8_t i, int32_t& out) const {
    IOT_ASSERT(i < kSamplerPins);
    if (i >= kSamplerPins || i >= device_.profile().pinCount || !in_[i].armed) {
        return false;
    }
    out = in_[i].stable;
    return true;
}

void Sampler::force(uint8_t i, int32_t v) {
    IOT_ASSERT(i < kSamplerPins);
    IOT_ASSERT(v > INT16_MIN && v <= INT16_MAX);
    if (i < kSamplerPins && v > INT16_MIN && v <= INT16_MAX) {
        force_[i] = static_cast<int16_t>(v);
    }
}

void Sampler::release(uint8_t i) {
    IOT_ASSERT(i < kSamplerPins);
    if (i < kSamplerPins) {
        force_[i] = kNoForce;
    }
}

void Sampler::releaseAll() {
    for (uint8_t i = 0; i < kSamplerPins; ++i) {
        force_[i] = kNoForce;
    }
}

}  // namespace iot
