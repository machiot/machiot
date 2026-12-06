#pragma once
#include <stdint.h>

#include "iot_config.h"
#include "iot_device.h"
#include "iot_types.h"

namespace iot {

constexpr uint8_t kEventQueue = 8;  // events waiting for Runtime::loop
constexpr uint8_t kMaxWatchers = 16;  // loop trigger nodes, T_EDGE + T_THRESH
constexpr uint8_t kFiredUp = 0x01;    // rising edge, or a reading reached the level
constexpr uint8_t kFiredDown = 0x02;  // falling edge, or a reading went below the level

// The sample_inputs task: reads every configured input pin through Device,
// debounces digital levels (inputs.debounce), detects adc.threshold.<pin> crossings and limits events
// per pin (events.max_rate). The scan never sends; Runtime::loop drains the queue.
class Sampler {
public:
    explicit Sampler(Device& d) : device_(d) { releaseAll(); }
    void scan(uint32_t nowMs);
    bool peek(InputEvent& out) const;  // oldest, left in the queue
    bool pop(InputEvent& out);         // oldest first
    void clearQueue() {
        head_ = 0;
        n_ = 0;
    }
    uint32_t dropped() const { return dropped_; }  // events refused by a full queue (a change is held and retried)
    // Loop trigger watchers (17g). i is the profile pin index. The slot, or -1 when the table is full.
    int8_t watchEdge(uint8_t i);
    int8_t watchLevel(uint8_t i, int32_t lvl);
    void clearWatchers();
    uint8_t take(int8_t w);                     // kFiredUp | kFiredDown since the last take; clears them
    bool level(uint8_t i, int32_t& out) const;  // false before the pin's first sample
    // A virtual press (loop.force): the scan reads v in place of the pin until release,
    // through debounce, change events and watchers like a real level. Kept across arm.
    void force(uint8_t i, int32_t v);
    void release(uint8_t i);
    void releaseAll();
    bool forced(uint8_t i) const { return i < kSamplerPins && force_[i] != kNoForce; }
    static void task(void* ctx, uint32_t nowMs);   // TaskFn for sample_inputs

private:
    struct Input {
        uint32_t candMs;
        uint32_t winMs;     // start of the rate window
        int16_t stable;     // debounced level, or the last ADC reading (ADC max 4095)
        int16_t cand;       // level (ADC: side 0/1) waiting out the debounce
        int16_t sentLevel;  // last level sent in a change event
        PinMode mode;
        uint8_t winN;       // events sent in it
        bool armed;         // false until the first sample in the current mode
        bool above;         // ADC: debounced side of adc.threshold
        bool pending;       // a change was held back by the rate limit
    };
    struct Watcher {
        bool used;
        bool edge;  // true: debounced level change; false: reading vs level
        uint8_t i;
        int32_t level;
        bool armed;
        bool above;
        uint8_t fired;
    };
    int8_t add(const Watcher& x);
    void watch(uint8_t i, int32_t v, uint8_t edge);
    void sampleOne(uint8_t i, uint32_t nowMs);
    void arm(uint8_t i, int32_t raw, PinMode mode, uint32_t nowMs);
    void digital(uint8_t i, int32_t raw, uint32_t nowMs);
    void analog(uint8_t i, int32_t raw, uint32_t nowMs);
    void flush(uint8_t i, uint32_t nowMs);
    void emit(uint8_t i, int32_t v, EventKind k, uint32_t nowMs);
    bool push(const InputEvent& e);  // false when the queue is full (counted in dropped_)
    uint32_t debounceMs() const;
    static constexpr int16_t kNoForce = INT16_MIN;
    Device& device_;
    Input in_[kSamplerPins] = {};
    int16_t force_[kSamplerPins];
    Watcher w_[kMaxWatchers] = {};
    InputEvent q_[kEventQueue] = {};
    uint8_t head_ = 0;
    uint8_t n_ = 0;
    uint32_t dropped_ = 0;
};

}  // namespace iot
