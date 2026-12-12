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

struct SysHal {
    void* ctx;
    uint32_t (*millis)(void* ctx);
    void (*feedWatchdog)(void* ctx);
    void (*restart)(void* ctx);
    void (*randomBytes)(void* ctx, uint8_t* out, size_t n);
    uint32_t (*micros)(void* ctx);
    void (*memory)(void* ctx, MemReport& out);
    int32_t (*rssi)(void* ctx);
    uint32_t watchdogMs;
    void (*lock)(void* ctx);
    void (*unlock)(void* ctx);
};

struct Link {
    void* ctx;
    bool (*connected)(void* ctx);
    bool (*send)(void* ctx, const char* data, size_t len);
};

enum class LinkState : uint8_t { Down, AwaitHello, Ready, Rejected };

struct RuntimeStats {
    uint32_t badInput;
    uint32_t sendFailures;
    uint32_t desiredRejected;
};

class Runtime {
public:
    Runtime(Device& device, const SysHal& sys, const Link& link, const HelloInfo& info,
            const LoopStore& store = kNoLoopStore);

    [[nodiscard]] Result begin();
    void receive(const char* data, size_t len);
    void loop();
    void rtTick();

    LinkState linkState() const { return state_; }
    int64_t nowSec() const { return (static_cast<int64_t>(uptimeMs_) + offsetMs_) / 1000; }
    const RuntimeStats& stats() const { return stats_; }
    Sampler& sampler() { return sampler_; }
#if IOT_FEATURE_LOOP
    LoopRuntime& loopRuntime() { return loop_; }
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
    LoopRuntime loop_;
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
    uint32_t connects_ = 0;
    uint32_t clatSumMs_ = 0;
    uint32_t clatN_ = 0;
#if IOT_FEATURE_I2C
    I2cBatch batch_;
#endif
};

}
