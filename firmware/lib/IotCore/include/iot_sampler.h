#pragma once
#include <stdint.h>

#include "iot_config.h"
#include "iot_device.h"
#include "iot_types.h"

namespace iot {

constexpr uint8_t kEventQueue = 8;
constexpr uint8_t kMaxWatchers = 16;
constexpr uint8_t kFiredUp = 0x01;
constexpr uint8_t kFiredDown = 0x02;

class Sampler {
public:
    explicit Sampler(Device& d) : device_(d) { releaseAll(); }
    void scan(uint32_t nowMs);
    bool peek(InputEvent& out) const;
    bool pop(InputEvent& out);
    void clearQueue() {
        head_ = 0;
        n_ = 0;
    }
    uint32_t dropped() const { return dropped_; }
    int8_t watchEdge(uint8_t i);
    int8_t watchLevel(uint8_t i, int32_t lvl);
    void clearWatchers();
    uint8_t take(int8_t w);
    bool level(uint8_t i, int32_t& out) const;
    void force(uint8_t i, int32_t v);
    void release(uint8_t i);
    void releaseAll();
    bool forced(uint8_t i) const { return i < kSamplerPins && force_[i] != kNoForce; }
    static void task(void* ctx, uint32_t nowMs);

private:
    struct Input {
        uint32_t candMs;
        uint32_t winMs;
        int16_t stable;
        int16_t cand;
        int16_t sentLevel;
        PinMode mode;
        uint8_t winN;
        bool armed;
        bool above;
        bool pending;
    };
    struct Watcher {
        bool used;
        bool edge;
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
    bool push(const InputEvent& e);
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

}
