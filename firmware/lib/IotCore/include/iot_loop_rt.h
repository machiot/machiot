#pragma once

#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_device.h"
#include "iot_dispatch.h"
#include "iot_loop_i2c.h"
#include "iot_loop_lib.h"
#include "iot_loop_store.h"
#include "iot_messages.h"
#include "iot_sampler.h"
#include "iot_scheduler.h"

namespace iot {

class LoopRuntime {
public:
    LoopRuntime(Device& device, Sampler& sampler, const LoopStore& store);

    [[nodiscard]] Result registerCommands(Dispatcher& d);

    void boot();
    Ack run();
    Ack stop();
    bool setDesired(bool run);
    bool running() const { return state_ == State::Run; }
    const char* state() const;
    const char* reason() const;
    LoopHello hello() const;

    loop::Reason setParam(uint8_t i, int32_t v) { return loop::setParam(c_, loop::gen::kMeta, i, v); }
    void unlink() {
        loop::unlink(c_);
        sampler_.releaseAll();
    }
    static void task(void* ctx, uint32_t nowMs);
    void setTaskIndex(const Scheduler& s, uint8_t i) {
        sched_ = &s;
        taskIdx_ = i;
    }
    bool pop(LoopEvent& e);
    void clearQueue() { head_ = count_ = 0; }
    uint8_t telemetry(LoopReading* out, uint8_t cap) const;
    uint32_t dropped() const { return dropped_; }

    Ack stopCmd(ArduinoJson::JsonObjectConst) { return stop(); }
    Ack runCmd(ArduinoJson::JsonObjectConst) { return run(); }
    Ack param(ArduinoJson::JsonObjectConst a);
    Ack in(ArduinoJson::JsonObjectConst a);
    Ack force(ArduinoJson::JsonObjectConst a);
    Ack tune(ArduinoJson::JsonObjectConst a);

private:
    enum class State : uint8_t { Stop, Run, Fault };

    [[nodiscard]] bool saveStop(bool stopped);
    [[nodiscard]] bool startPins();
    void enter();
    void scan(uint32_t nowMs);
    void fault(const char* r);
    void push(const LoopEvent& e, uint32_t nowMs, bool limited);

    Device& device_;
    Sampler& sampler_;
    LoopStore store_;
    loop::Ctx c_ = {};
    loop::Inputs in_ = {};
    LoopI2c i2c_;
    int8_t watcher_[loop::kMaxNodes] = {};
    int8_t pinIdx_[loop::kMaxNodes] = {};
    State state_ = State::Stop;
    const char* reason_ = nullptr;
    const Scheduler* sched_ = nullptr;
    uint8_t taskIdx_ = 0;
    uint32_t seenOverruns_ = 0;
    LoopEvent queue_[kLoopEventQueue] = {};
    uint8_t head_ = 0;
    uint8_t count_ = 0;
    uint32_t windowMs_ = 0;
    uint32_t windowCount_ = 0;
    uint32_t dropped_ = 0;
};

}
