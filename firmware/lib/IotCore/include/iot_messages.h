#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_codec.h"
#include "iot_device.h"
#include "iot_profile.h"
#include "iot_scheduler.h"
#include "iot_types.h"

namespace iot {

enum class ResetReason : uint8_t { PowerOn, Watchdog, Brownout, Software, Assert, Ota, Unknown };
const char* toString(ResetReason r);

struct HelloInfo {
    const char* fw;
    ResetReason reset;
};

struct LoopHello {
    char id[9];
    const char* state;
    const char* r;
};

struct LoopReading {
    uint8_t node;
    int32_t v;
    const char* name;
};

enum class LoopEventKind : uint8_t { Emit, Fault };
struct LoopEvent {
    LoopEventKind kind;
    uint8_t node;
    int32_t v;
    const char* r;
    const char* name;
};

struct MemReport {
    uint32_t free;
    uint32_t min;
    uint32_t blk;
    uint32_t stack;
};

struct StatsInfo {
    LoopReport loop;
    MemReport mem;
    uint32_t clatMs;
    uint32_t reconnects;
    int32_t rssi;
    uint32_t upSec;
    ResetReason reset;
    uint32_t nearMisses;
    uint32_t asserts;
    const Scheduler* rt;
};

[[nodiscard]] Result encodeHello(const OutHeader& h, const BoardProfile& p, const HelloInfo& info, uint32_t upSec,
                                 char* out, size_t cap, size_t& written, const LoopHello* loop = nullptr);
[[nodiscard]] Result encodeState(const OutHeader& h, const Device& d, char* out, size_t cap, size_t& written);
[[nodiscard]] Result encodeStats(const OutHeader& h, const Scheduler& s, const StatsInfo& st, uint8_t groups,
                                 char* out, size_t cap, size_t& written);
[[nodiscard]] Result encodeEvent(const OutHeader& h, const InputEvent& e, char* out, size_t cap, size_t& written);

struct TelemReading {
    uint8_t p;
    int32_t v;
};
[[nodiscard]] Result encodeTelem(const OutHeader& h, const TelemReading* r, uint8_t n, char* out, size_t cap,
                                 size_t& written);
[[nodiscard]] Result encodeLoopEvent(const OutHeader& h, const LoopEvent& e, char* out, size_t cap, size_t& written);
[[nodiscard]] Result encodeTelem(const OutHeader& h, const LoopReading* r, uint8_t n, char* out, size_t cap,
                                 size_t& written);

[[nodiscard]] size_t i2cSampleBytes(const I2cSample& s);
[[nodiscard]] Result encodeI2c(const OutHeader& h, const I2cSample* s, uint8_t n, char* out, size_t cap,
                               size_t& written);

using I2cFlushFn = bool (*)(void* ctx, const I2cSample* s, uint8_t n);

// ponytail: a linear buffer moved with memmove (16 x 32 bytes); a ring if it ever grows.
class I2cBatch {
public:
    explicit I2cBatch(size_t maxEnvelope) : max_(maxEnvelope) {}
    void add(const I2cSample& s, I2cFlushFn f, void* ctx);
    void flushIfOld(int64_t nowMs, I2cFlushFn f, void* ctx);
    void clear() { n_ = 0; }
    uint8_t size() const { return n_; }

private:
    void drain(I2cFlushFn f, void* ctx);

    size_t max_;
    I2cSample buf_[kI2cMaxSamples] = {};
    uint8_t n_ = 0;
};

}
