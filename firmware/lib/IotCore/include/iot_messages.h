#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_codec.h"
#include "iot_device.h"
#include "iot_profile.h"
#include "iot_scheduler.h"
#include "iot_types.h"

namespace iot {

// hello.reset (protocol §3.1).
enum class ResetReason : uint8_t { PowerOn, Watchdog, Brownout, Software, Assert, Ota, Unknown };
const char* toString(ResetReason r);

// What the board knows about itself at boot. fw: SemVer, plain ASCII.
struct HelloInfo {
    const char* fw;
    ResetReason reset;
};

// hello.loop: the compiled loop's id and what it is doing.
struct LoopHello {
    char id[9];         // 8 lowercase hex digits of gen::kMeta.id
    const char* state;  // "run", "stop" or "fault"
    const char* r;      // the fault reason, or nullptr
};

// One EMIT_TELEM value for telem: {"k":"<name>","v":v}, or k "loop.<node>" when it has no name.
struct LoopReading {
    uint8_t node;
    int32_t v;
    const char* name;  // nullptr: unnamed
};

enum class LoopEventKind : uint8_t { Emit, Fault };  // event k "loop" / "loop_fault"
// Emit: {"k":"loop","n":node,"name":name,"v":v}, without name when it is nullptr. Fault: {"k":"loop_fault","r":r}.
struct LoopEvent {
    LoopEventKind kind;
    uint8_t node;
    int32_t v;
    const char* r;     // "budget" | "assert", Fault only
    const char* name;  // Emit only; nullptr: unnamed
};

// Heap now, lowest since boot, largest free block, stack high-water mark; bytes. stack 0: not measured.
struct MemReport {
    uint32_t free;
    uint32_t min;
    uint32_t blk;
    uint32_t stack;
};

// Everything in a stats report that is not in the Scheduler (task-manager.md "Metrics").
struct StatsInfo {
    LoopReport loop;
    MemReport mem;
    uint32_t clatMs;      // average command latency over the window
    uint32_t reconnects;  // since boot
    int32_t rssi;         // Wi-Fi signal, dBm; 0: unknown, left out
    uint32_t upSec;
    ResetReason reset;
    uint32_t nearMisses;  // watchdog near-misses since boot
    uint32_t asserts;     // assertion faults recorded
    const Scheduler* rt;  // the real-time scheduler, listed after the main one; nullptr: none
};

// Device hello and state envelopes (key order v,id,t,ts,seq,b). They use no Codec,
// so an Envelope::body stays valid. NoSpace when the text does not fit in cap.
// upSec is seconds since boot, written as hello.up (protocol §3.1).
[[nodiscard]] Result encodeHello(const OutHeader& h, const BoardProfile& p, const HelloInfo& info, uint32_t upSec,
                                 char* out, size_t cap, size_t& written, const LoopHello* loop = nullptr);
[[nodiscard]] Result encodeState(const OutHeader& h, const Device& d, char* out, size_t cap, size_t& written);
// stats (protocol §3.6): the groups whose bit is set in groups (bit g = kMetricGroups[g]).
[[nodiscard]] Result encodeStats(const OutHeader& h, const Scheduler& s, const StatsInfo& st, uint8_t groups,
                                 char* out, size_t cap, size_t& written);
// event (protocol §3.4): {"p":…,"v":…,"k":"change"|"threshold"}.
[[nodiscard]] Result encodeEvent(const OutHeader& h, const InputEvent& e, char* out, size_t cap, size_t& written);

// One ADC reading for telem: sent as {"k":"adc.<p>","v":v}.
struct TelemReading {
    uint8_t p;
    int32_t v;  // raw ADC reading
};
// telem (protocol §3.5): {"r":[…]} with the n readings of r, 1 <= n <= kMaxPins. No "h": stats carries health.
[[nodiscard]] Result encodeTelem(const OutHeader& h, const TelemReading* r, uint8_t n, char* out, size_t cap,
                                 size_t& written);
// Loop event (protocol §3.4 shape, loop kinds). Covers both LoopEventKind values.
[[nodiscard]] Result encodeLoopEvent(const OutHeader& h, const LoopEvent& e, char* out, size_t cap, size_t& written);
// telem with loop readings only; "h" is omitted. Needs n >= 1 (callers skip the send when empty).
[[nodiscard]] Result encodeTelem(const OutHeader& h, const LoopReading* r, uint8_t n, char* out, size_t cap,
                                 size_t& written);

// The encoded size of one sample in an i2c body: {"j":J,"t":T} plus ,"r":["HEX",…] or ,"e":"…".
[[nodiscard]] size_t i2cSampleBytes(const I2cSample& s);
// i2c (protocol §3.9): {"s":[…]} with the n samples of s, 1 <= n <= kI2cMaxSamples.
[[nodiscard]] Result encodeI2c(const OutHeader& h, const I2cSample* s, uint8_t n, char* out, size_t cap,
                               size_t& written);

// Sends n samples. True when they are gone (sent, or they can never be encoded); false keeps them.
using I2cFlushFn = bool (*)(void* ctx, const I2cSample* s, uint8_t n);

// The i2c sample buffer (protocol §3.9). add() flushes before a sample that would push the envelope past
// maxEnvelope, and after the kI2cMaxSamples-th; flushIfOld() once the oldest is kI2cBatchAgeMs old.
// A failed flush keeps the samples; when the buffer is full, the oldest is dropped for the new one.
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

}  // namespace iot
