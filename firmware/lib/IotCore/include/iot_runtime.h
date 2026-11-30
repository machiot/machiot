#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_codec.h"
#include "iot_config.h"
#include "iot_device.h"
#include "iot_dispatch.h"
#include "iot_loop_rt.h"
#include "iot_loop_store.h"
#include "iot_messages.h"
#include "iot_sampler.h"
#include "iot_types.h"

namespace iot {

// Clock, watchdog, restart and randomness. Set once at construction (D-001). Every pointer must be non-null
// except lock/unlock: both null on a single-task board, both set where a second task shares device state.
struct SysHal {
    void* ctx;
    uint32_t (*millis)(void* ctx);                           // monotonic ms, wraps at 2^32
    void (*feedWatchdog)(void* ctx);
    void (*restart)(void* ctx);                              // does not return on a device
    void (*randomBytes)(void* ctx, uint8_t* out, size_t n);  // n == 10 (one ULID); hardware RNG on a device
    uint32_t (*micros)(void* ctx);                           // task timing; wraps every ~71 min
    void (*memory)(void* ctx, MemReport& out);               // heap now, lowest, largest block, stack
    int32_t (*rssi)(void* ctx);                              // Wi-Fi signal in dBm; 0 when not on Wi-Fi
    uint32_t watchdogMs;                                     // the timeout feedWatchdog resets; 0: none
    void (*lock)(void* ctx);                                 // take the device-state lock
    void (*unlock)(void* ctx);                               // never held across Link::send or Transport::poll
};

// One server connection. The transport owns connecting and back-off; the runtime only watches connected().
struct Link {
    void* ctx;
    bool (*connected)(void* ctx);                           // called with the lock held: must not block
    bool (*send)(void* ctx, const char* data, size_t len);  // false when not queued; must not call receive()
};

enum class LinkState : uint8_t { Down, AwaitHello, Ready, Rejected };

struct RuntimeStats {
    uint32_t badInput;         // undecodable, wrong v, or a malformed server hello
    uint32_t sendFailures;     // an envelope that did not fit, or Link::send returned false
    uint32_t desiredRejected;  // hello.desired entries not applied
};

// Owns the Codec, the Dispatcher and the output buffer (about 23 KB): keep it static, never on a small stack.
class Runtime {
public:
    Runtime(Device& device, const SysHal& sys, const Link& link, const HelloInfo& info,
            const LoopStore& store = kNoLoopStore);

    // Registers the device commands, freezes them and the scheduler, drives outputs to fail-safe.
    [[nodiscard]] Result begin();
    // One inbound envelope from the transport. data need not be NUL-terminated.
    void receive(const char* data, size_t len);
    // Once per main-loop pass.
    void loop();
    // The real-time task's pass (ESP32): sample_inputs and loop under the lock, then
    // the watchdog. Does nothing on a board with one scheduler.
    void rtTick();

    LinkState linkState() const { return state_; }
    int64_t nowSec() const { return (static_cast<int64_t>(uptimeMs_) + offsetMs_) / 1000; }
    const RuntimeStats& stats() const { return stats_; }
    Sampler& sampler() { return sampler_; }  // the loop's trigger watchers (17g)
#if IOT_FEATURE_LOOP
    LoopRuntime& loopRuntime() { return loop_; }  // named loopRuntime(): loop() is the main-loop pass
#endif

private:
    void tickClock();
    OutHeader nextHeader();
    bool send(Result r, size_t n);
    bool sendHello();
    void sendState();
    void onHello(const Envelope& e);
    void onAck(const Envelope& e);
    void onCmd(const Envelope& e);
    void applyDesired(ArduinoJson::JsonObjectConst desired);
    static void taskman(void* ctx, uint32_t nowMs);
    void sendStats();
    void sendEvents();
#if IOT_FEATURE_LOOP
    void sendLoopEvents();
#endif
    static void telemetry(void* ctx, uint32_t nowMs);
    void sendTelem();
#if IOT_FEATURE_LOOP
    void applyDesiredLoop(ArduinoJson::JsonVariantConst v);
#endif
#if IOT_FEATURE_I2C
    static void i2cJobs(void* ctx, uint32_t nowMs);
    void runI2cJobs(uint32_t nowMs);
    static bool flushI2c(void* ctx, const I2cSample* s, uint8_t n);
#endif

    Device& device_;
    Sampler sampler_;
#if IOT_FEATURE_LOOP
    LoopRuntime loop_;  // built from sampler_
#endif
    SysHal sys_;
    Link link_;
    HelloInfo info_;
    Codec codec_;
    Dispatcher dispatcher_;
    char out_[kMaxEnvelopeBytes];
    size_t cap_;
    char id_[kIdLen + 1];
    char helloId_[kIdLen + 1];
    uint64_t uptimeMs_ = 0;
    int64_t offsetMs_ = 0;
    uint32_t lastMs_ = 0;
    uint32_t seq_ = 0;
    LinkState state_ = LinkState::Down;
    bool begun_ = false;
    RuntimeStats stats_{};
    uint32_t connects_ = 0;   // hellos sent on a fresh link
    uint32_t clatSumMs_ = 0;  // command latency, this window
    uint32_t clatN_ = 0;
#if IOT_FEATURE_I2C
    I2cBatch batch_;  // i2c job samples waiting to go out (protocol §3.9); 512 bytes
#endif
};

}  // namespace iot
